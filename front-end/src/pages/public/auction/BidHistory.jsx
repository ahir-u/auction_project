import { useEffect, useState } from "react";
import { useMarketplaceResource } from "../../../hooks/useMarketplace";
import { formatCents } from "../../../utils/money";
import { formatEndDate } from "../../../utils/time";

const pageSize = 10;

export default function BidHistory({ item, refresh }) {
  const [offset, setOffset] = useState(0);
  const history = useMarketplaceResource(`/api/auctions/${item.id}/bids?limit=${pageSize}&offset=${offset}`, item.bid_count);

  useEffect(() => {
    if (history.status === 404) void refresh();
  }, [history.status, refresh]);

  return (
    <section className="auction-view__section" aria-labelledby="bid-history">
      <h2 className="auction-view__heading" id="bid-history">Bid history</h2>
      {history.loading && <p role="status">Loading accepted bids…</p>}
      {history.error && (
        <div>
          <p role="alert">{history.error}</p>
          <button className="btn btn--ghost" type="button" onClick={history.retry}>Try again</button>
        </div>
      )}
      {history.data?.items.length === 0 && <p>No accepted bids yet.</p>}
      {history.data?.items.length > 0 && (
        <ul className="bid-history">
          {history.data.items.map((bid) => (
            <li key={bid.id}>
              <strong>{formatCents(bid.amount_cents, item.currency_code)}</strong>
              <span>{bid.bidder_label}</span>
              <time dateTime={bid.accepted_at}>{formatEndDate(bid.accepted_at)}</time>
            </li>
          ))}
        </ul>
      )}
      {(offset > 0 || history.data?.has_more) && (
        <div className="bid-pages" role="group" aria-label="Bid history pages">
          <button className="btn btn--ghost" type="button" disabled={offset === 0 || history.loading}
            onClick={() => setOffset(offset - pageSize)}>Newer bids</button>
          <button className="btn btn--ghost" type="button" disabled={!history.data?.has_more}
            onClick={() => setOffset(offset + pageSize)}>Older bids</button>
        </div>
      )}
    </section>
  );
}
