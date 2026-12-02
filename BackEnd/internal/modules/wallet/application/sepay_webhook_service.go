package application

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// SePayWebhookPayload models the incoming transfer webhook JSON sent by SePay.
type SePayWebhookPayload struct {
	ID              int64           `json:"id"`
	Gateway         string          `json:"gateway"`
	TransactionDate string          `json:"transactionDate"`
	AccountNumber   string          `json:"accountNumber"`
	TransferType    string          `json:"transferType"`
	TransferAmount  decimal.Decimal `json:"transferAmount"`
	Content         string          `json:"content"`
	Code            string          `json:"code"`
}

// SePayWebhookResult describes the idempotent processing outcome of a SePay webhook.
type SePayWebhookResult struct {
	Success   bool                `json:"success"`
	Duplicate bool                `json:"duplicate"`
	Receipt   *domain.BankReceipt `json:"receipt,omitempty"`
}

// VerifySePayAuthorization validates `Authorization: Apikey <secret>` in constant time.
func (s *Service) VerifySePayAuthorization(authHeader string) error {
	expected := strings.TrimSpace(s.sepay.WebhookSecret)
	if expected == "" {
		return apperror.Unauthenticated("sepay webhook secret is not configured")
	}
	parts := strings.SplitN(strings.TrimSpace(authHeader), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Apikey") {
		return apperror.Unauthenticated("invalid sepay authorization header")
	}
	provided := strings.TrimSpace(parts[1])
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		return apperror.Unauthenticated("invalid sepay api key")
	}
	return nil
}

