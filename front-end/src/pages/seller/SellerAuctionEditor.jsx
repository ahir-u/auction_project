import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useMarketplace, useMarketplaceResource } from "../../hooks/useMarketplace";
import { centsInput, formatCents, parseTermCents, paymentLimitCents } from "../../utils/money";
import { SellerError } from "./SellerMarketplace";
import { auctionStatus } from "./auctionStatus";
import StartAuction from "./startAuction/StartAuction";

const presets = { 86400: "24 hours", 259200: "3 days", 604800: "7 days" };
const dateTime = new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" });

function durationText(seconds) {
  return presets[seconds] ?? `${seconds.toLocaleString()} seconds`;
}

function draftFields(auction) {
  return {
    listing: auction?.listing_id ?? "",
    price: auction ? centsInput(auction.starting_price_cents) : "",
    increment: auction?.minimum_increment_cents ? centsInput(auction.minimum_increment_cents) : "",
    duration: auction?.duration_seconds ?? 86400,
  };
}

export default function SellerAuctionEditor({ creating = false }) {
  const { id } = useParams();
  const auction = useMarketplaceResource(creating ? null : `/api/seller/auctions/${encodeURIComponent(id)}`);
  const listings = useMarketplaceResource(creating ? "/api/seller/listings" : null);
  const resource = creating ? listings : auction;
  const title = creating ? "Start an auction" : auction.data?.listing_title ?? "Auction details";

  useEffect(() => {
    document.title = `${title} · Midas Touch`;
  }, [title]);
  return (
    <>
      <h1 className="dashboard-title">{title}</h1>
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
  const [fields, setFields] = useState(() => draftFields(original));
  const [needsRefresh, setNeedsRefresh] = useState(false);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState(null);
  const editable = !auction || auction.status === "draft";
  const currency = auction?.currency_code ?? "USD";
  const draftListing = useMarketplaceResource(auction?.status === "draft" ? `/api/listings/${auction.listing_id}` : null);
  const listing = draftListing.data ?? listings?.find((item) => item.id === fields.listing);
  const title = auction?.listing_title ?? listing?.title;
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

  async function refreshDraft() {
    setBusy(true);
    try {
      const latest = await request(`/api/seller/auctions/${auction.id}`);
      setAuction(latest);
      setFields(draftFields(latest));
      setNeedsRefresh(false);
      setFeedback({ message: latest.status === "draft"
        ? "Another tab changed this draft. Review the refreshed terms and confirm before publishing."
        : "Auction state refreshed." });
    } catch (error) {
      setFeedback({ error: error.message });
    } finally {
      setBusy(false);
    }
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
        setFields(draftFields(saved));
        setFeedback({ message });
      }
    } catch (error) {
      if (error.code === "stale_draft_revision") {
        setNeedsRefresh(true);
        await refreshDraft();
      } else {
        setFeedback({ error: error.message });
      }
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
    if (name === "publish" && auction.starting_price_cents + auction.minimum_increment_cents > paymentLimitCents) {
      setFeedback({ error: "The starting price plus one minimum increment must fit within the USD 10,000 auction limit." });
      return;
    }
    if (!window.confirm(confirmation)) return;
    const data = name === "publish" ? { expected_revision: auction.updated_at } : undefined;
    void run(`/api/auctions/${auction.id}/${name}`, { method: "POST", data }, message);
  }

  return (
    <>
      {auction && <p>Status <strong>{auctionStatus[auction.effective_status]}</strong></p>}
      {editable ? (
        <StartAuction fields={fields} listings={listings} listing={listing} title={title} price={price}
          increment={increment} currency={currency} durations={presets} durationLabel={durationText(fields.duration)}
          busy={busy || needsRefresh} clean={clean} onChange={change} onSubmit={save} />
      ) : (
        <p>{auction.starts_at ? "Published auction terms are fixed." : "This draft was discarded."}</p>
      )}

      {!editable && (
        <section className="seller-marketplace__panel" aria-labelledby="terms-heading">
          <h2 id="terms-heading">Auction terms</h2>
          <dl className="account-details">
            <div><dt>Format</dt><dd>English auction</dd></div>
            <div><dt>Starting price</dt><dd>{formatCents(auction.starting_price_cents, currency)}</dd></div>
            <div><dt>Minimum increment</dt><dd>{auction.minimum_increment_cents === null ? "—" : formatCents(auction.minimum_increment_cents, currency)}</dd></div>
            <div><dt>Duration</dt><dd>{durationText(auction.duration_seconds)}</dd></div>
            {auction.starts_at && <div><dt>Accepted bids</dt><dd>{auction.bid_count}</dd></div>}
            {auction.highest_bid_cents !== null && <div><dt>Highest bid</dt><dd>{formatCents(auction.highest_bid_cents, currency)}</dd></div>}
            {auction.result && (
              <div><dt>Result</dt><dd>{auction.result.outcome === "unsold" ? "Unsold"
                : `Winner selected · ${formatCents(auction.result.final_price_cents, currency)}`}</dd></div>
            )}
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
              {needsRefresh && (
                <button className="btn btn--ghost" type="button" disabled={busy} onClick={refreshDraft}>Refresh draft</button>
              )}
              <button className="btn btn--primary" type="button" disabled={busy || needsRefresh || !clean || !auction.can_publish}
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
      {!editable && <Link to="/seller/auctions">Back to auctions</Link>}
      {busy && <p role="status">Saving…</p>}
      {feedback?.error && <SellerError message={feedback.error} />}
      {feedback?.message && <p role="status">{feedback.message}</p>}
    </>
  );
}
