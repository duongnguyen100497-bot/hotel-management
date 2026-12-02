package domain

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

// Violation is a single constraint violation returned during promotion evaluation.
type Violation = apperror.Violation

// DiscountStrategy computes a raw (unclamped) discount from a base subtotal.
type DiscountStrategy interface {
	Type() DiscountType
	ValidateParams(raw json.RawMessage) error
	Compute(params json.RawMessage, base decimal.Decimal) (decimal.Decimal, error)
}

// ConstraintRule validates whether a promotion code is eligible for a given EvalContext.
// Implementations MUST be pure functions (no I/O, no DB access).
type ConstraintRule interface {
	Kind() string
	ValidateParams(raw json.RawMessage) error
	Evaluate(params json.RawMessage, ec EvalContext) *Violation
}

// EvalContext holds all context required to evaluate a promotion code.
type EvalContext struct {
	Scope          Scope
	Now            time.Time
	CustomerID     uuid.UUID
	BaseAmount     decimal.Decimal
	CheckIn        time.Time
	CheckOut       time.Time
	RoomTypeIDs    []uuid.UUID
	PaymentSources []PaymentSource
}

// QuoteResult is the pure evaluation outcome of a promotion against an EvalContext.
type QuoteResult struct {
	RawDiscount decimal.Decimal `json:"rawDiscount"`
	Discount    decimal.Decimal `json:"discount"`
	BaseAfter   decimal.Decimal `json:"baseAfter"`
	Violations  []Violation     `json:"violations,omitempty"`
}

// Registry holds all registered DiscountStrategy and ConstraintRule implementations.
type Registry struct {
	discounts   map[DiscountType]DiscountStrategy
	constraints map[string]ConstraintRule
}

// NewRegistry creates an empty strategy registry.
func NewRegistry() *Registry {
	return &Registry{
		discounts:   make(map[DiscountType]DiscountStrategy),
		constraints: make(map[string]ConstraintRule),
	}
}

// NewDefaultRegistry creates a registry wired with the built-in discount strategies and constraint rules.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()
	r.RegisterDiscount(PercentageStrategy{})
	r.RegisterDiscount(FixedAmountStrategy{})
	r.RegisterConstraint(ValidityWindowRule{})
	r.RegisterConstraint(StayDateRangeRule{})
	r.RegisterConstraint(MinAmountRule{})
	r.RegisterConstraint(PaymentSourceRule{})
	return r
}

// RegisterDiscount registers a DiscountStrategy by its Type().
func (r *Registry) RegisterDiscount(s DiscountStrategy) {
	if s != nil {
		r.discounts[s.Type()] = s
	}
}

// RegisterConstraint registers a ConstraintRule by its Kind().
func (r *Registry) RegisterConstraint(c ConstraintRule) {
	if c != nil {
		r.constraints[c.Kind()] = c
	}
}

// Discount looks up a registered DiscountStrategy.
func (r *Registry) Discount(t DiscountType) (DiscountStrategy, bool) {
	s, ok := r.discounts[t]
	return s, ok
}

// Constraint looks up a registered ConstraintRule.
func (r *Registry) Constraint(kind string) (ConstraintRule, bool) {
	c, ok := r.constraints[kind]
	return c, ok
}

// Evaluator validates promotion configurations and quotes discounts using a Registry.
type Evaluator struct {
	registry *Registry
}

// NewEvaluator constructs an Evaluator backed by the given Registry.
func NewEvaluator(reg *Registry) *Evaluator {
	if reg == nil {
		reg = NewDefaultRegistry()
	}
	return &Evaluator{registry: reg}
}

