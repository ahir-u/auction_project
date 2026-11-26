package auctions

import (
	"encoding/json"
	"net/http"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

const maxTermCents = 100_000_000

type terms struct {
	Format           string `json:"format"`
	StartingPrice    int64  `json:"starting_price_cents"`
	MinimumIncrement int64  `json:"minimum_increment_cents"`
	Duration         int    `json:"duration_seconds"`
}

var unsupportedFormat = &httpapi.Problem{
	Status: 400, Code: "unsupported_format", Message: "Only English auctions are supported.",
}

func (t terms) validate() error {
	switch {
	case t.Format != "english":
		return unsupportedFormat
	case t.StartingPrice < 1 || t.StartingPrice > maxTermCents:
		return httpapi.Invalid("The starting price must be between 1 and 100,000,000 cents.")
	case t.MinimumIncrement < 1 || t.MinimumIncrement > maxTermCents:
		return httpapi.Invalid("The minimum increment must be between 1 and 100,000,000 cents.")
	case t.Duration < 3600 || t.Duration > 2592000:
		return httpapi.Invalid("The duration must be between one hour and 30 days.")
	default:
		return nil
	}
}

func readDraft(w http.ResponseWriter, r *http.Request) (int64, terms, error) {
	var input struct {
		ListingID string `json:"listing_id"`
		terms
	}
	if err := httpapi.ReadJSON(w, r, &input); err != nil {
		return 0, terms{}, err
	}
	id, ok := httpapi.ParseID(input.ListingID)
	if !ok {
		return 0, terms{}, httpapi.Invalid("Choose a listing by its ID.")
	}
	return id, input.terms, input.terms.validate()
}

type patchField[T any] struct {
	present bool
	value   T
}

func (f *patchField[T]) UnmarshalJSON(data []byte) error {
	var value *T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value == nil {
		return httpapi.Invalid("Auction terms cannot be null.")
	}
	f.present = true
	f.value = *value
	return nil
}

func (f patchField[T]) apply(value *T) {
	if f.present {
		*value = f.value
	}
}

type termsPatch struct {
	Format           patchField[string] `json:"format"`
	StartingPrice    patchField[int64]  `json:"starting_price_cents"`
	MinimumIncrement patchField[int64]  `json:"minimum_increment_cents"`
	Duration         patchField[int]    `json:"duration_seconds"`
}

func (p termsPatch) apply(t *terms) error {
	if !p.Format.present && !p.StartingPrice.present && !p.MinimumIncrement.present && !p.Duration.present {
		return httpapi.Invalid("Supply at least one auction term.")
	}
	p.Format.apply(&t.Format)
	p.StartingPrice.apply(&t.StartingPrice)
	p.MinimumIncrement.apply(&t.MinimumIncrement)
	p.Duration.apply(&t.Duration)
	return t.validate()
}
