import { Link } from "react-router-dom";
import "./NotFound.css";

// Catch-all for any address that has no page yet (this includes /auction/:id for now).
export default function NotFound() {
  return (
    <main className="not-found">
      <h1>Nothing here yet</h1>
      <p>This page doesn't exist, or we haven't built it yet.</p>
      <Link to="/" className="not-found__link">Back to home</Link>
    </main>
  );
}
