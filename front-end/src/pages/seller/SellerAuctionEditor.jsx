import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useMarketplace, useMarketplaceResource } from "../../hooks/useMarketplace";
import { centsInput, formatCents, parseTermCents } from "../../utils/money";
import { SellerError } from "./SellerMarketplace";
import { auctionStatus } from "./auctionStatus";

const presets = { 86400: "24 hours", 259200: "3 days", 604800: "7 days" };
const dateTime = new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" });

function durationText(seconds) {
  return presets[seconds] ?? `${seconds.toLocaleString()} seconds`;
}

export default function SellerAuctionEditor({ creating = false }) {
  const { id } = useParams();
  const auction = useMarketplaceResource(creating ? null : `/api/seller/auctions/${encodeURIComponent(id)}`);
  const listings = useMarketplaceResource(creating ? "/api/seller/listings" : null);
  const resource = creating ? listings : auction;
  return (
    <>
      <header className="seller-marketplace__heading">
        <h1>{creating ? "Create auction" : auction.data?.listing_title ?? "Auction details"}</h1>
        <Link className="btn btn--ghost" to="/seller/auctions">Back to auctions</Link>
      </header>
      {resource.loading && <p role="status">Loading {creating ? "eligible listings" : "auction"}…</p>}
      {resource.error && <SellerError message={resource.error} retry={resource.retry} />}
      {listings.data && (
        <AuctionEditor key="new" listings={listings.data.filter((listing) => listing.can_edit)} />
      )}
      {auction.data && <AuctionEditor key={auction.data.id} original={auction.data} />}
    </>
  );
}

