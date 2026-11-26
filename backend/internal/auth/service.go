package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const tokenBytes = 32

var (
	errUnauthenticated    = errors.New("authentication required")
	errInvalidCredentials = errors.New("invalid credentials")
	errHashBusy           = errors.New("password hashing capacity reached")
)

type AccountType string

const (
	Buyer  AccountType = "buyer"
	Seller AccountType = "seller"
)

type SellerRole string

const (
	Owner    SellerRole = "owner"
	Employee SellerRole = "employee"
)

type User struct {
	ID            int64          `json:"id,string"`
	Email         string         `json:"email"`
	FirstName     string         `json:"first_name"`
	LastName      string         `json:"last_name"`
	AccountType   AccountType    `json:"account_type"`
	EmailVerified bool           `json:"email_verified"`
	Buyer         *BuyerProfile  `json:"buyer,omitempty"`
	Seller        *SellerProfile `json:"seller,omitempty"`
}

type BuyerProfile struct {
	Nickname *string `json:"nickname"`
}

type SellerProfile struct {
	StorefrontID     int64      `json:"storefront_id,string"`
	StorefrontName   string     `json:"storefront_name"`
	Role             SellerRole `json:"role"`
	MembershipActive bool       `json:"membership_active"`
	StorefrontActive bool       `json:"storefront_active"`
}

type Service struct {
	pool            *pgxpool.Pool
	insecureCookies bool
	attempts        *attemptLimiter
	resends         *resendLimiter
	mailer          VerificationMailer
	appOrigin       *url.URL
	hashSlots       chan struct{}
	dummyHash       string
}

func New(pool *pgxpool.Pool, config Config) (*Service, error) {
	var origin *url.URL
	if config.Mailer != nil || config.AppBaseURL != "" {
		var err error
		origin, err = parseAppOrigin(config.AppBaseURL, config.AllowLocalHTTP)
		if err != nil {
			return nil, err
		}
	}
	dummyHash, err := hashPassword("")
	if err != nil {
		return nil, errors.New("initialize authentication password verifier")
	}
	return &Service{
		pool:            pool,
		insecureCookies: config.InsecureCookies,
		mailer:          config.Mailer,
		appOrigin:       origin,
		resends:         newResendLimiter(),
		attempts:        newAttemptLimiter(maxAttemptKeys, attemptWindow),
		hashSlots:       make(chan struct{}, 2),
		dummyHash:       dummyHash,
	}, nil
}

type session struct {
	token   string
	hash    [sha256.Size]byte
	expires time.Time
}

func newSession() (session, error) {
	token, digest, err := newToken()
	return session{token: token, hash: digest}, err
}

func newToken() (string, [sha256.Size]byte, error) {
	var raw [tokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", [sha256.Size]byte{}, err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), sha256.Sum256(raw[:]), nil
}

func tokenDigest(token string) []byte {
	if len(token) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return nil
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != tokenBytes {
		return nil
	}
	hash := sha256.Sum256(raw)
	return hash[:]
}

type registeredAccount struct {
	user    User
	session session
	token   string
}

func (s *Service) register(ctx context.Context, input registration, previous []byte) (registeredAccount, error) {
	select {
	case s.hashSlots <- struct{}{}:
	default:
		return registeredAccount{}, errHashBusy
	}
	passwordHash, err := hashPassword(input.Password)
	<-s.hashSlots
	if err != nil {
		return registeredAccount{}, err
	}
	next, err := newSession()
	if err != nil {
		return registeredAccount{}, err
	}

	token, digest, err := newToken()
	if err != nil {
		return registeredAccount{}, err
	}
	var user User
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		user, err = createUser(ctx, tx, input, passwordHash)
		if err != nil {
			return err
		}
		if err := rotateSession(ctx, tx, user.ID, previous, &next); err != nil {
			return err
		}
		return saveVerificationToken(ctx, tx, user.ID, user.Email, digest[:])
	})
	return registeredAccount{user: user, session: next, token: token}, err
}

func (s *Service) login(ctx context.Context, input credentials, previous []byte) (User, session, error) {
	var id int64
	var passwordHash string
	err := s.pool.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE lower(email) = $1`, input.Email).
		Scan(&id, &passwordHash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return User{}, session{}, err
	}
	missing := errors.Is(err, pgx.ErrNoRows)
	if missing {
		passwordHash = s.dummyHash
	}
	verified, err := s.checkPassword(input.Password, passwordHash)
	if err != nil {
		return User{}, session{}, err
	}
	if missing || !verified {
		return User{}, session{}, errInvalidCredentials
	}

	next, err := newSession()
	if err != nil {
		return User{}, session{}, err
	}
	var user User
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		user, err = scanUser(tx.QueryRow(ctx, userSelect+`
			WHERE u.id = $1 AND u.password_hash = $2 AND `+eligibleUser+`
			FOR SHARE OF u`, id, passwordHash))
		if err != nil {
			return err
		}
		return rotateSession(ctx, tx, id, previous, &next)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, session{}, errInvalidCredentials
	}
	return user, next, err
}

func (s *Service) checkPassword(password, encoded string) (bool, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		return false, errHashBusy
	}

	salt, key, memory, iterations, parallelism := parsePasswordHash(encoded)
	if key == nil {
		verifyPassword(password, s.dummyHash)
		return false, nil
	}
	return comparePassword(password, salt, key, memory, iterations, parallelism), nil
}

func (s *Service) currentUser(ctx context.Context, digest []byte) (User, error) {
	if digest == nil {
		return User{}, errUnauthenticated
	}
	user, err := scanUser(s.pool.QueryRow(ctx, userSelect+`
		JOIN sessions AS ses ON ses.user_id = u.id
		WHERE ses.token_hash = $1 AND ses.expires_at > clock_timestamp()
		  AND `+eligibleUser, digest))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, errUnauthenticated
	}
	return user, err
}

func (s *Service) logout(ctx context.Context, digest []byte) error {
	if digest == nil {
		return nil
	}
	return deleteSession(ctx, s.pool, digest)
}
