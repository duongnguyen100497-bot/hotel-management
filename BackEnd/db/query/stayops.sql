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
