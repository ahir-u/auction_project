# Marketplace API

Marketplace requests use relative same-origin URLs and the existing [session cookie](authentication.md). All IDs are positive decimal strings, including category IDs in JSON and image IDs used to reorder photos. Timestamps are ISO 8601. Seller responses carry `Cache-Control: no-store`.

| Method and path | Access and request | Success |
| --- | --- | --- |
| `GET /api/categories` | Public | `200`, array of categories |
| `GET /api/storefronts/{id}` | Public, active storefront | `200`, storefront profile |
| `PATCH /api/storefronts/{id}` | Active owner, JSON with profile fields | `200`, updated profile |
| `GET /api/seller/listings` | Active seller | `200`, array of manageable listings, newest first |
| `POST /api/listings` | Active seller, JSON listing fields | `201`, listing and `Location` header |
| `GET /api/listings/{id}` | Active seller with listing access | `200`, listing |
| `PATCH /api/listings/{id}` | Active seller with listing access, JSON with listing fields | `200`, updated listing |
| `DELETE /api/listings/{id}` | Active seller with listing access | `204` |
| `POST /api/listings/{id}/images` | Active seller with listing access, multipart field `image` | `201`, image metadata and `Location` header |
| `GET /api/images/{id}` | Active seller with listing access | `200`, image bytes |
| `DELETE /api/listings/{id}/images/{imageId}` | Active seller with listing access | `204` |
| `PUT /api/listings/{id}/images/order` | Active seller with listing access, JSON with `image_ids` | `200`, array of image metadata sorted by display order |

## Categories

Run the repeatable seed after applying the existing migrations.

```sh
docker compose run --rm --build backend /usr/local/bin/auction-backend seed-categories
```

With a standalone Go environment, use `go run . seed-categories` from `backend/` with the usual `PG*` database settings. The command inserts or updates the names for the five existing catalogue slugs. It preserves their IDs and any other category rows. A database without categories returns an empty array.

```json
[
  { "id": "1", "name": "Books", "slug": "books" },
  { "id": "2", "name": "Figurines", "slug": "figurines" },
  { "id": "3", "name": "Board Games", "slug": "boardgames" },
  { "id": "4", "name": "Dice", "slug": "dice" },
  { "id": "5", "name": "Other", "slug": "other" }
]
```

Use the returned IDs for writes. The slugs match the frontend category filters and navigation.

## Storefronts

The GET and PATCH response contains these public fields.

```json
{
  "id": "4",
  "name": "Dice House",
  "description": "Independent tabletop shop",
  "city": "Astana",
  "address": null,
  "instagram_url": "https://www.instagram.com/dicehouse/"
}
```

PATCH accepts any subset of `name`, `description`, `city`, `address`, and `instagram_url`. The name must have 2–120 trimmed characters. Description allows up to 5,000 characters, city 120, address 300, and Instagram URL 500. Optional strings accept null or a blank value to clear the field. Instagram URLs must use HTTPS on `instagram.com` or `www.instagram.com`. The address is the public shop address. Suspended storefronts return `404` on public reads. The public response excludes account details, seller roles, and membership information.

## Listings

Example creation request

```json
{
  "title": "Two cooperative board games",
  "description": "Complete games, sold together as one lot.",
  "category_id": "3",
  "item_condition": "good",
  "is_bundle": true,
  "city": "Astana"
}
```

Title is required and must have 3–200 trimmed characters. Description is required and must have 1–5,000 trimmed characters. Use an existing category ID and one of `new`, `like_new`, `good`, `fair`, or `poor` for condition. The bundle flag defaults to false. City is optional and supports up to 120 characters. Blank or null clears city. Each listing is one indivisible lot.

A single listing response has this shape. The seller list returns an array of these objects, and a listing without photos returns `"images": []`.

```json
{
  "id": "42",
  "storefront_id": "4",
  "created_by_seller_id": "13",
  "category_id": "3",
  "title": "Two cooperative board games",
  "description": "Complete games, sold together as one lot.",
  "item_condition": "good",
  "is_bundle": true,
  "city": "Astana",
  "sale_state": "available",
  "created_at": "2026-11-26T13:00:00Z",
  "updated_at": "2026-11-26T13:00:00Z",
  "can_edit": true,
  "can_delete": true,
  "images": [
    { "id": "81", "url": "/api/images/81", "display_order": 0 }
  ]
}
```

PATCH accepts any subset of the creation fields and preserves omitted values. For example, `{"item_condition":"like_new","city":null}` updates condition and clears city. The server assigns storefront and author from the session and uses the database default of `available`. Listing creation leaves the auction tables untouched. Unknown fields, including sale state and ownership fields in write requests, are rejected. JSON requests require a single object of at most 64 KiB.

### Authorization and lifecycle

Owners can manage their storefront's listings, including employee-created listings. Employees can manage listings they created in their current storefront. An active user, membership, and storefront are required. The existing email verification policy applies, so an active unverified seller can use this API. The listing and image detail routes serve the seller workspace. Public auction features read their own [published snapshot data](auctions.md).