// HandleSePayWebhook processes an incoming SePay bank transfer notification atomically and idempotently.
func (s *Service) HandleSePayWebhook(ctx context.Context, authHeader string, rawBody []byte, payload SePayWebhookPayload) (SePayWebhookResult, error) {
	if err := s.VerifySePayAuthorization(authHeader); err != nil {
		return SePayWebhookResult{}, err
	}

	var fields []apperror.FieldError
	if payload.ID <= 0 {
		fields = append(fields, apperror.FieldError{Field: "id", Message: "id must be a positive integer"})
	}
	if !payload.TransferAmount.GreaterThan(decimal.Zero) {
		fields = append(fields, apperror.FieldError{Field: "transferAmount", Message: "transferAmount must be greater than 0"})
	}
	if strings.TrimSpace(payload.AccountNumber) == "" {
		fields = append(fields, apperror.FieldError{Field: "accountNumber", Message: "accountNumber is required"})
	}
	if len(fields) > 0 {
		return SePayWebhookResult{}, apperror.Validation("invalid sepay webhook payload", fields...)
	}

	providerTxID := strconv.FormatInt(payload.ID, 10)
	payloadHash := sha256.Sum256(rawBody)
	parsedRef := domain.ExtractBankReference(payload.Code, payload.Content)
	now := s.clk.Now()

	var result SePayWebhookResult
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// 1. Absolute dedupe on provider_tx_id (ON CONFLICT DO NOTHING).
		initialStatus := domain.BankReceiptStatusUnmatched
		isInbound := strings.EqualFold(strings.TrimSpace(payload.TransferType), "in")
		accountMatches := s.sepay.ReceivingAccount == "" || strings.TrimSpace(payload.AccountNumber) == s.sepay.ReceivingAccount
		if !isInbound || !accountMatches {
			initialStatus = domain.BankReceiptStatusRejected
		}

		receipt, inserted, err := s.repo.InsertBankReceiptIfNotExists(txCtx, domain.BankReceipt{
			ID:               s.ids.NewUUID(),
			Provider:         "sepay",
			ProviderTxID:     providerTxID,
			ReceivingAccount: strings.TrimSpace(payload.AccountNumber),
			Amount:           payload.TransferAmount,
			Currency:         DefaultCurrency,
			ParsedReference:  parsedRef,
			TransferContent:  strings.TrimSpace(payload.Content),
			RawPayloadHash:   payloadHash[:],
			Status:           initialStatus,
			ReceivedAt:       now,
		})
		if err != nil {
			return err
		}
		if !inserted {
			// Duplicate provider_tx_id: return 200 idempotent with zero side effects.
			existing, err := s.repo.GetBankReceiptByProviderTxID(txCtx, providerTxID)
			if err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: true, Receipt: &existing}
			return nil
		}

		if initialStatus == domain.BankReceiptStatusRejected {
			if err := s.recordReceiptAudit(txCtx, receipt, "sepay.receipt_rejected", map[string]any{
				"transfer_type":     payload.TransferType,
				"receiving_account": receipt.ReceivingAccount,
			}); err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &receipt}
			return nil
		}

		// 2. If no parsed reference or no matching payment_intent -> unmatched for T4.5 reconciliation.
		if parsedRef == "" {
			if err := s.recordReceiptAudit(txCtx, receipt, "sepay.receipt_unmatched", map[string]any{
				"reason": "missing_reference",
				"amount": receipt.Amount.String(),
			}); err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &receipt}
			return nil
		}

		if domain.IsTopupReference(parsedRef) {
			finalReceipt, err := s.handleSePayTopupLocked(txCtx, receipt, parsedRef, payload.TransferAmount, now)
			if err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &finalReceipt}
			return nil
		}

		intent, err := s.repo.GetPaymentIntentByBankReferenceForUpdate(txCtx, parsedRef)
		if err != nil {
			return err
		}
		if intent == nil {
			if err := s.recordReceiptAudit(txCtx, receipt, "sepay.receipt_unmatched", map[string]any{
				"reason":           "intent_not_found",
				"parsed_reference": parsedRef,
				"amount":           receipt.Amount.String(),
			}); err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &receipt}
			return nil
		}

		// 3. Determine Case B (late transfer) vs Case A (valid match) vs Case C (mismatch / already paid).
		isExpiredOrCancelled := intent.Status == domain.PaymentIntentStatusExpired ||
			intent.Status == domain.PaymentIntentStatusCancelled ||
			(intent.Status == domain.PaymentIntentStatusAwaitingBankTransfer && !intent.ExpiresAt.After(now))

		if isExpiredOrCancelled {
			// If intent was awaiting_bank_transfer but already past expires_at, expire it and release any old wallet hold first.
			if intent.Status == domain.PaymentIntentStatusAwaitingBankTransfer {
				updatedIntent, err := s.cancelOrExpireIntentLocked(txCtx, *intent, domain.PaymentIntentStatusExpired, domain.WalletHoldStatusExpired, nil, "expired before late sepay transfer", now)
				if err != nil {
					return err
				}
				intent = &updatedIntent
			}
			finalReceipt, err := s.creditLateTransferLocked(txCtx, receipt, *intent, now)
			if err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &finalReceipt}
			return nil
		}

		// Case C: Already paid or failed, OR amount does not match intent.BankAmount -> unmatched.
		if intent.Status != domain.PaymentIntentStatusAwaitingBankTransfer || !payload.TransferAmount.Equal(intent.BankAmount) {
			iid := intent.ID
			updatedReceipt, err := s.repo.UpdateBankReceiptOutcome(txCtx, receipt.ID, domain.BankReceiptStatusUnmatched, &iid, nil)
			if err != nil {
				return err
			}
			if err := s.recordReceiptAudit(txCtx, updatedReceipt, "sepay.receipt_unmatched", map[string]any{
				"reason":          "amount_or_status_mismatch",
				"intent_id":       intent.ID.String(),
				"intent_status":   string(intent.Status),
				"expected_amount": intent.BankAmount.String(),
				"received_amount": payload.TransferAmount.String(),
			}); err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &updatedReceipt}
			return nil
		}

		// Case A: Intent is awaiting_bank_transfer, not expired, and amount == intent.BankAmount.
		// Verify target bookings are still pending; if already expired/cancelled, treat as Case B (late transfer).
		target, err := s.bookings.GetPayableTarget(txCtx, intent.BookingID, intent.BookingGroupID)
		if err != nil {
			return err
		}
		pendingChildren := make([]bookingapp.Booking, 0, len(target.ChildBookings))
		pendingTotal := decimal.Zero
		for _, child := range target.ChildBookings {
			if child.Status == "pending" {
				pendingChildren = append(pendingChildren, child)
				pendingTotal = pendingTotal.Add(child.TotalAmount)
			}
		}
		if len(pendingChildren) == 0 || !pendingTotal.Equal(intent.TotalAmount) {
			updatedIntent, err := s.cancelOrExpireIntentLocked(txCtx, *intent, domain.PaymentIntentStatusExpired, domain.WalletHoldStatusExpired, nil, "booking no longer pending on sepay arrival", now)
			if err != nil {
				return err
			}
			finalReceipt, err := s.creditLateTransferLocked(txCtx, receipt, updatedIntent, now)
			if err != nil {
				return err
			}
			result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &finalReceipt}
			return nil
		}

		// Sort pending children deterministically by UUID before allocating and confirming.
		sort.Slice(pendingChildren, func(i, j int) bool {
			return pendingChildren[i].ID.String() < pendingChildren[j].ID.String()
		})

		paymentSources := buildPaymentSources(intent.WalletAmount, intent.BankAmount)
		bookingIDs := make([]uuid.UUID, 0, len(pendingChildren))
		for _, child := range pendingChildren {
			bookingIDs = append(bookingIDs, child.ID)
		}

		var (
			matchedReceipt   domain.BankReceipt
			promoFailureCode string
			splitHoldMissing bool
		)

		settleErr := db.WithinSavepoint(txCtx, func(spCtx context.Context) error {
			// Capture active wallet hold if this is a split payment intent.
			var captureLedgerID *uuid.UUID
			if intent.WalletAmount.GreaterThan(decimal.Zero) {
				hold, err := s.repo.GetWalletHoldByIntentIDForUpdate(spCtx, intent.ID)
				if err != nil {
					return err
				}
				if hold == nil || hold.Status != domain.WalletHoldStatusActive {
					splitHoldMissing = true
					return errAbortSavepoint
				}
				w, err := s.repo.GetWalletByIDForUpdate(spCtx, hold.WalletID)
				if err != nil {
					return err
				}
				newHeld := w.HeldBalance.Sub(hold.Amount)
				updatedWallet, err := s.repo.UpdateWalletBalances(spCtx, w.ID, w.AvailableBalance, newHeld, now)
				if err != nil {
					return err
				}
				if _, err := s.repo.UpdateWalletHoldStatus(spCtx, hold.ID, domain.WalletHoldStatusCaptured, now); err != nil {
					return err
				}
				iid := intent.ID
				captureEntry, err := s.repo.InsertWalletLedgerEntry(spCtx, domain.LedgerEntry{
					ID:             s.ids.NewUUID(),
					WalletID:       w.ID,
					EntryType:      domain.LedgerEntryPaymentCaptured,
					Amount:         hold.Amount,
					AvailableAfter: updatedWallet.AvailableBalance,
					HeldAfter:      updatedWallet.HeldBalance,
					ReferenceType:  "payment_intent",
					ReferenceID:    &iid,
					IdempotencyKey: "pi_capture:" + intent.ID.String(),
					Note:           "wallet hold captured on sepay settlement",
					CreatedAt:      now,
				})
				if err != nil {
					return err
				}
				cid := captureEntry.ID
				captureLedgerID = &cid
			}

			// Mark intent paid and bank receipt matched.
			if _, err := s.repo.UpdatePaymentIntentStatus(spCtx, intent.ID, domain.PaymentIntentStatusPaid, now); err != nil {
				return err
			}
			iid := intent.ID
			mr, err := s.repo.UpdateBankReceiptOutcome(spCtx, receipt.ID, domain.BankReceiptStatusMatched, &iid, nil)
			if err != nil {
				return err
			}
			matchedReceipt = mr

			// Allocate walletAmount + bankAmount across child bookings so each child's allocations sum to child.TotalAmount.
			remainingWallet := intent.WalletAmount
			rid := matchedReceipt.ID
			for _, child := range pendingChildren {
				walletPart := decimal.Zero
				if remainingWallet.GreaterThan(decimal.Zero) {
					if remainingWallet.GreaterThanOrEqual(child.TotalAmount) {
						walletPart = child.TotalAmount
					} else {
						walletPart = remainingWallet
					}
					remainingWallet = remainingWallet.Sub(walletPart)
					if _, err := s.repo.InsertPaymentAllocation(spCtx, domain.PaymentAllocation{
						ID:                  s.ids.NewUUID(),
						PaymentIntentID:     intent.ID,
						BookingID:           child.ID,
						WalletLedgerEntryID: captureLedgerID,
						Amount:              walletPart,
						Source:              domain.AllocationSourceWallet,
						SettledAt:           now,
					}); err != nil {
						return err
					}
				}

				sepayPart := child.TotalAmount.Sub(walletPart)
				if sepayPart.GreaterThan(decimal.Zero) {
					if _, err := s.repo.InsertPaymentAllocation(spCtx, domain.PaymentAllocation{
						ID:              s.ids.NewUUID(),
						PaymentIntentID: intent.ID,
						BookingID:       child.ID,
						BankReceiptID:   &rid,
						Amount:          sepayPart,
						Source:          domain.AllocationSourceSepay,
						SettledAt:       now,
					}); err != nil {
						return err
					}
				}
			}

			// Confirm all target bookings + recompute group status + enqueue booking.confirmed outbox event.
			if _, err := s.bookings.ConfirmPaidBookings(spCtx, bookingIDs, nil, "paid_via_sepay"); err != nil {
				return err
			}

			// Consume promotion slot LAST (atomic check+increment). If exhausted/expired/customer-limit/invalid,
			// roll back the savepoint so the outer TX can credit wallet, fail intent, and cancel booking immediately.
			if s.promotions != nil && intent.PromotionApplicationID != nil {
				if _, err := s.promotions.ConsumeRoomPromotionLocked(spCtx, target, paymentSources, now); err != nil {
					if appErr, ok := apperror.As(err); ok {
						promoFailureCode = appErr.Code
						return errAbortSavepoint
					}
					return err
				}
			}
			return nil
		})

		if settleErr != nil {
			if splitHoldMissing {
				finalReceipt, err := s.creditLateTransferLocked(txCtx, receipt, *intent, now)
				if err != nil {
					return err
				}
				result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &finalReceipt}
				return nil
			}
			if promoFailureCode != "" {
				// Release active wallet hold (if split payment) without changing intent status yet.
				if err := s.releaseActiveWalletHoldLocked(txCtx, intent.ID, "released due to "+promoFailureCode, now); err != nil {
					return err
				}
				failedIntent, err := s.repo.FailPaymentIntent(txCtx, intent.ID, promoFailureCode, now)
				if err != nil {
					return err
				}
				if s.promotions != nil {
					if err := s.promotions.ReleaseRoomPromotionLocked(txCtx, intent.BookingID, intent.BookingGroupID, now); err != nil {
						return err
					}
				}
				// Credit full transferred bank amount to customer wallet (via capWalletCredit + audit + email).
				finalReceipt, err := s.creditLateTransferLocked(txCtx, receipt, failedIntent, now)
				if err != nil {
					return err
				}
				// Immediately cancel booking(s) and release rooms so customer can re-book.
				if err := s.bookings.CancelPendingBookingsForSystem(txCtx, bookingIDs, promoFailureCode); err != nil {
					return err
				}
				result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &finalReceipt}
				return nil
			}
			return settleErr
		}

		if err := s.recordReceiptAudit(txCtx, matchedReceipt, "sepay.receipt_matched", map[string]any{
			"intent_id":     intent.ID.String(),
			"wallet_amount": intent.WalletAmount.String(),
			"bank_amount":   intent.BankAmount.String(),
			"bookings":      len(bookingIDs),
		}); err != nil {
			return err
		}

		result = SePayWebhookResult{Success: true, Duplicate: false, Receipt: &matchedReceipt}
		return nil
	})
	return result, err
}

