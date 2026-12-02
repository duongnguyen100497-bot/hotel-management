package domain

import (
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"
)

// PercentageParams configures PercentageStrategy.
// Percent is 1..100 (supports up to 2 decimal places); MaxDiscount is optional (> 0).
type PercentageParams struct {
	Percent     decimal.Decimal  `json:"percent"`
	MaxDiscount *decimal.Decimal `json:"maxDiscount,omitempty"`
}

// PercentageStrategy discounts a percentage of the base amount, optionally capped at MaxDiscount.
type PercentageStrategy struct{}

func (PercentageStrategy) Type() DiscountType { return DiscountTypePercentage }

func (PercentageStrategy) ValidateParams(raw json.RawMessage) error {
	var p PercentageParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid percentage params: %w", err)
	}
	if !p.Percent.GreaterThan(decimal.Zero) || p.Percent.GreaterThan(decimal.NewFromInt(100)) {
		return fmt.Errorf("percent must be > 0 and <= 100")
	}
	if p.MaxDiscount != nil && !p.MaxDiscount.GreaterThan(decimal.Zero) {
		return fmt.Errorf("maxDiscount must be > 0 when provided")
	}
	return nil
}

func (PercentageStrategy) Compute(raw json.RawMessage, base decimal.Decimal) (decimal.Decimal, error) {
	var p PercentageParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return decimal.Zero, fmt.Errorf("invalid percentage params: %w", err)
	}
	hundred := decimal.NewFromInt(100)
	discount := base.Mul(p.Percent).Div(hundred).Round(0)
	if p.MaxDiscount != nil && discount.GreaterThan(*p.MaxDiscount) {
		discount = p.MaxDiscount.Round(0)
	}
	return discount, nil
}

// FixedAmountParams configures FixedAmountStrategy.
type FixedAmountParams struct {
	Amount decimal.Decimal `json:"amount"`
}

// FixedAmountStrategy discounts a fixed monetary amount (clamped by Evaluator to base).
type FixedAmountStrategy struct{}

func (FixedAmountStrategy) Type() DiscountType { return DiscountTypeFixedAmount }

func (FixedAmountStrategy) ValidateParams(raw json.RawMessage) error {
	var p FixedAmountParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("invalid fixed_amount params: %w", err)
	}
	if !p.Amount.GreaterThan(decimal.Zero) {
		return fmt.Errorf("amount must be > 0")
	}
	return nil
}

func (FixedAmountStrategy) Compute(raw json.RawMessage, _ decimal.Decimal) (decimal.Decimal, error) {
	var p FixedAmountParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return decimal.Zero, fmt.Errorf("invalid fixed_amount params: %w", err)
	}
	return p.Amount.Round(0), nil
}
