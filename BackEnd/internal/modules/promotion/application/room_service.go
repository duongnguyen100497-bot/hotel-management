package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
)

const RoomPromotionRevalidationNotice = "Mã giảm giá chỉ được kiểm tra số lượng lần đầu khi áp dụng và sẽ được kiểm tra lại khi bạn thanh toán. Nếu mã đã hết lượt tại thời điểm thanh toán, mã sẽ không được áp dụng."

// ApplyRoomPromotionParams defines inputs for POST /api/v1/bookings/{id}/promotion or /booking-groups/{id}/promotion.
type ApplyRoomPromotionParams struct {
	BookingID      *uuid.UUID
	BookingGroupID *uuid.UUID
	Code           string
}

// ApplyRoomPromotionResult returns the updated totals and required user warning.
type ApplyRoomPromotionResult struct {
	Application           domain.PromotionApplication `json:"application"`
	Code                  string                      `json:"code"`
	OriginalSubtotal      decimal.Decimal             `json:"originalSubtotal"`
	DiscountAmount        decimal.Decimal             `json:"discountAmount"`
	SubtotalAfter         decimal.Decimal             `json:"subtotalAfter"`
	VatAfter              decimal.Decimal             `json:"vatAfter"`
	TotalAfter            decimal.Decimal             `json:"totalAfter"`
	Currency              string                      `json:"currency"`
	AllowedPaymentSources []domain.PaymentSource      `json:"allowedPaymentSources,omitempty"`
	Notice                string                      `json:"notice"`
}

