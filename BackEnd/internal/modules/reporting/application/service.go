package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
)

const occupancySnapshotAdvisoryLockKey int64 = 61001900

// Exported application-level aliases for cross-module callers.
type (
	DailyOccupancySnapshot   = domain.DailyOccupancySnapshot
	OccupancyBucket          = domain.OccupancyBucket
	OccupancyReport          = domain.OccupancyReport
	ChannelRevenue           = domain.ChannelRevenue
	RevenueBucket            = domain.RevenueBucket
	RevenueReport            = domain.RevenueReport
	ReturningCustomersReport = domain.ReturningCustomersReport
)

// OccupancySnapshotScheduler defines the background 19:00 occupancy snapshot & backfill interface.
type OccupancySnapshotScheduler interface {
	RunOnce(ctx context.Context) (int, error)
	Backfill(ctx context.Context) (int, error)
	RunOccupancyScheduler(ctx context.Context, interval time.Duration)
}

// Repository defines the persistence contract for the reporting module.
type Repository interface {
	TryAdvisoryXactLock(ctx context.Context, lockKey int64) (bool, error)
	GetLatestOccupancySnapshotDate(ctx context.Context) (*time.Time, error)
	GetEarliestRoomCreatedAt(ctx context.Context) (*time.Time, error)
	InsertDailyOccupancySnapshot(ctx context.Context, snap domain.DailyOccupancySnapshot) (bool, error)
	ListDailyOccupancySnapshots(ctx context.Context, fromDate, toDate time.Time) ([]domain.DailyOccupancySnapshot, error)
	QueryRevenueBuckets(ctx context.Context, fromTS, toExclusiveTS time.Time, timezone string, groupBy string) ([]domain.RevenueBucket, error)
	QueryReturningCustomers(ctx context.Context, period string, windowStart, windowEndExclusive time.Time) (returningCount int, totalActivePaid int, err error)
}

// OccupancyReportParams defines inputs for GET /api/v1/reports/occupancy.
type OccupancyReportParams struct {
	Period string
	From   string
	To     string
}

// Service implements reporting schedulers and read-only analytics APIs.
type Service struct {
	txRunner   db.TxRunner
	repo       Repository
	settings   propertyapp.SettingsReader
	roomStates propertyapp.RoomStateService
	stays      stayopsapp.StayReader
	authz      rbacapp.Authorizer
	audit      auditapp.Recorder
	clk        clock.Clock
	ids        id.Generator
	logger     *slog.Logger
}

var _ OccupancySnapshotScheduler = (*Service)(nil)

// NewService constructs a reporting application service.
func NewService(
	txRunner db.TxRunner,
	repo Repository,
	settings propertyapp.SettingsReader,
	roomStates propertyapp.RoomStateService,
	stays stayopsapp.StayReader,
	authz rbacapp.Authorizer,
	audit auditapp.Recorder,
	clk clock.Clock,
	ids id.Generator,
) *Service {
	if clk == nil {
		clk = clock.NewSystem()
	}
	if ids == nil {
		ids = id.NewUUIDGenerator()
	}
	return &Service{
		txRunner:   txRunner,
		repo:       repo,
		settings:   settings,
		roomStates: roomStates,
		stays:      stays,
		authz:      authz,
		audit:      audit,
		clk:        clk,
		ids:        ids,
		logger:     slog.Default(),
	}
}

// WithLogger attaches a structured logger to the reporting service.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// RunOnce captures any due daily 19:00 occupancy snapshots (including automatic missed-date backfill)
// protected by a PostgreSQL advisory lock so concurrent invocations never duplicate work.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	loc, err := s.hotelLocation(ctx)
	if err != nil {
		return 0, err
	}

	now := s.clk.Now()
	nowLocal := now.In(loc)
	todayLocal := dateOnlyIn(nowLocal, loc)
	todayCutoff := domain.SnapshotTimestampForDate(todayLocal, loc)

	endDate := todayLocal.AddDate(0, 0, -1)
	if !nowLocal.Before(todayCutoff) {
		endDate = todayLocal
	}

	inserted := 0
	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		acquired, err := s.repo.TryAdvisoryXactLock(txCtx, occupancySnapshotAdvisoryLockKey)
		if err != nil {
			return err
		}
		if !acquired {
			return nil
		}

		earliestRoomCreatedAt, err := s.repo.GetEarliestRoomCreatedAt(txCtx)
		if err != nil {
			return err
		}
		if earliestRoomCreatedAt == nil {
			return nil
		}
		earliestDate := dateOnlyIn(earliestRoomCreatedAt.In(loc), loc)

		latestSnapshotDate, err := s.repo.GetLatestOccupancySnapshotDate(txCtx)
		if err != nil {
			return err
		}

		startDate := earliestDate
		if latestSnapshotDate != nil {
			nextAfterLast := time.Date(
				latestSnapshotDate.Year(),
				latestSnapshotDate.Month(),
				latestSnapshotDate.Day(),
				0, 0, 0, 0, loc,
			).AddDate(0, 0, 1)
			if nextAfterLast.After(startDate) {
				startDate = nextAfterLast
			}
		}

		if startDate.After(endDate) {
			return nil
		}

		for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
			snapshotAt := domain.SnapshotTimestampForDate(d, loc)
			totalRooms, maintenanceRooms, availableRooms, err := s.roomStates.CountOperationalRoomsAt(txCtx, snapshotAt)
			if err != nil {
				return err
			}
			occupiedRooms, err := s.stays.CountOccupiedStaysAt(txCtx, snapshotAt)
			if err != nil {
				return err
			}

			isBackfilled := d.Before(todayLocal)
			ok, err := s.repo.InsertDailyOccupancySnapshot(txCtx, domain.DailyOccupancySnapshot{
				ID:               s.ids.NewUUID(),
				BusinessDate:     d.Format("2006-01-02"),
				CapturedAt:       snapshotAt,
				TotalRooms:       totalRooms,
				MaintenanceRooms: maintenanceRooms,
				AvailableRooms:   availableRooms,
				OccupiedRooms:    occupiedRooms,
				OccupancyRate:    domain.ComputeOccupancyRate(occupiedRooms, availableRooms),
				IsBackfilled:     isBackfilled,
				CreatedAt:        now,
			})
			if err != nil {
				return err
			}
			if ok {
				inserted++
			}
		}
		return nil
	})
	return inserted, err
}

