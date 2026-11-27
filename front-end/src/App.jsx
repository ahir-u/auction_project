import { BrowserRouter, Navigate, Routes, Route } from "react-router-dom";
import PublicLayout from "./layouts/PublicLayout";
import Home from "./pages/public/home";
import Catalogue from "./pages/public/catalogue";
import NotFound from "./pages/public/notfound/NotFound";
import Account from "./pages/auth/Account";
import AuthForm from "./pages/auth/AuthForm";
import VerifyEmail from "./pages/auth/VerifyEmail";
import AuctionDetail from "./pages/public/auction/AuctionDetail";
import { SellerListings } from "./pages/seller/SellerMarketplace";
import DashboardAccess from "./layouts/DashboardAccess";
import SellerLayout from "./layouts/SellerLayout";
import BuyerLayout from "./layouts/BuyerLayout";
import BuyerDashboard, { BuyerActivity } from "./pages/buyer/BuyerDashboard";
import SellerProfile from "./pages/public/sellerProfile/SellerProfile";
import SellerListingEditor from "./pages/seller/SellerListingEditor";
import MyAuctions from "./pages/seller/myAuctions/MyAuctions";
import SellerAuctionEditor from "./pages/seller/SellerAuctionEditor";
import NotificationInbox from "./pages/notifications/NotificationInbox";
import OrderHistory from "./pages/orders/OrderHistory";
import BuyerOrder from "./pages/orders/BuyerOrder";
import SellerStorefront from "./pages/seller/SellerStorefront";

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/verify-email" element={<VerifyEmail />} />
        <Route element={<PublicLayout />}>
          <Route path="/" element={<Home />} />
          <Route path="/category/:categoryId" element={<Catalogue />} />
          <Route path="/auctions" element={<Catalogue />} />
          <Route path="/auction/:auctionId" element={<AuctionDetail />} />
          <Route path="/login" element={<AuthForm key="login" mode="login" />} />
          <Route path="/signup" element={<AuthForm key="signup" mode="signup" />} />
          <Route path="/account" element={<Account />} />
          <Route path="/sellers/:sellerId" element={<SellerProfile />} />
          <Route element={<DashboardAccess />}>
            <Route path="/notifications" element={<main className="seller-area"><NotificationInbox /></main>} />
          </Route>
          <Route element={<DashboardAccess type="buyer" />}>
            <Route path="/buyer" element={<BuyerLayout />}>
              <Route index element={<BuyerDashboard />} />
              <Route path="notifications" element={<NotificationInbox />} />
              <Route path="orders" element={<OrderHistory key="buyer-orders" />} />
              <Route path="orders/:id" element={<BuyerOrder />} />
              <Route path="orders/:id/checkout" element={<BuyerOrder returned />} />
              <Route path="payments" element={<OrderHistory key="buyer-payments" payments />} />
              <Route path=":section" element={<BuyerActivity />} />
              <Route path="*" element={<NotFound embedded />} />
            </Route>
          </Route>
          <Route element={<DashboardAccess type="seller" />}>
            <Route path="/seller" element={<SellerLayout />}>
              <Route index element={<Navigate to="auctions" replace />} />
              <Route path="listings" element={<SellerListings />} />
              <Route path="listings/new" element={<SellerListingEditor creating />} />
              <Route path="listings/:id" element={<SellerListingEditor />} />
              <Route path="auctions" element={<MyAuctions />} />
              <Route path="auctions/new" element={<SellerAuctionEditor creating />} />
              <Route path="auctions/:id" element={<SellerAuctionEditor />} />
              <Route path="notifications" element={<NotificationInbox />} />
              <Route path="storefront" element={<SellerStorefront />} />
              <Route path="orders" element={<OrderHistory seller />} />
            </Route>
          </Route>
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
