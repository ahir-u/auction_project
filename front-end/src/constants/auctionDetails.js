// TEMPORARY: descriptive text for the auction page. Later the server sends all of this
// with the auction. Same id in, same details out, so the page never changes on reload.
import { seedFrom, pick } from "../utils/seed";

const DESCRIPTIONS = {
  books: [
    "A lovely find for any shelf. The binding is sound and the pages are clean, with the light, honest wear you would expect from its age.",
    "Carefully stored in a smoke-free, pet-free home. Photographs show the actual copy.",
  ],
  figurines: [
    "Full of character and a little bit magical. Painted with care, with no chips or repairs that we can find.",
    "Wrapped in acid-free paper and shipped in a padded box, so it arrives the way it left.",
  ],
  boardgames: [
    "Complete and ready to play. All pieces, cards and rules are present and have been counted twice.",
    "The box shows some shelf wear, but the contents are in great shape. A good one for a collection or a game night.",
  ],
  dice: [
    "Crisp edges, clean numbering and a satisfying roll. Tested on a hard surface and found fair.",
    "Comes with a small pouch so they can go straight into your bag.",
  ],
  other: [
    "One of those things that does not fit on any shelf, but looks right at home on a desk or a windowsill.",
    "Described as honestly as we can. Please look closely at the photos, and ask if you would like more.",
  ],
};

const CONDITIONS = ["Excellent", "Very good", "Good, with light wear"];
const SELLERS = ["The Gilded Shelf", "Old Oak Curios", "Marrow & Moth", "Lantern Lane Finds", "Paper & Pewter"];
const LOCATIONS = ["Vienna, Austria", "Berlin, Germany", "Seoul, South Korea", "Leeds, United Kingdom"];
const SHIPPING = ["Tracked shipping from $12", "Ships worldwide from $15", "Free shipping within Europe"];

export function getAuctionDetails(item) {
  const seed = seedFrom(item.id);
  return {
    description: DESCRIPTIONS[item.category] ?? DESCRIPTIONS.other,
    condition: pick(CONDITIONS, seed),
    seller: pick(SELLERS, seed >> 3),
    location: pick(LOCATIONS, seed >> 5),
    shipping: pick(SHIPPING, seed >> 7),
  };
}
