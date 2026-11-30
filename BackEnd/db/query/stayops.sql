-- name: InsertStay :one
INSERT INTO stays (
    id,
    booking_id,
    room_id,
    checked_in_at,
    checked_in_by,
    note,
    created_at,
    updated_at,
    version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $7, 1
)
RETURNING id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version;

-- name: GetStayByID :one
SELECT id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version
FROM stays
WHERE id = $1;

-- name: GetStayByIDForUpdate :one
SELECT id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version
FROM stays
WHERE id = $1
FOR UPDATE;

-- name: GetStayByBookingID :one
SELECT id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version
FROM stays
WHERE booking_id = $1;

-- name: GetStayByBookingIDForUpdate :one
SELECT id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version
FROM stays
WHERE booking_id = $1
FOR UPDATE;

-- name: MarkStayCheckedOut :one
UPDATE stays
SET checked_out_at = $2,
    checked_out_by = $3,
    updated_at = $2,
    version = version + 1
WHERE id = $1
  AND checked_out_at IS NULL
RETURNING id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at, version;

-- name: CountOccupiedStaysAt :one
SELECT COUNT(*)::bigint
FROM stays
WHERE checked_in_at <= $1
  AND (checked_out_at IS NULL OR checked_out_at > $1);

-- name: InsertStayServiceConsumption :one
INSERT INTO stay_service_consumptions (
    id,
    stay_id,
    service_id,
    service_name_snapshot,
    unit_price_snapshot,
    vat_rate_id,
    vat_rate_snapshot,
    quantity,
    subtotal_amount,
    vat_amount,
    total_amount,
    consumed_at,
    added_by,
    created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14
)
RETURNING id, stay_id, service_id, service_name_snapshot, unit_price_snapshot, vat_rate_id, vat_rate_snapshot, quantity, subtotal_amount, vat_amount, total_amount, consumed_at, added_by, created_at;

-- name: ListStayServiceConsumptionsByStayID :many
SELECT id, stay_id, service_id, service_name_snapshot, unit_price_snapshot, vat_rate_id, vat_rate_snapshot, quantity, subtotal_amount, vat_amount, total_amount, consumed_at, added_by, created_at
FROM stay_service_consumptions
WHERE stay_id = $1
ORDER BY consumed_at ASC, id ASC;

-- name: InsertInvoice :one
INSERT INTO invoices (
    id,
    reference_code,
    booking_id,
    stay_id,
    customer_id,
    currency,
    subtotal_amount,
    vat_amount,
    total_amount,
    already_paid_amount,
    remaining_due_amount,
    status,
    issued_at,
    paid_at,
    created_at,
    updated_at,
    version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15, 1
)
RETURNING id, reference_code, booking_id, stay_id, customer_id, currency, subtotal_amount, vat_amount, total_amount, already_paid_amount, remaining_due_amount, status, issued_at, paid_at, created_at, updated_at, version;

-- name: InsertInvoiceLine :one
INSERT INTO invoice_lines (
    id,
    invoice_id,
    line_no,
    line_type,
    description,
    quantity,
    unit_price,
    vat_rate,
    subtotal_amount,
    vat_amount,
    line_total,
    service_consumption_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING id, invoice_id, line_no, line_type, description, quantity, unit_price, vat_rate, subtotal_amount, vat_amount, line_total, service_consumption_id;

-- name: ListInvoiceLinesByInvoiceID :many
SELECT id, invoice_id, line_no, line_type, description, quantity, unit_price, vat_rate, subtotal_amount, vat_amount, line_total, service_consumption_id
FROM invoice_lines
WHERE invoice_id = $1
ORDER BY line_no ASC;
