import { useEffect, useMemo } from "react";
import { Link, useParams } from "react-router-dom";
import { Sparkles } from "lucide-react";
import "./SellerProfile.css";
import { categories } from "../../../constants/categories";
import { getSellerById } from "../../../constants/sellers";
import { getAuctionsBySeller } from "../../../constants/auctions";
import { getPastAuctions, getSellerReviews } from "../../../constants/sellerActivity";
import { useCurrentSeller } from "../../../hooks/useCurrentSeller";
import { formatMoney } from "../../../utils/money";
import { formatDate } from "../../../utils/time";
import AuctionCard from "../../../components/auction/AuctionCard";
import Rating from "../../../components/common/Rating";
import SellerAvatar from "../../../components/seller/SellerAvatar";
import NotFound from "../notFound/NotFound";

export default function SellerProfile() {
  const { sellerId } = useParams();
  const seller = getSellerById(sellerId);
  if (!seller) return <NotFound />;
  return <ProfileView key={seller.id} seller={seller} />;
}

function ProfileView({ seller }) {
  const me = useCurrentSeller();
  const isMe = me.id === seller.id;

  const live = useMemo(
    () => getAuctionsBySeller(seller.id).filter((a) => a.endsAt > Date.now()).sort((a, b) => a.endsAt - b.endsAt),
    [seller.id]
  );
  const past = useMemo(() => getPastAuctions(seller), [seller]);
  const reviews = useMemo(() => getSellerReviews(seller), [seller]);

  useEffect(() => {
    document.title = `${seller.name} · Midas Touch`;
  }, [seller.name]);

  const stats = [
    { label: "Items sold", value: seller.stats.sold.toLocaleString() },
    { label: "Positive feedback", value: `${seller.stats.positive}%` },
    //{ label: "Ships within", value: seller.stats.shipsIn },
    //{ label: "Replies", value: seller.stats.replies },
  ];

  return (
    <main className="seller-profile">
      <p className="seller-profile__crumbs">
        <Link to="/">Home</Link> <span aria-hidden="true">/</span> Sellers{" "}
        <span aria-hidden="true">/</span> {seller.name}
      </p>

      {/* ---------- header ---------- */}
      <header className="seller-profile__head">
        <SellerAvatar seller={seller} size={104} />
        <div className="seller-profile__headtext">
          <h1 className="seller-profile__name">{seller.name}</h1>
          <p className="seller-profile__meta">
            {seller.location} · Selling since {seller.memberSince}
          </p>
          <div className="seller-profile__rating">
            <Rating value={seller.rating} count={seller.reviewCount} size={18} />
          </div>
        </div>
        {isMe && (
          <Link to="/seller/auctions" className="seller-profile__manage">
            Manage my auctions
          </Link>
        )}
      </header>

      <dl className="seller-profile__stats">
        {stats.map(({ label, value }) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>

      <p className="seller-profile__bio">{seller.bio}</p>

      {/* ---------- live auctions ---------- */}
      <section className="seller-profile__section" aria-labelledby="live-title">
        <h2 id="live-title" className="seller-profile__heading">
          Live auctions <span>{live.length}</span>
        </h2>
        {live.length > 0 ? (
          <div className="seller-profile__grid">
            {live.map((item, i) => (
              <AuctionCard key={item.id} item={item} index={i} showBids showCategory />
            ))}
          </div>
        ) : (
          <p className="seller-profile__empty">Nothing is live right now. Check back soon.</p>
        )}
      </section>

      {/* ---------- past auctions ---------- */}
      <section className="seller-profile__section" aria-labelledby="past-title">
        <h2 id="past-title" className="seller-profile__heading">
          Past auctions <span>{past.length}</span>
        </h2>
        <ul className="past">
          {past.map((p) => {
            const category = categories.find((c) => c.id === p.category);
            const Icon = category?.icon ?? Sparkles;
            return (
              <li key={p.id} className="past__row">
                <span className="past__icon"><Icon size={18} aria-hidden="true" /></span>
                <span className="past__title">
                  {p.title}
                  <small>{category?.label} · ended {formatDate(p.endedAt)}</small>
                </span>
                <span className="past__bids">{p.bids} {p.bids === 1 ? "bid" : "bids"}</span>
                <span className={`past__result${p.sold ? "" : " is-unsold"}`}>
                  {p.sold ? `Sold for ${formatMoney(p.finalPrice)}` : "Unsold"}
                </span>
              </li>
            );
          })}
        </ul>
      </section>

      {/* ---------- reviews ---------- */}
      <section className="seller-profile__section" aria-labelledby="reviews-title">
        <h2 id="reviews-title" className="seller-profile__heading">
          Reviews <span>{seller.reviewCount}</span>
        </h2>

        <div className="reviews">
          <div className="reviews__summary">
            <span className="reviews__big">{seller.rating.toFixed(1)}</span>
            <Rating value={seller.rating} showValue={false} size={20} />
            <span className="reviews__count">{seller.reviewCount} reviews</span>

            <ul className="reviews__bars" aria-label="Rating breakdown">
              {seller.distribution.map((percent, i) => (
                <li key={i}>
                  <span>{5 - i} star</span>
                  <span className="reviews__bar"><i style={{ width: `${percent}%` }} /></span>
                  <span>{percent}%</span>
                </li>
              ))}
            </ul>
          </div>

          <ul className="reviews__list">
            {reviews.map((r) => (
              <li key={r.id} className="review">
                <div className="review__top">
                  <Rating value={r.rating} showValue={false} size={14} />
                  <span className="review__who">{r.buyer}</span>
                  <span className="review__when">{formatDate(r.at)}</span>
                </div>
                <p>{r.text}</p>
                <small>Bought: {r.item}</small>
              </li>
            ))}
          </ul>
        </div>
      </section>
    </main>
  );
}
