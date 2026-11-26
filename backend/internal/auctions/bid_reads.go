package auctions

import (
	"net/http"
	"net/url"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/jackc/pgx/v5"
)

type bidPageQuery struct {
	limit  int
	offset int
}

type bidPage[T any] struct {
	Items   []T  `json:"items"`
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	HasMore bool `json:"has_more"`
}

func readBidPage(r *http.Request) (bidPageQuery, error) {
	page := bidPageQuery{limit: 24}
	invalid := httpapi.Invalid("Use one limit from 1–50 and one offset from 0–10,000.")
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return page, invalid
	}
	for name, entries := range values {
		if len(entries) != 1 {
			return page, invalid
		}
		switch name {
		case "limit":
			number, ok := queryInt(entries[0], 1, 50)
			if !ok {
				return page, invalid
			}
			page.limit = int(number)
		case "offset":
			number, ok := queryInt(entries[0], 0, 10000)
			if !ok {
				return page, invalid
			}
			page.offset = int(number)
		default:
			return page, invalid
		}
	}
	return page, nil
}

func makeBidPage[T any](query bidPageQuery, items []T) bidPage[T] {
	return bidPage[T]{
		Items:   items[:min(query.limit, len(items))],
		Limit:   query.limit,
		Offset:  query.offset,
		HasMore: len(items) > query.limit && query.offset+query.limit <= 10000,
	}
}

type publicBid struct {
	ID          int64     `json:"id,string"`
	Amount      int64     `json:"amount_cents"`
	AcceptedAt  time.Time `json:"accepted_at"`
	BidderLabel string    `json:"bidder_label"`
}

func (s *Service) listPublicBids(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	page, err := readBidPage(r)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	rows, err := s.db.Query(r.Context(), "SELECT b.id, b.amount_cents, b.accepted_at "+publicAuctionSource+`
		LEFT JOIN LATERAL (
			SELECT id, amount_cents, accepted_at FROM bids WHERE auction_id = a.id
			ORDER BY accepted_at DESC, id DESC LIMIT $2 OFFSET $3
		) b ON true
		WHERE a.id = $1 AND `+publicAuctionVisibility+`
		ORDER BY b.accepted_at DESC, b.id DESC`, id, page.limit+1, page.offset)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	defer rows.Close()
	items := make([]publicBid, 0, page.limit+1)
	visible := false
	for rows.Next() {
		visible = true
		var id, amount *int64
		var at *time.Time
		if err := rows.Scan(&id, &amount, &at); err != nil {
			httpapi.WriteFailure(w, r, err)
			return
		}
		if id != nil {
			items = append(items, publicBid{ID: *id, Amount: *amount, AcceptedAt: *at, BidderLabel: "Anonymous bidder"})
		}
	}
	if err := rows.Err(); err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	if !visible {
		httpapi.WriteFailure(w, r, httpapi.NotFound)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, makeBidPage(page, items))
}

type buyerBidActivity struct {
	AuctionID       int64     `json:"auction_id,string"`
	ListingTitle    string    `json:"listing_title"`
	Currency        string    `json:"currency_code"`
	OwnHighest      int64     `json:"own_highest_bid_cents"`
	CurrentHighest  *int64    `json:"current_highest_bid_cents"`
	BidCount        int64     `json:"bid_count"`
	LatestBidAt     time.Time `json:"latest_bid_at"`
	EndsAt          time.Time `json:"ends_at"`
	Status          string    `json:"status"`
	EffectiveStatus string    `json:"effective_status"`
	BiddingStatus   string    `json:"bidding_status"`
	FinalPrice      *int64    `json:"final_price_cents"`
	PubliclyVisible bool      `json:"publicly_visible"`
}

func (s *Service) listBuyerBids(w http.ResponseWriter, r *http.Request) {
	page, err := readBidPage(r)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	rows, err := s.db.Query(r.Context(), `
		WITH mine AS (
			SELECT auction_id, max(amount_cents) AS highest, count(*) AS bid_count, max(accepted_at) AS latest
			FROM bids WHERE bidder_id = $1 GROUP BY auction_id
		)
		SELECT a.id, a.listing_snapshot->>'title', a.currency_code, mine.highest, highest.amount_cents,
			mine.bid_count, mine.latest, a.ends_at, a.status, `+effectiveStatusSQL+`,
			CASE
				WHEN result.outcome = 'winner_selected' AND winner.bidder_id = $1 THEN 'won'
				WHEN result.outcome = 'winner_selected' THEN 'lost'
				WHEN a.status = 'active' AND a.ends_at <= statement_timestamp() THEN 'awaiting_finalization'
				WHEN a.status = 'active' AND highest.bidder_id = $1 THEN 'winning'
				WHEN a.status = 'active' THEN 'outbid'
				ELSE 'closed'
			END, result.final_price_cents, (`+publicAuctionVisibility+`)
		`+publicAuctionSource+englishHighestBidJoin+`
		JOIN mine ON mine.auction_id = a.id
		LEFT JOIN auction_results result ON result.auction_id = a.id AND a.status = 'ended'
		LEFT JOIN bids winner ON winner.auction_id = a.id AND winner.id = result.winning_bid_id
		WHERE a.format = 'english' AND a.listing_snapshot IS NOT NULL AND a.starts_at IS NOT NULL
		ORDER BY mine.latest DESC, a.id DESC LIMIT $2 OFFSET $3`, user.ID, page.limit+1, page.offset)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	items, err := pgx.AppendRows(make([]buyerBidActivity, 0, page.limit+1), rows, func(row pgx.CollectableRow) (buyerBidActivity, error) {
		var item buyerBidActivity
		err := row.Scan(&item.AuctionID, &item.ListingTitle, &item.Currency, &item.OwnHighest, &item.CurrentHighest,
			&item.BidCount, &item.LatestBidAt, &item.EndsAt, &item.Status, &item.EffectiveStatus,
			&item.BiddingStatus, &item.FinalPrice, &item.PubliclyVisible)
		return item, err
	})
	writeAuctionResponse(w, r, makeBidPage(page, items), err)
}
