// "6 min ago", "3 h ago", "2 d ago"
export function timeAgo(at, now = Date.now()) {
  const minutes = Math.max(1, Math.round((now - at) / 60000));
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 48) return `${hours} h ago`;
  return `${Math.round(hours / 24)} d ago`;
}

// "Nov 22, 2026, 6:40 PM" in the visitor's own language and time zone
export const formatEndDate = (timestamp) =>
  new Date(timestamp).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

// "Nov 3, 2026"
export const formatDate = (timestamp) =>
  new Date(timestamp).toLocaleDateString([], { month: "short", day: "numeric", year: "numeric" });
