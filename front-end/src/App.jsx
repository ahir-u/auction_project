import { BrowserRouter, Routes, Route } from "react-router-dom";
import PublicLayout from "./layouts/PublicLayout";
import Home from "./pages/public/home";
import Catalogue from "./pages/public/catalogue";
import NotFound from "./pages/public/notfound/NotFound";
import Account from "./pages/auth/Account";
import AuthForm from "./pages/auth/AuthForm";
import VerifyEmail from "./pages/auth/VerifyEmail";
import AuctionDetail from "./pages/public/auction/AuctionDetail";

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
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}