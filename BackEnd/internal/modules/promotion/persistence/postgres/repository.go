package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/persistence/postgres/sqlcgen"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// Repository implements PostgreSQL persistence for the promotion module.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository constructs a promotion PostgreSQL repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(db.Querier(ctx, r.pool))
}

func (r *Repository) InsertPromotionCode(ctx context.Context, p domain.PromotionCode) (domain.PromotionCode, error) {
	constraintsJSON, err := marshalConstraints(p.Constraints)
	if err != nil {
		return domain.PromotionCode{}, err
	}
	row, err := r.queries(ctx).InsertPromotionCode(ctx, sqlcgen.InsertPromotionCodeParams{
		ID:                 p.ID,
		Code:               p.Code,
		Scope:              string(p.Scope),
		Description:        p.Description,
		DiscountType:       string(p.DiscountType),
		DiscountParams:     p.DiscountParams,
		Constraints:        constraintsJSON,
		ValidFrom:          p.ValidFrom,
		ValidUntil:         p.ValidUntil,
		MaxUses:            toPGInt4(p.MaxUses),
		MaxUsesPerCustomer: toPGInt4(p.MaxUsesPerCustomer),
		CreatedBy:          p.CreatedBy,
		CreatedAt:          p.CreatedAt,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return domain.PromotionCode{}, apperror.Conflict("a promotion code with this code already exists")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

func (r *Repository) GetPromotionCodeByID(ctx context.Context, id uuid.UUID) (domain.PromotionCode, error) {
	row, err := r.queries(ctx).GetPromotionCodeByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromotionCode{}, apperror.PromotionNotFound("promotion code not found")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

func (r *Repository) GetPromotionCodeByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.PromotionCode, error) {
	row, err := r.queries(ctx).GetPromotionCodeByIDForUpdate(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromotionCode{}, apperror.PromotionNotFound("promotion code not found")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

func (r *Repository) GetPromotionCodeByCode(ctx context.Context, code string) (domain.PromotionCode, error) {
	row, err := r.queries(ctx).GetPromotionCodeByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromotionCode{}, apperror.PromotionNotFound("promotion code not found")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

func (r *Repository) ListPromotionCodes(ctx context.Context, scope, status string, limit, offset int) ([]domain.PromotionCode, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.queries(ctx).ListPromotionCodes(ctx, sqlcgen.ListPromotionCodesParams{
		Scope:      toPGText(scope),
		Status:     toPGText(status),
		LimitRows:  int32(limit),
		OffsetRows: int32(offset),
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.PromotionCode, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomainPromotionCode(row))
	}
	return out, nil
}

func (r *Repository) UpdatePromotionCode(ctx context.Context, p domain.PromotionCode, expectedVersion int) (domain.PromotionCode, error) {
	constraintsJSON, err := marshalConstraints(p.Constraints)
	if err != nil {
		return domain.PromotionCode{}, err
	}
	row, err := r.queries(ctx).UpdatePromotionCode(ctx, sqlcgen.UpdatePromotionCodeParams{
		ID:                 p.ID,
		Version:            int32(expectedVersion),
		Description:        p.Description,
		DiscountParams:     p.DiscountParams,
		Constraints:        constraintsJSON,
		ValidFrom:          p.ValidFrom,
		ValidUntil:         p.ValidUntil,
		MaxUses:            toPGInt4(p.MaxUses),
		MaxUsesPerCustomer: toPGInt4(p.MaxUsesPerCustomer),
		UpdatedAt:          p.UpdatedAt,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromotionCode{}, apperror.VersionConflict("promotion code was modified concurrently")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

func (r *Repository) DisablePromotionCode(ctx context.Context, id uuid.UUID, now time.Time) (domain.PromotionCode, error) {
	row, err := r.queries(ctx).DisablePromotionCode(ctx, sqlcgen.DisablePromotionCodeParams{
		ID:        id,
		UpdatedAt: now,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PromotionCode{}, apperror.PromotionNotFound("promotion code not found")
		}
		return domain.PromotionCode{}, db.MapPgError(err)
	}
	return toDomainPromotionCode(row), nil
}

// ConsumePromotionSlot atomically checks status/validity/max_uses and increments used_count in a single UPDATE.
// Returns (usedCount, true, nil) on success, or (0, false, nil) when 0 rows matched (exhausted/expired/disabled).
func (r *Repository) ConsumePromotionSlot(ctx context.Context, id uuid.UUID, now time.Time) (int, bool, error) {
	row, err := r.queries(ctx).ConsumePromotionSlot(ctx, sqlcgen.ConsumePromotionSlotParams{
		ID:        id,
		UpdatedAt: now,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, db.MapPgError(err)
	}
	return int(row.UsedCount), true, nil
}

func (r *Repository) InsertPromotionApplication(ctx context.Context, app domain.PromotionApplication) (domain.PromotionApplication, error) {
	row, err := r.queries(ctx).InsertPromotionApplication(ctx, sqlcgen.InsertPromotionApplicationParams{
		ID:               app.ID,
		PromotionID:      app.PromotionID,
		CustomerID:       app.CustomerID,
		Scope:            string(app.Scope),
		BookingID:        app.BookingID,
		BookingGroupID:   app.BookingGroupID,
		InvoiceID:        app.InvoiceID,
		Status:           string(app.Status),
		OriginalSubtotal: app.OriginalSubtotal,
		DiscountAmount:   app.DiscountAmount,
		RuleSnapshot:     app.RuleSnapshot,
		ConsumedAt:       app.ConsumedAt,
		CreatedAt:        app.CreatedAt,
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return domain.PromotionApplication{}, apperror.PromotionScopeConflict("a promotion code is already applied to this target")
		}
		return domain.PromotionApplication{}, db.MapPgError(err)
	}
	return toDomainPromotionApplication(row), nil
}

func (r *Repository) GetPromotionApplicationByID(ctx context.Context, id uuid.UUID) (*domain.PromotionApplication, error) {
	row, err := r.queries(ctx).GetPromotionApplicationByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	v := toDomainPromotionApplication(row)
	return &v, nil
}

func (r *Repository) GetPromotionApplicationByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.PromotionApplication, error) {
	row, err := r.queries(ctx).GetPromotionApplicationByIDForUpdate(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	v := toDomainPromotionApplication(row)
	return &v, nil
}

func (r *Repository) GetLiveApplicationByBooking(ctx context.Context, bookingID uuid.UUID) (*domain.PromotionApplication, error) {
	row, err := r.queries(ctx).GetLiveApplicationByBooking(ctx, &bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	v := toDomainPromotionApplication(row)
	return &v, nil
}

func (r *Repository) GetLiveApplicationByGroup(ctx context.Context, groupID uuid.UUID) (*domain.PromotionApplication, error) {
	row, err := r.queries(ctx).GetLiveApplicationByGroup(ctx, &groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	v := toDomainPromotionApplication(row)
	return &v, nil
}

func (r *Repository) GetLiveApplicationByInvoice(ctx context.Context, invoiceID uuid.UUID) (*domain.PromotionApplication, error) {
	row, err := r.queries(ctx).GetLiveApplicationByInvoice(ctx, &invoiceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, db.MapPgError(err)
	}
	v := toDomainPromotionApplication(row)
	return &v, nil
}

func (r *Repository) MarkPromotionApplicationConsumed(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	_, err := r.queries(ctx).MarkPromotionApplicationConsumed(ctx, sqlcgen.MarkPromotionApplicationConsumedParams{
		ID:         id,
		ConsumedAt: &now,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return true, nil
}

func (r *Repository) MarkPromotionApplicationReleased(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	_, err := r.queries(ctx).MarkPromotionApplicationReleased(ctx, sqlcgen.MarkPromotionApplicationReleasedParams{
		ID:        id,
		UpdatedAt: now,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, db.MapPgError(err)
	}
	return true, nil
}

func (r *Repository) CountConsumedByCustomer(ctx context.Context, promotionID, customerID uuid.UUID) (int, error) {
	cnt, err := r.queries(ctx).CountConsumedPromotionApplicationsByCustomer(ctx, sqlcgen.CountConsumedPromotionApplicationsByCustomerParams{
		PromotionID: promotionID,
		CustomerID:  customerID,
	})
	if err != nil {
		return 0, db.MapPgError(err)
	}
	return int(cnt), nil
}

func toDomainPromotionCode(row sqlcgen.PromotionCode) domain.PromotionCode {
	var constraints []domain.ConstraintSpec
	if len(row.Constraints) > 0 {
		_ = json.Unmarshal(row.Constraints, &constraints)
	}
	if constraints == nil {
		constraints = []domain.ConstraintSpec{}
	}
	p := domain.PromotionCode{
		ID:                 row.ID,
		Code:               row.Code,
		Scope:              domain.Scope(row.Scope),
		Description:        row.Description,
		DiscountType:       domain.DiscountType(row.DiscountType),
		DiscountParams:     row.DiscountParams,
		Constraints:        constraints,
		ValidFrom:          row.ValidFrom,
		ValidUntil:         row.ValidUntil,
		MaxUses:            fromPGInt4(row.MaxUses),
		MaxUsesPerCustomer: fromPGInt4(row.MaxUsesPerCustomer),
		UsedCount:          int(row.UsedCount),
		Status:             domain.Status(row.Status),
		CreatedBy:          row.CreatedBy,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
		Version:            int(row.Version),
	}
	p.PopulateRemaining()
	return p
}

func toDomainPromotionApplication(row sqlcgen.PromotionApplication) domain.PromotionApplication {
	return domain.PromotionApplication{
		ID:               row.ID,
		PromotionID:      row.PromotionID,
		CustomerID:       row.CustomerID,
		Scope:            domain.Scope(row.Scope),
		BookingID:        row.BookingID,
		BookingGroupID:   row.BookingGroupID,
		InvoiceID:        row.InvoiceID,
		Status:           domain.ApplicationStatus(row.Status),
		OriginalSubtotal: row.OriginalSubtotal,
		DiscountAmount:   row.DiscountAmount,
		RuleSnapshot:     row.RuleSnapshot,
		ConsumedAt:       row.ConsumedAt,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func marshalConstraints(c []domain.ConstraintSpec) ([]byte, error) {
	if c == nil {
		return []byte("[]"), nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func toPGInt4(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{Valid: false}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func fromPGInt4(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int32)
	return &i
}

func toPGText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{Valid: false}
	}
	return pgtype.Text{String: s, Valid: true}
}
