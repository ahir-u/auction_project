import { NavLink, Link, Outlet, useMatch } from "react-router-dom";
import { useAuth } from "../context/AuthContext";
import DashboardHeader from "./DashboardHeader";
import "../pages/seller/SellerMarketplace.css";
import "./SellerLayout.css";

export default function SellerLayout() {
  const { user } = useAuth();
  const seller = user.seller;
  const starting = !!useMatch("/seller/auctions/new");
  const linkClass = ({ isActive }) => (isActive ? "is-active" : undefined);

  return (
    <main className="seller-area">
      <DashboardHeader name={seller.storefront_name} label="Seller dashboard" verified={user.email_verified}>
        <NavLink to="/seller/auctions" end={starting} className={linkClass}>My auctions</NavLink>
        <NavLink to="/seller/auctions/new" className={linkClass}>Start an auction</NavLink>
        <NavLink to="/seller/listings" className={linkClass}>My listings</NavLink>
        {seller.role === "owner" && <NavLink to="/seller/storefront" className={linkClass}>Storefront settings</NavLink>}
        <NavLink to="/seller/notifications" className={linkClass}>Notifications</NavLink>
        <Link to={`/sellers/${seller.storefront_id}`}>Public profile</Link>
      </DashboardHeader>
      <div className="seller-marketplace"><Outlet /></div>
    </main>
  );
}
