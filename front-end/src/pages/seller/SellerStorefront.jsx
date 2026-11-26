import { useState } from "react";
import { useAuth } from "../../context/AuthContext";
import { SellerError } from "./SellerMarketplace";
import { editedFields, useMarketplace, useMarketplaceResource } from "../../hooks/useMarketplace";

export default function SellerStorefront() {
  const { user } = useAuth();
  const owner = user.seller.role === "owner";
  const path = owner ? `/api/storefronts/${user.seller.storefront_id}` : null;
  const storefront = useMarketplaceResource(path);

  return (
    <>
      <header className="seller-marketplace__heading"><h1>Storefront settings</h1></header>
      {!owner && <SellerError message="Only the storefront owner can edit its profile." />}
      {storefront.loading && <p role="status">Loading storefront…</p>}
      {storefront.error && <SellerError message={storefront.error} retry={storefront.retry} />}
      {storefront.data && <StorefrontForm key={storefront.data.id} path={path} profile={storefront.data} />}
    </>
  );
}

function fieldsFrom(profile) {
  return {
    name: profile.name,
    description: profile.description ?? "",
    city: profile.city ?? "",
    address: profile.address ?? "",
    instagram_url: profile.instagram_url ?? "",
  };
}

function StorefrontForm({ path, profile }) {
  const request = useMarketplace();
  const { refreshSession } = useAuth();
  const [original, setOriginal] = useState(() => fieldsFrom(profile));
  const [fields, setFields] = useState(original);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const changes = editedFields(fields, original);
  const hasChanges = Object.keys(changes).length > 0;

  function changeField(event) {
    const { name, value } = event.target;
    setFields((previous) => ({ ...previous, [name]: value }));
    setSaved(false);
  }

  async function save(event) {
    event.preventDefault();
    if (!hasChanges) return;
    setSaving(true);
    setError("");
    setSaved(false);
    try {
      const updated = await request(path, { method: "PATCH", data: changes });
      const savedFields = fieldsFrom(updated);
      setOriginal(savedFields);
      setFields(savedFields);
      setSaved(true);
      await refreshSession();
    } catch (failure) {
      setError(failure.message);
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="seller-marketplace__panel" onSubmit={save}>
      <fieldset className="seller-marketplace__fields" disabled={saving}>
        <label>
          Storefront name
          <input name="name" value={fields.name} onChange={changeField} required minLength={2} maxLength={120} />
        </label>
        <label>
          Description
          <textarea name="description" value={fields.description} onChange={changeField} maxLength={5000} rows={5} />
        </label>
        <div className="seller-marketplace__columns">
          <label>
            City
            <input name="city" value={fields.city} onChange={changeField} maxLength={120} />
          </label>
          <label>
            Public shop address
            <input name="address" value={fields.address} onChange={changeField} maxLength={300} />
          </label>
        </div>
        <label>
          Instagram URL
          <input name="instagram_url" type="url" value={fields.instagram_url} onChange={changeField} maxLength={500} placeholder="https://www.instagram.com/yourshop/" />
        </label>
        <button className="btn btn--primary" type="submit" disabled={!hasChanges}>Save storefront</button>
      </fieldset>
      {error && <SellerError message={error} />}
      {(saving || saved) && <p role="status">{saving ? "Saving storefront…" : "Storefront saved."}</p>}
    </form>
  );
}
