package auctions

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

type catalogueQuery struct {
	categoryID int64
	search     string
	minPrice   int64
	maxPrice   int64
	orderBy    string
	limit      int
	offset     int
}

func parseCatalogueQuery(values url.Values) (catalogueQuery, error) {
	const maxSafeCents = 1<<53 - 1
	query := catalogueQuery{limit: 24, maxPrice: maxSafeCents}
	for name, items := range values {
		if len(items) != 1 {
			return query, httpapi.Invalid("Supply each catalogue filter at most once.")
		}
		value := items[0]
		var ok bool
		switch name {
		case "category_id":
			query.categoryID, ok = httpapi.ParseID(value)
		case "q":
			query.search = strings.TrimSpace(value)
			ok = utf8.ValidString(value) && utf8.RuneCountInString(query.search) <= 120 &&
				!strings.ContainsRune(query.search, 0)
		case "min_price_cents":
			query.minPrice, ok = queryInt(value, 0, maxSafeCents)
		case "max_price_cents":
			query.maxPrice, ok = queryInt(value, 0, maxSafeCents)
		case "sort":
			query.orderBy = catalogueOrder(value)
			ok = query.orderBy != ""
		case "limit":
			n, valid := queryInt(value, 1, 50)
			query.limit, ok = int(n), valid
		case "offset":
			n, valid := queryInt(value, 0, 10000)
			query.offset, ok = int(n), valid
		}
		if !ok {
			return query, httpapi.Invalid("Invalid catalogue filter: " + name + ".")
		}
	}
	if query.minPrice > query.maxPrice {
		return query, httpapi.Invalid("Minimum price cannot exceed maximum price.")
	}
	if query.orderBy == "" {
		query.orderBy = catalogueOrder("newest")
	}
	return query, nil
}

func queryInt(value string, min, max int64) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && n >= min && n <= max && httpapi.IDString(n) == value
}

func catalogueOrder(value string) string {
	switch value {
	case "newest":
		return "a.starts_at DESC, a.id DESC"
	case "ending-soon":
		return "a.ends_at ASC, a.id ASC"
	case "price-asc":
		return "COALESCE(b.highest, a.starting_price_cents) ASC, a.id ASC"
	case "price-desc":
		return "COALESCE(b.highest, a.starting_price_cents) DESC, a.id ASC"
	case "most-bids":
		return "b.bid_count DESC, a.id ASC"
	default:
		return ""
	}
}
