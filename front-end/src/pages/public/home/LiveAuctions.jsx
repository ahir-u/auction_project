import { useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, Heart } from "lucide-react";
import "./LiveAuctions.css";
import { categories } from "../../../constants/categories";
import { liveAuctions } from "../../../constants/liveAuctions";
import { useCountdown } from "../../../hooks/useCountdown";

const money = (n) => `$${n.toLocaleString()}`;

function LiveCard({ item, Icon }) {
  const [saved, setSaved] = useState(false);
  const { ended, label } = useCountdown(item.endsAt);

  return (
    <article className="live-card" style={{ "--tint": item.tint }}>
      <Link to={`/auction/${item.id}`} className="live-card__link">
        <div className="live-card__media">
          {item.image ? (
            <img src={item.image} alt="" />
          ) : (
            <Icon size={56} strokeWidth={1.25} aria-hidden="true" />
          )}
          <span className="live-card__badge">
            <i className="live-card__dot" aria-hidden="true" />
            {ended ? "Ended" : `Ends in ${label}`}
          </span>
        </div>

        <h3 className="live-card__title">{item.title}</h3>
        <span className="live-card__label">Current bid</span>
        <span className="live-card__price">{money(item.currentBid)}</span>
      </Link>

      {/* separate from the link so clicking the heart doesn't open the auction */}
      <button
        type="button"
        className={`live-card__heart${saved ? " is-saved" : ""}`}
        onClick={() => setSaved((s) => !s)}
        aria-pressed={saved}
        aria-label={saved ? `Remove ${item.title} from watchlist` : `Add ${item.title} to watchlist`}
      >
        <Heart size={18} />
      </button>
    </article>
  );
}

export default function LiveAuctions() {
  const [index, setIndex] = useState(0);
  const active = categories[index];
  const items = liveAuctions[active.id] ?? [];
  const Icon = active.icon;

  const next = () => setIndex((i) => (i + 1) % categories.length);

  return (
    <section className="live" aria-labelledby="live-title">
      <div className="live__head">
        <h2 className="live__title" id="live-title">Live auctions</h2>

        {/* The bar under the active tab fills up, and when it finishes we move to the next category.
            Hovering or focusing anywhere in the section pauses it (see CSS). */}
        <div className="live__tabs" role="tablist" aria-label="Auction categories">
          {categories.map((c, i) => (
            <button
              key={c.id}
              type="button"
              role="tab"
              aria-selected={i === index}
              className={`live__tab${i === index ? " is-active" : ""}`}
              onClick={() => setIndex(i)}
            >
              {c.label}
              {i === index && <span className="live__bar" onAnimationEnd={next} />}
            </button>
          ))}
        </div>
      </div>

      <div className="live__row">
        <div className="live__cards" key={active.id}>
          {items.map((item) => (
            <LiveCard key={item.id} item={item} Icon={Icon} />
          ))}
        </div>

        <Link to={active.path} className="live__cta">
          <span>Explore {active.label}</span>
          <span className="live__cta-arrow">
            <ArrowRight size={18} aria-hidden="true" />
          </span>
        </Link>
      </div>
    </section>
  );
}
