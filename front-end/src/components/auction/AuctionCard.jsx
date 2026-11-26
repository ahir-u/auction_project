import { Link } from "react-router-dom";
import { Sparkles } from "lucide-react";
import "./AuctionCard.css";
import { useCountdown } from "../../hooks/useCountdown";
import { formatCents } from "../../utils/money";

function Deadline({ item, receivedAt }) {
  const { expired, label } = useCountdown(item.ends_at, item.server_time, receivedAt, item.bidding_open);
  return (
    <span className="auction-card__badge">
      {!expired && <i className="auction-card__dot" aria-hidden="true" />}
      {expired ? "Expired" : `Ends in ${label}`}
    </span>
  );
}

export default function AuctionCard({ item, receivedAt, icon: Icon = Sparkles, showBids = false, showCategory = false, index = 0, preview = false }) {
  const { listing } = item;
  const highest = item.highest_bid_cents ?? null;

  const price = highest ?? item.starting_price_cents;
  const content = (
    <>
      <div className="auction-card__media">
        {listing.images[0] ? (
          <img src={listing.images[0].url} alt="" loading="lazy" />
        ) : (
          <Icon size={56} strokeWidth={1.25} aria-hidden="true" />
        )}
        {!preview && <Deadline item={item} receivedAt={receivedAt} />}
      </div>

      {showCategory && <span className="auction-card__category">{listing.category_name}</span>}
      <h3 className="auction-card__title">{listing.title}</h3>
      <span className="auction-card__label">{highest === null ? "Starting price" : "Current bid"}</span>
      <span className="auction-card__row">
        <span className="auction-card__price">{price === null ? "—" : formatCents(price, item.currency_code)}</span>
        {showBids && (
          <span className="auction-card__bids">
            {item.bid_count} {item.bid_count === 1 ? "bid" : "bids"}
          </span>
        )}
      </span>
    </>
  );

  return (
    <article className="auction-card" style={{ "--tint": "var(--primary)", "--i": index }}>
      {preview
        ? <div className="auction-card__link">{content}</div>
        : <Link to={`/auction/${item.id}`} className="auction-card__link">{content}</Link>}
    </article>
  );
}
