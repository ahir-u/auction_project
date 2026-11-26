package auctions

import (
	"net/url"
	"testing"
)

func TestCatalogueQuery(t *testing.T) {
	for _, query := range []string{
		"sort=ends_at%3BDROP", "limit=0", "limit=51", "offset=-1", "offset=10001",
		"category_id=04", "max_price_cents=10.01", "min_price_cents=100&max_price_cents=99",
		"q=%00", "sort=newest&sort=price-asc", "unsupported=true",
	} {
		t.Run(query, func(t *testing.T) {
			values, err := url.ParseQuery(query)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parseCatalogueQuery(values); err == nil {
				t.Fatal("invalid catalogue query accepted")
			}
		})
	}
	values, _ := url.ParseQuery("category_id=42&sort=price-desc&offset=24&min_price_cents=0&q=Game+Night")
	query, err := parseCatalogueQuery(values)
	if err != nil || query.categoryID != 42 || query.limit != 24 || query.offset != 24 || query.search != "Game Night" {
		t.Fatalf("valid catalogue query failed: %+v (%v)", query, err)
	}
}
