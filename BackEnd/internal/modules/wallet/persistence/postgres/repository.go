package postgres

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/persistence/postgres/sqlcgen"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// Repository implements PostgreSQL persistence for the wallet & payments module.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository constructs a PostgreSQL wallet repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(db.Querier(ctx, r.pool))
}

// EnsureWallet idempotently creates (or fetches) the wallet for a customer.
func (r *Repository) EnsureWallet(ctx context.Context, walletID, customerID uuid.UUID, currency string, now time.Time) (domain.Wallet, error) {
	row, err := r.queries(ctx).EnsureWallet(ctx, sqlcgen.EnsureWalletParams{
		ID:         walletID,
		CustomerID: customerID,
		Currency:   currency,
		CreatedAt:  now,
	})
	if err != nil {
		return domain.Wallet{}, db.MapPgError(err)
	}
	return toDomainWallet(row), nil
}

// GetWalletByCustomerID fetches a customer's wallet without locking.
func (r *Repository) GetWalletByCustomerID(ctx context.Context, customerID uuid.UUID) (domain.Wallet, error) {
	row, err := r.queries(ctx).GetWalletByCustomerID(ctx, customerID)
	if err != nil {
		return domain.Wallet{}, db.MapPgError(err)
	}
	return toDomainWallet(row), nil
}

// GetWalletByCustomerIDForUpdate locks and returns a customer's wallet row.
func (r *Repository) GetWalletByCustomerIDForUpdate(ctx context.Context, customerID uuid.UUID) (domain.Wallet, error) {
	row, err := r.queries(ctx).GetWalletByCustomerIDForUpdate(ctx, customerID)
	if err != nil {
		return domain.Wallet{}, db.MapPgError(err)
	}
	return toDomainWallet(row), nil
}

// GetWalletByIDForUpdate locks and returns a wallet row by ID.
func (r *Repository) GetWalletByIDForUpdate(ctx context.Context, walletID uuid.UUID) (domain.Wallet, error) {
	row, err := r.queries(ctx).GetWalletByIDForUpdate(ctx, walletID)
	if err != nil {
		return domain.Wallet{}, db.MapPgError(err)
	}
	return toDomainWallet(row), nil
}

// UpdateWalletBalances updates available and held balances and increments version.
func (r *Repository) UpdateWalletBalances(ctx context.Context, walletID uuid.UUID, available, held decimal.Decimal, now time.Time) (domain.Wallet, error) {
	row, err := r.queries(ctx).UpdateWalletBalances(ctx, sqlcgen.UpdateWalletBalancesParams{
		ID:               walletID,
		AvailableBalance: available,
		HeldBalance:      held,
		UpdatedAt:        now,
	})
	if err != nil {
		return domain.Wallet{}, db.MapPgError(err)
	}
	return toDomainWallet(row), nil
}

// InsertWalletLedgerEntry appends a new immutable ledger entry.
func (r *Repository) InsertWalletLedgerEntry(ctx context.Context, entry domain.LedgerEntry) (domain.LedgerEntry, error) {
	row, err := r.queries(ctx).InsertWalletLedgerEntry(ctx, sqlcgen.InsertWalletLedgerEntryParams{
		ID:             entry.ID,
		WalletID:       entry.WalletID,
		EntryType:      string(entry.EntryType),
		Amount:         entry.Amount,
		AvailableAfter: entry.AvailableAfter,
		HeldAfter:      entry.HeldAfter,
		ReferenceType:  toPGText(entry.ReferenceType),
		ReferenceID:    entry.ReferenceID,
		IdempotencyKey: entry.IdempotencyKey,
		Note:           toPGText(entry.Note),
		CreatedBy:      entry.CreatedBy,
		CreatedAt:      entry.CreatedAt,
	})
	if err != nil {
		return domain.LedgerEntry{}, db.MapPgError(err)
	}
	return toDomainLedgerEntry(row), nil
}

// GetWalletLedgerEntryByIdempotencyKey looks up an existing ledger entry by idempotency_key.
// Returns (nil, nil) if no entry exists.
func (r *Repository) GetWalletLedgerEntryByIdempotencyKey(ctx context.Context, key string) (*domain.LedgerEntry, error) {
	row, err := r.queries(ctx).GetWalletLedgerEntryByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	entry := toDomainLedgerEntry(row)
	return &entry, nil
}

