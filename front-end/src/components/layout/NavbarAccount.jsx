import { useState } from "react";
import { Link } from "react-router-dom";
import { Bell } from "lucide-react";
import { useNotifications } from "../../context/NotificationsContext";
import { useAuth } from "../../context/AuthContext";
import { dashboardPath, notificationsPath } from "../../utils/dashboard";

export default function NavbarAccount() {
  const { status, user, logout, restoreSession } = useAuth();
  const { unreadCount } = useNotifications();
  const [loggingOut, setLoggingOut] = useState(false);
  const [error, setError] = useState("");

  async function handleLogout() {
    setError("");
    setLoggingOut(true);
    try {
      await logout();
    } catch (failure) {
      setError(failure.message);
    } finally {
      setLoggingOut(false);
    }
  }

  if (status === "loading") return <small role="status">Checking session…</small>;

  if (status === "authenticated") {
    const dashboard = dashboardPath(user);
    return (
      <>
        {dashboard !== "/account" && (
          <Link to={dashboard} className="btn btn--ghost">{user.account_type === "seller" ? "Sell" : "Dashboard"}</Link>
        )}
        <Link to={notificationsPath(user)} className="btn btn--ghost navbar__notifications"
          aria-label={unreadCount === undefined ? "Notifications" : `Notifications, ${unreadCount} unread`}>
          <Bell size={18} aria-hidden="true" />
          {unreadCount > 0 && <span aria-hidden="true">{unreadCount > 99 ? "99+" : unreadCount}</span>}
        </Link>
        <Link to="/account" className="btn btn--ghost">Account</Link>
        <button type="button" className="btn btn--ghost navbar__auth-button" onClick={handleLogout} disabled={loggingOut}>
          {loggingOut ? "Logging out…" : "Log out"}
        </button>
        {error && <p className="navbar__auth-error" role="alert">{error}</p>}
      </>
    );
  }

  return (
    <>
      <Link to="/login" className="btn btn--ghost">Log in</Link>
      <Link to="/signup" className="btn btn--primary">Sign up</Link>
      {status === "unavailable" && (
        <div className="navbar__auth-error">
          <small role="status">Session unavailable.</small>
          <button type="button" onClick={restoreSession}>Retry</button>
        </div>
      )}
    </>
  );
}
