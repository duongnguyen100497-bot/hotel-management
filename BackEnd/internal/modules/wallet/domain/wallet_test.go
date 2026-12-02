package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestComputeCappedCredit(t *testing.T) {
	tests := []struct {
		name       string
		available  string
		held       string
		requested  string
		wantActual string
		wantCapped bool
	}{
		{
			name:       "normal credit below cap",
			available:  "1000000",
			held:       "0",
			requested:  "2000000",
			wantActual: "2000000",
			wantCapped: false,
		},
		{
			name:       "credit exceeding max balance is capped to headroom",
			available:  "999999999000.00",
			held:       "500.00",
			requested:  "10000.00",
			wantActual: "499.99",
			wantCapped: true,
		},
		{
			name:       "wallet already at ceiling yields zero credit",
			available:  "999999999999.99",
			held:       "0",
			requested:  "5000",
			wantActual: "0",
			wantCapped: true,
		},
		{
			name:       "zero requested credit",
			available:  "100",
			held:       "0",
			requested:  "0",
			wantActual: "0",
			wantCapped: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual, capped := ComputeCappedCredit(
				decimal.RequireFromString(tc.available),
				decimal.RequireFromString(tc.held),
				decimal.RequireFromString(tc.requested),
			)
			want := decimal.RequireFromString(tc.wantActual)
			if !actual.Equal(want) || capped != tc.wantCapped {
				t.Fatalf("ComputeCappedCredit(%s, %s, %s) = (%s, %v), want (%s, %v)",
					tc.available, tc.held, tc.requested, actual, capped, want, tc.wantCapped)
			}
		})
	}
}

func TestExtractBankReferenceHMSAndDEP(t *testing.T) {
	if got := ExtractBankReference("", "Nap vi DEP7K9P2Q4X8R"); got != "DEP7K9P2Q4X8R" || !IsTopupReference(got) {
		t.Fatalf("expected DEP7K9P2Q4X8R as topup ref, got %q", got)
	}
	if got := ExtractBankReference("HMSJ3P7AF3TRF", ""); got != "HMSJ3P7AF3TRF" || IsTopupReference(got) {
		t.Fatalf("expected HMSJ3P7AF3TRF as booking ref, got %q", got)
	}
}