// ApplyRoomPromotion performs check #1 (read-only quota check, NO slot consumption),
// records a promotion_applications row in status 'applied', and updates pending booking prices.
func (s *Service) ApplyRoomPromotion(ctx context.Context, actor auth.Principal, params ApplyRoomPromotionParams) (ApplyRoomPromotionResult, error) {
	if actor.UserID == uuid.Nil {
		return ApplyRoomPromotionResult{}, apperror.Unauthenticated("authentication required")
	}
	hasBooking := params.BookingID != nil && *params.BookingID != uuid.Nil
	hasGroup := params.BookingGroupID != nil && *params.BookingGroupID != uuid.Nil
	if hasBooking == hasGroup {
		return ApplyRoomPromotionResult{}, apperror.Validation("provide exactly one of bookingId or bookingGroupId", apperror.FieldError{
			Field:   "bookingId",
			Message: "provide exactly one of bookingId or bookingGroupId",
		})
	}
	normCode := domain.NormalizeCode(params.Code)
	if normCode == "" {
		return ApplyRoomPromotionResult{}, apperror.Validation("promotion code is required", apperror.FieldError{
			Field:   "code",
			Message: "code is required",
		})
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if !isStaff {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return ApplyRoomPromotionResult{}, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	var result ApplyRoomPromotionResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		target, err := s.bookings.GetPayableTarget(txCtx, params.BookingID, params.BookingGroupID)
		if err != nil {
			return err
		}
		if !isStaff && target.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own the target booking")
		}
		// Single child of a booking group must apply promotion at group level (1 invoice = 1 ROOM promo).
		if hasBooking && len(target.ChildBookings) == 1 && target.ChildBookings[0].BookingGroupID != nil {
			return apperror.Conflict("this booking belongs to a booking group; apply the promotion code to the booking group instead")
		}

		// Block changing promotion while an awaiting_bank_transfer intent is active.
		if s.intentChecker != nil {
			hasActive, err := s.intentChecker.HasActivePaymentIntent(txCtx, target.BookingID, target.BookingGroupID)
			if err != nil {
				return err
			}
			if hasActive {
				return apperror.Conflict("cannot apply promotion while an active bank transfer payment intent exists; cancel it first")
			}
		}

		// Ensure no live ROOM promotion is already attached.
		existing, err := s.getLiveApplication(txCtx, target.BookingID, target.BookingGroupID)
		if err != nil {
			return err
		}
		if existing != nil {
			return apperror.PromotionScopeConflict("a ROOM promotion code is already applied; remove it before applying another")
		}

		pending, err := collectPendingBookings(target, now)
		if err != nil {
			return err
		}

		// Read promotion code (NO row lock, NO slot consumption).
		promo, err := s.repo.GetPromotionCodeByCode(txCtx, normCode)
		if err != nil {
			return err
		}

		ec, bases := buildRoomEvalContext(pending, target.CustomerID, now, nil)
		quote, err := s.evaluator.Quote(promo, ec)
		if err != nil {
			return err
		}
		if len(quote.Violations) > 0 {
			return violationsToError(quote.Violations)
		}

		// Check #1: read-only quota check (does NOT reserve or decrement).
		if promo.MaxUses != nil && promo.UsedCount >= *promo.MaxUses {
			return apperror.PromotionExhausted("promotion code has reached its usage limit")
		}
		if promo.MaxUsesPerCustomer != nil {
			usedByCust, err := s.repo.CountConsumedByCustomer(txCtx, promo.ID, target.CustomerID)
			if err != nil {
				return err
			}
			if usedByCust >= *promo.MaxUsesPerCustomer {
				return apperror.PromotionCustomerLimit("you have reached the usage limit for this promotion code")
			}
		}

		// Allocate discount proportionally across pending child bookings (largest remainder) & recompute VAT.
		allocs := domain.AllocateDiscountProportionally(quote.Discount, bases)
		updates := make([]bookingapp.BookingDiscountUpdate, 0, len(pending))
		subtotalAfter := decimal.Zero
		vatAfter := decimal.Zero
		totalAfter := decimal.Zero

		for i, child := range pending {
			disc := allocs[i]
			newSub := bases[i].Sub(disc)
			if newSub.IsNegative() {
				newSub = decimal.Zero
			}
			snap, err := s.pricing.CalculateWithRate(newSub, &pricingapp.VATRate{
				ID:   child.VatRateID,
				Rate: child.VatRateSnapshot,
			}, child.Currency)
			if err != nil {
				return err
			}
			updates = append(updates, bookingapp.BookingDiscountUpdate{
				BookingID:   child.ID,
				Discount:    disc,
				NewSubtotal: snap.Subtotal,
				NewVat:      snap.VatAmount,
			})
			subtotalAfter = subtotalAfter.Add(snap.Subtotal)
			vatAfter = vatAfter.Add(snap.VatAmount)
			totalAfter = totalAfter.Add(snap.TotalAmount)
		}

		if err := s.bookings.ApplyBookingDiscounts(txCtx, updates); err != nil {
			return err
		}

		app, err := s.repo.InsertPromotionApplication(txCtx, domain.PromotionApplication{
			ID:               s.ids.NewUUID(),
			PromotionID:      promo.ID,
			CustomerID:       target.CustomerID,
			Scope:            domain.ScopeRoom,
			BookingID:        target.BookingID,
			BookingGroupID:   target.BookingGroupID,
			Status:           domain.ApplicationStatusApplied,
			OriginalSubtotal: ec.BaseAmount,
			DiscountAmount:   quote.Discount,
			RuleSnapshot:     domain.BuildRuleSnapshot(promo),
			CreatedAt:        now,
			UpdatedAt:        now,
		})
		if err != nil {
			return err
		}

		result = ApplyRoomPromotionResult{
			Application:           app,
			Code:                  promo.Code,
			OriginalSubtotal:      ec.BaseAmount,
			DiscountAmount:        quote.Discount,
			SubtotalAfter:         subtotalAfter,
			VatAfter:              vatAfter,
			TotalAfter:            totalAfter,
			Currency:              target.Currency,
			AllowedPaymentSources: domain.AllowedPaymentSources(promo),
			Notice:                RoomPromotionRevalidationNotice,
		}
		return nil
	})
	return result, err
}

// RemoveRoomPromotion releases an applied ROOM promotion and restores original booking pricing.
func (s *Service) RemoveRoomPromotion(ctx context.Context, actor auth.Principal, bookingID, bookingGroupID *uuid.UUID) error {
	if actor.UserID == uuid.Nil {
		return apperror.Unauthenticated("authentication required")
	}
	hasBooking := bookingID != nil && *bookingID != uuid.Nil
	hasGroup := bookingGroupID != nil && *bookingGroupID != uuid.Nil
	if hasBooking == hasGroup {
		return apperror.Validation("provide exactly one of bookingId or bookingGroupId")
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if !isStaff {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	return s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		target, err := s.bookings.GetPayableTarget(txCtx, bookingID, bookingGroupID)
		if err != nil {
			return err
		}
		if !isStaff && target.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own the target booking")
		}
		if s.intentChecker != nil {
			hasActive, err := s.intentChecker.HasActivePaymentIntent(txCtx, target.BookingID, target.BookingGroupID)
			if err != nil {
				return err
			}
			if hasActive {
				return apperror.Conflict("cannot remove promotion while an active bank transfer payment intent exists; cancel it first")
			}
		}

		app, err := s.getLiveApplication(txCtx, target.BookingID, target.BookingGroupID)
		if err != nil {
			return err
		}
		if app == nil {
			return apperror.PromotionNotFound("no promotion code is applied to this booking")
		}
		if app.Status != domain.ApplicationStatusApplied {
			return apperror.Conflict("cannot remove a promotion that has already been consumed")
		}

		if _, err := s.repo.MarkPromotionApplicationReleased(txCtx, app.ID, now); err != nil {
			return err
		}

		ids := make([]uuid.UUID, 0, len(target.ChildBookings))
		for _, c := range target.ChildBookings {
			if c.Status == "pending" {
				ids = append(ids, c.ID)
			}
		}
		return s.bookings.RestoreBookingPricing(txCtx, ids)
	})
}

