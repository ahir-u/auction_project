import { useState } from "react";
import { Link } from "react-router-dom";
import { useNotifications } from "../../context/NotificationsContext";
import { useNotificationResource } from "../../hooks/useNotificationResource";
import { formatCents } from "../../utils/money";
import { formatEndDate } from "../../utils/time";
import { PaymentButtons } from "./PaymentActions";
import { paymentLabel } from "./paymentLabel";

export function OrderDetails({ order }) {
  return (
    <>
      <p><strong>{formatCents(order.amount_cents, order.currency_code)}</strong> · {order.storefront.name}</p>
      <p>{paymentLabel(order)}</p>
      <p>Order placed <time dateTime={order.created_at}>{formatEndDate(order.created_at)}</time></p>
      {order.paid_at && <p>Paid <time dateTime={order.paid_at}>{formatEndDate(order.paid_at)}</time></p>}
    </>
  );
}

export default function OrderHistory({ seller = false, payments = false }) {
  const [cursors, setCursors] = useState([]);
  const params = new URLSearchParams();
  if (payments) params.set("payment", "true");
  if (cursors.length) params.set("cursor", cursors.at(-1));
  const { refresh, refreshEvents } = useNotifications();
  const resource = useNotificationResource(`/api/${seller ? "seller" : "buyer"}/orders?${params}`, refreshEvents);
  const orders = resource.data?.orders ?? [];
  const title = payments ? "Payments" : "Orders";
  const empty = payments ? "You haven’t started a payment yet." :
    seller ? "No purchases from your auctions yet." : "You haven’t won an auction yet.";

  return (
    <section className="notification-inbox seller-marketplace" aria-labelledby="orders-heading">
      <div className="seller-marketplace__heading">
        <h1 className="dashboard-title" id="orders-heading">{title}</h1>
        <button className="btn btn--ghost" type="button" disabled={resource.loading} onClick={refresh}>Refresh</button>
      </div>
      <p>PayPal Sandbox · Simulated payments</p>
      {payments && <p><Link to="/buyer/orders">View won items and start checkout</Link></p>}
      {resource.loading && <p role="status">Loading {title.toLowerCase()}…</p>}
      {resource.error && <p role="alert">{resource.error}</p>}
      {resource.data && orders.length === 0 && <p className="seller-marketplace__panel">{empty}</p>}
      {orders.length > 0 && (
        <ul className="notification-inbox__list">
          {orders.map((order) => (
            <li key={order.id} className="seller-marketplace__panel">
              <h2>{seller ? order.listing_title : <Link to={`/buyer/orders/${order.id}`}>{order.listing_title}</Link>}</h2>
              <OrderDetails order={order} />
              {!seller && <PaymentButtons order={order} refresh={refresh} />}
            </li>
          ))}
        </ul>
      )}
      {(cursors.length > 0 || resource.data?.next_cursor) && (
        <nav className="notification-inbox__controls" aria-label="Order pages">
          <button type="button" className="btn btn--ghost" disabled={cursors.length === 0}
            onClick={() => setCursors(cursors.slice(0, -1))}>Previous</button>
          <button type="button" className="btn btn--ghost" disabled={!resource.data?.next_cursor}
            onClick={() => setCursors([...cursors, resource.data.next_cursor])}>Next</button>
        </nav>
      )}
    </section>
  );
}
