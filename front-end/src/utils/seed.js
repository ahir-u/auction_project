// Tiny helpers for the TEMPORARY mock data: they turn an id into a stable number,
// so the same auction always gets the same seller, description, bidders, etc.
export const seedFrom = (text) =>
  [...String(text)].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7);

// Safe even when the number is negative (the >> operator can make it so).
export const pick = (list, seed) => list[((seed % list.length) + list.length) % list.length];