// GetAppliedRoomPromotion returns the currently active (applied/consumed) ROOM promotion application if any.
func (s *Service) GetAppliedRoomPromotion(ctx context.Context, bookingID, bookingGroupID *uuid.UUID) (*domain.PromotionApplication, error) {
	return s.getLiveApplication(ctx, bookingID, bookingGroupID)
}

// ValidateRoomPromotionForPayment performs fail-fast validation (NO slot consumption) when creating a payment intent.
// Returns the live PromotionApplication if one is attached, or nil if no promotion is applied.
func (s *Service) ValidateRoomPromotionForPayment(
	ctx context.Context,
	target bookingapp.PayableTarget,
	paymentSources []domain.PaymentSource,
	now time.Time,
) (*domain.PromotionApplication, error) {
	app, err := s.getLiveApplication(ctx, target.BookingID, target.BookingGroupID)
	if err != nil || app == nil {
		return nil, err
	}
	if app.Status != domain.ApplicationStatusApplied {
		return app, nil
	}

	promo, err := s.repo.GetPromotionCodeByID(ctx, app.PromotionID)
	if err != nil {
		return nil, err
	}

	pending, err := collectPendingBookings(target, now)
	if err != nil {
		return nil, err
	}
	ec, _ := buildRoomEvalContext(pending, target.CustomerID, now, paymentSources)
	quote, err := s.evaluator.Quote(promo, ec)
	if err != nil {
		return nil, err
	}
	if len(quote.Violations) > 0 {
		return nil, violationsToError(quote.Violations)
	}
	if !quote.Discount.Equal(app.DiscountAmount) {
		return nil, apperror.PromotionInvalidForContext("promotion configuration changed since it was applied; please remove and re-apply the code")
	}
	if promo.MaxUses != nil && promo.UsedCount >= *promo.MaxUses {
		return nil, apperror.PromotionExhausted("promotion code has reached its usage limit")
	}
	if promo.MaxUsesPerCustomer != nil {
		usedByCust, err := s.repo.CountConsumedByCustomer(ctx, promo.ID, target.CustomerID)
		if err != nil {
			return nil, err
		}
		if usedByCust >= *promo.MaxUsesPerCustomer {
			return nil, apperror.PromotionCustomerLimit("you have reached the usage limit for this promotion code")
		}
	}
	return app, nil
}

