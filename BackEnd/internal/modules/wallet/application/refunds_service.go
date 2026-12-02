package application

import (
	"context"
	"encoding/json"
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

// CreateRefundParams defines inputs for POST /api/v1/refunds.
type CreateRefundParams struct {
	BookingID      uuid.UUID
	Amount         decimal.Decimal
	Reason         string
	IdempotencyKey string
}

// RefundResult returns the created (or replayed) refund record, updated wallet, and ledger entry.
type RefundResult struct {
	Refund   domain.Refund       `json:"refund"`
	Wallet   domain.Wallet       `json:"wallet"`
	Entry    *domain.LedgerEntry `json:"entry,omitempty"`
	Replayed bool                `json:"replayed"`
}

// CreateRefund manually refunds up to (settled_amount - prior_refunded) for a booking into the customer's wallet
// (`payment.refund`, mandatory Idempotency-Key). Refunds only credit the internal wallet; no external payout is initiated.
func (s *Service) CreateRefund(ctx context.Context, actor auth.Principal, params CreateRefundParams) (RefundResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return RefundResult{}, apperror.Forbidden("only staff with payment.refund permission can issue refunds")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "payment.refund"); err != nil {
			return RefundResult{}, err
		}
	}

	reason := strings.TrimSpace(params.Reason)
	rawKey := strings.TrimSpace(params.IdempotencyKey)
	var fields []apperror.FieldError
	if params.BookingID == uuid.Nil {
		fields = append(fields, apperror.FieldError{Field: "bookingId", Message: "bookingId is required"})
	}
	if !params.Amount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "amount", Message: "amount must be greater than 0"})
	}
	if reason == "" {
		fields = append(fields, apperror.FieldError{Field: "reason", Message: "reason is required"})
	}
	if rawKey == "" {
		fields = append(fields, apperror.FieldError{Field: "Idempotency-Key", Message: "Idempotency-Key header is required"})
	}
	if len(fields) > 0 {
		return RefundResult{}, apperror.Validation("invalid refund request", fields...)
	}

	scopedKey := fmt.Sprintf("staff_refund:%s:%s", params.BookingID.String(), rawKey)
	actorID := actor.UserID
	var result RefundResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		if existing, err := s.repo.GetRefundByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			w, err := s.repo.GetWalletByCustomerID(txCtx, existing.CustomerID)
			if err != nil {
				return err
			}
			result = RefundResult{Refund: *existing, Wallet: w, Replayed: true}
			return nil
		}

		booking, err := s.bookings.GetBookingByID(txCtx, params.BookingID)
		if err != nil {
			return err
		}

		res, err := s.creditBookingRefundLocked(
			txCtx,
			booking.ID,
			booking.CustomerID,
			params.Amount,
			reason,
			domain.RefundTriggerStaffManual,
			scopedKey,
			&actorID,
		)
		if err != nil {
			return err
		}
		result = res
		return nil
	})
	return result, err
}

// autoRefundFreeCancellationLocked credits 100% of the refundable settled amount for a single booking
// inside the active booking cancellation transaction when isFreeCancelEligible == true.
func (s *Service) autoRefundFreeCancellationLocked(ctx context.Context, bookingID, customerID uuid.UUID) error {
	scopedKey := "auto_cancel:" + bookingID.String()
	if existing, err := s.repo.GetRefundByIdempotencyKey(ctx, scopedKey); err != nil {
		return err
	} else if existing != nil {
		return nil
	}

	refundable, err := s.GetNetSettledByBooking(ctx, bookingID)
	if err != nil {
		return err
	}
	if !refundable.GreaterThan(decimal.Zero) {
		return nil
	}

	_, err = s.creditBookingRefundLocked(
		ctx,
		bookingID,
		customerID,
		refundable,
		"Automatic 100% refund for free cancellation",
		domain.RefundTriggerAutoFreeCancel,
		scopedKey,
		nil,
	)
	return err
}

