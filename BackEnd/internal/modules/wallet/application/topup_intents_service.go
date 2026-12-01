package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

const defaultTopupIntentTTL = 15 * time.Minute

// CreateTopupIntentParams defines inputs for POST /api/v1/wallet/topup-intents.
type CreateTopupIntentParams struct {
	WalletAmount   decimal.Decimal
	IdempotencyKey string
}

// TopupIntentResult wraps the created or replayed wallet top-up intent.
type TopupIntentResult struct {
	Intent   domain.WalletTopupIntent `json:"intent"`
	Replayed bool                     `json:"replayed"`
}

func (s *Service) hydrateTopupBankInfo(intent *domain.WalletTopupIntent) {
	if intent == nil {
		return
	}
	intent.ReceivingAccount = s.sepay.ReceivingAccount
	intent.BankCode = s.sepay.BankCode
	intent.AccountName = s.sepay.AccountName
}

func generateTopupBankReference() (string, error) {
	const refLen = 10
	buf := make([]byte, refLen)
	max := big.NewInt(int64(len(bankRefAlphabet)))
	for i := range buf {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = bankRefAlphabet[n.Int64()]
	}
	return "DEP" + string(buf), nil
}

// CreateTopupIntent creates a SePay wallet top-up intent for the authenticated customer,
// snapshotting the admin-configured depositMultiplier at creation time.
func (s *Service) CreateTopupIntent(ctx context.Context, actor auth.Principal, params CreateTopupIntentParams) (TopupIntentResult, error) {
	if actor.UserID == uuid.Nil {
		return TopupIntentResult{}, apperror.Unauthenticated("authentication required")
	}
	if actor.Kind != "customer" {
		return TopupIntentResult{}, apperror.Forbidden("only customers can create self-service wallet top-up intents")
	}

	rawKey := strings.TrimSpace(params.IdempotencyKey)
	var fields []apperror.FieldError
	if !params.WalletAmount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{
			Field:   "walletAmount",
			Message: "walletAmount must be greater than 0",
		})
	} else if params.WalletAmount.GreaterThan(domain.MaxWalletBalance) {
		fields = append(fields, apperror.FieldError{
			Field:   "walletAmount",
			Message: fmt.Sprintf("walletAmount must not exceed %s", domain.MaxWalletBalance.String()),
		})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{
			Field:   "Idempotency-Key",
			Message: "Idempotency-Key header is required",
		})
	}
	if len(fields) > 0 {
		return TopupIntentResult{}, apperror.Validation("invalid top-up intent request", fields...)
	}

	cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
	if err != nil {
		return TopupIntentResult{}, err
	}

	multiplier := 1
	if s.depositSettings != nil {
		if m, err := s.depositSettings.GetDepositMultiplier(ctx); err == nil && m >= 1 {
			multiplier = m
		}
	}

	multDec := decimal.NewFromInt(int64(multiplier))
	minWalletAmount := domain.MinRealDepositAmount.Mul(multDec)
	if params.WalletAmount.LessThan(minWalletAmount) {
		return TopupIntentResult{}, apperror.Validation("walletAmount is below minimum deposit", apperror.FieldError{
			Field:   "walletAmount",
			Message: fmt.Sprintf("minimum top-up is %s VND (at least %s VND real transfer with multiplier x%d)", minWalletAmount.StringFixed(0), domain.MinRealDepositAmount.StringFixed(0), multiplier),
		})
	}

	expectedTransfer := params.WalletAmount.Div(multDec).Ceil()
	if expectedTransfer.LessThan(domain.MinRealDepositAmount) {
		expectedTransfer = domain.MinRealDepositAmount
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var result TopupIntentResult

	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// Idempotency replay check scoped to (customer_id, idempotency_key).
		if existing, err := s.repo.GetTopupIntentByCustomerIdempotencyKey(txCtx, cust.ID, rawKey); err != nil {
			return err
		} else if existing != nil {
			s.hydrateTopupBankInfo(existing)
			result = TopupIntentResult{Intent: *existing, Replayed: true}
			return nil
		}

		// Auto-expire an overdue active intent so the customer is never blocked by a stale row.
		if active, err := s.repo.GetActiveTopupIntentByCustomerForUpdate(txCtx, cust.ID); err != nil {
			return err
		} else if active != nil {
			if !active.ExpiresAt.After(now) {
				if _, err := s.repo.UpdateTopupIntentStatus(txCtx, active.ID, domain.TopupIntentStatusExpired, decimal.Zero, now); err != nil {
					return err
				}
			} else {
				return apperror.Conflict("an active wallet top-up intent already exists; cancel it before creating a new one")
			}
		}

		bankRef, err := generateTopupBankReference()
		if err != nil {
			return fmt.Errorf("generate top-up bank reference: %w", err)
		}

		intentID := s.ids.NewUUID()
		intent, err := s.repo.InsertTopupIntent(txCtx, domain.WalletTopupIntent{
			ID:                     intentID,
			CustomerID:             cust.ID,
			RequestedWalletAmount:  params.WalletAmount.Truncate(2),
			ExpectedTransferAmount: expectedTransfer.Truncate(2),
			DepositMultiplier:      multiplier,
			CreditedWalletAmount:   decimal.Zero,
			Currency:               DefaultCurrency,
			BankReference:          bankRef,
			Status:                 domain.TopupIntentStatusAwaitingBankTransfer,
			ExpiresAt:              now.Add(defaultTopupIntentTTL),
			IdempotencyKey:         rawKey,
			CreatedAt:              now,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apperror.Conflict("an active wallet top-up intent already exists; cancel it before creating a new one")
			}
			return err
		}
		s.hydrateTopupBankInfo(&intent)

		if s.audit != nil {
			iid := intent.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "wallet.topup_intent_created",
				ResourceType:  "wallet_topup_intent",
				ResourceID:    &iid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"requested_wallet_amount":  intent.RequestedWalletAmount.String(),
					"expected_transfer_amount": intent.ExpectedTransferAmount.String(),
					"deposit_multiplier":       intent.DepositMultiplier,
					"bank_reference":           intent.BankReference,
					"expires_at":               intent.ExpiresAt.Format(time.RFC3339),
				},
			}); err != nil {
				return err
			}
		}

		result = TopupIntentResult{Intent: intent, Replayed: false}
		return nil
	})
	return result, err
}

