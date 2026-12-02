package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/db/seed"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/config"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/logging"
)

const demoPassword = "DemoUser123!"

func main() {
	appEnv := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if appEnv == "" {
		appEnv = config.EnvDevelopment
	}
	logger := logging.New(appEnv, os.Stdout)
	slog.SetDefault(logger)

	if appEnv == config.EnvProduction {
		logger.Error("seed-demo is forbidden in production environment (APP_ENV=production)")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	if err := runSeedDemo(ctx, os.LookupEnv, logger); err != nil {
		logger.Error("seed-demo failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func runSeedDemo(ctx context.Context, lookup func(string) (string, bool), logger *slog.Logger) error {
	dbURL, ok := lookup("DATABASE_URL")
	if !ok || strings.TrimSpace(dbURL) == "" {
		dbURL = "postgres://hotel:hotel_dev_pass@localhost:5432/hotel_management?sslmode=disable"
	}

	pool, err := db.NewPool(ctx, db.PoolConfig{
		DatabaseURL: strings.TrimSpace(dbURL),
		MaxConns:    5,
		MinConns:    1,
	})
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	// Ensure baseline RBAC seed exists (idempotent).
	if _, err := pool.Exec(ctx, seed.RBACSeedSQL); err != nil {
		return fmt.Errorf("ensure rbac seed: %w", err)
	}

	passwordHash, err := auth.HashPassword(demoPassword)
	if err != nil {
		return fmt.Errorf("hash demo password: %w", err)
	}

	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	seedStart := now.AddDate(0, 0, -14)

	// 1. Ensure active 10% VAT rate.
	var vatRateID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM vat_rates WHERE is_active = true LIMIT 1`).Scan(&vatRateID); err != nil {
		if _, insErr := pool.Exec(ctx, `
			INSERT INTO vat_rates (code, name, rate, is_active, created_at, updated_at)
			VALUES ('VAT_10', 'Thuế GTGT tiêu chuẩn 10%', 0.1000, true, $1, $1)
			ON CONFLICT (code) DO NOTHING`, seedStart); insErr != nil {
			return fmt.Errorf("seed vat rate: %w", insErr)
		}
		if err := pool.QueryRow(ctx, `SELECT id FROM vat_rates WHERE code = 'VAT_10'`).Scan(&vatRateID); err != nil {
			return fmt.Errorf("load vat rate: %w", err)
		}
	}

	// 2. Seed 4 Room Types (idempotent by code).
	roomTypes := []struct {
		code        string
		name        string
		description string
		rate        string
		capacity    int
		area        string
		bedType     string
		amenities   string
	}{
		{"STD", "Standard Queen", "Phòng tiêu chuẩn hiện đại, đầy đủ tiện nghi cơ bản.", "900000.00", 2, "26.00", "1 Giường Queen", `["wifi","tv","ac","minibar"]`},
		{"DLX", "Deluxe City View", "Phòng Deluxe rộng rãi hướng trung tâm thành phố.", "1400000.00", 2, "34.00", "1 Giường King", `["wifi","tv","ac","minibar","bathtub","balcony"]`},
		{"STE", "Executive Suite", "Phòng Suite cao cấp có khu vực tiếp khách riêng.", "2600000.00", 3, "56.00", "1 Giường King + Sofa Bed", `["wifi","tv","ac","minibar","bathtub","lounge","espresso"]`},
		{"FAM", "Family Connecting", "Phòng gia đình 2 giường lớn phù hợp nhóm 4 khách.", "2100000.00", 4, "48.00", "2 Giường Queen", `["wifi","tv","ac","minibar","kitchenette"]`},
	}

	roomTypeIDs := make(map[string]uuid.UUID, len(roomTypes))
	for _, rt := range roomTypes {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO room_types (code, name, description, base_nightly_rate, currency, capacity, area_sqm, bed_type, amenities, is_bookable, created_at, updated_at)
			VALUES ($1, $2, $3, $4::numeric, 'VND', $5, $6::numeric, $7, $8::jsonb, true, $9, $9)
			ON CONFLICT (code) DO UPDATE SET code = EXCLUDED.code
			RETURNING id`,
			rt.code, rt.name, rt.description, rt.rate, rt.capacity, rt.area, rt.bedType, rt.amenities, seedStart,
		).Scan(&id)
		if err != nil {
			return fmt.Errorf("seed room type %s: %w", rt.code, err)
		}
		roomTypeIDs[rt.code] = id
	}

	// 3. Seed 12 Physical Rooms across 3 floors (including 1 room in maintenance).
	rooms := []struct {
		code     string
		name     string
		rtCode   string
		floor    int
		capacity int
		status   string
	}{
		{"101", "Phòng 101", "STD", 1, 2, "available"},
		{"102", "Phòng 102", "STD", 1, 2, "available"},
		{"103", "Phòng 103", "STD", 1, 2, "available"},
		{"104", "Phòng 104", "DLX", 1, 2, "available"},
		{"201", "Phòng 201", "DLX", 2, 2, "available"},
		{"202", "Phòng 202", "DLX", 2, 2, "available"},
		{"203", "Phòng 203", "FAM", 2, 4, "available"},
		{"204", "Phòng 204", "FAM", 2, 4, "available"},
		{"301", "Phòng 301", "STE", 3, 3, "available"},
		{"302", "Phòng 302", "STE", 3, 3, "available"},
		{"303", "Phòng 303", "DLX", 3, 2, "available"},
		{"304", "Phòng 304", "STD", 3, 2, "maintenance"},
	}

	roomIDs := make(map[string]uuid.UUID, len(rooms))
	for _, rm := range rooms {
		var id uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO rooms (code, name, room_type_id, floor, capacity, operational_status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
			ON CONFLICT (code) DO UPDATE SET code = EXCLUDED.code
			RETURNING id`,
			rm.code, rm.name, roomTypeIDs[rm.rtCode], rm.floor, rm.capacity, rm.status, seedStart,
		).Scan(&id)
		if err != nil {
			return fmt.Errorf("seed room %s: %w", rm.code, err)
		}
		roomIDs[rm.code] = id
	}

	// Ensure maintenance room 304 has an initial room_state_history record (idempotent).
	if _, err := pool.Exec(ctx, `
		INSERT INTO room_state_history (room_id, from_status, to_status, reason, occurred_at)
		SELECT $1, 'available', 'maintenance', 'Bảo trì hệ thống điều hòa định kỳ (Demo)', $2
		WHERE NOT EXISTS (
			SELECT 1 FROM room_state_history WHERE room_id = $1 AND to_status = 'maintenance'
		)`, roomIDs["304"], seedStart.Add(time.Hour)); err != nil {
		return fmt.Errorf("seed maintenance history: %w", err)
	}

	// 4. Seed 6 Hotel Services (VAT-exclusive).
	services := []struct {
		code        string
		name        string
		category    string
		unitPrice   string
		description string
	}{
		{"BF-BUFFET", "Ăn sáng Buffet", "food_beverage", "250000.00", "Buffet sáng quốc tế tại nhà hàng tầng 1."},
		{"LAUNDRY", "Giặt ủi nhanh", "laundry", "120000.00", "Dịch vụ giặt ủi lấy trong ngày."},
		{"MINIBAR", "Gói Minibar tiêu chuẩn", "food_beverage", "180000.00", "Nước giải khát và đồ ăn nhẹ tại phòng."},
		{"AIRPORT-PICKUP", "Đưa đón sân bay", "transport", "450000.00", "Xe riêng đưa đón sân bay Tân Sơn Nhất 1 chiều."},
		{"SPA-MASSAGE", "Massage thư giãn 60 phút", "wellness", "600000.00", "Liệu trình massage toàn thân tại Spa tầng 4."},
		{"EXTRA-BED", "Giường phụ (Extra Bed)", "room_addon", "350000.00", "Bố trí thêm 1 giường phụ theo đêm."},
	}
	for _, svc := range services {
		if _, err := pool.Exec(ctx, `
			INSERT INTO service_catalog (code, name, category, unit_price, currency, description, is_active, created_at, updated_at)
			VALUES ($1, $2, $3, $4::numeric, 'VND', $5, true, $6, $6)
			ON CONFLICT (code) DO NOTHING`,
			svc.code, svc.name, svc.category, svc.unitPrice, svc.description, seedStart,
		); err != nil {
			return fmt.Errorf("seed service %s: %w", svc.code, err)
		}
	}

	// 5. Seed 3 Sample Staff Accounts (Quản lý, Lễ tân, Kế toán).
	staffAccounts := []struct {
		email    string
		name     string
		empCode  string
		phone    string
		position string
		roleCode string
	}{
		{"manager@hotel.local", "Nguyễn Quản Lý", "EMP-MGR-01", "0901000001", "Quản lý khách sạn", "hotel-manager"},
		{"receptionist@hotel.local", "Trần Lễ Tân", "EMP-FD-01", "0901000002", "Nhân viên lễ tân", "front-desk"},
		{"accountant@hotel.local", "Lê Kế Toán", "EMP-ACC-01", "0901000003", "Nhân viên kế toán", "accounting"},
	}

	staffUserIDs := make(map[string]uuid.UUID, len(staffAccounts))
	for _, st := range staffAccounts {
		uid, err := ensureUserWithPassword(ctx, pool, st.email, st.name, "staff", passwordHash, seedStart)
		if err != nil {
			return fmt.Errorf("seed staff user %s: %w", st.email, err)
		}
		staffUserIDs[st.email] = uid

		if _, err := pool.Exec(ctx, `
			INSERT INTO employees (user_id, employee_code, full_name, phone, email, position_title, employment_status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'active', $7, $7)
			ON CONFLICT (email) DO NOTHING`,
			uid, st.empCode, st.name, st.phone, st.email, st.position, seedStart,
		); err != nil {
			return fmt.Errorf("seed employee %s: %w", st.email, err)
		}

		if _, err := pool.Exec(ctx, `
			INSERT INTO user_roles (user_id, role_id)
			SELECT $1, r.id FROM roles r WHERE r.code = $2
			ON CONFLICT (user_id, role_id) DO NOTHING`,
			uid, st.roleCode,
		); err != nil {
			return fmt.Errorf("assign role %s to %s: %w", st.roleCode, st.email, err)
		}
	}

	// 6. Seed 2 Sample Customer Accounts with wallets & initial balance.
	demoCustomers := []struct {
		email          string
		name           string
		phone          string
		initialDeposit string
		idemKey        string
	}{
		{"customer1@example.com", "Phạm Minh Anh", "0902000001", "5000000.00", "demo-seed-deposit-cust1"},
		{"customer2@example.com", "Hoàng Gia Bảo", "0902000002", "3000000.00", "demo-seed-deposit-cust2"},
	}

	customerIDs := make(map[string]uuid.UUID, len(demoCustomers))
	for _, cu := range demoCustomers {
		uid, err := ensureUserWithPassword(ctx, pool, cu.email, cu.name, "customer", passwordHash, seedStart)
		if err != nil {
			return fmt.Errorf("seed customer user %s: %w", cu.email, err)
		}

		var cid uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO customers (user_id, full_name, phone, email, nationality_code, source, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 'VN', 'online', $5, $5)
			ON CONFLICT (user_id) DO UPDATE SET full_name = EXCLUDED.full_name
			RETURNING id`,
			uid, cu.name, cu.phone, cu.email, seedStart,
		).Scan(&cid); err != nil {
			return fmt.Errorf("seed customer %s: %w", cu.email, err)
		}
		customerIDs[cu.email] = cid

		var wid uuid.UUID
		if err := pool.QueryRow(ctx, `
			INSERT INTO wallets (customer_id, available_balance, held_balance, currency, created_at, updated_at)
			VALUES ($1, 0.00, 0.00, 'VND', $2, $2)
			ON CONFLICT (customer_id) DO UPDATE SET customer_id = EXCLUDED.customer_id
			RETURNING id`,
			cid, seedStart,
		).Scan(&wid); err != nil {
			return fmt.Errorf("seed wallet %s: %w", cu.email, err)
		}

		// Idempotent initial manual deposit via unique idempotency_key.
		tag, err := pool.Exec(ctx, `
			INSERT INTO wallet_ledger_entries (wallet_id, entry_type, amount, available_after, held_after, idempotency_key, note, created_by, created_at)
			VALUES ($1, 'manual_deposit', $2::numeric, $2::numeric, 0.00, $3, 'Nạp ví mẫu khởi tạo demo', $4, $5)
			ON CONFLICT (idempotency_key) DO NOTHING`,
			wid, cu.initialDeposit, cu.idemKey, staffUserIDs["accountant@hotel.local"], seedStart,
		)
		if err != nil {
			return fmt.Errorf("seed wallet deposit %s: %w", cu.email, err)
		}
		if tag.RowsAffected() > 0 {
			if _, err := pool.Exec(ctx, `
				UPDATE wallets
				SET available_balance = available_balance + $2::numeric, updated_at = $3, version = version + 1
				WHERE id = $1`,
				wid, cu.initialDeposit, seedStart,
			); err != nil {
				return fmt.Errorf("credit wallet %s: %w", cu.email, err)
			}
		}
	}

	// 7. Seed historical paid bookings/stays (idempotent by reference_code) so revenue & cohort reports show real data immediately.
	receptionistID := staffUserIDs["receptionist@hotel.local"]
	cust1ID := customerIDs["customer1@example.com"]
	cust2ID := customerIDs["customer2@example.com"]

	histBookings := []struct {
		ref        string
		customerID uuid.UUID
		roomCode   string
		rtCode     string
		daysAgo    int
		nights     int
		nightly    string
		subtotal   string
		vat        string
		total      string
		source     string
	}{
		{"BK-DEMO-001", cust1ID, "101", "STD", 10, 2, "900000.00", "1800000.00", "180000.00", "1980000.00", "sepay"},
		{"BK-DEMO-002", cust1ID, "201", "DLX", 2, 1, "1400000.00", "1400000.00", "140000.00", "1540000.00", "wallet"},
		{"BK-DEMO-003", cust2ID, "301", "STE", 4, 2, "2600000.00", "5200000.00", "520000.00", "5720000.00", "sepay"},
	}

	for _, hb := range histBookings {
		createdAt := now.AddDate(0, 0, -hb.daysAgo)
		ciDate := createdAt.Format("2006-01-02")
		coDate := createdAt.AddDate(0, 0, hb.nights).Format("2006-01-02")
		stayRange := fmt.Sprintf("[%s,%s)", ciDate, coDate)

		var bookingID uuid.UUID
		err := pool.QueryRow(ctx, `
			INSERT INTO bookings (
				reference_code, customer_id, room_id, room_type_id, stay,
				adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
				subtotal_amount, vat_amount, total_amount, currency, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5::daterange,
				2, 0, 'checked_out', $6::numeric, $7, 0.1000,
				$8::numeric, $9::numeric, $10::numeric, 'VND', $11, $11
			)
			ON CONFLICT (reference_code) DO NOTHING
			RETURNING id`,
			hb.ref, hb.customerID, roomIDs[hb.roomCode], roomTypeIDs[hb.rtCode], stayRange,
			hb.nightly, vatRateID, hb.subtotal, hb.vat, hb.total, createdAt,
		).Scan(&bookingID)
		if err != nil {
			// Already exists (pgx.ErrNoRows) -> skip payment & stay creation.
			continue
		}

		ciAt := time.Date(createdAt.Year(), createdAt.Month(), createdAt.Day(), 14, 0, 0, 0, loc)
		coAt := time.Date(createdAt.Year(), createdAt.Month(), createdAt.Day()+hb.nights, 12, 0, 0, 0, loc)
		if _, err := pool.Exec(ctx, `
			INSERT INTO stays (booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, note, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5, 'Demo historical stay', $3, $4)
			ON CONFLICT (booking_id) DO NOTHING`,
			bookingID, roomIDs[hb.roomCode], ciAt, coAt, receptionistID,
		); err != nil {
			return fmt.Errorf("seed demo stay %s: %w", hb.ref, err)
		}

		var piID uuid.UUID
		walletAmt, bankAmt := "0.00", hb.total
		if hb.source == "wallet" {
			walletAmt, bankAmt = hb.total, "0.00"
		}
		if err := pool.QueryRow(ctx, `
			INSERT INTO payment_intents (customer_id, booking_id, total_amount, wallet_amount, bank_amount, currency, status, expires_at, idempotency_key, created_at, updated_at)
			VALUES ($1, $2, $3::numeric, $4::numeric, $5::numeric, 'VND', 'paid', $6, $7, $6, $6)
			RETURNING id`,
			hb.customerID, bookingID, hb.total, walletAmt, bankAmt, createdAt.Add(5*time.Minute), "demo-pi-"+hb.ref,
		).Scan(&piID); err != nil {
			return fmt.Errorf("seed demo payment_intent %s: %w", hb.ref, err)
		}

		if _, err := pool.Exec(ctx, `
			INSERT INTO payment_allocations (payment_intent_id, booking_id, amount, source, settled_at)
			VALUES ($1, $2, $3::numeric, $4, $5)`,
			piID, bookingID, hb.total, hb.source, createdAt.Add(5*time.Minute),
		); err != nil {
			return fmt.Errorf("seed demo payment_allocation %s: %w", hb.ref, err)
		}
	}

	// 8. Seed 7 days of historical 19:00 daily occupancy snapshots (idempotent via ON CONFLICT DO NOTHING).
	for dOffset := 7; dOffset >= 1; dOffset-- {
		bizDate := now.AddDate(0, 0, -dOffset)
		dateStr := bizDate.Format("2006-01-02")
		snapAt := time.Date(bizDate.Year(), bizDate.Month(), bizDate.Day(), 19, 0, 0, 0, loc)
		occupied := 2 + (dOffset % 5) // 2..6 rooms out of 11 available (12 total - 1 maintenance)
		rate := decimal.NewFromInt(int64(occupied)).DivRound(decimal.NewFromInt(11), 4).StringFixed(4)
		if _, err := pool.Exec(ctx, `
			INSERT INTO daily_occupancy_snapshots (business_date, captured_at, total_rooms, maintenance_rooms, available_rooms, occupied_rooms, occupancy_rate, is_backfilled, created_at)
			VALUES ($1::date, $2, 12, 1, 11, $3, $4::numeric, true, $5)
			ON CONFLICT (business_date) DO NOTHING`,
			dateStr, snapAt, occupied, rate, now,
		); err != nil {
			return fmt.Errorf("seed occupancy snapshot %s: %w", dateStr, err)
		}
	}

	logger.Info("demo seed completed idempotently",
		slog.Int("room_types", len(roomTypes)),
		slog.Int("rooms", len(rooms)),
		slog.Int("services", len(services)),
		slog.Int("staff_accounts", len(staffAccounts)),
		slog.Int("customer_accounts", len(demoCustomers)),
		slog.String("demo_password", demoPassword),
	)
	return nil
}

func ensureUserWithPassword(ctx context.Context, pool *pgxpool.Pool, email, displayName, kind, passwordHash string, createdAt time.Time) (uuid.UUID, error) {
	var userID uuid.UUID
	err := pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, kind, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'active', $4, $4)
		ON CONFLICT (email) DO UPDATE SET display_name = EXCLUDED.display_name
		RETURNING id`,
		email, displayName, kind, createdAt,
	).Scan(&userID)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO user_credentials (user_id, password_hash, password_changed_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO NOTHING`,
		userID, passwordHash, createdAt,
	); err != nil {
		return uuid.Nil, err
	}
	return userID, nil
}
