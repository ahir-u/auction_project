import { useEffect } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { ChevronDown } from "lucide-react";
import "./Catalogue.css";
import { categories } from "../../../constants/categories";
import { categoryBlurbs } from "../../../constants/categoryBlurbs";
import { useMarketplaceResource } from "../../../hooks/useMarketplace";
import useAuctionCatalogue from "../../../hooks/useAuctionCatalogue";
import AuctionCard from "../../../components/auction/AuctionCard";
import NotFound from "../notfound/NotFound";

const SORTS = {
  newest: "Newest",
  "ending-soon": "Ending soon",
  "price-asc": "Price: low to high",
  "price-desc": "Price: high to low",
  "most-bids": "Most bids",
};

const PRICES = {
  any: { label: "Any price", filters: {} },
  "under-50": { label: "Under $50", filters: { max_price_cents: 4999 } },
  "50-100": { label: "$50 – $100", filters: { min_price_cents: 5000, max_price_cents: 10000 } },
  "100-plus": { label: "$100+", filters: { min_price_cents: 10001 } },
};

const PAGE_SIZE = 24;

export default function Catalogue() {
  const { categoryId } = useParams();
  const [params, setParams] = useSearchParams();
  const categoryResource = useMarketplaceResource(categoryId ? "/api/categories" : null);
  const category = categoryResource.data?.find((item) => item.slug === categoryId || item.id === categoryId);
  const decoration = categories.find((item) => item.id === (category?.slug ?? categoryId));
  const sort = Object.hasOwn(SORTS, params.get("sort")) ? params.get("sort") : "newest";
  const price = Object.hasOwn(PRICES, params.get("price")) ? params.get("price") : "any";
  const offsetValue = params.get("offset") ?? "";
  const offset = /^\d{1,5}$/.test(offsetValue) && Number(offsetValue) <= 10000 ? Number(offsetValue) : 0;
  const search = (params.get("q") ?? "").trim();
  const query = new URLSearchParams({ sort, limit: PAGE_SIZE, offset, ...PRICES[price].filters });
  if (search) query.set("q", search);
  if (category) query.set("category_id", category.id);
  const catalogue = useAuctionCatalogue(!categoryId || category ? query : null);

  const endingSoonView = !categoryId && sort === "ending-soon";
  const title = category?.name ?? decoration?.label ?? (endingSoonView ? "Ending soon" : "All auctions");
  const blurb = decoration
    ? categoryBlurbs[decoration.id]
    : endingSoonView
      ? categoryBlurbs.endingSoon
      : categoryBlurbs.all;
  const TitleIcon = decoration?.icon;
  const loading = categoryResource.loading || catalogue.loading;
  const failure = categoryResource.error ? categoryResource : catalogue;
  const items = catalogue.data?.items ?? [];

  useEffect(() => {
    document.title = `${title} · Midas Touch`;
  }, [title]);

  if (categoryId && categoryResource.data && !category && !decoration) return <NotFound />;

  function setParam(key, value) {
    const next = new URLSearchParams(params);
    if (key !== "offset") next.delete("offset");
    if (value === "" || value === "any" || value === 0) next.delete(key);
    else next.set(key, value);
    setParams(next);
  }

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
          {catalogue.data && `${items.length} live ${items.length === 1 ? "auction" : "auctions"} on this page`}
        </p>

        <div className="catalogue__prices" role="group" aria-label="Filter by price">
          {Object.entries(PRICES).map(([value, { label }]) => (
            <button key={value} type="button" className={value === price ? "is-active" : ""}
              aria-pressed={value === price} onClick={() => setParam("price", value)}>
              {label}
            </button>
          ))}
        </div>

        <label className="catalogue__sort">
          <span className="visually-hidden">Sort by</span>
          <select value={sort} onChange={(e) => setParam("sort", e.target.value)}>
            {Object.entries(SORTS).map(([value, label]) => (
              <option key={value} value={value}>{label}</option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
      </div>

      {search && (
        <p>Results for “{search}” <button className="btn btn--ghost" type="button" onClick={() => setParam("q", "")}>Clear search</button></p>
      )}
      {loading && <p role="status">Loading auctions…</p>}
      {failure.error && (
        <div className="catalogue__empty">
          <p role="alert">{failure.error}</p>
          <button type="button" onClick={failure.retry}>Try again</button>
        </div>
      )}
      {!loading && !failure.error && items.length === 0 && (
        <div className="catalogue__empty">
          <p>{price !== "any" || search ? "No live auctions match these filters." : "No live auctions right now."}</p>
          {price !== "any" && <button type="button" onClick={() => setParam("price", "any")}>Show any price</button>}
        </div>
      )}
      {items.length > 0 && (
        <div className="catalogue__grid">
          {items.map((item, i) => (
            <AuctionCard key={item.id} item={item} receivedAt={catalogue.receivedAt}
              icon={TitleIcon} index={i} showBids showCategory={!category} />
          ))}
        </div>
      )}
      {(offset > 0 || catalogue.data?.has_more) && (
        <nav className="catalogue__toolbar catalogue__prices" aria-label="Auction pages">
          <button type="button" disabled={loading || offset === 0}
            onClick={() => setParam("offset", Math.max(0, offset - PAGE_SIZE))}>Previous</button>
          <button type="button" disabled={!catalogue.data?.has_more}
            onClick={() => setParam("offset", offset + PAGE_SIZE)}>Next</button>
        </nav>
      )}
    </main>
  );
}
