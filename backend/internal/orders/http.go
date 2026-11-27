package orders

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

type page struct {
	Orders     []order `json:"orders"`
	NextCursor *string `json:"next_cursor"`
}

type listQuery struct {
	limit       int
	before      int64
	paymentOnly bool
}

func parseQuery(raw string, account auth.AccountType) (listQuery, error) {
	q := listQuery{limit: 20}
	invalid := httpapi.Invalid("Use limit from 1 to 50, a valid order cursor, and optionally payment=true for buyers.")
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, invalid
	}
	for key, value := range values {
		if len(value) != 1 {
			return q, invalid
		}
		switch key {
		case "limit":
			n, err := strconv.Atoi(value[0])
			if err != nil || n < 1 || n > 50 || strconv.Itoa(n) != value[0] {
				return q, invalid
			}
			q.limit = n
		case "cursor":
			id, ok := httpapi.ParseID(value[0])
			if !ok {
				return q, invalid
			}
			q.before = id
		case "payment":
			if account != auth.Buyer || value[0] != "true" {
				return q, invalid
			}
			q.paymentOnly = true
		default:
			return q, invalid
		}
	}
	return q, nil
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	mux.Handle("GET /api/buyer/orders", httpapi.WithDeadline(sessions.Authenticate(
		auth.RequireAccountType(auth.Buyer, http.HandlerFunc(s.getOrders)))))
	mux.Handle("GET /api/seller/orders", httpapi.WithDeadline(sessions.Authenticate(
		auth.RequireAccountType(auth.Seller, http.HandlerFunc(s.getOrders)))))
	mux.Handle("GET /api/orders/{id}", httpapi.WithDeadline(sessions.Authenticate(http.HandlerFunc(s.getOrder))))
}

func (s *Service) getOrders(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	if user.AccountType == auth.Seller && (user.Seller == nil || !user.Seller.MembershipActive) {
		httpapi.WriteFailure(w, r, httpapi.PermissionDenied)
		return
	}
	query, err := parseQuery(r.URL.RawQuery, user.AccountType)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	items, err := s.list(r.Context(), user, query)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) getOrder(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	item, err := s.get(r.Context(), user, id)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, item)
}
