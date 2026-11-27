package notifications

type auctionPayload struct {
	AuctionID    int64  `json:"auction_id,string"`
	ListingTitle string `json:"listing_title"`
	Currency     string `json:"currency"`
	Amount       *int64 `json:"amount_cents,omitempty"`
	Outcome      string `json:"outcome,omitempty"`
}
