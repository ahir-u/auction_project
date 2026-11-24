// TEMPORARY: invented reviews and past auctions for the seller pages.
// Same seller in, same data out, so pages never change on reload.
import { seedFrom, pick } from "../utils/seed";
import { NICKNAMES } from "../utils/bidding";

const DAY = 24 * 60 * 60 * 1000;
const CATEGORY_IDS = ["books", "figurines", "boardgames", "dice", "other"];

const PAST_TITLES = {
  books: ["Cloth-Bound Almanac, 1930s", "Signed Mystery Novel", "Poetry Pamphlet Lot", "Boxed Classic, Illustrated"],
  figurines: ["Hand-Painted Raven Figurine", "Ceramic Fox, Glazed", "Pewter Knight, Limited Run", "Miniature Brass Owl"],
  boardgames: ["Classic Chess Set, Weighted", "Vintage Word Game, Complete", "Sealed Card Game, Collector Box", "Tin Puzzle Game, 1960s"],
  dice: ["Resin Dice Set, Teal Swirl", "Brass Dice Pair", "Obsidian d20", "Carved Bone d6 Set"],
  other: ["Brass Wax-Seal Kit", "Pocket Compass", "Postcard Lot (30)", "Horn Letter Opener"],
};

const REVIEW_TEXTS = [
  "Arrived quickly and exactly as described. Wrapped with real care.",
  "Even nicer in person than in the photos. Would happily buy again.",
  "Great communication, and a lovely handwritten note in the parcel.",
  "Packed like it was made of glass. Thank you!",
  "Honest description, fair price, fast shipping. What more can you ask?",
  "A small flaw that was mentioned in the listing, nothing hidden. Very happy.",
  "Second purchase from this shop and again a pleasure.",
  "Answered all my questions before I bid. Smooth from start to finish.",
];

export function getPastAuctions(seller, count = 8) {
  const base = seedFrom(seller.id);
  const now = Date.now();

  return Array.from({ length: count }, (_, i) => {
    const seed = base + i * 13;
    const category = pick(CATEGORY_IDS, seed >> 2);
    const sold = seed % 9 !== 0;
    return {
      id: `${seller.id}-past-${i + 1}`,
      title: pick(PAST_TITLES[category], seed >> 4),
      category,
      sold,
      finalPrice: 20 + (seed % 23) * 9,
      bids: sold ? 3 + (seed % 22) : seed % 3,
      endedAt: now - (i * 3 + 2) * DAY,
    };
  });
}

export function getSellerReviews(seller, count = 4) {
  const base = seedFrom(seller.id);
  const now = Date.now();

  return Array.from({ length: count }, (_, i) => {
    const seed = base + i * 17;
    return {
      id: `${seller.id}-review-${i + 1}`,
      buyer: pick(NICKNAMES, seed >> 1),
      rating: i === 2 && seller.rating < 4.9 ? 4 : 5,
      text: pick(REVIEW_TEXTS, seed >> 3),
      item: pick(PAST_TITLES[pick(CATEGORY_IDS, seed >> 2)], seed >> 4),
      at: now - (i * 6 + 3) * DAY,
    };
  });
}
