import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useNotifications } from "../../context/NotificationsContext";
import { useNotificationResource } from "../../hooks/useNotificationResource";
import { OrderDetails } from "./OrderHistory";
import { PaymentButtons } from "./PaymentActions";

export default function BuyerOrder({ returned = false }) {
  const { id } = useParams();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const path = `/buyer/orders/${encodeURIComponent(id)}`;
  const { refresh, refreshEvents } = useNotifications();
  const orderResource = useNotificationResource(`/api/orders/${encodeURIComponent(id)}`, refreshEvents);
  const { data: order, loading, error } = orderResource;
  const cancelled = returned && params.get("cancelled") === "1";
  const values = params.getAll("token");
  const token = returned && !cancelled && values.length === 1 && /^[A-Z0-9]{1,36}$/.test(values[0]) ? values[0] : null;

  return (
    <section className="seller-marketplace" aria-labelledby="order-heading">
      <Link to="/buyer/orders">Back to orders</Link>
      <h1 className="dashboard-title" id="order-heading">{order?.listing_title ?? "Order details"}</h1>
      <p>PayPal Sandbox · Simulated payments</p>
      {loading && <p role="status">Loading order…</p>}
      {error && <p role="alert">{error} <button type="button" className="btn btn--ghost" onClick={refresh}>Try again</button></p>}
      {order && (
        <div className="seller-marketplace__panel">
          {order.image_urls[0] && <img src={order.image_urls[0]} alt={order.listing_title} width="140" height="140" />}
          <OrderDetails order={order} />
          {returned && order.status !== "paid" && (
            <p role="status">{cancelled ? "You left PayPal checkout. You can resume from your order." :
              token ? "Confirm payment to finish your purchase." : "The PayPal checkout token is missing or invalid."}</p>
          )}
          {returned && (cancelled || !token) ? <Link to={path}>Return to order</Link> : (
            <PaymentButtons order={order} refresh={refresh} token={token} onConfirmed={() => navigate(path, { replace: true })} />
          )}
        </div>
      )}
    </section>
  );
}
