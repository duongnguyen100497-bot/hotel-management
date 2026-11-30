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
	Status           PaymentIntentStatus `json:"status"`
	ExpiresAt        time.Time           `json:"expiresAt"`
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

// bankRefPattern matches canonical SePay transfer references generated by the hotel system (HMS + 10 uppercase alphanumerics).
var bankRefPattern = regexp.MustCompile(`HMS[A-Z0-9]{10}`)

// ExtractBankReference extracts the canonical HMS reference from SePay's code or content fields.
func ExtractBankReference(code, content string) string {
	for _, candidate := range []string{code, content} {
		upper := strings.ToUpper(strings.TrimSpace(candidate))
		if m := bankRefPattern.FindString(upper); m != "" {
			return m
		}
	}
	return ""
}
