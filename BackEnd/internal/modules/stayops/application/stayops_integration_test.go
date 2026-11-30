package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	bookingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/persistence/postgres"
	identityapp "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/application"
	identitypg "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/persistence/postgres"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	peoplepg "github.com/trandinh0506/hotel-management/backend/internal/modules/people/persistence/postgres"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	pricingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/persistence/postgres"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	propertypg "github.com/trandinh0506/hotel-management/backend/internal/modules/property/persistence/postgres"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	rbacpg "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/persistence/postgres"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	stayopshttp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/delivery/http"
	stayopspg "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/persistence/postgres"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	walletpg "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/persistence/postgres"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/testutil"
)

type stayopsHarness struct {
	pool        *pgxpool.Pool
	clk         *clock.FixedClock
	txRunner    *db.PgxTxRunner
	auditSvc    *auditapp.Service
	identitySvc *identityapp.Service
	rbacSvc     *rbacapp.Service
	peopleSvc   *peopleapp.Service
	propertySvc *propertyapp.Service
	pricingSvc  *pricingapp.Service
	bookingSvc  *bookingapp.Service
	walletSvc   *walletapp.Service
	stayopsSvc  *stayopsapp.Service
	admin       auth.Principal
	customerA   auth.Principal
	customerAID uuid.UUID
	customerB   auth.Principal
	customerBID uuid.UUID
	roomTypeID  uuid.UUID
	room1ID     uuid.UUID
	room2ID     uuid.UUID
}

func setupStayOpsHarness(t *testing.T) *stayopsHarness {
	t.Helper()
	ctx := context.Background()
	pgEnv := testutil.StartPostgres(t)
	pool := pgEnv.Pool

	txRunner := db.NewTxRunner(pool)
	clk := clock.NewFixed(time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC))
	idGen := id.NewUUIDGenerator()

	auditSvc := auditapp.NewService(auditpg.NewRepository(pool), clk, idGen)
	tokenMgr := auth.NewTokenManager("test-access-secret-32-bytes-long!!", 15*time.Minute, 7*24*time.Hour, clk)
	identitySvc := identityapp.NewService(txRunner, identitypg.NewRepository(pool), auditSvc, auditSvc, clk, idGen).
		WithTokenManager(tokenMgr)
	rbacSvc := rbacapp.NewService(txRunner, rbacpg.NewRepository(pool), identitySvc, auditSvc, clk, idGen)
	if err := rbacSvc.SeedRBAC(ctx); err != nil {
		t.Fatalf("seed rbac: %v", err)
	}
	peopleSvc := peopleapp.NewService(txRunner, peoplepg.NewRepository(pool), identitySvc, rbacSvc, auditSvc, auditSvc, clk, idGen)
	identitySvc.SetCustomerRegistrationHook(peopleSvc)
	propertySvc := propertyapp.NewService(txRunner, propertypg.NewRepository(pool), rbacSvc, auditSvc, clk, idGen)
	pricingSvc := pricingapp.NewService(txRunner, pricingpg.NewRepository(pool), propertySvc, rbacSvc, auditSvc, clk, idGen)
	bookingSvc := bookingapp.NewService(txRunner, bookingpg.NewRepository(pool), propertySvc, propertySvc, pricingSvc, peopleSvc, rbacSvc, auditSvc, auditSvc, clk, idGen)
	walletSvc := walletapp.NewService(txRunner, walletpg.NewRepository(pool), peopleSvc, bookingSvc, rbacSvc, auditSvc, auditSvc, clk, idGen)
	peopleSvc.SetWalletProvisionerHook(walletSvc)
	bookingSvc.SetLifecycleHook(walletSvc)

	stayopsSvc := stayopsapp.NewService(
		txRunner,
		stayopspg.NewRepository(pool),
		bookingSvc,
		propertySvc,
		propertySvc,
		pricingSvc,
		walletSvc,
		peopleSvc,
		rbacSvc,
		auditSvc,
		auditSvc,
		clk,
		idGen,
	)

	// Bootstrap Root Admin.
	adminUser, err := rbacSvc.BootstrapRootAdmin(ctx, rbacapp.BootstrapAdminParams{
		Email:       "admin@hotel.local",
		Password:    "StrongPass!123",
		DisplayName: "Root Admin",
	})
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	admin := auth.Principal{
		UserID: adminUser.RootUserID,
		Kind:   "staff",
	}

	// Register Customer A and Customer B.
	regA, err := identitySvc.RegisterCustomer(ctx, identityapp.RegisterCustomerParams{
		Email:       "cust-a@example.com",
		Password:    "StrongPass!123",
		DisplayName: "Nguyen Van A",
		Phone:       "0901111111",
	})
	if err != nil {
		t.Fatalf("register customer A: %v", err)
	}
	custA, err := peopleSvc.GetCustomerByUserID(ctx, regA.User.ID)
	if err != nil {
		t.Fatalf("get customer A: %v", err)
	}

	regB, err := identitySvc.RegisterCustomer(ctx, identityapp.RegisterCustomerParams{
		Email:       "cust-b@example.com",
		Password:    "StrongPass!123",
		DisplayName: "Tran Thi B",
		Phone:       "0902222222",
	})
	if err != nil {
		t.Fatalf("register customer B: %v", err)
	}
	custB, err := peopleSvc.GetCustomerByUserID(ctx, regB.User.ID)
	if err != nil {
		t.Fatalf("get customer B: %v", err)
	}

	// Create 1 room type and 2 physical rooms.
	rt, err := propertySvc.CreateRoomType(ctx, admin, propertyapp.CreateRoomTypeParams{
		Code:            "DLX",
		Name:            "Deluxe Room",
		Capacity:        2,
		BaseNightlyRate: decimal.NewFromInt(1_000_000),
		Currency:        "VND",
	})
	if err != nil {
		t.Fatalf("create room type: %v", err)
	}
	r1, err := propertySvc.CreateRoom(ctx, admin, propertyapp.CreateRoomParams{
		RoomTypeID: rt.ID,
		Code:       "101",
		Name:       "Room 101",
		Floor:      1,
	})
	if err != nil {
		t.Fatalf("create room 101: %v", err)
	}
	r2, err := propertySvc.CreateRoom(ctx, admin, propertyapp.CreateRoomParams{
		RoomTypeID: rt.ID,
		Code:       "102",
		Name:       "Room 102",
		Floor:      1,
	})
	if err != nil {
		t.Fatalf("create room 102: %v", err)
	}

	return &stayopsHarness{
		pool:        pool,
		clk:         clk,
		txRunner:    txRunner,
		auditSvc:    auditSvc,
		identitySvc: identitySvc,
		rbacSvc:     rbacSvc,
		peopleSvc:   peopleSvc,
		propertySvc: propertySvc,
		pricingSvc:  pricingSvc,
		bookingSvc:  bookingSvc,
		walletSvc:   walletSvc,
		stayopsSvc:  stayopsSvc,
		admin:       admin,
		customerA:   auth.Principal{UserID: regA.User.ID, Kind: "customer"},
		customerAID: custA.ID,
		customerB:   auth.Principal{UserID: regB.User.ID, Kind: "customer"},
		customerBID: custB.ID,
		roomTypeID:  rt.ID,
		room1ID:     r1.ID,
		room2ID:     r2.ID,
	}
}

