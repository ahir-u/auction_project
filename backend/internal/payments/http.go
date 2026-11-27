package payments

import (
	"net/http"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	for _, operation := range []string{create, capture, reconcile} {
		handler := auth.RequireAccountType(auth.Buyer, http.HandlerFunc(s.handle(operation)))
		mux.Handle("POST /api/orders/{id}/"+operation, httpapi.WithDeadline(sessions.Authenticate(handler)))
	}
}

func (s *Service) handle(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, _ := auth.UserFromContext(r.Context())
		expected := r.Header.Values("X-Expected-Account")
		if len(expected) != 1 || expected[0] != httpapi.IDString(user.ID) {
			httpapi.WriteFailure(w, r, accountChanged)
			return
		}
		id, err := httpapi.PathID(r, "id")
		if err != nil {
			httpapi.WriteFailure(w, r, err)
			return
		}
		token, err := readMutation(w, r, operation)
		if err != nil {
			httpapi.WriteFailure(w, r, err)
			return
		}
		if !s.allowMutation(user.ID, time.Now()) {
			w.Header().Set("Retry-After", "60")
			httpapi.WriteFailure(w, r, throttled)
			return
		}
		if err := s.db.QueryRow(r.Context(), "SELECT id FROM orders WHERE id = $1 AND buyer_id = $2", id, user.ID).Scan(&id); err != nil {
			httpapi.WriteFailure(w, r, err)
			return
		}
		result, err := s.execute(r.Context(), user.ID, id, operation, token)
		if err != nil {
			if err == throttled {
				w.Header().Set("Retry-After", "2")
			}
			httpapi.WriteFailure(w, r, err)
			return
		}
		httpapi.WriteJSON(w, resultCode(result), result)
	}
}

func readMutation(w http.ResponseWriter, r *http.Request, operation string) (string, error) {
	if operation != capture {
		return "", httpapi.ReadJSON(w, r, &struct{}{})
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := httpapi.ReadJSON(w, r, &body); err != nil {
		return "", err
	}
	if !ValidProviderID(body.Token) {
		return "", httpapi.Invalid("Provide a valid PayPal checkout token.")
	}
	return body.Token, nil
}

type rateEntry struct {
	count int
	until time.Time
}

func (s *Service) allowMutation(actor int64, now time.Time) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if now.After(s.nextSweep) {
		for id, entry := range s.rateEntries {
			if !now.Before(entry.until) {
				delete(s.rateEntries, id)
			}
		}
		s.nextSweep = now.Add(time.Minute)
	}
	entry, exists := s.rateEntries[actor]
	if !exists && len(s.rateEntries) >= 8192 {
		return false
	}
	if !now.Before(entry.until) {
		entry = rateEntry{until: now.Add(time.Minute)}
	}
	if entry.count >= 24 {
		return false
	}
	entry.count++
	s.rateEntries[actor] = entry
	return true
}
