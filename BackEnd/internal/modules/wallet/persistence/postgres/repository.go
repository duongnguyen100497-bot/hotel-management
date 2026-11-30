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
