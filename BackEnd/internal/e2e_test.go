package internal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	audithttp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/delivery/http"
	auditpg "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/persistence/postgres"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	bookinghttp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/delivery/http"
	bookingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/persistence/postgres"
	bookingredis "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/persistence/redis"
	identityapp "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/application"
	identityhttp "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/delivery/http"
	identitypg "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/persistence/postgres"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	peoplehttp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/delivery/http"
	peoplepg "github.com/trandinh0506/hotel-management/backend/internal/modules/people/persistence/postgres"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	pricinghttp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/delivery/http"
	pricingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/persistence/postgres"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	propertyhttp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/delivery/http"
	propertypg "github.com/trandinh0506/hotel-management/backend/internal/modules/property/persistence/postgres"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	rbachttp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/delivery/http"
	rbacpg "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/persistence/postgres"
	reportingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/application"
	reportinghttp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/delivery/http"
	reportingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/persistence/postgres"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	stayopshttp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/delivery/http"
	stayopspg "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/persistence/postgres"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	wallethttp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/delivery/http"
	walletpg "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/persistence/postgres"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	platformredis "github.com/trandinh0506/hotel-management/backend/internal/platform/redis"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/testutil"
)

// TestFullLifecycle_E2E verifies the complete modular monolith lifecycle across all real modules
// using real PostgreSQL + real Redis (zero mocks):
// register -> wallet deposit -> Redis group hold -> group booking -> split payment (wallet + SePay webhook)
// -> cancel 1 child (auto-refund to wallet) -> check-in -> 19:00 occupancy snapshot -> add service
// -> atomic check-out -> counter cash payment -> room ready -> occupancy/revenue/returning/audit reports.
func TestFullLifecycle_E2E(t *testing.T) {
	ctx := context.Background()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}

	// Start at 2026-06-10 10:00 local time (so booking for 2026-06-15..2026-06-16 is > 48h away for free cancel).
	startTime := time.Date(2026, 6, 10, 10, 0, 0, 0, loc)
	clk := clock.NewFixed(startTime)
	ids := id.NewUUIDGenerator()

	pgEnv := testutil.StartPostgres(t)
	redisEnv := testutil.StartRedis(t)
	redisClient, err := platformredis.NewClient(redisEnv.URL)
	if err != nil {
		t.Fatalf("init redis client: %v", err)
	}
	t.Cleanup(func() { _ = redisClient.Close() })

	pool := pgEnv.Pool
	txRunner := db.NewTxRunner(pool)

	const (
		sepaySecret  = "e2e-sepay-secret-key"
		sepayAccount = "0123456789"
	)

	payloadCipher, err := auth.NewPayloadCipher("e2e-refresh-secret-must-be-at-least-32-bytes!!")
	if err != nil {
		t.Fatalf("payload cipher: %v", err)
	}
	tokenMgr := auth.NewTokenManager("e2e-access-secret-must-be-at-least-32-bytes!!", time.Hour, 24*time.Hour, clk)

	auditSvc := auditapp.NewService(auditpg.NewRepository(pool), clk, ids)
	identitySvc := identityapp.NewService(txRunner, identitypg.NewRepository(pool), auditSvc, auditSvc, clk, ids).
		WithTokenManager(tokenMgr).
		WithPayloadCipher(payloadCipher)
	rbacSvc := rbacapp.NewService(txRunner, rbacpg.NewRepository(pool), identitySvc, auditSvc, clk, ids)
	peopleSvc := peopleapp.NewService(txRunner, peoplepg.NewRepository(pool), identitySvc, rbacSvc, auditSvc, auditSvc, clk, ids)
	identitySvc.SetCustomerRegistrationHook(peopleSvc)
	propertySvc := propertyapp.NewService(txRunner, propertypg.NewRepository(pool), rbacSvc, auditSvc, clk, ids)
	pricingSvc := pricingapp.NewService(txRunner, pricingpg.NewRepository(pool), propertySvc, rbacSvc, auditSvc, clk, ids)
	bookingSvc := bookingapp.NewService(txRunner, bookingpg.NewRepository(pool), propertySvc, propertySvc, pricingSvc, peopleSvc, rbacSvc, auditSvc, auditSvc, clk, ids).
		WithHoldStore(bookingredis.NewHoldStore(redisClient))
	propertySvc.SetAvailabilityReader(bookingSvc)
	propertySvc.SetRoomArchiveChecker(bookingSvc)
	peopleSvc.SetCustomerArchiveChecker(bookingSvc)
	walletSvc := walletapp.NewService(txRunner, walletpg.NewRepository(pool), peopleSvc, bookingSvc, rbacSvc, auditSvc, auditSvc, clk, ids).
		WithSePayConfig(walletapp.SePayConfig{
			WebhookSecret:    sepaySecret,
			ReceivingAccount: sepayAccount,
		})
	peopleSvc.SetWalletProvisionerHook(walletSvc)
	bookingSvc.SetLifecycleHook(walletSvc)
	stayopsSvc := stayopsapp.NewService(txRunner, stayopspg.NewRepository(pool), bookingSvc, propertySvc, propertySvc, pricingSvc, walletSvc, peopleSvc, rbacSvc, auditSvc, auditSvc, clk, ids)
	reportingSvc := reportingapp.NewService(txRunner, reportingpg.NewRepository(pool), propertySvc, propertySvc, stayopsSvc, rbacSvc, auditSvc, clk, ids)

	// Bootstrap Root Admin + RBAC seed.
	if _, err := rbacSvc.BootstrapRootAdmin(ctx, rbacapp.BootstrapAdminParams{
		Email:       "admin@e2e.local",
		Password:    "AdminPass123!",
		DisplayName: "E2E Root Admin",
	}); err != nil {
		t.Fatalf("bootstrap root admin: %v", err)
	}

	authMW := auth.AuthenticatorMiddleware(tokenMgr, identitySvc)
	router := platformhttp.NewRouter(platformhttp.RouterConfig{}, func(api *gin.RouterGroup) {
		identityhttp.NewHandler(identityhttp.HandlerConfig{Service: identitySvc, Tokens: tokenMgr}).RegisterRoutes(api, authMW)
		rbachttp.NewHandler(rbacSvc).RegisterRoutes(api, authMW)
		peoplehttp.NewHandler(peopleSvc, rbacSvc).RegisterRoutes(api, authMW)
		propertyhttp.NewHandler(propertyhttp.HandlerConfig{Service: propertySvc, Authorizer: rbacSvc, Tokens: tokenMgr, Verifier: identitySvc}).RegisterRoutes(api, authMW)
		pricinghttp.NewHandler(pricingSvc, rbacSvc).RegisterRoutes(api, authMW)
		bookinghttp.NewHandler(bookingSvc, rbacSvc).RegisterRoutes(api, authMW)
		wallethttp.NewHandler(walletSvc, rbacSvc).RegisterRoutes(api, authMW)
		stayopshttp.NewHandler(stayopsSvc, rbacSvc).RegisterRoutes(api, authMW)
		reportinghttp.NewHandler(reportingSvc, rbacSvc).RegisterRoutes(api, authMW)
		audithttp.NewHandler(auditSvc, rbacSvc).RegisterRoutes(api, authMW)
	})

	doReq := func(method, path, token string, headers map[string]string, body any, wantStatus int) map[string]any {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode %s %s: %v", method, path, err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("%s %s status = %d, want %d; body = %s", method, path, rec.Code, wantStatus, rec.Body.String())
		}
		var out map[string]any
		if len(rec.Body.Bytes()) > 0 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode %s %s response: %v (body=%s)", method, path, err, rec.Body.String())
			}
		}
		return out
	}

	// 1. Login Root Admin.
	adminLogin := doReq(http.MethodPost, "/api/v1/auth/login", "", nil, map[string]any{
		"email":    "admin@e2e.local",
		"password": "AdminPass123!",
	}, http.StatusOK)
	adminToken := adminLogin["accessToken"].(string)

	// 2. Create RoomType (1,000,000 VND/night), 2 physical rooms (101, 102), and 1 service (200,000 VND).
	rtResp := doReq(http.MethodPost, "/api/v1/room-types", adminToken, nil, map[string]any{
		"code":            "E2E-STD",
		"name":            "E2E Standard",
		"baseNightlyRate": "1000000.00",
		"capacity":        2,
		"isBookable":      true,
	}, http.StatusCreated)
	roomTypeID := rtResp["data"].(map[string]any)["id"].(string)

	r1Resp := doReq(http.MethodPost, "/api/v1/rooms", adminToken, nil, map[string]any{
		"code": "E101", "name": "Room 101", "roomTypeId": roomTypeID, "floor": 1, "capacity": 2,
	}, http.StatusCreated)
	room1ID := r1Resp["data"].(map[string]any)["id"].(string)

	r2Resp := doReq(http.MethodPost, "/api/v1/rooms", adminToken, nil, map[string]any{
		"code": "E102", "name": "Room 102", "roomTypeId": roomTypeID, "floor": 1, "capacity": 2,
	}, http.StatusCreated)
	room2ID := r2Resp["data"].(map[string]any)["id"].(string)

	svcResp := doReq(http.MethodPost, "/api/v1/services", adminToken, nil, map[string]any{
		"code": "E2E-BF", "name": "Breakfast Buffet", "category": "food_beverage", "unitPrice": "200000.00",
	}, http.StatusCreated)
	serviceID := svcResp["data"].(map[string]any)["id"].(string)

	// 3. Register Customer (auto-creates customer + 0 VND wallet) & login.
	doReq(http.MethodPost, "/api/v1/auth/register", "", nil, map[string]any{
		"email":       "guest@e2e.local",
		"password":    "GuestPass123!",
		"displayName": "E2E Guest",
		"phone":       "0909888777",
	}, http.StatusCreated)

	custLogin := doReq(http.MethodPost, "/api/v1/auth/login", "", nil, map[string]any{
		"email":    "guest@e2e.local",
		"password": "GuestPass123!",
	}, http.StatusOK)
	custToken := custLogin["accessToken"].(string)

	meResp := doReq(http.MethodGet, "/api/v1/me", custToken, nil, nil, http.StatusOK)
	customerID := meResp["customer"].(map[string]any)["id"].(string)

	// 4. Staff deposits 1,500,000 VND into customer wallet.
	doReq(http.MethodPost, "/api/v1/wallet/deposits", adminToken, map[string]string{
		"Idempotency-Key": "e2e-deposit-1",
	}, map[string]any{
		"customerId": customerID,
		"amount":     "1500000.00",
		"note":       "E2E initial deposit",
	}, http.StatusCreated)

	// 5. Customer creates a Redis group hold for 2 rooms of roomTypeID (2026-06-15 -> 2026-06-16, 1 night each).
	holdResp := doReq(http.MethodPost, "/api/v1/holds", custToken, nil, map[string]any{
		"checkIn":  "2026-06-15",
		"checkOut": "2026-06-16",
		"adults":   2,
		"children": 0,
		"items": []map[string]any{
			{"roomTypeId": roomTypeID, "roomCount": 2},
		},
	}, http.StatusCreated)
	holdData := holdResp["data"].(map[string]any)
	groupHoldID := holdData["groupHoldId"].(string)
	holdToken := holdData["holdToken"].(string)

	// 6. Customer creates Group Booking (2 rooms x 1,000,000 + 10% VAT = 2,200,000 VND total; 1,100,000 each).
	groupResp := doReq(http.MethodPost, "/api/v1/booking-groups", custToken, map[string]string{
		"Idempotency-Key": "e2e-group-1",
	}, map[string]any{
		"groupHoldId": groupHoldID,
		"holdToken":   holdToken,
		"adults":      2,
		"children":    0,
		"representativeGuest": map[string]any{
			"fullName": "E2E Representative Guest",
			"phone":    "0909888777",
			"email":    "guest@e2e.local",
		},
	}, http.StatusCreated)
	groupData := groupResp["data"].(map[string]any)
	groupID := groupData["id"].(string)
	children := groupData["bookings"].([]any)
	if len(children) != 2 {
		t.Fatalf("expected 2 child bookings, got %d", len(children))
	}
	child1ID := children[0].(map[string]any)["id"].(string)
	child2ID := children[1].(map[string]any)["id"].(string)
	_, _ = room1ID, room2ID

	// 7. Split payment intent: 1,200,000 wallet + 1,000,000 SePay.
	piResp := doReq(http.MethodPost, "/api/v1/payment-intents", custToken, map[string]string{
		"Idempotency-Key": "e2e-pi-1",
	}, map[string]any{
		"bookingGroupId": groupID,
		"walletAmount":   "1200000.00",
	}, http.StatusCreated)
	bankRef := piResp["intent"].(map[string]any)["bankReference"].(string)

	// 8. Simulate SePay webhook with valid Apikey -> confirms group & both children.
	doReq(http.MethodPost, "/api/v1/webhooks/sepay", "", map[string]string{
		"Authorization": "Apikey " + sepaySecret,
	}, map[string]any{
		"id":              900001,
		"gateway":         "MBBank",
		"transactionDate": startTime.Format("2006-01-02 15:04:05"),
		"accountNumber":   sepayAccount,
		"content":         fmt.Sprintf("Thanh toan dat phong %s", bankRef),
		"transferType":    "in",
		"transferAmount":  1000000,
		"referenceCode":   "E2E-SEPAY-TX-1",
	}, http.StatusOK)

	// 9. Cancel child 1 (> 48h before check-in -> auto-refund 1,100,000 VND to wallet!).
	doReq(http.MethodPost, "/api/v1/bookings/"+child1ID+"/cancel", custToken, nil, map[string]any{
		"reason": "Change of plans for room 1",
	}, http.StatusOK)

	// Verify wallet balance = 1,500,000 - 1,200,000 + 1,100,000 = 1,400,000 VND.
	walResp := doReq(http.MethodGet, "/api/v1/wallet", custToken, nil, nil, http.StatusOK)
	if !decimal.RequireFromString(walResp["availableBalance"].(string)).Equal(decimal.RequireFromString("1400000.00")) {
		t.Fatalf("wallet balance after auto-refund = %v, want 1400000.00", walResp["availableBalance"])
	}

	// 10. Advance clock to check-in day (2026-06-15 14:30 local) & staff checks in child 2.
	clk.Set(time.Date(2026, 6, 15, 14, 30, 0, 0, loc))
	// Re-login admin because clock advanced past 1h access token TTL.
	adminToken = doReq(http.MethodPost, "/api/v1/auth/login", "", nil, map[string]any{
		"email": "admin@e2e.local", "password": "AdminPass123!",
	}, http.StatusOK)["accessToken"].(string)

	ciResp := doReq(http.MethodPost, "/api/v1/bookings/"+child2ID+"/check-in", adminToken, nil, map[string]any{
		"note": "E2E check-in",
	}, http.StatusCreated)
	ciData := ciResp["data"].(map[string]any)
	stayID := ciData["stay"].(map[string]any)["id"].(string)
	checkedInRoomID := ciData["room"].(map[string]any)["id"].(string)

	// 11. Advance clock to 19:05 on 2026-06-15 and trigger 19:00 daily occupancy snapshot!
	clk.Set(time.Date(2026, 6, 15, 19, 5, 0, 0, loc))
	if _, err := reportingSvc.RunOnce(ctx); err != nil {
		t.Fatalf("reporting RunOnce: %v", err)
	}

	// 12. Add 1 Breakfast service (200,000 + 10% VAT = 220,000 VND).
	clk.Set(time.Date(2026, 6, 16, 8, 30, 0, 0, loc))
	adminToken = doReq(http.MethodPost, "/api/v1/auth/login", "", nil, map[string]any{
		"email": "admin@e2e.local", "password": "AdminPass123!",
	}, http.StatusOK)["accessToken"].(string)

	doReq(http.MethodPost, "/api/v1/stays/"+stayID+"/services", adminToken, nil, map[string]any{
		"serviceId": serviceID,
		"quantity":  "1",
	}, http.StatusCreated)

	// 13. Atomic check-out -> invoice issued (total=1,320,000, alreadyPaid=1,100,000, remainingDue=220,000).
	coResp := doReq(http.MethodPost, "/api/v1/bookings/"+child2ID+"/check-out", adminToken, nil, map[string]any{}, http.StatusOK)
	inv := coResp["data"].(map[string]any)["invoice"].(map[string]any)
	invoiceID := inv["id"].(string)
	if inv["status"] != "issued" || !decimal.RequireFromString(inv["remainingDueAmount"].(string)).Equal(decimal.RequireFromString("220000.00")) {
		t.Fatalf("unexpected checkout invoice: %+v", inv)
	}

	// 14. Counter cash payment for remaining 220,000 VND -> invoice becomes paid.
	payResp := doReq(http.MethodPost, "/api/v1/invoices/"+invoiceID+"/payments", adminToken, map[string]string{
		"Idempotency-Key": "e2e-inv-pay-1",
	}, map[string]any{
		"method": "cash",
		"amount": "220000.00",
		"note":   "Counter cash settlement",
	}, http.StatusCreated)
	if payResp["data"].(map[string]any)["invoice"].(map[string]any)["status"] != "paid" {
		t.Fatalf("expected invoice paid, got %+v", payResp["data"])
	}

	// 15. Mark room ready (cleaning -> available).
	doReq(http.MethodPost, "/api/v1/rooms/"+checkedInRoomID+"/ready", adminToken, nil, map[string]any{
		"reason": "Cleaned after E2E checkout",
	}, http.StatusOK)

	// 16. Verify Occupancy Report for 2026-06-15: 1 of 2 rooms occupied (rate = 0.5000).
	occRep := doReq(http.MethodGet, "/api/v1/reports/occupancy?period=daily&from=2026-06-15&to=2026-06-15", adminToken, nil, nil, http.StatusOK)
	if int(occRep["totalOccupiedRoomDays"].(float64)) != 1 || int(occRep["totalAvailableRoomDays"].(float64)) != 2 {
		t.Fatalf("unexpected occupancy report: %+v", occRep)
	}
	if !decimal.RequireFromString(occRep["averageOccupancyRate"].(string)).Equal(decimal.RequireFromString("0.5")) {
		t.Fatalf("occupancy rate = %v, want 0.5", occRep["averageOccupancyRate"])
	}

	// 17. Verify Net Revenue Report for June 2026:
	// grossCollected = 1,200,000 (wallet) + 1,000,000 (sepay) + 220,000 (cash) = 2,420,000
	// refunds = 1,100,000 (auto free cancel)
	// netRevenue = 1,320,000
	revRep := doReq(http.MethodGet, "/api/v1/reports/revenue?from=2026-06-01&to=2026-06-30&groupBy=month", adminToken, nil, nil, http.StatusOK)
	if !decimal.RequireFromString(revRep["grossCollected"].(string)).Equal(decimal.RequireFromString("2420000.00")) {
		t.Fatalf("grossCollected = %v, want 2420000.00", revRep["grossCollected"])
	}
	if !decimal.RequireFromString(revRep["refunds"].(string)).Equal(decimal.RequireFromString("1100000.00")) {
		t.Fatalf("refunds = %v, want 1100000.00", revRep["refunds"])
	}
	if !decimal.RequireFromString(revRep["netRevenue"].(string)).Equal(decimal.RequireFromString("1320000.00")) {
		t.Fatalf("netRevenue = %v, want 1320000.00", revRep["netRevenue"])
	}

	// 18. Verify Returning Customers Cohort for June 2026: 1 group = 1 event -> active=1, returning=0.
	cohRep := doReq(http.MethodGet, "/api/v1/reports/returning-customers?period=monthly&year=2026&month=6", adminToken, nil, nil, http.StatusOK)
	if int(cohRep["totalActivePaidCustomers"].(float64)) != 1 || int(cohRep["returningCustomerCount"].(float64)) != 0 {
		t.Fatalf("unexpected returning customers cohort: %+v", cohRep)
	}

	// 19. Verify Audit Events Query API returns non-empty redacted audit log.
	auditRep := doReq(http.MethodGet, "/api/v1/audit-events?limit=10", adminToken, nil, nil, http.StatusOK)
	auditItems := auditRep["data"].([]any)
	if len(auditItems) == 0 {
		t.Fatalf("expected audit events to be recorded during E2E lifecycle")
	}

	_ = uuid.Nil
}
