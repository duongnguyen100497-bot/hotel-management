package domain

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// LedgerEntryType enumerates append-only wallet_ledger_entries.entry_type values.
type LedgerEntryType string

const (
	LedgerEntryManualDeposit      LedgerEntryType = "manual_deposit"
	LedgerEntrySepayDeposit       LedgerEntryType = "sepay_deposit"
	LedgerEntryLateTransferCredit LedgerEntryType = "late_transfer_credit"
	LedgerEntryWithdrawalDemo     LedgerEntryType = "withdrawal_demo"
	LedgerEntryHoldReserved       LedgerEntryType = "hold_reserved"
	LedgerEntryHoldReleased       LedgerEntryType = "hold_released"
	LedgerEntryPaymentCaptured    LedgerEntryType = "payment_captured"
	LedgerEntryRefundCredited     LedgerEntryType = "refund_credited"
	LedgerEntryInvoicePayment     LedgerEntryType = "invoice_payment"
)

// IsValidLedgerEntryType checks whether t is a canonical wallet_ledger_entries.entry_type.
func IsValidLedgerEntryType(t LedgerEntryType) bool {
	switch t {
	case LedgerEntryManualDeposit,
		LedgerEntrySepayDeposit,
		LedgerEntryLateTransferCredit,
		LedgerEntryWithdrawalDemo,
		LedgerEntryHoldReserved,
		LedgerEntryHoldReleased,
		LedgerEntryPaymentCaptured,
		LedgerEntryRefundCredited,
		LedgerEntryInvoicePayment:
		return true
	default:
		return false
	}
}

// WalletHoldStatus enumerates wallet_holds.status values.
type WalletHoldStatus string

const (
	WalletHoldStatusActive   WalletHoldStatus = "active"
	WalletHoldStatusCaptured WalletHoldStatus = "captured"
	WalletHoldStatusReleased WalletHoldStatus = "released"
	WalletHoldStatusExpired  WalletHoldStatus = "expired"
)

// PaymentIntentStatus enumerates payment_intents.status values.
type PaymentIntentStatus string

const (
	PaymentIntentStatusCreated              PaymentIntentStatus = "created"
	PaymentIntentStatusAwaitingBankTransfer PaymentIntentStatus = "awaiting_bank_transfer"
	PaymentIntentStatusPaid                 PaymentIntentStatus = "paid"
	PaymentIntentStatusExpired              PaymentIntentStatus = "expired"
	PaymentIntentStatusCancelled            PaymentIntentStatus = "cancelled"
	PaymentIntentStatusFailed               PaymentIntentStatus = "failed"
)

// BankReceiptStatus enumerates bank_receipts.status values.
type BankReceiptStatus string

const (
	BankReceiptStatusMatched            BankReceiptStatus = "matched"
	BankReceiptStatusLateCreditedWallet BankReceiptStatus = "late_credited_wallet"
	BankReceiptStatusUnmatched          BankReceiptStatus = "unmatched"
	BankReceiptStatusRejected           BankReceiptStatus = "rejected"
	BankReceiptStatusReconciled         BankReceiptStatus = "reconciled"
)

// IsValidBankReceiptStatus checks whether s is a canonical bank_receipts.status.
func IsValidBankReceiptStatus(s BankReceiptStatus) bool {
	switch s {
	case BankReceiptStatusMatched,
		BankReceiptStatusLateCreditedWallet,
		BankReceiptStatusUnmatched,
		BankReceiptStatusRejected,
		BankReceiptStatusReconciled:
		return true
	default:
		return false
	}
}

// AllocationSource enumerates payment_allocations.source values.
type AllocationSource string

const (
	AllocationSourceWallet AllocationSource = "wallet"
	AllocationSourceSepay  AllocationSource = "sepay"
)

// RefundTriggerType enumerates refunds.trigger_type values.
type RefundTriggerType string

const (
	RefundTriggerAutoFreeCancel RefundTriggerType = "auto_free_cancel"
	RefundTriggerStaffManual    RefundTriggerType = "staff_manual"
)

