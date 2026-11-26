import { useEffect } from "react";
import { Link, useParams } from "react-router-dom";
import { useAuth } from "../../../context/AuthContext";
import { useMarketplaceResource } from "../../../hooks/useMarketplace";
import { hasSellerWorkspace } from "../../../utils/dashboard";
import SellerAvatar from "../../../components/seller/SellerAvatar";
import NotFound from "../notfound/NotFound";
import "./SellerProfile.css";

export default function SellerProfile() {
  const { sellerId } = useParams();
  const profile = useMarketplaceResource(`/api/storefronts/${encodeURIComponent(sellerId)}`);
  if (profile.status === 404) return <NotFound />;
  if (profile.loading) return <main className="seller-profile"><p role="status">Loading storefront…</p></main>;
  if (profile.error) {
    return (
      <main className="seller-profile">
        <p role="alert">{profile.error}</p>
        <button className="btn btn--ghost" type="button" onClick={profile.retry}>Try again</button>
      </main>
    );
  }
  return <ProfileView seller={profile.data} />;
}

function ProfileView({ seller }) {
  const { user } = useAuth();
  const isMe = hasSellerWorkspace(user) && user.seller.storefront_id === seller.id;

  useEffect(() => {
    document.title = `${seller.name} · Midas Touch`;
  }, [seller.name]);

  return (
    <main className="seller-profile">
      <p className="seller-profile__crumbs">
        <Link to="/">Home</Link> <span aria-hidden="true">/</span> {seller.name}
      </p>

      <header className="seller-profile__head">
        <SellerAvatar seller={seller} size={104} />
        <div className="seller-profile__headtext">
          <h1 className="seller-profile__name">{seller.name}</h1>
          {seller.city && <p className="seller-profile__meta">{seller.city}</p>}
        </div>
        {isMe && <Link to="/seller/auctions" className="seller-profile__manage">Manage my auctions</Link>}
      </header>

      {seller.description && <p className="seller-profile__bio">{seller.description}</p>}
      {(seller.address || seller.instagram_url) && (
        <dl className="seller-profile__stats">
          {seller.address && <div><dt>Shop address</dt><dd>{seller.address}</dd></div>}
          {seller.instagram_url && <div><dt>Social</dt><dd><a href={seller.instagram_url}>Instagram</a></dd></div>}
        </dl>
      )}

      <section className="seller-profile__section" aria-labelledby="storefront-auctions">
        <h2 id="storefront-auctions" className="seller-profile__heading">Auctions</h2>
        <p>Browse the marketplace to see live auctions.</p>
        <Link to="/auctions">Browse all auctions</Link>
      </section>
    </main>
  );
}
