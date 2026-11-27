package auctions

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
)

func TestPublicCatalogueFiltersAndVisibility(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	hiddenOwner := f.register("hidden", "seller")
	f.verifiedBuyer("buyer")
	f.verifiedBuyer("buyer2")
	empty := decode[cataloguePage](t, f.request("", "GET", "/api/auctions", nil, 200))
	if empty.Items == nil || len(empty.Items) != 0 || empty.HasMore {
		t.Fatalf("empty catalogue: %+v", empty)
	}
	dice := f.listing("owner", "Ivory Dice 100%", "dice")
	books := f.listing("owner", "Game book", "books")
	early := f.draft("owner", dice.ID, 2500)
	later := f.draft("owner", books.ID, 4900)
	later = decode[sellerAuction](t, f.request("owner", "PATCH", auctionPath(later.ID), map[string]int{"duration_seconds": 3600}, 200))
	f.request("owner", "POST", auctionPath(early.ID)+"/publish", publication{ExpectedRevision: early.UpdatedAt}, 200)
	f.request("owner", "POST", auctionPath(later.ID)+"/publish", publication{ExpectedRevision: later.UpdatedAt}, 200)
	checkStatus(t, f.bid("buyer", early.ID, "public-first-key", 5600), 201)
	checkStatus(t, f.bid("buyer2", early.ID, "public-second-key", 6000), 201)

	draft := f.draft("owner", dice.ID, 100)
	f.request("", "GET", auctionPath(draft.ID), nil, 404)
	f.request("", "GET", auctionPath(draft.ID)+"/images/0", nil, 404)
	f.request("owner", "POST", auctionPath(draft.ID)+"/cancel", nil, 200)
	f.request("", "GET", auctionPath(draft.ID), nil, 404)
	cancelled := f.draft("owner", f.listing("owner", "Cancelled lot", "dice").ID, 100)
	f.request("owner", "POST", auctionPath(cancelled.ID)+"/publish", publication{ExpectedRevision: cancelled.UpdatedAt}, 200)
	f.request("owner", "POST", auctionPath(cancelled.ID)+"/cancel", nil, 200)
	cancelledView := decode[publicDetail](t, f.request("", "GET", auctionPath(cancelled.ID), nil, 200))
	if cancelledView.Status != "cancelled" || cancelledView.BiddingOpen || cancelledView.Result != nil {
		t.Fatalf("unexpected cancelled detail: %+v", cancelledView)
	}

	expired := f.draft("owner", f.listing("owner", "Expired lot", "dice").ID, 100)
	f.expire(expired.ID)
	expiredView := decode[publicDetail](t, f.request("", "GET", auctionPath(expired.ID), nil, 200))
	if expiredView.Status != "active" || expiredView.EffectiveStatus != "expired" ||
		expiredView.BiddingOpen || expiredView.Result != nil || expiredView.ServerTime.Before(expiredView.EndsAt) {
		t.Fatalf("unexpected expired detail: %+v", expiredView)
	}
	errorCode(t, f.request("owner", "PATCH", "/api/listings/"+httpapi.IDString(expired.ListingID),
		map[string]string{"title": "Still locked"}, 409), "listing_locked")
	ended := f.draft("owner", f.listing("owner", "Resolved lot", "dice").ID, 100)
	f.expire(ended.ID)
	f.exec("UPDATE auctions SET status = 'ended', closed_at = clock_timestamp() WHERE id = $1", ended.ID)
	f.exec("INSERT INTO auction_results (auction_id, outcome, resolved_at) VALUES ($1, 'unsold', clock_timestamp())", ended.ID)
	result := decode[publicDetail](t, f.request("", "GET", auctionPath(ended.ID), nil, 200))
	if result.Status != "ended" || result.BiddingOpen || result.Result == nil || result.Result.Outcome != "unsold" ||
		result.Result.FinalPrice != nil {
		t.Fatalf("unexpected ended detail: %+v", result)
	}

	hidden := f.draft("hidden", f.listing("hidden", "Hidden lot", "dice").ID, 100)
	f.request("hidden", "POST", auctionPath(hidden.ID)+"/publish", publication{ExpectedRevision: hidden.UpdatedAt}, 200)
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", hiddenOwner.Seller.StorefrontID)
	f.request("", "GET", auctionPath(hidden.ID), nil, 404)

	for _, tc := range []struct {
		query   string
		ids     []int64
		hasMore bool
	}{
		{"", []int64{later.ID, early.ID}, false},
		{"?sort=ending-soon", []int64{later.ID, early.ID}, false},
		{"?sort=price-asc", []int64{later.ID, early.ID}, false},
		{"?sort=price-desc", []int64{early.ID, later.ID}, false},
		{"?sort=most-bids", []int64{early.ID, later.ID}, false},
		{"?sort=price-desc&limit=1", []int64{early.ID}, true},
		{"?sort=price-desc&limit=1&offset=1", []int64{later.ID}, false},
		{"?category_id=" + httpapi.IDString(dice.CategoryID), []int64{early.ID}, false},
		{"?max_price_cents=5000", []int64{later.ID}, false},
		{"?min_price_cents=6000&max_price_cents=6000", []int64{early.ID}, false},
		{"?q=iVoRy%20dIcE", []int64{early.ID}, false},
		{"?q=%25", []int64{early.ID}, false},
	} {
		t.Run(tc.query, func(t *testing.T) {
			page := decode[cataloguePage](t, f.request("", "GET", "/api/auctions"+tc.query, nil, 200))
			if len(page.Items) != len(tc.ids) || page.HasMore != tc.hasMore {
				t.Fatalf("unexpected page: %+v", page)
			}
			for i, id := range tc.ids {
				item := page.Items[i]
				if item.ID != id || !item.BiddingOpen || item.Status != "active" || !item.ServerTime.Before(item.EndsAt) {
					t.Fatalf("unexpected item at %d: %+v", i, item)
				}
			}
		})
	}
	withoutBid := decode[publicDetail](t, f.request("", "GET", auctionPath(later.ID), nil, 200))
	if withoutBid.HighestBid != nil || withoutBid.BidCount != 0 || withoutBid.StartingPrice != 4900 ||
		withoutBid.Listing.Images == nil || len(withoutBid.Listing.Images) != 0 {
		t.Fatalf("incorrect no-bid detail: %+v", withoutBid)
	}
	response := f.request("buyer", "GET", auctionPath(early.ID), nil, 200)
	withBid := decode[publicDetail](t, response)
	if withBid.HighestBid == nil || *withBid.HighestBid != 6000 || withBid.BidCount != 2 || withBid.StartingPrice != 2500 {
		t.Fatalf("incorrect aggregate bid data: %+v", withBid)
	}
	for _, private := range []string{"storage_key", "bidder", "winning_bid_id", "idempotency_key", "example.test", "actor_user_id"} {
		if strings.Contains(response.Body.String(), private) {
			t.Fatalf("public detail exposed %q", private)
		}
	}
}

