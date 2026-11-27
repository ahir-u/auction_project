import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Sparkles } from "lucide-react";
import "./MyAuctions.css";
import { useMarketplaceResource } from "../../../hooks/useMarketplace";
import { formatCents } from "../../../utils/money";
import { formatDate, formatEndDate } from "../../../utils/time";
import { SellerError } from "../SellerMarketplace";
import { auctionStatus } from "../auctionStatus";

function Row({ auction }) {
  const { id, effective_status: status, result } = auction;
  const manage = `/seller/auctions/${id}`;
  const live = status === "active";

  return (
    <li className="my-row">
      <span className="my-row__thumb" style={{ "--tint": "var(--primary)" }}>
        <Sparkles size={22} aria-hidden="true" />
      </span>

      <span className="my-row__title">
        <Link to={manage}>{auction.listing_title}</Link>
        <small>English auction</small>
      </span>

      <span className="my-row__price">
        {formatCents(result?.final_price_cents ?? auction.highest_bid_cents ?? auction.starting_price_cents, auction.currency_code)}
        <small>{result?.outcome === "winner_selected" ? "Winning price" : auction.highest_bid_cents === null ? "Starting price" : "Highest bid"}</small>
        {auction.starts_at && <small>{auction.bid_count} {auction.bid_count === 1 ? "bid" : "bids"}</small>}
      </span>

      <span className="my-row__status">
        {live ? (
          <>
            <b className="my-row__live"><i aria-hidden="true" /> Live</b>
            <small>Ends {formatEndDate(auction.ends_at)}</small>
          </>
        ) : (
          <>
            <b>{result?.outcome === "winner_selected" ? "Winner selected"
              : result?.outcome === "unsold" ? "Unsold" : auctionStatus[status]}</b>
            <small>{formatDate(auction.closed_at ?? auction.ends_at ?? auction.created_at)}</small>
          </>
        )}
      </span>

      <span className="my-row__actions">
        <Link to={manage}>{status === "draft" ? "Edit draft" : "View auction"}</Link>
        {auction.starts_at && <Link to={`/auction/${id}`}>Public page</Link>}
      </span>
    </li>
  );
}

const empty = {
  live: "You have no live auctions right now.",
  drafts: "You have no auction drafts.",
  history: "You have no auction history yet.",
};

export default function MyAuctions() {
  const auctions = useMarketplaceResource("/api/seller/auctions");
  const [tab, setTab] = useState("live");
  useEffect(() => {
    document.title = "My auctions · Midas Touch";
  }, []);

  const items = auctions.data ?? [];
  const live = items.filter((item) => item.effective_status === "active")
    .sort((a, b) => Date.parse(a.ends_at) - Date.parse(b.ends_at));
  const drafts = items.filter((item) => item.status === "draft");
  const history = items.filter((item) => item.status !== "draft" && item.effective_status !== "active");
  const awaiting = history.filter((item) => item.effective_status === "expired").length;
  const rows = { live, drafts, history }[tab];

  const stats = [
    { label: "Live now", value: live.length },
    { label: "Drafts", value: drafts.length },
    { label: "Awaiting finalization", value: awaiting },
    { label: "Closed", value: history.length - awaiting },
  ];

  return (
    <div className="my-auctions">
      <div className="my-auctions__head">
        <h1 className="dashboard-title">My auctions</h1>
        <Link to="/seller/auctions/new" className="my-auctions__new">Start an auction</Link>
      </div>

      {auctions.loading && <p role="status">Loading auctions…</p>}
      {auctions.error && <SellerError message={auctions.error} retry={auctions.retry} />}
      {auctions.data && (
        <>
          <dl className="my-auctions__stats">
            {stats.map(({ label, value }) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>

          <div className="my-auctions__tabs" role="group" aria-label="Auction status">
            {[
              ["live", `Live (${live.length})`],
              ["drafts", `Drafts (${drafts.length})`],
              ["history", `History (${history.length})`],
            ].map(([id, label]) => (
              <button key={id} type="button" aria-pressed={tab === id}
                className={tab === id ? "is-active" : undefined} onClick={() => setTab(id)}>
                {label}
              </button>
            ))}
          </div>

          {rows.length > 0 ? (
            <ul className="my-auctions__list">
              {rows.map((auction) => <Row key={auction.id} auction={auction} />)}
            </ul>
          ) : (
            <div className="my-auctions__empty">
              <p>{empty[tab]}</p>
              {tab === "drafts" && <Link to="/seller/auctions/new">Start an auction</Link>}
            </div>
          )}
        </>
      )}
    </div>
  );
}
