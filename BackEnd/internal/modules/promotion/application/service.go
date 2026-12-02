package application

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/domain"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
)

// Exported application-level aliases for cross-module consumers.
type (
	Scope                = domain.Scope
	DiscountType         = domain.DiscountType
	Status               = domain.Status
	ApplicationStatus    = domain.ApplicationStatus
	PaymentSource        = domain.PaymentSource
	ConstraintSpec       = domain.ConstraintSpec
	PromotionCode        = domain.PromotionCode
	PromotionApplication = domain.PromotionApplication
	QuoteResult          = domain.QuoteResult
	Violation            = domain.Violation
	Registry             = domain.Registry
	Evaluator            = domain.Evaluator
)

const (
	ScopeRoom    = domain.ScopeRoom
	ScopeService = domain.ScopeService

	DiscountTypePercentage  = domain.DiscountTypePercentage
	DiscountTypeFixedAmount = domain.DiscountTypeFixedAmount

	StatusActive   = domain.StatusActive
	StatusDisabled = domain.StatusDisabled

	PaymentSourceWallet = domain.PaymentSourceWallet
	PaymentSourceSepay  = domain.PaymentSourceSepay
)

// NewDefaultRegistry exposes the default strategy registry for composition root wiring.
func NewDefaultRegistry() *Registry {
	return domain.NewDefaultRegistry()
}

// AllocateDiscountProportionally exposes largest-remainder proportional allocation.
func AllocateDiscountProportionally(totalDiscount decimal.Decimal, bases []decimal.Decimal) []decimal.Decimal {
	return domain.AllocateDiscountProportionally(totalDiscount, bases)
}

// Repository defines PostgreSQL persistence for promotions and promotion applications.
type Repository interface {
	InsertPromotionCode(ctx context.Context, p domain.PromotionCode) (domain.PromotionCode, error)
	GetPromotionCodeByID(ctx context.Context, id uuid.UUID) (domain.PromotionCode, error)
	GetPromotionCodeByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.PromotionCode, error)
	GetPromotionCodeByCode(ctx context.Context, code string) (domain.PromotionCode, error)
	ListPromotionCodes(ctx context.Context, scope, status string, limit, offset int) ([]domain.PromotionCode, error)
	UpdatePromotionCode(ctx context.Context, p domain.PromotionCode, expectedVersion int) (domain.PromotionCode, error)
	DisablePromotionCode(ctx context.Context, id uuid.UUID, now time.Time) (domain.PromotionCode, error)
	ConsumePromotionSlot(ctx context.Context, id uuid.UUID, now time.Time) (int, bool, error)

	InsertPromotionApplication(ctx context.Context, app domain.PromotionApplication) (domain.PromotionApplication, error)
	GetPromotionApplicationByID(ctx context.Context, id uuid.UUID) (*domain.PromotionApplication, error)
	GetPromotionApplicationByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.PromotionApplication, error)
	GetLiveApplicationByBooking(ctx context.Context, bookingID uuid.UUID) (*domain.PromotionApplication, error)
	GetLiveApplicationByGroup(ctx context.Context, groupID uuid.UUID) (*domain.PromotionApplication, error)
	GetLiveApplicationByInvoice(ctx context.Context, invoiceID uuid.UUID) (*domain.PromotionApplication, error)
	MarkPromotionApplicationConsumed(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
	MarkPromotionApplicationReleased(ctx context.Context, id uuid.UUID, now time.Time) (bool, error)
	CountConsumedByCustomer(ctx context.Context, promotionID, customerID uuid.UUID) (int, error)
}

// BookingPromotionPort is the cross-module port to read and mutate pending booking prices.
type BookingPromotionPort interface {
	GetPayableTarget(ctx context.Context, bookingID *uuid.UUID, bookingGroupID *uuid.UUID) (bookingapp.PayableTarget, error)
	ApplyBookingDiscounts(ctx context.Context, updates []bookingapp.BookingDiscountUpdate) error
	RestoreBookingPricing(ctx context.Context, bookingIDs []uuid.UUID) error
	ConfirmPaidBookings(ctx context.Context, bookingIDs []uuid.UUID, actorUserID *uuid.UUID, reason string) ([]bookingapp.Booking, error)
}

// ActiveIntentChecker checks whether a booking or group currently has an awaiting_bank_transfer payment intent.
type ActiveIntentChecker interface {
	HasActivePaymentIntent(ctx context.Context, bookingID *uuid.UUID, bookingGroupID *uuid.UUID) (bool, error)
}

// Service implements promotion code management, ROOM application/consumption, and SERVICE checkout discounts.
type Service struct {
	txRunner      db.TxRunner
	repo          Repository
	evaluator     *domain.Evaluator
	bookings      BookingPromotionPort
	pricing       pricingapp.QuoteCalculator
	customers     peopleapp.CustomerReader
	intentChecker ActiveIntentChecker
	authz         rbacapp.Authorizer
	audit         auditapp.Recorder
	clk           clock.Clock
	ids           id.Generator
	logger        *slog.Logger
}

