-- Phase 5 (T5.1): Stay operations, ancillary service consumptions, immutable invoices, and counter invoice payments.

CREATE TABLE stays (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      uuid        NOT NULL UNIQUE REFERENCES bookings(id),
    room_id         uuid        NOT NULL REFERENCES rooms(id),
    checked_in_at   timestamptz NOT NULL DEFAULT now(),
    checked_out_at  timestamptz,
    checked_in_by   uuid        NOT NULL REFERENCES users(id),
    checked_out_by  uuid        REFERENCES users(id),
    note            text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    version         integer     NOT NULL DEFAULT 1,
    CONSTRAINT chk_stays_checkout_after_checkin CHECK (checked_out_at IS NULL OR checked_out_at >= checked_in_at)
);

CREATE INDEX idx_stays_room_id ON stays (room_id);
CREATE INDEX idx_stays_checked_in_out ON stays (checked_in_at, checked_out_at);

CREATE TABLE stay_service_consumptions (
    id                    uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    stay_id               uuid          NOT NULL REFERENCES stays(id),
    service_id            uuid          REFERENCES service_catalog(id),
    service_name_snapshot text          NOT NULL,
    unit_price_snapshot   numeric(14,2) NOT NULL CHECK (unit_price_snapshot >= 0),
    vat_rate_id           uuid          NOT NULL REFERENCES vat_rates(id),
    vat_rate_snapshot     numeric(5,4)  NOT NULL CHECK (vat_rate_snapshot >= 0),
    quantity              numeric(10,2) NOT NULL CHECK (quantity > 0),
    subtotal_amount       numeric(14,2) NOT NULL CHECK (subtotal_amount >= 0),
    vat_amount            numeric(14,2) NOT NULL CHECK (vat_amount >= 0),
    total_amount          numeric(14,2) NOT NULL CHECK (total_amount >= 0),
    consumed_at           timestamptz   NOT NULL DEFAULT now(),
    added_by              uuid          NOT NULL REFERENCES users(id),
    created_at            timestamptz   NOT NULL DEFAULT now()
);

CREATE INDEX idx_stay_service_consumptions_stay_id ON stay_service_consumptions (stay_id, consumed_at, id);

CREATE TABLE invoices (
    id                   uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    reference_code       varchar(32)   NOT NULL UNIQUE,
    booking_id           uuid          NOT NULL UNIQUE REFERENCES bookings(id),
    stay_id              uuid          NOT NULL UNIQUE REFERENCES stays(id),
    customer_id          uuid          NOT NULL REFERENCES customers(id),
    currency             char(3)       NOT NULL DEFAULT 'VND',
    subtotal_amount      numeric(14,2) NOT NULL CHECK (subtotal_amount >= 0),
    vat_amount           numeric(14,2) NOT NULL CHECK (vat_amount >= 0),
    total_amount         numeric(14,2) NOT NULL CHECK (total_amount >= 0),
    already_paid_amount  numeric(14,2) NOT NULL DEFAULT 0 CHECK (already_paid_amount >= 0),
    remaining_due_amount numeric(14,2) NOT NULL CHECK (remaining_due_amount >= 0),
    status               varchar(24)   NOT NULL CHECK (status IN ('issued', 'partially_paid', 'paid')),
    issued_at            timestamptz   NOT NULL DEFAULT now(),
    paid_at              timestamptz,
    created_at           timestamptz   NOT NULL DEFAULT now(),
    updated_at           timestamptz   NOT NULL DEFAULT now(),
    version              integer       NOT NULL DEFAULT 1
);

CREATE INDEX idx_invoices_customer_issued ON invoices (customer_id, issued_at DESC, id DESC);
CREATE INDEX idx_invoices_status_issued ON invoices (status, issued_at DESC, id DESC);

CREATE TABLE invoice_lines (
    id                     uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id             uuid          NOT NULL REFERENCES invoices(id),
    line_no                smallint      NOT NULL CHECK (line_no > 0),
    line_type              varchar(24)   NOT NULL CHECK (line_type IN ('room_charge', 'service_charge')),
    description            text          NOT NULL,
    quantity               numeric(10,2) NOT NULL CHECK (quantity > 0),
    unit_price             numeric(14,2) NOT NULL CHECK (unit_price >= 0),
    vat_rate               numeric(5,4)  NOT NULL CHECK (vat_rate >= 0),
    subtotal_amount        numeric(14,2) NOT NULL CHECK (subtotal_amount >= 0),
    vat_amount             numeric(14,2) NOT NULL CHECK (vat_amount >= 0),
    line_total             numeric(14,2) NOT NULL CHECK (line_total >= 0),
    service_consumption_id uuid          REFERENCES stay_service_consumptions(id),
    CONSTRAINT uq_invoice_lines_invoice_line_no UNIQUE (invoice_id, line_no)
);

CREATE TABLE invoice_payments (
    id                     uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    reference_code         varchar(32)   NOT NULL UNIQUE,
    invoice_id             uuid          NOT NULL REFERENCES invoices(id),
    booking_id             uuid          NOT NULL REFERENCES bookings(id),
    method                 varchar(24)   NOT NULL CHECK (method IN ('cash', 'bank_transfer', 'wallet')),
    amount                 numeric(14,2) NOT NULL CHECK (amount > 0),
    currency               char(3)       NOT NULL DEFAULT 'VND',
    wallet_ledger_entry_id uuid          REFERENCES wallet_ledger_entries(id),
    idempotency_key        varchar(128)  NOT NULL UNIQUE,
    note                   text          NOT NULL DEFAULT '',
    recorded_by            uuid          NOT NULL REFERENCES users(id),
    recorded_at            timestamptz   NOT NULL DEFAULT now()
);

CREATE INDEX idx_invoice_payments_invoice_id ON invoice_payments (invoice_id, recorded_at ASC, id ASC);
CREATE INDEX idx_invoice_payments_recorded_at ON invoice_payments (recorded_at);
CREATE INDEX idx_invoice_payments_booking_id ON invoice_payments (booking_id);
