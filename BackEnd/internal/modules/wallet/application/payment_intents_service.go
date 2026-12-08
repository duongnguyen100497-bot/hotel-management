package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

const (
	defaultPaymentIntentTTL = 15 * time.Minute
	bankRefAlphabet         = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

// CreatePaymentIntentParams defines inputs for POST /api/v1/payment-intents.
type CreatePaymentIntentParams struct {
	BookingID      *uuid.UUID
	BookingGroupID *uuid.UUID
	WalletAmount   decimal.Decimal
	IdempotencyKey string
}

// PaymentIntentResult wraps the payment intent, any created allocations, and replay flag.
type PaymentIntentResult struct {
	Intent      domain.PaymentIntent       `json:"intent"`
	Allocations []domain.PaymentAllocation `json:"allocations,omitempty"`
	Replayed    bool                       `json:"replayed"`
}

// CreatePaymentIntent initiates a 100% payment for a single booking or booking group via
// wallet-only, bank-only (SePay), or split (wallet hold + SePay).
func (s *Service) CreatePaymentIntent(ctx context.Context, actor auth.Principal, params CreatePaymentIntentParams) (PaymentIntentResult, error) {
	if actor.UserID == uuid.Nil {
		return PaymentIntentResult{}, apperror.Unauthenticated("authentication required")
	}

	hasBooking := params.BookingID != nil && *params.BookingID != uuid.Nil
	hasGroup := params.BookingGroupID != nil && *params.BookingGroupID != uuid.Nil
	rawKey := strings.TrimSpace(params.IdempotencyKey)

	var fields []apperror.FieldError
	if hasBooking == hasGroup {
		fields = append(fields, apperror.FieldError{
			Field:   "bookingId",
			Message: "provide exactly one of bookingId or bookingGroupId",
		})
	}
	if params.WalletAmount.IsNegative() {
		fields = append(fields, apperror.FieldError{
			Field:   "walletAmount",
			Message: "walletAmount must be >= 0",
		})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{
			Field:   "Idempotency-Key",
			Message: "Idempotency-Key header is required",
		})
	}
	if len(fields) > 0 {
		return PaymentIntentResult{}, apperror.Validation("invalid payment intent request", fields...)
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "payment.record"); err != nil {
				return PaymentIntentResult{}, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return PaymentIntentResult{}, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var result PaymentIntentResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		target, err := s.bookings.GetPayableTarget(txCtx, params.BookingID, params.BookingGroupID)
		if err != nil {
			return err
		}
		if !isStaff && target.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own the target booking")
		}

		// Idempotency replay check scoped to (customer_id, idempotency_key).
		if existing, err := s.repo.GetPaymentIntentByCustomerIdempotencyKey(txCtx, target.CustomerID, rawKey); err != nil {
			return err
		} else if existing != nil {
			s.attachPaymentIntentBankInfo(existing)
			allocs, err := s.repo.ListPaymentAllocationsByIntentID(txCtx, existing.ID)
			if err != nil {
				return err
			}
			result = PaymentIntentResult{Intent: *existing, Allocations: allocs, Replayed: true}
			return nil
		}

		// Collect pending child bookings and compute authoritative totalAmount.
		pendingChildren := make([]bookingapp.Booking, 0, len(target.ChildBookings))
		totalAmount := decimal.Zero
		var earliestExpiry *time.Time

		for _, child := range target.ChildBookings {
			if child.Status != "pending" {
				if hasBooking {
					return apperror.Conflict(fmt.Sprintf("booking %s is not payable in status %s", child.ReferenceCode, child.Status))
				}
				continue
			}
			if child.ExpiresAt != nil && !child.ExpiresAt.After(now) {
				return apperror.Conflict(fmt.Sprintf("booking %s hold has expired", child.ReferenceCode))
			}
			pendingChildren = append(pendingChildren, child)
			totalAmount = totalAmount.Add(child.TotalAmount)
			if child.ExpiresAt != nil && (earliestExpiry == nil || child.ExpiresAt.Before(*earliestExpiry)) {
				t := *child.ExpiresAt
				earliestExpiry = &t
			}
		}

		if len(pendingChildren) == 0 {
			return apperror.Conflict("no pending payable bookings found for target")
		}
		if totalAmount.IsZero() {
			return apperror.PaymentNotRequired("total payable amount is 0; use confirm-free endpoint instead")
		}
		if params.WalletAmount.GreaterThan(totalAmount) {
			return apperror.Validation("walletAmount exceeds total payable amount", apperror.FieldError{
				Field:   "walletAmount",
				Message: fmt.Sprintf("must be <= %s", totalAmount.String()),
			})
		}

		bankAmount := totalAmount.Sub(params.WalletAmount)
		paymentSources := buildPaymentSources(params.WalletAmount, bankAmount)

		var promoAppID *uuid.UUID
		if s.promotions != nil {
			app, err := s.promotions.ValidateRoomPromotionForPayment(txCtx, target, paymentSources, now)
			if err != nil {
				return err
			}
			if app != nil {
				idCopy := app.ID
				promoAppID = &idCopy
			}
		}

		expiresAt := now.Add(defaultPaymentIntentTTL)
		if earliestExpiry != nil && earliestExpiry.Before(expiresAt) {
			expiresAt = *earliestExpiry
		}

		intentID := s.ids.NewUUID()

		// Mode 1: Wallet-only (bankAmount == 0) — immediate settlement and booking confirmation.
		if bankAmount.IsZero() {
			if _, err := s.EnsureWallet(txCtx, target.CustomerID); err != nil {
				return err
			}
			w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, target.CustomerID)
			if err != nil {
				return err
			}
			if w.AvailableBalance.LessThan(totalAmount) {
				return apperror.InsufficientWalletBalance("insufficient available wallet balance")
			}

			intent, err := s.repo.InsertPaymentIntent(txCtx, domain.PaymentIntent{
				ID:                     intentID,
				CustomerID:             target.CustomerID,
				BookingID:              target.BookingID,
				BookingGroupID:         target.BookingGroupID,
				TotalAmount:            totalAmount,
				WalletAmount:           totalAmount,
				BankAmount:             decimal.Zero,
				Currency:               target.Currency,
				Status:                 domain.PaymentIntentStatusPaid,
				PromotionApplicationID: promoAppID,
				ExpiresAt:              expiresAt,
				IdempotencyKey:         rawKey,
				CreatedAt:              now,
			})
			if err != nil {
				return err
			}

			newAvail := w.AvailableBalance.Sub(totalAmount)
			updatedWallet, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, w.HeldBalance, now)
			if err != nil {
				return err
			}

			ledgerEntry, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
				ID:             s.ids.NewUUID(),
				WalletID:       w.ID,
				EntryType:      domain.LedgerEntryPaymentCaptured,
				Amount:         totalAmount,
				AvailableAfter: updatedWallet.AvailableBalance,
				HeldAfter:      updatedWallet.HeldBalance,
				ReferenceType:  "payment_intent",
				ReferenceID:    &intentID,
				IdempotencyKey: "pi_capture:" + intentID.String(),
				Note:           "wallet-only booking payment",
				CreatedBy:      &actorID,
				CreatedAt:      now,
			})
			if err != nil {
				return err
			}

			allocs := make([]domain.PaymentAllocation, 0, len(pendingChildren))
			bookingIDs := make([]uuid.UUID, 0, len(pendingChildren))
			ledgerID := ledgerEntry.ID
			for _, child := range pendingChildren {
				alloc, err := s.repo.InsertPaymentAllocation(txCtx, domain.PaymentAllocation{
					ID:                  s.ids.NewUUID(),
					PaymentIntentID:     intentID,
					BookingID:           child.ID,
					WalletLedgerEntryID: &ledgerID,
					Amount:              child.TotalAmount,
					Source:              domain.AllocationSourceWallet,
					SettledAt:           now,
				})
				if err != nil {
					return err
				}
				allocs = append(allocs, alloc)
				bookingIDs = append(bookingIDs, child.ID)
			}

			if _, err := s.bookings.ConfirmPaidBookings(txCtx, bookingIDs, &actorID, "paid_via_wallet"); err != nil {
				return err
			}

			// Consume promotion slot LAST to keep the hot promotion_codes row lock shortest.
			// On exhaustion / customer limit / expiry, returning error rolls back the entire TX
			// (wallet is untouched, booking stays pending) and post-TX releases the promo & restores price.
			if s.promotions != nil && promoAppID != nil {
				if _, err := s.promotions.ConsumeRoomPromotionLocked(txCtx, target, paymentSources, now); err != nil {
					return err
				}
			}

			if s.audit != nil {
				iid := intent.ID
				if err := s.audit.Record(txCtx, auditapp.AuditEntry{
					ActorUserID:   &actorID,
					Action:        "payment_intent.paid_wallet_only",
					ResourceType:  "payment_intent",
					ResourceID:    &iid,
					RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
					CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
					AfterData: map[string]any{
						"status":        string(intent.Status),
						"total_amount":  intent.TotalAmount.String(),
						"wallet_amount": intent.WalletAmount.String(),
						"allocations":   len(allocs),
					},
				}); err != nil {
					return err
				}
			}

			result = PaymentIntentResult{Intent: intent, Allocations: allocs, Replayed: false}
			return nil
		}

		// Modes 2 & 3: Bank-only or Split (bankAmount > 0).
		bankRef, err := generateBankReference()
		if err != nil {
			return fmt.Errorf("generate bank reference: %w", err)
		}

		intent, err := s.repo.InsertPaymentIntent(txCtx, domain.PaymentIntent{
			ID:                     intentID,
			CustomerID:             target.CustomerID,
			BookingID:              target.BookingID,
			BookingGroupID:         target.BookingGroupID,
			TotalAmount:            totalAmount,
			WalletAmount:           params.WalletAmount,
			BankAmount:             bankAmount,
			Currency:               target.Currency,
			BankReference:          bankRef,
			Status:                 domain.PaymentIntentStatusAwaitingBankTransfer,
			PromotionApplicationID: promoAppID,
			ExpiresAt:              expiresAt,
			IdempotencyKey:         rawKey,
			CreatedAt:              now,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apperror.Conflict("an active payment intent already exists for this booking; cancel it before creating a new one")
			}
			return err
		}
		s.attachPaymentIntentBankInfo(&intent)

		// Mode 3: Split payment — reserve walletAmount into held_balance.
		if params.WalletAmount.GreaterThan(decimal.Zero) {
			if _, err := s.EnsureWallet(txCtx, target.CustomerID); err != nil {
				return err
			}
			w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, target.CustomerID)
			if err != nil {
				return err
			}
			if w.AvailableBalance.LessThan(params.WalletAmount) {
				return apperror.InsufficientWalletBalance("insufficient available wallet balance for split payment")
			}

			newAvail := w.AvailableBalance.Sub(params.WalletAmount)
			newHeld := w.HeldBalance.Add(params.WalletAmount)
			updatedWallet, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, newHeld, now)
			if err != nil {
				return err
			}

			if _, err := s.repo.InsertWalletHold(txCtx, domain.WalletHold{
				ID:              s.ids.NewUUID(),
				WalletID:        w.ID,
				PaymentIntentID: intent.ID,
				Amount:          params.WalletAmount,
				Status:          domain.WalletHoldStatusActive,
				ExpiresAt:       expiresAt,
				CreatedAt:       now,
			}); err != nil {
				return err
			}

			if _, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
				ID:             s.ids.NewUUID(),
				WalletID:       w.ID,
				EntryType:      domain.LedgerEntryHoldReserved,
				Amount:         params.WalletAmount,
				AvailableAfter: updatedWallet.AvailableBalance,
				HeldAfter:      updatedWallet.HeldBalance,
				ReferenceType:  "payment_intent",
				ReferenceID:    &intentID,
				IdempotencyKey: "pi_hold:" + intentID.String(),
				Note:           "wallet hold reserved for split payment intent",
				CreatedBy:      &actorID,
				CreatedAt:      now,
			}); err != nil {
				return err
			}
		}

		if s.audit != nil {
			iid := intent.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "payment_intent.created",
				ResourceType:  "payment_intent",
				ResourceID:    &iid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"status":         string(intent.Status),
					"total_amount":   intent.TotalAmount.String(),
					"wallet_amount":  intent.WalletAmount.String(),
					"bank_amount":    intent.BankAmount.String(),
					"bank_reference": intent.BankReference,
				},
			}); err != nil {
				return err
			}
		}

		result = PaymentIntentResult{Intent: intent, Replayed: false}
		return nil
	})
	if err != nil && s.promotions != nil && promotionapp.IsPromotionRollbackError(err) {
		// Wallet payment rolled back due to promotion exhaustion/expiry/customer limit:
		// release the applied promotion and restore booking to original price so user can re-attempt.
		_ = s.promotions.ReleaseAndRestoreRoomPromotion(ctx, params.BookingID, params.BookingGroupID)
	}
	return result, err
}

