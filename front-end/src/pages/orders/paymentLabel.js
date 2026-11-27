const unavailable = {
  disabled: "Awaiting payment · PayPal Sandbox is unavailable.",
  over_limit: "Awaiting payment · This order exceeds the USD 10,000 checkout limit.",
  manual_review: "Awaiting payment · This payment needs manual review.",
  verification_required: "Awaiting payment · Verify your email to pay.",
};

const paymentStates = {
  approval_required: "Awaiting PayPal approval",
  capture_pending: "PayPal payment pending",
  capture_uncertain: "Payment processing",
  creating: "Preparing PayPal checkout",
  failed: "Payment failed · Awaiting payment",
};

export function paymentLabel(order) {
  if (order.status === "paid") return "Paid through PayPal Sandbox";
  return unavailable[order.payment_availability] ?? paymentStates[order.payment_status] ?? "Awaiting payment";
}
