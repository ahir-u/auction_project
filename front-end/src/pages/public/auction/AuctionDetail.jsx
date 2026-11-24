import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Clock, Heart, Sparkles } from "lucide-react";
import "./AuctionDetail.css";
import { categories } from "../../../constants/categories";
import { getAuctionById, getAuctions } from "../../../constants/auctions";
import { getAuctionDetails } from "../../../constants/auctionDetails";
import { useCountdown } from "../../../hooks/useCountdown";
import { CURRENCY, formatMoney } from "../../../utils/money";
import { getBidIncrement, getMinNextBid, buildBidHistory } from "../../../utils/bidding";
import { formatEndDate, timeAgo } from "../../../utils/time";
import AuctionCard from "../../../components/auction/AuctionCard";
import Rating from "../../../components/common/Rating";
import NotFound from "../notFound/NotFound";

// Reads the address (/auction/dice-1) and finds the auction.
export default function AuctionDetail() {
  const { auctionId } = useParams();
  const item = getAuctionById(auctionId);
  if (!item) return <NotFound />;

  // key = fresh page state (bids, input) whenever you open a different auction
  return <AuctionView key={item.id} item={item} />;
}

function AuctionView({ item }) {
  const category = categories.find((c) => c.id === item.category);
  const Icon = category?.icon ?? Sparkles;
  const details = getAuctionDetails(item);
  const { ended, label } = useCountdown(item.endsAt);

  // TEMPORARY, in memory only: bids you place disappear on reload.
  // Later: send them to the server, and ask people to log in first.
  const [bids, setBids] = useState(() => buildBidHistory(item));
  const [value, setValue] = useState("");
  const [status, setStatus] = useState(null); // { type: "error" | "success", text }
  const [saved, setSaved] = useState(false);

  const currentBid = bids[0]?.amount ?? item.currentBid;
  const minNext = getMinNextBid(currentBid);
  const step = getBidIncrement(currentBid);
  const myBids = bids.filter((b) => b.mine).length;
  const totalBids = (item.bids ?? 0) + myBids;
  const youLead = bids[0]?.mine === true;
  const quickBids = [minNext, minNext + step * 2, minNext + step * 5];

  const related = useMemo(
    () => getAuctions(item.category).filter((a) => a.id !== item.id).slice(0, 4),
    [item.category, item.id]
  );

  useEffect(() => {
    document.title = `${item.title} · Midas Touch`;
  }, [item.title]);

  const placeBid = (e) => {
    e.preventDefault();
    if (ended) return;

    const amount = Math.floor(Number(value));
    if (!Number.isFinite(amount) || amount < minNext) {
      setStatus({ type: "error", text: `Your bid needs to be at least ${formatMoney(minNext)}.` });
      return;
    }

    setBids((prev) => [
      { id: `me-${Date.now()}`, bidder: "You", amount, at: Date.now(), mine: true },
      ...prev,
    ]);
    setValue("");
    setStatus({ type: "success", text: `Bid placed. You are the highest bidder at ${formatMoney(amount)}.` });
  };


  return (
    <main className="auction-view">
      <p className="auction-view__crumbs">
        <Link to="/">Home</Link> <span aria-hidden="true">/</span>{" "}
        {category && <Link to={category.path}>{category.label}</Link>}{" "}
        <span aria-hidden="true">/</span> {item.title}
      </p>

      <div className="auction-view__grid">
        {/* ---------- picture ---------- */}
        <div className="auction-view__media" style={{ "--tint": item.tint }}>
          {item.image ? (
            <img src={item.image} alt={item.title} />
          ) : (
            <Icon size={96} strokeWidth={1} aria-hidden="true" />
          )}

          <span className="auction-view__badge">
            <i className="auction-view__dot" aria-hidden="true" />
            {ended ? "Ended" : `Ends in ${label}`}
          </span>

          <button
            type="button"
            className={`auction-view__heart${saved ? " is-saved" : ""}`}
            onClick={() => setSaved((s) => !s)}
            aria-pressed={saved}
            aria-label={saved ? "Remove from watchlist" : "Add to watchlist"}
          >
            <Heart size={20} />
          </button>
        </div>

        {/* ---------- details + bidding ---------- */}
        <div className="auction-view__info">
          {category && <span className="auction-view__category">{category.label}</span>}
          <h1 className="auction-view__title">{item.title}</h1>
          <p className="auction-view__sub">
            {totalBids} {totalBids === 1 ? "bid" : "bids"} · Sold by{" "}
            <Link to={`/sellers/${details.seller.id}`}>{details.seller.name}</Link>{" "}
            <Rating value={details.seller.rating} count={details.seller.reviewCount} size={13} showValue={false} />
          </p>

          <section className="bidbox" aria-label="Place a bid">
            <div className="bidbox__top">
              <div>
                <span className="bidbox__label">Current bid</span>
                <span className="bidbox__price">{formatMoney(currentBid)}</span>
              </div>
              <div className="bidbox__time">
                <span className="bidbox__label">Time left</span>
                <span className="bidbox__left">
                  <Clock size={16} aria-hidden="true" />
                  {ended ? "Ended" : label}
                </span>
                <span className="bidbox__ends">{formatEndDate(item.endsAt)}</span>
              </div>
            </div>

            {ended ? (
              <p className="bidbox__status">This auction has ended.</p>
            ) : (
              <form className="bidbox__form" onSubmit={placeBid} noValidate>
                <label className="bidbox__field">
                  <span className="visually-hidden">Your bid</span>
                  <span aria-hidden="true" className="bidbox__prefix">{CURRENCY}</span>
                  <input
                    type="number"
                    inputMode="numeric"
                    min={minNext}
                    step="1"
                    placeholder={`${minNext} or more`}
                    value={value}
                    onChange={(e) => {
                      setValue(e.target.value);
                      setStatus(null);
                    }}
                  />
                </label>
                <button type="submit" className="bidbox__submit">Place bid</button>
              </form>
            )}

            {!ended && (
              <div className="bidbox__quick" role="group" aria-label="Quick bid amounts">
                {quickBids.map((amount) => (
                  <button
                    key={amount}
                    type="button"
                    onClick={() => {
                      setValue(String(amount));
                      setStatus(null);
                    }}
                  >
                    {formatMoney(amount)}
                  </button>
                ))}
              </div>
            )}

            <p
              className={`bidbox__status${status ? ` is-${status.type}` : ""}`}
              role={status?.type === "error" ? "alert" : "status"}
            >
              {status
                ? status.text
                : youLead
                  ? "You are the highest bidder."
                  : !ended && `Minimum bid ${formatMoney(minNext)}`}
            </p>
          </section>

          <div className="auction-view__desc">
            {details.description.map((paragraph) => (
              <p key={paragraph}>{paragraph}</p>
            ))}
          </div>

          <dl className="auction-view__facts">
            <div><dt>Condition</dt><dd>{details.condition}</dd></div>
            <div><dt>Shipping</dt><dd>{details.shipping}</dd></div>
            <div><dt>Ships from</dt><dd>{details.location}</dd></div>
            <div><dt>Seller</dt><dd><Link to={`/sellers/${details.seller.id}`}>{details.seller.name}</Link></dd></div>
          </dl>
        </div>
      </div>

      {/* ---------- bid history ---------- */}
      <section className="auction-view__section" aria-labelledby="history-title">
        <h2 id="history-title" className="auction-view__heading">Bid history</h2>
        {bids.length > 0 ? (
          <ol className="history">
            {bids.map((bid, i) => (
              <li key={bid.id} className={`history__row${bid.mine ? " is-mine" : ""}`}>
                <span className="history__who">
                  {bid.bidder}
                  {i === 0 && <em className="history__tag">Highest</em>}
                </span>
                <span className="history__when">{timeAgo(bid.at)}</span>
                <span className="history__amount">{formatMoney(bid.amount)}</span>
              </li>
            ))}
          </ol>
        ) : (
          <p className="auction-view__empty">No bids yet. Be the first.</p>
        )}
      </section>

      {/* ---------- more from the same category ---------- */}
      {related.length > 0 && (
        <section className="auction-view__section" aria-labelledby="related-title">
          <div className="auction-view__sectionhead">
            <h2 id="related-title" className="auction-view__heading">
              More in {category?.label ?? "this category"}
            </h2>
            {category && <Link to={category.path} className="auction-view__more">See all</Link>}
          </div>
          <div className="auction-view__related">
            {related.map((a, i) => (
              <AuctionCard key={a.id} item={a} index={i} showBids />
            ))}
          </div>
        </section>
      )}
    </main>
  );
}
