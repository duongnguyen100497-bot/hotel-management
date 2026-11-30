package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	PeriodDaily     = "daily"
	PeriodWeekly    = "weekly"
	PeriodMonthly   = "monthly"
	PeriodQuarterly = "quarterly"
	PeriodYearly    = "yearly"

	MaxReportRangeDays = 366
	SnapshotHourLocal  = 19
)

// IsValidOccupancyPeriod reports whether period is an allowed occupancy aggregation period.
func IsValidOccupancyPeriod(period string) bool {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case PeriodDaily, PeriodWeekly, PeriodMonthly, PeriodQuarterly, PeriodYearly:
		return true
	default:
		return false
	}
}

// DailyOccupancySnapshot represents one immutable 19:00 local-time occupancy snapshot.
type DailyOccupancySnapshot struct {
	ID               uuid.UUID       `json:"id"`
	BusinessDate     string          `json:"businessDate"`
	CapturedAt       time.Time       `json:"capturedAt"`
	TotalRooms       int             `json:"totalRooms"`
	MaintenanceRooms int             `json:"maintenanceRooms"`
	AvailableRooms   int             `json:"availableRooms"`
	OccupiedRooms    int             `json:"occupiedRooms"`
	OccupancyRate    decimal.Decimal `json:"occupancyRate"`
	IsBackfilled     bool            `json:"isBackfilled"`
	CreatedAt        time.Time       `json:"createdAt"`
}

// OccupancyBucket aggregates daily occupancy snapshots for a single period bucket.
type OccupancyBucket struct {
	PeriodKey              string                   `json:"periodKey"`
	StartDate              string                   `json:"startDate"`
	EndDate                string                   `json:"endDate"`
	DateCount              int                      `json:"dateCount"`
	TotalOccupiedRoomDays  int                      `json:"totalOccupiedRoomDays"`
	TotalAvailableRoomDays int                      `json:"totalAvailableRoomDays"`
	AverageOccupancyRate   decimal.Decimal          `json:"averageOccupancyRate"`
	Days                   []DailyOccupancySnapshot `json:"days"`
}

// OccupancyReport is the response model for GET /api/v1/reports/occupancy.
type OccupancyReport struct {
	Period                 string                   `json:"period"`
	From                   string                   `json:"from"`
	To                     string                   `json:"to"`
	Timezone               string                   `json:"timezone"`
	DateCount              int                      `json:"dateCount"`
	TotalOccupiedRoomDays  int                      `json:"totalOccupiedRoomDays"`
	TotalAvailableRoomDays int                      `json:"totalAvailableRoomDays"`
	AverageOccupancyRate   decimal.Decimal          `json:"averageOccupancyRate"`
	Buckets                []OccupancyBucket        `json:"buckets"`
	Days                   []DailyOccupancySnapshot `json:"days"`
}

// ComputeOccupancyRate returns occupied / available rounded to 4 decimal places, or 0 when available <= 0.
func ComputeOccupancyRate(occupied, available int) decimal.Decimal {
	if available <= 0 || occupied <= 0 {
		return decimal.Zero
	}
	return decimal.NewFromInt(int64(occupied)).DivRound(decimal.NewFromInt(int64(available)), 4)
}

// SnapshotTimestampForDate returns businessDate at 19:00:00 in the given hotel timezone.
func SnapshotTimestampForDate(businessDate time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return time.Date(businessDate.Year(), businessDate.Month(), businessDate.Day(), SnapshotHourLocal, 0, 0, 0, loc)
}

// AggregateOccupancyBuckets groups sorted daily snapshots into period buckets with weighted occupancy rates.
func AggregateOccupancyBuckets(period string, snapshots []DailyOccupancySnapshot) []OccupancyBucket {
	if len(snapshots) == 0 {
		return []OccupancyBucket{}
	}

	p := strings.ToLower(strings.TrimSpace(period))
	if p == "" {
		p = PeriodDaily
	}

	var buckets []OccupancyBucket
	indexByKey := make(map[string]int)

	for _, snap := range snapshots {
		d, err := time.Parse("2006-01-02", snap.BusinessDate)
		if err != nil {
			continue
		}
		key := bucketKeyForDate(p, d)
		idx, exists := indexByKey[key]
		if !exists {
			idx = len(buckets)
			indexByKey[key] = idx
			buckets = append(buckets, OccupancyBucket{
				PeriodKey: key,
				StartDate: snap.BusinessDate,
				EndDate:   snap.BusinessDate,
				Days:      []DailyOccupancySnapshot{},
			})
		}
		b := &buckets[idx]
		b.EndDate = snap.BusinessDate
		b.DateCount++
		b.TotalOccupiedRoomDays += snap.OccupiedRooms
		b.TotalAvailableRoomDays += snap.AvailableRooms
		b.Days = append(b.Days, snap)
	}

	for i := range buckets {
		buckets[i].AverageOccupancyRate = ComputeOccupancyRate(
			buckets[i].TotalOccupiedRoomDays,
			buckets[i].TotalAvailableRoomDays,
		)
	}
	return buckets
}

func bucketKeyForDate(period string, d time.Time) string {
	switch period {
	case PeriodWeekly:
		year, week := d.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case PeriodMonthly:
		return d.Format("2006-01")
	case PeriodQuarterly:
		quarter := (int(d.Month())-1)/3 + 1
		return fmt.Sprintf("%04d-Q%d", d.Year(), quarter)
	case PeriodYearly:
		return fmt.Sprintf("%04d", d.Year())
	default:
		return d.Format("2006-01-02")
	}
}
