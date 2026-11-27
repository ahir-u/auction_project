package notifications

import (
	"net/http"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	private := func(path string, handler http.HandlerFunc) {
		mux.Handle(path, httpapi.WithDeadline(sessions.Authenticate(handler)))
	}
	private("GET /api/notifications", s.getInbox)
	private("GET /api/notifications/unread-count", s.getUnreadCount)
	private("PATCH /api/notifications/{id}/read", s.readOne)
	private("PATCH /api/notifications/read-all", s.readAll)
}

func (s *Service) getInbox(w http.ResponseWriter, r *http.Request) {
	query, err := parseListQuery(r.URL.RawQuery)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	items, err := s.list(r.Context(), user.ID, query)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) getUnreadCount(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	count, err := s.unreadCount(r.Context(), user.ID)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Count int64 `json:"unread_count"`
	}{count})
}

func (s *Service) readOne(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	receipt, err := s.markRead(r.Context(), user.ID, id)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, receipt)
}

func (s *Service) readAll(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	count, err := s.markAllRead(r.Context(), user.ID)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Count int64 `json:"updated_count"`
	}{count})
}