// creditBookingRefundLocked locks the customer's wallet (FOR UPDATE), checks amount <= (settled - priorRefunded),
// credits available_balance, inserts refund_credited ledger entry & refunds row, records audit & enqueues outbox.
func (s *Service) creditBookingRefundLocked(
	ctx context.Context,
	bookingID uuid.UUID,
	customerID uuid.UUID,
	amount decimal.Decimal,
	reason string,
	triggerType domain.RefundTriggerType,
	idempotencyKey string,
	actorID *uuid.UUID,
) (RefundResult, error) {
	if _, err := s.EnsureWallet(ctx, customerID); err != nil {
		return RefundResult{}, err
	}
	w, err := s.repo.GetWalletByCustomerIDForUpdate(ctx, customerID)
	if err != nil {
		return RefundResult{}, err
	}

	// Re-check idempotency after acquiring the wallet row lock.
	if existing, err := s.repo.GetRefundByIdempotencyKey(ctx, idempotencyKey); err != nil {
		return RefundResult{}, err
	} else if existing != nil {
		return RefundResult{Refund: *existing, Wallet: w, Replayed: true}, nil
	}

	settled, err := s.repo.SumPaymentAllocationsByBookingID(ctx, bookingID)
	if err != nil {
		return RefundResult{}, err
	}
	priorRefunded, err := s.repo.SumRefundsByBookingID(ctx, bookingID)
	if err != nil {
		return RefundResult{}, err
	}
	refundable := settled.Sub(priorRefunded)
	if amount.GreaterThan(refundable) {
		return RefundResult{}, apperror.RefundExceedsSettled(
			fmt.Sprintf("requested refund %s exceeds refundable settled amount %s", amount.String(), refundable.String()),
		)
	}

	now := s.clk.Now()
	actualCredit, capped := domain.ComputeCappedCredit(w.AvailableBalance, w.HeldBalance, amount)
	if !actualCredit.GreaterThan(decimal.Zero) {
		return RefundResult{}, apperror.Conflict("wallet balance has reached maximum storable limit")
	}
	refundNote := reason
	if capped {
		if refundNote != "" {
			refundNote += " "
		}
		refundNote += fmt.Sprintf("[capped to max wallet balance; requested %s]", amount.String())
	}

	newAvail := w.AvailableBalance.Add(actualCredit)
	updatedWallet, err := s.repo.UpdateWalletBalances(ctx, w.ID, newAvail, w.HeldBalance, now)
	if err != nil {
		return RefundResult{}, err
	}

	bid := bookingID
	ledgerEntry, err := s.repo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
		ID:             s.ids.NewUUID(),
		WalletID:       w.ID,
		EntryType:      domain.LedgerEntryRefundCredited,
		Amount:         actualCredit,
		AvailableAfter: updatedWallet.AvailableBalance,
		HeldAfter:      updatedWallet.HeldBalance,
		ReferenceType:  "booking",
		ReferenceID:    &bid,
		IdempotencyKey: "refund:" + idempotencyKey,
		Note:           refundNote,
		CreatedBy:      actorID,
		CreatedAt:      now,
	})
	if err != nil {
		return RefundResult{}, err
	}

	refundRow, err := s.repo.InsertRefund(ctx, domain.Refund{
		ID:                  s.ids.NewUUID(),
		BookingID:           bookingID,
		CustomerID:          customerID,
		WalletLedgerEntryID: ledgerEntry.ID,
		Amount:              actualCredit,
		Reason:              refundNote,
		TriggerType:         triggerType,
		IdempotencyKey:      idempotencyKey,
		CreatedBy:           actorID,
		CreatedAt:           now,
	})
	if err != nil {
		return RefundResult{}, err
	}

	if s.audit != nil {
		rid := refundRow.ID
		if err := s.audit.Record(ctx, auditapp.AuditEntry{
			ActorUserID:   actorID,
			Action:        "payment.refund_credited",
			ResourceType:  "refund",
			ResourceID:    &rid,
			RequestID:     platformhttp.RequestIDUUIDFromContext(ctx),
			CorrelationID: platformhttp.CorrelationIDUUIDFromContext(ctx),
			BeforeData: map[string]any{
				"available_balance": w.AvailableBalance.String(),
				"prior_refunded":    priorRefunded.String(),
			},
			AfterData: map[string]any{
				"booking_id":        bookingID.String(),
				"amount":            amount.String(),
				"trigger_type":      string(triggerType),
				"available_balance": updatedWallet.AvailableBalance.String(),
			},
		}); err != nil {
			return RefundResult{}, err
		}
	}

	if s.outbox != nil {
		email := ""
		displayName := ""
		if cust, err := s.customers.GetCustomerByID(ctx, customerID); err == nil {
			email = cust.Email
			displayName = cust.FullName
		}
		payloadBytes, _ := json.Marshal(map[string]any{
			"email":       email,
			"displayName": displayName,
			"subject":     "Thông báo hoàn tiền vào ví khách hàng",
			"summary":     fmt.Sprintf("Số tiền %s %s đã được hoàn vào ví của bạn (Lý do: %s).", amount.String(), updatedWallet.Currency, reason),
			"bookingId":   bookingID.String(),
			"refundId":    refundRow.ID.String(),
			"customerId":  customerID.String(),
			"amount":      amount.String(),
			"triggerType": string(triggerType),
		})
		if err := s.outbox.Enqueue(ctx, auditapp.OutboxEvent{
			AggregateType: "refund",
			AggregateID:   refundRow.ID,
			EventType:     EventPaymentRefundCredited,
			Payload:       payloadBytes,
		}); err != nil {
			return RefundResult{}, err
		}
	}

	return RefundResult{
		Refund:   refundRow,
		Wallet:   updatedWallet,
		Entry:    &ledgerEntry,
		Replayed: false,
	}, nil
}