// GetActiveTopupIntent returns the customer's active awaiting_bank_transfer top-up intent, or nil if none exists.
func (s *Service) GetActiveTopupIntent(ctx context.Context, actor auth.Principal) (*domain.WalletTopupIntent, error) {
	if actor.UserID == uuid.Nil {
		return nil, apperror.Unauthenticated("authentication required")
	}
	if actor.Kind != "customer" {
		return nil, apperror.Forbidden("only customers can query their own active top-up intent")
	}

	cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}

	now := s.clk.Now()
	var active *domain.WalletTopupIntent

	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		existing, err := s.repo.GetActiveTopupIntentByCustomerForUpdate(txCtx, cust.ID)
		if err != nil || existing == nil {
			return err
		}
		if !existing.ExpiresAt.After(now) {
			if _, err := s.repo.UpdateTopupIntentStatus(txCtx, existing.ID, domain.TopupIntentStatusExpired, decimal.Zero, now); err != nil {
				return err
			}
			return nil
		}
		s.hydrateTopupBankInfo(existing)
		active = existing
		return nil
	})
	return active, err
}

// CancelTopupIntent cancels an awaiting_bank_transfer wallet top-up intent.
func (s *Service) CancelTopupIntent(ctx context.Context, actor auth.Principal, intentID uuid.UUID) (domain.WalletTopupIntent, error) {
	if actor.UserID == uuid.Nil {
		return domain.WalletTopupIntent{}, apperror.Unauthenticated("authentication required")
	}
	if intentID == uuid.Nil {
		return domain.WalletTopupIntent{}, apperror.Validation("invalid top-up intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		})
	}

	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "wallet.deposit"); err != nil {
				return domain.WalletTopupIntent{}, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return domain.WalletTopupIntent{}, err
		}
		actorCustomerID = cust.ID
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var cancelled domain.WalletTopupIntent

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		intent, err := s.repo.GetTopupIntentByIDForUpdate(txCtx, intentID)
		if err != nil {
			return err
		}
		if !isStaff && intent.CustomerID != actorCustomerID {
			return apperror.Forbidden("you do not own this top-up intent")
		}
		if intent.Status != domain.TopupIntentStatusAwaitingBankTransfer {
			return apperror.Conflict(fmt.Sprintf("top-up intent cannot be cancelled from status %s", intent.Status))
		}

		updated, err := s.repo.UpdateTopupIntentStatus(txCtx, intent.ID, domain.TopupIntentStatusCancelled, decimal.Zero, now)
		if err != nil {
			return err
		}

		if s.audit != nil {
			iid := updated.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "wallet.topup_intent_cancelled",
				ResourceType:  "wallet_topup_intent",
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

// ScanAndExpireTopupIntentsOnce marks overdue awaiting_bank_transfer top-up intents as expired.
func (s *Service) ScanAndExpireTopupIntentsOnce(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	now := s.clk.Now()
	expiredCount := 0
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		intents, err := s.repo.ClaimExpiredTopupIntents(txCtx, now, limit)
		if err != nil {
			return err
		}
		for _, intent := range intents {
			if _, err := s.repo.UpdateTopupIntentStatus(txCtx, intent.ID, domain.TopupIntentStatusExpired, decimal.Zero, now); err != nil {
				return err
			}
			expiredCount++
		}
		return nil
	})
	return expiredCount, err
}