// SetPromotionService wires the promotion module for ROOM promotion validation and consumption.
func (s *Service) SetPromotionService(p PromotionPaymentPort) {
	s.promotions = p
}

// HasActivePaymentIntent implements promotionapp.ActiveIntentChecker.
func (s *Service) HasActivePaymentIntent(ctx context.Context, bookingID, bookingGroupID *uuid.UUID) (bool, error) {
	lookupBookingID := uuid.Nil
	if bookingID != nil {
		lookupBookingID = *bookingID
	}
	intents, err := s.repo.FindActivePaymentIntentsByBookingOrGroupForUpdate(ctx, lookupBookingID, bookingGroupID)
	if err != nil {
		return false, err
	}
	now := s.clk.Now()
	for _, intent := range intents {
		if intent.ExpiresAt.After(now) {
			return true, nil
		}
	}
	return false, nil
}

// GetPaymentIntent returns a payment intent by ID (including failed + failureCode for FE polling).
func (s *Service) GetPaymentIntent(ctx context.Context, actor auth.Principal, intentID uuid.UUID) (domain.PaymentIntent, error) {
	if actor.UserID == uuid.Nil {
		return domain.PaymentIntent{}, apperror.Unauthenticated("authentication required")
	}
	if intentID == uuid.Nil {
		return domain.PaymentIntent{}, apperror.Validation("invalid payment intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		})
	}
	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "payment.read"); err != nil {
				return domain.PaymentIntent{}, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return domain.PaymentIntent{}, err
		}
		actorCustomerID = cust.ID
	}

	var intent domain.PaymentIntent
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		found, err := s.repo.GetPaymentIntentByIDForUpdate(txCtx, intentID)
		if err != nil {
			return err
		}
		if !isStaff && found.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own this payment intent")
		}
		s.attachPaymentIntentBankInfo(&found)
		intent = found
		return nil
	})
	return intent, err
}

