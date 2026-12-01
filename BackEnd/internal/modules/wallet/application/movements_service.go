package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// ManualDepositParams defines inputs for POST /api/v1/wallet/deposits.
type ManualDepositParams struct {
	CustomerID     uuid.UUID
	Amount         decimal.Decimal
	Note           string
	IdempotencyKey string
}

// WithdrawDemoParams defines inputs for POST /api/v1/wallet/withdrawals (simulated demo withdrawal).
type WithdrawDemoParams struct {
	Amount         decimal.Decimal
	Note           string
	IdempotencyKey string
}

// WalletMovementResult returns the updated wallet snapshot and the append-only ledger entry.
type WalletMovementResult struct {
	Wallet   domain.Wallet      `json:"wallet"`
	Entry    domain.LedgerEntry `json:"entry"`
	Replayed bool               `json:"replayed"`
}

// ManualDeposit credits a customer's wallet (`wallet.deposit`, mandatory Idempotency-Key).
func (s *Service) ManualDeposit(ctx context.Context, actor auth.Principal, params ManualDepositParams) (WalletMovementResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return WalletMovementResult{}, apperror.Forbidden("only staff with wallet.deposit permission can record manual deposits")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "wallet.deposit"); err != nil {
			return WalletMovementResult{}, err
		}
	}

	rawKey := strings.TrimSpace(params.IdempotencyKey)
	var fields []apperror.FieldError
	if params.CustomerID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "customerId", Message: "customerId is required"})
	}
	if !params.Amount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "amount", Message: "amount must be greater than 0"})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{Field: "Idempotency-Key", Message: "Idempotency-Key header is required"})
	}
	if len(fields) > 0 {
		return WalletMovementResult{}, apperror.Validation("invalid manual deposit request", fields...)
	}

	if _, err := s.customers.GetCustomerByID(ctx, params.CustomerID); err != nil {
		return WalletMovementResult{}, err
	}

	scopedKey := fmt.Sprintf("manual_deposit:%s:%s", params.CustomerID.String(), rawKey)
	now := s.clk.Now()
	actorID := actor.UserID

	var result WalletMovementResult
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		if existing, err := s.repo.GetWalletLedgerEntryByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			w, err := s.repo.GetWalletByCustomerID(txCtx, params.CustomerID)
			if err != nil {
				return err
			}
			result = WalletMovementResult{Wallet: w, Entry: *existing, Replayed: true}
			return nil
		}

		if _, err := s.EnsureWallet(txCtx, params.CustomerID); err != nil {
			return err
		}
		w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, params.CustomerID)
		if err != nil {
			return err
		}

		// Re-check after acquiring lock in case a concurrent duplicate committed first.
		if existing, err := s.repo.GetWalletLedgerEntryByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			result = WalletMovementResult{Wallet: w, Entry: *existing, Replayed: true}
			return nil
		}

		actualCredit, capped := domain.ComputeCappedCredit(w.AvailableBalance, w.HeldBalance, params.Amount)
		if !actualCredit.GreaterThan(decimal.Zero) {
			return apperror.Conflict("wallet balance has reached maximum storable limit")
		}
		depositNote := strings.TrimSpace(params.Note)
		if capped {
			if depositNote != "" {
				depositNote += " "
			}
			depositNote += fmt.Sprintf("[capped to max wallet balance; requested %s]", params.Amount.String())
		}

		newAvail := w.AvailableBalance.Add(actualCredit)
		updatedWallet, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, w.HeldBalance, now)
		if err != nil {
			return err
		}

		entry, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntryManualDeposit,
			Amount:         actualCredit,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "manual_deposit",
			IdempotencyKey: scopedKey,
			Note:           depositNote,
			CreatedBy:      &actorID,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}

		if s.audit != nil {
			wid := w.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "wallet.manual_deposit",
				ResourceType:  "wallet",
				ResourceID:    &wid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData: map[string]any{
					"available_balance": w.AvailableBalance.String(),
					"held_balance":      w.HeldBalance.String(),
				},
				AfterData: map[string]any{
					"available_balance": updatedWallet.AvailableBalance.String(),
					"held_balance":      updatedWallet.HeldBalance.String(),
					"amount":            params.Amount.String(),
					"ledger_entry_id":   entry.ID.String(),
				},
			}); err != nil {
				return err
			}
		}

		result = WalletMovementResult{Wallet: updatedWallet, Entry: entry, Replayed: false}
		return nil
	})
	return result, err
}

// WithdrawDemo performs a simulated self-service customer withdrawal (deducts available_balance and appends
// a withdrawal_demo ledger entry without initiating any external bank transfer).
func (s *Service) WithdrawDemo(ctx context.Context, actor auth.Principal, params WithdrawDemoParams) (WalletMovementResult, error) {
	if actor.UserID == uuid.Nil {
		return WalletMovementResult{}, apperror.Unauthenticated("authentication required")
	}
	if actor.Kind != "customer" {
		return WalletMovementResult{}, apperror.Forbidden("only customers can request a wallet withdrawal")
	}

	rawKey := strings.TrimSpace(params.IdempotencyKey)
	var fields []apperror.FieldError
	if !params.Amount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "amount", Message: "amount must be greater than 0"})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{Field: "Idempotency-Key", Message: "Idempotency-Key header is required"})
	}
	if len(fields) > 0 {
		return WalletMovementResult{}, apperror.Validation("invalid withdrawal request", fields...)
	}

	cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
	if err != nil {
		return WalletMovementResult{}, err
	}

	scopedKey := fmt.Sprintf("withdrawal_demo:%s:%s", cust.ID.String(), rawKey)
	now := s.clk.Now()
	actorID := actor.UserID

	var result WalletMovementResult
	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		if existing, err := s.repo.GetWalletLedgerEntryByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			w, err := s.repo.GetWalletByCustomerID(txCtx, cust.ID)
			if err != nil {
				return err
			}
			result = WalletMovementResult{Wallet: w, Entry: *existing, Replayed: true}
			return nil
		}

		if _, err := s.EnsureWallet(txCtx, cust.ID); err != nil {
			return err
		}
		w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, cust.ID)
		if err != nil {
			return err
		}

		if existing, err := s.repo.GetWalletLedgerEntryByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			result = WalletMovementResult{Wallet: w, Entry: *existing, Replayed: true}
			return nil
		}

		if w.AvailableBalance.LessThan(params.Amount) {
			return apperror.InsufficientWalletBalance("insufficient available wallet balance for withdrawal")
		}

		newAvail := w.AvailableBalance.Sub(params.Amount)
		updatedWallet, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, w.HeldBalance, now)
		if err != nil {
			return err
		}

		entry, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntryWithdrawalDemo,
			Amount:         params.Amount,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "withdrawal_demo",
			IdempotencyKey: scopedKey,
			Note:           strings.TrimSpace(params.Note),
			CreatedBy:      &actorID,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}

		if s.audit != nil {
			wid := w.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "wallet.withdrawal_demo",
				ResourceType:  "wallet",
				ResourceID:    &wid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData: map[string]any{
					"available_balance": w.AvailableBalance.String(),
					"held_balance":      w.HeldBalance.String(),
				},
				AfterData: map[string]any{
					"available_balance": updatedWallet.AvailableBalance.String(),
					"held_balance":      updatedWallet.HeldBalance.String(),
					"amount":            params.Amount.String(),
					"ledger_entry_id":   entry.ID.String(),
				},
			}); err != nil {
				return err
			}
		}

		result = WalletMovementResult{Wallet: updatedWallet, Entry: entry, Replayed: false}
		return nil
	})
	return result, err
}