// GetNetSettledByBooking returns the net settled online payment amount (allocations - refunds) for a booking.
// Exported for Phase 5 (stayops.CheckOut) to compute invoice pre-paid credits accurately.
func (s *Service) GetNetSettledByBooking(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error) {
	settled, err := s.repo.SumPaymentAllocationsByBookingID(ctx, bookingID)
	if err != nil {
		return decimal.Zero, err
	}
	refunded, err := s.repo.SumRefundsByBookingID(ctx, bookingID)
	if err != nil {
		return decimal.Zero, err
	}
	net := settled.Sub(refunded)
	if net.IsNegative() {
		return decimal.Zero, nil
	}
	return net, nil
}

// ListPaymentAllocationsByBooking returns all pre-paid online payment allocations for a booking.
// Exported for Phase 5 (stayops.GetInvoiceDetail).
func (s *Service) ListPaymentAllocationsByBooking(ctx context.Context, bookingID uuid.UUID) ([]domain.PaymentAllocation, error) {
	return s.repo.ListPaymentAllocationsByBookingID(ctx, bookingID)
}

// DebitForInvoicePayment atomically debits a customer's wallet for a counter invoice payment (`invoice_payment`).
// Exported for Phase 5 (stayops.RecordInvoicePayment when method == "wallet").
func (s *Service) DebitForInvoicePayment(
	ctx context.Context,
	customerID uuid.UUID,
	invoiceID uuid.UUID,
	amount decimal.Decimal,
	actorUserID *uuid.UUID,
	idempotencyKey string,
	note string,
) (domain.Wallet, domain.LedgerEntry, error) {
	if !amount.GreaterThan(decimal.Zero) {
		return domain.Wallet{}, domain.LedgerEntry{}, apperror.Validation("amount must be greater than 0")
	}
	scopedKey := fmt.Sprintf("invoice_payment:%s:%s", invoiceID.String(), strings.TrimSpace(idempotencyKey))
	now := s.clk.Now()

	var (
		outWallet domain.Wallet
		outEntry  domain.LedgerEntry
	)
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		if existing, err := s.repo.GetWalletLedgerEntryByIdempotencyKey(txCtx, scopedKey); err != nil {
			return err
		} else if existing != nil {
			w, err := s.repo.GetWalletByCustomerID(txCtx, customerID)
			if err != nil {
				return err
			}
			outWallet = w
			outEntry = *existing
			return nil
		}

		if _, err := s.EnsureWallet(txCtx, customerID); err != nil {
			return err
		}
		w, err := s.repo.GetWalletByCustomerIDForUpdate(txCtx, customerID)
		if err != nil {
			return err
		}
		if w.AvailableBalance.LessThan(amount) {
			return apperror.InsufficientWalletBalance("insufficient wallet balance for invoice payment")
		}

		newAvail := w.AvailableBalance.Sub(amount)
		updatedWallet, err := s.repo.UpdateWalletBalances(txCtx, w.ID, newAvail, w.HeldBalance, now)
		if err != nil {
			return err
		}

		invID := invoiceID
		entry, err := s.repo.InsertWalletLedgerEntry(txCtx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntryInvoicePayment,
			Amount:         amount,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "invoice",
			ReferenceID:    &invID,
			IdempotencyKey: scopedKey,
			Note:           strings.TrimSpace(note),
			CreatedBy:      actorUserID,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}

		outWallet = updatedWallet
		outEntry = entry
		return nil
	})
	return outWallet, outEntry, err
}