Every listing and image mutation rechecks the active seller and storefront membership inside the transaction. For an existing listing, the transaction locks its row before checking for an active auction, changing metadata, or changing images. Auction publication and finalization must acquire the listing lock before locking the auction row. A listing with an active auction or a reserved or sold lot is read-only. Deletion also requires zero auctions of any status, including drafts. When deletion is allowed, the transaction explicitly deletes favorites and current image metadata before deleting the listing. Foreign keys protect remaining dependencies. `can_edit` and `can_delete` indicate the last read's lifecycle eligibility. The server rechecks it on write.

### Errors

```json
{
  "error": {
    "code": "listing_locked",
    "message": "Listings with an active auction or a reserved or sold lot cannot be changed."
  }
}
```

| Status | Codes and meaning |
| --- | --- |
| `400` | `invalid_request`, `invalid_category` for invalid input, including incomplete, duplicate, or foreign IDs in a photo order |
| `401` | `authentication_required` for a missing, expired, revoked, or suspended user session |
| `403` | `permission_denied` for a buyer, disabled membership, suspended storefront, or a storefront edit by someone other than its active owner. The same-origin guard can return `cross_origin_denied` |
| `404` | `not_found` for absent listings, storefronts, and photos, or listings and photos outside the seller's scope |
| `409` | `listing_locked` for an active auction or reserved/sold lot, `listing_in_use` for auction history or a protected dependency, `image_limit` for a sixth photo |
| `413` | `body_too_large` for an oversized HTTP request, `image_too_large` for a file over 5 MiB |
| `415` | `invalid_image` for an unsupported or malformed image |
| `422` | `image_dimensions` for a photo beyond either dimension limit |
| `500` | `internal_error` for unexpected database or storage failures |
| `503` | `auth_unavailable` if the authentication database check fails temporarily |

## Listing photos

Send one still JPEG, PNG, or WebP file per multipart request in the `image` field. Filenames and the part's content type do not determine format. The server reads the actual format and dimensions, caps either axis at 4,096 pixels and the total at 12 million pixels, and decodes the image before saving. The file limit is 5 MiB. The whole multipart body may use another 64 KiB for framing. A listing can have up to five images. An upload appends a photo to the current order.

```sh
curl -b cookies.txt -F 'image=@photo.png' http://localhost:5173/api/listings/42/images
```

```json
{ "id": "81", "url": "/api/images/81", "display_order": 0 }
```

The order request lists every current image ID exactly once, in the desired order, including `[]` for a listing with no photos.

```json
{ "image_ids": ["82", "81"] }
```

Image order starts at zero. Deletion compacts the remaining order in the same transaction. The listing row lock serializes uploads, deletions, and reorder requests. An image URL serves the stored bytes with the actual image `Content-Type`, `X-Content-Type-Options: nosniff`, and private session authorization. URLs and image metadata contain no storage paths. Animated PNG and WebP are rejected. Original embedded image metadata is retained.

## Local storage and consistency

Compose mounts the `listing_images` named volume at `LISTING_IMAGE_STORAGE_DIR`, which defaults to `/var/lib/auction/listing-images` in the container. Standalone Go defaults to `./var/listing-images` relative to its working directory. Use a dedicated writable directory. The same Compose project's volume keeps images across container restart, rebuild, and recreation. Retain the PostgreSQL and image volumes together when backing up the development project.

The backend generates immutable opaque keys with a format extension. It creates files exclusively inside its storage root and stores only keys and ordering metadata in PostgreSQL. The upload writes the file before inserting its metadata and cleans up after an insert failure or a definitive rollback. If the commit acknowledgement is lost, it keeps the file because the image row may already be committed. Deletions unlink eligible files after commit. A crash between operations or an unlink failure can leave an unreferenced file. The upload syncs the file and its directory before committing metadata. Storage failures can still require restoring both stores.

When removing photo metadata from a listing with any published snapshot, the backend retains its files conservatively. A published snapshot freezes the key of each photo it used. The public auction image handler applies auction visibility, resolves the key from that immutable snapshot, and opens it through the same storage interface. Object storage can use the same keys and replace the local adapter. Copy the files under those keys before switching adapters, including files held for snapshots.

## Verification

From `backend/`, set `MARKETPLACE_TEST_POSTGRES=1` and the appropriate `PG*` connection settings for a disposable database. Run `go test -race -count=1 ./...`. Marketplace tests apply migrations to isolated temporary schemas and use temporary filesystem roots. Use `AUTH_TEST_POSTGRES=1` to include the existing PostgreSQL authentication tests.

For the browser flow, start the full stack and seed categories. Sign up or log in as a seller, open **Account**, and choose **My listings**. Create a listing, upload two photos, move the second earlier, change the description, and reload. Verify that the order and details persist. Edit the storefront profile and try deleting a photo and an unused listing. In a separate buyer session, visit `/seller/listings` and check that access is refused. Confirm Mailpit email verification using the existing authentication workflow and publish an auction to verify its public photos. To verify persistence, recreate only the backend with `docker compose up -d --force-recreate --no-deps --wait backend` and reload a listing with photos.
