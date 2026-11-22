// Tiny helpers for the TEMPORARY mock data: they turn an id into a stable number,
// so the same auction always gets the same seller, description, bidders, etc.
export const seedFrom = (text) =>
  [...String(text)].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7);

export const pick = (list, seed) => list[seed % list.length];
