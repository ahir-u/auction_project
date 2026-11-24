import { useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { Clock, LayoutGrid, Moon, Sun } from "lucide-react";
import "./Navbar.css";
import logo from "../../assets/logo_temporary.png";
import { categories } from "../../constants/categories";
import { useTheme } from "../../hooks/useTheme";

export default function Navbar() {
  const [query, setQuery] = useState("");
  const { theme, toggleTheme } = useTheme();
  const nextTheme = theme === "dark" ? "light" : "dark";

  // which link matches the page we are on right now
  const { pathname, search } = useLocation();
  const endingSoonActive =
    pathname === "/auctions" && new URLSearchParams(search).get("sort") === "ending-soon";
  const allActive = pathname === "/auctions" && !endingSoonActive;

  const handleSearch = (e) => {
    e.preventDefault();
    if (!query.trim()) return;
    // TODO: navigate to /search?q=... once routing exists
    console.log("search:", query);
  };

  return (
    <header className="navbar">
      <div className="navbar__top container">
        <Link to="/" className="navbar__brand" aria-label="Midas Touch home">
          <img src={logo} alt="" className="navbar__logo" />
          <span className="navbar__name">Midas Touch</span>
        </Link>

        <form className="navbar__search" role="search" onSubmit={handleSearch}>
          <input
            type="search"
            placeholder="Search auctions..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label="Search auctions"
          />
          <button type="submit">Search</button>
        </form>

        <div className="navbar__actions">
          <button
            type="button"
            className="theme-toggle"
            onClick={toggleTheme}
            aria-label={`Switch to ${nextTheme} theme`}
            title={`Switch to ${nextTheme} theme`}
          >
            {theme === "dark" ? <Sun size={18} /> : <Moon size={18} />}
          </button>
          <Link to="/seller/auctions" className="btn btn--ghost">Sell</Link>
          <Link to="/login" className="btn btn--ghost">Log in</Link>
          <Link to="/signup" className="btn btn--primary">Sign up</Link>
        </div>
      </div>

      <nav className="navbar__categories" aria-label="Categories">
        <ul className="container">
          <li>
            <Link
              to="/auctions?sort=ending-soon"
              className={`navbar__highlight${endingSoonActive ? " is-active" : ""}`}
              aria-current={endingSoonActive ? "page" : undefined}
            >
              <Clock size={16} aria-hidden="true" />
              Ending soon
            </Link>
          </li>
          <li>
            <Link
              to="/auctions"
              className={allActive ? "is-active" : undefined}
              aria-current={allActive ? "page" : undefined}
            >
              <LayoutGrid size={16} aria-hidden="true" />
              All
            </Link>
          </li>
          {categories.map(({ id, label, path, icon: Icon }) => {
            const active = pathname === path;
            return (
              <li key={id}>
                <Link
                  to={path}
                  className={active ? "is-active" : undefined}
                  aria-current={active ? "page" : undefined}
                >
                  <Icon size={16} aria-hidden="true" />
                  {label}
                </Link>
              </li>
            );
          })}
        </ul>
      </nav>
    </header>
  );
}