func (s *Service) attachPaymentIntentBankInfo(intent *domain.PaymentIntent) {
	if intent == nil || !intent.BankAmount.GreaterThan(decimal.Zero) {
		return
	}
	intent.ReceivingAccount = s.sepay.ReceivingAccount
	intent.BankCode = s.sepay.BankCode
	intent.AccountName = s.sepay.AccountName
}

func buildPaymentSources(walletAmount, bankAmount decimal.Decimal) []promotionapp.PaymentSource {
	sources := make([]promotionapp.PaymentSource, 0, 2)
	if walletAmount.GreaterThan(decimal.Zero) {
		sources = append(sources, promotionapp.PaymentSourceWallet)
	}
	if bankAmount.GreaterThan(decimal.Zero) {
		sources = append(sources, promotionapp.PaymentSourceSepay)
	}
	return sources
}

// GetActivePaymentIntent returns the current awaiting_bank_transfer payment intent for a booking or booking group,
// or nil if none is active. Overdue intents are expired on the fly so callers can immediately create a new one.
func (s *Service) GetActivePaymentIntent(ctx context.Context, actor auth.Principal, bookingID, bookingGroupID *uuid.UUID) (*domain.PaymentIntent, error) {
	if actor.UserID == uuid.Nil {
		return nil, apperror.Unauthenticated("authentication required")
	}

	hasBooking := bookingID != nil && *bookingID != uuid.Nil
	hasGroup := bookingGroupID != nil && *bookingGroupID != uuid.Nil
	if hasBooking == hasGroup {
		return nil, apperror.Validation("invalid payment intent query", apperror.FieldError{
			Field:   "bookingId",
			Message: "provide exactly one of bookingId or bookingGroupId",
		})
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "payment.record"); err != nil {
				return nil, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return nil, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	var active *domain.PaymentIntent

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		target, err := s.bookings.GetPayableTarget(txCtx, bookingID, bookingGroupID)
		if err != nil {
			return err
		}
		if !isStaff && target.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own the target booking")
		}

		lookupBookingID := uuid.Nil
		if target.BookingID != nil {
			lookupBookingID = *target.BookingID
		}
		intents, err := s.repo.FindActivePaymentIntentsByBookingOrGroupForUpdate(txCtx, lookupBookingID, target.BookingGroupID)
		if err != nil {
			return err
		}
		for _, intent := range intents {
			if !intent.ExpiresAt.After(now) {
				if _, err := s.cancelOrExpireIntentLocked(txCtx, intent, domain.PaymentIntentStatusExpired, domain.WalletHoldStatusExpired, nil, "payment intent expired", now); err != nil {
					return err
				}
				continue
			}
			s.attachPaymentIntentBankInfo(&intent)
			found := intent
			active = &found
			break
		}
		return nil
	})
	return active, err
}

