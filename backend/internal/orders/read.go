package orders

import (
	"context"
	"strconv"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db         *pgxpool.Pool
	merchantID string
}

func New(db *pgxpool.Pool, merchantID string) *Service {
	return &Service{db: db, merchantID: merchantID}
}

type storefront struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
}

type order struct {
	ID                  int64      `json:"id,string"`
	AuctionID           int64      `json:"auction_id,string"`
	Title               string     `json:"listing_title"`
	ImageURLs           []string   `json:"image_urls"`
	Storefront          storefront `json:"storefront"`
	Amount              int64      `json:"amount_cents"`
	Currency            string     `json:"currency_code"`
	Status              string     `json:"status"`
	PaymentStatus       string     `json:"payment_status"`
	PaymentAvailability string     `json:"payment_availability"`
	Actions             []string   `json:"payment_actions"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	PaidAt              *time.Time `json:"paid_at"`
}

const orderFields = `
	o.id, o.auction_id, a.listing_snapshot->>'title', o.storefront_id, sf.name, o.amount_cents,
	o.currency_code, o.status, o.created_at, o.updated_at, o.paid_at,
	COALESCE(p.status, 'not_started'), COALESCE(p.merchant_id, ''),
	COALESCE(p.create_retry_until < statement_timestamp(), false),
	COALESCE(p.capture_retry_until <= statement_timestamp(), false),
	CASE WHEN sf.status = 'active' THEN a.listing_snapshot->'images' ELSE NULL END`

const orderSource = `
	FROM orders o
	JOIN auctions a ON a.id = o.auction_id
	JOIN listings l ON l.id = a.listing_id
	JOIN storefronts sf ON sf.id = o.storefront_id
	LEFT JOIN LATERAL (
		SELECT status, merchant_id, create_retry_until, capture_retry_until
		FROM payments WHERE order_id = o.id ORDER BY id DESC LIMIT 1
	) p ON TRUE`

const sellerScope = `EXISTS (
	SELECT 1 FROM seller_profiles sp
	WHERE sp.user_id = $1 AND sp.storefront_id = o.storefront_id
		AND sp.membership_status = 'active'
		AND (sp.role = 'owner' OR l.created_by_seller_id = sp.user_id)
)`

func (s *Service) list(ctx context.Context, user auth.User, query listQuery) (page, error) {
	scope := "o.buyer_id = $1"
	if user.AccountType == auth.Seller {
		scope = sellerScope
	}
	rows, err := s.db.Query(ctx, "SELECT "+orderFields+orderSource+" WHERE "+scope+`
		AND ($2::bigint = 0 OR o.id < $2)
		AND (NOT $3::boolean OR p.status IS NOT NULL)
		ORDER BY o.id DESC LIMIT $4`, user.ID, query.before, query.paymentOnly, query.limit+1)
	if err != nil {
		return page{}, err
	}
	items, err := pgx.AppendRows(make([]order, 0, query.limit), rows, func(row pgx.CollectableRow) (order, error) {
		return s.scanOrder(row, user)
	})
	if err != nil {
		return page{}, err
	}
	if len(items) <= query.limit {
		return page{Orders: items}, nil
	}
	cursor := strconv.FormatInt(items[query.limit-1].ID, 10)
	return page{Orders: items[:query.limit], NextCursor: &cursor}, nil
}

func (s *Service) get(ctx context.Context, user auth.User, id int64) (order, error) {
	scope := "o.buyer_id = $1"
	if user.AccountType == auth.Seller {
		scope = sellerScope
	}
	return s.scanOrder(s.db.QueryRow(ctx, "SELECT "+orderFields+orderSource+" WHERE "+scope+" AND o.id = $2", user.ID, id), user)
}

func (s *Service) scanOrder(row pgx.Row, user auth.User) (order, error) {
	item := order{ImageURLs: []string{}, Actions: []string{}}
	var merchant string
	var createExpired, captureExpired bool
	var images []struct {
		DisplayOrder int `json:"display_order"`
	}
	err := row.Scan(&item.ID, &item.AuctionID, &item.Title, &item.Storefront.ID, &item.Storefront.Name, &item.Amount,
		&item.Currency, &item.Status, &item.CreatedAt, &item.UpdatedAt, &item.PaidAt, &item.PaymentStatus, &merchant,
		&createExpired, &captureExpired, &images)
	if err != nil {
		return order{}, err
	}
	prefix := "/api/auctions/" + strconv.FormatInt(item.AuctionID, 10) + "/images/"
	for _, image := range images {
		item.ImageURLs = append(item.ImageURLs, prefix+strconv.Itoa(image.DisplayOrder))
	}
	s.setActions(&item, user, merchant, createExpired, captureExpired)
	return item, nil
}

func (s *Service) setActions(item *order, user auth.User, merchant string, createExpired, captureExpired bool) {
	switch {
	case item.Status == "paid":
		item.PaymentAvailability = "settled"
	case item.Amount > PaymentLimitCents:
		item.PaymentAvailability = "over_limit"
	case s.merchantID == "":
		item.PaymentAvailability = "disabled"
	case (merchant != "" && merchant != s.merchantID && item.PaymentStatus != "failed") ||
		(item.PaymentStatus == "creating" && createExpired) ||
		(item.PaymentStatus == "capture_uncertain" && captureExpired):
		item.PaymentAvailability = "manual_review"
	default:
		item.PaymentAvailability = "sandbox"
	}
	if user.AccountType != auth.Buyer || item.Status != "awaiting_payment" {
		return
	}
	if item.PaymentAvailability == "manual_review" && item.PaymentStatus == "capture_uncertain" &&
		merchant == s.merchantID && captureExpired && user.EmailVerified {
		item.Actions = append(item.Actions, "reconcile")
	}
	if item.PaymentAvailability != "sandbox" {
		return
	}
	if !user.EmailVerified {
		item.PaymentAvailability = "verification_required"
		return
	}
	switch item.PaymentStatus {
	case "not_started", "creating", "failed":
		item.Actions = append(item.Actions, "checkout")
	case "approval_required":
		item.Actions = append(item.Actions, "checkout", "capture", "reconcile")
	case "capture_uncertain":
		item.Actions = append(item.Actions, "reconcile")
		if !captureExpired {
			item.Actions = append(item.Actions, "checkout", "capture")
		}
	case "capture_pending":
		item.Actions = append(item.Actions, "reconcile")
	}
}
