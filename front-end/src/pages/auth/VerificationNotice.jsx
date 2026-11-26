import { useEffect, useState } from "react";
import { useAuth } from "../../context/AuthContext";

export default function VerificationNotice() {
  const { verification, resendVerification, refreshSession } = useAuth();
  const [retryAt, setRetryAt] = useState(verification?.retryAt ?? 0);
  const [clock, setClock] = useState(Date.now);
  const [submitting, setSubmitting] = useState(false);
  const [message, setMessage] = useState(() => {
    if (verification?.delivery === "sent") return "Verification email sent. Open the link in your inbox to confirm your address.";
    if (verification?.delivery === "failed") return "Your account is ready. We couldn’t send the verification email. You can request a new one below.";
    return "";
  });
  const [error, setError] = useState("");
  const remaining = Math.max(0, Math.ceil((retryAt - clock) / 1000));
  const waiting = remaining > 0;

  useEffect(() => {
    if (!waiting) return;
    const timer = window.setInterval(() => setClock(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [waiting]);

  function startCooldown(seconds) {
    const now = Date.now();
    setClock(now);
    setRetryAt(now + seconds * 1000);
  }

  async function resend() {
    setSubmitting(true);
    setError("");
    setMessage("");
    try {
      const result = await resendVerification();
      startCooldown(result.verification_retry_after_seconds);
      setMessage("Verification email sent. Open the newest link in your inbox to confirm your address.");
    } catch (failure) {
      if (failure.retryAfter > 0) startCooldown(failure.retryAfter);
      setError(failure.message);
      if (failure.code === "email_already_verified") refreshSession();
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="verification-notice auth-fields" aria-labelledby="verify-account-heading">
      <h2 id="verify-account-heading">Confirm your email address</h2>
      {message ? <p role="status">{message}</p> : !error && <p>Open your newest verification link or request another email.</p>}
      {error && <p className="auth-notice" role="alert">{error}</p>}
      <button type="button" className="btn btn--ghost" onClick={resend} disabled={submitting || waiting}>
        {submitting ? "Sending…" : waiting ? `Resend in ${remaining}s` : "Resend verification email"}
      </button>
    </section>
  );
}
