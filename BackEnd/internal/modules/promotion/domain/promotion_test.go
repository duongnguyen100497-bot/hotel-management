package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

func TestEvaluator_DiscountsAndClamp(t *testing.T) {
	eval := NewEvaluator(NewDefaultRegistry())
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		discountType DiscountType
		params       string
		base         string
		wantRaw      string
		wantDiscount string
		wantAfter    string
	}{
		{
			name:         "percentage without cap",
			discountType: DiscountTypePercentage,
			params:       `{"percent":10}`,
			base:         "1500000",
			wantRaw:      "150000",
			wantDiscount: "150000",
			wantAfter:    "1350000",
		},
		{
			name:         "percentage with cap applied",
			discountType: DiscountTypePercentage,
			params:       `{"percent":20,"maxDiscount":500000}`,
			base:         "5000000",
			wantRaw:      "500000",
			wantDiscount: "500000",
			wantAfter:    "4500000",
		},
		{
			name:         "percentage rounds to whole VND",
			discountType: DiscountTypePercentage,
			params:       `{"percent":15}`,
			base:         "333333",
			wantRaw:      "50000",
			wantDiscount: "50000",
			wantAfter:    "283333",
		},
		{
			name:         "fixed amount less than base",
			discountType: DiscountTypeFixedAmount,
			params:       `{"amount":200000}`,
			base:         "1000000",
			wantRaw:      "200000",
			wantDiscount: "200000",
			wantAfter:    "800000",
		},
		{
			name:         "fixed amount exceeds base clamps to base (never negative)",
			discountType: DiscountTypeFixedAmount,
			params:       `{"amount":10000000}`,
			base:         "8000000",
			wantRaw:      "10000000",
			wantDiscount: "8000000",
			wantAfter:    "0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			promo := PromotionCode{
				ID:             uuid.New(),
				Code:           "TEST10",
				Scope:          ScopeRoom,
				DiscountType:   tc.discountType,
				DiscountParams: json.RawMessage(tc.params),
				ValidFrom:      now.Add(-time.Hour),
				ValidUntil:     now.Add(time.Hour),
				Status:         StatusActive,
			}
			q, err := eval.Quote(promo, EvalContext{
				Scope:      ScopeRoom,
				Now:        now,
				BaseAmount: decimal.RequireFromString(tc.base),
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(q.Violations) != 0 {
				t.Fatalf("expected 0 violations, got %+v", q.Violations)
			}
			if !q.RawDiscount.Equal(decimal.RequireFromString(tc.wantRaw)) {
				t.Errorf("rawDiscount = %s, want %s", q.RawDiscount, tc.wantRaw)
			}
			if !q.Discount.Equal(decimal.RequireFromString(tc.wantDiscount)) {
				t.Errorf("discount = %s, want %s", q.Discount, tc.wantDiscount)
			}
			if !q.BaseAfter.Equal(decimal.RequireFromString(tc.wantAfter)) {
				t.Errorf("baseAfter = %s, want %s", q.BaseAfter, tc.wantAfter)
			}
		})
	}
}

