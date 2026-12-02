package application_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	auditpg "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/persistence/postgres"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	propertypg "github.com/trandinh0506/hotel-management/backend/internal/modules/property/persistence/postgres"
	reportingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/application"
	reportinghttp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/delivery/http"
	reportingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/persistence/postgres"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	stayopspg "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/persistence/postgres"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/testutil"
)

type stubAuthorizer struct {
	allow map[string]bool
}

func (a *stubAuthorizer) Authorize(_ context.Context, _ auth.Principal, permission string) error {
	if a.allow[permission] {
		return nil
	}
	return apperror.Forbidden("permission denied: " + permission)
}

func (a *stubAuthorizer) IsRootUser(_ context.Context, _ uuid.UUID) (bool, error) {
	return false, nil
}

func setupReportingEnv(t *testing.T, initialTime time.Time, allowPerms ...string) (
	*pgxpool.Pool,
	*clock.FixedClock,
	*reportingapp.Service,
	*gin.Engine,
	*stubAuthorizer,
) {
	t.Helper()
	pgEnv := testutil.StartPostgres(t)
	pool := pgEnv.Pool
	clk := clock.NewFixed(initialTime)
	ids := id.NewUUIDGenerator()
	txRunner := db.NewTxRunner(pool)

	allow := make(map[string]bool, len(allowPerms))
	for _, p := range allowPerms {
		allow[p] = true
	}
	authz := &stubAuthorizer{allow: allow}
	auditSvc := auditapp.NewService(auditpg.NewRepository(pool), clk, ids)
	propertySvc := propertyapp.NewService(txRunner, propertypg.NewRepository(pool), authz, auditSvc, clk, ids)
	stayopsSvc := stayopsapp.NewService(txRunner, stayopspg.NewRepository(pool), nil, propertySvc, propertySvc, nil, nil, nil, authz, auditSvc, auditSvc, clk, ids)
	reportingSvc := reportingapp.NewService(txRunner, reportingpg.NewRepository(pool), propertySvc, propertySvc, stayopsSvc, authz, auditSvc, clk, ids)

	staffPrincipal := auth.Principal{UserID: uuid.New(), Kind: "staff"}
	authMW := func(c *gin.Context) {
		c.Request = c.Request.WithContext(auth.WithPrincipal(c.Request.Context(), staffPrincipal))
		c.Next()
	}

	router := platformhttp.NewRouter(platformhttp.RouterConfig{}, func(api *gin.RouterGroup) {
		reportinghttp.NewHandler(reportingSvc, authz).RegisterRoutes(api, authMW)
	})

	return pool, clk, reportingSvc, router, authz
}