var errAbortSavepoint = fmt.Errorf("abort savepoint")

func (s *Service) releaseActiveWalletHoldLocked(ctx context.Context, intentID uuid.UUID, note string, now time.Time) error {
	hold, err := s.repo.GetWalletHoldByIntentIDForUpdate(ctx, intentID)
	if err != nil || hold == nil || hold.Status != domain.WalletHoldStatusActive {
		return err
	}
	w, err := s.repo.GetWalletByIDForUpdate(ctx, hold.WalletID)
	if err != nil {
		return err
	}
	newHeld := w.HeldBalance.Sub(hold.Amount)
	newAvail := w.AvailableBalance.Add(hold.Amount)
	updatedWallet, err := s.repo.UpdateWalletBalances(ctx, w.ID, newAvail, newHeld, now)
	if err != nil {
		return err
	}
	if _, err := s.repo.UpdateWalletHoldStatus(ctx, hold.ID, domain.WalletHoldStatusReleased, now); err != nil {
		return err
	}
	iid := intentID
	_, err = s.repo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
		ID:             s.ids.NewUUID(),
		WalletID:       w.ID,
		EntryType:      domain.LedgerEntryHoldReleased,
		Amount:         hold.Amount,
		AvailableAfter: updatedWallet.AvailableBalance,
		HeldAfter:      updatedWallet.HeldBalance,
		ReferenceType:  "payment_intent",
		ReferenceID:    &iid,
		IdempotencyKey: "pi_release:" + intentID.String(),
		Note:           note,
		CreatedAt:      now,
	})
	return err
}

