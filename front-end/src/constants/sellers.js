// TEMPORARY mock sellers. Later these come from the server.
import { seedFrom, pick } from "../utils/seed";

// distribution = share of 5, 4, 3, 2 and 1 star reviews, in percent
export const SELLERS = [
  {
    id: "the-gilded-shelf",
    name: "The Gilded Shelf",
    location: "Vienna, Austria",
    memberSince: 2019,
    tint: "#2c3776",
    bio: "Books and printed things, collected slowly and described honestly. Everything ships wrapped in acid-free paper.",
    rating: 4.9,
    reviewCount: 214,
    distribution: [89, 9, 1, 1, 0],
    stats: { sold: 312, positive: 99, shipsIn: "1 day", replies: "within 2 hours" },
  },
  {
    id: "old-oak-curios",
    name: "Old Oak Curios",
    location: "Leeds, United Kingdom",
    memberSince: 2020,
    tint: "#bb4ebd",
    bio: "Odd little objects with a past: compasses, keys, watches and other things that rattle around in drawers.",
    rating: 4.8,
    reviewCount: 168,
    distribution: [82, 14, 3, 1, 0],
    stats: { sold: 204, positive: 98, shipsIn: "2 days", replies: "within a day" },
  },
  {
    id: "marrow-and-moth",
    name: "Marrow & Moth",
    location: "Berlin, Germany",
    memberSince: 2022,
    tint: "#dbc56b",
    bio: "Hand-painted figurines and small sculptures, mostly from estate sales and a few from our own workshop.",
    rating: 4.7,
    reviewCount: 96,
    distribution: [77, 16, 5, 1, 1],
    stats: { sold: 121, positive: 96, shipsIn: "2 days", replies: "within 4 hours" },
  },
  {
    id: "lantern-lane-finds",
    name: "Lantern Lane Finds",
    location: "Seoul, South Korea",
    memberSince: 2021,
    tint: "#2c3776",
    bio: "Dice, board games and tabletop treasures. Everything is tested, counted and double-checked before it ships.",
    rating: 5.0,
    reviewCount: 38,
    distribution: [96, 4, 0, 0, 0],
    stats: { sold: 57, positive: 100, shipsIn: "1 day", replies: "within 1 hour" },
  },
  {
    id: "paper-and-pewter",
    name: "Paper & Pewter",
    location: "Edinburgh, United Kingdom",
    memberSince: 2018,
    tint: "#bb4ebd",
    bio: "Pewter, paper and the odd bit of brass. A small shop run by two people who really should stop buying things.",
    rating: 4.6,
    reviewCount: 133,
    distribution: [70, 20, 7, 2, 1],
    stats: { sold: 188, positive: 95, shipsIn: "3 days", replies: "within a day" },
  },
];

export const getSellerById = (id) => SELLERS.find((seller) => seller.id === id);

// Auctions made on the "Start an auction" page carry a sellerId; the mock ones get a stable one.
export const getSellerForAuction = (item) =>
  (item.sellerId && getSellerById(item.sellerId)) || pick(SELLERS, seedFrom(item.id) >> 3);

// TEMPORARY: pretend this seller is the one logged in. Later: the real logged-in user.
export const currentSeller = SELLERS[0];
