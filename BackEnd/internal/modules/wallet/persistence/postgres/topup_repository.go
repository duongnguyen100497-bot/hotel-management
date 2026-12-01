package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

const topupIntentColumns = `id, customer_id, requested_wallet_amount, expected_transfer_amount, deposit_multiplier, credited_wallet_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at, version`

func scanTopupIntent(row pgx.Row) (domain.WalletTopupIntent, error) {
	var t domain.WalletTopupIntent
	var status string
	var mult int32
	var version int32
	err := row.Scan(
		&t.ID,
		&t.CustomerID,
		&t.RequestedWalletAmount,
		&t.ExpectedTransferAmount,
		&mult,
		&t.CreditedWalletAmount,
		&t.Currency,
		&t.BankReference,
		&status,
		&t.ExpiresAt,
		&t.IdempotencyKey,
		&t.CreatedAt,
		&t.UpdatedAt,
		&version,
	)
	if err != nil {
		return domain.WalletTopupIntent{}, err
	}
	t.DepositMultiplier = int(mult)
	t.Status = domain.TopupIntentStatus(status)
	t.Version = int(version)
	return t, nil
}

// InsertTopupIntent persists a new wallet_topup_intents row.
func (r *Repository) InsertTopupIntent(ctx context.Context, intent domain.WalletTopupIntent) (domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		INSERT INTO wallet_topup_intents (
			id, customer_id, requested_wallet_amount, expected_transfer_amount,
			deposit_multiplier, credited_wallet_amount, currency, bank_reference,
			status, expires_at, idempotency_key, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12)
		RETURNING `+topupIntentColumns,
		intent.ID,
		intent.CustomerID,
		intent.RequestedWalletAmount,
		intent.ExpectedTransferAmount,
		int32(intent.DepositMultiplier),
		intent.CreditedWalletAmount,
		intent.Currency,
		intent.BankReference,
		string(intent.Status),
		intent.ExpiresAt,
		intent.IdempotencyKey,
		intent.CreatedAt,
	)
	out, err := scanTopupIntent(row)
	if err != nil {
		return domain.WalletTopupIntent{}, db.MapPgError(err)
	}
	return out, nil
}

// GetTopupIntentByCustomerIdempotencyKey returns an existing top-up intent for (customerID, key) or (nil, nil).
func (r *Repository) GetTopupIntentByCustomerIdempotencyKey(ctx context.Context, customerID uuid.UUID, key string) (*domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		SELECT `+topupIntentColumns+`
		FROM wallet_topup_intents
		WHERE customer_id = $1 AND idempotency_key = $2
	`, customerID, key)
	out, err := scanTopupIntent(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// GetActiveTopupIntentByCustomerForUpdate locks and returns the customer's awaiting_bank_transfer top-up intent or (nil, nil).
func (r *Repository) GetActiveTopupIntentByCustomerForUpdate(ctx context.Context, customerID uuid.UUID) (*domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		SELECT `+topupIntentColumns+`
		FROM wallet_topup_intents
		WHERE customer_id = $1 AND status = 'awaiting_bank_transfer'
		ORDER BY created_at DESC
		LIMIT 1
		FOR UPDATE
	`, customerID)
	out, err := scanTopupIntent(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// GetTopupIntentByIDForUpdate locks and returns a top-up intent by ID.
func (r *Repository) GetTopupIntentByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		SELECT `+topupIntentColumns+`
		FROM wallet_topup_intents
		WHERE id = $1
		FOR UPDATE
	`, id)
	out, err := scanTopupIntent(row)
	if err != nil {
		return domain.WalletTopupIntent{}, db.MapPgError(err)
	}
	return out, nil
}

// GetTopupIntentByBankReferenceForUpdate locks and returns a top-up intent by bank_reference or (nil, nil).
func (r *Repository) GetTopupIntentByBankReferenceForUpdate(ctx context.Context, bankRef string) (*domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		SELECT `+topupIntentColumns+`
		FROM wallet_topup_intents
		WHERE bank_reference = $1
		FOR UPDATE
	`, bankRef)
	out, err := scanTopupIntent(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	return &out, nil
}

// UpdateTopupIntentStatus updates status and credited_wallet_amount on a top-up intent.
func (r *Repository) UpdateTopupIntentStatus(
	ctx context.Context,
	id uuid.UUID,
	status domain.TopupIntentStatus,
	creditedAmount decimal.Decimal,
	now time.Time,
) (domain.WalletTopupIntent, error) {
	row := db.Querier(ctx, r.pool).QueryRow(ctx, `
		UPDATE wallet_topup_intents
		SET status = $2,
		    credited_wallet_amount = $3,
		    updated_at = $4,
		    version = version + 1
		WHERE id = $1
		RETURNING `+topupIntentColumns,
		id, string(status), creditedAmount, now,
	)
	out, err := scanTopupIntent(row)
	if err != nil {
		return domain.WalletTopupIntent{}, db.MapPgError(err)
	}
	return out, nil
}

// ClaimExpiredTopupIntents locks up to limit overdue awaiting_bank_transfer top-up intents using SKIP LOCKED.
func (r *Repository) ClaimExpiredTopupIntents(ctx context.Context, now time.Time, limit int) ([]domain.WalletTopupIntent, error) {
	rows, err := db.Querier(ctx, r.pool).Query(ctx, `
		SELECT `+topupIntentColumns+`
		FROM wallet_topup_intents
		WHERE status = 'awaiting_bank_transfer' AND expires_at <= $1
		ORDER BY expires_at ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`, now, limit)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	res := make([]domain.WalletTopupIntent, 0)
	for rows.Next() {
		var t domain.WalletTopupIntent
		var status string
		var mult, version int32
		if err := rows.Scan(
			&t.ID, &t.CustomerID, &t.RequestedWalletAmount, &t.ExpectedTransferAmount,
			&mult, &t.CreditedWalletAmount, &t.Currency, &t.BankReference,
			&status, &t.ExpiresAt, &t.IdempotencyKey, &t.CreatedAt, &t.UpdatedAt, &version,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		t.DepositMultiplier = int(mult)
		t.Status = domain.TopupIntentStatus(status)
		t.Version = int(version)
		res = append(res, t)
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return res, nil
}

// UpdateBankReceiptTopupOutcome updates a bank receipt matched to a wallet top-up intent.
func (r *Repository) UpdateBankReceiptTopupOutcome(
	ctx context.Context,
	id uuid.UUID,
	status domain.BankReceiptStatus,
	matchedTopupIntentID, creditedCustomerID *uuid.UUID,
) (domain.BankReceipt, error) {
	if _, err := db.Querier(ctx, r.pool).Exec(ctx, `
		UPDATE bank_receipts
		SET status = $2,
		    matched_topup_intent_id = $3,
		    credited_customer_id = $4
		WHERE id = $1
	`, id, string(status), matchedTopupIntentID, creditedCustomerID); err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	row, err := r.queries(ctx).GetBankReceiptByIDForUpdate(ctx, id)
	if err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	rec := toDomainBankReceipt(row)
	rec.MatchedTopupIntentID = matchedTopupIntentID
	return rec, nil
}
