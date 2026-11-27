package auctions

import (
	"net/http"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db           *pgxpool.Pool
	files        storage.Store
	notifyChange func(int64)
}

func New(db *pgxpool.Pool, files storage.Store, notifyChange func(int64)) *Service {
	return &Service{db: db, files: files, notifyChange: notifyChange}
}

func (s *Service) auctionChanged(id int64) {
	if s.notifyChange != nil {
		s.notifyChange(id)
	}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	seller := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, marketplace.SellerHandler(sessions, handler))
	}
	seller("GET /api/seller/auctions", s.listSellerAuctions)
	seller("GET /api/seller/auctions/{id}", s.getSellerAuction)
	seller("POST /api/auctions", s.createAuction)
	seller("PATCH /api/auctions/{id}", s.patchAuction)
	seller("POST /api/auctions/{id}/publish", s.publishAuction)
	seller("POST /api/auctions/{id}/cancel", s.action(cancel))
	public := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, httpapi.WithDeadline(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			handler(w, r)
		})))
	}
	buyer := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, httpapi.WithDeadline(sessions.Authenticate(auth.RequireAccountType(auth.Buyer, handler))))
	}
	buyer("POST /api/auctions/{id}/bids", s.submitBid)
	buyer("GET /api/buyer/bids", s.listBuyerBids)
	public("GET /api/auctions", s.listPublicAuctions)
	public("GET /api/auctions/{id}", s.getPublicAuction)
	public("GET /api/auctions/{id}/bids", s.listPublicBids)
	public("GET /api/auctions/{id}/images/{position}", s.getPublishedImage)
}
