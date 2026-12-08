ALTER TABLE auctions
    DROP INDEX uq_auctions_public_id,
    DROP COLUMN public_id;
