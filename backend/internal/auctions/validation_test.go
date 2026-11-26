package auctions

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDraftJSONValidation(t *testing.T) {
	valid := `{"listing_id":"42","format":"english","starting_price_cents":2500,"minimum_increment_cents":250,"duration_seconds":86400}`
	cases := []struct {
		name, body string
		ok         bool
	}{
		{"valid", valid, true},
		{"dutch", strings.Replace(valid, "english", "dutch", 1), false},
		{"sealed first price", strings.Replace(valid, "english", "sealed_first_price", 1), false},
		{"vickrey", strings.Replace(valid, "english", "vickrey", 1), false},
		{"fractional cents", strings.Replace(valid, "2500", "25.50", 1), false},
		{"overflow", strings.Replace(valid, "2500", "9223372036854775808", 1), false},
		{"unreasonable price", strings.Replace(valid, "2500", "100000001", 1), false},
		{"zero increment", strings.Replace(valid, ":250,", ":0,", 1), false},
		{"short duration", strings.Replace(valid, "86400", "3599", 1), false},
		{"long duration", strings.Replace(valid, "86400", "2592001", 1), false},
		{"numeric ID", strings.Replace(valid, `"42"`, "42", 1), false},
		{"client status", strings.Replace(valid, `{`, `{"status":"active",`, 1), false},
		{"null increment", strings.Replace(valid, ":250,", ":null,", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/auctions", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			id, terms, err := readDraft(httptest.NewRecorder(), r)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if tc.ok && (id != 42 || terms.StartingPrice != 2500 || terms.MinimumIncrement != 250 || terms.Duration != 86400) {
				t.Fatalf("unexpected auction terms: %d %+v", id, terms)
			}
		})
	}
}
