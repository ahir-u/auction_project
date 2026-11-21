import { useEffect } from "react";
import { Outlet, useLocation } from "react-router-dom";
import Navbar from "../components/layout/Navbar";

// Every public page gets the navbar on top; the page itself renders in <Outlet />.
export default function PublicLayout() {
  const { pathname } = useLocation();

  // start at the top when moving to another page
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [pathname]);

  return (
    <>
      <Navbar />
      <Outlet />
    </>
  );
}