// ConsumeRoomPromotionLocked MUST be called as the FINAL step inside the settlement transaction
// (wallet-only payment, SePay webhook match, or confirm-free) to keep the hot promotion row lock shortest.
// It re-evaluates all constraints, atomically increments used_count via ConsumePromotionSlot, enforces
// max_uses_per_customer, and marks the application consumed.
func (s *Service) ConsumeRoomPromotionLocked(
	ctx context.Context,
	target bookingapp.PayableTarget,
	paymentSources []domain.PaymentSource,
	now time.Time,
) (*domain.PromotionApplication, error) {
	app, err := s.getLiveApplication(ctx, target.BookingID, target.BookingGroupID)
	if err != nil || app == nil {
		return nil, err
	}
	if app.Status == domain.ApplicationStatusConsumed {
		return app, nil
	}

	promo, err := s.repo.GetPromotionCodeByID(ctx, app.PromotionID)
	if err != nil {
		return nil, err
	}

	pending, err := collectPendingBookings(target, now)
	if err != nil {
		return nil, err
	}
	ec, _ := buildRoomEvalContext(pending, target.CustomerID, now, paymentSources)
	quote, err := s.evaluator.Quote(promo, ec)
	if err != nil {
		return nil, err
	}
	if len(quote.Violations) > 0 {
		return nil, violationsToError(quote.Violations)
	}
	if !quote.Discount.Equal(app.DiscountAmount) {
		return nil, apperror.PromotionInvalidForContext("promotion configuration changed since it was applied")
	}

	// Atomic single-statement check + increment on promotion_codes.
	_, consumed, err := s.repo.ConsumePromotionSlot(ctx, promo.ID, now)
	if err != nil {
		return nil, err
	}
	if !consumed {
		return nil, apperror.PromotionExhausted("promotion code has reached its usage limit or expired")
	}

	// Enforce per-customer limit while holding the promotion_codes row lock.
	if promo.MaxUsesPerCustomer != nil {
		usedByCust, err := s.repo.CountConsumedByCustomer(ctx, promo.ID, target.CustomerID)
		if err != nil {
			return nil, err
		}
		if usedByCust >= *promo.MaxUsesPerCustomer {
			return nil, apperror.PromotionCustomerLimit("customer has reached the usage limit for this promotion code")
		}
	}

	ok, err := s.repo.MarkPromotionApplicationConsumed(ctx, app.ID, now)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperror.Conflict("promotion application is no longer in applied state")
	}
	app.Status = domain.ApplicationStatusConsumed
	t := now
	app.ConsumedAt = &t
	return app, nil
}

// ReleaseRoomPromotionLocked marks an applied ROOM promotion as released inside an existing transaction
// (used by SePay webhook failure branch where the booking is cancelled immediately).
func (s *Service) ReleaseRoomPromotionLocked(ctx context.Context, bookingID, bookingGroupID *uuid.UUID, now time.Time) error {
	app, err := s.getLiveApplication(ctx, bookingID, bookingGroupID)
	if err != nil || app == nil {
		return err
	}
	if app.Status != domain.ApplicationStatusApplied {
		return nil
	}
	_, err = s.repo.MarkPromotionApplicationReleased(ctx, app.ID, now)
	return err
}

// ReleaseAndRestoreRoomPromotion releases an applied ROOM promotion and restores original booking pricing
// in a fresh transaction (used after a wallet payment or confirm-free transaction rolls back due to exhaustion).
func (s *Service) ReleaseAndRestoreRoomPromotion(ctx context.Context, bookingID, bookingGroupID *uuid.UUID) error {
	now := s.clk.Now()
	return s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		app, err := s.getLiveApplication(txCtx, bookingID, bookingGroupID)
		if err != nil || app == nil || app.Status != domain.ApplicationStatusApplied {
			return err
		}
		if _, err := s.repo.MarkPromotionApplicationReleased(txCtx, app.ID, now); err != nil {
			return err
		}
		target, err := s.bookings.GetPayableTarget(txCtx, bookingID, bookingGroupID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(target.ChildBookings))
		for _, c := range target.ChildBookings {
			if c.Status == "pending" {
				ids = append(ids, c.ID)
			}
		}
		return s.bookings.RestoreBookingPricing(txCtx, ids)
	})
}

// ConfirmFreeBooking confirms a pending booking (or booking group) whose total after promotion discount is 0 VND.
// Keeps payment_intents.total_amount > 0 untouched.
func (s *Service) ConfirmFreeBooking(ctx context.Context, actor auth.Principal, bookingID, bookingGroupID *uuid.UUID) ([]bookingapp.Booking, error) {
	if actor.UserID == uuid.Nil {
		return nil, apperror.Unauthenticated("authentication required")
	}
	hasBooking := bookingID != nil && *bookingID != uuid.Nil
	hasGroup := bookingGroupID != nil && *bookingGroupID != uuid.Nil
	if hasBooking == hasGroup {
		return nil, apperror.Validation("provide exactly one of bookingId or bookingGroupId")
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if !isStaff {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return nil, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var confirmed []bookingapp.Booking

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		target, err := s.bookings.GetPayableTarget(txCtx, bookingID, bookingGroupID)
		if err != nil {
			return err
		}
		if !isStaff && target.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own the target booking")
		}
		pending, err := collectPendingBookings(target, now)
		if err != nil {
			return err
		}
		total := decimal.Zero
		bookingIDs := make([]uuid.UUID, 0, len(pending))
		for _, c := range pending {
			total = total.Add(c.TotalAmount)
			bookingIDs = append(bookingIDs, c.ID)
		}
		if !total.IsZero() {
			return apperror.Conflict("confirm-free is only allowed when total payable amount is 0")
		}

		if _, err := s.ConsumeRoomPromotionLocked(txCtx, target, nil, now); err != nil {
			return err
		}

		res, err := s.bookings.ConfirmPaidBookings(txCtx, bookingIDs, &actorID, "confirmed_free_with_promotion")
		if err != nil {
			return err
		}
		confirmed = res
		return nil
	})
	if err != nil {
		if IsPromotionRollbackError(err) {
			_ = s.ReleaseAndRestoreRoomPromotion(ctx, bookingID, bookingGroupID)
		}
		return nil, err
	}
	return confirmed, nil
}

