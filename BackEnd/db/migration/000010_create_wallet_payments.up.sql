-- Phase 4 (T4.1): Customer Wallets, Ledger, Holds, Payment Intents, Bank Receipts, Allocations & Refunds.

CREATE TABLE wallets (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id       uuid NOT NULL UNIQUE REFERENCES customers(id),
    available_balance numeric(14,2) NOT NULL DEFAULT 0 CHECK (available_balance >= 0),
    held_balance      numeric(14,2) NOT NULL DEFAULT 0 CHECK (held_balance >= 0),
    currency          char(3) NOT NULL DEFAULT 'VND',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    version           integer NOT NULL DEFAULT 1
);

-- Append-only financial ledger: never update or delete rows.
CREATE TABLE wallet_ledger_entries (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_id       uuid NOT NULL REFERENCES wallets(id),
    entry_type      varchar(32) NOT NULL CHECK (entry_type IN (
                        'manual_deposit',
                        'sepay_deposit',
                        'late_transfer_credit',
                        'withdrawal_demo',
                        'hold_reserved',
                        'hold_released',
                        'payment_captured',
                        'refund_credited',
                        'invoice_payment'
                    )),
    amount          numeric(14,2) NOT NULL CHECK (amount > 0),
    available_after numeric(14,2) NOT NULL CHECK (available_after >= 0),
    held_after      numeric(14,2) NOT NULL CHECK (held_after >= 0),
    reference_type  varchar(32),
    reference_id    uuid,
    idempotency_key varchar(128) NOT NULL UNIQUE,
    note            text,
    created_by      uuid REFERENCES users(id),
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_wallet_ledger_wallet_created
    ON wallet_ledger_entries (wallet_id, created_at DESC, id DESC);
CREATE INDEX idx_wallet_ledger_wallet_type_created
    ON wallet_ledger_entries (wallet_id, entry_type, created_at DESC, id DESC);

CREATE TABLE payment_intents (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id      uuid NOT NULL REFERENCES customers(id),
    booking_id       uuid REFERENCES bookings(id),
    booking_group_id uuid REFERENCES booking_groups(id),
    total_amount     numeric(14,2) NOT NULL CHECK (total_amount > 0),
    wallet_amount    numeric(14,2) NOT NULL DEFAULT 0 CHECK (wallet_amount >= 0),
    bank_amount      numeric(14,2) NOT NULL DEFAULT 0 CHECK (bank_amount >= 0),
    currency         char(3) NOT NULL DEFAULT 'VND',
    bank_reference   varchar(64) UNIQUE,
    status           varchar(32) NOT NULL CHECK (status IN (
                         'created',
                         'awaiting_bank_transfer',
                         'paid',
                         'expired',
                         'cancelled',
                         'failed'
                     )),
    expires_at       timestamptz NOT NULL,
    idempotency_key  varchar(128) NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    version          integer NOT NULL DEFAULT 1,
    CONSTRAINT chk_payment_intents_target_xor CHECK ((booking_id IS NOT NULL) <> (booking_group_id IS NOT NULL)),
    CONSTRAINT chk_payment_intents_amount_sum CHECK (wallet_amount + bank_amount = total_amount),
    CONSTRAINT uq_payment_intents_customer_idempotency UNIQUE (customer_id, idempotency_key)
);

-- At most one active awaiting_bank_transfer intent per booking or booking group.
CREATE UNIQUE INDEX uq_payment_intents_active_booking
    ON payment_intents (booking_id)
    WHERE booking_id IS NOT NULL AND status = 'awaiting_bank_transfer';

CREATE UNIQUE INDEX uq_payment_intents_active_group
    ON payment_intents (booking_group_id)
    WHERE booking_group_id IS NOT NULL AND status = 'awaiting_bank_transfer';

CREATE INDEX idx_payment_intents_awaiting_expiry
    ON payment_intents (expires_at)
    WHERE status = 'awaiting_bank_transfer';

CREATE INDEX idx_payment_intents_customer_created
    ON payment_intents (customer_id, created_at DESC);

CREATE TABLE wallet_holds (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_id         uuid NOT NULL REFERENCES wallets(id),
    payment_intent_id uuid NOT NULL UNIQUE REFERENCES payment_intents(id),
    amount            numeric(14,2) NOT NULL CHECK (amount > 0),
    status            varchar(24) NOT NULL CHECK (status IN ('active', 'captured', 'released', 'expired')),
    expires_at        timestamptz NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_wallet_holds_wallet_active
    ON wallet_holds (wallet_id)
    WHERE status = 'active';

CREATE TABLE bank_receipts (
    id                        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider                  varchar(32) NOT NULL DEFAULT 'sepay',
    provider_tx_id            varchar(128) NOT NULL UNIQUE,
    receiving_account         varchar(64) NOT NULL,
    amount                    numeric(14,2) NOT NULL CHECK (amount > 0),
    currency                  char(3) NOT NULL DEFAULT 'VND',
    parsed_reference          varchar(64),
    transfer_content          text,
    raw_payload_hash          bytea NOT NULL,
    status                    varchar(32) NOT NULL CHECK (status IN (
                                  'matched',
                                  'late_credited_wallet',
                                  'unmatched',
                                  'rejected',
                                  'reconciled'
                              )),
    matched_payment_intent_id uuid REFERENCES payment_intents(id),
    credited_customer_id      uuid REFERENCES customers(id),
    received_at               timestamptz NOT NULL,
    reconciled_by             uuid REFERENCES users(id),
    reconciled_at             timestamptz,
    reconcile_note            text
);

CREATE INDEX idx_bank_receipts_status_received
    ON bank_receipts (status, received_at DESC, id DESC);

CREATE INDEX idx_bank_receipts_parsed_ref
    ON bank_receipts (parsed_reference)
    WHERE parsed_reference IS NOT NULL;

CREATE TABLE payment_allocations (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_intent_id      uuid NOT NULL REFERENCES payment_intents(id),
    booking_id             uuid NOT NULL REFERENCES bookings(id),
    wallet_ledger_entry_id uuid REFERENCES wallet_ledger_entries(id),
    bank_receipt_id        uuid REFERENCES bank_receipts(id),
    amount                 numeric(14,2) NOT NULL CHECK (amount > 0),
    source                 varchar(24) NOT NULL CHECK (source IN ('wallet', 'sepay')),
    settled_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_payment_allocations_booking
    ON payment_allocations (booking_id);

CREATE INDEX idx_payment_allocations_intent
    ON payment_allocations (payment_intent_id);

CREATE TABLE refunds (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id             uuid NOT NULL REFERENCES bookings(id),
    customer_id            uuid NOT NULL REFERENCES customers(id),
    wallet_ledger_entry_id uuid NOT NULL REFERENCES wallet_ledger_entries(id),
    amount                 numeric(14,2) NOT NULL CHECK (amount > 0),
    reason                 text NOT NULL,
    trigger_type           varchar(24) NOT NULL CHECK (trigger_type IN ('auto_free_cancel', 'staff_manual')),
    idempotency_key        varchar(128) NOT NULL UNIQUE,
    created_by             uuid REFERENCES users(id),
    created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_refunds_booking
    ON refunds (booking_id);

CREATE INDEX idx_refunds_customer_created
    ON refunds (customer_id, created_at DESC);
