import { useState } from "react";
import { Clock, Moon, Sun } from "lucide-react";
import "./Navbar.css";
import logo from "../../assets/logo_temporary.png";
import { categories } from "../../constants/categories";
import { useTheme } from "../../hooks/useTheme";

// Plain <a> tags for now. If you use react-router, swap them for <Link to="...">.
export default function Navbar() {
  const [query, setQuery] = useState("");
  const { theme, toggleTheme } = useTheme();
  const nextTheme = theme === "dark" ? "light" : "dark";

  const handleSearch = (e) => {
    e.preventDefault();
    if (!query.trim()) return;
    // TODO: navigate to /search?q=... once routing exists
    console.log("search:", query);
  };

  return (
    <header className="navbar">
      <div className="navbar__top container">
        <a href="/" className="navbar__brand" aria-label="Midas Touch home">
          <img src={logo} alt="" className="navbar__logo" />
          <span className="navbar__name">Midas Touch</span>
        </a>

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
          <a href="/login" className="btn btn--ghost">Log in</a>
          <a href="/signup" className="btn btn--primary">Sign up</a>
        </div>
      </div>

      <nav className="navbar__categories" aria-label="Categories">
        <ul className="container">
          <li>
            <a href="/auctions?sort=ending-soon" className="navbar__highlight">
              <Clock size={16} aria-hidden="true" />
              Ending soon
            </a>
          </li>
          {categories.map(({ id, label, path, icon: Icon }) => (
            <li key={id}>
              <a href={path}>
                <Icon size={16} aria-hidden="true" />
                {label}
              </a>
            </li>
          ))}
        </ul>
      </nav>
    </header>
  );
}
