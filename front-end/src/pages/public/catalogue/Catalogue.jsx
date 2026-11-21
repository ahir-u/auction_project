import { useEffect, useMemo } from "react";
import { Link, Navigate, useParams, useSearchParams } from "react-router-dom";
import { ChevronDown } from "lucide-react";
import "./Catalogue.css";
import { categories } from "../../../constants/categories";
import { categoryBlurbs } from "../../../constants/categoryBlurbs";
import { getAuctions } from "../../../constants/auctions";
import { formatMoney } from "../../../utils/money";
import AuctionCard from "../../../components/auction/AuctionCard";

const SORTS = {
  "ending-soon": { label: "Ending soon", compare: (a, b) => a.endsAt - b.endsAt },
  "price-asc": { label: "Price: low to high", compare: (a, b) => a.currentBid - b.currentBid },
  "price-desc": { label: "Price: high to low", compare: (a, b) => b.currentBid - a.currentBid },
  "most-bids": { label: "Most bids", compare: (a, b) => b.bids - a.bids },
};

const PRICES = [
  { id: "any", label: "Any price", test: () => true },
  { id: "under-50", label: `Under ${formatMoney(50)}`, test: (p) => p < 50 },
  { id: "50-100", label: `${formatMoney(50)} – ${formatMoney(100)}`, test: (p) => p >= 50 && p <= 100 },
  { id: "100-plus", label: `${formatMoney(100)}+`, test: (p) => p > 100 },
];

/**
 * Serves two routes:
 *   /category/:categoryId   one category (Books, Dice, ...)
 *   /auctions               everything (also used by the navbar's "Ending soon" link)
 * Sort and price filter live in the URL (?sort=price-asc&price=under-50),
 * so a filtered view can be bookmarked or shared.
 */
export default function Catalogue() {
  const { categoryId } = useParams();
  const [params, setParams] = useSearchParams();

  const category = categories.find((c) => c.id === categoryId);
  const sortKey = SORTS[params.get("sort")] ? params.get("sort") : "ending-soon";
  const priceKey = PRICES.some((p) => p.id === params.get("price")) ? params.get("price") : "any";

  const items = useMemo(() => {
    const price = PRICES.find((p) => p.id === priceKey);
    return getAuctions(categoryId)
      .filter((item) => price.test(item.currentBid))
      .sort(SORTS[sortKey].compare);
  }, [categoryId, sortKey, priceKey]);

  const endingSoonView = !category && params.get("sort") === "ending-soon";
  const title = category?.label ?? (endingSoonView ? "Ending soon" : "All auctions");
  const blurb = category
    ? categoryBlurbs[category.id]
    : endingSoonView
      ? categoryBlurbs.endingSoon
      : categoryBlurbs.all;
  const TitleIcon = category?.icon;

  useEffect(() => {
    document.title = `${title} · Midas Touch`;
  }, [title]);

  // /category/something-that-doesn't-exist
  if (categoryId && !category) return <Navigate to="/auctions" replace />;

  const setParam = (key, value) => {
    const next = new URLSearchParams(params);
    if (key === "price" && value === "any") next.delete("price");
    else next.set(key, value);
    setParams(next, { replace: true });
  };

  return (
    <main className="catalogue">
      <header className="catalogue__head">
        <p className="catalogue__crumbs">
          <Link to="/">Home</Link> <span aria-hidden="true">/</span> {title}
        </p>
        <h1 className="catalogue__title">
          {TitleIcon && (
            <span className="catalogue__icon">
              <TitleIcon size={24} aria-hidden="true" />
            </span>
          )}
          {title}
        </h1>
        <p className="catalogue__blurb">{blurb}</p>
      </header>

      <div className="catalogue__toolbar">
        <p className="catalogue__count" aria-live="polite">
          {items.length} live {items.length === 1 ? "auction" : "auctions"}
        </p>

        <div className="catalogue__prices" role="group" aria-label="Filter by price">
          {PRICES.map((p) => (
            <button
              key={p.id}
              type="button"
              className={p.id === priceKey ? "is-active" : ""}
              aria-pressed={p.id === priceKey}
              onClick={() => setParam("price", p.id)}
            >
              {p.label}
            </button>
          ))}
        </div>

        <label className="catalogue__sort">
          <span className="visually-hidden">Sort by</span>
          <select value={sortKey} onChange={(e) => setParam("sort", e.target.value)}>
            {Object.entries(SORTS).map(([key, { label }]) => (
              <option key={key} value={key}>{label}</option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
      </div>

      {items.length > 0 ? (
        <div className="catalogue__grid">
          {items.map((item, i) => (
            <AuctionCard key={item.id} item={item} index={i} showBids showCategory={!category} />
          ))}
        </div>
      ) : (
        <div className="catalogue__empty">
          <p>Nothing matches that price range right now.</p>
          <button type="button" onClick={() => setParam("price", "any")}>
            Show any price
          </button>
        </div>
      )}
    </main>
  );
}