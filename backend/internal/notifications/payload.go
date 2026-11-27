package notifications

type auctionPayload struct {
	OrderID      *int64 `json:"order_id,string,omitempty"`
	AuctionID    int64  `json:"auction_id,string"`
	ListingTitle string `json:"listing_title"`
	Currency     string `json:"currency"`
	Amount       *int64 `json:"amount_cents,omitempty"`
	Outcome      string `json:"outcome,omitempty"`
}