// NewService constructs a promotion application service.
func NewService(
	txRunner db.TxRunner,
	repo Repository,
	registry *domain.Registry,
	bookings BookingPromotionPort,
	pricing pricingapp.QuoteCalculator,
	customers peopleapp.CustomerReader,
	authz rbacapp.Authorizer,
	audit auditapp.Recorder,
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
		txRunner:  txRunner,
		repo:      repo,
		evaluator: domain.NewEvaluator(registry),
		bookings:  bookings,
		pricing:   pricing,
		customers: customers,
		authz:     authz,
		audit:     audit,
		clk:       clk,
		ids:       ids,
		logger:    slog.Default(),
	}
}

// SetActiveIntentChecker wires the wallet module's active intent check (avoids circular constructor deps).
func (s *Service) SetActiveIntentChecker(checker ActiveIntentChecker) {
	s.intentChecker = checker
}

// WithLogger attaches a structured logger.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// CreatePromotionParams defines inputs for POST /api/v1/promotions.
type CreatePromotionParams struct {
	Code               string
	Scope              domain.Scope
	Description        string
	DiscountType       domain.DiscountType
	DiscountParams     json.RawMessage
	Constraints        []domain.ConstraintSpec
	ValidFrom          time.Time
	ValidUntil         time.Time
	MaxUses            *int
	MaxUsesPerCustomer *int
}

// CreatePromotion creates a new ROOM or SERVICE promotion code (admin `promotion.manage`).
func (s *Service) CreatePromotion(ctx context.Context, actor auth.Principal, params CreatePromotionParams) (domain.PromotionCode, error) {
	if actor.UserID == uuid.Nil {
		return domain.PromotionCode{}, apperror.Unauthenticated("authentication required")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "promotion.manage"); err != nil {
			return domain.PromotionCode{}, err
		}
	}

	code := domain.NormalizeCode(params.Code)
	var fields []apperror.FieldError
	if fe := domain.ValidateCode(code); fe != nil {
		fields = append(fields, *fe)
	}
	if !domain.IsValidScope(params.Scope) {
		fields = append(fields, apperror.FieldError{Field: "scope", Message: "scope must be ROOM or SERVICE"})
	}
	if params.ValidFrom.IsZero() || params.ValidUntil.IsZero() || !params.ValidFrom.Before(params.ValidUntil) {
		fields = append(fields, apperror.FieldError{Field: "validUntil", Message: "validFrom must be strictly before validUntil"})
	}
	if params.Scope == domain.ScopeService {
		if params.MaxUses != nil {
			fields = append(fields, apperror.FieldError{Field: "maxUses", Message: "SERVICE promotions cannot have maxUses (unlimited)"})
		}
		if params.MaxUsesPerCustomer != nil {
			fields = append(fields, apperror.FieldError{Field: "maxUsesPerCustomer", Message: "SERVICE promotions cannot have maxUsesPerCustomer"})
		}
	} else {
		if params.MaxUses != nil && *params.MaxUses <= 0 {
			fields = append(fields, apperror.FieldError{Field: "maxUses", Message: "maxUses must be > 0"})
		}
		if params.MaxUsesPerCustomer != nil && *params.MaxUsesPerCustomer <= 0 {
			fields = append(fields, apperror.FieldError{Field: "maxUsesPerCustomer", Message: "maxUsesPerCustomer must be > 0"})
		}
	}
	if len(fields) > 0 {
		return domain.PromotionCode{}, apperror.Validation("invalid promotion code", fields...)
	}

	if err := s.evaluator.ValidateConfig(params.Scope, params.DiscountType, params.DiscountParams, params.Constraints); err != nil {
		return domain.PromotionCode{}, err
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var created domain.PromotionCode
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		p, err := s.repo.InsertPromotionCode(txCtx, domain.PromotionCode{
			ID:                 s.ids.NewUUID(),
			Code:               code,
			Scope:              params.Scope,
			Description:        strings.TrimSpace(params.Description),
			DiscountType:       params.DiscountType,
			DiscountParams:     params.DiscountParams,
			Constraints:        params.Constraints,
			ValidFrom:          params.ValidFrom,
			ValidUntil:         params.ValidUntil,
			MaxUses:            params.MaxUses,
			MaxUsesPerCustomer: params.MaxUsesPerCustomer,
			Status:             domain.StatusActive,
			CreatedBy:          actorID,
			CreatedAt:          now,
			UpdatedAt:          now,
		})
		if err != nil {
			return err
		}
		if s.audit != nil {
			pid := p.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "promotion.created",
				ResourceType:  "promotion_code",
				ResourceID:    &pid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"code":          p.Code,
					"scope":         string(p.Scope),
					"discount_type": string(p.DiscountType),
					"max_uses":      p.MaxUses,
				},
			}); err != nil {
				return err
			}
		}
		created = p
		return nil
	})
	return created, err
}

// ListPromotions lists promotion codes with optional scope and status filters.
func (s *Service) ListPromotions(ctx context.Context, actor auth.Principal, scope, status string, limit, offset int) ([]domain.PromotionCode, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "promotion.manage"); err != nil {
			return nil, err
		}
	}
	return s.repo.ListPromotionCodes(ctx, strings.ToUpper(strings.TrimSpace(scope)), strings.ToLower(strings.TrimSpace(status)), limit, offset)
}