// CancelPaymentIntent cancels an awaiting_bank_transfer intent and releases any active wallet hold.
func (s *Service) CancelPaymentIntent(ctx context.Context, actor auth.Principal, intentID uuid.UUID) (domain.PaymentIntent, error) {
	if actor.UserID == uuid.Nil {
		return domain.PaymentIntent{}, apperror.Unauthenticated("authentication required")
	}
	if intentID == uuid.Nil {
		return domain.PaymentIntent{}, apperror.Validation("invalid payment intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		})
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "payment.record"); err != nil {
				return domain.PaymentIntent{}, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return domain.PaymentIntent{}, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var cancelled domain.PaymentIntent

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		intent, err := s.repo.GetPaymentIntentByIDForUpdate(txCtx, intentID)
		if err != nil {
			return err
		}
		if !isStaff && intent.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own this payment intent")
		}
		if intent.Status != domain.PaymentIntentStatusAwaitingBankTransfer {
			return apperror.Conflict(fmt.Sprintf("payment intent cannot be cancelled from status %s", intent.Status))
		}

		updated, err := s.cancelOrExpireIntentLocked(txCtx, intent, domain.PaymentIntentStatusCancelled, domain.WalletHoldStatusReleased, &actorID, "payment intent cancelled", now)
		if err != nil {
			return err
		}

		if s.audit != nil {
			iid := updated.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "payment_intent.cancelled",
				ResourceType:  "payment_intent",
				ResourceID:    &iid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData:    map[string]any{"status": string(intent.Status)},
				AfterData:     map[string]any{"status": string(updated.Status)},
			}); err != nil {
				return err
			}
		}

		cancelled = updated
		return nil
	})
	return cancelled, err
}

