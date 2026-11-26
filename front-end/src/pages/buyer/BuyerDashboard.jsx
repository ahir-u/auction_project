import { useEffect } from "react";
import { Link, useParams } from "react-router-dom";
import { useAuth } from "../../context/AuthContext";
import useAuctionCatalogue from "../../hooks/useAuctionCatalogue";
import AuctionCard from "../../components/auction/AuctionCard";
import VerificationNotice from "../auth/VerificationNotice";
import NotFound from "../public/notfound/NotFound";
import { buyerSections } from "./buyerSections";
import BuyerBids from "./BuyerBids";
import "../auth/Auth.css";
import "./BuyerDashboard.css";

const recentQuery = new URLSearchParams({ sort: "newest", limit: 4 });

export default function BuyerDashboard() {
  const { user } = useAuth();
  const recent = useAuctionCatalogue(recentQuery);
  const items = recent.data?.items ?? [];

  useEffect(() => {
    document.title = "Buyer dashboard · Midas Touch";
  }, []);

  return (
    <div className="buyer-dashboard">
      <div className="buyer-dashboard__heading">
        <h1 className="dashboard-title">Buyer dashboard</h1>
        <Link className="btn btn--ghost" to="/account">Account details</Link>
      </div>
      {!user.email_verified && <VerificationNotice key={user.id} />}
      <section aria-labelledby="recent-auctions">
        <div className="buyer-dashboard__heading">
          <h2 id="recent-auctions">Recent auctions</h2>
          <Link to="/auctions">Browse all auctions</Link>
        </div>
        {recent.loading && <p role="status">Loading auctions…</p>}
        {recent.error && (
          <div>
            <p role="alert">{recent.error}</p>
            <button className="btn btn--ghost" type="button" onClick={recent.retry}>Try again</button>
          </div>
        )}
        {recent.data && !items.length && <p>No live auctions right now.</p>}
        {items.length > 0 && (
          <div className="buyer-dashboard__grid">
            {items.map((item, i) => (
              <AuctionCard key={item.id} item={item} receivedAt={recent.receivedAt} index={i} showBids showCategory />
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

export function BuyerActivity() {
  const { section } = useParams();
  if (!Object.hasOwn(buyerSections, section)) return <NotFound embedded />;
  const title = buyerSections[section];
  return (
    <section className="buyer-dashboard" aria-labelledby="buyer-section">
      <h1 className="dashboard-title" id="buyer-section">{title}</h1>
      {section === "bids" ? <BuyerBids /> : (
        <div className="buyer-dashboard__empty">
          <p>{title} are unavailable in this release.</p>
          <Link to="/auctions">Browse live auctions</Link>
        </div>
      )}
    </section>
  );
}
