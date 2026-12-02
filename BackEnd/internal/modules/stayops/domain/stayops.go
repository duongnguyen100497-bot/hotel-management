package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// InvoiceStatus enumerates invoices.status values.
type InvoiceStatus string

const (
	InvoiceStatusIssued        InvoiceStatus = "issued"
	InvoiceStatusPartiallyPaid InvoiceStatus = "partially_paid"
	InvoiceStatusPaid          InvoiceStatus = "paid"
)

// IsValidInvoiceStatus checks whether s is a valid invoice status.
func IsValidInvoiceStatus(s InvoiceStatus) bool {
	switch s {
	case InvoiceStatusIssued, InvoiceStatusPartiallyPaid, InvoiceStatusPaid:
		return true
	default:
		return false
	}
}

// InvoiceLineType enumerates invoice_lines.line_type values.
type InvoiceLineType string

const (
	InvoiceLineTypeRoomCharge    InvoiceLineType = "room_charge"
	InvoiceLineTypeServiceCharge InvoiceLineType = "service_charge"
)

// InvoicePaymentMethod enumerates counter invoice_payments.method values.
type InvoicePaymentMethod string

const (
	InvoicePaymentMethodCash         InvoicePaymentMethod = "cash"
	InvoicePaymentMethodBankTransfer InvoicePaymentMethod = "bank_transfer"
	InvoicePaymentMethodWallet       InvoicePaymentMethod = "wallet"
)

// IsValidInvoicePaymentMethod checks whether m is a valid counter payment method.
func IsValidInvoicePaymentMethod(m InvoicePaymentMethod) bool {
	switch m {
	case InvoicePaymentMethodCash, InvoicePaymentMethodBankTransfer, InvoicePaymentMethodWallet:
		return true
	default:
		return false
	}
}

// Stay represents an active or completed hotel stay linked 1:1 to a booking.
type Stay struct {
	ID           uuid.UUID  `json:"id"`
	BookingID    uuid.UUID  `json:"bookingId"`
	RoomID       uuid.UUID  `json:"roomId"`
	CheckedInAt  time.Time  `json:"checkedInAt"`
	CheckedOutAt *time.Time `json:"checkedOutAt,omitempty"`
	CheckedInBy  uuid.UUID  `json:"checkedInBy"`
	CheckedOutBy *uuid.UUID `json:"checkedOutBy,omitempty"`
	Note         string     `json:"note,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	Version      int        `json:"version"`
}

// ServiceConsumption represents an ancillary service consumed during a stay with immutable price & VAT snapshots.
type ServiceConsumption struct {
	ID                  uuid.UUID       `json:"id"`
	StayID              uuid.UUID       `json:"stayId"`
	ServiceID           *uuid.UUID      `json:"serviceId,omitempty"`
	ServiceNameSnapshot string          `json:"serviceNameSnapshot"`
	UnitPriceSnapshot   decimal.Decimal `json:"unitPriceSnapshot"`
	VatRateID           uuid.UUID       `json:"vatRateId"`
	VatRateSnapshot     decimal.Decimal `json:"vatRateSnapshot"`
	Quantity            decimal.Decimal `json:"quantity"`
	SubtotalAmount      decimal.Decimal `json:"subtotalAmount"`
	VatAmount           decimal.Decimal `json:"vatAmount"`
	TotalAmount         decimal.Decimal `json:"totalAmount"`
	ConsumedAt          time.Time       `json:"consumedAt"`
	AddedBy             uuid.UUID       `json:"addedBy"`
	CreatedAt           time.Time       `json:"createdAt"`
}

// InvoiceLine represents an immutable billing line item on a check-out invoice.
type InvoiceLine struct {
	ID                   uuid.UUID       `json:"id"`
	InvoiceID            uuid.UUID       `json:"invoiceId"`
	LineNo               int             `json:"lineNo"`
	LineType             InvoiceLineType `json:"lineType"`
	Description          string          `json:"description"`
	Quantity             decimal.Decimal `json:"quantity"`
	UnitPrice            decimal.Decimal `json:"unitPrice"`
	VatRate              decimal.Decimal `json:"vatRate"`
	SubtotalAmount       decimal.Decimal `json:"subtotalAmount"`
	DiscountAmount       decimal.Decimal `json:"discountAmount"`
	VatAmount            decimal.Decimal `json:"vatAmount"`
	LineTotal            decimal.Decimal `json:"lineTotal"`
	ServiceConsumptionID *uuid.UUID      `json:"serviceConsumptionId,omitempty"`
}

// InvoicePayment represents an immutable append-only counter payment recorded against an invoice.
type InvoicePayment struct {
	ID                  uuid.UUID            `json:"id"`
	ReferenceCode       string               `json:"referenceCode"`
	InvoiceID           uuid.UUID            `json:"invoiceId"`
	BookingID           uuid.UUID            `json:"bookingId"`
	Method              InvoicePaymentMethod `json:"method"`
	Amount              decimal.Decimal      `json:"amount"`
	Currency            string               `json:"currency"`
	WalletLedgerEntryID *uuid.UUID           `json:"walletLedgerEntryId,omitempty"`
	IdempotencyKey      string               `json:"-"`
	Note                string               `json:"note,omitempty"`
	RecordedBy          uuid.UUID            `json:"recordedBy"`
	RecordedAt          time.Time            `json:"recordedAt"`
}

// Invoice represents an immutable check-out invoice with payment tracking.
type Invoice struct {
	ID                 uuid.UUID       `json:"id"`
	ReferenceCode      string          `json:"referenceCode"`
	BookingID          uuid.UUID       `json:"bookingId"`
	StayID             uuid.UUID       `json:"stayId"`
	CustomerID         uuid.UUID       `json:"customerId"`
	Currency           string          `json:"currency"`
	SubtotalAmount     decimal.Decimal `json:"subtotalAmount"`
	DiscountAmount     decimal.Decimal `json:"discountAmount"`
	VatAmount          decimal.Decimal `json:"vatAmount"`
	TotalAmount        decimal.Decimal `json:"totalAmount"`
	AlreadyPaidAmount  decimal.Decimal `json:"alreadyPaidAmount"`
	RemainingDueAmount decimal.Decimal `json:"remainingDueAmount"`
	Status             InvoiceStatus   `json:"status"`
	IssuedAt           time.Time       `json:"issuedAt"`
	PaidAt             *time.Time      `json:"paidAt,omitempty"`
	CreatedAt          time.Time       `json:"createdAt"`
	UpdatedAt          time.Time       `json:"updatedAt"`
	Version            int             `json:"version"`
}

// GenerateReferenceCode builds a human-readable invoice or payment reference code (e.g. INV-20261201-A1B2C3D4).
func GenerateReferenceCode(prefix string, now time.Time) string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%s-%s-%s", strings.ToUpper(strings.TrimSpace(prefix)), now.UTC().Format("20060102"), strings.ToUpper(hex.EncodeToString(buf)))
}
