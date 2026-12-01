package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

const (
	ReconcileActionCreditCustomerWallet = "credit_customer_wallet"
	ReconcileActionMarkResolved         = "mark_resolved"
)

// ListBankReceiptsFilter defines query parameters for GET /api/v1/admin/bank-receipts.
type ListBankReceiptsFilter struct {
	Status string
	FromAt *time.Time
	ToAt   *time.Time
	Cursor string
	Limit  int
}

// ReconcileBankReceiptParams defines inputs for POST /api/v1/admin/bank-receipts/:id/reconcile.
type ReconcileBankReceiptParams struct {
	ReceiptID      uuid.UUID
	Action         string
	CustomerID     *uuid.UUID
	Note           string
	IdempotencyKey string
}

// ReconcileBankReceiptResult returns the reconciled bank receipt and optional wallet ledger entry.
type ReconcileBankReceiptResult struct {
	Receipt domain.BankReceipt  `json:"receipt"`
	Wallet  *domain.Wallet      `json:"wallet,omitempty"`
	Entry   *domain.LedgerEntry `json:"entry,omitempty"`
}

// ListBankReceipts lists bank receipts for staff (`payment.read`), defaulting status to "unmatched".
func (s *Service) ListBankReceipts(ctx context.Context, actor auth.Principal, filter ListBankReceiptsFilter) (platformhttp.PageResponse[domain.BankReceipt], error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return platformhttp.PageResponse[domain.BankReceipt]{}, apperror.Forbidden("only staff with payment.read permission can list bank receipts")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "payment.read"); err != nil {
			return platformhttp.PageResponse[domain.BankReceipt]{}, err
		}
	}

	status := strings.TrimSpace(filter.Status)
	if status == "" {
		status = string(domain.BankReceiptStatusUnmatched)
	}
	if strings.EqualFold(status, "all") {
		status = ""
	} else if !domain.IsValidBankReceiptStatus(domain.BankReceiptStatus(status)) {
		return platformhttp.PageResponse[domain.BankReceipt]{}, apperror.Validation("invalid status", apperror.FieldError{
			Field:   "status",
			Message: "unsupported bank receipt status",
		})
	}
	if filter.FromAt != nil && filter.ToAt != nil && filter.FromAt.After(*filter.ToAt) {
		return platformhttp.PageResponse[domain.BankReceipt]{}, apperror.Validation("invalid date range", apperror.FieldError{
			Field:   "from",
			Message: "from must be before or equal to to",
		})
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	items, nextCursor, err := s.repo.ListBankReceipts(ctx, status, filter.FromAt, filter.ToAt, filter.Cursor, limit)
	if err != nil {
		return platformhttp.PageResponse[domain.BankReceipt]{}, err
	}
	var curPtr *string
	if strings.TrimSpace(filter.Cursor) != "" {
		c := strings.TrimSpace(filter.Cursor)
		curPtr = &c
	}
	return platformhttp.PageResponse[domain.BankReceipt]{
		Data: items,
		Page: platformhttp.PageInfo{
			Limit:      limit,
			Cursor:     curPtr,
			NextCursor: nextCursor,
		},
	}, nil
}

