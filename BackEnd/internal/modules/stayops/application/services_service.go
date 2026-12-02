package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// AddStayServiceParams defines inputs for POST /api/v1/stays/{stayId}/services.
type AddStayServiceParams struct {
	StayID     uuid.UUID
	ServiceID  uuid.UUID
	Quantity   decimal.Decimal
	ConsumedAt *time.Time
}

// StayServicesSummary is returned by GET /api/v1/stays/{stayId}/services.
type StayServicesSummary struct {
	StayID         uuid.UUID                   `json:"stayId"`
	Items          []domain.ServiceConsumption `json:"items"`
	SubtotalAmount decimal.Decimal             `json:"subtotalAmount"`
	VatAmount      decimal.Decimal             `json:"vatAmount"`
	TotalAmount    decimal.Decimal             `json:"totalAmount"`
}

// AddStayService records an ancillary service consumed during an active (open) stay,
// capturing immutable snapshots of service name, unit price, and active VAT rate.
func (s *Service) AddStayService(ctx context.Context, actor auth.Principal, params AddStayServiceParams) (domain.ServiceConsumption, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return domain.ServiceConsumption{}, apperror.Forbidden("only staff with stay.service.manage permission can add stay services")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "stay.service.manage"); err != nil {
			return domain.ServiceConsumption{}, err
		}
	}

	var fields []apperror.FieldError
	if params.StayID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "stayId", Message: "stayId is required"})
	}
	if params.ServiceID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "serviceId", Message: "serviceId is required"})
	}
	if !params.Quantity.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "quantity", Message: "quantity must be greater than 0"})
	} else if !params.Quantity.Equal(params.Quantity.Round(2)) {
		fields = append(fields, apperror.FieldError{Field: "quantity", Message: "quantity must have at most 2 decimal places"})
	}
	if len(fields) > 0 {
		return domain.ServiceConsumption{}, apperror.Validation("invalid stay service consumption request", fields...)
	}

	now := s.clk.Now()
	consumedAt := now
	if params.ConsumedAt != nil && !params.ConsumedAt.IsZero() {
		consumedAt = params.ConsumedAt.UTC()
	}
	actorID := actor.UserID
	var created domain.ServiceConsumption

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		stay, err := s.repo.GetStayByIDForUpdate(txCtx, params.StayID)
		if err != nil {
			return err
		}
		if stay.CheckedOutAt != nil {
			return apperror.Conflict("cannot add services to a stay that has already checked out")
		}

		// Verify service exists and is_active = true (returns 409 if deactivated, 404 if not found).
		svcItem, err := s.services.GetActiveService(txCtx, params.ServiceID)
		if err != nil {
			return err
		}

		rawSubtotal := svcItem.UnitPrice.Mul(params.Quantity).Round(2)
		snap, err := s.pricing.Calculate(txCtx, rawSubtotal)
		if err != nil {
			return err
		}
		if snap.VatRateID == nil {
			return apperror.Conflict("no active VAT rate configured for service consumption")
		}

		svcID := svcItem.ID
		item, err := s.repo.InsertStayServiceConsumption(txCtx, domain.ServiceConsumption{
			ID:                  s.ids.NewUUID(),
			StayID:              stay.ID,
			ServiceID:           &svcID,
			ServiceNameSnapshot: svcItem.Name,
			UnitPriceSnapshot:   svcItem.UnitPrice,
			VatRateID:           *snap.VatRateID,
			VatRateSnapshot:     snap.VatRate,
			Quantity:            params.Quantity,
			SubtotalAmount:      snap.Subtotal,
			VatAmount:           snap.VatAmount,
			TotalAmount:         snap.TotalAmount,
			ConsumedAt:          consumedAt,
			AddedBy:             actorID,
			CreatedAt:           now,
		})
		if err != nil {
			return err
		}

		if s.audit != nil {
			cid := item.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "stayops.service_consumption_added",
				ResourceType:  "stay_service_consumption",
				ResourceID:    &cid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"stay_id":      stay.ID.String(),
					"service_id":   svcItem.ID.String(),
					"service_name": item.ServiceNameSnapshot,
					"unit_price":   item.UnitPriceSnapshot.String(),
					"vat_rate":     item.VatRateSnapshot.String(),
					"quantity":     item.Quantity.String(),
					"subtotal":     item.SubtotalAmount.String(),
					"vat_amount":   item.VatAmount.String(),
					"total_amount": item.TotalAmount.String(),
				},
			}); err != nil {
				return err
			}
		}

		created = item
		return nil
	})
	return created, err
}

// ListStayServices returns all service consumptions for a stay along with provisional totals.
// Authorized for staff holding stay.check_in / stay.check_out / stay.service.manage / booking.read,
// or for the customer who owns the stay's booking.
func (s *Service) ListStayServices(ctx context.Context, actor auth.Principal, stayID uuid.UUID) (StayServicesSummary, error) {
	if actor.UserID == uuid.Nil {
		return StayServicesSummary{}, apperror.Unauthenticated("authentication required")
	}
	if stayID == uuid.Nil {
		return StayServicesSummary{}, apperror.Validation("invalid stayId", apperror.FieldError{
			Field:   "stayId",
			Message: "stayId is required",
		})
	}

	stay, err := s.repo.GetStayByID(ctx, stayID)
	if err != nil {
		return StayServicesSummary{}, err
	}

	if actor.Kind == "staff" || actor.Kind == "admin" {
		if err := s.authorizeAny(ctx, actor, "stay.check_in", "stay.check_out", "stay.service.manage", "booking.read"); err != nil {
			return StayServicesSummary{}, err
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return StayServicesSummary{}, err
		}
		bk, err := s.bookings.GetBookingByID(ctx, stay.BookingID)
		if err != nil {
			return StayServicesSummary{}, err
		}
		if bk.CustomerID != cust.ID {
			return StayServicesSummary{}, apperror.Forbidden("you do not have access to another customer's stay services")
		}
	}

	items, err := s.repo.ListStayServiceConsumptionsByStayID(ctx, stay.ID)
	if err != nil {
		return StayServicesSummary{}, err
	}

	subtotal := decimal.Zero
	vat := decimal.Zero
	total := decimal.Zero
	for _, it := range items {
		subtotal = subtotal.Add(it.SubtotalAmount)
		vat = vat.Add(it.VatAmount)
		total = total.Add(it.TotalAmount)
	}

	return StayServicesSummary{
		StayID:         stay.ID,
		Items:          items,
		SubtotalAmount: subtotal,
		VatAmount:      vat,
		TotalAmount:    total,
	}, nil
}

func (s *Service) authorizeAny(ctx context.Context, actor auth.Principal, perms ...string) error {
	if s.authz == nil {
		return nil
	}
	var lastErr error
	for _, perm := range perms {
		if err := s.authz.Authorize(ctx, actor, perm); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return apperror.Forbidden("insufficient permissions")
}
