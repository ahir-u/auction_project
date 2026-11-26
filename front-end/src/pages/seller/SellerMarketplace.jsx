import { Link, useLocation } from "react-router-dom";
import { useMarketplaceResource } from "../../hooks/useMarketplace";
import "./SellerMarketplace.css";

export function SellerError({ message, retry }) {
  return (
    <div className="seller-marketplace__error">
      <p role="alert">{message}</p>
      {retry && <button className="btn btn--ghost" type="button" onClick={retry}>Try again</button>}
    </div>
  );
}

export function SellerListings() {
  const listings = useMarketplaceResource("/api/seller/listings");
  const location = useLocation();
  return (
    <>
      <header className="seller-marketplace__heading">
        <h1>My listings</h1>
        <Link className="btn btn--primary" to="/seller/listings/new">Create listing</Link>
      </header>
      {location.state?.listingDeleted && <p role="status">Listing deleted.</p>}
      {listings.loading && <p role="status">Loading listings…</p>}
      {listings.error && <SellerError message={listings.error} retry={listings.retry} />}
      {listings.data?.length === 0 && <p>Your listings will appear here after you create them.</p>}
      {listings.data?.length > 0 && (
        <ul className="seller-marketplace__list">
          {listings.data.map((listing) => (
            <li key={listing.id}>
              {listing.images[0] && <img src={listing.images[0].url} alt="" loading="lazy" />}
              <div>
                <h2><Link to={`/seller/listings/${listing.id}`}>{listing.title}</Link></h2>
                <p>
                  {listing.is_bundle ? "Bundle" : "Single item"}
                  {" · "}
                  {listing.sale_state[0].toUpperCase() + listing.sale_state.slice(1)}
                  {listing.city && ` · ${listing.city}`}
                </p>
              </div>
              <Link className="btn btn--ghost" to={`/seller/listings/${listing.id}`} aria-label={`${listing.can_edit ? "Edit" : "View"} ${listing.title}`}>
                {listing.can_edit ? "Edit" : "View"}
              </Link>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