// ScanAndExpireIntentsOnce claims expired awaiting_bank_transfer intents and releases their wallet holds.
func (s *Service) ScanAndExpireIntentsOnce(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	now := s.clk.Now()
	expiredCount := 0

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		intents, err := s.repo.ClaimExpiredPaymentIntents(txCtx, now, limit)
		if err != nil {
			return err
		}
		for _, intent := range intents {
			if _, err := s.cancelOrExpireIntentLocked(txCtx, intent, domain.PaymentIntentStatusExpired, domain.WalletHoldStatusExpired, nil, "payment intent expired", now); err != nil {
				return err
			}
			expiredCount++
		}
		return nil
	})
	return expiredCount, err
}

// RunIntentExpiryWorker periodically expires overdue payment intents and releases held wallet funds.
func (s *Service) RunIntentExpiryWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.ScanAndExpireIntentsOnce(ctx, 50); err != nil {
				s.logger.Warn("payment intent expiry scan failed", slog.Any("error", err))
			} else if n > 0 {
				s.logger.Info("expired overdue payment intents", slog.Int("count", n))
			}
			if n, err := s.ScanAndExpireTopupIntentsOnce(ctx, 50); err != nil {
				s.logger.Warn("top-up intent expiry scan failed", slog.Any("error", err))
			} else if n > 0 {
				s.logger.Info("expired overdue wallet top-up intents", slog.Int("count", n))
			}
		}
	}
}

