package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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
		VatAmount:            l.VatAmount,
		LineTotal:            l.LineTotal,
		ServiceConsumptionID: l.ServiceConsumptionID,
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
