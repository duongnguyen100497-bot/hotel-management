package domain_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
)

func TestComputeOccupancyRate(t *testing.T) {
	cases := []struct {
		name      string
		occupied  int
		available int
		want      string
	}{
		{name: "3_of_8", occupied: 3, available: 8, want: "0.375"},
		{name: "0_of_0", occupied: 0, available: 0, want: "0"},
		{name: "0_of_10", occupied: 0, available: 10, want: "0"},
		{name: "10_of_10", occupied: 10, available: 10, want: "1"},
		{name: "1_of_3_rounded_4dp", occupied: 1, available: 3, want: "0.3333"},
		{name: "2_of_3_rounded_4dp", occupied: 2, available: 3, want: "0.6667"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := domain.ComputeOccupancyRate(tc.occupied, tc.available)
			want := decimal.RequireFromString(tc.want)
			if !got.Equal(want) {
				t.Fatalf("ComputeOccupancyRate(%d, %d) = %s, want %s", tc.occupied, tc.available, got, want)
			}
		})
	}
}

func TestAggregateOccupancyBuckets(t *testing.T) {
	snaps := []domain.DailyOccupancySnapshot{
		{BusinessDate: "2026-03-30", TotalRooms: 10, MaintenanceRooms: 2, AvailableRooms: 8, OccupiedRooms: 4, OccupancyRate: decimal.RequireFromString("0.5")},
		{BusinessDate: "2026-03-31", TotalRooms: 10, MaintenanceRooms: 0, AvailableRooms: 10, OccupiedRooms: 5, OccupancyRate: decimal.RequireFromString("0.5")},
		{BusinessDate: "2026-04-01", TotalRooms: 10, MaintenanceRooms: 0, AvailableRooms: 10, OccupiedRooms: 8, OccupancyRate: decimal.RequireFromString("0.8")},
	}

	monthly := domain.AggregateOccupancyBuckets(domain.PeriodMonthly, snaps)
	if len(monthly) != 2 {
		t.Fatalf("monthly buckets = %d, want 2", len(monthly))
	}
	if monthly[0].PeriodKey != "2026-03" || monthly[0].DateCount != 2 || monthly[0].TotalOccupiedRoomDays != 9 || monthly[0].TotalAvailableRoomDays != 18 {
		t.Fatalf("unexpected march bucket: %+v", monthly[0])
	}
	if !monthly[0].AverageOccupancyRate.Equal(decimal.RequireFromString("0.5")) {
		t.Fatalf("march avg rate = %s, want 0.5", monthly[0].AverageOccupancyRate)
	}
	if monthly[1].PeriodKey != "2026-04" || monthly[1].DateCount != 1 || monthly[1].TotalOccupiedRoomDays != 8 {
		t.Fatalf("unexpected april bucket: %+v", monthly[1])
	}

	quarterly := domain.AggregateOccupancyBuckets(domain.PeriodQuarterly, snaps)
	if len(quarterly) != 2 || quarterly[0].PeriodKey != "2026-Q1" || quarterly[1].PeriodKey != "2026-Q2" {
		t.Fatalf("unexpected quarterly buckets: %+v", quarterly)
	}

	yearly := domain.AggregateOccupancyBuckets(domain.PeriodYearly, snaps)
	if len(yearly) != 1 || yearly[0].PeriodKey != "2026" || yearly[0].DateCount != 3 {
		t.Fatalf("unexpected yearly buckets: %+v", yearly)
	}
	// Weighted: (4+5+8) / (8+10+10) = 17/28 = 0.6071
	if !yearly[0].AverageOccupancyRate.Equal(decimal.RequireFromString("0.6071")) {
		t.Fatalf("yearly avg rate = %s, want 0.6071", yearly[0].AverageOccupancyRate)
	}

	// Verify SnapshotTimestampForDate uses 19:00 local time.
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	ts := domain.SnapshotTimestampForDate(time.Date(2026, 3, 30, 0, 0, 0, 0, loc), loc)
	if ts.Hour() != 19 || ts.Minute() != 0 || ts.Location().String() != "Asia/Ho_Chi_Minh" {
		t.Fatalf("unexpected snapshot timestamp: %v", ts)
	}
}
