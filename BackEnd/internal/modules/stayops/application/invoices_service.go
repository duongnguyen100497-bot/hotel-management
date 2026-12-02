package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/domain"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// RecordInvoicePaymentParams defines inputs for POST /api/v1/invoices/{id}/payments.
type RecordInvoicePaymentParams struct {
	InvoiceID      uuid.UUID
	Method         domain.InvoicePaymentMethod
	Amount         decimal.Decimal
	Note           string
	IdempotencyKey string
}

// RecordInvoicePaymentResult bundles the recorded (or replayed) counter payment and updated invoice.
type RecordInvoicePaymentResult struct {
	Payment  domain.InvoicePayment `json:"payment"`
	Invoice  domain.Invoice        `json:"invoice"`
	Replayed bool                  `json:"replayed"`
}

// ListInvoicesFilter defines query parameters for GET /api/v1/invoices and GET /api/v1/me/invoices.
type ListInvoicesFilter struct {
	CustomerID *uuid.UUID
	Status     string
	FromAt     *time.Time
	ToAt       *time.Time
	Cursor     string
	Limit      int
}

// InvoiceDetail is returned by GET /api/v1/invoices/{id}.
type InvoiceDetail struct {
	Invoice            domain.Invoice                `json:"invoice"`
	Lines              []domain.InvoiceLine          `json:"lines"`
	Payments           []domain.InvoicePayment       `json:"payments"`
	PrepaidAllocations []walletapp.PaymentAllocation `json:"prepaidAllocations"`
}