// GetPromotion returns a single promotion code by ID with computed remaining uses.
func (s *Service) GetPromotion(ctx context.Context, actor auth.Principal, id uuid.UUID) (domain.PromotionCode, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "promotion.manage"); err != nil {
			return domain.PromotionCode{}, err
		}
	}
	return s.repo.GetPromotionCodeByID(ctx, id)
}

// UpdatePromotionParams defines mutable fields for PUT /api/v1/promotions/{id}.
// Scope and DiscountType are immutable.
type UpdatePromotionParams struct {
	ID                 uuid.UUID
	Description        string
	DiscountParams     json.RawMessage
	Constraints        []domain.ConstraintSpec
	ValidFrom          time.Time
	ValidUntil         time.Time
	MaxUses            *int
	MaxUsesPerCustomer *int
	ExpectedVersion    int
}

// UpdatePromotion updates mutable fields of a promotion code with optimistic locking.
func (s *Service) UpdatePromotion(ctx context.Context, actor auth.Principal, params UpdatePromotionParams) (domain.PromotionCode, error) {
	if actor.UserID == uuid.Nil {
		return domain.PromotionCode{}, apperror.Unauthenticated("authentication required")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "promotion.manage"); err != nil {
			return domain.PromotionCode{}, err
		}
	}
	if params.ValidFrom.IsZero() || params.ValidUntil.IsZero() || !params.ValidFrom.Before(params.ValidUntil) {
		return domain.PromotionCode{}, apperror.Validation("invalid validity window", apperror.FieldError{
			Field:   "validUntil",
			Message: "validFrom must be strictly before validUntil",
		})
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var updated domain.PromotionCode

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetPromotionCodeByIDForUpdate(txCtx, params.ID)
		if err != nil {
			return err
		}
		if before.Scope == domain.ScopeService && (params.MaxUses != nil || params.MaxUsesPerCustomer != nil) {
			return apperror.Validation("SERVICE promotions cannot have usage limits", apperror.FieldError{
				Field:   "maxUses",
				Message: "must be null for SERVICE promotions",
			})
		}
		if params.MaxUses != nil {
			if *params.MaxUses <= 0 {
				return apperror.Validation("invalid maxUses", apperror.FieldError{Field: "maxUses", Message: "must be > 0"})
			}
			if *params.MaxUses < before.UsedCount {
				return apperror.Validation("maxUses cannot be lower than current usedCount", apperror.FieldError{
					Field:   "maxUses",
					Message: "must be >= usedCount",
				})
			}
		}
		if params.MaxUsesPerCustomer != nil && *params.MaxUsesPerCustomer <= 0 {
			return apperror.Validation("invalid maxUsesPerCustomer", apperror.FieldError{Field: "maxUsesPerCustomer", Message: "must be > 0"})
		}

		if err := s.evaluator.ValidateConfig(before.Scope, before.DiscountType, params.DiscountParams, params.Constraints); err != nil {
			return err
		}

		expectedVer := params.ExpectedVersion
		if expectedVer <= 0 {
			expectedVer = before.Version
		}

		next := before
		next.Description = strings.TrimSpace(params.Description)
		next.DiscountParams = params.DiscountParams
		next.Constraints = params.Constraints
		next.ValidFrom = params.ValidFrom
		next.ValidUntil = params.ValidUntil
		next.MaxUses = params.MaxUses
		next.MaxUsesPerCustomer = params.MaxUsesPerCustomer
		next.UpdatedAt = now

		saved, err := s.repo.UpdatePromotionCode(txCtx, next, expectedVer)
		if err != nil {
			return err
		}
		if s.audit != nil {
			pid := saved.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "promotion.updated",
				ResourceType:  "promotion_code",
				ResourceID:    &pid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData:    map[string]any{"version": before.Version, "max_uses": before.MaxUses},
				AfterData:     map[string]any{"version": saved.Version, "max_uses": saved.MaxUses},
			}); err != nil {
				return err
			}
		}
		updated = saved
		return nil
	})
	return updated, err
}

// DisablePromotion disables a promotion code so it can no longer be applied or consumed.
func (s *Service) DisablePromotion(ctx context.Context, actor auth.Principal, id uuid.UUID) (domain.PromotionCode, error) {
	if actor.UserID == uuid.Nil {
		return domain.PromotionCode{}, apperror.Unauthenticated("authentication required")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "promotion.manage"); err != nil {
			return domain.PromotionCode{}, err
		}
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var disabled domain.PromotionCode
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		saved, err := s.repo.DisablePromotionCode(txCtx, id, now)
		if err != nil {
			return err
		}
		if s.audit != nil {
			pid := saved.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "promotion.disabled",
				ResourceType:  "promotion_code",
				ResourceID:    &pid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData:     map[string]any{"status": string(saved.Status)},
			}); err != nil {
				return err
			}
		}
		disabled = saved
		return nil
	})
	return disabled, err
}
