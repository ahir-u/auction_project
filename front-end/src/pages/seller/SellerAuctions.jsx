import { Link } from "react-router-dom";
import { useMarketplaceResource } from "../../hooks/useMarketplace";
import { formatCents } from "../../utils/money";
import { auctionStatus } from "./auctionStatus";
import { SellerError } from "./SellerMarketplace";

export default function SellerAuctions() {
  const auctions = useMarketplaceResource("/api/seller/auctions");
  return (
    <>
      <header className="seller-marketplace__heading">
        <h1>My auctions</h1>
        <Link className="btn btn--primary" to="/seller/auctions/new">Create auction</Link>
      </header>
      {auctions.loading && <p role="status">Loading auctions…</p>}
      {auctions.error && <SellerError message={auctions.error} retry={auctions.retry} />}
      {auctions.data?.length === 0 && <p>Save an auction draft to get started.</p>}
      {auctions.data?.length > 0 && (
        <ul className="seller-marketplace__list">
          {auctions.data.map((auction) => (
            <li key={auction.id}>
              <div>
                <h2><Link to={`/seller/auctions/${auction.id}`}>{auction.listing_title}</Link></h2>
                <p>{auctionStatus[auction.effective_status]} · {formatCents(auction.starting_price_cents, auction.currency_code)} starting price</p>
              </div>
              <Link className="btn btn--ghost" to={`/seller/auctions/${auction.id}`}>
                {auction.status === "draft" ? "Edit draft" : "View auction"}
              </Link>
              {auction.starts_at && <Link to={`/auction/${auction.id}`}>Public page</Link>}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
