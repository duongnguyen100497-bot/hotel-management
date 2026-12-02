-- 000014_create_promotions.up.sql
-- Promotion codes (ROOM / SERVICE scope), per-object applications, and discount columns on
-- bookings, invoices, invoice_lines and payment_intents.

CREATE TABLE promotion_codes (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                  varchar(32)  NOT NULL,
    scope                 varchar(16)  NOT NULL CHECK (scope IN ('ROOM','SERVICE')),
    description           text         NOT NULL DEFAULT '',
    discount_type         varchar(32)  NOT NULL,
    discount_params       jsonb        NOT NULL,
    constraints           jsonb        NOT NULL DEFAULT '[]',
    valid_from            timestamptz  NOT NULL,
    valid_until           timestamptz  NOT NULL,
    max_uses              integer      NULL CHECK (max_uses IS NULL OR max_uses > 0),
    max_uses_per_customer integer      NULL CHECK (max_uses_per_customer IS NULL OR max_uses_per_customer > 0),
    used_count            integer      NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    status                varchar(16)  NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    created_by            uuid         NOT NULL REFERENCES users(id),
    created_at            timestamptz  NOT NULL DEFAULT now(),
    updated_at            timestamptz  NOT NULL DEFAULT now(),
    version               integer      NOT NULL DEFAULT 1,
    CONSTRAINT chk_promo_window CHECK (valid_from < valid_until),
    CONSTRAINT chk_promo_used_le_max CHECK (max_uses IS NULL OR used_count <= max_uses),
    CONSTRAINT chk_promo_service_unlimited CHECK (scope = 'ROOM' OR (max_uses IS NULL AND max_uses_per_customer IS NULL))
);
CREATE UNIQUE INDEX uq_promotion_codes_code ON promotion_codes (upper(code));

CREATE TABLE promotion_applications (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    promotion_id      uuid NOT NULL REFERENCES promotion_codes(id),
    customer_id       uuid NOT NULL REFERENCES customers(id),
    scope             varchar(16) NOT NULL,
    booking_id        uuid NULL REFERENCES bookings(id),
    booking_group_id  uuid NULL REFERENCES booking_groups(id),
    invoice_id        uuid NULL REFERENCES invoices(id),
    status            varchar(16) NOT NULL CHECK (status IN ('applied','consumed','released')),
    original_subtotal numeric(14,2) NOT NULL,
    discount_amount   numeric(14,2) NOT NULL CHECK (discount_amount >= 0),
    rule_snapshot     jsonb NOT NULL,
    consumed_at       timestamptz NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chk_promo_app_target CHECK (
        (scope = 'ROOM'    AND invoice_id IS NULL AND ((booking_id IS NOT NULL) <> (booking_group_id IS NOT NULL)))
     OR (scope = 'SERVICE' AND invoice_id IS NOT NULL AND booking_id IS NULL AND booking_group_id IS NULL))
);
CREATE UNIQUE INDEX uq_promo_app_booking ON promotion_applications (booking_id)
    WHERE booking_id IS NOT NULL AND status IN ('applied','consumed');
CREATE UNIQUE INDEX uq_promo_app_group ON promotion_applications (booking_group_id)
    WHERE booking_group_id IS NOT NULL AND status IN ('applied','consumed');
CREATE UNIQUE INDEX uq_promo_app_invoice ON promotion_applications (invoice_id)
    WHERE invoice_id IS NOT NULL AND status IN ('applied','consumed');
CREATE INDEX idx_promo_app_promo_customer ON promotion_applications (promotion_id, customer_id)
    WHERE status = 'consumed';

ALTER TABLE bookings
    ADD COLUMN original_subtotal_amount numeric(14,2) NULL CHECK (original_subtotal_amount IS NULL OR original_subtotal_amount >= 0),
    ADD COLUMN discount_amount          numeric(14,2) NOT NULL DEFAULT 0 CHECK (discount_amount >= 0);

ALTER TABLE invoices
    ADD COLUMN discount_amount numeric(14,2) NOT NULL DEFAULT 0 CHECK (discount_amount >= 0);

ALTER TABLE invoice_lines
    ADD COLUMN discount_amount numeric(14,2) NOT NULL DEFAULT 0 CHECK (discount_amount >= 0);

ALTER TABLE payment_intents
    ADD COLUMN promotion_application_id uuid NULL REFERENCES promotion_applications(id),
    ADD COLUMN failure_code             varchar(48) NULL;
