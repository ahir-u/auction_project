import './Navbar.css'
import logo from '../assets/logo_temporary.png'

const categories = [
  { id: 1, title: 'Dice & accessories', icon: '🎲' },
  { id: 2, title: 'Miniatures', icon: '🐉' },
  { id: 3, title: 'Books & adventures', icon: '📖' },
  { id: 4, title: 'Terrain & maps', icon: '🗺️' },
  { id: 5, title: 'Collectibles', icon: '✨' },
]

export default function Navbar({
  query,
  setQuery,
  onSearch,
  onSelectCategory,
}) {
  return (
    <header id="Navbar" className="site-header">
      <div className="nav-top">
        <div className="header-left">
          <a href="/" className="logo">
            <img src={logo} alt="BrandLogo" className="logo-img" />
            <span className="logo-text">Wyrm &amp; Wonder</span>
          </a>
        </div>

        <div className="nav-links">
          <a href="#auctions">Explore auctions</a>
          <a href="#how-it-works">How it works</a>
        </div>

        <div className="header-right">
          <a className="button primary-button" href="#login">
            Log in
          </a>
        </div>
      </div>

      <div className="nav-search-section">
        <form className="search-form" onSubmit={onSearch}>
          <span className="search-icon" aria-hidden="true">🔍</span>
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="What treasure are you seeking? Try “hand-painted dragon”"
            aria-label="Search auctions"
          />
          <button type="submit" className="find-treasure-btn">Find treasure</button>
        </form>
      </div>

      <div className="categories" aria-label="Auction categories">
        {categories.map((cat) => (
          <button
            key={cat.id}
            type="button"
            onClick={() => onSelectCategory(cat.title)}
          >
            <span className="cat-icon" aria-hidden="true">{cat.icon}</span>
            {cat.title}
          </button>
        ))}
      </div>
    </header>
  )
}