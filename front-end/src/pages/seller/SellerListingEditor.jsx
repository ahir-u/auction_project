import { useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { SellerError } from "./SellerMarketplace";
import { editedFields, useMarketplace, useMarketplaceResource } from "../../hooks/useMarketplace";

const conditions = {
  new: "New",
  like_new: "Like new",
  good: "Good",
  fair: "Fair",
  poor: "Poor",
};
const blankListing = {
  title: "",
  description: "",
  category_id: "",
  item_condition: "good",
  is_bundle: false,
  city: "",
};

function listingFields(listing) {
  if (!listing) return blankListing;
  return {
    title: listing.title,
    description: listing.description,
    category_id: listing.category_id,
    item_condition: listing.item_condition,
    is_bundle: listing.is_bundle,
    city: listing.city ?? "",
  };
}

export default function SellerListingEditor({ creating = false }) {
  const { id } = useParams();
  const path = creating ? null : `/api/listings/${encodeURIComponent(id)}`;
  const listing = useMarketplaceResource(path);
  const categories = useMarketplaceResource("/api/categories");
  const issue = listing.error ? listing : categories;
  const loading = listing.loading || categories.loading;

  return (
    <>
      <header className="seller-marketplace__heading">
        <h1>{creating ? "Create listing" : "Edit listing"}</h1>
        <Link to="/seller/listings">Back to listings</Link>
      </header>
      {loading && <p role="status">Loading listing details…</p>}
      {issue.error && <SellerError message={issue.error} retry={issue.retry} />}
      {!loading && !issue.error && (
        <ListingEditor key={path ?? "new"} path={path} original={listing.data} categories={categories.data} />
      )}
    </>
  );
}

function ListingEditor({ path, original, categories }) {
  const { state } = useLocation();
  const navigate = useNavigate();
  const request = useMarketplace();
  const [listing, setListing] = useState(original);
  const [fields, setFields] = useState(() => listingFields(original));
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const justCreated = state?.listingCreated && original?.images.length === 0;
  const [message, setMessage] = useState(justCreated ? "Listing created. You can now add photos." : "");
  const editable = !listing || listing.can_edit;
  const images = listing?.images ?? [];
  const changes = listing ? editedFields(fields, listingFields(listing)) : fields;
  const hasChanges = Object.keys(changes).length > 0;

  function changeField(event) {
    const { name, value } = event.target;
    setFields((previous) => ({ ...previous, [name]: name === "is_bundle" ? value === "true" : value }));
  }

  async function changeListing(progress, success, operation) {
    setBusy(progress);
    setError("");
    setMessage("");
    try {
      await operation();
      setMessage(success);
    } catch (failure) {
      setError(failure.message);
    } finally {
      setBusy("");
    }
  }

  function save(event) {
    event.preventDefault();
    if (!hasChanges) return;
    void changeListing("Saving listing…", "Listing saved.", async () => {
      const saved = await request(path ?? "/api/listings", { method: path ? "PATCH" : "POST", data: changes });
      if (!path) {
        navigate(`/seller/listings/${saved.id}`, { replace: true, state: { listingCreated: true } });
        return;
      }
      setListing(saved);
      setFields(listingFields(saved));
    });
  }

  function upload(event) {
    const files = Array.from(event.target.files);
    event.target.value = "";
    if (files.length === 0) return;
    if (files.length + images.length > 5) {
      setMessage("");
      setError("A listing can have at most five images.");
      return;
    }
    void changeListing("Uploading photos…", files.length === 1 ? "Photo uploaded." : "Photos uploaded.", async () => {
      let uploaded = 0;
      for (const file of files) {
        const data = new FormData();
        data.set("image", file);
        try {
          const photo = await request(`${path}/images`, { method: "POST", data });
          setListing((previous) => ({ ...previous, images: [...previous.images, photo] }));
          uploaded += 1;
        } catch (failure) {
          if (uploaded === 0) throw failure;
          throw new Error(`${uploaded} of ${files.length} photos uploaded. ${failure.message}`);
        }
      }
    });
  }

  function moveImage(index, direction) {
    const next = index + direction;
    const order = images.map((image) => image.id);
    [order[index], order[next]] = [order[next], order[index]];
    void changeListing("Saving photo order…", "Photo order saved.", async () => {
      const sorted = await request(`${path}/images/order`, { method: "PUT", data: { image_ids: order } });
      setListing((previous) => ({ ...previous, images: sorted }));
    });
  }

  function deleteImage(imageId) {
    void changeListing("Deleting photo…", "Photo deleted.", async () => {
      await request(`${path}/images/${imageId}`, { method: "DELETE" });
      setListing((previous) => ({
        ...previous,
        images: previous.images.filter((image) => image.id !== imageId)
          .map((image, display_order) => ({ ...image, display_order })),
      }));
    });
  }

  function deleteListing() {
    if (!window.confirm(`Delete “${listing.title}” and its photos?`)) return;
    void changeListing("Deleting listing…", "", async () => {
      await request(path, { method: "DELETE" });
      navigate("/seller/listings", { replace: true, state: { listingDeleted: true } });
    });
  }

  return (
    <>
      {!editable && <p>Listing details and photos are locked while an auction is active or the lot is reserved or sold.</p>}
      {categories.length === 0 && <SellerError message="Categories have not been initialized." />}
      <form className="seller-marketplace__panel" onSubmit={save}>
        <fieldset disabled={!editable || Boolean(busy)} className="seller-marketplace__fields">
          <label>
            Title
            <input name="title" value={fields.title} onChange={changeField} required minLength={3} maxLength={200} />
          </label>
          <label>
            Description
            <textarea name="description" value={fields.description} onChange={changeField} required maxLength={5000} rows={5} />
          </label>
          <div className="seller-marketplace__columns">
            <label>
              Category
              <select name="category_id" value={fields.category_id} onChange={changeField} required>
                <option value="">Choose a category</option>
                {categories.map((category) => <option key={category.id} value={category.id}>{category.name}</option>)}
              </select>
            </label>
            <label>
              Item condition
              <select name="item_condition" value={fields.item_condition} onChange={changeField}>
                {Object.entries(conditions).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
              </select>
            </label>
            <label>
              Lot type
              <select name="is_bundle" value={String(fields.is_bundle)} onChange={changeField}>
                <option value="false">Single item</option>
                <option value="true">Bundle</option>
              </select>
            </label>
            <label>
              City
              <input name="city" value={fields.city} onChange={changeField} maxLength={120} />
            </label>
          </div>
          {editable && <button className="btn btn--primary" type="submit" disabled={categories.length === 0 || !hasChanges}>{listing ? "Save listing" : "Create listing"}</button>}
        </fieldset>
      </form>

      {listing && (
        <section className="seller-marketplace__panel" aria-labelledby="listing-photos">
          <h2 id="listing-photos">Photos <span>({images.length}/5)</span></h2>
          {editable && images.length < 5 && (
            <label className="seller-marketplace__upload">
              Add photos
              <small>Still JPEG, PNG or WebP. Up to 5 MiB each.</small>
              <input type="file" multiple accept="image/jpeg,image/png,image/webp" disabled={Boolean(busy)} onChange={upload} />
            </label>
          )}
          {images.length > 0 && (
            <ol className="seller-marketplace__photos">
              {images.map((image, index) => (
                <li key={image.id}>
                  <img src={image.url} alt={`Listing photo ${index + 1}`} />
                  {editable && (
                    <div className="seller-marketplace__photo-actions">
                      <button type="button" aria-label={`Move photo ${index + 1} earlier`} onClick={() => moveImage(index, -1)} disabled={Boolean(busy) || index === 0}>Move earlier</button>
                      <button type="button" aria-label={`Move photo ${index + 1} later`} onClick={() => moveImage(index, 1)} disabled={Boolean(busy) || index === images.length - 1}>Move later</button>
                      <button type="button" aria-label={`Delete photo ${index + 1}`} onClick={() => deleteImage(image.id)} disabled={Boolean(busy)}>Delete</button>
                    </div>
                  )}
                </li>
              ))}
            </ol>
          )}
          {!images.length && <p>No photos yet.</p>}
        </section>
      )}
      <div className="seller-marketplace__feedback">
        {error && <SellerError message={error} />}
        {(busy || message) && <p role="status">{busy || message}</p>}
        {listing?.can_delete && <button className="btn btn--ghost" type="button" onClick={deleteListing} disabled={Boolean(busy)}>Delete listing</button>}
      </div>
    </>
  );
}