// ListWalletLedgerEntries returns cursor-paginated ledger entries ordered newest-first.
func (r *Repository) ListWalletLedgerEntries(
	ctx context.Context,
	walletID uuid.UUID,
	entryType string,
	fromAt, toAt *time.Time,
	cursor string,
	limit int,
) ([]domain.LedgerEntry, *string, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var (
		cursorCreatedAt *time.Time
		cursorID        *uuid.UUID
	)
	if strings.TrimSpace(cursor) != "" {
		ts, id, err := decodeTimeUUIDCursor(cursor)
		if err != nil {
			return nil, nil, apperror.Validation("invalid cursor", apperror.FieldError{
				Field:   "cursor",
				Message: "malformed pagination cursor",
			})
		}
		cursorCreatedAt = &ts
		cursorID = &id
	}

	rows, err := r.queries(ctx).ListWalletLedgerEntries(ctx, sqlcgen.ListWalletLedgerEntriesParams{
		WalletID:        walletID,
		EntryType:       toPGText(strings.TrimSpace(entryType)),
		FromAt:          fromAt,
		ToAt:            toAt,
		CursorCreatedAt: cursorCreatedAt,
		CursorID:        cursorID,
		PageLimit:       int32(limit + 1),
	})
	if err != nil {
		return nil, nil, db.MapPgError(err)
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		encoded := encodeTimeUUIDCursor(last.CreatedAt, last.ID)
		nextCursor = &encoded
	}

	items := make([]domain.LedgerEntry, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDomainLedgerEntry(row))
	}
	return items, nextCursor, nil
}

// InsertPaymentIntent inserts a new payment intent row.
func (r *Repository) InsertPaymentIntent(ctx context.Context, intent domain.PaymentIntent) (domain.PaymentIntent, error) {
	row, err := r.queries(ctx).InsertPaymentIntent(ctx, sqlcgen.InsertPaymentIntentParams{
		ID:                     intent.ID,
		CustomerID:             intent.CustomerID,
		BookingID:              intent.BookingID,
		BookingGroupID:         intent.BookingGroupID,
		TotalAmount:            intent.TotalAmount,
		WalletAmount:           intent.WalletAmount,
		BankAmount:             intent.BankAmount,
		Currency:               intent.Currency,
		BankReference:          toPGText(intent.BankReference),
		Status:                 string(intent.Status),
		ExpiresAt:              intent.ExpiresAt,
		IdempotencyKey:         intent.IdempotencyKey,
		CreatedAt:              intent.CreatedAt,
		PromotionApplicationID: intent.PromotionApplicationID,
	})
	if err != nil {
		return domain.PaymentIntent{}, db.MapPgError(err)
	}
	return toDomainPaymentIntent(row), nil
}

// FailPaymentIntent transitions a payment intent to failed and records a machine-readable failureCode.
func (r *Repository) FailPaymentIntent(ctx context.Context, id uuid.UUID, failureCode string, now time.Time) (domain.PaymentIntent, error) {
	row, err := r.queries(ctx).FailPaymentIntent(ctx, sqlcgen.FailPaymentIntentParams{
		ID:          id,
		FailureCode: toPGText(failureCode),
		UpdatedAt:   now,
	})
	if err != nil {
		return domain.PaymentIntent{}, db.MapPgError(err)
	}
	return toDomainPaymentIntent(row), nil
}

// GetPaymentIntentByIDForUpdate locks and returns a payment intent by ID.
func (r *Repository) GetPaymentIntentByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.PaymentIntent, error) {
	row, err := r.queries(ctx).GetPaymentIntentByIDForUpdate(ctx, id)
	if err != nil {
		return domain.PaymentIntent{}, db.MapPgError(err)
	}
	return toDomainPaymentIntent(row), nil
}

