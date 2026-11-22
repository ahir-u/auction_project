BEGIN;

DROP TABLE notifications;
DROP TABLE auction_events;
DROP TABLE auction_results;

ALTER TABLE auctions DROP CONSTRAINT auctions_current_highest_bid_same_auction_fk;
DROP TABLE bids;
DROP TABLE auctions;

DROP TABLE favorites;
DROP TABLE listing_images;
DROP TABLE listings;
DROP TABLE categories;
DROP TABLE seller_profiles;
DROP TABLE storefronts;
DROP TABLE buyer_profiles;
DROP TABLE users;

DROP FUNCTION prevent_non_draft_auction_deletion();
DROP FUNCTION validate_auction_update();
DROP FUNCTION prevent_immutable_record_mutation();

COMMIT;
