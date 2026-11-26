export const formatEndDate = (timestamp) =>
  new Date(timestamp).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
