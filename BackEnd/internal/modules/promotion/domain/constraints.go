package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

const (
	ConstraintKindValidityWindow = "validity_window"
	ConstraintKindStayDateRange  = "stay_date_range"
	ConstraintKindMinAmount      = "min_amount"
	ConstraintKindPaymentSource  = "payment_source"
)

// ValidityWindowParams configures an optional explicit ValidityWindowRule constraint.
type ValidityWindowParams struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

// ValidityWindowRule checks that ec.Now falls within [From, Until].
type ValidityWindowRule struct{}

func (ValidityWindowRule) Kind() string { return ConstraintKindValidityWindow }

func (ValidityWindowRule) ValidateParams(raw json.RawMessage) error {
	var p ValidityWindowParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid validity_window params: %w", err)
	}
	if p.From.IsZero() || p.Until.IsZero() || !p.From.Before(p.Until) {
		return fmt.Errorf("from must be strictly before until")
	}
	return nil
}

func (ValidityWindowRule) Evaluate(raw json.RawMessage, ec EvalContext) *Violation {
	var p ValidityWindowParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return &Violation{Rule: ConstraintKindValidityWindow, Code: apperror.CodePromotionInvalidForContext, Message: "invalid validity window configuration"}
	}
	if ec.Now.Before(p.From) || ec.Now.After(p.Until) {
		return &Violation{
			Rule:    ConstraintKindValidityWindow,
			Code:    apperror.CodePromotionExpired,
			Message: fmt.Sprintf("promotion is only valid between %s and %s", p.From.Format(time.RFC3339), p.Until.Format(time.RFC3339)),
		}
	}
	return nil
}

// StayDateRangeMode controls whether only check-in or the full stay must fall within [From, To].
type StayDateRangeMode string

const (
	StayModeCheckInInRange  StayDateRangeMode = "checkin_in_range"
	StayModeFullStayInRange StayDateRangeMode = "full_stay_in_range"
)

// StayDateRangeParams configures StayDateRangeRule (YYYY-MM-DD inclusive dates).
type StayDateRangeParams struct {
	From string            `json:"from"`
	To   string            `json:"to"`
	Mode StayDateRangeMode `json:"mode,omitempty"`
}

// StayDateRangeRule restricts ROOM promotions to specific stay dates.
type StayDateRangeRule struct{}

func (StayDateRangeRule) Kind() string { return ConstraintKindStayDateRange }

func (StayDateRangeRule) ValidateParams(raw json.RawMessage) error {
	var p StayDateRangeParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid stay_date_range params: %w", err)
	}
	fromDate, err := time.Parse("2006-01-02", p.From)
	if err != nil {
		return fmt.Errorf("from must be YYYY-MM-DD")
	}
	toDate, err := time.Parse("2006-01-02", p.To)
	if err != nil {
		return fmt.Errorf("to must be YYYY-MM-DD")
	}
	if fromDate.After(toDate) {
		return fmt.Errorf("from must be <= to")
	}
	if p.Mode != "" && p.Mode != StayModeCheckInInRange && p.Mode != StayModeFullStayInRange {
		return fmt.Errorf("mode must be %q or %q", StayModeCheckInInRange, StayModeFullStayInRange)
	}
	return nil
}

func (StayDateRangeRule) Evaluate(raw json.RawMessage, ec EvalContext) *Violation {
	if ec.Scope != ScopeRoom {
		return nil
	}
	var p StayDateRangeParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return &Violation{Rule: ConstraintKindStayDateRange, Code: apperror.CodePromotionInvalidForContext, Message: "invalid stay_date_range configuration"}
	}
	fromDate, err1 := time.Parse("2006-01-02", p.From)
	toDate, err2 := time.Parse("2006-01-02", p.To)
	if err1 != nil || err2 != nil {
		return &Violation{Rule: ConstraintKindStayDateRange, Code: apperror.CodePromotionInvalidForContext, Message: "invalid stay_date_range dates"}
	}
	mode := p.Mode
	if mode == "" {
		mode = StayModeCheckInInRange
	}
	checkInDate := truncateDateUTC(ec.CheckIn)
	checkOutDate := truncateDateUTC(ec.CheckOut)

	if checkInDate.Before(fromDate) || checkInDate.After(toDate) {
		return &Violation{
			Rule:    ConstraintKindStayDateRange,
			Code:    apperror.CodePromotionInvalidForContext,
			Message: fmt.Sprintf("check-in date must be between %s and %s", p.From, p.To),
		}
	}
	if mode == StayModeFullStayInRange && checkOutDate.After(toDate) {
		return &Violation{
			Rule:    ConstraintKindStayDateRange,
			Code:    apperror.CodePromotionInvalidForContext,
			Message: fmt.Sprintf("entire stay must be within %s to %s", p.From, p.To),
		}
	}
	return nil
}

func truncateDateUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// MinAmountParams configures MinAmountRule.
type MinAmountParams struct {
	MinAmount decimal.Decimal `json:"minAmount"`
}

// MinAmountRule requires ec.BaseAmount >= MinAmount.
type MinAmountRule struct{}

func (MinAmountRule) Kind() string { return ConstraintKindMinAmount }

func (MinAmountRule) ValidateParams(raw json.RawMessage) error {
	var p MinAmountParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid min_amount params: %w", err)
	}
	if !p.MinAmount.GreaterThan(decimal.Zero) {
		return fmt.Errorf("minAmount must be > 0")
	}
	return nil
}

func (MinAmountRule) Evaluate(raw json.RawMessage, ec EvalContext) *Violation {
	var p MinAmountParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return &Violation{Rule: ConstraintKindMinAmount, Code: apperror.CodePromotionInvalidForContext, Message: "invalid min_amount configuration"}
	}
	if ec.BaseAmount.LessThan(p.MinAmount) {
		return &Violation{
			Rule:    ConstraintKindMinAmount,
			Code:    apperror.CodePromotionInvalidForContext,
			Message: fmt.Sprintf("subtotal must be at least %s VND", p.MinAmount.StringFixed(0)),
		}
	}
	return nil
}

// PaymentSourceParams configures PaymentSourceRule.
type PaymentSourceParams struct {
	Allowed []PaymentSource `json:"allowed"`
}

// PaymentSourceRule restricts ROOM promotions to specific payment sources (wallet / sepay / both).
// SERVICE promotions ignore this rule because services are settled outside the online payment flow.
type PaymentSourceRule struct{}

func (PaymentSourceRule) Kind() string { return ConstraintKindPaymentSource }

func (PaymentSourceRule) ValidateParams(raw json.RawMessage) error {
	var p PaymentSourceParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid payment_source params: %w", err)
	}
	if len(p.Allowed) == 0 {
		return fmt.Errorf("allowed must contain at least one payment source")
	}
	for _, src := range p.Allowed {
		if src != PaymentSourceWallet && src != PaymentSourceSepay {
			return fmt.Errorf("unsupported payment source %q (expected wallet or sepay)", src)
		}
	}
	return nil
}

func (PaymentSourceRule) Evaluate(raw json.RawMessage, ec EvalContext) *Violation {
	// SERVICE codes never check payment source.
	if ec.Scope == ScopeService {
		return nil
	}
	// At apply time (before payment source is chosen), skip enforcement; callers inspect AllowedPaymentSources for UI warning.
	if len(ec.PaymentSources) == 0 {
		return nil
	}
	var p PaymentSourceParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return &Violation{Rule: ConstraintKindPaymentSource, Code: apperror.CodePromotionPaymentSourceNotAllowed, Message: "invalid payment_source configuration"}
	}
	allowedSet := make(map[PaymentSource]struct{}, len(p.Allowed))
	allowedNames := make([]string, 0, len(p.Allowed))
	for _, s := range p.Allowed {
		allowedSet[s] = struct{}{}
		allowedNames = append(allowedNames, string(s))
	}
	for _, src := range ec.PaymentSources {
		if _, ok := allowedSet[src]; !ok {
			return &Violation{
				Rule:    ConstraintKindPaymentSource,
				Code:    apperror.CodePromotionPaymentSourceNotAllowed,
				Message: fmt.Sprintf("payment source %q is not allowed; permitted sources: %s", src, strings.Join(allowedNames, ", ")),
			}
		}
	}
	return nil
}

// AllowedPaymentSources extracts the configured allowed payment sources from a promotion's constraints, if any.
func AllowedPaymentSources(promo PromotionCode) []PaymentSource {
	for _, c := range promo.Constraints {
		if c.Kind == ConstraintKindPaymentSource {
			var p PaymentSourceParams
			if err := json.Unmarshal(c.Params, &p); err == nil && len(p.Allowed) > 0 {
				return p.Allowed
			}
		}
	}
	return nil
}
