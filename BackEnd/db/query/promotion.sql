-- name: InsertPromotionCode :one
INSERT INTO promotion_codes (
    id, code, scope, description, discount_type, discount_params, constraints,
    valid_from, valid_until, max_uses, max_uses_per_customer, status, created_by, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'active', $12, $13, $13
)
RETURNING id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version;

-- name: GetPromotionCodeByID :one
SELECT id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version
FROM promotion_codes
WHERE id = $1;

-- name: GetPromotionCodeByIDForUpdate :one
SELECT id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version
FROM promotion_codes
WHERE id = $1
FOR UPDATE;

-- name: GetPromotionCodeByCode :one
SELECT id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version
FROM promotion_codes
WHERE upper(code) = upper($1);

-- name: ListPromotionCodes :many
SELECT id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version
FROM promotion_codes
WHERE (sqlc.narg('scope')::text IS NULL OR scope = sqlc.narg('scope'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('limit_rows') OFFSET sqlc.arg('offset_rows');

-- name: UpdatePromotionCode :one
UPDATE promotion_codes
SET description           = $3,
    discount_params       = $4,
    constraints           = $5,
    valid_from            = $6,
    valid_until           = $7,
    max_uses              = $8,
    max_uses_per_customer = $9,
    updated_at            = $10,
    version               = version + 1
WHERE id = $1 AND version = $2
RETURNING id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version;

-- name: DisablePromotionCode :one
UPDATE promotion_codes
SET status = 'disabled', updated_at = $2, version = version + 1
WHERE id = $1
RETURNING id, code, scope, description, discount_type, discount_params, constraints, valid_from, valid_until, max_uses, max_uses_per_customer, used_count, status, created_by, created_at, updated_at, version;

-- name: ConsumePromotionSlot :one
UPDATE promotion_codes
SET used_count = used_count + 1, updated_at = $2, version = version + 1
WHERE id = $1
  AND status = 'active'
  AND $2::timestamptz BETWEEN valid_from AND valid_until
  AND (max_uses IS NULL OR used_count < max_uses)
RETURNING id, used_count;

-- name: InsertPromotionApplication :one
INSERT INTO promotion_applications (
    id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id,
    status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13
)
RETURNING id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at;

-- name: GetPromotionApplicationByIDForUpdate :one
SELECT id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
FROM promotion_applications
WHERE id = $1
FOR UPDATE;

-- name: GetPromotionApplicationByID :one
SELECT id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
FROM promotion_applications
WHERE id = $1;

-- name: GetLiveApplicationByBooking :one
SELECT id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
FROM promotion_applications
WHERE booking_id = $1 AND status IN ('applied','consumed')
FOR UPDATE;

-- name: GetLiveApplicationByGroup :one
SELECT id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
FROM promotion_applications
WHERE booking_group_id = $1 AND status IN ('applied','consumed')
FOR UPDATE;

-- name: GetLiveApplicationByInvoice :one
SELECT id, promotion_id, customer_id, scope, booking_id, booking_group_id, invoice_id, status, original_subtotal, discount_amount, rule_snapshot, consumed_at, created_at, updated_at
FROM promotion_applications
WHERE invoice_id = $1 AND status IN ('applied','consumed');

-- name: MarkPromotionApplicationConsumed :one
UPDATE promotion_applications
SET status = 'consumed', consumed_at = $2, updated_at = $2
WHERE id = $1 AND status = 'applied'
RETURNING id;

-- name: MarkPromotionApplicationReleased :one
UPDATE promotion_applications
SET status = 'released', updated_at = $2
WHERE id = $1 AND status = 'applied'
RETURNING id;

-- name: CountConsumedPromotionApplicationsByCustomer :one
SELECT count(*)::int AS consumed_count
FROM promotion_applications
WHERE promotion_id = $1 AND customer_id = $2 AND status = 'consumed';