func (s *Service) creditLateTransferLocked(ctx context.Context, receipt domain.BankReceipt, intent domain.PaymentIntent, now time.Time) (domain.BankReceipt, error) {
	ts := now
	if ts.IsZero() {
		ts = s.clk.Now()
	}
	if _, err := s.EnsureWallet(ctx, intent.CustomerID); err != nil {
		return domain.BankReceipt{}, err
	}
	w, err := s.repo.GetWalletByCustomerIDForUpdate(ctx, intent.CustomerID)
	if err != nil {
		return domain.BankReceipt{}, err
	}

	actualCredit, capped := domain.ComputeCappedCredit(w.AvailableBalance, w.HeldBalance, receipt.Amount)
	lateNote := fmt.Sprintf("late transfer for %s credited to customer wallet", intent.BankReference)
	if capped {
		lateNote += fmt.Sprintf(" [capped to max wallet balance; received %s]", receipt.Amount.String())
	}

	updatedWallet := w
	if actualCredit.GreaterThan(decimal.Zero) {
		newAvail := w.AvailableBalance.Add(actualCredit)
		var err error
		updatedWallet, err = s.repo.UpdateWalletBalances(ctx, w.ID, newAvail, w.HeldBalance, ts)
		if err != nil {
			return domain.BankReceipt{}, err
		}

		rid := receipt.ID
		if _, err := s.repo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntryLateTransferCredit,
			Amount:         actualCredit,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "bank_receipt",
			ReferenceID:    &rid,
			IdempotencyKey: "sepay_late:" + receipt.ProviderTxID,
			Note:           lateNote,
			CreatedAt:      ts,
		}); err != nil {
			return domain.BankReceipt{}, err
		}
	}

	iid := intent.ID
	cid := intent.CustomerID
	updatedReceipt, err := s.repo.UpdateBankReceiptOutcome(ctx, receipt.ID, domain.BankReceiptStatusLateCreditedWallet, &iid, &cid)
	if err != nil {
		return domain.BankReceipt{}, err
	}

	if err := s.recordReceiptAudit(ctx, updatedReceipt, "sepay.late_transfer_credited", map[string]any{
		"intent_id":         intent.ID.String(),
		"customer_id":       intent.CustomerID.String(),
		"amount":            receipt.Amount.String(),
		"available_balance": updatedWallet.AvailableBalance.String(),
	}); err != nil {
		return domain.BankReceipt{}, err
	}

	if s.outbox != nil {
		email := ""
		displayName := ""
		if cust, err := s.customers.GetCustomerByID(ctx, intent.CustomerID); err == nil {
			email = cust.Email
			displayName = cust.FullName
		}
		payloadBytes, _ := json.Marshal(map[string]any{
			"email":       email,
			"displayName": displayName,
			"subject":     "Thông báo cộng ví từ giao dịch chuyển khoản trễ",
			"summary":     fmt.Sprintf("Giao dịch chuyển khoản %s (%s %s) đến sau khi yêu cầu thanh toán hết hạn đã được cộng toàn bộ vào ví của bạn.", receipt.Amount.String(), receipt.Currency, intent.BankReference),
			"customerId":  intent.CustomerID.String(),
			"receiptId":   updatedReceipt.ID.String(),
			"amount":      receipt.Amount.String(),
		})
		if err := s.outbox.Enqueue(ctx, auditapp.OutboxEvent{
			AggregateType: "bank_receipt",
			AggregateID:   updatedReceipt.ID,
			EventType:     EventPaymentLateCredited,
			Payload:       payloadBytes,
		}); err != nil {
			return domain.BankReceipt{}, err
		}
	}

	return updatedReceipt, nil
}