// RecordInvoicePayment atomically settles all or part of an invoice's remaining due balance at the front desk
// (`payment.record`, mandatory Idempotency-Key). Supports cash, bank_transfer, and wallet (debiting customer wallet
// in the same PostgreSQL transaction).
func (s *Service) RecordInvoicePayment(ctx context.Context, actor auth.Principal, params RecordInvoicePaymentParams) (RecordInvoicePaymentResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return RecordInvoicePaymentResult{}, apperror.Forbidden("only staff with payment.record permission can record invoice payments")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "payment.record"); err != nil {
			return RecordInvoicePaymentResult{}, err
		}
	}

	rawKey := strings.TrimSpace(params.IdempotencyKey)
	note := strings.TrimSpace(params.Note)
	var fields []apperror.FieldError
	if params.InvoiceID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "invoiceId", Message: "invoiceId is required"})
	}
	if !domain.IsValidInvoicePaymentMethod(params.Method) {
		fields = append(fields, apperror.FieldError{Field: "method", Message: "method must be one of cash, bank_transfer, wallet"})
	}
	if !params.Amount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "amount", Message: "amount must be greater than 0"})
	} else if !params.Amount.Equal(params.Amount.Round(2)) {
		fields = append(fields, apperror.FieldError{Field: "amount", Message: "amount must have at most 2 decimal places"})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{Field: "Idempotency-Key", Message: "Idempotency-Key header is required"})
	}
	if len(fields) > 0 {
		return RecordInvoicePaymentResult{}, apperror.Validation("invalid invoice payment request", fields...)
	}

	scopedKey := fmt.Sprintf("invoice_pay:%s:%s", params.InvoiceID.String(), rawKey)
	actorID := actor.UserID
	now := s.clk.Now()
	var result RecordInvoicePaymentResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// 1. Idempotency replay check before acquiring row locks.
		if existing, err := s.repo.GetInvoicePaymentByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			inv, err := s.repo.GetInvoiceByID(txCtx, existing.InvoiceID)
			if err != nil {
				return err
			}
			result = RecordInvoicePaymentResult{
				Payment:  *existing,
				Invoice:  inv,
				Replayed: true,
			}
			return nil
		}

		// 2. Lock invoice row (FOR UPDATE) and re-check idempotency.
		inv, err := s.repo.GetInvoiceByIDForUpdate(txCtx, params.InvoiceID)
		if err != nil {
			return err
		}
		if existing, err := s.repo.GetInvoicePaymentByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			result = RecordInvoicePaymentResult{
				Payment:  *existing,
				Invoice:  inv,
				Replayed: true,
			}
			return nil
		}

		if inv.Status == domain.InvoiceStatusPaid || inv.RemainingDueAmount.IsZero() {
			return apperror.Conflict("invoice is already fully paid")
		}
		if params.Amount.GreaterThan(inv.RemainingDueAmount) {
			return apperror.Conflict(fmt.Sprintf("payment amount %s exceeds remaining due amount %s", params.Amount.String(), inv.RemainingDueAmount.String()))
		}

		// 3. If method == wallet, atomically debit customer's wallet in the same TX.
		var walletLedgerEntryID *uuid.UUID
		if params.Method == domain.InvoicePaymentMethodWallet {
			if s.wallet == nil {
				return apperror.Internal(errors.New("wallet service is not configured"))
			}
			walletNote := note
			if walletNote == "" {
				walletNote = fmt.Sprintf("Counter invoice payment for %s", inv.ReferenceCode)
			}
			_, entry, err := s.wallet.DebitForInvoicePayment(
				txCtx,
				inv.CustomerID,
				inv.ID,
				params.Amount,
				&actorID,
				rawKey,
				walletNote,
			)
			if err != nil {
				return err
			}
			eid := entry.ID
			walletLedgerEntryID = &eid
		}

		// 4. Insert append-only invoice_payments row.
		payment, err := s.repo.InsertInvoicePayment(txCtx, domain.InvoicePayment{
			ID:                  s.ids.NewUUID(),
			ReferenceCode:       domain.GenerateReferenceCode("INVP", now),
			InvoiceID:           inv.ID,
			BookingID:           inv.BookingID,
			Method:              params.Method,
			Amount:              params.Amount,
			Currency:            inv.Currency,
			WalletLedgerEntryID: walletLedgerEntryID,
			IdempotencyKey:      scopedKey,
			Note:                note,
			RecordedBy:          actorID,
			RecordedAt:          now,
		})
		if err != nil {
			return err
		}

		// 5. Update invoice totals and status.
		newAlreadyPaid := inv.AlreadyPaidAmount.Add(params.Amount)
		newRemainingDue := inv.RemainingDueAmount.Sub(params.Amount)
		newStatus := domain.InvoiceStatusPartiallyPaid
		var paidAt *time.Time
		if newRemainingDue.IsZero() {
			newStatus = domain.InvoiceStatusPaid
			t := now
			paidAt = &t
		}

		updatedInv, err := s.repo.UpdateInvoicePaymentTotals(txCtx, inv.ID, newAlreadyPaid, newRemainingDue, newStatus, paidAt, now)
		if err != nil {
			return err
		}

		// 6. Append audit event and enqueue outbox notification.
		if s.audit != nil {
			pid := payment.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "stayops.invoice_payment_recorded",
				ResourceType:  "invoice_payment",
				ResourceID:    &pid,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        note,
				BeforeData: map[string]any{
					"invoice_status":       string(inv.Status),
					"already_paid_amount":  inv.AlreadyPaidAmount.String(),
					"remaining_due_amount": inv.RemainingDueAmount.String(),
				},
				AfterData: map[string]any{
					"invoice_id":           updatedInv.ID.String(),
					"payment_id":           payment.ID.String(),
					"method":               string(payment.Method),
					"amount":               payment.Amount.String(),
					"invoice_status":       string(updatedInv.Status),
					"already_paid_amount":  updatedInv.AlreadyPaidAmount.String(),
					"remaining_due_amount": updatedInv.RemainingDueAmount.String(),
				},
			}); err != nil {
				return err
			}
		}

		if s.outbox != nil {
			email := ""
			displayName := ""
			if s.customers != nil {
				if cust, err := s.customers.GetCustomerByID(txCtx, updatedInv.CustomerID); err == nil {
					email = cust.Email
					displayName = cust.FullName
				}
			}
			payloadBytes, _ := json.Marshal(map[string]any{
				"email":              email,
				"displayName":        displayName,
				"subject":            fmt.Sprintf("Xác nhận thanh toán hóa đơn %s — Hotel Management", updatedInv.ReferenceCode),
				"summary":            fmt.Sprintf("Đã ghi nhận thanh toán %s %s (%s) cho hóa đơn %s. Số tiền còn lại: %s %s (Trạng thái: %s).", payment.Amount.String(), payment.Currency, string(payment.Method), updatedInv.ReferenceCode, updatedInv.RemainingDueAmount.String(), updatedInv.Currency, string(updatedInv.Status)),
				"invoiceId":          updatedInv.ID.String(),
				"paymentId":          payment.ID.String(),
				"method":             string(payment.Method),
				"amount":             payment.Amount.String(),
				"remainingDueAmount": updatedInv.RemainingDueAmount.String(),
				"status":             string(updatedInv.Status),
			})
			if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
				AggregateType: "invoice",
				AggregateID:   updatedInv.ID,
				EventType:     EventInvoicePaymentRecorded,
				Payload:       payloadBytes,
			}); err != nil {
				return err
			}
		}

		result = RecordInvoicePaymentResult{
			Payment:  payment,
			Invoice:  updatedInv,
			Replayed: false,
		}
		return nil
	})
	return result, err
}

// ListInvoices returns cursor-paginated invoices for staff (`invoice.read`).
func (s *Service) ListInvoices(ctx context.Context, actor auth.Principal, filter ListInvoicesFilter) (platformhttp.PageResponse[domain.Invoice], error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return platformhttp.PageResponse[domain.Invoice]{}, apperror.Forbidden("only staff with invoice.read permission can list all invoices")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "invoice.read"); err != nil {
			return platformhttp.PageResponse[domain.Invoice]{}, err
		}
	}
	return s.listInvoicesValidated(ctx, filter)
}

