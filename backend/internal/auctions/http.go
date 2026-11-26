package auctions

import (
	"net/http"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db    *pgxpool.Pool
	files storage.Store
}

func New(db *pgxpool.Pool, files storage.Store) *Service {
	return &Service{db: db, files: files}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	seller := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, marketplace.SellerHandler(sessions, handler))
	}
	seller("GET /api/seller/auctions", s.listSellerAuctions)
	seller("GET /api/seller/auctions/{id}", s.getSellerAuction)
	seller("POST /api/auctions", s.createAuction)
	seller("PATCH /api/auctions/{id}", s.patchAuction)
	seller("POST /api/auctions/{id}/publish", s.action(publish))
	seller("POST /api/auctions/{id}/cancel", s.action(cancel))
}
