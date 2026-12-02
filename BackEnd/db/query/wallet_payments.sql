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

-- name: InsertPaymentIntent :one
INSERT INTO payment_intents (
    id,
    customer_id,
    booking_id,
    booking_group_id,
    total_amount,
    wallet_amount,
    bank_amount,
    currency,
    bank_reference,
    status,
    expires_at,
    idempotency_key,
    created_at,
    updated_at,
    promotion_application_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13, $14
)
RETURNING id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code;

-- name: GetPaymentIntentByIDForUpdate :one
SELECT id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code
FROM payment_intents
WHERE id = $1
FOR UPDATE;

-- name: GetPaymentIntentByCustomerIdempotencyKey :one
SELECT id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code
FROM payment_intents
WHERE customer_id = $1 AND idempotency_key = $2;

-- name: FindActivePaymentIntentsByBookingOrGroupForUpdate :many
SELECT id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code
FROM payment_intents
WHERE status = 'awaiting_bank_transfer'
  AND (
      booking_id = sqlc.arg(booking_id)
      OR (sqlc.narg(booking_group_id)::uuid IS NOT NULL AND booking_group_id = sqlc.narg(booking_group_id))
  )
ORDER BY id ASC
FOR UPDATE;

-- name: ClaimExpiredPaymentIntents :many
SELECT id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code
FROM payment_intents
WHERE status = 'awaiting_bank_transfer'
  AND expires_at <= $1
ORDER BY expires_at ASC, id ASC
LIMIT $2
FOR UPDATE SKIP LOCKED;

-- name: UpdatePaymentIntentStatus :one
UPDATE payment_intents
SET status     = $2,
    updated_at = $3,
    version    = version + 1
WHERE id = $1
RETURNING id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code;

-- name: InsertWalletHold :one
INSERT INTO wallet_holds (
    id,
    wallet_id,
    payment_intent_id,
    amount,
    status,
    expires_at,
    created_at,
    updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $7
)
RETURNING id, wallet_id, payment_intent_id, amount, status, expires_at, created_at, updated_at;

-- name: GetWalletHoldByIntentIDForUpdate :one
SELECT id, wallet_id, payment_intent_id, amount, status, expires_at, created_at, updated_at
FROM wallet_holds
WHERE payment_intent_id = $1
FOR UPDATE;

-- name: UpdateWalletHoldStatus :one
UPDATE wallet_holds
SET status     = $2,
    updated_at = $3
WHERE id = $1
RETURNING id, wallet_id, payment_intent_id, amount, status, expires_at, created_at, updated_at;

-- name: InsertPaymentAllocation :one
INSERT INTO payment_allocations (
    id,
    payment_intent_id,
    booking_id,
    wallet_ledger_entry_id,
    bank_receipt_id,
    amount,
    source,
    settled_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING id, payment_intent_id, booking_id, wallet_ledger_entry_id, bank_receipt_id, amount, source, settled_at;

-- name: ListPaymentAllocationsByIntentID :many
SELECT id, payment_intent_id, booking_id, wallet_ledger_entry_id, bank_receipt_id, amount, source, settled_at
FROM payment_allocations
WHERE payment_intent_id = $1
ORDER BY settled_at ASC, id ASC;

-- name: ListPaymentAllocationsByBookingID :many
SELECT id, payment_intent_id, booking_id, wallet_ledger_entry_id, bank_receipt_id, amount, source, settled_at
FROM payment_allocations
WHERE booking_id = $1
ORDER BY settled_at ASC, id ASC;

-- name: GetPaymentIntentByBankReferenceForUpdate :one
SELECT id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code
FROM payment_intents
WHERE bank_reference = $1
FOR UPDATE;

-- name: InsertBankReceiptIfNotExists :one
INSERT INTO bank_receipts (
    id,
    provider,
    provider_tx_id,
    receiving_account,
    amount,
    currency,
    parsed_reference,
    transfer_content,
    raw_payload_hash,
    status,
    received_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
ON CONFLICT (provider_tx_id) DO NOTHING
RETURNING id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id;

-- name: GetBankReceiptByProviderTxID :one
SELECT id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id
FROM bank_receipts
WHERE provider_tx_id = $1;

-- name: UpdateBankReceiptOutcome :one
UPDATE bank_receipts
SET status                    = $2,
    matched_payment_intent_id = $3,
    credited_customer_id      = $4
WHERE id = $1
RETURNING id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id;

-- name: GetBankReceiptByIDForUpdate :one
SELECT id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id
FROM bank_receipts
WHERE id = $1
FOR UPDATE;

-- name: ReconcileBankReceipt :one
UPDATE bank_receipts
SET status               = 'reconciled',
    credited_customer_id = $2,
    reconciled_by        = $3,
    reconciled_at        = $4,
    reconcile_note       = $5
WHERE id = $1
RETURNING id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id;

-- name: ListBankReceipts :many
SELECT id, provider, provider_tx_id, receiving_account, amount, currency, parsed_reference, transfer_content, raw_payload_hash, status, matched_payment_intent_id, credited_customer_id, received_at, reconciled_by, reconciled_at, reconcile_note, matched_topup_intent_id
FROM bank_receipts
WHERE (sqlc.narg(status)::varchar IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR received_at >= sqlc.narg(from_at))
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR received_at <= sqlc.narg(to_at))
  AND (
      sqlc.narg(cursor_received_at)::timestamptz IS NULL
      OR (received_at, id) < (sqlc.narg(cursor_received_at)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY received_at DESC, id DESC
LIMIT sqlc.arg(page_limit);

-- name: SumPaymentAllocationsByBookingID :one
SELECT COALESCE(SUM(amount), 0)::numeric(14,2) AS total_allocated
FROM payment_allocations
WHERE booking_id = $1;

-- name: SumRefundsByBookingID :one
SELECT COALESCE(SUM(amount), 0)::numeric(14,2) AS total_refunded
FROM refunds
WHERE booking_id = $1;

-- name: InsertRefund :one
INSERT INTO refunds (
    id,
    booking_id,
    customer_id,
    wallet_ledger_entry_id,
    amount,
    reason,
    trigger_type,
    idempotency_key,
    created_by,
    created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
RETURNING id, booking_id, customer_id, wallet_ledger_entry_id, amount, reason, trigger_type, idempotency_key, created_by, created_at;

-- name: GetRefundByIdempotencyKey :one
SELECT id, booking_id, customer_id, wallet_ledger_entry_id, amount, reason, trigger_type, idempotency_key, created_by, created_at
FROM refunds
WHERE idempotency_key = $1;

-- name: FailPaymentIntent :one
UPDATE payment_intents
SET status       = 'failed',
    failure_code = $2,
    updated_at   = $3,
    version      = version + 1
WHERE id = $1
RETURNING id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version, promotion_application_id, failure_code;
