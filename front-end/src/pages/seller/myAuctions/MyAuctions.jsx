import { useMemo, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { Sparkles, X } from "lucide-react";
import "./MyAuctions.css";
import { categories } from "../../../constants/categories";
import { getAuctionsBySeller } from "../../../constants/auctions";
import { getPastAuctions } from "../../../constants/sellerActivity";
import { useCurrentSeller } from "../../../hooks/useCurrentSeller";
import { useCountdown } from "../../../hooks/useCountdown";
import { deleteMyAuction, updateMyAuction } from "../../../services/myAuctionsStore";
import { formatMoney } from "../../../utils/money";
import { formatDate } from "../../../utils/time";

function TimeLeft({ endsAt }) {
  const { label } = useCountdown(endsAt);
  return <>{label}</>;
}

function Row({ row, onEnd, onDelete }) {
  const category = categories.find((c) => c.id === row.category);
  const Icon = category?.icon ?? Sparkles;

  return (
    <li className="my-row">
      <span className="my-row__thumb" style={{ "--tint": row.tint ?? "#2c3776" }}>
        {row.image ? <img src={row.image} alt="" /> : <Icon size={22} aria-hidden="true" />}
      </span>

      <span className="my-row__title">
        {row.href ? <Link to={row.href}>{row.title}</Link> : row.title}
        <small>{category?.label}</small>
      </span>

      <span className="my-row__price">
        {formatMoney(row.price)}
        <small>{row.bids} {row.bids === 1 ? "bid" : "bids"}</small>
      </span>

      <span className="my-row__status">
        {row.live ? (
          <>
            <b className="my-row__live"><i aria-hidden="true" /> Live</b>
            <small>Ends in <TimeLeft endsAt={row.endsAt} /></small>
          </>
        ) : (
          <>
            <b>{row.outcome ?? "Ended"}</b>
            <small>{formatDate(row.endsAt)}</small>
          </>
        )}
      </span>

      <span className="my-row__actions">
        {row.href && <Link to={row.href}>View</Link>}
        {row.created && row.live && <button type="button" onClick={() => onEnd(row.id)}>End now</button>}
        {row.created && <button type="button" onClick={() => onDelete(row.id, row.title)}>Delete</button>}
      </span>
    </li>
  );
}

export default function MyAuctions() {
  const seller = useCurrentSeller();
  const { state } = useLocation();
  const [version, setVersion] = useState(0); // bump to re-read after End now / Delete
  const [tab, setTab] = useState("live");
  const [bannerOpen, setBannerOpen] = useState(Boolean(state?.created));

  const { live, ended } = useMemo(() => {
    const now = Date.now();
    const mine = getAuctionsBySeller(seller.id).map((a) => ({
      key: a.id,
      id: a.id,
      title: a.title,
      category: a.category,
      image: a.image,
      tint: a.tint,
      price: a.currentBid,
      bids: a.bids ?? 0,
      endsAt: a.endsAt,
      live: a.endsAt > now,
      href: `/auction/${a.id}`,
      created: String(a.id).startsWith("my-"),
    }));
    const past = getPastAuctions(seller).map((p) => ({
      key: p.id,
      title: p.title,
      category: p.category,
      price: p.finalPrice,
      bids: p.bids,
      endsAt: p.endedAt,
      live: false,
      outcome: p.sold ? "Sold" : "Unsold",
    }));

    return {
      live: mine.filter((r) => r.live).sort((a, b) => a.endsAt - b.endsAt),
      ended: [...mine.filter((r) => !r.live), ...past].sort((a, b) => b.endsAt - a.endsAt),
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [seller, version]);

  const endNow = (id) => {
    updateMyAuction(id, { endsAt: Date.now() });
    setVersion((v) => v + 1);
  };

  const remove = (id, title) => {
    if (!window.confirm(`Delete "${title}"? This can't be undone.`)) return;
    deleteMyAuction(id);
    setVersion((v) => v + 1);
  };

  const totalBids = live.reduce((sum, r) => sum + r.bids, 0);
  const totalValue = live.reduce((sum, r) => sum + r.price, 0);
  const rows = tab === "live" ? live : ended;

  const stats = [
    { label: "Live now", value: live.length },
    { label: "Bids received", value: totalBids },
    { label: "Combined current bids", value: formatMoney(totalValue) },
    { label: "Ended", value: ended.length },
  ];

  return (
    <div className="my-auctions">
      {bannerOpen && state?.created && (
        <div className="my-auctions__banner" role="status">
          <span>
            Your auction is live. <Link to={`/auction/${state.created}`}>See how it looks</Link>
          </span>
          <button type="button" onClick={() => setBannerOpen(false)} aria-label="Dismiss">
            <X size={16} />
          </button>
        </div>
      )}

      <div className="my-auctions__head">
        <h1 className="my-auctions__title">My auctions</h1>
        <Link to="/seller/new" className="my-auctions__new">Start an auction</Link>
      </div>

      <dl className="my-auctions__stats">
        {stats.map(({ label, value }) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>

      <div className="my-auctions__tabs" role="tablist" aria-label="Auction status">
        {[
          ["live", `Live (${live.length})`],
          ["ended", `Ended (${ended.length})`],
        ].map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            aria-selected={tab === id}
            className={tab === id ? "is-active" : undefined}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {rows.length > 0 ? (
        <ul className="my-auctions__list">
          {rows.map((row) => (
            <Row key={row.key} row={row} onEnd={endNow} onDelete={remove} />
          ))}
        </ul>
      ) : (
        <div className="my-auctions__empty">
          <p>{tab === "live" ? "You have no live auctions right now." : "Nothing has ended yet."}</p>
          {tab === "live" && <Link to="/seller/new">Start your first auction</Link>}
        </div>
      )}
    </div>
  );
}
