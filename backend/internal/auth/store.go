package auth

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const userSelect = `
	SELECT u.id, u.email, u.first_name, u.last_name, u.account_type, u.email_verified_at IS NOT NULL,
	       bp.nickname, sp.storefront_id, sf.name, sp.role, sp.membership_status = 'active', sf.status = 'active'
	FROM users AS u
	LEFT JOIN buyer_profiles AS bp ON bp.user_id = u.id
	LEFT JOIN seller_profiles AS sp ON sp.user_id = u.id
	LEFT JOIN storefronts AS sf ON sf.id = sp.storefront_id
`

const eligibleUser = `u.status = 'active'
	AND (u.account_type <> 'buyer' OR bp.user_id IS NOT NULL)
	AND (u.account_type <> 'seller' OR sf.id IS NOT NULL)`

func scanUser(row pgx.Row) (User, error) {
	var user User
	var nickname *string
	var storefrontID *int64
	var storefrontName, role *string
	var membershipActive, storefrontActive *bool
	err := row.Scan(&user.ID, &user.Email, &user.FirstName, &user.LastName, &user.AccountType, &user.EmailVerified,
		&nickname, &storefrontID, &storefrontName, &role, &membershipActive, &storefrontActive)
	if err != nil {
		return User{}, err
	}
	switch user.AccountType {
	case Buyer:
		user.Buyer = &BuyerProfile{Nickname: nickname}
	case Seller:
		user.Seller = &SellerProfile{
			StorefrontID: *storefrontID, StorefrontName: *storefrontName, Role: SellerRole(*role),
			MembershipActive: *membershipActive, StorefrontActive: *storefrontActive,
		}
	}
	return user, nil
}

func createUser(ctx context.Context, tx pgx.Tx, input registration, passwordHash string) (User, error) {
	user := User{
		Email: input.Email, FirstName: input.FirstName,
		LastName: input.LastName, AccountType: input.AccountType,
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, first_name, last_name, account_type, phone)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		input.Email, passwordHash, input.FirstName, input.LastName, input.AccountType, input.Phone).Scan(&user.ID)
	if err != nil {
		return User{}, err
	}

	if input.AccountType == Buyer {
		_, err := tx.Exec(ctx, `INSERT INTO buyer_profiles (user_id, nickname) VALUES ($1, $2)`, user.ID, input.Nickname)
		user.Buyer = &BuyerProfile{Nickname: input.Nickname}
		return user, err
	}

	profile := SellerProfile{
		StorefrontName: *input.StorefrontName, Role: Owner,
		MembershipActive: true, StorefrontActive: true,
	}
	err = tx.QueryRow(ctx, `INSERT INTO storefronts (name) VALUES ($1) RETURNING id`, profile.StorefrontName).
		Scan(&profile.StorefrontID)
	if err != nil {
		return User{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO seller_profiles (user_id, storefront_id, role, membership_status)
		VALUES ($1, $2, 'owner', 'active')`, user.ID, profile.StorefrontID)
	user.Seller = &profile
	return user, err
}

func rotateSession(ctx context.Context, tx pgx.Tx, userID int64, previous []byte, next *session) error {
	if previous != nil {
		if err := deleteSession(ctx, tx, previous); err != nil {
			return err
		}
	}

	return tx.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, created_at, expires_at)
		SELECT $1, $2, issued, issued + interval '24 hours'
		FROM (SELECT date_trunc('second', clock_timestamp()) AS issued) AS session_time
		RETURNING expires_at`, userID, next.hash[:]).Scan(&next.expires)
}

func deleteSession(ctx context.Context, sql interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, digest []byte) error {
	_, err := sql.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, digest)
	return err
}

func (s *Service) cleanupExpiredSessions(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM sessions WHERE id IN (
			SELECT id FROM sessions
			WHERE expires_at <= statement_timestamp()
			ORDER BY expires_at, id
			LIMIT 500
			FOR UPDATE SKIP LOCKED
		)`)
	return err
}

func (s *Service) RunAuthCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for _, cleanup := range []struct {
			name string
			run  func(context.Context) error
		}{{"session", s.cleanupExpiredSessions}, {"verification token", s.cleanupExpiredVerificationTokens}} {
			cleanupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := cleanup.run(cleanupCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				log.Printf("auth: expired %s cleanup failed", cleanup.name)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
