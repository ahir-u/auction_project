// TEMPORARY "database": auctions started on the "Start an auction" page are kept in this browser.
// When there is a backend, replace the bodies of these functions with API calls;
// the pages only use the names, so they won't need to change.
const KEY = "midas.myAuctions";

const TINTS = {
  books: "#2c3776",
  figurines: "#bb4ebd",
  boardgames: "#dbc56b",
  dice: "#2c3776",
  other: "#bb4ebd",
};

export const tintForCategory = (categoryId) => TINTS[categoryId] ?? "#2c3776";

export function loadMyAuctions() {
  try {
    const list = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

// may throw if the browser storage is full; callers show a message
function save(list) {
  localStorage.setItem(KEY, JSON.stringify(list));
}

export function createMyAuction(data) {
  const item = {
    ...data,
    id: `my-${Date.now().toString(36)}`,
    currentBid: data.startingBid,
    bids: 0,
    createdAt: Date.now(),
    tint: tintForCategory(data.category),
  };
  save([item, ...loadMyAuctions()]);
  return item;
}

export function updateMyAuction(id, patch) {
  save(loadMyAuctions().map((auction) => (auction.id === id ? { ...auction, ...patch } : auction)));
}

export function deleteMyAuction(id) {
  save(loadMyAuctions().filter((auction) => auction.id !== id));
}
