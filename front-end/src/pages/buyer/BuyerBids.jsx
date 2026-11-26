import { useState } from "react";
import { Link } from "react-router-dom";
import { useMarketplaceResource } from "../../hooks/useMarketplace";
import { formatCents } from "../../utils/money";
import { formatEndDate } from "../../utils/time";

const labels = {
  winning: "Winning",
  outbid: "Outbid",
  awaiting_finalization: "Awaiting finalization",
  won: "Won",
  lost: "Lost",
  closed: "Closed",
};

export default function BuyerBids() {
  const [offset, setOffset] = useState(0);
  const pageSize = 24;
  const bids = useMarketplaceResource(`/api/buyer/bids?limit=${pageSize}&offset=${offset}`);

  return (
    <>
      {bids.loading && <p role="status">Loading your bids…</p>}
      {bids.error && (
        <div className="buyer-dashboard__empty">
          <p role="alert">{bids.error}</p>
          <button className="btn btn--ghost" type="button" onClick={bids.retry}>Try again</button>
        </div>
      )}
      {bids.data?.items.length === 0 && (
        <div className="buyer-dashboard__empty">
          <p>{offset > 0 ? "No more auctions on this page." : "You haven’t placed any bids yet."}</p>
          <Link to="/auctions">Browse live auctions</Link>
        </div>
      )}
      {bids.data?.items.length > 0 && (
        <ul className="buyer-dashboard__bids">
          {bids.data.items.map((bid) => (
            <li className="buyer-dashboard__empty" key={bid.auction_id}>
              <div className="buyer-dashboard__heading">
                <h2>{bid.publicly_visible ? <Link to={`/auction/${bid.auction_id}`}>{bid.listing_title}</Link> : bid.listing_title}</h2>
                <strong>{labels[bid.bidding_status]}</strong>
              </div>
              <dl className="account-details">
                <div><dt>Your highest bid</dt><dd>{formatCents(bid.own_highest_bid_cents, bid.currency_code)}</dd></div>
                <div><dt>Current highest bid</dt><dd>{bid.current_highest_bid_cents === null ? "—" : formatCents(bid.current_highest_bid_cents, bid.currency_code)}</dd></div>
                <div><dt>Your accepted bids</dt><dd>{bid.bid_count}</dd></div>
                <div><dt>Deadline</dt><dd>{formatEndDate(bid.ends_at)}</dd></div>
                {bid.final_price_cents !== null && (
                  <div><dt>Final price</dt><dd>{formatCents(bid.final_price_cents, bid.currency_code)}</dd></div>
                )}
              </dl>
            </li>
          ))}
        </ul>
      )}
      {(offset > 0 || bids.data?.has_more) && (
        <div className="buyer-dashboard__heading" role="group" aria-label="Bidding activity pages">
          <button className="btn btn--ghost" type="button" disabled={offset === 0 || bids.loading}
            onClick={() => setOffset(offset - pageSize)}>Previous page</button>
          <button className="btn btn--ghost" type="button" disabled={!bids.data?.has_more}
            onClick={() => setOffset(offset + pageSize)}>Next page</button>
        </div>
      )}
    </>
  );
}