function AuctionEditor({ original, listings }) {
  const request = useMarketplace();
  const navigate = useNavigate();
  const [auction, setAuction] = useState(original);
  const [fields, setFields] = useState(() => ({
    listing: original?.listing_id ?? "",
    price: original ? centsInput(original.starting_price_cents) : "",
    increment: original?.minimum_increment_cents ? centsInput(original.minimum_increment_cents) : "",
    duration: original?.duration_seconds ?? 86400,
  }));
  const [preview, setPreview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState(null);
  const editable = !auction || auction.status === "draft";
  const currency = auction?.currency_code ?? "USD";
  const title = auction?.listing_title ?? listings?.find((listing) => listing.id === fields.listing)?.title;
  const price = parseTermCents(fields.price);
  const increment = parseTermCents(fields.increment);
  const config = { starting_price_cents: price, minimum_increment_cents: increment, duration_seconds: fields.duration };
  const clean = auction && price === auction.starting_price_cents &&
    increment === auction.minimum_increment_cents && fields.duration === auction.duration_seconds;

  if (listings?.length === 0) {
    return <p>There are no eligible listings. <Link to="/seller/listings">Manage your listings</Link> or <Link to="/seller/listings/new">create one</Link>.</p>;
  }

  function change(field, value) {
    setFields((current) => ({ ...current, [field]: value }));
    setFeedback(null);
  }

  async function run(path, options, message) {
    setBusy(true);
    setFeedback(null);
    try {
      const saved = await request(path, options);
      if (!auction) {
        navigate(`/seller/auctions/${saved.id}`, { replace: true });
      } else {
        setAuction(saved);
        setFeedback({ message });
      }
    } catch (error) {
      setFeedback({ error: error.message });
    } finally {
      setBusy(false);
    }
  }

  function save(event) {
    event.preventDefault();
    if (!fields.listing || price === null || increment === null) {
      setFeedback({ error: "Choose a listing and enter USD amounts from $0.01 to $1,000,000.00 with up to two decimal places." });
      return;
    }
    if (auction) {
      run(`/api/auctions/${auction.id}`, { method: "PATCH", data: config }, "Draft saved.");
    } else {
      run("/api/auctions", { method: "POST", data: { ...config, format: "english", listing_id: fields.listing } }, "Draft saved.");
    }
  }

  function action(name, confirmation, message) {
    if (window.confirm(confirmation)) run(`/api/auctions/${auction.id}/${name}`, { method: "POST" }, message);
  }

  return (
    <>
      {auction && <p>Status <strong>{auctionStatus[auction.effective_status]}</strong></p>}
      {editable ? (
        <form className="seller-marketplace__panel" onSubmit={save}>
          <fieldset className="seller-marketplace__fields" disabled={busy}>
            <h2>English auction</h2>
            {!auction && (
              <label>
                Listing
                <select name="listing_id" required value={fields.listing} onChange={(e) => change("listing", e.target.value)}>
                  <option value="">Choose a listing</option>
                  {listings.map((listing) => <option key={listing.id} value={listing.id}>{listing.title}</option>)}
                </select>
              </label>
            )}
            <div className="seller-marketplace__columns">
              <label>Starting price (USD)
                <input required inputMode="decimal" maxLength={12} value={fields.price} onChange={(e) => change("price", e.target.value)} />
              </label>
              <label>Minimum increment (USD)
                <input required inputMode="decimal" maxLength={12} value={fields.increment} onChange={(e) => change("increment", e.target.value)} />
              </label>
              <label>Duration
                <select name="duration_seconds" value={fields.duration} onChange={(e) => change("duration", Number(e.target.value))}>
                  {!Object.hasOwn(presets, fields.duration) && <option value={fields.duration}>{durationText(fields.duration)}</option>}
                  {Object.entries(presets).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                </select>
              </label>
            </div>
            <div className="seller-marketplace__photo-actions">
              <button className="btn btn--primary" type="submit" disabled={clean}>Save draft</button>
              <button className="btn btn--ghost" type="button" aria-expanded={preview} onClick={() => setPreview((shown) => !shown)}>
                {preview ? "Hide preview" : "Preview terms"}
              </button>
            </div>
          </fieldset>
        </form>
      ) : (
        <p>{auction.starts_at ? "Published auction terms are fixed." : "This draft was discarded."}</p>
      )}

      {(preview || !editable) && (
        <section className="seller-marketplace__panel" aria-labelledby="terms-heading">
          <h2 id="terms-heading">{editable ? "Preview auction terms" : "Auction terms"}</h2>
          {editable && title && <p>{title}</p>}
          <dl className="account-details">
            <div><dt>Format</dt><dd>English auction</dd></div>
            <div><dt>Starting price</dt><dd>{price === null ? "—" : formatCents(price, currency)}</dd></div>
            <div><dt>Minimum increment</dt><dd>{increment === null ? "—" : formatCents(increment, currency)}</dd></div>
            <div><dt>Duration</dt><dd>{durationText(fields.duration)}</dd></div>
            {auction?.starts_at && <div><dt>Started</dt><dd>{dateTime.format(new Date(auction.starts_at))}</dd></div>}
            {auction?.ends_at && <div><dt>Deadline</dt><dd>{dateTime.format(new Date(auction.ends_at))}</dd></div>}
          </dl>
        </section>
      )}

      {auction && (
        <div className="seller-marketplace__feedback">
          {auction.status === "draft" && (
            <>
              <p>Publication starts the countdown immediately and fixes the auction terms and listing details.</p>
              {!auction.can_publish && <p>This listing is unavailable for publication.</p>}
              {auction.can_publish && !clean && <p>Save your changes before publishing.</p>}
              <button className="btn btn--primary" type="button" disabled={busy || !clean || !auction.can_publish}
                onClick={() => action("publish", "Publish now? The countdown will start immediately and the terms will be fixed.", "Auction published.")}>
                Publish auction
              </button>
            </>
          )}
          {auction.can_cancel && (
            <button className="btn btn--ghost" type="button" disabled={busy}
              onClick={() => action("cancel", editable ? "Discard this draft?" : "Cancel this published auction?", editable ? "Draft discarded." : "Auction cancelled.")}>
              {editable ? "Discard draft" : "Cancel auction"}
            </button>
          )}
          {auction.starts_at && <Link to={`/auction/${auction.id}`}>Open public auction</Link>}
        </div>
      )}
      {busy && <p role="status">Saving…</p>}
      {feedback?.error && <SellerError message={feedback.error} />}
      {feedback?.message && <p role="status">{feedback.message}</p>}
    </>
  );
}
