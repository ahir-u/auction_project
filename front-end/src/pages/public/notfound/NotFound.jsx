import { Link } from "react-router-dom";
import "./NotFound.css";

export default function NotFound({ embedded = false, children }) {
  const Container = embedded ? "div" : "main";
  return (
    <Container className="not-found">
      <h1>Nothing here yet</h1>
      <p>This page doesn't exist, or we haven't built it yet.</p>
      {children}
      <Link to="/" className="not-found__link">Back to home</Link>
    </Container>
  );
}
