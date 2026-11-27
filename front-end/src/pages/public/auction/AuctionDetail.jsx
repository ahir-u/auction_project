import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Clock, Sparkles } from "lucide-react";
import "./AuctionDetail.css";
import useAuctionRealtime from "../../../hooks/useAuctionRealtime";
import useAuctionCatalogue from "../../../hooks/useAuctionCatalogue";
import { useCountdown } from "../../../hooks/useCountdown";
import { formatCents } from "../../../utils/money";
import { formatEndDate } from "../../../utils/time";
import AuctionCard from "../../../components/auction/AuctionCard";
import NotFound from "../notfound/NotFound";
import BidForm from "./BidForm";
import BidHistory from "./BidHistory";

const CONDITIONS = { new: "New", like_new: "Like new", good: "Good", fair: "Fair", poor: "Poor" };
const STATUS = {
  expired: "Expired · awaiting finalization",
  cancelled: "Cancelled",
  ended: "Ended",
};

const CONNECTION_STATUS = {
  live: "Live updates",
  reconnecting: "Reconnecting",
  polling: "Updates via polling",
};

export default function AuctionDetail() {
  const { auctionId } = useParams();
  return <AuctionDetailPage key={auctionId} auctionId={auctionId} />;
}

function AuctionDetailPage({ auctionId }) {
  const auction = useAuctionRealtime(auctionId);
  if (auction.status === 404) {
    return (
      <NotFound>
        <BidForm auctionId={auctionId} currency="USD" minimumBid={null} refresh={auction.refresh} />
      </NotFound>
    );
  }
  if (auction.loading) return <main className="auction-view"><p role="status">Loading auction…</p></main>;
  if (!auction.data && auction.error) {
    return (
      <main className="auction-view">
        <p role="alert">{auction.error}</p>
        <button className="btn btn--ghost" type="button" onClick={auction.refresh}>Try again</button>
      </main>
    );
  }
  return <AuctionView item={auction.data} receivedAt={auction.receivedAt}
    refresh={auction.refresh} refreshError={auction.error} connectionStatus={auction.connectionStatus} />;
}

function AuctionView({ item, receivedAt, refresh, refreshError, connectionStatus }) {
  const { listing, result, storefront } = item;
  const [photo, setPhoto] = useState(0);
  const { expired, label } = useCountdown(item.ends_at, item.server_time, receivedAt, item.status === "active");
  const status = item.status === "active" && expired ? "expired" : item.effective_status;
  const active = status === "active";
  const categoryPath = `/category/${listing.category_id}`;
  const related = useAuctionCatalogue(new URLSearchParams({ category_id: listing.category_id, limit: 5 }));
  const similar = related.data?.items.filter((other) => other.id !== item.id).slice(0, 4) ?? [];
  const highest = item.highest_bid_cents;
  const currentPhoto = listing.images[photo];

  useEffect(() => {
    document.title = `${listing.title} · Midas Touch`;
  }, [listing.title]);

  return (
    <main className="auction-view">
      <p className="auction-view__crumbs">
        <Link to="/">Home</Link> <span aria-hidden="true">/</span>{" "}
        <Link to={categoryPath}>{listing.category_name}</Link>{" "}
        <span aria-hidden="true">/</span> {listing.title}
      </p>

      <div className="auction-view__grid">
        <div>
          <div className="auction-view__media" style={{ "--tint": "var(--primary)" }}>
            {currentPhoto
              ? <img src={currentPhoto.url} alt={`${listing.title}, photo ${photo + 1}`} />
              : <Sparkles size={96} strokeWidth={1} aria-hidden="true" />}
            <span className="auction-view__badge">
              {active && <i className="auction-view__dot" aria-hidden="true" />}
              {active ? `Ends in ${label}` : STATUS[status]}
            </span>
          </div>
          {listing.images.length > 1 && (
            <div className="auction-view__photos" role="group" aria-label="Auction photos">
              {listing.images.map((image, index) => (
                <button key={image.display_order} type="button" aria-label={`View photo ${index + 1}`}
                  aria-pressed={index === photo} onClick={() => setPhoto(index)}>
                  <img src={image.url} alt="" loading="lazy" />
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="auction-view__info">
          <span className="auction-view__category">{listing.category_name}</span>
          <h1 className="auction-view__title">{listing.title}</h1>
          <p className="auction-view__sub">
            {item.bid_count} {item.bid_count === 1 ? "bid" : "bids"} · Offered by{" "}
            <Link to={`/sellers/${storefront.id}`}>{storefront.name}</Link>
          </p>

          {item.status === "active" && (
            <p className="auction-view__connection" role="status">{CONNECTION_STATUS[connectionStatus]}</p>
          )}

          <section className="bidbox" aria-label="Auction terms">
            <div className="bidbox__top">
              <div>
                <span className="bidbox__label">{highest === null ? "Starting price" : "Current bid"}</span>
                <span className="bidbox__price">{formatCents(highest ?? item.starting_price_cents, item.currency_code)}</span>
              </div>
              <div className="bidbox__time">
                <span className="bidbox__label">{active ? "Time left" : "Status"}</span>
                <span className="bidbox__left">
                  <Clock size={16} aria-hidden="true" />
                  {active ? label : STATUS[status]}
                </span>
                <span className="bidbox__ends">{formatEndDate(item.ends_at)}</span>
              </div>
            </div>
            {highest !== null && <p>Starting price {formatCents(item.starting_price_cents, item.currency_code)}</p>}
            <p>Minimum increment {formatCents(item.minimum_increment_cents, item.currency_code)}</p>
            {active && item.minimum_next_bid_cents !== null && (
              <p>Minimum next bid {formatCents(item.minimum_next_bid_cents, item.currency_code)}</p>
            )}
            {active && !item.bidding_open && <p className="bidbox__status">This auction is no longer accepting bids.</p>}
            <BidForm auctionId={item.id} currency={item.currency_code}
              minimumBid={active && item.bidding_open ? item.minimum_next_bid_cents : null} refresh={refresh} />
            {refreshError && <p className="bidbox__status" role="status">Auction updates are temporarily unavailable.</p>}
            {result?.outcome === "unsold" && <p className="bidbox__status">This auction closed without a sale.</p>}
            {result?.outcome === "winner_selected" && (
              <p className="bidbox__status">Winning price {formatCents(result.final_price_cents, item.currency_code)}</p>
            )}
          </section>

          <p className="auction-view__desc">{listing.description}</p>
          <dl className="auction-view__facts">
            <div><dt>Condition</dt><dd>{CONDITIONS[listing.item_condition]}</dd></div>
            <div><dt>Lot type</dt><dd>{listing.is_bundle ? "Bundle" : "Single item"}</dd></div>
            {listing.city && <div><dt>City</dt><dd>{listing.city}</dd></div>}
            <div><dt>Format</dt><dd>English auction</dd></div>
          </dl>
        </div>
      </div>

      <BidHistory item={item} refresh={refresh} />

      {similar.length > 0 && (
        <section className="auction-view__section" aria-labelledby="related-title">
          <div className="auction-view__sectionhead">
            <h2 id="related-title" className="auction-view__heading">More in {listing.category_name}</h2>
            <Link to={categoryPath} className="auction-view__more">See all</Link>
          </div>
          <div className="auction-view__related">
            {similar.map((auction, index) => (
              <AuctionCard key={auction.id} item={auction} receivedAt={related.receivedAt} index={index} showBids />
            ))}
          </div>
        </section>
      )}
    </main>
  );
}