func errCode(err error) string {
	var ae *apperror.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestCheckInWorkflow(t *testing.T) {
	ctx := context.Background()
	h := setupStayOpsHarness(t)

	// 1. Create a walk-in booking (staff-confirmed without prepayment).
	walkInBooking, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerAID,
		RoomID:         &h.room1ID,
		CheckIn:        "2026-12-01",
		CheckOut:       "2026-12-03",
		Adults:         2,
		Children:       0,
		IdempotencyKey: "walkin-bk-1",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Nguyen Van A",
			Phone:    "0901111111",
		},
	})
	if err != nil {
		t.Fatalf("create walk-in booking: %v", err)
	}

	// Pending booking cannot be checked in -> 409 Conflict, 0 DB changes.
	_, err = h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{
		BookingID: walkInBooking.ID,
		Note:      "Should fail while pending",
	})
	if err == nil || errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 conflict checking in pending booking, got: %v", err)
	}
	var stayCount int
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stays WHERE booking_id = $1`, walkInBooking.ID).Scan(&stayCount); err != nil {
		t.Fatalf("query stays count: %v", err)
	}
	if stayCount != 0 {
		t.Fatalf("expected 0 stays after rejected pending check-in, got %d", stayCount)
	}

	// Staff confirms walk-in booking (no prepayment).
	walkInBooking, err = h.bookingSvc.ConfirmBooking(ctx, h.admin, walkInBooking.ID, "walk-in confirmed at front desk")
	if err != nil {
		t.Fatalf("confirm walk-in booking: %v", err)
	}

	// Customer cannot check in -> 403 Forbidden.
	_, err = h.stayopsSvc.CheckIn(ctx, h.customerA, stayopsapp.CheckInParams{
		BookingID: walkInBooking.ID,
	})
	if err == nil || errCode(err) != apperror.CodeForbidden {
		t.Fatalf("expected 403 forbidden for customer check-in, got: %v", err)
	}

	// Put room 101 into maintenance -> check-in MUST fail with 409 and rollback booking status!
	if _, err := h.propertySvc.TransitionMaintenance(ctx, h.admin, propertyapp.TransitionMaintenanceParams{
		RoomID: h.room1ID,
		Action: "enter",
		Reason: "AC repair",
	}); err != nil {
		t.Fatalf("enter maintenance: %v", err)
	}
	_, err = h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{
		BookingID: walkInBooking.ID,
	})
	if err == nil || errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 conflict when room is in maintenance, got: %v", err)
	}
	// Verify full transaction rollback: booking is still confirmed, 0 stays exist.
	reloadedBk, err := h.bookingSvc.GetBookingByID(ctx, walkInBooking.ID)
	if err != nil {
		t.Fatalf("reload booking: %v", err)
	}
	if reloadedBk.Status != "confirmed" {
		t.Fatalf("expected booking to stay confirmed after rolled-back check-in, got %s", reloadedBk.Status)
	}
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stays WHERE booking_id = $1`, walkInBooking.ID).Scan(&stayCount); err != nil {
		t.Fatalf("query stays count: %v", err)
	}
	if stayCount != 0 {
		t.Fatalf("expected 0 stays after rolled-back check-in, got %d", stayCount)
	}

	// Exit maintenance so room 101 is available again.
	if _, err := h.propertySvc.MarkReady(ctx, h.admin, h.room1ID, "AC repaired", nil); err != nil {
		t.Fatalf("mark room 101 ready: %v", err)
	}

	// Check-in walk-in confirmed booking succeeds!
	checkInRes, err := h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{
		BookingID: walkInBooking.ID,
		Note:      "Walk-in guest arrived with 2 bags",
	})
	if err != nil {
		t.Fatalf("check-in walk-in booking: %v", err)
	}
	if checkInRes.Stay.BookingID != walkInBooking.ID || checkInRes.Stay.RoomID != h.room1ID {
		t.Fatalf("unexpected stay linkage: %+v", checkInRes.Stay)
	}
	if checkInRes.Booking.Status != "checked_in" {
		t.Fatalf("expected booking checked_in, got %s", checkInRes.Booking.Status)
	}
	if checkInRes.Room.OperationalStatus != "occupied" {
		t.Fatalf("expected room occupied, got %s", checkInRes.Room.OperationalStatus)
	}

	// Verify booking_status_history, room_state_history, and audit_events were recorded.
	var bkHistCount, rmHistCount, auditCount int
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM booking_status_history WHERE booking_id = $1 AND to_status = 'checked_in'`, walkInBooking.ID).Scan(&bkHistCount); err != nil {
		t.Fatalf("query booking_status_history: %v", err)
	}
	if bkHistCount != 1 {
		t.Fatalf("expected 1 checked_in booking_status_history row, got %d", bkHistCount)
	}
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM room_state_history WHERE room_id = $1 AND to_status = 'occupied'`, h.room1ID).Scan(&rmHistCount); err != nil {
		t.Fatalf("query room_state_history: %v", err)
	}
	if rmHistCount != 1 {
		t.Fatalf("expected 1 occupied room_state_history row, got %d", rmHistCount)
	}
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action = 'stayops.checked_in' AND resource_id = $1`, checkInRes.Stay.ID).Scan(&auditCount); err != nil {
		t.Fatalf("query audit_events: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("expected 1 stayops.checked_in audit event, got %d", auditCount)
	}

	// Duplicate check-in -> 409 Conflict.
	_, err = h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{
		BookingID: walkInBooking.ID,
	})
	if err == nil || errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 conflict on duplicate check-in, got: %v", err)
	}

	// 2. Online paid booking (paid via wallet) check-in via HTTP endpoint.
	onlineBooking, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerBID,
		RoomID:         &h.room2ID,
		CheckIn:        "2026-12-01",
		CheckOut:       "2026-12-02",
		Adults:         1,
		Children:       0,
		IdempotencyKey: "online-bk-1",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Tran Thi B",
			Phone:    "0902222222",
		},
	})
	if err != nil {
		t.Fatalf("create online booking: %v", err)
	}
	if _, err := h.walletSvc.ManualDeposit(ctx, h.admin, walletapp.ManualDepositParams{
		CustomerID:     h.customerBID,
		Amount:         decimal.NewFromInt(5_000_000),
		Note:           "Top-up for online payment",
		IdempotencyKey: "dep-cust-b-1",
	}); err != nil {
		t.Fatalf("deposit customer B: %v", err)
	}
	if _, err := h.walletSvc.CreatePaymentIntent(ctx, h.customerB, walletapp.CreatePaymentIntentParams{
		BookingID:      &onlineBooking.ID,
		WalletAmount:   onlineBooking.TotalAmount,
		IdempotencyKey: "pay-online-bk-1",
	}); err != nil {
		t.Fatalf("pay online booking via wallet: %v", err)
	}

	gin.SetMode(gin.TestMode)
	handler := stayopshttp.NewHandler(h.stayopsSvc, h.rbacSvc)
	router := platformhttp.NewRouter(platformhttp.RouterConfig{}, func(api *gin.RouterGroup) {
		injectAdmin := func(c *gin.Context) {
			c.Request = c.Request.WithContext(auth.WithPrincipal(c.Request.Context(), h.admin))
			c.Next()
		}
		handler.RegisterRoutes(api, injectAdmin)
	})

	body, _ := json.Marshal(map[string]string{"note": "Checked in online paid guest"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bookings/"+onlineBooking.ID.String()+"/check-in", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected HTTP 201 on check-in, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify CountOccupiedStaysAt reports 2 occupied stays at 2026-12-01 19:00 UTC.
	occCount, err := h.stayopsSvc.CountOccupiedStaysAt(ctx, time.Date(2026, 12, 1, 19, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("CountOccupiedStaysAt: %v", err)
	}
	if occCount != 2 {
		t.Fatalf("expected 2 occupied stays at 19:00, got %d", occCount)
	}
}

func TestStayServiceConsumptions(t *testing.T) {
	ctx := context.Background()
	h := setupStayOpsHarness(t)

	// Create confirmed booking & check in.
	bk, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerAID,
		RoomID:         &h.room1ID,
		CheckIn:        "2026-12-01",
		CheckOut:       "2026-12-03",
		Adults:         2,
		Children:       0,
		IdempotencyKey: "svc-bk-1",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Nguyen Van A",
			Phone:    "0901111111",
		},
	})
	if err != nil {
		t.Fatalf("create booking: %v", err)
	}
	if _, err := h.bookingSvc.ConfirmBooking(ctx, h.admin, bk.ID, "walkin"); err != nil {
		t.Fatalf("confirm booking: %v", err)
	}
	ciRes, err := h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{BookingID: bk.ID})
	if err != nil {
		t.Fatalf("check in: %v", err)
	}
	stayID := ciRes.Stay.ID

	// Create 2 ancillary services in service_catalog.
	laundry, err := h.propertySvc.CreateService(ctx, h.admin, propertyapp.CreateServiceParams{
		Code:      "LAUNDRY",
		Name:      "Express Laundry",
		Category:  "laundry",
		UnitPrice: decimal.NewFromInt(100_000),
		Currency:  "VND",
	})
	if err != nil {
		t.Fatalf("create laundry service: %v", err)
	}
	spa, err := h.propertySvc.CreateService(ctx, h.admin, propertyapp.CreateServiceParams{
		Code:      "SPA60",
		Name:      "60-Min Massage",
		Category:  "spa",
		UnitPrice: decimal.NewFromInt(300_000),
		Currency:  "VND",
	})
	if err != nil {
		t.Fatalf("create spa service: %v", err)
	}

	// Add 2 services to open stay (default active VAT in migration 005 is 10%).
	c1, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    stayID,
		ServiceID: laundry.ID,
		Quantity:  decimal.NewFromInt(2),
	})
	if err != nil {
		t.Fatalf("add laundry consumption: %v", err)
	}
	if !c1.SubtotalAmount.Equal(decimal.NewFromInt(200_000)) {
		t.Fatalf("expected laundry subtotal 200000, got %s", c1.SubtotalAmount)
	}
	if !c1.VatAmount.Equal(decimal.NewFromInt(20_000)) {
		t.Fatalf("expected laundry vat 20000 (10%%), got %s", c1.VatAmount)
	}
	if !c1.TotalAmount.Equal(decimal.NewFromInt(220_000)) {
		t.Fatalf("expected laundry total 220000, got %s", c1.TotalAmount)
	}

	h.clk.Advance(time.Minute)
	c2, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    stayID,
		ServiceID: spa.ID,
		Quantity:  decimal.NewFromInt(1),
	})
	if err != nil {
		t.Fatalf("add spa consumption: %v", err)
	}
	if !c2.TotalAmount.Equal(decimal.NewFromInt(330_000)) {
		t.Fatalf("expected spa total 330000, got %s", c2.TotalAmount)
	}

	// Mutate laundry price to 500,000, deactivate spa, and switch active VAT rate to 8%!
	newPrice := decimal.NewFromInt(500_000)
	if _, err := h.propertySvc.UpdateService(ctx, h.admin, propertyapp.UpdateServiceParams{
		ID:              laundry.ID,
		UnitPrice:       &newPrice,
		ExpectedVersion: laundry.Version,
	}); err != nil {
		t.Fatalf("update laundry price: %v", err)
	}
	if _, err := h.propertySvc.DeactivateService(ctx, h.admin, spa.ID, nil); err != nil {
		t.Fatalf("deactivate spa: %v", err)
	}
	if _, err := h.pricingSvc.CreateVATRate(ctx, h.admin, pricingapp.CreateVATRateParams{
		Code:     "VAT8_NEW",
		Name:     "VAT 8%",
		Rate:     decimal.RequireFromString("0.08"),
		IsActive: true,
	}); err != nil {
		t.Fatalf("create 8%% VAT rate: %v", err)
	}

	// GET stay services MUST preserve immutable snapshots (200k + 300k = 500k subtotal, 50k VAT, 550k total).
	summary, err := h.stayopsSvc.ListStayServices(ctx, h.customerA, stayID)
	if err != nil {
		t.Fatalf("owner list stay services: %v", err)
	}
	if len(summary.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(summary.Items))
	}
	if !summary.Items[0].UnitPriceSnapshot.Equal(decimal.NewFromInt(100_000)) {
		t.Fatalf("expected immutable laundry unit price 100000, got %s", summary.Items[0].UnitPriceSnapshot)
	}
	if !summary.SubtotalAmount.Equal(decimal.NewFromInt(500_000)) || !summary.VatAmount.Equal(decimal.NewFromInt(50_000)) || !summary.TotalAmount.Equal(decimal.NewFromInt(550_000)) {
		t.Fatalf("expected immutable totals 500000/50000/550000, got %s/%s/%s", summary.SubtotalAmount, summary.VatAmount, summary.TotalAmount)
	}

	// Customer B cannot read Customer A's stay services -> 403 Forbidden.
	if _, err := h.stayopsSvc.ListStayServices(ctx, h.customerB, stayID); errCode(err) != apperror.CodeForbidden {
		t.Fatalf("expected 403 for non-owner customer B, got: %v", err)
	}

	// Adding deactivated spa service MUST fail with 409 Conflict.
	if _, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    stayID,
		ServiceID: spa.ID,
		Quantity:  decimal.NewFromInt(1),
	}); errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 adding deactivated service, got: %v", err)
	}

	// Adding service to a checked-out stay MUST fail with 409 Conflict.
	if _, err := h.pool.Exec(ctx, `UPDATE stays SET checked_out_at = $2, checked_out_by = $3 WHERE id = $1`, stayID, h.clk.Now().Add(time.Hour), h.admin.UserID); err != nil {
		t.Fatalf("mark stay checked out directly: %v", err)
	}
	if _, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    stayID,
		ServiceID: laundry.ID,
		Quantity:  decimal.NewFromInt(1),
	}); errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 adding service to checked-out stay, got: %v", err)
	}
}

type failingCleaningRoomState struct {
	propertyapp.RoomStateService
}

func (f failingCleaningRoomState) MarkCleaning(_ context.Context, _ uuid.UUID, _ *uuid.UUID, _ string) (propertyapp.Room, error) {
	return propertyapp.Room{}, apperror.Conflict("simulated room cleaning failure")
}

func TestAtomicCheckOutWorkflow(t *testing.T) {
	ctx := context.Background()
	h := setupStayOpsHarness(t)

	// Top up Customer A wallet for online payments.
	if _, err := h.walletSvc.ManualDeposit(ctx, h.admin, walletapp.ManualDepositParams{
		CustomerID:     h.customerAID,
		Amount:         decimal.NewFromInt(10_000_000),
		Note:           "Initial balance",
		IdempotencyKey: "dep-co-1",
	}); err != nil {
		t.Fatalf("deposit: %v", err)
	}

	// Scenario 1: Online 100%-paid booking with NO extra services -> invoice status = paid, remaining_due = 0, room = cleaning.
	bk1, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerAID,
		RoomID:         &h.room1ID,
		CheckIn:        "2026-12-01",
		CheckOut:       "2026-12-02",
		Adults:         2,
		Children:       0,
		IdempotencyKey: "co-bk-1",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Nguyen Van A",
			Phone:    "0901111111",
		},
	})
	if err != nil {
		t.Fatalf("create bk1: %v", err)
	}
	if _, err := h.walletSvc.CreatePaymentIntent(ctx, h.customerA, walletapp.CreatePaymentIntentParams{
		BookingID:      &bk1.ID,
		WalletAmount:   bk1.TotalAmount,
		IdempotencyKey: "pay-co-bk-1",
	}); err != nil {
		t.Fatalf("pay bk1: %v", err)
	}
	if _, err := h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{BookingID: bk1.ID}); err != nil {
		t.Fatalf("check-in bk1: %v", err)
	}

	h.clk.Advance(24 * time.Hour)
	co1, err := h.stayopsSvc.CheckOut(ctx, h.admin, stayopsapp.CheckOutParams{BookingID: bk1.ID})
	if err != nil {
		t.Fatalf("check-out bk1: %v", err)
	}
	if co1.Invoice.Status != "paid" {
		t.Fatalf("expected invoice status paid, got %s", co1.Invoice.Status)
	}
	if !co1.Invoice.RemainingDueAmount.IsZero() {
		t.Fatalf("expected remaining_due 0, got %s", co1.Invoice.RemainingDueAmount)
	}
	if co1.Invoice.PaidAt == nil {
		t.Fatalf("expected paid_at to be set on paid invoice")
	}
	if !co1.Invoice.AlreadyPaidAmount.Equal(bk1.TotalAmount) {
		t.Fatalf("expected already_paid %s, got %s", bk1.TotalAmount, co1.Invoice.AlreadyPaidAmount)
	}
	if len(co1.Lines) != 1 || co1.Lines[0].LineType != "room_charge" {
		t.Fatalf("expected 1 room_charge line, got %+v", co1.Lines)
	}
	if co1.Booking.Status != "checked_out" {
		t.Fatalf("expected booking checked_out, got %s", co1.Booking.Status)
	}
	if co1.Room.OperationalStatus != "cleaning" {
		t.Fatalf("expected room cleaning, got %s", co1.Room.OperationalStatus)
	}
	if co1.Stay.CheckedOutAt == nil {
		t.Fatalf("expected stay.checked_out_at to be set")
	}

	var outboxCount int
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events WHERE event_type = 'stay.checked_out' AND aggregate_id = $1`, co1.Stay.ID).Scan(&outboxCount); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if outboxCount != 1 {
		t.Fatalf("expected 1 stay.checked_out outbox event, got %d", outboxCount)
	}

	// Duplicate checkout -> 409 Conflict.
	if _, err := h.stayopsSvc.CheckOut(ctx, h.admin, stayopsapp.CheckOutParams{BookingID: bk1.ID}); errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 on duplicate checkout, got: %v", err)
	}

	// Scenario 2: Online paid room + 2 extra services -> invoice status = issued, remaining_due == sum(services).
	bk2, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerAID,
		RoomID:         &h.room2ID,
		CheckIn:        "2026-12-02",
		CheckOut:       "2026-12-04",
		Adults:         2,
		Children:       0,
		IdempotencyKey: "co-bk-2",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Nguyen Van A",
			Phone:    "0901111111",
		},
	})
	if err != nil {
		t.Fatalf("create bk2: %v", err)
	}
	if _, err := h.walletSvc.CreatePaymentIntent(ctx, h.customerA, walletapp.CreatePaymentIntentParams{
		BookingID:      &bk2.ID,
		WalletAmount:   bk2.TotalAmount,
		IdempotencyKey: "pay-co-bk-2",
	}); err != nil {
		t.Fatalf("pay bk2: %v", err)
	}
	ci2, err := h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{BookingID: bk2.ID})
	if err != nil {
		t.Fatalf("check-in bk2: %v", err)
	}

	minibar, err := h.propertySvc.CreateService(ctx, h.admin, propertyapp.CreateServiceParams{
		Code:      "MINIBAR",
		Name:      "Minibar Snack",
		Category:  "fnb",
		UnitPrice: decimal.NewFromInt(100_000),
		Currency:  "VND",
	})
	if err != nil {
		t.Fatalf("create minibar: %v", err)
	}
	c1, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    ci2.Stay.ID,
		ServiceID: minibar.ID,
		Quantity:  decimal.NewFromInt(2),
	})
	if err != nil {
		t.Fatalf("add minibar 1: %v", err)
	}
	h.clk.Advance(time.Minute)
	c2, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    ci2.Stay.ID,
		ServiceID: minibar.ID,
		Quantity:  decimal.NewFromInt(1),
	})
	if err != nil {
		t.Fatalf("add minibar 2: %v", err)
	}
	expectedServicesTotal := c1.TotalAmount.Add(c2.TotalAmount)

	// Scenario 3 (Atomic Rollback): Simulate room state transition failure -> verify ZERO invoices/lines & stay stays open!
	failingSvc := stayopsapp.NewService(
		h.txRunner,
		stayopspg.NewRepository(h.pool),
		h.bookingSvc,
		failingCleaningRoomState{h.propertySvc},
		h.propertySvc,
		h.pricingSvc,
		h.walletSvc,
		h.peopleSvc,
		h.rbacSvc,
		h.auditSvc,
		h.auditSvc,
		h.clk,
		id.NewUUIDGenerator(),
	)
	if _, err := failingSvc.CheckOut(ctx, h.admin, stayopsapp.CheckOutParams{BookingID: bk2.ID}); err == nil {
		t.Fatalf("expected checkout to fail when MarkCleaning fails")
	}

	var invCount, lineCount int
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM invoices WHERE booking_id = $1`, bk2.ID).Scan(&invCount); err != nil {
		t.Fatalf("query invoices count: %v", err)
	}
	if invCount != 0 {
		t.Fatalf("expected 0 invoices after rolled-back checkout, got %d", invCount)
	}
	if err := h.pool.QueryRow(ctx, `SELECT COUNT(*) FROM invoice_lines il JOIN invoices i ON i.id = il.invoice_id WHERE i.booking_id = $1`, bk2.ID).Scan(&lineCount); err != nil {
		t.Fatalf("query invoice_lines count: %v", err)
	}
	if lineCount != 0 {
		t.Fatalf("expected 0 invoice_lines after rolled-back checkout, got %d", lineCount)
	}
	reloadedBk2, err := h.bookingSvc.GetBookingByID(ctx, bk2.ID)
	if err != nil {
		t.Fatalf("reload bk2: %v", err)
	}
	if reloadedBk2.Status != "checked_in" {
		t.Fatalf("expected bk2 to remain checked_in after rollback, got %s", reloadedBk2.Status)
	}
	var checkedOutAt *time.Time
	if err := h.pool.QueryRow(ctx, `SELECT checked_out_at FROM stays WHERE id = $1`, ci2.Stay.ID).Scan(&checkedOutAt); err != nil {
		t.Fatalf("query stay checked_out_at: %v", err)
	}
	if checkedOutAt != nil {
		t.Fatalf("expected stay.checked_out_at to remain NULL after rollback")
	}

	// Now run real checkout for bk2 -> succeeds with status = issued and remaining_due == expectedServicesTotal!
	co2, err := h.stayopsSvc.CheckOut(ctx, h.admin, stayopsapp.CheckOutParams{BookingID: bk2.ID})
	if err != nil {
		t.Fatalf("real check-out bk2: %v", err)
	}
	if co2.Invoice.Status != "issued" {
		t.Fatalf("expected invoice status issued, got %s", co2.Invoice.Status)
	}
	if co2.Invoice.PaidAt != nil {
		t.Fatalf("expected paid_at to be nil on issued invoice")
	}
	if !co2.Invoice.RemainingDueAmount.Equal(expectedServicesTotal) {
		t.Fatalf("expected remaining_due %s, got %s", expectedServicesTotal, co2.Invoice.RemainingDueAmount)
	}
	if len(co2.Lines) != 3 {
		t.Fatalf("expected 3 invoice lines (1 room + 2 services), got %d", len(co2.Lines))
	}
	if co2.Room.OperationalStatus != "cleaning" {
		t.Fatalf("expected room 102 cleaning, got %s", co2.Room.OperationalStatus)
	}
}

func TestCounterInvoicePaymentsAndReadAPIs(t *testing.T) {
	ctx := context.Background()
	h := setupStayOpsHarness(t)

	// Deposit 1,000,000 VND into Customer A's wallet for counter wallet settlement.
	if _, err := h.walletSvc.ManualDeposit(ctx, h.admin, walletapp.ManualDepositParams{
		CustomerID:     h.customerAID,
		Amount:         decimal.NewFromInt(1_000_000),
		Note:           "Customer A wallet balance",
		IdempotencyKey: "dep-inv-a-1",
	}); err != nil {
		t.Fatalf("deposit customer A: %v", err)
	}

	// Full Walk-in E2E flow:
	// 1. Create walk-in booking (1 night = 1,000,000 + 10% VAT = 1,100,000 VND).
	walkInBk, _, err := h.bookingSvc.CreateBooking(ctx, h.admin, bookingapp.CreateBookingParams{
		CustomerID:     &h.customerAID,
		RoomID:         &h.room1ID,
		CheckIn:        "2026-12-01",
		CheckOut:       "2026-12-02",
		Adults:         2,
		Children:       0,
		IdempotencyKey: "walkin-e2e-1",
		RepresentativeGuest: bookingapp.GuestSnapshot{
			FullName: "Nguyen Van A",
			Phone:    "0901111111",
		},
	})
	if err != nil {
		t.Fatalf("create walk-in booking: %v", err)
	}

	// 2. Staff confirms walk-in booking (no prepayment).
	if _, err := h.bookingSvc.ConfirmBooking(ctx, h.admin, walkInBk.ID, "walk-in confirmed"); err != nil {
		t.Fatalf("confirm walk-in: %v", err)
	}

	// 3. Check-in.
	ci, err := h.stayopsSvc.CheckIn(ctx, h.admin, stayopsapp.CheckInParams{BookingID: walkInBk.ID})
	if err != nil {
		t.Fatalf("check-in walk-in: %v", err)
	}

	// 4. Add ancillary service (200,000 + 10% VAT = 220,000 VND).
	svcItem, err := h.propertySvc.CreateService(ctx, h.admin, propertyapp.CreateServiceParams{
		Code:      "DINNER",
		Name:      "Room Service Dinner",
		Category:  "fnb",
		UnitPrice: decimal.NewFromInt(200_000),
		Currency:  "VND",
	})
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	if _, err := h.stayopsSvc.AddStayService(ctx, h.admin, stayopsapp.AddStayServiceParams{
		StayID:    ci.Stay.ID,
		ServiceID: svcItem.ID,
		Quantity:  decimal.NewFromInt(1),
	}); err != nil {
		t.Fatalf("add stay service: %v", err)
	}

	// 5. Check-out -> invoice status = issued, remaining_due = 1,320,000 VND, room = cleaning.
	h.clk.Advance(24 * time.Hour)
	co, err := h.stayopsSvc.CheckOut(ctx, h.admin, stayopsapp.CheckOutParams{BookingID: walkInBk.ID})
	if err != nil {
		t.Fatalf("check-out walk-in: %v", err)
	}
	invID := co.Invoice.ID
	if co.Invoice.Status != "issued" {
		t.Fatalf("expected issued invoice, got %s", co.Invoice.Status)
	}
	if !co.Invoice.RemainingDueAmount.Equal(decimal.NewFromInt(1_320_000)) {
		t.Fatalf("expected remaining_due 1320000, got %s", co.Invoice.RemainingDueAmount)
	}
	if co.Room.OperationalStatus != "cleaning" {
		t.Fatalf("expected room cleaning after checkout, got %s", co.Room.OperationalStatus)
	}

	// 6. Pay 500,000 VND in cash -> partially_paid (remaining 820,000).
	p1, err := h.stayopsSvc.RecordInvoicePayment(ctx, h.admin, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invID,
		Method:         stayopsapp.InvoicePaymentMethod("cash"),
		Amount:         decimal.NewFromInt(500_000),
		Note:           "Cash partial payment",
		IdempotencyKey: "pay-cash-1",
	})
	if err != nil {
		t.Fatalf("record cash payment: %v", err)
	}
	if p1.Replayed {
		t.Fatalf("expected Replayed=false on first payment")
	}
	if p1.Invoice.Status != "partially_paid" {
		t.Fatalf("expected partially_paid, got %s", p1.Invoice.Status)
	}
	if !p1.Invoice.RemainingDueAmount.Equal(decimal.NewFromInt(820_000)) {
		t.Fatalf("expected remaining_due 820000, got %s", p1.Invoice.RemainingDueAmount)
	}

	// Replay same Idempotency-Key -> Replayed=true, no double recording.
	p1Replay, err := h.stayopsSvc.RecordInvoicePayment(ctx, h.admin, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invID,
		Method:         stayopsapp.InvoicePaymentMethod("cash"),
		Amount:         decimal.NewFromInt(500_000),
		Note:           "Cash partial payment",
		IdempotencyKey: "pay-cash-1",
	})
	if err != nil {
		t.Fatalf("replay cash payment: %v", err)
	}
	if !p1Replay.Replayed || p1Replay.Payment.ID != p1.Payment.ID {
		t.Fatalf("expected idempotent replay of payment %s, got replayed=%v id=%s", p1.Payment.ID, p1Replay.Replayed, p1Replay.Payment.ID)
	}

	// Overpayment (> 820,000) -> 409 Conflict.
	if _, err := h.stayopsSvc.RecordInvoicePayment(ctx, h.admin, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invID,
		Method:         stayopsapp.InvoicePaymentMethod("cash"),
		Amount:         decimal.NewFromInt(820_001),
		IdempotencyKey: "pay-over-1",
	}); errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 conflict on overpayment, got: %v", err)
	}

	// 7. Pay remaining 820,000 VND via wallet -> wallet decreases by 820,000 (1,000,000 -> 180,000), invoice -> paid!
	p2, err := h.stayopsSvc.RecordInvoicePayment(ctx, h.admin, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invID,
		Method:         stayopsapp.InvoicePaymentMethod("wallet"),
		Amount:         decimal.NewFromInt(820_000),
		Note:           "Wallet settlement at counter",
		IdempotencyKey: "pay-wallet-1",
	})
	if err != nil {
		t.Fatalf("record wallet invoice payment: %v", err)
	}
	if p2.Invoice.Status != "paid" || !p2.Invoice.RemainingDueAmount.IsZero() || p2.Invoice.PaidAt == nil {
		t.Fatalf("expected invoice paid with 0 remaining, got status=%s remaining=%s paidAt=%v", p2.Invoice.Status, p2.Invoice.RemainingDueAmount, p2.Invoice.PaidAt)
	}
	if p2.Payment.WalletLedgerEntryID == nil {
		t.Fatalf("expected wallet_ledger_entry_id to be linked on wallet invoice payment")
	}

	// Verify wallet balance and ledger entry.
	wAfter, err := h.walletSvc.GetWallet(ctx, h.customerA, nil)
	if err != nil {
		t.Fatalf("get customer A wallet: %v", err)
	}
	if !wAfter.AvailableBalance.Equal(decimal.NewFromInt(180_000)) {
		t.Fatalf("expected wallet available_balance 180000, got %s", wAfter.AvailableBalance)
	}
	ledgerPage, err := h.walletSvc.ListLedger(ctx, h.customerA, walletapp.ListLedgerFilter{EntryType: "invoice_payment"})
	if err != nil {
		t.Fatalf("list invoice_payment ledger: %v", err)
	}
	if len(ledgerPage.Data) != 1 || !ledgerPage.Data[0].Amount.Equal(decimal.NewFromInt(820_000)) {
		t.Fatalf("expected 1 invoice_payment ledger entry for 820000, got %+v", ledgerPage.Data)
	}

	// Attempt to pay 1 VND on already-paid invoice -> 409 Conflict.
	if _, err := h.stayopsSvc.RecordInvoicePayment(ctx, h.admin, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invID,
		Method:         stayopsapp.InvoicePaymentMethod("cash"),
		Amount:         decimal.NewFromInt(1),
		IdempotencyKey: "pay-after-paid",
	}); errCode(err) != apperror.CodeConflict {
		t.Fatalf("expected 409 conflict paying already paid invoice, got: %v", err)
	}

	// 8. Room-ready transition (cleaning -> available) via propertySvc.MarkReady.
	readyRoom, err := h.propertySvc.MarkReady(ctx, h.admin, h.room1ID, "Housekeeping completed", nil)
	if err != nil {
		t.Fatalf("mark room ready: %v", err)
	}
	if readyRoom.OperationalStatus != "available" {
		t.Fatalf("expected room 101 available after MarkReady, got %s", readyRoom.OperationalStatus)
	}

	// 9. Invoice read APIs & ownership guard.
	// Negative ownership: Customer B cannot view Customer A's invoice -> 403 Forbidden.
	if _, err := h.stayopsSvc.GetInvoiceDetail(ctx, h.customerB, invID); errCode(err) != apperror.CodeForbidden {
		t.Fatalf("expected 403 for customer B reading customer A invoice, got: %v", err)
	}

	// Customer A reads own invoice detail.
	detail, err := h.stayopsSvc.GetInvoiceDetail(ctx, h.customerA, invID)
	if err != nil {
		t.Fatalf("customer A get invoice detail: %v", err)
	}
	if len(detail.Lines) != 2 || len(detail.Payments) != 2 {
		t.Fatalf("expected 2 lines & 2 counter payments, got %d lines & %d payments", len(detail.Lines), len(detail.Payments))
	}

	// Customer A lists own invoices via /me/invoices.
	myPage, err := h.stayopsSvc.ListMyInvoices(ctx, h.customerA, stayopsapp.ListInvoicesFilter{Limit: 10})
	if err != nil {
		t.Fatalf("list my invoices: %v", err)
	}
	if len(myPage.Data) != 1 || myPage.Data[0].ID != invID {
		t.Fatalf("expected 1 invoice for customer A, got %+v", myPage.Data)
	}

	// Staff lists invoices with status filter.
	staffPage, err := h.stayopsSvc.ListInvoices(ctx, h.admin, stayopsapp.ListInvoicesFilter{
		Status: "paid",
		Limit:  10,
	})
	if err != nil {
		t.Fatalf("staff list invoices: %v", err)
	}
	if len(staffPage.Data) != 1 || staffPage.Data[0].ID != invID {
		t.Fatalf("expected 1 paid invoice in staff list, got %+v", staffPage.Data)
	}

	// 10. Phase 6 InvoicePaymentReader port verification.
	rangeFrom := h.clk.Now().Add(-time.Hour)
	rangeTo := h.clk.Now().Add(time.Hour)
	sumPayments, err := h.stayopsSvc.SumInvoicePaymentsInRange(ctx, rangeFrom, rangeTo)
	if err != nil {
		t.Fatalf("SumInvoicePaymentsInRange: %v", err)
	}
	if !sumPayments.Equal(decimal.NewFromInt(1_320_000)) {
		t.Fatalf("expected counter payments sum 1320000, got %s", sumPayments)
	}
	rangePayments, err := h.stayopsSvc.ListInvoicePaymentsInRange(ctx, rangeFrom, rangeTo)
	if err != nil {
		t.Fatalf("ListInvoicePaymentsInRange: %v", err)
	}
	if len(rangePayments) != 2 {
		t.Fatalf("expected 2 counter payments in range, got %d", len(rangePayments))
	}

	// 11. HTTP smoke test on GET /api/v1/invoices/:id (403 for customer B, 200 for customer A).
	gin.SetMode(gin.TestMode)
	handler := stayopshttp.NewHandler(h.stayopsSvc, h.rbacSvc)
	makeRouter := func(p auth.Principal) *gin.Engine {
		return platformhttp.NewRouter(platformhttp.RouterConfig{}, func(api *gin.RouterGroup) {
			handler.RegisterRoutes(api, func(c *gin.Context) {
				c.Request = c.Request.WithContext(auth.WithPrincipal(c.Request.Context(), p))
				c.Next()
			})
		})
	}

	recB := httptest.NewRecorder()
	makeRouter(h.customerB).ServeHTTP(recB, httptest.NewRequest(http.MethodGet, "/api/v1/invoices/"+invID.String(), nil))
	if recB.Code != http.StatusForbidden {
		t.Fatalf("expected HTTP 403 for customer B, got %d: %s", recB.Code, recB.Body.String())
	}

	recA := httptest.NewRecorder()
	makeRouter(h.customerA).ServeHTTP(recA, httptest.NewRequest(http.MethodGet, "/api/v1/me/invoices", nil))
	if recA.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 for customer A /me/invoices, got %d: %s", recA.Code, recA.Body.String())
	}
}
