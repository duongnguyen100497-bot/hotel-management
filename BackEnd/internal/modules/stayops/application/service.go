package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/domain"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
)

// Exported application-level aliases for cross-module consumers.
type (
	Stay                 = domain.Stay
	ServiceConsumption   = domain.ServiceConsumption
	Invoice              = domain.Invoice
	InvoiceStatus        = domain.InvoiceStatus
	InvoiceLine          = domain.InvoiceLine
	InvoiceLineType      = domain.InvoiceLineType
	InvoicePayment       = domain.InvoicePayment
	InvoicePaymentMethod = domain.InvoicePaymentMethod
)

const (
	EventStayCheckedOut         = "stay.checked_out"
	EventInvoicePaymentRecorded = "invoice.payment_recorded"
)

// WalletBillingPort defines the cross-module wallet methods consumed by stayops (check-out, counter invoice payment & detail view).
type WalletBillingPort interface {
	GetNetSettledByBooking(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error)
	ListPaymentAllocationsByBooking(ctx context.Context, bookingID uuid.UUID) ([]walletapp.PaymentAllocation, error)
	DebitForInvoicePayment(
		ctx context.Context,
		customerID uuid.UUID,
		invoiceID uuid.UUID,
		amount decimal.Decimal,
		actorUserID *uuid.UUID,
		idempotencyKey string,
		note string,
	) (walletapp.Wallet, walletapp.LedgerEntry, error)
}

// StayReader exposes stay occupancy queries for Phase 6 (reporting).
type StayReader interface {
	CountOccupiedStaysAt(ctx context.Context, snapshotAt time.Time) (int, error)
}

// InvoicePaymentReader exposes counter invoice payment queries for Phase 6 (revenue & returning customer cohort).
type InvoicePaymentReader interface {
	ListInvoicePaymentsInRange(ctx context.Context, from, to time.Time) ([]InvoicePayment, error)
	SumInvoicePaymentsInRange(ctx context.Context, from, to time.Time) (decimal.Decimal, error)
}

// Repository defines the PostgreSQL persistence contract for the stayops module.
type Repository interface {
	InsertStay(ctx context.Context, stay domain.Stay) (domain.Stay, error)
	GetStayByID(ctx context.Context, id uuid.UUID) (domain.Stay, error)
	GetStayByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Stay, error)
	GetStayByBookingID(ctx context.Context, bookingID uuid.UUID) (domain.Stay, error)
	GetStayByBookingIDForUpdate(ctx context.Context, bookingID uuid.UUID) (domain.Stay, error)
	MarkStayCheckedOut(ctx context.Context, stayID uuid.UUID, checkedOutAt time.Time, checkedOutBy uuid.UUID) (domain.Stay, error)
	CountOccupiedStaysAt(ctx context.Context, snapshotAt time.Time) (int, error)
	InsertStayServiceConsumption(ctx context.Context, c domain.ServiceConsumption) (domain.ServiceConsumption, error)
	ListStayServiceConsumptionsByStayID(ctx context.Context, stayID uuid.UUID) ([]domain.ServiceConsumption, error)
	InsertInvoice(ctx context.Context, inv domain.Invoice) (domain.Invoice, error)
	InsertInvoiceLine(ctx context.Context, line domain.InvoiceLine) (domain.InvoiceLine, error)
	ListInvoiceLinesByInvoiceID(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoiceLine, error)
	GetInvoiceByID(ctx context.Context, id uuid.UUID) (domain.Invoice, error)
	GetInvoiceByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Invoice, error)
	UpdateInvoicePaymentTotals(ctx context.Context, id uuid.UUID, alreadyPaid, remainingDue decimal.Decimal, status domain.InvoiceStatus, paidAt *time.Time, now time.Time) (domain.Invoice, error)
	InsertInvoicePayment(ctx context.Context, p domain.InvoicePayment) (domain.InvoicePayment, error)
	GetInvoicePaymentByIdempotencyKey(ctx context.Context, key string) (*domain.InvoicePayment, error)
	ListInvoicePaymentsByInvoiceID(ctx context.Context, invoiceID uuid.UUID) ([]domain.InvoicePayment, error)
	ListInvoicePaymentsInRange(ctx context.Context, from, to time.Time) ([]domain.InvoicePayment, error)
	SumInvoicePaymentsInRange(ctx context.Context, from, to time.Time) (decimal.Decimal, error)
	ListInvoices(ctx context.Context, customerID *uuid.UUID, status string, fromAt, toAt *time.Time, cursor string, limit int) ([]domain.Invoice, *string, error)
}

// CheckInParams defines inputs for POST /api/v1/bookings/{id}/check-in.
type CheckInParams struct {
	BookingID uuid.UUID
	Note      string
}

// CheckInResult bundles the created stay, updated booking, and updated room returned from check-in.
type CheckInResult struct {
	Stay    domain.Stay      `json:"stay"`
	Booking bookingapp.Booking `json:"booking"`
	Room    propertyapp.Room `json:"room"`
}

// ServicePromotionPort defines the cross-module promotion methods for SERVICE checkout codes.
type ServicePromotionPort interface {
	PreviewServicePromotion(ctx context.Context, rawCode string, customerID uuid.UUID, lines []promotionapp.ServiceLineInput) (promotionapp.ServicePromotionPreview, error)
	ConsumeServicePromotionLocked(ctx context.Context, rawCode string, customerID uuid.UUID, invoiceID uuid.UUID, lines []promotionapp.ServiceLineInput, now time.Time) (promotionapp.ServicePromotionPreview, promotionapp.PromotionApplication, error)
}

