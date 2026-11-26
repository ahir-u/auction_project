import { useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRight, Sparkles } from "lucide-react";
import "./LiveAuctions.css";
import { categories } from "../../../constants/categories";
import { useMarketplaceResource } from "../../../hooks/useMarketplace";
import useAuctionCatalogue from "../../../hooks/useAuctionCatalogue";
import { useCountdown } from "../../../hooks/useCountdown";
import { formatCents } from "../../../utils/money";

const tabs = [{ id: "", label: "All", path: "/auctions", icon: Sparkles }, ...categories];

function LiveCard({ item, Icon, receivedAt }) {
  const { expired, label } = useCountdown(item.ends_at, item.server_time, receivedAt, item.bidding_open);
  const { listing } = item;
  const highest = item.highest_bid_cents;

  return (
    <article className="live-card" style={{ "--tint": "var(--primary)" }}>
      <Link to={`/auction/${item.id}`} className="live-card__link">
        <div className="live-card__media">
          {listing.images[0] ? (
            <img src={listing.images[0].url} alt="" loading="lazy" />
          ) : (
            <Icon size={56} strokeWidth={1.25} aria-hidden="true" />
          )}
          <span className="live-card__badge">
            {!expired && <i className="live-card__dot" aria-hidden="true" />}
            {expired ? "Expired" : `Ends in ${label}`}
          </span>
        </div>

        <h3 className="live-card__title">{listing.title}</h3>
        <span className="live-card__label">{highest === null ? "Starting price" : "Current bid"}</span>
        <span className="live-card__price">{formatCents(highest ?? item.starting_price_cents, item.currency_code)}</span>
      </Link>
    </article>
  );
}

export default function LiveAuctions() {
  const [index, setIndex] = useState(0);
  const active = tabs[index];
  const catalogCategories = useMarketplaceResource(active.id ? "/api/categories" : null);
  const category = catalogCategories.data?.find((item) => item.slug === active.id);
  const query = new URLSearchParams({ limit: 4 });
  if (category) query.set("category_id", category.id);
  const catalogue = useAuctionCatalogue(!active.id || category ? query : null);
  const loading = catalogCategories.loading || catalogue.loading;
  const failure = catalogCategories.error ? catalogCategories : catalogue;
  const items = catalogue.data?.items ?? [];

  return (
    <section className="live" aria-labelledby="live-title">
      <div className="live__head">
        <h2 className="live__title" id="live-title">Live auctions</h2>
        <div className="live__tabs" role="group" aria-label="Auction categories">
          {tabs.map((tab, i) => (
            <button key={tab.id} type="button" aria-pressed={i === index}
              className={`live__tab${i === index ? " is-active" : ""}`} onClick={() => setIndex(i)}>
              {tab.label}
            </button>
          ))}
        </div>
      </div>

      <div className="live__row">
        {loading && <p role="status">Loading auctions…</p>}
        {failure.error && (
          <div>
            <p role="alert">{failure.error}</p>
            <button className="btn btn--ghost" type="button" onClick={failure.retry}>Try again</button>
          </div>
        )}
        {!loading && !failure.error && items.length === 0 && <p>No live auctions right now.</p>}
        {items.length > 0 && (
          <div className="live__cards" key={active.id}>
            {items.map((item) => <LiveCard key={item.id} item={item} Icon={active.icon} receivedAt={catalogue.receivedAt} />)}
          </div>
        )}

        <Link to={active.path} className="live__cta">
          <span>{active.id ? `Explore ${active.label}` : "Explore all auctions"}</span>
          <span className="live__cta-arrow">
            <ArrowRight size={18} aria-hidden="true" />
          </span>
        </Link>
      </div>
    </section>
  );
}
