import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import PublicLayout from "./layouts/PublicLayout";
import SellerLayout from "./layouts/SellerLayout";
import Home from "./pages/public/home";
import Catalogue from "./pages/public/catalogue";
import NotFound from "./pages/public/notFound/NotFound";
import AuctionDetail from "./pages/public/auction/AuctionDetail";
import SellerProfile from "./pages/public/sellerProfile/SellerProfile";
import MyAuctions from "./pages/seller/myAuctions/MyAuctions";
import StartAuction from "./pages/seller/startAuction/StartAuction";

// Keep your <ThemeProvider> wherever it already is (main.jsx), outside of this.
export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route element={<PublicLayout />}>
          <Route path="/" element={<Home />} />
          <Route path="/category/:categoryId" element={<Catalogue />} />
          <Route path="/auctions" element={<Catalogue />} />
          <Route path="/auction/:auctionId" element={<AuctionDetail />} />
          <Route path="/sellers/:sellerId" element={<SellerProfile />} />

          {/* seller area (no login yet, so anyone can open it for now) */}
          <Route path="/seller" element={<SellerLayout />}>
            <Route index element={<Navigate to="auctions" replace />} />
            <Route path="auctions" element={<MyAuctions />} />
            <Route path="new" element={<StartAuction />} />
          </Route>

          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}