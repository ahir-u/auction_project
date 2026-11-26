import { Link } from "react-router-dom";
import SellerAvatar from "../components/seller/SellerAvatar";

export default function DashboardHeader({ name, label, verified, children }) {
  return (
    <header className="seller-area__head">
      <div className="seller-area__who">
        <SellerAvatar seller={{ name }} size={44} />
        <div>
          <span className="seller-area__label">{label}</span>
          <strong className="seller-area__name">{name}</strong>
          {verified
            ? <span className="seller-area__email">Email verified</span>
            : <Link to="/account" className="seller-area__email">Verify your email</Link>}
        </div>
      </div>
      <nav className="seller-area__nav" aria-label={label}>
        {children}
      </nav>
    </header>
  );
}