// ValidateConfig checks discountType, discountParams, and every constraint's kind & params.
func (e *Evaluator) ValidateConfig(scope Scope, discountType DiscountType, discountParams json.RawMessage, constraints []ConstraintSpec) error {
	var fields []apperror.FieldError
	ds, ok := e.registry.Discount(discountType)
	if !ok {
		fields = append(fields, apperror.FieldError{
			Field:   "discountType",
			Message: fmt.Sprintf("unsupported discountType %q", discountType),
		})
	} else if err := ds.ValidateParams(discountParams); err != nil {
		fields = append(fields, apperror.FieldError{
			Field:   "discountParams",
			Message: err.Error(),
		})
	}

	seenKinds := make(map[string]struct{}, len(constraints))
	for i, c := range constraints {
		if _, dup := seenKinds[c.Kind]; dup {
			fields = append(fields, apperror.FieldError{
				Field:   fmt.Sprintf("constraints[%d].kind", i),
				Message: fmt.Sprintf("duplicate constraint kind %q", c.Kind),
			})
			continue
		}
		seenKinds[c.Kind] = struct{}{}

		if scope == ScopeService && (c.Kind == ConstraintKindPaymentSource || c.Kind == ConstraintKindStayDateRange) {
			fields = append(fields, apperror.FieldError{
				Field:   fmt.Sprintf("constraints[%d].kind", i),
				Message: fmt.Sprintf("constraint %q is only valid for ROOM promotions", c.Kind),
			})
			continue
		}

		rule, ok := e.registry.Constraint(c.Kind)
		if !ok {
			fields = append(fields, apperror.FieldError{
				Field:   fmt.Sprintf("constraints[%d].kind", i),
				Message: fmt.Sprintf("unsupported constraint kind %q", c.Kind),
			})
			continue
		}
		if err := rule.ValidateParams(c.Params); err != nil {
			fields = append(fields, apperror.FieldError{
				Field:   fmt.Sprintf("constraints[%d].params", i),
				Message: err.Error(),
			})
		}
	}

	if len(fields) > 0 {
		return apperror.Validation("invalid promotion configuration", fields...)
	}
	return nil
}

// Quote evaluates scope, status, validity window, all configured constraints, and computes
// the clamped discount (never negative, never exceeding ec.BaseAmount).
func (e *Evaluator) Quote(promo PromotionCode, ec EvalContext) (QuoteResult, error) {
	var violations []Violation

	if promo.Status != StatusActive {
		violations = append(violations, Violation{
			Rule:    "status",
			Code:    apperror.CodePromotionExpired,
			Message: "promotion code is disabled",
		})
	}
	if promo.Scope != ec.Scope {
		violations = append(violations, Violation{
			Rule:    "scope",
			Code:    apperror.CodePromotionInvalidForContext,
			Message: fmt.Sprintf("promotion code is for %s scope, not %s", promo.Scope, ec.Scope),
		})
	}
	if ec.Now.Before(promo.ValidFrom) || ec.Now.After(promo.ValidUntil) {
		violations = append(violations, Violation{
			Rule:    ConstraintKindValidityWindow,
			Code:    apperror.CodePromotionExpired,
			Message: fmt.Sprintf("promotion code is only valid between %s and %s", promo.ValidFrom.Format(time.RFC3339), promo.ValidUntil.Format(time.RFC3339)),
		})
	}

	for _, spec := range promo.Constraints {
		rule, ok := e.registry.Constraint(spec.Kind)
		if !ok {
			return QuoteResult{}, apperror.Internal(fmt.Errorf("unregistered constraint rule %q on promotion %s", spec.Kind, promo.ID))
		}
		if v := rule.Evaluate(spec.Params, ec); v != nil {
			violations = append(violations, *v)
		}
	}

	ds, ok := e.registry.Discount(promo.DiscountType)
	if !ok {
		return QuoteResult{}, apperror.Internal(fmt.Errorf("unregistered discount strategy %q on promotion %s", promo.DiscountType, promo.ID))
	}

	base := ec.BaseAmount
	if base.IsNegative() {
		base = decimal.Zero
	}

	raw, err := ds.Compute(promo.DiscountParams, base)
	if err != nil {
		return QuoteResult{}, apperror.Internal(fmt.Errorf("compute discount for promotion %s: %w", promo.ID, err))
	}
	if raw.IsNegative() {
		raw = decimal.Zero
	}

	clamped := raw
	if clamped.GreaterThan(base) {
		clamped = base
	}
	baseAfter := base.Sub(clamped)
	if baseAfter.IsNegative() {
		baseAfter = decimal.Zero
	}

	return QuoteResult{
		RawDiscount: raw,
		Discount:    clamped,
		BaseAfter:   baseAfter,
		Violations:  violations,
	}, nil
}