func TestEvaluator_Constraints(t *testing.T) {
	eval := NewEvaluator(NewDefaultRegistry())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	basePromo := func(scope Scope, constraints []ConstraintSpec) PromotionCode {
		return PromotionCode{
			ID:             uuid.New(),
			Code:           "PROMO",
			Scope:          scope,
			DiscountType:   DiscountTypeFixedAmount,
			DiscountParams: json.RawMessage(`{"amount":100000}`),
			Constraints:    constraints,
			ValidFrom:      now.Add(-24 * time.Hour),
			ValidUntil:     now.Add(24 * time.Hour),
			Status:         StatusActive,
		}
	}

	t.Run("min_amount pass and fail", func(t *testing.T) {
		p := basePromo(ScopeRoom, []ConstraintSpec{{Kind: ConstraintKindMinAmount, Params: json.RawMessage(`{"minAmount":1000000}`)}})
		q, err := eval.Quote(p, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(999999)})
		if err != nil || len(q.Violations) != 1 || q.Violations[0].Rule != ConstraintKindMinAmount {
			t.Fatalf("expected min_amount violation, got err=%v violations=%+v", err, q.Violations)
		}
		q2, err := eval.Quote(p, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(1000000)})
		if err != nil || len(q2.Violations) != 0 {
			t.Fatalf("expected pass, got err=%v violations=%+v", err, q2.Violations)
		}
	})

	t.Run("stay_date_range checkin_in_range vs full_stay_in_range", func(t *testing.T) {
		checkIn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
		checkOut := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

		pCheckIn := basePromo(ScopeRoom, []ConstraintSpec{{Kind: ConstraintKindStayDateRange, Params: json.RawMessage(`{"from":"2026-12-15","to":"2026-12-22","mode":"checkin_in_range"}`)}})
		q1, _ := eval.Quote(pCheckIn, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000), CheckIn: checkIn, CheckOut: checkOut})
		if len(q1.Violations) != 0 {
			t.Fatalf("expected checkin_in_range pass, got %+v", q1.Violations)
		}

		pFull := basePromo(ScopeRoom, []ConstraintSpec{{Kind: ConstraintKindStayDateRange, Params: json.RawMessage(`{"from":"2026-12-15","to":"2026-12-22","mode":"full_stay_in_range"}`)}})
		q2, _ := eval.Quote(pFull, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000), CheckIn: checkIn, CheckOut: checkOut})
		if len(q2.Violations) != 1 || q2.Violations[0].Rule != ConstraintKindStayDateRange {
			t.Fatalf("expected full_stay_in_range violation, got %+v", q2.Violations)
		}
	})

	t.Run("payment_source room vs mixed vs service ignored", func(t *testing.T) {
		pWalletOnly := basePromo(ScopeRoom, []ConstraintSpec{{Kind: ConstraintKindPaymentSource, Params: json.RawMessage(`{"allowed":["wallet"]}`)}})
		// No payment source yet (at apply step) -> passes
		qApply, _ := eval.Quote(pWalletOnly, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000)})
		if len(qApply.Violations) != 0 {
			t.Fatalf("expected no violation when payment sources not yet chosen, got %+v", qApply.Violations)
		}
		// Mixed wallet+sepay fails wallet-only rule
		qMix, _ := eval.Quote(pWalletOnly, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000), PaymentSources: []PaymentSource{PaymentSourceWallet, PaymentSourceSepay}})
		if len(qMix.Violations) != 1 || qMix.Violations[0].Code != apperror.CodePromotionPaymentSourceNotAllowed {
			t.Fatalf("expected payment source violation for mixed, got %+v", qMix.Violations)
		}
		// Both allowed passes mixed
		pBoth := basePromo(ScopeRoom, []ConstraintSpec{{Kind: ConstraintKindPaymentSource, Params: json.RawMessage(`{"allowed":["wallet","sepay"]}`)}})
		qBoth, _ := eval.Quote(pBoth, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000), PaymentSources: []PaymentSource{PaymentSourceWallet, PaymentSourceSepay}})
		if len(qBoth.Violations) != 0 {
			t.Fatalf("expected both allowed to pass mixed, got %+v", qBoth.Violations)
		}
		// SERVICE ignores payment_source
		pSvc := basePromo(ScopeService, []ConstraintSpec{{Kind: ConstraintKindPaymentSource, Params: json.RawMessage(`{"allowed":["wallet"]}`)}})
		qSvc, _ := eval.Quote(pSvc, EvalContext{Scope: ScopeService, Now: now, BaseAmount: decimal.NewFromInt(500000), PaymentSources: []PaymentSource{PaymentSourceSepay}})
		if len(qSvc.Violations) != 0 {
			t.Fatalf("expected SERVICE scope to ignore payment_source, got %+v", qSvc.Violations)
		}
	})

	t.Run("expired promotion", func(t *testing.T) {
		p := basePromo(ScopeRoom, nil)
		p.ValidUntil = now.Add(-time.Minute)
		q, _ := eval.Quote(p, EvalContext{Scope: ScopeRoom, Now: now, BaseAmount: decimal.NewFromInt(500000)})
		if len(q.Violations) != 1 || q.Violations[0].Code != apperror.CodePromotionExpired {
			t.Fatalf("expected expired violation, got %+v", q.Violations)
		}
	})
}

func TestAllocateDiscountProportionally(t *testing.T) {
	tests := []struct {
		name     string
		discount string
		bases    []string
		wantSum  string
	}{
		{
			name:     "equal 3-way split of 100 VND",
			discount: "100",
			bases:    []string{"1000", "1000", "1000"},
			wantSum:  "100",
		},
		{
			name:     "unequal split with remainders",
			discount: "250001",
			bases:    []string{"300000", "500000", "700000"},
			wantSum:  "250001",
		},
		{
			name:     "discount exceeds total base clamps to sum of bases",
			discount: "1000000",
			bases:    []string{"300000", "200000"},
			wantSum:  "500000",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bases := make([]decimal.Decimal, len(tc.bases))
			for i, b := range tc.bases {
				bases[i] = decimal.RequireFromString(b)
			}
			allocs := AllocateDiscountProportionally(decimal.RequireFromString(tc.discount), bases)
			if len(allocs) != len(bases) {
				t.Fatalf("len=%d, want %d", len(allocs), len(bases))
			}
			sum := decimal.Zero
			for i, a := range allocs {
				if a.IsNegative() || a.GreaterThan(bases[i]) {
					t.Errorf("alloc[%d]=%s out of bounds [0, %s]", i, a, bases[i])
				}
				sum = sum.Add(a)
			}
			if !sum.Equal(decimal.RequireFromString(tc.wantSum)) {
				t.Errorf("sum=%s, want %s (allocs=%v)", sum, tc.wantSum, allocs)
			}
		})
	}
}
