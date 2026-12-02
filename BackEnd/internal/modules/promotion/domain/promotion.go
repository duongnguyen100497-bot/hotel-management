package domain

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

// Scope defines which billing target a promotion code applies to.
type Scope string

const (
	ScopeRoom    Scope = "ROOM"
	ScopeService Scope = "SERVICE"
)

// DiscountType identifies a registered DiscountStrategy key.
type DiscountType string

const (
	DiscountTypePercentage  DiscountType = "percentage"
	DiscountTypeFixedAmount DiscountType = "fixed_amount"
)

// Status represents the administrative lifecycle of a promotion code.
type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

// ApplicationStatus represents the lifecycle of a promotion applied to a target.
type ApplicationStatus string

const (
	ApplicationStatusApplied  ApplicationStatus = "applied"
	ApplicationStatusConsumed ApplicationStatus = "consumed"
	ApplicationStatusReleased ApplicationStatus = "released"
)

// PaymentSource represents a payment funding source for ROOM promotions.
type PaymentSource string

const (
	PaymentSourceWallet PaymentSource = "wallet"
	PaymentSourceSepay  PaymentSource = "sepay"
)

// ConstraintSpec pairs a registered ConstraintRule kind with its raw JSON parameters.
type ConstraintSpec struct {
	Kind   string          `json:"kind"`
	Params json.RawMessage `json:"params"`
}

// PromotionCode is the aggregate root for an admin-managed promotion code.
type PromotionCode struct {
	ID                 uuid.UUID        `json:"id"`
	Code               string           `json:"code"`
	Scope              Scope            `json:"scope"`
	Description        string           `json:"description"`
	DiscountType       DiscountType     `json:"discountType"`
	DiscountParams     json.RawMessage  `json:"discountParams"`
	Constraints        []ConstraintSpec `json:"constraints"`
	ValidFrom          time.Time        `json:"validFrom"`
	ValidUntil         time.Time        `json:"validUntil"`
	MaxUses            *int             `json:"maxUses,omitempty"`
	MaxUsesPerCustomer *int             `json:"maxUsesPerCustomer,omitempty"`
	UsedCount          int              `json:"usedCount"`
	Remaining          *int             `json:"remaining,omitempty"`
	Status             Status           `json:"status"`
	CreatedBy          uuid.UUID        `json:"createdBy"`
	CreatedAt          time.Time        `json:"createdAt"`
	UpdatedAt          time.Time        `json:"updatedAt"`
	Version            int              `json:"version"`
}

// PopulateRemaining computes Remaining = max(0, *MaxUses - UsedCount) when MaxUses is set.
func (p *PromotionCode) PopulateRemaining() {
	if p.MaxUses == nil {
		p.Remaining = nil
		return
	}
	rem := *p.MaxUses - p.UsedCount
	if rem < 0 {
		rem = 0
	}
	p.Remaining = &rem
}

// PromotionApplication tracks a promotion code attached to or consumed by a booking, group, or invoice.
type PromotionApplication struct {
	ID               uuid.UUID         `json:"id"`
	PromotionID      uuid.UUID         `json:"promotionId"`
	CustomerID       uuid.UUID         `json:"customerId"`
	Scope            Scope             `json:"scope"`
	BookingID        *uuid.UUID        `json:"bookingId,omitempty"`
	BookingGroupID   *uuid.UUID        `json:"bookingGroupId,omitempty"`
	InvoiceID        *uuid.UUID        `json:"invoiceId,omitempty"`
	Status           ApplicationStatus `json:"status"`
	OriginalSubtotal decimal.Decimal   `json:"originalSubtotal"`
	DiscountAmount   decimal.Decimal   `json:"discountAmount"`
	RuleSnapshot     json.RawMessage   `json:"ruleSnapshot"`
	ConsumedAt       *time.Time        `json:"consumedAt,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

// RuleSnapshot captures the promotion configuration at application time so future edits
// cannot silently alter existing bookings or invoices.
type RuleSnapshot struct {
	Code           string           `json:"code"`
	Scope          Scope            `json:"scope"`
	DiscountType   DiscountType     `json:"discountType"`
	DiscountParams json.RawMessage  `json:"discountParams"`
	Constraints    []ConstraintSpec `json:"constraints"`
	ValidFrom      time.Time        `json:"validFrom"`
	ValidUntil     time.Time        `json:"validUntil"`
}

// BuildRuleSnapshot serializes a PromotionCode's rule fields to JSON.
func BuildRuleSnapshot(p PromotionCode) json.RawMessage {
	snap := RuleSnapshot{
		Code:           p.Code,
		Scope:          p.Scope,
		DiscountType:   p.DiscountType,
		DiscountParams: p.DiscountParams,
		Constraints:    p.Constraints,
		ValidFrom:      p.ValidFrom,
		ValidUntil:     p.ValidUntil,
	}
	b, _ := json.Marshal(snap)
	return b
}

var promoCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{2,31}$`)

