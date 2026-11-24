import { Star } from "lucide-react";
import "./Rating.css";

/**
 * Five stars, filled up to `value` (decimals work: 4.6 fills 92% of the row).
 * count: number of reviews, shown in brackets. showValue: show the number too.
 */
export default function Rating({ value, count, size = 16, showValue = true }) {
  const numericValue = Number(value);
  const hasValidValue = value != null && value !== "" && !Number.isNaN(numericValue);
  const safeValue = hasValidValue ? numericValue : 0;

  const percent = Math.max(0, Math.min(100, (safeValue / 5) * 100));
  const formattedValue = safeValue.toFixed(1);
  const stars = [0, 1, 2, 3, 4];

  return (
    <span
      className="rating"
      role="img"
      aria-label={
        hasValidValue
          ? `Rated ${formattedValue} out of 5${count != null ? ` from ${count} reviews` : ""}`
          : "Not rated yet"
      }
    >
      <span className="rating__stars" aria-hidden="true">
        <span className="rating__row">
          {stars.map((i) => (
            <Star key={i} size={size} />
          ))}
        </span>
        <span
          className="rating__row rating__row--fill"
          style={{ width: `${percent}%` }}
        >
          {stars.map((i) => (
            <Star key={i} size={size} fill="currentColor" />
          ))}
        </span>
      </span>
      {showValue && (
        <span className="rating__value">
          {hasValidValue ? formattedValue : "—"}
        </span>
      )}
      {count != null && <span className="rating__count">({count})</span>}
    </span>
  );
}