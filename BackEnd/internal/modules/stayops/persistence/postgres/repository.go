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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/persistence/postgres/sqlcgen"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// Repository implements stayops PostgreSQL persistence backed by sqlcgen.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository constructs a PostgreSQL stayops repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(db.Querier(ctx, r.pool))
}

// InsertStay inserts a new stay record linked 1:1 to a booking.
func (r *Repository) InsertStay(ctx context.Context, stay domain.Stay) (domain.Stay, error) {
	row, err := r.q(ctx).InsertStay(ctx, sqlcgen.InsertStayParams{
		ID:          stay.ID,
		BookingID:   stay.BookingID,
		RoomID:      stay.RoomID,
		CheckedInAt: stay.CheckedInAt,
		CheckedInBy: stay.CheckedInBy,
		Note:        stay.Note,
		CreatedAt:   stay.CreatedAt,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return domain.Stay{}, apperror.Conflict("booking has already been checked in")
		}
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// GetStayByID loads a stay by ID.
func (r *Repository) GetStayByID(ctx context.Context, id uuid.UUID) (domain.Stay, error) {
	row, err := r.q(ctx).GetStayByID(ctx, id)
	if err != nil {
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// GetStayByIDForUpdate locks and loads a stay by ID.
func (r *Repository) GetStayByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Stay, error) {
	row, err := r.q(ctx).GetStayByIDForUpdate(ctx, id)
	if err != nil {
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// GetStayByBookingID loads a stay by booking ID.
func (r *Repository) GetStayByBookingID(ctx context.Context, bookingID uuid.UUID) (domain.Stay, error) {
	row, err := r.q(ctx).GetStayByBookingID(ctx, bookingID)
	if err != nil {
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// GetStayByBookingIDForUpdate locks and loads a stay by booking ID.
func (r *Repository) GetStayByBookingIDForUpdate(ctx context.Context, bookingID uuid.UUID) (domain.Stay, error) {
	row, err := r.q(ctx).GetStayByBookingIDForUpdate(ctx, bookingID)
	if err != nil {
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// MarkStayCheckedOut records checked_out_at and checked_out_by on an open stay.
func (r *Repository) MarkStayCheckedOut(ctx context.Context, stayID uuid.UUID, checkedOutAt time.Time, checkedOutBy uuid.UUID) (domain.Stay, error) {
	uid := checkedOutBy
	row, err := r.q(ctx).MarkStayCheckedOut(ctx, sqlcgen.MarkStayCheckedOutParams{
		ID:           stayID,
		CheckedOutAt: &checkedOutAt,
		CheckedOutBy: &uid,
	})
	if err != nil {
		return domain.Stay{}, db.MapPgError(err)
	}
	return mapStay(row), nil
}

// CountOccupiedStaysAt returns the number of stays active at the given timestamp (for Phase 6 19:00 occupancy snapshot).
func (r *Repository) CountOccupiedStaysAt(ctx context.Context, snapshotAt time.Time) (int, error) {
	n, err := r.q(ctx).CountOccupiedStaysAt(ctx, snapshotAt)
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return int(n), nil
}

// InsertStayServiceConsumption inserts an immutable service consumption snapshot for an open stay.
func (r *Repository) InsertStayServiceConsumption(ctx context.Context, c domain.ServiceConsumption) (domain.ServiceConsumption, error) {
	row, err := r.q(ctx).InsertStayServiceConsumption(ctx, sqlcgen.InsertStayServiceConsumptionParams{
		ID:                  c.ID,
		StayID:              c.StayID,
		ServiceID:           c.ServiceID,
		ServiceNameSnapshot: c.ServiceNameSnapshot,
		UnitPriceSnapshot:   c.UnitPriceSnapshot,
		VatRateID:           c.VatRateID,
		VatRateSnapshot:     c.VatRateSnapshot,
		Quantity:            c.Quantity,
		SubtotalAmount:      c.SubtotalAmount,
		VatAmount:           c.VatAmount,
		TotalAmount:         c.TotalAmount,
		ConsumedAt:          c.ConsumedAt,
		AddedBy:             c.AddedBy,
		CreatedAt:           c.CreatedAt,
	})
	if err != nil {
		return domain.ServiceConsumption{}, db.MapPgError(err)
	}
	return mapServiceConsumption(row), nil
}

// ListStayServiceConsumptionsByStayID returns all service consumptions for a stay in chronological order.
func (r *Repository) ListStayServiceConsumptionsByStayID(ctx context.Context, stayID uuid.UUID) ([]domain.ServiceConsumption, error) {
	rows, err := r.q(ctx).ListStayServiceConsumptionsByStayID(ctx, stayID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.ServiceConsumption, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapServiceConsumption(row))
	}
	return out, nil
}

func mapServiceConsumption(c sqlcgen.StayServiceConsumption) domain.ServiceConsumption {
	return domain.ServiceConsumption{
		ID:                  c.ID,
		StayID:              c.StayID,
		ServiceID:           c.ServiceID,
		ServiceNameSnapshot: c.ServiceNameSnapshot,
		UnitPriceSnapshot:   c.UnitPriceSnapshot,
		VatRateID:           c.VatRateID,
		VatRateSnapshot:     c.VatRateSnapshot,
		Quantity:            c.Quantity,
		SubtotalAmount:      c.SubtotalAmount,
		VatAmount:           c.VatAmount,
		TotalAmount:         c.TotalAmount,
		ConsumedAt:          c.ConsumedAt,
		AddedBy:             c.AddedBy,
		CreatedAt:           c.CreatedAt,
	}
}

// InsertInvoice persists an immutable check-out invoice.
func (r *Repository) InsertInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error) {
	row, err := r.q(ctx).InsertInvoice(ctx, sqlcgen.InsertInvoiceParams{
		ID:                 inv.ID,
		ReferenceCode:      inv.ReferenceCode,
		BookingID:          inv.BookingID,
		StayID:             inv.StayID,
		CustomerID:         inv.CustomerID,
		Currency:           inv.Currency,
		SubtotalAmount:     inv.SubtotalAmount,
		VatAmount:          inv.VatAmount,
		TotalAmount:        inv.TotalAmount,
		AlreadyPaidAmount:  inv.AlreadyPaidAmount,
		RemainingDueAmount: inv.RemainingDueAmount,
		Status:             string(inv.Status),
		IssuedAt:           inv.IssuedAt,
		PaidAt:             inv.PaidAt,
		CreatedAt:          inv.CreatedAt,
		DiscountAmount:     inv.DiscountAmount,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return domain.Invoice{}, apperror.Conflict("invoice already exists for this stay/booking")
		}
		return domain.Invoice{}, db.MapPgError(err)
	}
	return mapInvoice(row), nil
}

// InsertInvoiceLine persists an immutable invoice line item.
func (r *Repository) InsertInvoiceLine(ctx context.Context, line domain.InvoiceLine) (domain.InvoiceLine, error) {
	row, err := r.q(ctx).InsertInvoiceLine(ctx, sqlcgen.InsertInvoiceLineParams{
		ID:                   line.ID,
		InvoiceID:            line.InvoiceID,
		LineNo:               int16(line.LineNo),
		LineType:             string(line.LineType),
		Description:          line.Description,
		Quantity:             line.Quantity,
		UnitPrice:            line.UnitPrice,
		VatRate:              line.VatRate,
		SubtotalAmount:       line.SubtotalAmount,
		VatAmount:            line.VatAmount,
		LineTotal:            line.LineTotal,
		ServiceConsumptionID: line.ServiceConsumptionID,
		DiscountAmount:       line.DiscountAmount,
	})
	if err != nil {
		return domain.InvoiceLine{}, db.MapPgError(err)
	}
	return mapInvoiceLine(row), nil
}

// ListInvoiceLinesByInvoiceID lists all lines for an invoice ordered by line_no ASC.
func (r *Repository) ListInvoiceLinesByInvoiceID(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoiceLine, error) {
	rows, err := r.q(ctx).ListInvoiceLinesByInvoiceID(ctx, invoiceID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.InvoiceLine, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapInvoiceLine(row))
	}
	return out, nil
}

func mapInvoice(i sqlcgen.Invoice) domain.Invoice {
	return domain.Invoice{
		ID:                 i.ID,
		ReferenceCode:      i.ReferenceCode,
		BookingID:          i.BookingID,
		StayID:             i.StayID,
		CustomerID:         i.CustomerID,
		Currency:           i.Currency,
		SubtotalAmount:     i.SubtotalAmount,
		DiscountAmount:     i.DiscountAmount,
		VatAmount:          i.VatAmount,
		TotalAmount:        i.TotalAmount,
		AlreadyPaidAmount:  i.AlreadyPaidAmount,
		RemainingDueAmount: i.RemainingDueAmount,
		Status:             domain.InvoiceStatus(i.Status),
		IssuedAt:           i.IssuedAt,
		PaidAt:             i.PaidAt,
		CreatedAt:          i.CreatedAt,
		UpdatedAt:          i.UpdatedAt,
		Version:            int(i.Version),
	}
}

func mapInvoiceLine(l sqlcgen.InvoiceLine) domain.InvoiceLine {
	return domain.InvoiceLine{
		ID:                   l.ID,
		InvoiceID:            l.InvoiceID,
		LineNo:               int(l.LineNo),
		LineType:             domain.InvoiceLineType(l.LineType),
		Description:          l.Description,
		Quantity:             l.Quantity,
		UnitPrice:            l.UnitPrice,
		VatRate:              l.VatRate,
		SubtotalAmount:       l.SubtotalAmount,
		DiscountAmount:       l.DiscountAmount,
		VatAmount:            l.VatAmount,
		LineTotal:            l.LineTotal,
		ServiceConsumptionID: l.ServiceConsumptionID,
	}
}

// GetInvoiceByID loads an invoice by ID.
func (r *Repository) GetInvoiceByID(ctx context.Context, id uuid.UUID) (domain.Invoice, error) {
	row, err := r.q(ctx).GetInvoiceByID(ctx, id)
	if err != nil {
		return domain.Invoice{}, db.MapPgError(err)
	}
	return mapInvoice(row), nil
}

// GetInvoiceByIDForUpdate locks and loads an invoice by ID.
func (r *Repository) GetInvoiceByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Invoice, error) {
	row, err := r.q(ctx).GetInvoiceByIDForUpdate(ctx, id)
	if err != nil {
		return domain.Invoice{}, db.MapPgError(err)
	}
	return mapInvoice(row), nil
}

// UpdateInvoicePaymentTotals updates already_paid_amount, remaining_due_amount, status, and paid_at on an invoice.
func (r *Repository) UpdateInvoicePaymentTotals(
	ctx context.Context,
	id uuid.UUID,
	alreadyPaid decimal.Decimal,
	remainingDue decimal.Decimal,
	status domain.InvoiceStatus,
	paidAt *time.Time,
	now time.Time,
) (domain.Invoice, error) {
	row, err := r.q(ctx).UpdateInvoicePaymentTotals(ctx, sqlcgen.UpdateInvoicePaymentTotalsParams{
		ID:                 id,
		AlreadyPaidAmount:  alreadyPaid,
		RemainingDueAmount: remainingDue,
		Status:             string(status),
		PaidAt:             paidAt,
		UpdatedAt:          now,
	})
	if err != nil {
		return domain.Invoice{}, db.MapPgError(err)
	}
	return mapInvoice(row), nil
}

// InsertInvoicePayment appends an immutable counter payment record against an invoice.
func (r *Repository) InsertInvoicePayment(ctx context.Context, p domain.InvoicePayment) (domain.InvoicePayment, error) {
	row, err := r.q(ctx).InsertInvoicePayment(ctx, sqlcgen.InsertInvoicePaymentParams{
		ID:                  p.ID,
		ReferenceCode:       p.ReferenceCode,
		InvoiceID:           p.InvoiceID,
		BookingID:           p.BookingID,
		Method:              string(p.Method),
		Amount:              p.Amount,
		Currency:            p.Currency,
		WalletLedgerEntryID: p.WalletLedgerEntryID,
		IdempotencyKey:      p.IdempotencyKey,
		Note:                p.Note,
		RecordedBy:          p.RecordedBy,
		RecordedAt:          p.RecordedAt,
	})
	if err != nil {
		return domain.InvoicePayment{}, db.MapPgError(err)
	}
	return mapInvoicePayment(row), nil
}

// GetInvoicePaymentByIdempotencyKey looks up an existing counter payment by scoped idempotency key.
func (r *Repository) GetInvoicePaymentByIdempotencyKey(ctx context.Context, key string) (*domain.InvoicePayment, error) {
	row, err := r.q(ctx).GetInvoicePaymentByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	p := mapInvoicePayment(row)
	return &p, nil
}

// ListInvoicePaymentsByInvoiceID returns all counter payments recorded against an invoice.
func (r *Repository) ListInvoicePaymentsByInvoiceID(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoicePayment, error) {
	rows, err := r.q(ctx).ListInvoicePaymentsByInvoiceID(ctx, invoiceID)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.InvoicePayment, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapInvoicePayment(row))
	}
	return out, nil
}

// ListInvoicePaymentsInRange returns counter payments recorded within [from, to) for Phase 6 reporting.
func (r *Repository) ListInvoicePaymentsInRange(ctx context.Context, from, to time.Time) ([]domain.InvoicePayment, error) {
	rows, err := r.q(ctx).ListInvoicePaymentsInRange(ctx, sqlcgen.ListInvoicePaymentsInRangeParams{
		RecordedAt:   from,
		RecordedAt_2: to,
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.InvoicePayment, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapInvoicePayment(row))
	}
	return out, nil
}

// SumInvoicePaymentsInRange returns the total counter payment amount collected within [from, to).
func (r *Repository) SumInvoicePaymentsInRange(ctx context.Context, from, to time.Time) (decimal.Decimal, error) {
	total, err := r.q(ctx).SumInvoicePaymentsInRange(ctx, sqlcgen.SumInvoicePaymentsInRangeParams{
		RecordedAt:   from,
		RecordedAt_2: to,
	})
	if err != nil {
		return decimal.Zero, db.MapPgError(err)
	}
	return total, nil
}

// ListInvoices returns cursor-paginated invoices filtered by optional customerId, status, and issued_at range.
func (r *Repository) ListInvoices(
	ctx context.Context,
	customerID *uuid.UUID,
	status string,
	fromAt, toAt *time.Time,
	cursor string,
	limit int,
) ([]domain.Invoice, *string, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	where := make([]string, 0, 5)
	args := make([]any, 0, 6)
	argIdx := 1

	if customerID != nil && *customerID != uuid.Nil {
		where = append(where, fmt.Sprintf("customer_id = $%d", argIdx))
		args = append(args, *customerID)
		argIdx++
	}
	if st := strings.TrimSpace(status); st != "" {
		where = append(where, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, st)
		argIdx++
	}
	if fromAt != nil {
		where = append(where, fmt.Sprintf("issued_at >= $%d", argIdx))
		args = append(args, *fromAt)
		argIdx++
	}
	if toAt != nil {
		where = append(where, fmt.Sprintf("issued_at <= $%d", argIdx))
		args = append(args, *toAt)
		argIdx++
	}
	if cur := strings.TrimSpace(cursor); cur != "" {
		curTime, curID, err := decodeInvoiceCursor(cur)
		if err != nil {
			return nil, nil, apperror.Validation("invalid cursor", apperror.FieldError{
				Field:   "cursor",
				Message: "malformed pagination cursor",
			})
		}
		where = append(where, fmt.Sprintf("(issued_at, id) < ($%d, $%d)", argIdx, argIdx+1))
		args = append(args, curTime, curID)
		argIdx += 2
	}

	query := `SELECT id, reference_code, booking_id, stay_id, customer_id, currency, subtotal_amount, vat_amount, total_amount, already_paid_amount, remaining_due_amount, status, issued_at, paid_at, created_at, updated_at, version FROM invoices`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY issued_at DESC, id DESC LIMIT $%d", argIdx)
	args = append(args, limit+1)

	rows, err := db.Querier(ctx, r.pool).Query(ctx, query, args...)
	if err != nil {
		return nil, nil, db.MapPgError(err)
	}
	defer rows.Close()

	items := make([]domain.Invoice, 0, limit+1)
	for rows.Next() {
		var inv domain.Invoice
		var st string
		if err := rows.Scan(
			&inv.ID,
			&inv.ReferenceCode,
			&inv.BookingID,
			&inv.StayID,
			&inv.CustomerID,
			&inv.Currency,
			&inv.SubtotalAmount,
			&inv.VatAmount,
			&inv.TotalAmount,
			&inv.AlreadyPaidAmount,
			&inv.RemainingDueAmount,
			&st,
			&inv.IssuedAt,
			&inv.PaidAt,
			&inv.CreatedAt,
			&inv.UpdatedAt,
			&inv.Version,
		); err != nil {
			return nil, nil, db.MapPgError(err)
		}
		inv.Status = domain.InvoiceStatus(st)
		items = append(items, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, db.MapPgError(err)
	}

	var nextCursor *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		encoded := encodeInvoiceCursor(last.IssuedAt, last.ID)
		nextCursor = &encoded
	}
	return items, nextCursor, nil
}

func encodeInvoiceCursor(issuedAt time.Time, id uuid.UUID) string {
	raw := issuedAt.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeInvoiceCursor(cur string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(cur)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, uuid.Nil, errors.New("invalid cursor parts")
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

func mapInvoicePayment(p sqlcgen.InvoicePayment) domain.InvoicePayment {
	return domain.InvoicePayment{
		ID:                  p.ID,
		ReferenceCode:       p.ReferenceCode,
		InvoiceID:           p.InvoiceID,
		BookingID:           p.BookingID,
		Method:              domain.InvoicePaymentMethod(p.Method),
		Amount:              p.Amount,
		Currency:            p.Currency,
		WalletLedgerEntryID: p.WalletLedgerEntryID,
		IdempotencyKey:      p.IdempotencyKey,
		Note:                p.Note,
		RecordedBy:          p.RecordedBy,
		RecordedAt:          p.RecordedAt,
	}
}

func mapStay(s sqlcgen.Stay) domain.Stay {
	return domain.Stay{
		ID:           s.ID,
		BookingID:    s.BookingID,
		RoomID:       s.RoomID,
		CheckedInAt:  s.CheckedInAt,
		CheckedOutAt: s.CheckedOutAt,
		CheckedInBy:  s.CheckedInBy,
		CheckedOutBy: s.CheckedOutBy,
		Note:         s.Note,
		CreatedAt:    s.CreatedAt,
		UpdatedAt:    s.UpdatedAt,
		Version:      int(s.Version),
	}
}