// Service implements stay operations (check-in, service consumptions, atomic check-out, invoicing, counter payments).
type Service struct {
	txRunner   db.TxRunner
	repo       Repository
	bookings   bookingapp.BookingStatusService
	roomStates propertyapp.RoomStateService
	services   propertyapp.ServiceCatalogReader
	pricing    pricingapp.QuoteCalculator
	wallet     WalletBillingPort
	promotions ServicePromotionPort
	customers  peopleapp.CustomerReader
	authz      rbacapp.Authorizer
	audit      auditapp.Recorder
	outbox     auditapp.OutboxEnqueuer
	clk        clock.Clock
	ids        id.Generator
	logger     *slog.Logger
}

// SetPromotionService wires the promotion module for SERVICE checkout discounts.
func (s *Service) SetPromotionService(p ServicePromotionPort) {
	s.promotions = p
}

var (
	_ StayReader           = (*Service)(nil)
	_ InvoicePaymentReader = (*Service)(nil)
)

// NewService constructs a stayops application service.
func NewService(
	txRunner db.TxRunner,
	repo Repository,
	bookings bookingapp.BookingStatusService,
	roomStates propertyapp.RoomStateService,
	services propertyapp.ServiceCatalogReader,
	pricing pricingapp.QuoteCalculator,
	wallet WalletBillingPort,
	customers peopleapp.CustomerReader,
	authz rbacapp.Authorizer,
	audit auditapp.Recorder,
	outbox auditapp.OutboxEnqueuer,
	clk clock.Clock,
	ids id.Generator,
) *Service {
	if clk == nil {
		clk = clock.NewSystem()
	}
	if ids == nil {
		ids = id.NewUUIDGenerator()
	}
	return &Service{
		txRunner:   txRunner,
		repo:       repo,
		bookings:   bookings,
		roomStates: roomStates,
		services:   services,
		pricing:    pricing,
		wallet:     wallet,
		customers:  customers,
		authz:      authz,
		audit:      audit,
		outbox:     outbox,
		clk:        clk,
		ids:        ids,
		logger:     slog.Default(),
	}
}

// WithLogger attaches a structured logger to the stayops service.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// CheckIn atomically checks in a confirmed booking (paid online or walk-in confirmed by staff),
// creates the 1:1 stays row, transitions the booking to checked_in (recomputing group status),
// and marks the physical room as occupied in a single PostgreSQL transaction.
func (s *Service) CheckIn(ctx context.Context, actor auth.Principal, params CheckInParams) (CheckInResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return CheckInResult{}, apperror.Forbidden("only staff with stay.check_in permission can check in guests")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "stay.check_in"); err != nil {
			return CheckInResult{}, err
		}
	}
	if params.BookingID == uuid.Nil {
		return CheckInResult{}, apperror.Validation("invalid booking id", apperror.FieldError{
			Field:   "bookingId",
			Message: "bookingId is required",
		})
	}

	note := strings.TrimSpace(params.Note)
	reason := "guest_checked_in"
	if note != "" {
		reason = note
	}
	actorID := actor.UserID
	now := s.clk.Now()
	var result CheckInResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// 1. Lock booking (FOR UPDATE), verify status == confirmed, transition -> checked_in & recompute group.
		updatedBooking, err := s.bookings.MarkCheckedIn(txCtx, params.BookingID, &actorID, reason)
		if err != nil {
			return err
		}

		// 2. Lock physical room (FOR UPDATE), verify operational_status == available, transition -> occupied.
		updatedRoom, err := s.roomStates.MarkOccupied(txCtx, updatedBooking.RoomID, &actorID, reason)
		if err != nil {
			return err
		}

		// 3. Create 1:1 stay row (UNIQUE booking_id guards against duplicate check-in).
		stay, err := s.repo.InsertStay(txCtx, domain.Stay{
			ID:          s.ids.NewUUID(),
			BookingID:   updatedBooking.ID,
			RoomID:      updatedBooking.RoomID,
			CheckedInAt: now,
			CheckedInBy: actorID,
			Note:        note,
			CreatedAt:   now,
			UpdatedAt:   now,
			Version:     1,
		})
		if err != nil {
			return err
		}

		// 4. Append audit trail within the same transaction.
		if s.audit != nil {
			sid := stay.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "stayops.checked_in",
				ResourceType:  "stay",
				ResourceID:    &sid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        reason,
				AfterData: map[string]any{
					"stay_id":       stay.ID.String(),
					"booking_id":    updatedBooking.ID.String(),
					"room_id":       updatedRoom.ID.String(),
					"checked_in_at": stay.CheckedInAt.UTC().Format(time.RFC3339),
					"note":          stay.Note,
				},
			}); err != nil {
				return err
			}
		}

		result = CheckInResult{
			Stay:    stay,
			Booking: updatedBooking,
			Room:    updatedRoom,
		}
		return nil
	})
	return result, err
}

// CountOccupiedStaysAt returns the count of stays occupied at snapshotAt (consumed by Phase 6 reporting).
func (s *Service) CountOccupiedStaysAt(ctx context.Context, snapshotAt time.Time) (int, error) {
	return s.repo.CountOccupiedStaysAt(ctx, snapshotAt)
}
