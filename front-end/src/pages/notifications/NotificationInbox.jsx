import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { Bell, CircleCheck, CircleMinus, Flag, Gavel, Trophy } from "lucide-react";
import { useNotifications } from "../../context/NotificationsContext";
import { useMarketplace } from "../../hooks/useMarketplace";
import { useNotificationResource } from "../../hooks/useNotificationResource";
import { formatCents } from "../../utils/money";
import { formatEndDate } from "../../utils/time";
import "./NotificationInbox.css";

const icons = {
  outbid: Gavel,
  auction_won: Trophy,
  auction_lost: CircleMinus,
  seller_auction_ended: Flag,
  payment_completed: CircleCheck,
  seller_payment_received: CircleCheck,
};

function description(kind, payload) {
  const amount = Number.isSafeInteger(payload.amount_cents) && payload.amount_cents > 0 &&
    payload.currency === "USD" ? formatCents(payload.amount_cents, payload.currency) : null;
  switch (kind) {
    case "outbid":
      return amount ? `You were outbid. The higher bid was ${amount}.` : "You were outbid.";
    case "auction_won":
      return amount ? `You won with a bid of ${amount}.` : "You won this auction.";
    case "auction_lost":
      return "This auction ended and another bidder won.";
    case "seller_auction_ended":
      if (payload.outcome === "unsold") return "Your auction ended unsold.";
      if (payload.outcome === "winner_selected") {
        return amount ? `Your auction ended with a winning bid of ${amount}.` : "Your auction ended with a winner.";
      }
      return "Your auction ended.";
    case "payment_completed":
      return amount ? `Your ${amount} PayPal Sandbox payment was confirmed.` : "Your PayPal Sandbox payment was confirmed.";
    case "seller_payment_received":
      return "This order was paid through the platform’s simulated PayPal merchant account.";
    default:
      return "You have an update.";
  }
}

function NotificationRow({ item, busy, markRead }) {
  const payload = item.payload ?? {};
  const title = typeof payload.listing_title === "string" ? payload.listing_title : "Auction update";
  const auctionPath = typeof payload.auction_id === "string" && /^[1-9]\d*$/.test(payload.auction_id)
    ? `/auction/${payload.auction_id}` : null;
  const orderID = typeof payload.order_id === "string" && /^[1-9]\d*$/.test(payload.order_id) ? payload.order_id : null;
  const orderPaths = {
    auction_won: "/buyer/orders",
    payment_completed: orderID ? `/buyer/orders/${orderID}` : "/buyer/orders",
    seller_payment_received: "/seller/orders",
  };
  const orderPath = Object.hasOwn(orderPaths, item.event_type) ? orderPaths[item.event_type] : null;
  const Icon = Object.hasOwn(icons, item.event_type) ? icons[item.event_type] : Bell;

  return (
    <li className="notification-inbox__row">
      <Icon size={20} aria-hidden="true" />
      <div>
        <h2>{auctionPath ? <Link to={auctionPath}>{title}</Link> : title}</h2>
        <p>{description(item.event_type, payload)}</p>
        {orderPath && <p><Link to={orderPath}>View order{item.event_type === "payment_completed" ? "" : "s"}</Link></p>}
        <time dateTime={item.created_at}>{formatEndDate(item.created_at)}</time>
        {!item.read_at && <span className="notification-inbox__unread">Unread</span>}
      </div>
      {!item.read_at && (
        <button className="btn btn--ghost" type="button" disabled={busy} onClick={() => markRead(item.id)}>
          Mark as read
        </button>
      )}
    </li>
  );
}

const inboxPath = "/api/notifications";

export default function NotificationInbox() {
  const { unreadCount, refresh, refreshEvents } = useNotifications();
  const request = useMarketplace();
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [cursors, setCursors] = useState([]);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");
  const mutation = useRef(null);
  const params = new URLSearchParams();
  if (unreadOnly) params.set("unread", "true");
  if (cursors.length) params.set("cursor", cursors.at(-1));

  const { data, error, loading } = useNotificationResource(`${inboxPath}?${params}`, refreshEvents);
  const items = data?.notifications ?? [];
  const hasUnread = unreadCount > 0 || items.some((item) => !item.read_at);

  useEffect(() => {
    refresh();
  }, [refresh]);

  useEffect(() => () => mutation.current?.abort(), [refreshEvents]);

  async function markRead(id) {
    if (mutation.current) return;
    const controller = new AbortController();
    mutation.current = controller;
    setBusy(true);
    setActionError("");
    const action = id ? `${encodeURIComponent(id)}/read` : "read-all";
    try {
      await request(`${inboxPath}/${action}`, { method: "PATCH", signal: controller.signal });
      if (!controller.signal.aborted) refresh();
    } catch (failure) {
      if (!controller.signal.aborted) setActionError(failure.message);
    } finally {
      if (mutation.current === controller) {
        mutation.current = null;
        if (!controller.signal.aborted) setBusy(false);
      }
    }
  }

  function show(unread) {
    if (unreadOnly === unread) return;
    setUnreadOnly(unread);
    setCursors([]);
    setActionError("");
  }

  return (
    <section className="notification-inbox seller-marketplace" aria-labelledby="notification-heading">
      <div className="seller-marketplace__heading">
        <h1 className="dashboard-title" id="notification-heading">Notifications</h1>
        <button type="button" className="btn btn--ghost" disabled={busy || !hasUnread} onClick={() => markRead()}>
          Mark all as read
        </button>
      </div>
      <div className="notification-inbox__controls" role="group" aria-label="Show notifications">
        <button type="button" className="btn btn--ghost" aria-pressed={!unreadOnly} onClick={() => show(false)}>All</button>
        <button type="button" className="btn btn--ghost" aria-pressed={unreadOnly} onClick={() => show(true)}>Unread</button>
      </div>
      {loading && <p role="status">Loading notifications…</p>}
      {actionError && <p role="alert">{actionError}</p>}
      {error && (
        <div className="notification-inbox__controls">
          <p role="alert">{error}</p>
          <button type="button" className="btn btn--ghost" onClick={refresh}>Try again</button>
        </div>
      )}
      {data && items.length === 0 && (
        <p className="seller-marketplace__panel" role="status">
          {unreadOnly ? "No unread notifications on this page." : "No notifications on this page."}
        </p>
      )}
      {items.length > 0 && (
        <ul className="notification-inbox__list">
          {items.map((item) => <NotificationRow key={item.id} item={item} busy={busy} markRead={markRead} />)}
        </ul>
      )}
      {(cursors.length > 0 || data?.next_cursor) && (
        <nav className="notification-inbox__controls" aria-label="Notification pages">
          <button type="button" className="btn btn--ghost" disabled={cursors.length === 0}
            onClick={() => setCursors(cursors.slice(0, -1))}>Previous</button>
          <button type="button" className="btn btn--ghost" disabled={!data?.next_cursor}
            onClick={() => setCursors([...cursors, data.next_cursor])}>Next</button>
        </nav>
      )}
    </section>
  );
}
