package domain_test

import (
	"bytes"
	"encoding/csv"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
)

func TestSanitizeCSVCell(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "2026-03-10", want: "2026-03-10"},
		{in: "=CMD|' /C calc'!A0", want: "'=CMD|' /C calc'!A0"},
		{in: "+1+1", want: "'+1+1"},
		{in: "-cmd", want: "'-cmd"},
		{in: "@SUM(A1:A2)", want: "'@SUM(A1:A2)"},
		{in: "-500000.00", want: "-500000.00"},
		{in: "3500000.00", want: "3500000.00"},
	}
	for _, tc := range cases {
		if got := domain.SanitizeCSVCell(tc.in); got != tc.want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRenderRevenueCSV(t *testing.T) {
	rep := domain.RevenueReport{
		From:             "2026-03-01",
		To:               "2026-03-31",
		GroupBy:          domain.GroupByDay,
		Timezone:         "Asia/Ho_Chi_Minh",
		Currency:         "VND",
		GrossCollected:   decimal.RequireFromString("3500000"),
		Refunds:          decimal.RequireFromString("500000"),
		NetRevenue:       decimal.RequireFromString("3000000"),
		BookingFaceValue: decimal.RequireFromString("3500000"),
		ByChannel: domain.ChannelRevenue{
			Wallet:       decimal.Zero,
			SePay:        decimal.RequireFromString("2000000"),
			Cash:         decimal.RequireFromString("1500000"),
			BankTransfer: decimal.Zero,
		},
		Breakdown: []domain.RevenueBucket{
			{
				PeriodKey:        "2026-03-10",
				GrossCollected:   decimal.RequireFromString("3500000"),
				Refunds:          decimal.RequireFromString("500000"),
				NetRevenue:       decimal.RequireFromString("3000000"),
				BookingFaceValue: decimal.RequireFromString("3500000"),
				ByChannel: domain.ChannelRevenue{
					SePay: decimal.RequireFromString("2000000"),
					Cash:  decimal.RequireFromString("1500000"),
				},
			},
		},
	}

	raw, err := domain.RenderRevenueCSV(rep)
	if err != nil {
		t.Fatalf("RenderRevenueCSV: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix")
	}

	records, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected 3 CSV rows (header + 1 bucket + TOTAL), got %d", len(records))
	}
	if records[0][0] != "period" || records[0][3] != "net_revenue" {
		t.Fatalf("unexpected header: %v", records[0])
	}
	if records[2][0] != "TOTAL" || records[2][1] != "3500000.00" || records[2][2] != "500000.00" || records[2][3] != "3000000.00" {
		t.Fatalf("unexpected TOTAL row: %v", records[2])
	}
}