// ReconcileBankReceipt manually reconciles an unmatched bank receipt (`payment.reconcile`, mandatory Idempotency-Key).
// Invariant: each receipt can be reconciled at most once under FOR UPDATE locking.
func (s *Service) ReconcileBankReceipt(ctx context.Context, actor auth.Principal, params ReconcileBankReceiptParams) (ReconcileBankReceiptResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return ReconcileBankReceiptResult{}, apperror.Forbidden("only staff with payment.reconcile permission can reconcile bank receipts")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "payment.reconcile"); err != nil {
			return ReconcileBankReceiptResult{}, err
		}
	}

	action := strings.TrimSpace(params.Action)
	note := strings.TrimSpace(params.Note)
	rawKey := strings.TrimSpace(params.IdempotencyKey)

	var fields []apperror.FieldError
	if params.ReceiptID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "id", Message: "must be a valid receipt UUID"})
	}
	if action != ReconcileActionCreditCustomerWallet && action != ReconcileActionMarkResolved {
		fields = append(fields, apperror.FieldError{Field: "action", Message: "must be credit_customer_wallet or mark_resolved"})
	}
	if action == ReconcileActionCreditCustomerWallet && (params.CustomerID == nil || *params.CustomerID == uuid.Nil) {
		fields = append(fields, apperror.FieldError{Field: "customerId", Message: "customerId is required for credit_customer_wallet"})
	}
	if note == "" {
		fields = append(fields, apperror.FieldError{Field: "note", Message: "note is required for auditability"})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{Field: "Idempotency-Key", Message: "Idempotency-Key header is required"})
	}
	if len(fields) > 0 {
		return ReconcileBankReceiptResult{}, apperror.Validation("invalid reconcile request", fields...)
	}

	now := s.clk.Now()
	actorID := actor.UserID
	var result ReconcileBankReceiptResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		receipt, err := s.repo.GetBankReceiptByIDForUpdate(txCtx, params.ReceiptID)
		if err != nil {
			return err
		}
		if receipt.Status != domain.BankReceiptStatusUnmatched {
			return apperror.Conflict(fmt.Sprintf("bank receipt cannot be reconciled from status %s", receipt.Status))
		}

		var (
			creditedCustomerID *uuid.UUID
			updatedWallet      *domain.Wallet
			createdEntry       *domain.LedgerEntry
		)

		if action == ReconcileActionCreditCustomerWallet {
			cid := *params.CustomerID
			cust, err := s.customers.GetCustomerByID(txCtx, cid)
			if err != nil {
				return err
			}
			if _, err := s.EnsureWallet(txCtx, cid); err != nil {
				return err
			}
			w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, cid)
			if err != nil {
				return err
			}

			actualCredit, capped := domain.ComputeCappedCredit(w.AvailableBalance, w.HeldBalance, receipt.Amount)
			if !actualCredit.GreaterThan(decimal.Zero) {
				return apperror.Conflict("wallet balance has reached maximum storable limit")
			}
			recNote := note
			if capped {
				recNote += fmt.Sprintf(" [capped to max wallet balance; receipt %s]", receipt.Amount.String())
			}

			newAvail := w.AvailableBalance.Add(actualCredit)
			uw, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, w.HeldBalance, now)
			if err != nil {
				return err
			}

			rid := receipt.ID
			entry, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
				ID:             s.ids.NewUUID(),
				WalletID:       w.ID,
				EntryType:      domain.LedgerEntrySepayDeposit,
				Amount:         actualCredit,
				AvailableAfter: uw.AvailableBalance,
				HeldAfter:      uw.HeldBalance,
				ReferenceType:  "bank_receipt",
				ReferenceID:    &rid,
				IdempotencyKey: "reconcile_receipt:" + receipt.ID.String(),
				Note:           recNote,
				CreatedBy:      &actorID,
				CreatedAt:      now,
			})
			if err != nil {
				return err
			}

			creditedCustomerID = &cid
			updatedWallet = &uw
			createdEntry = &entry

			if s.outbox != nil {
				payloadBytes, _ := json.Marshal(map[string]any{
					"email":       cust.Email,
					"displayName": cust.FullName,
					"subject":     "Thông báo cộng ví sau đối soát giao dịch ngân hàng",
					"summary":     fmt.Sprintf("Giao dịch ngân hàng %s (%s %s) đã được kế toán đối soát và cộng vào ví của bạn.", receipt.ProviderTxID, receipt.Amount.String(), receipt.Currency),
					"customerId":  cid.String(),
					"receiptId":   receipt.ID.String(),
					"amount":      receipt.Amount.String(),
				})
				if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
					AggregateType: "bank_receipt",
					AggregateID:   receipt.ID,
					EventType:     EventPaymentLateCredited,
					Payload:       payloadBytes,
				}); err != nil {
					return err
				}
			}
		}

		reconciled, err := s.repo.ReconcileBankReceipt(txCtx, receipt.ID, creditedCustomerID, actorID, now, note)
		if err != nil {
			return err
		}

		if s.audit != nil {
			rid := reconciled.ID
			after := map[string]any{
				"status":         string(reconciled.Status),
				"action":         action,
				"reconcile_note": note,
				"amount":         reconciled.Amount.String(),
			}
			if creditedCustomerID != nil {
				after["credited_customer_id"] = creditedCustomerID.String()
			}
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "bank_receipt.reconciled",
				ResourceType:  "bank_receipt",
				ResourceID:    &rid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData:    map[string]any{"status": string(receipt.Status)},
				AfterData:     after,
			}); err != nil {
				return err
			}
		}

		result = ReconcileBankReceiptResult{
			Receipt: reconciled,
			Wallet:  updatedWallet,
			Entry:   createdEntry,
		}
		return nil
	})
	return result, err
}
