import { Link, Navigate, Outlet, useMatch } from "react-router-dom";
import { useAuth } from "../context/AuthContext";
import { dashboardPath, hasSellerOrderAccess, hasSellerWorkspace } from "../utils/dashboard";
import "./SellerLayout.css";

export default function DashboardAccess({ type }) {
  const { status, user, restoreSession } = useAuth();
  const sellerOrders = useMatch("/seller/orders");
  if (status === "guest") return <Navigate to="/login" replace />;
  if (status === "loading") return <main className="seller-area"><p role="status">Checking your session…</p></main>;
  if (status === "unavailable") {
    return (
      <main className="seller-area">
        <p role="alert">Could not check your session.</p>
        <button className="btn btn--ghost" type="button" onClick={restoreSession}>Try again</button>
      </main>
    );
  }

  const allowed = !type || (type === "seller"
    ? (sellerOrders ? hasSellerOrderAccess(user) : hasSellerWorkspace(user))
    : user?.account_type === "buyer");
  if (!allowed) {
    return (
      <main className="seller-area">
        <h1>{type === "seller" ? "Seller dashboard" : "Buyer dashboard"}</h1>
        <p role="alert">{type === "seller" ? "An active seller membership is required." : "A buyer account is required."}</p>
        <Link to={dashboardPath(user)}>Return to your workspace</Link>
      </main>
    );
  }
  return <Outlet key={user.id} />;
}
