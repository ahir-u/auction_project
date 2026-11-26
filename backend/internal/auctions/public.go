package auctions

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/jackc/pgx/v5"
)

type publicAuction struct {
	ID               int64            `json:"id,string"`
	Listing          publicListing    `json:"listing"`
	Storefront       publicStorefront `json:"storefront"`
	Format           string           `json:"format"`
	Currency         string           `json:"currency_code"`
	StartingPrice    int64            `json:"starting_price_cents"`
	MinimumIncrement int64            `json:"minimum_increment_cents"`
	englishBidState
	StartsAt        time.Time  `json:"starts_at"`
	EndsAt          time.Time  `json:"ends_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	Status          string     `json:"status"`
	EffectiveStatus string     `json:"effective_status"`
	ServerTime      time.Time  `json:"server_time"`
}

type publicListing struct {
	Version      int           `json:"version"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Condition    string        `json:"item_condition"`
	CategoryID   int64         `json:"category_id,string"`
	CategoryName string        `json:"category_name"`
	IsBundle     bool          `json:"is_bundle"`
	City         *string       `json:"city"`
	Images       []publicImage `json:"images"`
}

type publicImage struct {
	DisplayOrder int    `json:"display_order"`
	URL          string `json:"url"`
}

func (snapshot listingSnapshot) public(auctionID int64) publicListing {
	images := make([]publicImage, 0, len(snapshot.Images))
	prefix := "/api/auctions/" + httpapi.IDString(auctionID) + "/images/"
	for _, image := range snapshot.Images {
		images = append(images, publicImage{DisplayOrder: image.DisplayOrder, URL: prefix + strconv.Itoa(image.DisplayOrder)})
	}
	return publicListing{
		Version: snapshot.Version, Title: snapshot.Title, Description: snapshot.Description,
		Condition: snapshot.Condition, CategoryID: snapshot.CategoryID, CategoryName: snapshot.CategoryName,
		IsBundle: snapshot.IsBundle, City: snapshot.City, Images: images,
	}
}

type publicStorefront struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
}

type publicResult struct {
	Outcome    string    `json:"outcome"`
	FinalPrice *int64    `json:"final_price_cents"`
	ResolvedAt time.Time `json:"resolved_at"`
}

type publicDetail struct {
	publicAuction
	Result *publicResult `json:"result"`
}

type cataloguePage struct {
	Items   []publicAuction `json:"items"`
	Limit   int             `json:"limit"`
	Offset  int             `json:"offset"`
	HasMore bool            `json:"has_more"`
}

const publicAuctionFields = `
	a.id, a.listing_snapshot, sf.id, sf.name, a.format, a.currency_code,
	a.starting_price_cents, a.minimum_increment_cents, highest.amount_cents, b.bid_count,
	a.starts_at, a.ends_at, a.closed_at, a.status, statement_timestamp(), l.sale_state = 'available'`

const publicAuctionSource = `
	FROM auctions a JOIN listings l ON l.id = a.listing_id JOIN storefronts sf ON sf.id = l.storefront_id`

const publicAuctionVisibility = `
	sf.status = 'active' AND a.format = 'english' AND a.listing_snapshot IS NOT NULL AND a.starts_at IS NOT NULL`

const effectiveStatusSQL = `
	CASE WHEN a.status = 'active' AND a.ends_at <= statement_timestamp() THEN 'expired' ELSE a.status END`

const englishHighestBidJoin = `
	LEFT JOIN bids highest ON highest.auction_id = a.id AND highest.id = a.current_highest_bid_id AND a.format = 'english'`

const englishBidStats = englishHighestBidJoin + `
	CROSS JOIN LATERAL (
		SELECT count(*) AS bid_count FROM bids WHERE auction_id = a.id AND a.format = 'english'
	) b`

type englishBidState struct {
	HighestBid     *int64 `json:"highest_bid_cents"`
	BidCount       int64  `json:"bid_count"`
	MinimumNextBid *int64 `json:"minimum_next_bid_cents"`
	BiddingOpen    bool   `json:"bidding_open"`
}

func (b *englishBidState) setMinimum(start, increment int64) {
	b.MinimumNextBid = minimumBid(start, increment, b.HighestBid)
	b.BiddingOpen = b.MinimumNextBid != nil
}

func scanPublicAuction(row pgx.Row, item *publicAuction, extra ...any) error {
	var snapshot listingSnapshot
	var available bool
	err := row.Scan(append([]any{
		&item.ID, &snapshot, &item.Storefront.ID, &item.Storefront.Name, &item.Format, &item.Currency,
		&item.StartingPrice, &item.MinimumIncrement, &item.HighestBid, &item.BidCount, &item.StartsAt,
		&item.EndsAt, &item.ClosedAt, &item.Status, &item.ServerTime, &available,
	}, extra...)...)
	if err != nil {
		return err
	}
	item.Listing = snapshot.public(item.ID)
	item.EffectiveStatus = item.Status
	if item.Status == "active" {
		if !item.ServerTime.Before(item.EndsAt) {
			item.EffectiveStatus = "expired"
		} else if available {
			item.setMinimum(item.StartingPrice, item.MinimumIncrement)
		}
	}
	return nil
}

func (s *Service) listPublicAuctions(w http.ResponseWriter, r *http.Request) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		httpapi.WriteFailure(w, r, httpapi.Invalid("Invalid catalogue query."))
		return
	}
	query, err := parseCatalogueQuery(values)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	rows, err := s.db.Query(r.Context(), "SELECT "+publicAuctionFields+publicAuctionSource+englishBidStats+
		" WHERE "+publicAuctionVisibility+`
			AND a.status = 'active' AND a.ends_at > statement_timestamp()
			AND ($1::bigint = 0 OR a.listing_snapshot->>'category_id' = $1::bigint::text)
			AND ($2::text = '' OR strpos(lower(a.listing_snapshot->>'title'), lower($2)) > 0)
			AND COALESCE(highest.amount_cents, a.starting_price_cents) BETWEEN $3 AND $4
		ORDER BY `+query.orderBy+" LIMIT $5 OFFSET $6",
		query.categoryID, query.search, query.minPrice, query.maxPrice, query.limit+1, query.offset)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	items, err := pgx.AppendRows(make([]publicAuction, 0, query.limit+1), rows, func(row pgx.CollectableRow) (publicAuction, error) {
		var item publicAuction
		err := scanPublicAuction(row, &item)
		return item, err
	})
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	hasMore := len(items) > query.limit && query.offset+query.limit <= 10000
	httpapi.WriteJSON(w, http.StatusOK, cataloguePage{
		Items: items[:min(query.limit, len(items))], Limit: query.limit, Offset: query.offset, HasMore: hasMore,
	})
}

func (s *Service) getPublicAuction(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	var detail publicDetail
	var outcome *string
	var finalPrice *int64
	var resolvedAt *time.Time
	err = scanPublicAuction(s.db.QueryRow(r.Context(), "SELECT "+publicAuctionFields+`,
		result.outcome, result.final_price_cents, result.resolved_at`+publicAuctionSource+englishBidStats+`
		LEFT JOIN auction_results result ON result.auction_id = a.id AND a.status = 'ended'
		WHERE `+publicAuctionVisibility+" AND a.id = $1", id),
		&detail.publicAuction, &outcome, &finalPrice, &resolvedAt)
	if err == nil && outcome != nil {
		detail.Result = &publicResult{Outcome: *outcome, FinalPrice: finalPrice, ResolvedAt: *resolvedAt}
	}
	writeAuctionResponse(w, r, detail, err)
}
