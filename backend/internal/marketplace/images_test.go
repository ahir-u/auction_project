package marketplace

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/textproto"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/ahir-u/auction_project/backend/internal/storage"
)

const tinyWebP = "UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoCAAIAAgA0JaACdLoAA5gA/vmTb/+QH/+QH/+QH/8gP+IXeyAwAA=="

func photoBytes(t *testing.T, format storage.Format) []byte {
	t.Helper()
	raster := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	var err error
	switch format {
	case storage.JPEG:
		err = jpeg.Encode(&buf, raster, nil)
	case storage.PNG:
		err = png.Encode(&buf, raster)
	case storage.WebP:
		var decoded []byte
		decoded, err = base64.StdEncoding.DecodeString(tinyWebP)
		buf.Write(decoded)
	default:
		t.Fatalf("unsupported fixture format %q", format)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *marketFixture) upload(actor, path string, image []byte, epilogue int) *httptest.ResponseRecorder {
	f.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="image"; filename="../../untrusted.txt"`},
		"Content-Type":        {"text/plain"},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	part.Write(image)
	if err := form.Close(); err != nil {
		f.t.Fatal(err)
	}
	body.Write(make([]byte, epilogue))
	req := httptest.NewRequest("POST", path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	if cookie := f.cookies[actor]; cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.mux.ServeHTTP(res, req)
	return res
}

func requireStatus(t *testing.T, res *httptest.ResponseRecorder, status int) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status = %d, want %d (%s)", res.Code, status, res.Body)
	}
}

func (f *marketFixture) createTestListing(actor string) (Listing, string) {
	f.t.Helper()
	listing := marketResponse[Listing](f.t, f.request(actor, "POST", "/api/listings", f.listingInput(), 201))
	return listing, "/api/listings/" + idString(listing.ID)
}

func TestValidateImage(t *testing.T) {
	for _, format := range []storage.Format{storage.JPEG, storage.PNG, storage.WebP} {
		t.Run(string(format), func(t *testing.T) {
			data := photoBytes(t, format)
			detected, err := validateImage(data)
			if err != nil || detected != format {
				t.Fatalf("format = %v, err = %v", detected, err)
			}
		})
	}
	pngData := photoBytes(t, storage.PNG)
	for _, size := range []image.Point{{X: 4097, Y: 1}, {X: 4096, Y: 4096}} {
		resized := slices.Clone(pngData)
		binary.BigEndian.PutUint32(resized[16:20], uint32(size.X))
		binary.BigEndian.PutUint32(resized[20:24], uint32(size.Y))
		binary.BigEndian.PutUint32(resized[29:33], crc32.ChecksumIEEE(resized[12:29]))
		if _, err := validateImage(resized); err != imageDimensions {
			t.Fatalf("dimensions %v: %v", size, err)
		}
	}
	truncatedWebP := photoBytes(t, storage.WebP)
	binary.LittleEndian.PutUint32(truncatedWebP[4:8], uint32(len(truncatedWebP)+4))
	animationChunk := []byte{0, 0, 0, 8, 'a', 'c', 'T', 'L', 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(animationChunk[16:20], crc32.ChecksumIEEE(animationChunk[4:16]))
	animatedPNG := slices.Insert(slices.Clone(pngData), 33, animationChunk...)
	for _, invalid := range [][]byte{[]byte("<svg/>"), pngData[:len(pngData)-10], photoBytes(t, storage.JPEG)[:100], truncatedWebP, animatedPNG} {
		if _, err := validateImage(invalid); err != invalidImage {
			t.Fatalf("invalid image returned %v", err)
		}
	}
}

func TestUploadRetrievalAndOrdering(t *testing.T) {
	f := newMarketFixture(t)
	owner := f.register("owner", "seller")
	employee := f.register("employee", "seller")
	f.register("outsider", "seller")
	f.register("buyer", "buyer")
	execMarketSQL(t, f.db, "UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id = $2", owner.Seller.StorefrontID, employee.ID)
	_, path := f.createTestListing("employee")
	data := photoBytes(t, storage.PNG)
	requireStatus(t, f.upload("", path+"/images", data, 0), 401)
	requireStatus(t, f.upload("buyer", path+"/images", data, 0), 403)
	requireStatus(t, f.upload("outsider", path+"/images", data, 0), 404)
	requireStatus(t, f.upload("employee", path+"/images", []byte("<svg/>"), 0), 415)
	requireStatus(t, f.upload("employee", path+"/images", data[:len(data)-10], 0), 415)
	requireStatus(t, f.upload("employee", path+"/images", make([]byte, (5<<20)+1), 0), 413)
	requireStatus(t, f.upload("employee", path+"/images", data, 6<<20), 413)
	one := f.upload("employee", path+"/images", data, 0)
	requireStatus(t, one, 201)
	first := marketResponse[ListingImage](t, one)
	two := f.upload("owner", path+"/images", photoBytes(t, storage.WebP), 0)
	requireStatus(t, two, 201)
	second := marketResponse[ListingImage](t, two)
	if first.DisplayOrder != 0 || second.DisplayOrder != 1 || first.URL != "/api/images/"+idString(first.ID) {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	resp := f.request("owner", "GET", first.URL, nil, 200)
	if !bytes.Equal(resp.Body.Bytes(), data) || resp.Header().Get("Content-Type") != "image/png" ||
		resp.Header().Get("X-Content-Type-Options") != "nosniff" || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected image response: %v", resp.Header())
	}
	f.request("", "GET", first.URL, nil, 401)
	f.request("buyer", "GET", first.URL, nil, 403)
	f.request("outsider", "GET", first.URL, nil, 404)
	f.request("employee", "GET", first.URL, nil, 200)
	current := marketResponse[Listing](t, f.request("owner", "GET", path, nil, 200))
	if len(current.Images) != 2 {
		t.Fatalf("listing photos: %+v", current.Images)
	}
	firstID, secondID := idString(first.ID), idString(second.ID)
	for _, invalid := range [][]string{nil, {firstID}, {firstID, firstID}, {secondID, "99999"}} {
		f.request("owner", "PUT", path+"/images/order", map[string]any{"image_ids": invalid}, 400)
	}
	ordered := marketResponse[[]ListingImage](t, f.request("owner", "PUT", path+"/images/order",
		map[string]any{"image_ids": []string{secondID, firstID}}, 200))
	if len(ordered) != 2 || ordered[0].ID != second.ID || ordered[0].DisplayOrder != 0 || ordered[1].ID != first.ID || ordered[1].DisplayOrder != 1 {
		t.Fatalf("wrong order: %+v", ordered)
	}
	f.request("employee", "DELETE", path+"/images/"+secondID, nil, 204)
	f.request("employee", "GET", second.URL, nil, 404)
	current = marketResponse[Listing](t, f.request("employee", "GET", path, nil, 200))
	if len(current.Images) != 1 || current.Images[0].ID != first.ID || current.Images[0].DisplayOrder != 0 {
		t.Fatalf("listing photos after removal: %+v", current.Images)
	}
	f.request("employee", "DELETE", path, nil, 204)
	assertStorageCount(t, f.directory, 0)
}

func TestConcurrentUploadLimit(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	_, path := f.createTestListing("owner")
	data := photoBytes(t, storage.JPEG)
	for range 4 {
		requireStatus(t, f.upload("owner", path+"/images", data, 0), 201)
	}
	start := make(chan struct{})
	statuses := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			statuses <- f.upload("owner", path+"/images", data, 0).Code
		}()
	}
	close(start)
	got := []int{<-statuses, <-statuses}
	slices.Sort(got)
	if !reflect.DeepEqual(got, []int{201, 409}) {
		t.Fatalf("competing upload statuses: %v", got)
	}
	listing := marketResponse[Listing](t, f.request("owner", "GET", path, nil, 200))
	if len(listing.Images) != 5 {
		t.Fatalf("listing has %d images", len(listing.Images))
	}
	assertStorageCount(t, f.directory, 5)
}

func TestUploadCleanupAfterWriteAndCommitFailure(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	_, path := f.createTestListing("owner")
	data := photoBytes(t, storage.PNG)
	execMarketSQL(t, f.db, `
		CREATE FUNCTION reject_image() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN RAISE EXCEPTION 'test image failure' USING ERRCODE = '23514'; END;
		$$;`)
	execMarketSQL(t, f.db, "CREATE TRIGGER reject_image_insert BEFORE INSERT ON listing_images FOR EACH ROW EXECUTE FUNCTION reject_image()")
	requireStatus(t, f.upload("owner", path+"/images", data, 0), 500)
	assertStorageCount(t, f.directory, 0)
	execMarketSQL(t, f.db, "DROP TRIGGER reject_image_insert ON listing_images")
	execMarketSQL(t, f.db, `
		CREATE CONSTRAINT TRIGGER reject_image_commit AFTER INSERT ON listing_images
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_image()`)
	requireStatus(t, f.upload("owner", path+"/images", data, 0), 500)
	assertStorageCount(t, f.directory, 0)
	listing := marketResponse[Listing](t, f.request("owner", "GET", path, nil, 200))
	if len(listing.Images) != 0 {
		t.Fatalf("failed uploads left metadata: %+v", listing.Images)
	}
}

func TestPhotoLifecycleAndHistoricalStorage(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	listing, path := f.createTestListing("owner")
	data := photoBytes(t, storage.PNG)
	res := f.upload("owner", path+"/images", data, 0)
	requireStatus(t, res, 201)
	photo := marketResponse[ListingImage](t, res)
	id := idString(photo.ID)
	var key string
	if err := f.db.QueryRow(context.Background(), "SELECT storage_key FROM listing_images WHERE id = $1", photo.ID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"reserved", "sold"} {
		execMarketSQL(t, f.db, "UPDATE listings SET sale_state = $1 WHERE id = $2", state, listing.ID)
		requireStatus(t, f.upload("owner", path+"/images", data, 0), 409)
		f.request("owner", "PUT", path+"/images/order", map[string]any{"image_ids": []string{id}}, 409)
		f.request("owner", "DELETE", path+"/images/"+id, nil, 409)
	}
	execMarketSQL(t, f.db, "UPDATE listings SET sale_state = 'available' WHERE id = $1", listing.ID)
	execMarketSQL(t, f.db, `
		INSERT INTO auctions (listing_id, status, starting_price_cents, minimum_increment_cents,
			duration_seconds, starts_at, ends_at, listing_snapshot)
		VALUES ($1, 'active', 100, 1, 3600, now(), now() + interval '1 hour',
			jsonb_build_object('version', 1, 'images', jsonb_build_array(jsonb_build_object('storage_key', $2::text, 'display_order', 0))))`, listing.ID, key)
	requireStatus(t, f.upload("owner", path+"/images", data, 0), 409)
	f.request("owner", "PUT", path+"/images/order", map[string]any{"image_ids": []string{id}}, 409)
	f.request("owner", "DELETE", path+"/images/"+id, nil, 409)
	execMarketSQL(t, f.db, "UPDATE auctions SET status = 'cancelled', closed_at = now() WHERE listing_id = $1", listing.ID)
	f.request("owner", "DELETE", path+"/images/"+id, nil, 204)
	f.request("owner", "GET", photo.URL, nil, 404)
	assertStorageCount(t, f.directory, 1)
	var snapshotKey string
	if err := f.db.QueryRow(context.Background(), "SELECT listing_snapshot #>> '{images,0,storage_key}' FROM auctions WHERE listing_id = $1", listing.ID).Scan(&snapshotKey); err != nil {
		t.Fatal(err)
	}
	object, err := f.files.Open(context.Background(), snapshotKey)
	if err != nil {
		t.Fatal(err)
	}
	defer object.Body.Close()
	body, err := io.ReadAll(object.Body)
	if err != nil || !bytes.Equal(body, data) {
		t.Fatalf("historical photo changed: %v", err)
	}
}

func assertStorageCount(t *testing.T, dir string, want int) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != want {
		t.Fatalf("storage contains %d files, want %d (%v)", len(files), want, err)
	}
}

func TestProtectedListingDeletionLeavesImagesIntact(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	listing, path := f.createTestListing("owner")
	data := photoBytes(t, storage.JPEG)
	res := f.upload("owner", path+"/images", data, 0)
	requireStatus(t, res, 201)
	photo := marketResponse[ListingImage](t, res)
	execMarketSQL(t, f.db, `
		CREATE TABLE protected_dependency (
			listing_id bigint REFERENCES listings (id) DEFERRABLE INITIALLY DEFERRED
		)`)
	execMarketSQL(t, f.db, "INSERT INTO protected_dependency (listing_id) VALUES ($1)", listing.ID)
	f.request("owner", "DELETE", path, nil, 409)
	assertStorageCount(t, f.directory, 1)
	got := f.request("owner", "GET", photo.URL, nil, 200)
	if !bytes.Equal(got.Body.Bytes(), data) {
		t.Fatal("deleting a protected listing changed its stored image")
	}
}
