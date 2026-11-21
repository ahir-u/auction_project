import { useState } from "react";
import { Link } from "react-router-dom";
import { Heart, Sparkles } from "lucide-react";
import "./AuctionCard.css";
import { categories } from "../../constants/categories";
import { useCountdown } from "../../hooks/useCountdown";
import { formatMoney } from "../../utils/money";

/**
 * One auction in a grid. Shared by every page that lists auctions
 * (catalogue now; watchlist, my bids, seller listings later).
 *
 * item:      { id, title, category, currentBid, endsAt, tint, image?, bids? }
 * showBids:  also show the number of bids next to the price
 * showCategory: small category label above the title (useful when categories are mixed)
 * index:     position in the grid, only used to stagger the fade-in
 */
export default function AuctionCard({ item, showBids = false, showCategory = false, index = 0 }) {
  const [saved, setSaved] = useState(false); // later: move to a watchlist context
  const { ended, label } = useCountdown(item.endsAt);
  const category = categories.find((c) => c.id === item.category);
  const Icon = category?.icon ?? Sparkles;

  return (
    <article
      className="auction-card"
      style={{ "--tint": item.tint, "--i": index }}
    >
      <Link to={`/auction/${item.id}`} className="auction-card__link">
        <div className="auction-card__media">
          {item.image ? (
            <img src={item.image} alt="" loading="lazy" />
          ) : (
            <Icon size={56} strokeWidth={1.25} aria-hidden="true" />
          )}
          <span className="auction-card__badge">
            <i className="auction-card__dot" aria-hidden="true" />
            {ended ? "Ended" : `Ends in ${label}`}
          </span>
        </div>

        {showCategory && category && (
          <span className="auction-card__category">{category.label}</span>
        )}
        <h3 className="auction-card__title">{item.title}</h3>
        <span className="auction-card__label">Current bid</span>
        <span className="auction-card__row">
          <span className="auction-card__price">{formatMoney(item.currentBid)}</span>
          {showBids && item.bids != null && (
            <span className="auction-card__bids">
              {item.bids} {item.bids === 1 ? "bid" : "bids"}
            </span>
          )}
        </span>
      </Link>

      {/* separate from the link so clicking the heart doesn't open the auction */}
      <button
        type="button"
        className={`auction-card__heart${saved ? " is-saved" : ""}`}
        onClick={() => setSaved((s) => !s)}
        aria-pressed={saved}
        aria-label={saved ? `Remove ${item.title} from watchlist` : `Add ${item.title} to watchlist`}
      >
        <Heart size={18} />
      </button>
    </article>
  );
}