func (f *fixture) upload(actor string, listingID int64, shade uint8) (marketplace.ListingImage, []byte) {
	f.t.Helper()
	var photo bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 3, 3))
	img.SetGray(1, 1, color.Gray{Y: shade})
	if err := png.Encode(&photo, img); err != nil {
		f.t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("image", "photo.png")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := part.Write(photo.Bytes()); err != nil {
		f.t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/listings/"+httpapi.IDString(listingID)+"/images", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.AddCookie(f.cookies[actor])
	response := httptest.NewRecorder()
	f.site.ServeHTTP(response, req)
	checkStatus(f.t, response, 201)
	return decode[marketplace.ListingImage](f.t, response), photo.Bytes()
}

func TestPublishedImagesOutliveListingChanges(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	f.register("buyer", "buyer")
	listing := f.listing("owner", "Original lot", "dice")
	first, firstBytes := f.upload("owner", listing.ID, 50)
	second, secondBytes := f.upload("owner", listing.ID, 220)
	listingPath := "/api/listings/" + httpapi.IDString(listing.ID)
	f.request("owner", "PUT", listingPath+"/images/order",
		map[string][]string{"image_ids": {httpapi.IDString(second.ID), httpapi.IDString(first.ID)}}, 200)
	f.request("", "GET", first.URL, nil, 401)
	f.request("buyer", "GET", first.URL, nil, 403)
	f.request("owner", "GET", first.URL, nil, 200)
	draft := f.draft("owner", listing.ID, 2500)
	path := auctionPath(draft.ID)
	f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200)

	history := decode[publicDetail](t, f.request("", "GET", path, nil, 200))
	if history.Listing.Title != "Original lot" || history.Listing.Description != "Original description." ||
		history.Listing.Condition != "good" || history.Listing.Version != 1 || !history.Listing.IsBundle ||
		history.Listing.CategoryID != listing.CategoryID || history.Listing.CategoryName != "Dice" ||
		history.Listing.City == nil || *history.Listing.City != "Astana" ||
		history.Storefront.ID != owner.Seller.StorefrontID || history.Storefront.Name != "owner games" ||
		len(history.Listing.Images) != 2 || history.Listing.Images[0] != (publicImage{0, path + "/images/0"}) ||
		history.Listing.Images[1] != (publicImage{1, path + "/images/1"}) {
		t.Fatalf("unexpected publication snapshot: %+v", history)
	}
	f.request("", "GET", path+"/images/2", nil, 404)
	f.request("", "GET", path+"/images/00", nil, 404)
	f.request("", "GET", path+"/images/%2e%2e%2Fprivate.png", nil, 404)
	served := f.request("", "GET", path+"/images/0", nil, 200)
	if !bytes.Equal(served.Body.Bytes(), secondBytes) || served.Header().Get("Content-Type") != "image/png" ||
		served.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("incorrect snapshot image response: %v", served.Header())
	}
	if res := f.request("", "HEAD", path+"/images/0", nil, 200); res.Body.Len() != 0 {
		t.Fatal("HEAD returned image bytes")
	}

	f.request("owner", "POST", path+"/cancel", nil, 200)
	f.request("owner", "PATCH", listingPath, map[string]string{"title": "Updated lot", "description": "New description."}, 200)
	f.request("owner", "DELETE", listingPath+"/images/"+httpapi.IDString(second.ID), nil, 204)
	f.request("owner", "GET", second.URL, nil, 404)
	_, thirdBytes := f.upload("owner", listing.ID, 100)
	newDraft := f.draft("owner", listing.ID, 3500)
	newPath := auctionPath(newDraft.ID)
	f.request("owner", "POST", newPath+"/publish", publication{ExpectedRevision: newDraft.UpdatedAt}, 200)
	newAuction := decode[publicDetail](t, f.request("", "GET", newPath, nil, 200))
	if newAuction.Listing.Title != "Updated lot" || newAuction.Listing.Description != "New description." ||
		newAuction.StartingPrice != 3500 || len(newAuction.Listing.Images) != 2 {
		t.Fatalf("new auction failed to capture fresh snapshot: %+v", newAuction)
	}
	historical := decode[publicDetail](t, f.request("", "GET", path, nil, 200))
	if historical.Status != "cancelled" || historical.Listing.Title != history.Listing.Title ||
		historical.Listing.Description != history.Listing.Description || historical.StartingPrice != 2500 {
		t.Fatalf("published history changed: %+v", historical)
	}
	for endpoint, want := range map[string][]byte{
		path + "/images/0": secondBytes, path + "/images/1": firstBytes,
		newPath + "/images/0": firstBytes, newPath + "/images/1": thirdBytes,
	} {
		if res := f.request("", "GET", endpoint, nil, 200); !bytes.Equal(want, res.Body.Bytes()) {
			t.Errorf("%s returned different image bytes", endpoint)
		}
	}

	var key string
	if err := f.db.QueryRow(t.Context(), "SELECT listing_snapshot->'images'->0->>'storage_key' FROM auctions WHERE id = $1",
		draft.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err := f.files.Delete(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	f.request("", "GET", path+"/images/0", nil, 404)
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("", "GET", path, nil, 404)
	f.request("", "GET", path+"/images/1", nil, 404)
	f.request("", "GET", newPath+"/images/0", nil, 404)
}