// IsPromotionRollbackError reports whether an error should trigger releasing the applied promo and restoring price.
func IsPromotionRollbackError(err error) bool {
	var appErr *apperror.Error
	if !errors.As(err, &appErr) {
		return false
	}
	switch appErr.Code {
	case apperror.CodePromotionExhausted,
		apperror.CodePromotionExpired,
		apperror.CodePromotionCustomerLimit:
		return true
	default:
		return false
	}
}

func (s *Service) getLiveApplication(ctx context.Context, bookingID, bookingGroupID *uuid.UUID) (*domain.PromotionApplication, error) {
	if bookingID != nil && *bookingID != uuid.Nil {
		return s.repo.GetLiveApplicationByBooking(ctx, *bookingID)
	}
	if bookingGroupID != nil && *bookingGroupID != uuid.Nil {
		return s.repo.GetLiveApplicationByGroup(ctx, *bookingGroupID)
	}
	return nil, nil
}

func collectPendingBookings(target bookingapp.PayableTarget, now time.Time) ([]bookingapp.Booking, error) {
	pending := make([]bookingapp.Booking, 0, len(target.ChildBookings))
	for _, c := range target.ChildBookings {
		if c.Status != "pending" {
			if target.BookingID != nil {
				return nil, apperror.Conflict(fmt.Sprintf("booking %s is not pending (status: %s)", c.ReferenceCode, c.Status))
			}
			continue
		}
		if c.ExpiresAt != nil && !c.ExpiresAt.After(now) {
			return nil, apperror.Conflict(fmt.Sprintf("booking %s hold has expired", c.ReferenceCode))
		}
		pending = append(pending, c)
	}
	if len(pending) == 0 {
		return nil, apperror.Conflict("no pending bookings found for target")
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].ID.String() < pending[j].ID.String()
	})
	return pending, nil
}

func buildRoomEvalContext(pending []bookingapp.Booking, customerID uuid.UUID, now time.Time, paymentSources []domain.PaymentSource) (domain.EvalContext, []decimal.Decimal) {
	bases := make([]decimal.Decimal, len(pending))
	totalBase := decimal.Zero
	roomTypeIDs := make([]uuid.UUID, 0, len(pending))
	var minCheckIn, maxCheckOut time.Time

	for i, c := range pending {
		orig := c.SubtotalAmount
		if c.OriginalSubtotalAmount != nil {
			orig = *c.OriginalSubtotalAmount
		}
		bases[i] = orig
		totalBase = totalBase.Add(orig)
		roomTypeIDs = append(roomTypeIDs, c.RoomTypeID)
		if i == 0 || c.CheckInTime.Before(minCheckIn) {
			minCheckIn = c.CheckInTime
		}
		if i == 0 || c.CheckOutTime.After(maxCheckOut) {
			maxCheckOut = c.CheckOutTime
		}
	}

	return domain.EvalContext{
		Scope:          domain.ScopeRoom,
		Now:            now,
		CustomerID:     customerID,
		BaseAmount:     totalBase,
		CheckIn:        minCheckIn,
		CheckOut:       maxCheckOut,
		RoomTypeIDs:    roomTypeIDs,
		PaymentSources: paymentSources,
	}, bases
}

func violationsToError(violations []domain.Violation) error {
	if len(violations) == 0 {
		return nil
	}
	for _, v := range violations {
		if v.Code == apperror.CodePromotionPaymentSourceNotAllowed {
			return apperror.PromotionPaymentSourceNotAllowed(v.Message, violations...)
		}
	}
	allExpired := true
	for _, v := range violations {
		if v.Code != apperror.CodePromotionExpired {
			allExpired = false
			break
		}
	}
	if allExpired {
		return apperror.PromotionExpired(violations[0].Message)
	}
	return apperror.PromotionInvalidForContext(violations[0].Message, violations...)
}