// NormalizeCode uppercases and trims a promotion code.
func NormalizeCode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// ValidateCode checks that a normalized promotion code matches the allowed pattern.
func ValidateCode(code string) *apperror.FieldError {
	if !promoCodePattern.MatchString(code) {
		return &apperror.FieldError{
			Field:   "code",
			Message: "must be 3..32 uppercase alphanumeric characters with optional _ or -",
		}
	}
	return nil
}

// IsValidScope checks whether s is ROOM or SERVICE.
func IsValidScope(s Scope) bool {
	return s == ScopeRoom || s == ScopeService
}

// AllocateDiscountProportionally distributes totalDiscount across bases using the
// largest-remainder method on whole VND units (scale 0).
// Invariants:
//   - len(result) == len(bases)
//   - 0 <= result[i] <= bases[i] for all i
//   - sum(result) == min(totalDiscount, sum(bases))
func AllocateDiscountProportionally(totalDiscount decimal.Decimal, bases []decimal.Decimal) []decimal.Decimal {
	n := len(bases)
	out := make([]decimal.Decimal, n)
	if n == 0 || !totalDiscount.GreaterThan(decimal.Zero) {
		return out
	}

	totalBase := decimal.Zero
	for _, b := range bases {
		if b.GreaterThan(decimal.Zero) {
			totalBase = totalBase.Add(b)
		}
	}
	if !totalBase.GreaterThan(decimal.Zero) {
		return out
	}

	target := totalDiscount.Round(0)
	if target.GreaterThan(totalBase) {
		target = totalBase.Round(0)
	}

	type share struct {
		idx       int
		floorVal  decimal.Decimal
		remainder decimal.Decimal
		cap       decimal.Decimal
	}
	shares := make([]share, n)
	allocated := decimal.Zero
	for i, b := range bases {
		if !b.GreaterThan(decimal.Zero) {
			shares[i] = share{idx: i, floorVal: decimal.Zero, remainder: decimal.Zero, cap: decimal.Zero}
			continue
		}
		// exact = target * b / totalBase
		exact := target.Mul(b).Div(totalBase)
		fl := exact.Floor()
		if fl.GreaterThan(b) {
			fl = b.Floor()
		}
		rem := exact.Sub(fl)
		shares[i] = share{idx: i, floorVal: fl, remainder: rem, cap: b}
		out[i] = fl
		allocated = allocated.Add(fl)
	}

	leftover := target.Sub(allocated).IntPart()
	if leftover > 0 {
		sort.SliceStable(shares, func(i, j int) bool {
			cmp := shares[i].remainder.Cmp(shares[j].remainder)
			if cmp != 0 {
				return cmp > 0
			}
			return shares[i].idx < shares[j].idx
		})
		one := decimal.NewFromInt(1)
		for leftover > 0 {
			progressed := false
			for _, sh := range shares {
				if leftover == 0 {
					break
				}
				if out[sh.idx].Add(one).LessThanOrEqual(sh.cap) {
					out[sh.idx] = out[sh.idx].Add(one)
					leftover--
					progressed = true
				}
			}
			if !progressed {
				break
			}
		}
	}

	return out
}
