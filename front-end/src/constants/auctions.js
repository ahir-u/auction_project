// TEMPORARY mock data for the catalogue pages: 10 auctions per category
// (the 4 from liveAuctions.js + 6 more). Later, replace getAuctions() with a call
// in services/auctionService.js; the pages only depend on what it returns.
import { liveAuctions } from "./liveAuctions";
import { categories } from "./categories";
import { getSellerForAuction } from "./sellers";
import { loadMyAuctions } from "../services/myAuctionsStore";

const MIN = 60 * 1000;
const now = Date.now();
const TINTS = ["#2c3776", "#bb4ebd", "#dbc56b", "#2c3776"];

// rows: [title, currentBid, minutesLeft, bids]
const extra = (categoryId, rows) =>
  rows.map(([title, currentBid, minutesLeft, bids], i) => ({
    id: `${categoryId}-${i + 5}`,
    category: categoryId,
    title,
    currentBid,
    bids,
    endsAt: now + minutesLeft * MIN,
    tint: TINTS[(i + 1) % TINTS.length],
  }));

const extras = {
  books: extra("books", [
    ["Leather-Bound Poetry Collection", 72, 1500, 8],
    ["Antique Botanical Prints, Set of 12", 180, 2900, 21],
    ["Rare Sci-Fi Paperback Lot", 64, 410, 11],
    ["Handwritten Recipe Book, 1950s", 38, 760, 6],
    ["Illustrated Bestiary, Reprint", 110, 90, 19],
    ["Vintage Travel Journal", 52, 3500, 5],
  ]),
  figurines: extra("figurines", [
    ["Ceramic Cat Statue, Gold Glaze", 58, 280, 9],
    ["Painted Miniature Knight Army", 145, 1800, 24],
    ["Art-Deco Dancer Figurine", 210, 2700, 16],
    ["Carved Wooden Bear", 33, 520, 7],
    ["Glass Hedgehog, Hand-Blown", 49, 140, 10],
    ["Collector's Pewter Dragon", 99, 3200, 13],
  ]),
  boardgames: extra("boardgames", [
    ["Retro Sci-Fi Game, Complete", 78, 600, 14],
    ["Wooden Backgammon Set", 85, 1900, 9],
    ["Rare Expansion Pack Bundle", 56, 130, 17],
    ["Vintage Tin Puzzle Game", 29, 2200, 4],
    ["Deluxe Edition Deck-Builder", 74, 330, 12],
    ["Hand-Painted Miniatures Set", 160, 3000, 20],
  ]),
  dice: extra("dice", [
    ["Obsidian Dice Set, 7 Piece", 68, 220, 12],
    ["Brass Pocket Dice", 42, 1700, 6],
    ["Glow-in-the-Dark Dice Lot", 25, 410, 8],
    ["Bone-Style Antique d6 Pair", 90, 2500, 15],
    ["Silver-Plated Dice Tower", 120, 160, 18],
    ["Dice Vault Box, Walnut", 95, 3300, 7],
  ]),
  other: extra("other", [
    ["Pressed Flower Frame", 40, 300, 5],
    ["Hand-Bound Sketchbook Set", 46, 1300, 8],
    ["Vintage Pocket Watch, Untested", 150, 70, 22],
    ["Ceramic Tea Tin Collection", 62, 2800, 9],
    ["Brass Bookends, Pair", 78, 440, 11],
    ["Mixed Antique Keys, 12 pcs", 58, 3100, 10],
  ]),
};

// The 4 live items have no bid count yet, so give them a stable one.
const withBids = (item) => ({ ...item, bids: item.bids ?? (item.currentBid % 17) + 3 });

const byCategory = Object.fromEntries(
  categories.map((c) => [c.id, [...(liveAuctions[c.id] ?? []).map(withBids), ...(extras[c.id] ?? [])]])
);

// Everything: the mock auctions plus the ones started on the "Start an auction" page.
const everything = () => [...Object.values(byCategory).flat(), ...loadMyAuctions()];

// getAuctions("dice") -> that category's LIVE auctions. getAuctions() -> all live ones.
export function getAuctions(categoryId) {
  const now = Date.now();
  return everything().filter((a) => a.endsAt > now && (!categoryId || a.category === categoryId));
}

// One auction by id, live or ended, or undefined if there isn't one.
export const getAuctionById = (id) => everything().find((a) => a.id === id);

// Every auction (live and ended) that a seller owns.
export const getAuctionsBySeller = (sellerId) =>
  everything().filter((a) => getSellerForAuction(a).id === sellerId);