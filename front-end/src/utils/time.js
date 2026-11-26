export const formatEndDate = (timestamp) =>
  new Date(timestamp).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

// "Nov 3, 2026"
export const formatDate = (timestamp) =>
  new Date(timestamp).toLocaleDateString([], { month: "short", day: "numeric", year: "numeric" });
