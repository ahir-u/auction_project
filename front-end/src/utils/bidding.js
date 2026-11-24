import { seedFrom, pick } from "./seed";

// How much a new bid has to beat the current one by.
export function getBidIncrement(currentBid) {
  if (currentBid < 50) return 2;
  if (currentBid < 200) return 5;
  return 10;
}

export const getMinNextBid = (currentBid) => currentBid + getBidIncrement(currentBid);

// Nicknames shown in the bid history. Real users will pick their own when they sign up.
export const NICKNAMES = [
  "NightOwl",
  "InkAndAmber",
  "DustyShelf",
  "QuietFox",
  "PaperMoth",
  "OakAndEmber",
  "MidnightRook",
  "Lanternfly",
];

// TEMPORARY: invents a believable bid history, newest first.
// Later this comes from the server along with the auction itself.
export function buildBidHistory(item, max = 6) {
  const count = Math.min(item.bids ?? 0, max);
  const base = seedFrom(item.id);
  const now = Date.now();
  const rows = [];
  let amount = item.currentBid;

  for (let i = 0; i < count; i++) {
    rows.push({
      id: `${item.id}-h${i}`,
      bidder: pick(NICKNAMES, base + i * 7),
      amount,
      at: now - (i * 41 + 6) * 60000,
      mine: false,
    });
    amount = Math.max(1, amount - getBidIncrement(amount));
  }
  return rows;
}
