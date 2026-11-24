import { NavLink, Link, Outlet } from "react-router-dom";
import "./SellerLayout.css";
import SellerAvatar from "../components/seller/SellerAvatar";
import { useCurrentSeller } from "../hooks/useCurrentSeller";

// Wraps every page under /seller: a small header with the shop name and its own menu.
// TODO when login exists: only let sellers in here.
export default function SellerLayout() {
  const seller = useCurrentSeller();
  const linkClass = ({ isActive }) => (isActive ? "is-active" : undefined);

  return (
    <main className="seller-area">
      <header className="seller-area__head">
        <div className="seller-area__who">
          <SellerAvatar seller={seller} size={44} />
          <div>
            <span className="seller-area__label">Seller dashboard</span>
            <strong className="seller-area__name">{seller.name}</strong>
          </div>
        </div>

        <nav className="seller-area__nav" aria-label="Seller">
          <NavLink to="/seller/auctions" className={linkClass}>My auctions</NavLink>
          <NavLink to="/seller/new" className={linkClass}>Start an auction</NavLink>
          <Link to={`/sellers/${seller.id}`}>Public profile</Link>
        </nav>
      </header>

      <Outlet />
    </main>
  );
}
