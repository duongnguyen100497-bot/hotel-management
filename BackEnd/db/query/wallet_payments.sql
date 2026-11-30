-- name: EnsureWallet :one
INSERT INTO wallets (id, customer_id, currency, created_at, updated_at)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (customer_id) DO UPDATE
    SET customer_id = wallets.customer_id
RETURNING id, customer_id, available_balance, held_balance, currency, created_at, updated_at, version;

-- name: GetWalletByCustomerID :one
SELECT id, customer_id, available_balance, held_balance, currency, created_at, updated_at, version
FROM wallets
WHERE customer_id = $1;

-- name: GetWalletByCustomerIDForUpdate :one
SELECT id, customer_id, available_balance, held_balance, currency, created_at, updated_at, version
FROM wallets
WHERE customer_id = $1
FOR UPDATE;

-- name: GetWalletByIDForUpdate :one
SELECT id, customer_id, available_balance, held_balance, currency, created_at, updated_at, version
FROM wallets
WHERE id = $1
FOR UPDATE;

-- name: UpdateWalletBalances :one
UPDATE wallets
SET available_balance = $2,
    held_balance      = $3,
    updated_at        = $4,
    version           = version + 1
WHERE id = $1
RETURNING id, customer_id, available_balance, held_balance, currency, created_at, updated_at, version;

-- name: InsertWalletLedgerEntry :one
INSERT INTO wallet_ledger_entries (
    id,
    wallet_id,
    entry_type,
    amount,
    available_after,
    held_after,
    reference_type,
    reference_id,
    idempotency_key,
    note,
    created_by,
    created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING id, wallet_id, entry_type, amount, available_after, held_after, reference_type, reference_id, idempotency_key, note, created_by, created_at;

-- name: GetWalletLedgerEntryByIdempotencyKey :one
SELECT id, wallet_id, entry_type, amount, available_after, held_after, reference_type, reference_id, idempotency_key, note, created_by, created_at
FROM wallet_ledger_entries
WHERE idempotency_key = $1;

-- name: ListWalletLedgerEntries :many
SELECT id, wallet_id, entry_type, amount, available_after, held_after, reference_type, reference_id, idempotency_key, note, created_by, created_at
FROM wallet_ledger_entries
WHERE wallet_id = sqlc.arg(wallet_id)
  AND (sqlc.narg(entry_type)::varchar IS NULL OR entry_type = sqlc.narg(entry_type))
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR created_at >= sqlc.narg(from_at))
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR created_at <= sqlc.narg(to_at))
  AND (
      sqlc.narg(cursor_created_at)::timestamptz IS NULL
      OR (created_at, id) < (sqlc.narg(cursor_created_at)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit);
