package auth

import (
	"context"
	"net/http"
	"slices"
)

type userContextKey struct{}

func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userContextKey{}).(User)
	return user, ok
}

func (s *Service) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		lookupCtx, cancel := context.WithTimeout(r.Context(), authTimeout)
		user, err := s.currentUser(lookupCtx, sessionDigest(r))
		cancel()
		if err != nil {
			writeAuthFailure(w, "authenticate", err)
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func RequireAccountType(accountType AccountType, next http.Handler) http.Handler {
	return requirePermission(func(user User) bool {
		return user.AccountType == accountType
	}, next)
}

func RequireVerifiedEmail(next http.Handler) http.Handler {
	return requirePermission(func(user User) bool {
		return user.EmailVerified
	}, next)
}

func (u User) CanAccessStorefront(storefrontID int64, roles ...SellerRole) bool {
	return u.AccountType == Seller && u.Seller != nil &&
		u.Seller.StorefrontID == storefrontID && u.Seller.MembershipActive && u.Seller.StorefrontActive &&
		(len(roles) == 0 || slices.Contains(roles, u.Seller.Role))
}

func requirePermission(allowed func(User) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		switch {
		case !ok:
			writeError(w, http.StatusUnauthorized, "authentication_required", "Log in to continue.")
		case !allowed(user):
			writeError(w, http.StatusForbidden, "permission_denied", "You do not have permission to do that.")
		default:
			next.ServeHTTP(w, r)
		}
	})
}