func seedBasicFixtures(t *testing.T, ctx context.Context, pool *pgxpool.Pool, createdAt time.Time, roomCount int) (staffID, customerID, roomTypeID, vatRateID uuid.UUID, roomIDs []uuid.UUID) {
	t.Helper()
	staffID = uuid.New()
	customerID = uuid.New()
	roomTypeID = uuid.New()
	vatRateID = uuid.New()

	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, display_name, kind, status, created_at, updated_at) VALUES ($1, $2, 'Staff', 'staff', 'active', $3, $3)`,
		staffID, "staff-"+staffID.String()[:8]+"@hotel.local", createdAt); err != nil {
		t.Fatalf("insert staff user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO customers (id, full_name, email, phone, source, created_at, updated_at) VALUES ($1, 'Guest One', $2, '0900000001', 'walk_in', $3, $3)`,
		customerID, "guest-"+customerID.String()[:8]+"@example.com", createdAt); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM vat_rates WHERE is_active = true LIMIT 1`).Scan(&vatRateID); err != nil {
		t.Fatalf("select active vat rate: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO room_types (id, code, name, base_nightly_rate, currency, capacity, created_at, updated_at) VALUES ($1, $2, 'Standard', 1000000.00, 'VND', 2, $3, $3)`,
		roomTypeID, "STD-"+roomTypeID.String()[:6], createdAt); err != nil {
		t.Fatalf("insert room type: %v", err)
	}

	roomIDs = make([]uuid.UUID, 0, roomCount)
	for i := 0; i < roomCount; i++ {
		rid := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO rooms (id, code, name, room_type_id, floor, capacity, operational_status, created_at, updated_at) VALUES ($1, $2, $3, $4, 1, 2, 'available', $5, $5)`,
			rid, fmt.Sprintf("R%03d", i+1), fmt.Sprintf("Room %03d", i+1), roomTypeID, createdAt); err != nil {
			t.Fatalf("insert room %d: %v", i, err)
		}
		roomIDs = append(roomIDs, rid)
	}
	return
}

func insertBookingAndOptionalStay(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	customerID, roomID, roomTypeID, vatRateID, staffID uuid.UUID,
	status string,
	checkInDate, checkOutDate string,
	checkedInAt, checkedOutAt *time.Time,
) uuid.UUID {
	t.Helper()
	bookingID := uuid.New()
	ref := "BK-" + bookingID.String()[:8]
	stayRange := fmt.Sprintf("[%s,%s)", checkInDate, checkOutDate)
	if _, err := pool.Exec(ctx, `
		INSERT INTO bookings (
			id, reference_code, customer_id, room_id, room_type_id, stay,
			adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
			subtotal_amount, vat_amount, total_amount, currency, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6::daterange,
			2, 0, $7, 1000000.00, $8, 0.1000,
			1000000.00, 100000.00, 1100000.00, 'VND', now(), now()
		)`,
		bookingID, ref, customerID, roomID, roomTypeID, stayRange, status, vatRateID); err != nil {
		t.Fatalf("insert booking (%s): %v", status, err)
	}

	if checkedInAt != nil {
		if _, err := pool.Exec(ctx, `
			INSERT INTO stays (id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $4, $4)`,
			uuid.New(), bookingID, roomID, *checkedInAt, checkedOutAt, staffID); err != nil {
			t.Fatalf("insert stay: %v", err)
		}
	}
	return bookingID
}

func TestOccupancySnapshot_1900_Idempotency_And_Backfill(t *testing.T) {
	ctx := context.Background()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}

	// Day 1: 2026-03-10 at 19:05 local time.
	day1 := time.Date(2026, 3, 10, 19, 5, 0, 0, loc)
	roomsCreatedAt := time.Date(2026, 3, 10, 8, 0, 0, 0, loc)

	pool, clk, svc, router, authz := setupReportingEnv(t, day1, "report.read")
	staffID, customerID, roomTypeID, vatRateID, roomIDs := seedBasicFixtures(t, ctx, pool, roomsCreatedAt, 10)

	// 2 rooms put into maintenance before 19:00 on Day 1.
	maintAt := time.Date(2026, 3, 10, 10, 0, 0, 0, loc)
	for _, rid := range roomIDs[:2] {
		if _, err := pool.Exec(ctx, `UPDATE rooms SET operational_status = 'maintenance' WHERE id = $1`, rid); err != nil {
			t.Fatalf("mark room maintenance: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO room_state_history (id, room_id, from_status, to_status, reason, actor_user_id, occurred_at)
			VALUES ($1, $2, 'available', 'maintenance', 'AC repair', $3, $4)`,
			uuid.New(), rid, staffID, maintAt); err != nil {
			t.Fatalf("insert room_state_history: %v", err)
		}
	}

	// 3 rooms checked_in before 19:00 on Day 1 (staying until Day 3 12:00).
	ciDay1 := time.Date(2026, 3, 10, 14, 0, 0, 0, loc)
	coDay3 := time.Date(2026, 3, 12, 12, 0, 0, 0, loc)
	for _, rid := range roomIDs[2:5] {
		insertBookingAndOptionalStay(t, ctx, pool, customerID, rid, roomTypeID, vatRateID, staffID,
			"checked_in", "2026-03-10", "2026-03-12", &ciDay1, &coDay3)
	}

	// 2 rooms pending/confirmed NOT checked in (must NOT be counted as occupied).
	insertBookingAndOptionalStay(t, ctx, pool, customerID, roomIDs[5], roomTypeID, vatRateID, staffID,
		"pending", "2026-03-10", "2026-03-11", nil, nil)
	insertBookingAndOptionalStay(t, ctx, pool, customerID, roomIDs[6], roomTypeID, vatRateID, staffID,
		"confirmed", "2026-03-10", "2026-03-11", nil, nil)

	// 1 active reservation hold (must NOT be counted as occupied).
	if _, err := pool.Exec(ctx, `
		INSERT INTO reservation_holds (id, customer_id, room_id, room_type_id, stay, hold_mode, hold_token, redis_key, ttl_seconds, status, expires_at)
		VALUES ($1, $2, $3, $4, '[2026-03-10,2026-03-11)'::daterange, 'individual', 'tok123', 'hold:room:test', 900, 'active', $5)`,
		uuid.New(), customerID, roomIDs[7], roomTypeID, day1.Add(15*time.Minute)); err != nil {
		t.Fatalf("insert reservation_hold: %v", err)
	}

	// 1. Run scheduler on Day 1 at 19:05 → captures Day 1 snapshot: total=10, maint=2, avail=8, occ=3, rate=0.3750, is_backfilled=false.
	inserted, err := svc.RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce day 1: %v", err)
	}
	if inserted != 1 {
		t.Fatalf("inserted day 1 = %d, want 1", inserted)
	}

	// 2. Run scheduler again on Day 1 → idempotent, no duplicate or overwrite.
	insertedAgain, err := svc.RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce day 1 repeat: %v", err)
	}
	if insertedAgain != 0 {
		t.Fatalf("repeat inserted = %d, want 0", insertedAgain)
	}

	// Verify Day 1 snapshot values.
	rep, err := svc.GetOccupancyReport(ctx, auth.Principal{UserID: staffID, Kind: "staff"}, reportingapp.OccupancyReportParams{
		Period: "daily",
		From:   "2026-03-10",
		To:     "2026-03-10",
	})
	if err != nil {
		t.Fatalf("GetOccupancyReport day 1: %v", err)
	}
	if len(rep.Days) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(rep.Days))
	}
	d1 := rep.Days[0]
	if d1.TotalRooms != 10 || d1.MaintenanceRooms != 2 || d1.AvailableRooms != 8 || d1.OccupiedRooms != 3 || d1.IsBackfilled {
		t.Fatalf("unexpected Day 1 snapshot: %+v", d1)
	}
	if !d1.OccupancyRate.Equal(decimal.RequireFromString("0.3750")) {
		t.Fatalf("Day 1 occupancy_rate = %s, want 0.3750", d1.OccupancyRate)
	}

	// 3. Simulate server offline for 3 consecutive days (2026-03-11, 2026-03-12, 2026-03-13).
	// On 2026-03-12 at 10:00, roomIDs[0] exits maintenance (so maintenance drops from 2 -> 1).
	exitMaintAt := time.Date(2026, 3, 12, 10, 0, 0, 0, loc)
	if _, err := pool.Exec(ctx, `UPDATE rooms SET operational_status = 'available' WHERE id = $1`, roomIDs[0]); err != nil {
		t.Fatalf("exit maintenance: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO room_state_history (id, room_id, from_status, to_status, reason, actor_user_id, occurred_at)
		VALUES ($1, $2, 'maintenance', 'available', 'repaired', $3, $4)`,
		uuid.New(), roomIDs[0], staffID, exitMaintAt); err != nil {
		t.Fatalf("insert exit maintenance history: %v", err)
	}

	// On 2026-03-13 at 15:00, 1 room checks in and is still checked in.
	ciDay4 := time.Date(2026, 3, 13, 15, 0, 0, 0, loc)
	insertBookingAndOptionalStay(t, ctx, pool, customerID, roomIDs[8], roomTypeID, vatRateID, staffID,
		"checked_in", "2026-03-13", "2026-03-15", &ciDay4, nil)

	// Advance clock to 2026-03-14 09:00 (before 19:00 on Day 5, so 2026-03-11, 12, 13 are all missed past days).
	clk.Set(time.Date(2026, 3, 14, 9, 0, 0, 0, loc))

	backfilled, err := svc.Backfill(ctx)
	if err != nil {
		t.Fatalf("Backfill 3 missed days: %v", err)
	}
	if backfilled != 3 {
		t.Fatalf("backfilled count = %d, want 3", backfilled)
	}

	// Verify HTTP endpoint GET /api/v1/reports/occupancy?period=monthly&from=2026-03-10&to=2026-03-14
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/occupancy?period=monthly&from=2026-03-10&to=2026-03-14", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /reports/occupancy status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var httpRep reportingapp.OccupancyReport
	if err := json.Unmarshal(rec.Body.Bytes(), &httpRep); err != nil {
		t.Fatalf("unmarshal occupancy report: %v", err)
	}
	if httpRep.DateCount != 4 || len(httpRep.Days) != 4 {
		t.Fatalf("expected 4 days (10..13), got %d", httpRep.DateCount)
	}
	// Check each backfilled day:
	// 2026-03-11: maint=2, avail=8, occ=3 (stays from 10..12 still active at 11 19:00), isBackfilled=true
	// 2026-03-12: maint=1, avail=9, occ=0 (checked out at 12:00 before 19:00), isBackfilled=true
	// 2026-03-13: maint=1, avail=9, occ=1 (roomIDs[8] checked in at 15:00), isBackfilled=true
	wantDays := []struct {
		date       string
		maint      int
		avail      int
		occ        int
		backfilled bool
	}{
		{"2026-03-10", 2, 8, 3, false},
		{"2026-03-11", 2, 8, 3, true},
		{"2026-03-12", 1, 9, 0, true},
		{"2026-03-13", 1, 9, 1, true},
	}
	for i, w := range wantDays {
		got := httpRep.Days[i]
		if got.BusinessDate != w.date || got.MaintenanceRooms != w.maint || got.AvailableRooms != w.avail || got.OccupiedRooms != w.occ || got.IsBackfilled != w.backfilled {
			t.Fatalf("day[%d] got %+v, want %+v", i, got, w)
		}
	}
	if httpRep.TotalOccupiedRoomDays != 7 || httpRep.TotalAvailableRoomDays != 34 {
		t.Fatalf("totals got occ=%d avail=%d, want 7/34", httpRep.TotalOccupiedRoomDays, httpRep.TotalAvailableRoomDays)
	}
	if len(httpRep.Buckets) != 1 || httpRep.Buckets[0].PeriodKey != "2026-03" {
		t.Fatalf("unexpected monthly bucket: %+v", httpRep.Buckets)
	}

	// Verify 403 when report.read is missing.
	delete(authz.allow, "report.read")
	req403 := httptest.NewRequest(http.MethodGet, "/api/v1/reports/occupancy?period=daily&from=2026-03-10&to=2026-03-14", nil)
	rec403 := httptest.NewRecorder()
	router.ServeHTTP(rec403, req403)
	if rec403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without report.read, got %d", rec403.Code)
	}
}