// GetPaymentIntentByCustomerIdempotencyKey looks up an existing payment intent by (customer_id, idempotency_key).
func (r *Repository) GetPaymentIntentByCustomerIdempotencyKey(ctx context.Context, customerID uuid.UUID, key string) (*domain.PaymentIntent, error) {
	row, err := r.queries(ctx).GetPaymentIntentByCustomerIdempotencyKey(ctx, sqlcgen.GetPaymentIntentByCustomerIdempotencyKeyParams{
		CustomerID:     customerID,
		IdempotencyKey: key,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	intent := toDomainPaymentIntent(row)
	return &intent, nil
}

// FindActivePaymentIntentsByBookingOrGroupForUpdate locks active awaiting_bank_transfer intents for a booking or its group.
func (r *Repository) FindActivePaymentIntentsByBookingOrGroupForUpdate(ctx context.Context, bookingID uuid.UUID, bookingGroupID *uuid.UUID) ([]domain.PaymentIntent, error) {
	rows, err := r.queries(ctx).FindActivePaymentIntentsByBookingOrGroupForUpdate(ctx, sqlcgen.FindActivePaymentIntentsByBookingOrGroupForUpdateParams{
		BookingID:      &bookingID,
		BookingGroupID: bookingGroupID,
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}
	res := make([]domain.PaymentIntent, 0, len(rows))
	for _, row := range rows {
		res = append(res, toDomainPaymentIntent(row))
	}
	return res, nil
}

// ClaimExpiredPaymentIntents locks up to limit expired awaiting_bank_transfer intents using SKIP LOCKED.
func (r *Repository) ClaimExpiredPaymentIntents(ctx context.Context, now time.Time, limit int) ([]domain.PaymentIntent, error) {
	rows, err := r.queries(ctx).ClaimExpiredPaymentIntents(ctx, sqlcgen.ClaimExpiredPaymentIntentsParams{
		ExpiresAt: now,
		Limit:     int32(limit),
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}
	res := make([]domain.PaymentIntent, 0, len(rows))
	for _, row := range rows {
		res = append(res, toDomainPaymentIntent(row))
	}
	return res, nil
}

// UpdatePaymentIntentStatus transitions a payment intent's status.
func (r *Repository) UpdatePaymentIntentStatus(ctx context.Context, id uuid.UUID, status domain.PaymentIntentStatus, now time.Time) (domain.PaymentIntent, error) {
	row, err := r.queries(ctx).UpdatePaymentIntentStatus(ctx, sqlcgen.UpdatePaymentIntentStatusParams{
		ID:        id,
		Status:    string(status),
		UpdatedAt: now,
	})
	if err != nil {
		return domain.PaymentIntent{}, db.MapPgError(err)
	}
	return toDomainPaymentIntent(row), nil
}

// InsertWalletHold inserts a wallet hold row for a split payment intent.
func (r *Repository) InsertWalletHold(ctx context.Context, hold domain.WalletHold) (domain.WalletHold, error) {
	row, err := r.queries(ctx).InsertWalletHold(ctx, sqlcgen.InsertWalletHoldParams{
		ID:              hold.ID,
		WalletID:        hold.WalletID,
		PaymentIntentID: hold.PaymentIntentID,
		Amount:          hold.Amount,
		Status:          string(hold.Status),
		ExpiresAt:       hold.ExpiresAt,
		CreatedAt:       hold.CreatedAt,
	})
	if err != nil {
		return domain.WalletHold{}, db.MapPgError(err)
	}
	return toDomainWalletHold(row), nil
}

// GetWalletHoldByIntentIDForUpdate locks and returns the wallet hold for an intent, or (nil, nil) if none exists.
func (r *Repository) GetWalletHoldByIntentIDForUpdate(ctx context.Context, intentID uuid.UUID) (*domain.WalletHold, error) {
	row, err := r.queries(ctx).GetWalletHoldByIntentIDForUpdate(ctx, intentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	h := toDomainWalletHold(row)
	return &h, nil
}

// UpdateWalletHoldStatus updates a wallet hold's status.
func (r *Repository) UpdateWalletHoldStatus(ctx context.Context, id uuid.UUID, status domain.WalletHoldStatus, now time.Time) (domain.WalletHold, error) {
	row, err := r.queries(ctx).UpdateWalletHoldStatus(ctx, sqlcgen.UpdateWalletHoldStatusParams{
		ID:        id,
		Status:    string(status),
		UpdatedAt: now,
	})
	if err != nil {
		return domain.WalletHold{}, db.MapPgError(err)
	}
	return toDomainWalletHold(row), nil
}

// InsertPaymentAllocation records a per-booking payment allocation.
func (r *Repository) InsertPaymentAllocation(ctx context.Context, alloc domain.PaymentAllocation) (domain.PaymentAllocation, error) {
	row, err := r.queries(ctx).InsertPaymentAllocation(ctx, sqlcgen.InsertPaymentAllocationParams{
		ID:                  alloc.ID,
		PaymentIntentID:     alloc.PaymentIntentID,
		BookingID:           alloc.BookingID,
		WalletLedgerEntryID: alloc.WalletLedgerEntryID,
		BankReceiptID:       alloc.BankReceiptID,
		Amount:              alloc.Amount,
		Source:              string(alloc.Source),
		SettledAt:           alloc.SettledAt,
	})
	if err != nil {
		return domain.PaymentAllocation{}, db.MapPgError(err)
	}
	return toDomainPaymentAllocation(row), nil
}

// ListPaymentAllocationsByIntentID lists all per-booking allocations belonging to a payment intent.
func (r *Repository) ListPaymentAllocationsByIntentID(ctx context.Context, intentID uuid.UUID) ([]domain.PaymentAllocation, error) {
	rows, err := r.queries(ctx).ListPaymentAllocationsByIntentID(ctx, intentID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	res := make([]domain.PaymentAllocation, 0, len(rows))
	for _, row := range rows {
		res = append(res, toDomainPaymentAllocation(row))
	}
	return res, nil
}

// ListPaymentAllocationsByBookingID lists all settled online allocations for a booking.
func (r *Repository) ListPaymentAllocationsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.PaymentAllocation, error) {
	rows, err := r.queries(ctx).ListPaymentAllocationsByBookingID(ctx, bookingID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	res := make([]domain.PaymentAllocation, 0, len(rows))
	for _, row := range rows {
		res = append(res, toDomainPaymentAllocation(row))
	}
	return res, nil
}

// GetPaymentIntentByBankReferenceForUpdate locks and returns a payment intent by bank_reference, or (nil, nil) if not found.
func (r *Repository) GetPaymentIntentByBankReferenceForUpdate(ctx context.Context, bankRef string) (*domain.PaymentIntent, error) {
	row, err := r.queries(ctx).GetPaymentIntentByBankReferenceForUpdate(ctx, toPGText(bankRef))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	intent := toDomainPaymentIntent(row)
	return &intent, nil
}

// InsertBankReceiptIfNotExists inserts a bank receipt using ON CONFLICT (provider_tx_id) DO NOTHING.
// Returns (receipt, true, nil) on insert, or (zero, false, nil) if provider_tx_id already exists.
func (r *Repository) InsertBankReceiptIfNotExists(ctx context.Context, receipt domain.BankReceipt) (domain.BankReceipt, bool, error) {
	row, err := r.queries(ctx).InsertBankReceiptIfNotExists(ctx, sqlcgen.InsertBankReceiptIfNotExistsParams{
		ID:               receipt.ID,
		Provider:         receipt.Provider,
		ProviderTxID:     receipt.ProviderTxID,
		ReceivingAccount: receipt.ReceivingAccount,
		Amount:           receipt.Amount,
		Currency:         receipt.Currency,
		ParsedReference:  toPGText(receipt.ParsedReference),
		TransferContent:  toPGText(receipt.TransferContent),
		RawPayloadHash:   receipt.RawPayloadHash,
		Status:           string(receipt.Status),
		ReceivedAt:       receipt.ReceivedAt,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.BankReceipt{}, false, nil
		}
		return domain.BankReceipt{}, false, db.MapPgError(err)
	}
	return toDomainBankReceipt(row), true, nil
}

// GetBankReceiptByProviderTxID retrieves a bank receipt by provider_tx_id.
func (r *Repository) GetBankReceiptByProviderTxID(ctx context.Context, providerTxID string) (domain.BankReceipt, error) {
	row, err := r.queries(ctx).GetBankReceiptByProviderTxID(ctx, providerTxID)
	if err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	return toDomainBankReceipt(row), nil
}

// UpdateBankReceiptOutcome updates a bank receipt's status and linked payment_intent/customer IDs.
func (r *Repository) UpdateBankReceiptOutcome(ctx context.Context, id uuid.UUID, status domain.BankReceiptStatus, matchedIntentID, creditedCustomerID *uuid.UUID) (domain.BankReceipt, error) {
	row, err := r.queries(ctx).UpdateBankReceiptOutcome(ctx, sqlcgen.UpdateBankReceiptOutcomeParams{
		ID:                     id,
		Status:                 string(status),
		MatchedPaymentIntentID: matchedIntentID,
		CreditedCustomerID:     creditedCustomerID,
	})
	if err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	return toDomainBankReceipt(row), nil
}

// GetBankReceiptByIDForUpdate locks and returns a bank receipt by ID.
func (r *Repository) GetBankReceiptByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.BankReceipt, error) {
	row, err := r.queries(ctx).GetBankReceiptByIDForUpdate(ctx, id)
	if err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	return toDomainBankReceipt(row), nil
}

// ReconcileBankReceipt marks an unmatched receipt as reconciled.
func (r *Repository) ReconcileBankReceipt(ctx context.Context, id uuid.UUID, creditedCustomerID *uuid.UUID, reconciledBy uuid.UUID, reconciledAt time.Time, note string) (domain.BankReceipt, error) {
	row, err := r.queries(ctx).ReconcileBankReceipt(ctx, sqlcgen.ReconcileBankReceiptParams{
		ID:                 id,
		CreditedCustomerID: creditedCustomerID,
		ReconciledBy:       &reconciledBy,
		ReconciledAt:       &reconciledAt,
		ReconcileNote:      toPGText(note),
	})
	if err != nil {
		return domain.BankReceipt{}, db.MapPgError(err)
	}
	return toDomainBankReceipt(row), nil
}

// ListBankReceipts returns cursor-paginated bank receipts ordered newest-first.
func (r *Repository) ListBankReceipts(ctx context.Context, status string, fromAt, toAt *time.Time, cursor string, limit int) ([]domain.BankReceipt, *string, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var (
		cursorReceivedAt *time.Time
		cursorID         *uuid.UUID
	)
	if strings.TrimSpace(cursor) != "" {
		ts, id, err := decodeTimeUUIDCursor(cursor)
		if err != nil {
			return nil, nil, apperror.Validation("invalid cursor", apperror.FieldError{
				Field:   "cursor",
				Message: "malformed pagination cursor",
			})
		}
		cursorReceivedAt = &ts
		cursorID = &id
	}

	rows, err := r.queries(ctx).ListBankReceipts(ctx, sqlcgen.ListBankReceiptsParams{
		Status:           toPGText(strings.TrimSpace(status)),
		FromAt:           fromAt,
		ToAt:             toAt,
		CursorReceivedAt: cursorReceivedAt,
		CursorID:         cursorID,
		PageLimit:        int32(limit + 1),
	})
	if err != nil {
		return nil, nil, db.MapPgError(err)
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		encoded := encodeTimeUUIDCursor(last.ReceivedAt, last.ID)
		nextCursor = &encoded
	}

	items := make([]domain.BankReceipt, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDomainBankReceipt(row))
	}
	return items, nextCursor, nil
}

// SumPaymentAllocationsByBookingID sums all settled payment allocations for a booking.
func (r *Repository) SumPaymentAllocationsByBookingID(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error) {
	sum, err := r.queries(ctx).SumPaymentAllocationsByBookingID(ctx, bookingID)
	if err != nil {
		return decimal.Zero, db.MapPgError(err)
	}
	return sum, nil
}

// SumRefundsByBookingID sums all prior refunds for a booking.
func (r *Repository) SumRefundsByBookingID(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error) {
	sum, err := r.queries(ctx).SumRefundsByBookingID(ctx, bookingID)
	if err != nil {
		return decimal.Zero, db.MapPgError(err)
	}
	return sum, nil
}

// InsertRefund inserts a new refund record.
func (r *Repository) InsertRefund(ctx context.Context, refund domain.Refund) (domain.Refund, error) {
	row, err := r.queries(ctx).InsertRefund(ctx, sqlcgen.InsertRefundParams{
		ID:                  refund.ID,
		BookingID:           refund.BookingID,
		CustomerID:          refund.CustomerID,
		WalletLedgerEntryID: refund.WalletLedgerEntryID,
		Amount:              refund.Amount,
		Reason:              refund.Reason,
		TriggerType:         string(refund.TriggerType),
		IdempotencyKey:      refund.IdempotencyKey,
		CreatedBy:           refund.CreatedBy,
		CreatedAt:           refund.CreatedAt,
	})
	if err != nil {
		return domain.Refund{}, db.MapPgError(err)
	}
	return toDomainRefund(row), nil
}

// GetRefundByIdempotencyKey looks up a refund by idempotency_key, returning (nil, nil) if not found.
func (r *Repository) GetRefundByIdempotencyKey(ctx context.Context, key string) (*domain.Refund, error) {
	row, err := r.queries(ctx).GetRefundByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	ref := toDomainRefund(row)
	return &ref, nil
}

func toDomainRefund(row sqlcgen.Refund) domain.Refund {
	return domain.Refund{
		ID:                  row.ID,
		BookingID:           row.BookingID,
		CustomerID:          row.CustomerID,
		WalletLedgerEntryID: row.WalletLedgerEntryID,
		Amount:              row.Amount,
		Reason:              row.Reason,
		TriggerType:         domain.RefundTriggerType(row.TriggerType),
		IdempotencyKey:      row.IdempotencyKey,
		CreatedBy:           row.CreatedBy,
		CreatedAt:           row.CreatedAt,
	}
}

func toDomainBankReceipt(row sqlcgen.BankReceipt) domain.BankReceipt {
	return domain.BankReceipt{
		ID:                     row.ID,
		Provider:               row.Provider,
		ProviderTxID:           row.ProviderTxID,
		ReceivingAccount:       row.ReceivingAccount,
		Amount:                 row.Amount,
		Currency:               strings.TrimSpace(row.Currency),
		ParsedReference:        fromPGText(row.ParsedReference),
		TransferContent:        fromPGText(row.TransferContent),
		RawPayloadHash:         row.RawPayloadHash,
		Status:                 domain.BankReceiptStatus(row.Status),
		MatchedPaymentIntentID: row.MatchedPaymentIntentID,
		CreditedCustomerID:     row.CreditedCustomerID,
		ReceivedAt:             row.ReceivedAt,
		ReconciledBy:           row.ReconciledBy,
		ReconciledAt:           row.ReconciledAt,
		ReconcileNote:          fromPGText(row.ReconcileNote),
	}
}

func toDomainPaymentIntent(row sqlcgen.PaymentIntent) domain.PaymentIntent {
	return domain.PaymentIntent{
		ID:                     row.ID,
		CustomerID:             row.CustomerID,
		BookingID:              row.BookingID,
		BookingGroupID:         row.BookingGroupID,
		TotalAmount:            row.TotalAmount,
		WalletAmount:           row.WalletAmount,
		BankAmount:             row.BankAmount,
		Currency:               strings.TrimSpace(row.Currency),
		BankReference:          fromPGText(row.BankReference),
		Status:                 domain.PaymentIntentStatus(row.Status),
		PromotionApplicationID: row.PromotionApplicationID,
		FailureCode:            fromPGText(row.FailureCode),
		ExpiresAt:              row.ExpiresAt,
		IdempotencyKey:         row.IdempotencyKey,
		CreatedAt:              row.CreatedAt,
		UpdatedAt:              row.UpdatedAt,
		Version:                int(row.Version),
	}
}

func toDomainWalletHold(row sqlcgen.WalletHold) domain.WalletHold {
	return domain.WalletHold{
		ID:              row.ID,
		WalletID:        row.WalletID,
		PaymentIntentID: row.PaymentIntentID,
		Amount:          row.Amount,
		Status:          domain.WalletHoldStatus(row.Status),
		ExpiresAt:       row.ExpiresAt,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func toDomainPaymentAllocation(row sqlcgen.PaymentAllocation) domain.PaymentAllocation {
	return domain.PaymentAllocation{
		ID:                  row.ID,
		PaymentIntentID:     row.PaymentIntentID,
		BookingID:           row.BookingID,
		WalletLedgerEntryID: row.WalletLedgerEntryID,
		BankReceiptID:       row.BankReceiptID,
		Amount:              row.Amount,
		Source:              domain.AllocationSource(row.Source),
		SettledAt:           row.SettledAt,
	}
}

func toDomainWallet(row sqlcgen.Wallet) domain.Wallet {
	return domain.Wallet{
		ID:               row.ID,
		CustomerID:       row.CustomerID,
		AvailableBalance: row.AvailableBalance,
		HeldBalance:      row.HeldBalance,
		Currency:         strings.TrimSpace(row.Currency),
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
		Version:          int(row.Version),
	}
}

func toDomainLedgerEntry(row sqlcgen.WalletLedgerEntry) domain.LedgerEntry {
	return domain.LedgerEntry{
		ID:             row.ID,
		WalletID:       row.WalletID,
		EntryType:      domain.LedgerEntryType(row.EntryType),
		Amount:         row.Amount,
		AvailableAfter: row.AvailableAfter,
		HeldAfter:      row.HeldAfter,
		ReferenceType:  fromPGText(row.ReferenceType),
		ReferenceID:    row.ReferenceID,
		IdempotencyKey: row.IdempotencyKey,
		Note:           fromPGText(row.Note),
		CreatedBy:      row.CreatedBy,
		CreatedAt:      row.CreatedAt,
	}
}

func toPGText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func fromPGText(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

func encodeTimeUUIDCursor(ts time.Time, id uuid.UUID) string {
	raw := fmt.Sprintf("%s|%s", ts.UTC().Format(time.RFC3339Nano), id.String())
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeTimeUUIDCursor(encoded string) (time.Time, uuid.UUID, error) {
	rawBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	parts := strings.SplitN(string(rawBytes), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, uuid.Nil, errors.New("invalid cursor format")
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	return ts, id, nil
}
