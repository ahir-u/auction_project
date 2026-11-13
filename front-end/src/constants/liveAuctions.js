// TEMPORARY mock data: 4 live auctions per category. The landing page rotates through them.
// Later, replace with a call in services/auctionService.js.
// Keys must match the category ids in constants/categories.js.
// Add `image: "..."` to an item to show a real photo instead of the placeholder.
const MIN = 60 * 1000;
const now = Date.now();
const TINTS = ["#2c3776", "#bb4ebd", "#dbc56b", "#2c3776"];

// rows: [title, currentBid, minutesLeft]
const build = (categoryId, rows) =>
  rows.map(([title, currentBid, minutesLeft], i) => ({
    id: `${categoryId}-${i + 1}`,
    category: categoryId,
    title,
    currentBid,
    endsAt: now + minutesLeft * MIN,
    tint: TINTS[i % TINTS.length],
  }));

export const liveAuctions = {
  books: build("books", [
    ["Signed Fantasy Novel, First Edition", 240, 134],
    ["Illustrated Fairy Tales, 1920s", 95, 310],
    ["Vintage Atlas of the World", 130, 55],
    ["Pocket Poetry Set, Leather-Bound", 55, 620],
  ]),
  figurines: build("figurines", [
    ["Hand-Painted Dragon Figurine", 85, 340],
    ["Porcelain Fox, Mid-Century", 70, 95],
    ["Resin Wizard, Limited Run", 120, 25],
    ["Tiny Brass Owl Collection", 45, 480],
  ]),
  boardgames: build("boardgames", [
    ["Out-of-Print Strategy Game, Sealed", 130, 60],
    ["Vintage Chess Set, Carved Wood", 160, 210],
    ["Classic Mystery Game, 1980s", 65, 420],
    ["Co-op Adventure Game, Collector Box", 90, 150],
  ]),
  dice: build("dice", [
    ["Gold-Foil Resin Dice, 7 Piece", 45, 1620],
    ["Hand-Turned Wooden Dice Set", 38, 240],
    ["Metal Dice Set, Dragon Engraved", 75, 75],
    ["Gemstone Dice, Polished Agate", 110, 530],
  ]),
  other: build("other", [
    ["Mystery Collector's Crate", 60, 480],
    ["Antique Brass Compass", 85, 190],
    ["Wax-Seal Stationery Set", 35, 40],
    ["Vintage Postcard Lot (50)", 48, 360],
  ]),
};
