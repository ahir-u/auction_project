import { NavLink, Outlet } from "react-router-dom";
import { useAuth } from "../context/AuthContext";
import DashboardHeader from "./DashboardHeader";
import { buyerSections } from "../pages/buyer/buyerSections";

export default function BuyerLayout() {
  const { user } = useAuth();
  const name = user.buyer?.nickname || `${user.first_name} ${user.last_name}`;
  const linkClass = ({ isActive }) => (isActive ? "is-active" : undefined);

  return (
    <main className="seller-area">
      <DashboardHeader name={name} label="Buyer dashboard" verified={user.email_verified}>
        <NavLink to="/buyer" end className={linkClass}>Overview</NavLink>
        {Object.entries(buyerSections).map(([path, label]) => (
          <NavLink key={path} to={path} className={linkClass}>{label}</NavLink>
        ))}
      </DashboardHeader>
      <Outlet />
    </main>
  );
}
