import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useAuth } from "../../../context/AuthContext";
import { useMarketplace } from "../../../hooks/useMarketplace";
import { centsInput, formatCents, parseBidCents } from "../../../utils/money";

const refreshAfterConflict = new Set([
  "auction_expired", "auction_not_active", "bid_too_low", "already_highest_bidder", "bid_limit_reached", "not_found",
]);

function readAttempts(key) {
  try {
    const saved = JSON.parse(sessionStorage.getItem(key));
    if (Array.isArray(saved)) {
      return saved.filter((attempt) =>
        typeof attempt?.key === "string" && Number.isSafeInteger(attempt.amount) && attempt.amount > 0);
    }
  } catch {
    return [];
  }
  return [];
}

function updateStoredAttempt(key, attempt, retain) {
  try {
    const attempts = readAttempts(key).filter((saved) => saved.key !== attempt.key);
    if (retain) attempts.push(attempt);
    if (attempts.length) sessionStorage.setItem(key, JSON.stringify(attempts));
    else sessionStorage.removeItem(key);
  } catch {
    return;
  }
}

export default function BidForm({ auctionId, currency, minimumBid, refresh }) {
  const { user, status } = useAuth();
  if (user?.account_type === "buyer") {
    return <BuyerBidForm key={user.id} userId={user.id} verified={user.email_verified}
      auctionId={auctionId} currency={currency} minimumBid={minimumBid} refresh={refresh} />;
  }
  if (minimumBid !== null && status === "guest") {
    return <p><Link to="/login">Log in as a buyer</Link> to place a bid.</p>;
  }
  return null;
}

function BuyerBidForm({ userId, verified, auctionId, currency, minimumBid, refresh }) {
  const request = useMarketplace();
  const storageKey = `auction-bid-attempt:${userId}:${auctionId}`;
  const [attempts, setAttempts] = useState(() => readAttempts(storageKey));
  const [amount, setAmount] = useState(() => attempts.length ? centsInput(attempts.at(-1).amount) : "");
  const [feedback, setFeedback] = useState(null);
  const [pending, setPending] = useState(false);
  const submitting = useRef(false);

  function clearAttempt(attempt) {
    setAttempts((current) => current.filter((saved) => saved.key !== attempt.key));
    updateStoredAttempt(storageKey, attempt, false);
  }

  async function sendBid(next, retrying = false) {
    if (submitting.current) return;
    submitting.current = true;
    setPending(true);
    setFeedback(null);
    if (!retrying) setAttempts((current) => [...current, next]);
    updateStoredAttempt(storageKey, next, true);
    try {
      const accepted = await request(`/api/auctions/${encodeURIComponent(auctionId)}/bids`, {
        method: "POST",
        data: { amount_cents: next.amount },
        headers: { "Idempotency-Key": next.key },
      });
      if (accepted?.auction_id !== auctionId || typeof accepted.id !== "string" ||
          accepted.amount_cents !== next.amount || typeof accepted.accepted_at !== "string") {
        throw new Error("The server did not confirm this bid.");
      }
      setFeedback({ message: `Accepted bid confirmed for ${formatCents(accepted.amount_cents, currency)}.` });
      setAmount("");
      clearAttempt(next);
      void refresh();
    } catch (error) {
      if (!error.status || error.status >= 500 || !error.code) {
        setFeedback({ error: "Acceptance could not be confirmed. Retry this bid to check its outcome." });
        void refresh();
      } else if (retrying && (error.status === 401 || error.status === 403)) {
        setFeedback({ error: error.message });
      } else {
        clearAttempt(next);
        setFeedback({ error: error.message });
        if (refreshAfterConflict.has(error.code) || error.status === 404) void refresh();
      }
    } finally {
      submitting.current = false;
      setPending(false);
    }
  }

  function submit(event) {
    event.preventDefault();
    if (minimumBid === null || submitting.current) return;
    const cents = parseBidCents(amount);
    if (cents === null) {
      setFeedback({ error: "Enter a USD bid up to $10,000 with up to two decimal places." });
      return;
    }
    void sendBid({ key: crypto.randomUUID(), amount: cents });
  }

  return (
    <>
      {minimumBid !== null && (
        <form className="bidbox__form" onSubmit={submit}>
          <label htmlFor="bid-amount">Your bid (USD)</label>
          <div>
            <input id="bid-amount" inputMode="decimal" value={amount}
              onChange={(event) => setAmount(event.target.value)} placeholder={centsInput(minimumBid)}
              disabled={pending} required />
            <button className="btn btn--primary" type="submit" disabled={pending}>
              {attempts.length > 0 && !pending ? "Place new bid" : "Place bid"}
            </button>
          </div>
          {!verified && <p><Link to="/account">Verify your email</Link> to bid.</p>}
        </form>
      )}
      {pending && <p role="status">Submitting bid…</p>}
      {feedback?.error && <p className="bidbox__status" role="alert">{feedback.error}</p>}
      {feedback?.message && <p className="bidbox__status" role="status">{feedback.message}</p>}
      {!pending && attempts.map((attempt) => (
        <p key={attempt.key}>
          <button className="btn btn--ghost" type="button" onClick={() => void sendBid(attempt, true)}>
            Retry bid of {formatCents(attempt.amount, currency)}
          </button>
        </p>
      ))}
    </>
  );
}
