package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/persistence/postgres/sqlcgen"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// Repository implements PostgreSQL persistence and read-only analytics queries for reporting.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository constructs a reporting PostgreSQL repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) q(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(db.Querier(ctx, r.pool))
}

// TryAdvisoryXactLock attempts to acquire a transaction-scoped advisory lock without blocking.
func (r *Repository) TryAdvisoryXactLock(ctx context.Context, lockKey int64) (bool, error) {
	var acquired bool
	err := db.Querier(ctx, r.pool).QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, lockKey).Scan(&acquired)
	if err != nil {
		return false, db.MapPgError(err)
	}
	return acquired, nil
}

// GetLatestOccupancySnapshotDate returns the latest business_date stored in daily_occupancy_snapshots, or nil if empty.
func (r *Repository) GetLatestOccupancySnapshotDate(ctx context.Context) (*time.Time, error) {
	var d pgtype.Date
	err := db.Querier(ctx, r.pool).QueryRow(ctx, `SELECT MAX(business_date) FROM daily_occupancy_snapshots`).Scan(&d)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	if !d.Valid {
		return nil, nil
	}
	t := d.Time
	return &t, nil
}

// GetEarliestRoomCreatedAt returns the earliest rooms.created_at timestamp, or nil if no rooms exist.
func (r *Repository) GetEarliestRoomCreatedAt(ctx context.Context) (*time.Time, error) {
	var ts *time.Time
	err := db.Querier(ctx, r.pool).QueryRow(ctx, `SELECT MIN(created_at) FROM rooms`).Scan(&ts)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	return ts, nil
}

// InsertDailyOccupancySnapshot inserts one immutable daily snapshot idempotently (ON CONFLICT DO NOTHING).
// Returns true if a new row was inserted, false if it already existed.
func (r *Repository) InsertDailyOccupancySnapshot(ctx context.Context, snap domain.DailyOccupancySnapshot) (bool, error) {
	d, err := time.Parse("2006-01-02", snap.BusinessDate)
	if err != nil {
		return false, err
	}
	rows, err := r.q(ctx).InsertDailyOccupancySnapshot(ctx, sqlcgen.InsertDailyOccupancySnapshotParams{
		ID:               snap.ID,
		BusinessDate:     pgtype.Date{Time: d, Valid: true},
		CapturedAt:       snap.CapturedAt,
		TotalRooms:       int32(snap.TotalRooms),
		MaintenanceRooms: int32(snap.MaintenanceRooms),
		AvailableRooms:   int32(snap.AvailableRooms),
		OccupiedRooms:    int32(snap.OccupiedRooms),
		OccupancyRate:    snap.OccupancyRate,
		IsBackfilled:     snap.IsBackfilled,
		CreatedAt:        snap.CreatedAt,
	})
	if err != nil {
		return false, db.MapPgError(err)
	}
	return rows > 0, nil
}

// ListDailyOccupancySnapshots returns daily occupancy snapshots within [fromDate, toDate] ordered by business_date ASC.
func (r *Repository) ListDailyOccupancySnapshots(ctx context.Context, fromDate, toDate time.Time) ([]domain.DailyOccupancySnapshot, error) {
	rows, err := r.q(ctx).ListDailyOccupancySnapshots(ctx, sqlcgen.ListDailyOccupancySnapshotsParams{
		BusinessDate:   pgtype.Date{Time: fromDate, Valid: true},
		BusinessDate_2: pgtype.Date{Time: toDate, Valid: true},
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}

	out := make([]domain.DailyOccupancySnapshot, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.DailyOccupancySnapshot{
			ID:               row.ID,
			BusinessDate:     row.BusinessDate.Time.Format("2006-01-02"),
			CapturedAt:       row.CapturedAt,
			TotalRooms:       int(row.TotalRooms),
			MaintenanceRooms: int(row.MaintenanceRooms),
			AvailableRooms:   int(row.AvailableRooms),
			OccupiedRooms:    int(row.OccupiedRooms),
			OccupancyRate:    row.OccupancyRate,
			IsBackfilled:     row.IsBackfilled,
			CreatedAt:        row.CreatedAt,
		})
	}
	return out, nil
}