func (s *Service) handleSePayTopupLocked(
	ctx context.Context,
	receipt domain.BankReceipt,
	parsedRef string,
	transferAmount decimal.Decimal,
	now time.Time,
) (domain.BankReceipt, error) {
	topup, err := s.repo.GetTopupIntentByBankReferenceForUpdate(ctx, parsedRef)
	if err != nil {
		return domain.BankReceipt{}, err
	}
	if topup == nil {
		if err := s.recordReceiptAudit(ctx, receipt, "sepay.receipt_unmatched", map[string]any{
			"reason":           "topup_intent_not_found",
			"parsed_reference": parsedRef,
			"amount":           receipt.Amount.String(),
		}); err != nil {
			return domain.BankReceipt{}, err
		}
		return receipt, nil
	}

	// Expire overdue awaiting_bank_transfer intent and route late transfer to unmatched for manual reconciliation.
	if topup.Status == domain.TopupIntentStatusAwaitingBankTransfer && !topup.ExpiresAt.After(now) {
		updatedTopup, err := s.repo.UpdateTopupIntentStatus(ctx, topup.ID, domain.TopupIntentStatusExpired, decimal.Zero, now)
		if err != nil {
			return domain.BankReceipt{}, err
		}
		topup = &updatedTopup
	}

	if topup.Status != domain.TopupIntentStatusAwaitingBankTransfer {
		tid := topup.ID
		updatedReceipt, err := s.repo.UpdateBankReceiptTopupOutcome(ctx, receipt.ID, domain.BankReceiptStatusUnmatched, &tid, nil)
		if err != nil {
			return domain.BankReceipt{}, err
		}
		if err := s.recordReceiptAudit(ctx, updatedReceipt, "sepay.receipt_unmatched", map[string]any{
			"reason":          "topup_intent_not_active",
			"topup_intent_id": topup.ID.String(),
			"topup_status":    string(topup.Status),
			"received_amount": transferAmount.String(),
		}); err != nil {
			return domain.BankReceipt{}, err
		}
		return updatedReceipt, nil
	}

	// Enforce minimum real transfer amount (2,000 VND); below minimum -> unmatched for manual review.
	if transferAmount.LessThan(domain.MinRealDepositAmount) {
		tid := topup.ID
		updatedReceipt, err := s.repo.UpdateBankReceiptTopupOutcome(ctx, receipt.ID, domain.BankReceiptStatusUnmatched, &tid, nil)
		if err != nil {
			return domain.BankReceipt{}, err
		}
		if err := s.recordReceiptAudit(ctx, updatedReceipt, "sepay.receipt_unmatched", map[string]any{
			"reason":          "below_min_real_deposit",
			"topup_intent_id": topup.ID.String(),
			"min_amount":      domain.MinRealDepositAmount.String(),
			"received_amount": transferAmount.String(),
		}); err != nil {
			return domain.BankReceipt{}, err
		}
		return updatedReceipt, nil
	}

	// Flexible credit using snapshotted multiplier: rawCredit = transferAmount * topup.DepositMultiplier,
	// capped to MaxWalletBalance (numeric(14,2)) to prevent DB overflow.
	if _, err := s.EnsureWallet(ctx, topup.CustomerID); err != nil {
		return domain.BankReceipt{}, err
	}
	w, err := s.repo.GetWalletByCustomerIDForUpdate(ctx, topup.CustomerID)
	if err != nil {
		return domain.BankReceipt{}, err
	}

	rawCredit := transferAmount.Mul(decimal.NewFromInt(int64(topup.DepositMultiplier)))
	actualCredit, capped := domain.ComputeCappedCredit(w.AvailableBalance, w.HeldBalance, rawCredit)
	note := fmt.Sprintf("SePay top-up %s (%s VND × %d)", topup.BankReference, transferAmount.StringFixed(0), topup.DepositMultiplier)
	if capped {
		note += fmt.Sprintf(" [capped to max wallet balance; raw %s]", rawCredit.String())
	}

	updatedWallet := w
	if actualCredit.GreaterThan(decimal.Zero) {
		newAvail := w.AvailableBalance.Add(actualCredit)
		updatedWallet, err = s.repo.UpdateWalletBalances(ctx, w.ID, newAvail, w.HeldBalance, now)
		if err != nil {
			return domain.BankReceipt{}, err
		}

		tid := topup.ID
		if _, err := s.repo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
			ID:             s.ids.NewUUID(),
			WalletID:       w.ID,
			EntryType:      domain.LedgerEntrySepayDeposit,
			Amount:         actualCredit,
			AvailableAfter: updatedWallet.AvailableBalance,
			HeldAfter:      updatedWallet.HeldBalance,
			ReferenceType:  "wallet_topup_intent",
			ReferenceID:    &tid,
			IdempotencyKey: "sepay_topup:" + receipt.ProviderTxID,
			Note:           note,
			CreatedAt:      now,
		}); err != nil {
			return domain.BankReceipt{}, err
		}
	}

	if _, err := s.repo.UpdateTopupIntentStatus(ctx, topup.ID, domain.TopupIntentStatusPaid, actualCredit, now); err != nil {
		return domain.BankReceipt{}, err
	}

	tid := topup.ID
	cid := topup.CustomerID
	updatedReceipt, err := s.repo.UpdateBankReceiptTopupOutcome(ctx, receipt.ID, domain.BankReceiptStatusMatched, &tid, &cid)
	if err != nil {
		return domain.BankReceipt{}, err
	}

	if err := s.recordReceiptAudit(ctx, updatedReceipt, "sepay.topup_credited", map[string]any{
		"topup_intent_id":    topup.ID.String(),
		"customer_id":        topup.CustomerID.String(),
		"transfer_amount":    transferAmount.String(),
		"deposit_multiplier": topup.DepositMultiplier,
		"credited_amount":    actualCredit.String(),
		"capped":             capped,
		"available_balance":  updatedWallet.AvailableBalance.String(),
	}); err != nil {
		return domain.BankReceipt{}, err
	}
	return updatedReceipt, nil
}

func (s *Service) recordReceiptAudit(ctx context.Context, receipt domain.BankReceipt, action string, after map[string]any) error {
	if s.audit == nil {
		return nil
	}
	rid := receipt.ID
	after["provider_tx_id"] = receipt.ProviderTxID
	after["status"] = string(receipt.Status)
	return s.audit.Record(ctx, auditapp.AuditEntry{
		Action:        action,
		ResourceType:  "bank_receipt",
		ResourceID:    &rid,
		RequestID:     platformhttp.RequestIDUUIDFromContext(ctx),
		CorrelationID: platformhttp.CorrelationIDUUIDFromContext(ctx),
		AfterData:     after,
	})
}
