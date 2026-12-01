-- 000013_wallet_topup_and_deposit_multiplier.up.sql
-- Adds admin-configurable deposit multiplier to hotel_settings and customer SePay wallet top-up intents.

ALTER TABLE hotel_settings
    ADD COLUMN IF NOT EXISTS deposit_multiplier integer NOT NULL DEFAULT 1
        CHECK (deposit_multiplier BETWEEN 1 AND 1000000);

CREATE TABLE wallet_topup_intents (
    id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id              uuid NOT NULL REFERENCES customers(id),
    requested_wallet_amount  numeric(14,2) NOT NULL CHECK (requested_wallet_amount > 0),
    expected_transfer_amount numeric(14,2) NOT NULL CHECK (expected_transfer_amount >= 2000),
    deposit_multiplier       integer NOT NULL CHECK (deposit_multiplier >= 1),
    credited_wallet_amount   numeric(14,2) NOT NULL DEFAULT 0 CHECK (credited_wallet_amount >= 0),
    currency                 char(3) NOT NULL DEFAULT 'VND',
    bank_reference           varchar(32) NOT NULL UNIQUE,
    status                   varchar(32) NOT NULL CHECK (status IN (
                                 'awaiting_bank_transfer',
                                 'paid',
                                 'expired',
                                 'cancelled'
                             )),
    expires_at               timestamptz NOT NULL,
    idempotency_key          varchar(128) NOT NULL,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now(),
    version                  integer NOT NULL DEFAULT 1,
    CONSTRAINT uq_wallet_topup_customer_idempotency UNIQUE (customer_id, idempotency_key)
);

-- At most one active awaiting_bank_transfer top-up intent per customer.
CREATE UNIQUE INDEX uq_wallet_topup_active_customer
    ON wallet_topup_intents (customer_id)
    WHERE status = 'awaiting_bank_transfer';

CREATE INDEX idx_wallet_topup_status_expires
    ON wallet_topup_intents (status, expires_at)
    WHERE status = 'awaiting_bank_transfer';

ALTER TABLE bank_receipts
    ADD COLUMN IF NOT EXISTS matched_topup_intent_id uuid NULL REFERENCES wallet_topup_intents(id);
