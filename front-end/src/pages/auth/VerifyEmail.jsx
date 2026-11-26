import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { useAuth } from "../../context/AuthContext";
import "./Auth.css";

export default function VerifyEmail() {
  const { hash } = useLocation();
  const navigate = useNavigate();
  const { status, verifyEmail, refreshSession } = useAuth();
  const [outcome, setOutcome] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef(null);
  const candidate = new URLSearchParams(hash.slice(1)).get("token");
  const token = /^[A-Za-z0-9_-]{43}$/.test(candidate ?? "") ? candidate : null;
  const accountLink = status === "authenticated" ? "/account" : "/login";
  const accountLabel = status === "authenticated" ? "Go to your account" : "Log in";

  useEffect(() => {
    if (hash && !token) navigate("/verify-email", { replace: true });
  }, [hash, token, navigate]);

  useEffect(() => () => pending.current?.abort(), []);

  function finish(result) {
    setOutcome(result);
    navigate("/verify-email", { replace: true });
  }

  async function confirm() {
    const request = new AbortController();
    pending.current = request;
    setSubmitting(true);
    setError("");
    try {
      await verifyEmail(token, request.signal);
      if (request.signal.aborted) return;
      finish("verified");
      refreshSession();
    } catch (failure) {
      if (request.signal.aborted) return;
      if (failure.code === "invalid_verification_token") finish("invalid");
      else setError(failure.message);
    } finally {
      if (!request.signal.aborted) setSubmitting(false);
      if (pending.current === request) pending.current = null;
    }
  }

  return (
    <main className="container auth-page">
      <section className="auth-panel" aria-labelledby="verification-heading">
        <h1 id="verification-heading">Verify your email</h1>
        {token ? (
          <div className="auth-fields">
            <p>Confirm the email address linked to this message.</p>
            {error && <p className="auth-notice" role="alert">{error}</p>}
            <button type="button" className="btn btn--primary" onClick={confirm} disabled={submitting}>
              {submitting ? "Verifying…" : "Confirm email"}
            </button>
          </div>
        ) : outcome === "verified" ? (
          <p role="status">The email address linked to this message is verified.</p>
        ) : (
          <p className="auth-notice" role="alert">
            This verification link is invalid or has expired. You can request a new one from your account.
          </p>
        )}
        <p className="auth-footer"><Link to={accountLink}>{accountLabel}</Link></p>
      </section>
    </main>
  );
}