// ListMyInvoices returns cursor-paginated invoices belonging to the authenticated customer.
func (s *Service) ListMyInvoices(ctx context.Context, actor auth.Principal, filter ListInvoicesFilter) (platformhttp.PageResponse[domain.Invoice], error) {
	if actor.UserID == uuid.Nil {
		return platformhttp.PageResponse[domain.Invoice]{}, apperror.Unauthenticated("authentication required")
	}
	cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
	if err != nil {
		return platformhttp.PageResponse[domain.Invoice]{}, err
	}
	cid := cust.ID
	filter.CustomerID = &cid
	return s.listInvoicesValidated(ctx, filter)
}

func (s *Service) listInvoicesValidated(ctx context.Context, filter ListInvoicesFilter) (platformhttp.PageResponse[domain.Invoice], error) {
	if st := strings.TrimSpace(filter.Status); st != "" {
		if !domain.IsValidInvoiceStatus(domain.InvoiceStatus(st)) {
			return platformhttp.PageResponse[domain.Invoice]{}, apperror.Validation("invalid status", apperror.FieldError{
				Field:   "status",
				Message: "status must be one of issued, partially_paid, paid",
			})
		}
	}
	if filter.FromAt != nil && filter.ToAt != nil && filter.FromAt.After(*filter.ToAt) {
		return platformhttp.PageResponse[domain.Invoice]{}, apperror.Validation("invalid date range", apperror.FieldError{
			Field:   "from",
			Message: "from must be before or equal to to",
		})
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	items, nextCursor, err := s.repo.ListInvoices(ctx, filter.CustomerID, filter.Status, filter.FromAt, filter.ToAt, filter.Cursor, limit)
	if err != nil {
		return platformhttp.PageResponse[domain.Invoice]{}, err
	}
	var curPtr *string
	if c := strings.TrimSpace(filter.Cursor); c != "" {
		curPtr = &c
	}
	return platformhttp.PageResponse[domain.Invoice]{
		Data: items,
		Page: platformhttp.PageInfo{
			Limit:      limit,
			Cursor:     curPtr,
			NextCursor: nextCursor,
		},
	}, nil
}

// GetInvoiceDetail returns an invoice together with its immutable lines, counter payments, and pre-paid online allocations.
// Accessible by staff holding `invoice.read` or by the customer who owns the invoice.
func (s *Service) GetInvoiceDetail(ctx context.Context, actor auth.Principal, invoiceID uuid.UUID) (InvoiceDetail, error) {
	if actor.UserID == uuid.Nil {
		return InvoiceDetail{}, apperror.Unauthenticated("authentication required")
	}
	if invoiceID == uuid.Nil {
		return InvoiceDetail{}, apperror.Validation("invalid invoiceId", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		})
	}

	inv, err := s.repo.GetInvoiceByID(ctx, invoiceID)
	if err != nil {
		return InvoiceDetail{}, err
	}

	if actor.Kind == "staff" || actor.Kind == "admin" {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "invoice.read"); err != nil {
				return InvoiceDetail{}, err
			}
		}
	} else {
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return InvoiceDetail{}, err
		}
		if inv.CustomerID != cust.ID {
			return InvoiceDetail{}, apperror.Forbidden("you do not have access to another customer's invoice")
		}
	}

	lines, err := s.repo.ListInvoiceLinesByInvoiceID(ctx, inv.ID)
	if err != nil {
		return InvoiceDetail{}, err
	}
	payments, err := s.repo.ListInvoicePaymentsByInvoiceID(ctx, inv.ID)
	if err != nil {
		return InvoiceDetail{}, err
	}

	var allocs []walletapp.PaymentAllocation
	if s.wallet != nil {
		allocs, err = s.wallet.ListPaymentAllocationsByBooking(ctx, inv.BookingID)
		if err != nil {
			return InvoiceDetail{}, err
		}
	}
	if allocs == nil {
		allocs = []walletapp.PaymentAllocation{}
	}

	return InvoiceDetail{
		Invoice:            inv,
		Lines:              lines,
		Payments:           payments,
		PrepaidAllocations: allocs,
	}, nil
}

// ListInvoicePaymentsInRange implements InvoicePaymentReader for Phase 6 revenue and returning cohort reports.
func (s *Service) ListInvoicePaymentsInRange(ctx context.Context, from, to time.Time) ([]domain.InvoicePayment, error) {
	return s.repo.ListInvoicePaymentsInRange(ctx, from, to)
}

// SumInvoicePaymentsInRange implements InvoicePaymentReader for Phase 6 revenue reporting.
func (s *Service) SumInvoicePaymentsInRange(ctx context.Context, from, to time.Time) (decimal.Decimal, error) {
	return s.repo.SumInvoicePaymentsInRange(ctx, from, to)
}