// Backfill executes a missed-date backfill pass (alias to RunOnce, which always catches up missing dates).
func (s *Service) Backfill(ctx context.Context) (int, error) {
	return s.RunOnce(ctx)
}

// RunOccupancyScheduler runs an immediate backfill/capture pass on startup, then ticks at interval until ctx is cancelled.
func (s *Service) RunOccupancyScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}

	if n, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
		s.logger.Error("initial occupancy snapshot pass failed", slog.Any("error", err))
	} else if n > 0 {
		s.logger.Info("captured daily occupancy snapshots on startup", slog.Int("count", n))
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
				s.logger.Error("occupancy snapshot scheduler tick failed", slog.Any("error", err))
			} else if n > 0 {
				s.logger.Info("captured daily occupancy snapshots", slog.Int("count", n))
			}
		}
	}
}

// GetOccupancyReport returns immutable daily occupancy snapshots aggregated by period (`report.read`).
func (s *Service) GetOccupancyReport(ctx context.Context, actor auth.Principal, params OccupancyReportParams) (domain.OccupancyReport, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "report.read"); err != nil {
			return domain.OccupancyReport{}, err
		}
	}

	period := strings.ToLower(strings.TrimSpace(params.Period))
	if period == "" {
		period = domain.PeriodDaily
	}
	if !domain.IsValidOccupancyPeriod(period) {
		return domain.OccupancyReport{}, apperror.Validation("invalid occupancy report parameters", apperror.FieldError{
			Field:   "period",
			Message: "must be one of daily, weekly, monthly, quarterly, yearly",
		})
	}

	fromDate, toDate, err := parseReportDateRange(params.From, params.To)
	if err != nil {
		return domain.OccupancyReport{}, err
	}

	loc, err := s.hotelLocation(ctx)
	if err != nil {
		return domain.OccupancyReport{}, err
	}

	snapshots, err := s.repo.ListDailyOccupancySnapshots(ctx, fromDate, toDate)
	if err != nil {
		return domain.OccupancyReport{}, err
	}

	totalOccupied := 0
	totalAvailable := 0
	for _, snap := range snapshots {
		totalOccupied += snap.OccupiedRooms
		totalAvailable += snap.AvailableRooms
	}

	return domain.OccupancyReport{
		Period:                 period,
		From:                   fromDate.Format("2006-01-02"),
		To:                     toDate.Format("2006-01-02"),
		Timezone:               loc.String(),
		DateCount:              len(snapshots),
		TotalOccupiedRoomDays:  totalOccupied,
		TotalAvailableRoomDays: totalAvailable,
		AverageOccupancyRate:   domain.ComputeOccupancyRate(totalOccupied, totalAvailable),
		Buckets:                domain.AggregateOccupancyBuckets(period, snapshots),
		Days:                   snapshots,
	}, nil
}

func (s *Service) hotelLocation(ctx context.Context) (*time.Location, error) {
	tz := "Asia/Ho_Chi_Minh"
	if s.settings != nil {
		settings, err := s.settings.GetSettings(ctx)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(settings.Timezone) != "" {
			tz = strings.TrimSpace(settings.Timezone)
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC, nil
	}
	return loc, nil
}

func dateOnlyIn(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func parseReportDateRange(fromStr, toStr string) (time.Time, time.Time, error) {
	var fields []apperror.FieldError
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)

	var fromDate, toDate time.Time
	var err error
	if fromStr == "" {
		fields = append(fields, apperror.FieldError{Field: "from", Message: "from is required (YYYY-MM-DD)"})
	} else {
		fromDate, err = time.Parse("2006-01-02", fromStr)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "from", Message: "must be a valid YYYY-MM-DD date"})
		}
	}

	if toStr == "" {
		fields = append(fields, apperror.FieldError{Field: "to", Message: "to is required (YYYY-MM-DD)"})
	} else {
		toDate, err = time.Parse("2006-01-02", toStr)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "to", Message: "must be a valid YYYY-MM-DD date"})
		}
	}

	if len(fields) > 0 {
		return time.Time{}, time.Time{}, apperror.Validation("invalid date range", fields...)
	}

	if fromDate.After(toDate) {
		return time.Time{}, time.Time{}, apperror.Validation("invalid date range", apperror.FieldError{
			Field:   "from",
			Message: "from must be on or before to",
		})
	}

	spanDays := int(toDate.Sub(fromDate).Hours()/24) + 1
	if spanDays > domain.MaxReportRangeDays {
		return time.Time{}, time.Time{}, apperror.Validation("invalid date range", apperror.FieldError{
			Field:   "to",
			Message: "date range must not exceed 366 days",
		})
	}

	return fromDate, toDate, nil
}
