import { Link, Navigate } from "react-router-dom";
import { useAuth } from "../../context/AuthContext";
import VerificationNotice from "./VerificationNotice";
import { dashboardPath, hasSellerOrderAccess } from "../../utils/dashboard";
import "./Auth.css";

export default function Account() {
  const { status, user, restoreSession } = useAuth();
  if (status === "guest") return <Navigate to="/login" replace />;

  return (
    <main className="container auth-page">
      <section className="auth-panel" aria-labelledby="account-heading">
        <h1 id="account-heading">Your account</h1>
        {status === "loading" && <p role="status">Checking your session…</p>}
        {status === "unavailable" && (
          <div className="auth-fields">
            <p role="status">We couldn’t check your session. Try again in a moment.</p>
            <button type="button" className="btn btn--ghost" onClick={restoreSession}>Retry session</button>
          </div>
        )}
        {user && !user.email_verified && <VerificationNotice key={user.id} />}
        {user && (
          <dl className="account-details">
            <div><dt>Name</dt><dd>{user.first_name} {user.last_name}</dd></div>
            <div><dt>Email</dt><dd>{user.email}</dd></div>
            <div><dt>Account type</dt><dd>{user.account_type}</dd></div>
            <div><dt>Email verification</dt><dd>{user.email_verified ? "Verified" : "Pending"}</dd></div>
            {user.buyer?.nickname && <div><dt>Nickname</dt><dd>{user.buyer.nickname}</dd></div>}
            {user.seller && (
              <>
                <div><dt>Storefront</dt><dd>{user.seller.storefront_name}</dd></div>
                <div><dt>Storefront role</dt><dd>{user.seller.role}</dd></div>
                {(!user.seller.membership_active || !user.seller.storefront_active) && (
                  <div><dt>Storefront access</dt><dd>Unavailable</dd></div>
                )}
              </>
            )}
          </dl>
        )}
        {hasSellerOrderAccess(user) && !user.seller.storefront_active && (
          <div className="auth-footer">
            <Link to="/seller/orders" className="btn btn--ghost">View storefront orders</Link>
          </div>
        )}
        {user && dashboardPath(user) !== "/account" && (
          <div className="auth-footer">
            <Link to={dashboardPath(user)} className="btn btn--ghost">Open dashboard</Link>
          </div>
        )}
      </section>
    </main>
  );
}