// OnBookingExpired implements bookingapp.BookingLifecycleHook inside the booking expiry transaction.
// It cancels any awaiting_bank_transfer intent targeting the booking or its group and releases held wallet funds.
func (s *Service) OnBookingExpired(ctx context.Context, bookingID uuid.UUID, bookingGroupID *uuid.UUID) error {
	return s.cancelActiveIntentsForBookingLocked(ctx, bookingID, bookingGroupID, "booking expired")
}

// OnBookingCancelled implements bookingapp.BookingLifecycleHook inside the booking cancellation transaction.
// It cancels any awaiting_bank_transfer intent targeting the booking or its group, releases held wallet funds,
// and automatically refunds 100% of the booking's settled amount to the customer's wallet when isFreeCancelEligible == true.
func (s *Service) OnBookingCancelled(ctx context.Context, bookingID uuid.UUID, bookingGroupID *uuid.UUID, customerID uuid.UUID, isFreeCancelEligible bool) error {
	if err := s.cancelActiveIntentsForBookingLocked(ctx, bookingID, bookingGroupID, "booking cancelled"); err != nil {
		return err
	}
	if isFreeCancelEligible {
		return s.autoRefundFreeCancellationLocked(ctx, bookingID, customerID)
	}
	return nil
}

func (s *Service) cancelActiveIntentsForBookingLocked(ctx context.Context, bookingID uuid.UUID, bookingGroupID *uuid.UUID, note string) error {
	intents, err := s.repo.FindActivePaymentIntentsByBookingOrGroupForUpdate(ctx, bookingID, bookingGroupID)
	if err != nil {
		return err
	}
	now := s.clk.Now()
	for _, intent := range intents {
		if _, err := s.cancelOrExpireIntentLocked(ctx, intent, domain.PaymentIntentStatusCancelled, domain.WalletHoldStatusReleased, nil, note, now); err != nil {
			return err
		}
	}
	return nil
}

// cancelOrExpireIntentLocked updates the payment intent status and releases its active wallet hold (if any).
func (s *Service) cancelOrExpireIntentLocked(
	ctx context.Context,
	intent domain.PaymentIntent,
	newIntentStatus domain.PaymentIntentStatus,
	newHoldStatus domain.WalletHoldStatus,
	actorID *uuid.UUID,
	note string,
	now time.Time,
) (domain.PaymentIntent, error) {
	updated, err := s.repo.UpdatePaymentIntentStatus(ctx, intent.ID, newIntentStatus, now)
	if err != nil {
		return domain.PaymentIntent{}, err
	}

	hold, err := s.repo.GetWalletHoldByIntentIDForUpdate(ctx, intent.ID)
	if err != nil {
		return domain.PaymentIntent{}, err
	}
	if hold != nil && hold.Status == domain.WalletHoldStatusActive {
		w, err := s.repo.GetWalletByIDForUpdate(ctx, hold.WalletID)
		if err != nil {
			return domain.PaymentIntent{}, err
		}
		newHeld := w.HeldBalance.Sub(hold.Amount)
		newAvail := w.AvailableBalance.Add(hold.Amount)
		updatedWallet, err := s.repo.UpdateWalletBalances(ctx, w.ID, newAvail, newHeld, now)
		if err != nil {
			return domain.PaymentIntent{}, err
		}
		if _, err := s.repo.UpdateWalletHoldStatus(ctx, hold.ID, newHoldStatus, now); err != nil {
			return domain.PaymentIntent{}, err
		}
		iid := intent.ID
		if _, err := s.repo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntryHoldReleased,
			Amount:         hold.Amount,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "payment_intent",
			ReferenceID:    &iid,
			IdempotencyKey: "pi_release:" + intent.ID.String(),
			Note:           note,
			CreatedBy:      actorID,
			CreatedAt:      now,
		}); err != nil {
			return domain.PaymentIntent{}, err
		}
	}

	return updated, nil
}

func generateBankReference() (string, error) {
	const length = 10
	max := big.NewInt(int64(len(bankRefAlphabet)))
	var b strings.Builder
	b.Grow(3 + length)
	b.WriteString("HMS")
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(bankRefAlphabet[n.Int64()])
	}
	return b.String(), nil
}
