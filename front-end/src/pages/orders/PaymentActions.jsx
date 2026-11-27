import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useAuth } from "../../context/AuthContext";
import { useMarketplace } from "../../hooks/useMarketplace";

export function PaymentButtons({ order, refresh, token, onConfirmed }) {
  const { user } = useAuth();
  const request = useMarketplace();
  const navigate = useNavigate();
  const operation = useRef(null);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState(null);

  useEffect(() => () => operation.current?.abort(), []);

  async function submit(action) {
    if (operation.current) return;
    const controller = new AbortController();
    operation.current = controller;
    setBusy(true);
    setFeedback(null);
    try {
      const result = await request(`/api/orders/${order.id}/${action}`, {
        method: "POST",
        headers: { "X-Expected-Account": user.id },
        data: action === "capture" ? { token } : {},
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      if (result.approval_url) {
        window.location.assign(result.approval_url);
        return;
      }
      if (result.approval_token) {
        navigate(`/buyer/orders/${order.id}/checkout?token=${encodeURIComponent(result.approval_token)}`);
        return;
      }
      setFeedback({ message: result.status === "processing" ? "Payment is still processing. Check its status again shortly." :
        result.status === "failed" ? "PayPal confirmed that the payment failed. You can start checkout again." : "Payment confirmed." });
      if (result.status === "paid") {
        onConfirmed?.();
      }
      refresh();
    } catch (error) {
      if (!controller.signal.aborted) setFeedback({ error: error.message });
    } finally {
      if (operation.current === controller) {
        operation.current = null;
        if (!controller.signal.aborted) setBusy(false);
      }
    }
  }

  const actions = order.payment_actions;
  return (
    <div className="notification-inbox__controls">
      {actions.includes("checkout") && !token && (
        <button type="button" className="btn btn--ghost" onClick={() => submit("checkout")} disabled={busy}>
          {order.payment_status === "approval_required" ? "Resume PayPal checkout" : "Pay with PayPal Sandbox"}
        </button>
      )}
      {actions.includes("capture") && token && (
        <button type="button" className="btn btn--ghost" onClick={() => submit("capture")} disabled={busy}>Confirm Sandbox payment</button>
      )}
      {actions.includes("reconcile") && (
        <button type="button" className="btn btn--ghost" onClick={() => submit("reconcile")} disabled={busy}>Check payment</button>
      )}
      {busy && <p role="status">Contacting PayPal Sandbox…</p>}
      {feedback?.error && <p role="alert">{feedback.error}</p>}
      {feedback?.message && <p role="status">{feedback.message}</p>}
    </div>
  );
}