// Wallet represents a customer's internal wallet balance state.
type Wallet struct {
	ID               uuid.UUID       `json:"id"`
	CustomerID       uuid.UUID       `json:"customerId"`
	AvailableBalance decimal.Decimal `json:"availableBalance"`
	HeldBalance      decimal.Decimal `json:"heldBalance"`
	Currency         string          `json:"currency"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
	Version          int             `json:"version"`
}

// LedgerEntry represents an immutable append-only wallet balance change.
type LedgerEntry struct {
	ID             uuid.UUID       `json:"id"`
	WalletID       uuid.UUID       `json:"walletId"`
	EntryType      LedgerEntryType `json:"entryType"`
	Amount         decimal.Decimal `json:"amount"`
	AvailableAfter decimal.Decimal `json:"availableAfter"`
	HeldAfter      decimal.Decimal `json:"heldAfter"`
	ReferenceType  string          `json:"referenceType,omitempty"`
	ReferenceID    *uuid.UUID      `json:"referenceId,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey"`
	Note           string          `json:"note,omitempty"`
	CreatedBy      *uuid.UUID      `json:"createdBy,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
}

// WalletHold represents funds reserved from available_balance into held_balance for a split payment intent.
type WalletHold struct {
	ID              uuid.UUID        `json:"id"`
	WalletID        uuid.UUID        `json:"walletId"`
	PaymentIntentID uuid.UUID        `json:"paymentIntentId"`
	Amount          decimal.Decimal  `json:"amount"`
	Status          WalletHoldStatus `json:"status"`
	ExpiresAt       time.Time        `json:"expiresAt"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

// PaymentIntent represents a single or group booking payment request.
type PaymentIntent struct {
	ID               uuid.UUID           `json:"id"`
	CustomerID       uuid.UUID           `json:"customerId"`
	BookingID        *uuid.UUID          `json:"bookingId,omitempty"`
	BookingGroupID   *uuid.UUID          `json:"bookingGroupId,omitempty"`
	TotalAmount      decimal.Decimal     `json:"totalAmount"`
	WalletAmount     decimal.Decimal     `json:"walletAmount"`
	BankAmount       decimal.Decimal     `json:"bankAmount"`
	Currency         string              `json:"currency"`
	BankReference    string              `json:"bankReference,omitempty"`
	ReceivingAccount string              `json:"receivingAccount,omitempty"`
	BankCode         string              `json:"bankCode,omitempty"`
	AccountName      string              `json:"accountName,omitempty"`
	Status                 PaymentIntentStatus `json:"status"`
	PromotionApplicationID *uuid.UUID          `json:"promotionApplicationId,omitempty"`
	FailureCode            string              `json:"failureCode,omitempty"`
	ExpiresAt              time.Time           `json:"expiresAt"`
	IdempotencyKey   string              `json:"idempotencyKey"`
	CreatedAt        time.Time           `json:"createdAt"`
	UpdatedAt        time.Time           `json:"updatedAt"`
	Version          int                 `json:"version"`
}

// BankReceipt represents an incoming bank transfer webhook record from SePay.
type BankReceipt struct {
	ID                     uuid.UUID         `json:"id"`
	Provider               string            `json:"provider"`
	ProviderTxID           string            `json:"providerTxId"`
	ReceivingAccount       string            `json:"receivingAccount"`
	Amount                 decimal.Decimal   `json:"amount"`
	Currency               string            `json:"currency"`
	ParsedReference        string            `json:"parsedReference,omitempty"`
	TransferContent        string            `json:"transferContent,omitempty"`
	RawPayloadHash         []byte            `json:"-"`
	Status                 BankReceiptStatus `json:"status"`
	MatchedPaymentIntentID *uuid.UUID        `json:"matchedPaymentIntentId,omitempty"`
	MatchedTopupIntentID   *uuid.UUID        `json:"matchedTopupIntentId,omitempty"`
	CreditedCustomerID     *uuid.UUID        `json:"creditedCustomerId,omitempty"`
	ReceivedAt             time.Time         `json:"receivedAt"`
	ReconciledBy           *uuid.UUID        `json:"reconciledBy,omitempty"`
	ReconciledAt           *time.Time        `json:"reconciledAt,omitempty"`
	ReconcileNote          string            `json:"reconcileNote,omitempty"`
}

// PaymentAllocation records how much of a settled payment intent was allocated to a specific child booking.
type PaymentAllocation struct {
	ID                  uuid.UUID        `json:"id"`
	PaymentIntentID     uuid.UUID        `json:"paymentIntentId"`
	BookingID           uuid.UUID        `json:"bookingId"`
	WalletLedgerEntryID *uuid.UUID       `json:"walletLedgerEntryId,omitempty"`
	BankReceiptID       *uuid.UUID       `json:"bankReceiptId,omitempty"`
	Amount              decimal.Decimal  `json:"amount"`
	Source              AllocationSource `json:"source"`
	SettledAt           time.Time        `json:"settledAt"`
}

// Refund represents a booking refund credited back into the customer's wallet.
type Refund struct {
	ID                  uuid.UUID         `json:"id"`
	BookingID           uuid.UUID         `json:"bookingId"`
	CustomerID          uuid.UUID         `json:"customerId"`
	WalletLedgerEntryID uuid.UUID         `json:"walletLedgerEntryId"`
	Amount              decimal.Decimal   `json:"amount"`
	Reason              string            `json:"reason"`
	TriggerType         RefundTriggerType `json:"triggerType"`
	IdempotencyKey      string            `json:"idempotencyKey"`
	CreatedBy           *uuid.UUID        `json:"createdBy,omitempty"`
	CreatedAt           time.Time         `json:"createdAt"`
}

// MaxWalletBalance is the maximum value representable in PostgreSQL numeric(14,2) (999,999,999,999.99 VND).
var MaxWalletBalance = decimal.RequireFromString("999999999999.99")

// MinRealDepositAmount is the minimum real bank transfer amount required for SePay wallet top-ups (2,000 VND).
var MinRealDepositAmount = decimal.NewFromInt(2000)

// ComputeCappedCredit clamps a wallet credit so that available + held never exceeds MaxWalletBalance (numeric(14,2)).
// Returns (actualCredit, wasCapped). If wallet is already at capacity, actualCredit is 0 and wasCapped is true.
func ComputeCappedCredit(available, held, requested decimal.Decimal) (decimal.Decimal, bool) {
	if !requested.GreaterThan(decimal.Zero) {
		return decimal.Zero, false
	}
	headroom := MaxWalletBalance.Sub(available.Add(held))
	if !headroom.GreaterThan(decimal.Zero) {
		return decimal.Zero, true
	}
	if requested.GreaterThan(headroom) {
		return headroom.Truncate(2), true
	}
	return requested.Truncate(2), false
}

// TopupIntentStatus enumerates the lifecycle states of a customer SePay wallet top-up intent.
type TopupIntentStatus string

const (
	TopupIntentStatusAwaitingBankTransfer TopupIntentStatus = "awaiting_bank_transfer"
	TopupIntentStatusPaid                 TopupIntentStatus = "paid"
	TopupIntentStatusExpired              TopupIntentStatus = "expired"
	TopupIntentStatusCancelled            TopupIntentStatus = "cancelled"
)

// WalletTopupIntent represents a customer's SePay wallet deposit request with a snapshotted deposit multiplier.
type WalletTopupIntent struct {
	ID                     uuid.UUID         `json:"id"`
	CustomerID             uuid.UUID         `json:"customerId"`
	RequestedWalletAmount  decimal.Decimal   `json:"requestedWalletAmount"`
	ExpectedTransferAmount decimal.Decimal   `json:"expectedTransferAmount"`
	DepositMultiplier      int               `json:"depositMultiplier"`
	CreditedWalletAmount   decimal.Decimal   `json:"creditedWalletAmount"`
	Currency               string            `json:"currency"`
	BankReference          string            `json:"bankReference"`
	ReceivingAccount       string            `json:"receivingAccount,omitempty"`
	BankCode               string            `json:"bankCode,omitempty"`
	AccountName            string            `json:"accountName,omitempty"`
	Status                 TopupIntentStatus `json:"status"`
	ExpiresAt              time.Time         `json:"expiresAt"`
	IdempotencyKey         string            `json:"idempotencyKey"`
	CreatedAt              time.Time         `json:"createdAt"`
	UpdatedAt              time.Time         `json:"updatedAt"`
	Version                int               `json:"version"`
}

// bankRefPattern matches canonical SePay transfer references generated by the hotel system:
// HMS + 10 uppercase alphanumerics (booking payment) or DEP + 10 uppercase alphanumerics (wallet top-up).
var bankRefPattern = regexp.MustCompile(`(?:HMS|DEP)[A-Z0-9]{10}`)

// ExtractBankReference extracts the canonical HMS or DEP reference from SePay's code or content fields.
func ExtractBankReference(code, content string) string {
	for _, candidate := range []string{code, content} {
		upper := strings.ToUpper(strings.TrimSpace(candidate))
		if m := bankRefPattern.FindString(upper); m != "" {
			return m
		}
	}
	return ""
}

// IsTopupReference reports whether ref is a canonical wallet top-up reference (DEP...).
func IsTopupReference(ref string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(ref)), "DEP")
}
