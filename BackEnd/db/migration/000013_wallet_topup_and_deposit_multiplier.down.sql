-- 000013_wallet_topup_and_deposit_multiplier.down.sql

ALTER TABLE bank_receipts
    DROP COLUMN IF EXISTS matched_topup_intent_id;

DROP TABLE IF EXISTS wallet_topup_intents;

ALTER TABLE hotel_settings
    DROP COLUMN IF EXISTS deposit_multiplier;
