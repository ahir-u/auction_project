import "./SellerAvatar.css";

// A round badge with the shop's initials, in the shop's colour.
export default function SellerAvatar({ seller, size = 64 }) {
  const initials = seller.name
    .split(/\s+/)
    .filter((word) => /^\p{L}/u.test(word))
    .slice(0, 2)
    .map((word) => word[0])
    .join("")
    .toUpperCase();

  return (
    <span
      className="seller-avatar"
      style={{ "--tint": seller.tint, width: size, height: size, fontSize: size * 0.38 }}
      aria-hidden="true"
    >
      {initials}
    </span>
  );
}
