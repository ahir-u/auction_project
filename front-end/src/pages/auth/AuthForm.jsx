import { useState } from "react";
import { Link, Navigate } from "react-router-dom";
import { useAuth } from "../../context/AuthContext";
import { dashboardPath } from "../../utils/dashboard";
import "./Auth.css";

export default function AuthForm({ mode }) {
  const { status, user, login, register } = useAuth();
  const [accountType, setAccountType] = useState("buyer");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const signingUp = mode === "signup";
  const title = signingUp ? "Create an account" : "Log in";

  if (status === "authenticated") return <Navigate to={dashboardPath(user)} replace />;

  async function handleSubmit(event) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    const passwordLength = Array.from(fields.password).length;
    if ((signingUp && passwordLength < 15) || passwordLength > 256) {
      setError(signingUp ? "Use a password between 15 and 256 characters." : "Use a password of up to 256 characters.");
      return;
    }
    if (signingUp && accountType === "seller" && Array.from(fields.storefront_name.trim()).length < 2) {
      setError("Enter a storefront name with at least 2 characters.");
      return;
    }
    if (signingUp && accountType === "buyer" && Array.from(fields.nickname.trim()).length === 1) {
      setError("Use at least 2 characters for your nickname, or leave it blank.");
      return;
    }

    setError("");
    setSubmitting(true);
    try {
      await (signingUp ? register(fields) : login(fields));
    } catch (failure) {
      setError(failure.message);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="container auth-page">
      <section className="auth-panel" aria-labelledby="auth-heading">
        <h1 id="auth-heading">{title}</h1>
        {status === "loading" && <p role="status">Checking your session…</p>}
        {status === "unavailable" && !error && (
          <p role="status" className="auth-notice">We couldn’t check your session. You can try {signingUp ? "signing up" : "logging in"} below.</p>
        )}
        <form className="auth-form" onSubmit={handleSubmit}>
          <fieldset disabled={submitting || status === "loading"} className="auth-fields">
            {signingUp && (
              <>
                <label>
                  Account type
                  <select name="account_type" value={accountType} onChange={(event) => setAccountType(event.target.value)}>
                    <option value="buyer">Buyer</option>
                    <option value="seller">Seller</option>
                  </select>
                </label>
                <div className="auth-form__row">
                  <label>
                    First name
                    <input name="first_name" autoComplete="given-name" maxLength={100} required />
                  </label>
                  <label>
                    Last name
                    <input name="last_name" autoComplete="family-name" maxLength={100} required />
                  </label>
                </div>
                {accountType === "seller" ? (
                  <label key="storefront">
                    Storefront name
                    <input name="storefront_name" autoComplete="organization" maxLength={120} required />
                  </label>
                ) : (
                  <label key="nickname">
                    Nickname (optional)
                    <input name="nickname" autoComplete="nickname" maxLength={40} />
                  </label>
                )}
                <label>
                  Phone (optional)
                  <input name="phone" type="tel" autoComplete="tel" maxLength={40} />
                </label>
              </>
            )}
            <label>
              Email
              <input name="email" type="email" autoComplete={signingUp ? "email" : "username"} maxLength={320} required />
            </label>
            <label>
              Password
              <input
                name="password"
                type="password"
                autoComplete={signingUp ? "new-password" : "current-password"}
                aria-describedby={signingUp ? "password-hint" : undefined}
                required
              />
              {signingUp && <small id="password-hint">Use at least 15 characters. Spaces are welcome.</small>}
            </label>
            {error && <p className="auth-notice" role="alert">{error}</p>}
            <button className="btn btn--primary" type="submit">
              {submitting ? (signingUp ? "Creating account…" : "Logging in…") : title}
            </button>
          </fieldset>
        </form>
        <p className="auth-footer">
          {signingUp ? "Already have an account? " : "New to Midas Touch? "}
          <Link to={signingUp ? "/login" : "/signup"}>{signingUp ? "Log in" : "Sign up"}</Link>
        </p>
      </section>
    </main>
  );
}
