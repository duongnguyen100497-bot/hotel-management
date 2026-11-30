package application_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	reportingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/application"
)

func TestReturningCustomersCohort_AllSixCases(t *testing.T) {
	ctx := context.Background()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	baseTime := time.Date(2026, 3, 20, 12, 0, 0, 0, loc)

	pool, _, _, router, _ := setupReportingEnv(t, baseTime, "report.read")
	staffID, _, roomTypeID, vatRateID, roomIDs := seedBasicFixtures(t, ctx, pool, time.Date(2026, 2, 1, 8, 0, 0, 0, loc), 12)

	newCustomer := func(name string) (uuid.UUID, uuid.UUID) {
		cid := uuid.New()
		wid := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO customers (id, full_name, email, phone, source, created_at, updated_at) VALUES ($1, $2, $3, '0900000099', 'online', $4, $4)`,
			cid, name, name+"-"+cid.String()[:6]+"@example.com", baseTime); err != nil {
			t.Fatalf("insert customer %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO wallets (id, customer_id, available_balance, held_balance, currency, created_at, updated_at) VALUES ($1, $2, 0.00, 0.00, 'VND', $3, $3)`,
			wid, cid, baseTime); err != nil {
			t.Fatalf("insert wallet %s: %v", name, err)
		}
		return cid, wid
	}

	payBookingOnline := func(customerID, bookingID uuid.UUID, amount string, settledAt time.Time) {
		piID := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment_intents (id, customer_id, booking_id, total_amount, wallet_amount, bank_amount, currency, status, expires_at, idempotency_key, created_at, updated_at)
			VALUES ($1, $2, $3, $4::numeric, 0.00, $4::numeric, 'VND', 'paid', $5, $6, $5, $5)`,
			piID, customerID, bookingID, amount, settledAt, "pi-"+piID.String()); err != nil {
			t.Fatalf("insert pi: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment_allocations (id, payment_intent_id, booking_id, amount, source, settled_at)
			VALUES ($1, $2, $3, $4::numeric, 'sepay', $5)`,
			uuid.New(), piID, bookingID, amount, settledAt); err != nil {
			t.Fatalf("insert allocation: %v", err)
		}
	}

	payBookingCounterCash := func(customerID, bookingID, roomID uuid.UUID, amount string, paidAt time.Time) {
		stayID := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO stays (id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $4, $5, $5, $4, $4)`,
			stayID, bookingID, roomID, paidAt, staffID); err != nil {
			t.Fatalf("insert stay: %v", err)
		}
		invID := uuid.New()
		if _, err := pool.Exec(ctx, `
			INSERT INTO invoices (id, reference_code, booking_id, stay_id, customer_id, currency, subtotal_amount, vat_amount, total_amount, already_paid_amount, remaining_due_amount, status, issued_at, paid_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'VND', $6::numeric, 0.00, $6::numeric, $6::numeric, 0.00, 'paid', $7, $7, $7, $7)`,
			invID, "INV-"+invID.String()[:8], bookingID, stayID, customerID, amount, paidAt); err != nil {
			t.Fatalf("insert invoice: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO invoice_payments (id, reference_code, invoice_id, booking_id, method, amount, currency, idempotency_key, recorded_by, recorded_at)
			VALUES ($1, $2, $3, $4, 'cash', $5::numeric, 'VND', $6, $7, $8)`,
			uuid.New(), "PAY-"+uuid.New().String()[:8], invID, bookingID, amount, "ip-"+uuid.New().String(), staffID, paidAt); err != nil {
			t.Fatalf("insert invoice_payment: %v", err)
		}
	}

	queryCohort := func(query string) reportingapp.ReturningCustomersReport {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/returning-customers?"+query, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /reports/returning-customers?%s status = %d, body = %s", query, rec.Code, rec.Body.String())
		}
		var out reportingapp.ReturningCustomersReport
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal cohort: %v", err)
		}
		return out
	}

	// Case 1: Customer A books 1 booking_group with 3 rooms in March (all paid) -> NOT returning in March!
	custA, _ := newCustomer("custA")
	groupA := uuid.New()
	mar2 := time.Date(2026, 3, 2, 10, 0, 0, 0, loc)
	if _, err := pool.Exec(ctx, `INSERT INTO booking_groups (id, reference_code, customer_id, status, created_at, updated_at) VALUES ($1, 'GRP-A', $2, 'confirmed', $3, $3)`,
		groupA, custA, mar2); err != nil {
		t.Fatalf("insert group A: %v", err)
	}
	for i := 0; i < 3; i++ {
		bID := insertGroupChildBooking(t, ctx, pool, groupA, custA, roomIDs[i], roomTypeID, vatRateID, "confirmed", "2026-03-05", "2026-03-06", "1000000.00", mar2)
		payBookingOnline(custA, bID, "1000000.00", mar2)
	}
	rep1 := queryCohort("period=monthly&year=2026&month=3")
	if rep1.TotalActivePaidCustomers != 1 || rep1.ReturningCustomerCount != 0 {
		t.Fatalf("Case 1 (group of 3 rooms): got active=%d returning=%d, want 1/0", rep1.TotalActivePaidCustomers, rep1.ReturningCustomerCount)
	}

	// Case 2: Customer B books 2 separate paid bookings in March -> IS returning in March.
	custB, _ := newCustomer("custB")
	b1 := insertBookingWithAmount(t, ctx, pool, custB, roomIDs[3], roomTypeID, vatRateID, "confirmed", "2026-03-06", "2026-03-07", "1000000.00", time.Date(2026, 3, 3, 9, 0, 0, 0, loc))
	b2 := insertBookingWithAmount(t, ctx, pool, custB, roomIDs[3], roomTypeID, vatRateID, "confirmed", "2026-03-10", "2026-03-11", "1000000.00", time.Date(2026, 3, 8, 9, 0, 0, 0, loc))
	payBookingOnline(custB, b1, "1000000.00", time.Date(2026, 3, 3, 9, 5, 0, 0, loc))
	payBookingOnline(custB, b2, "1000000.00", time.Date(2026, 3, 8, 9, 5, 0, 0, loc))

	rep2 := queryCohort("period=monthly&year=2026&month=3")
	if rep2.TotalActivePaidCustomers != 2 || rep2.ReturningCustomerCount != 1 {
		t.Fatalf("Case 2 (2 separate paid bookings): got active=%d returning=%d, want 2/1", rep2.TotalActivePaidCustomers, rep2.ReturningCustomerCount)
	}

	// Case 3: Customer C books 2 in March, 2nd is cancelled & 100% refunded -> NOT returning.
	custC, walC := newCustomer("custC")
	c1 := insertBookingWithAmount(t, ctx, pool, custC, roomIDs[4], roomTypeID, vatRateID, "confirmed", "2026-03-06", "2026-03-07", "1000000.00", time.Date(2026, 3, 4, 9, 0, 0, 0, loc))
	c2 := insertBookingWithAmount(t, ctx, pool, custC, roomIDs[4], roomTypeID, vatRateID, "cancelled", "2026-03-12", "2026-03-13", "1000000.00", time.Date(2026, 3, 9, 9, 0, 0, 0, loc))
	payBookingOnline(custC, c1, "1000000.00", time.Date(2026, 3, 4, 9, 5, 0, 0, loc))
	payBookingOnline(custC, c2, "1000000.00", time.Date(2026, 3, 9, 9, 5, 0, 0, loc))
	refLedgerC := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO wallet_ledger_entries (id, wallet_id, entry_type, amount, available_after, held_after, idempotency_key, created_at) VALUES ($1, $2, 'refund_credited', 1000000.00, 1000000.00, 0.00, 'ref-c2', $3)`,
		refLedgerC, walC, time.Date(2026, 3, 9, 10, 0, 0, 0, loc)); err != nil {
		t.Fatalf("insert refund ledger C: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO refunds (id, booking_id, customer_id, wallet_ledger_entry_id, amount, reason, trigger_type, idempotency_key, created_at) VALUES ($1, $2, $3, $4, 1000000.00, 'free cancel', 'auto_free_cancel', 'ref-c2', $5)`,
		uuid.New(), c2, custC, refLedgerC, time.Date(2026, 3, 9, 10, 0, 0, 0, loc)); err != nil {
		t.Fatalf("insert refund C: %v", err)
	}

	rep3 := queryCohort("period=monthly&year=2026&month=3")
	if rep3.TotalActivePaidCustomers != 3 || rep3.ReturningCustomerCount != 1 {
		t.Fatalf("Case 3 (cancelled & 100%% refunded): got active=%d returning=%d, want 3/1", rep3.TotalActivePaidCustomers, rep3.ReturningCustomerCount)
	}

	// Case 4: Customer D books #1 on Mar 1, #2 on Mar 4 (3 days gap -> NOT weekly returning on Mar 4, YES monthly),
	// and #3 on Mar 10 (9 days >= 7 days from Mar 1 -> IS weekly returning on Mar 10!).
	custD, _ := newCustomer("custD")
	d1 := insertBookingWithAmount(t, ctx, pool, custD, roomIDs[5], roomTypeID, vatRateID, "confirmed", "2026-03-02", "2026-03-03", "1000000.00", time.Date(2026, 3, 1, 10, 0, 0, 0, loc))
	d2 := insertBookingWithAmount(t, ctx, pool, custD, roomIDs[5], roomTypeID, vatRateID, "confirmed", "2026-03-05", "2026-03-06", "1000000.00", time.Date(2026, 3, 4, 10, 0, 0, 0, loc))
	payBookingOnline(custD, d1, "1000000.00", time.Date(2026, 3, 1, 10, 5, 0, 0, loc))
	payBookingOnline(custD, d2, "1000000.00", time.Date(2026, 3, 4, 10, 5, 0, 0, loc))

	// On weekly anchored 2026-03-04 (window Feb 26..Mar 4): nobody has an event >= 7 days earlier -> returning = 0.
	rep4Short := queryCohort("period=weekly&anchorDate=2026-03-04")
	if rep4Short.ReturningCustomerCount != 0 {
		t.Fatalf("Case 4 (3-day gap weekly): got returning=%d, want 0", rep4Short.ReturningCustomerCount)
	}

	// Now add #3 on Mar 10 (>= 7 days after Mar 1).
	d3 := insertBookingWithAmount(t, ctx, pool, custD, roomIDs[5], roomTypeID, vatRateID, "confirmed", "2026-03-15", "2026-03-16", "1000000.00", time.Date(2026, 3, 10, 10, 0, 0, 0, loc))
	payBookingOnline(custD, d3, "1000000.00", time.Date(2026, 3, 10, 10, 5, 0, 0, loc))

	// On weekly anchored 2026-03-10 (window Mar 4..Mar 10): custD has Mar 10 event with Mar 1 event (>= 7d earlier) -> returning = 1!
	rep4Long := queryCohort("period=weekly&anchorDate=2026-03-10")
	if rep4Long.ReturningCustomerCount != 1 {
		t.Fatalf("Case 4 (9-day gap weekly): got returning=%d, want 1", rep4Long.ReturningCustomerCount)
	}

	// Case 5: Customer E creates 2 bookings in March; 2nd booking is unpaid until Apr 2.
	custE, _ := newCustomer("custE")
	e1 := insertBookingWithAmount(t, ctx, pool, custE, roomIDs[6], roomTypeID, vatRateID, "confirmed", "2026-03-12", "2026-03-13", "1000000.00", time.Date(2026, 3, 11, 10, 0, 0, 0, loc))
	e2 := insertBookingWithAmount(t, ctx, pool, custE, roomIDs[6], roomTypeID, vatRateID, "confirmed", "2026-03-25", "2026-03-26", "1000000.00", time.Date(2026, 3, 20, 10, 0, 0, 0, loc))
	payBookingOnline(custE, e1, "1000000.00", time.Date(2026, 3, 11, 10, 5, 0, 0, loc))

	// Before Apr 2 payment: March returning customers = custB + custD = 2 (custE not returning yet).
	rep5Before := queryCohort("period=monthly&year=2026&month=3")
	if rep5Before.TotalActivePaidCustomers != 5 || rep5Before.ReturningCustomerCount != 2 {
		t.Fatalf("Case 5 (before Apr 2 payment): got active=%d returning=%d, want 5/2", rep5Before.TotalActivePaidCustomers, rep5Before.ReturningCustomerCount)
	}

	// Record Apr 2 payment for e2 -> retroactively updates March cohort!
	payBookingOnline(custE, e2, "1000000.00", time.Date(2026, 4, 2, 11, 0, 0, 0, loc))
	rep5After := queryCohort("period=monthly&year=2026&month=3")
	if rep5After.TotalActivePaidCustomers != 5 || rep5After.ReturningCustomerCount != 3 {
		t.Fatalf("Case 5 (after Apr 2 payment): got active=%d returning=%d, want 5/3", rep5After.TotalActivePaidCustomers, rep5After.ReturningCustomerCount)
	}

	// Case 6: Customer F pays 2nd walk-in booking in cash at counter -> passes Paid Gate!
	custF, _ := newCustomer("custF")
	f1 := insertBookingWithAmount(t, ctx, pool, custF, roomIDs[7], roomTypeID, vatRateID, "confirmed", "2026-03-13", "2026-03-14", "1000000.00", time.Date(2026, 3, 12, 10, 0, 0, 0, loc))
	f2 := insertBookingWithAmount(t, ctx, pool, custF, roomIDs[7], roomTypeID, vatRateID, "checked_out", "2026-03-22", "2026-03-23", "1000000.00", time.Date(2026, 3, 21, 10, 0, 0, 0, loc))
	payBookingOnline(custF, f1, "1000000.00", time.Date(2026, 3, 12, 10, 5, 0, 0, loc))
	payBookingCounterCash(custF, f2, roomIDs[7], "1000000.00", time.Date(2026, 3, 23, 12, 0, 0, 0, loc))

	// March total active = 6 (A, B, C, D, E, F), returning = 4 (B, D, E, F), rate = 4/6 = 0.6667.
	rep6 := queryCohort("period=monthly&year=2026&month=3")
	if rep6.TotalActivePaidCustomers != 6 || rep6.ReturningCustomerCount != 4 {
		t.Fatalf("Case 6 (counter cash walk-in): got active=%d returning=%d, want 6/4", rep6.TotalActivePaidCustomers, rep6.ReturningCustomerCount)
	}
	assertDecimalEq(t, "returningRate", rep6.ReturningRate, "0.6667")

	// Also verify quarterly & yearly return the same 4/6 for Q1 2026 and 2026.
	repQ1 := queryCohort("period=quarterly&year=2026&quarter=1")
	if repQ1.TotalActivePaidCustomers != 6 || repQ1.ReturningCustomerCount != 4 {
		t.Fatalf("Q1 2026 got active=%d returning=%d, want 6/4", repQ1.TotalActivePaidCustomers, repQ1.ReturningCustomerCount)
	}
	repY := queryCohort("period=yearly&year=2026")
	if repY.TotalActivePaidCustomers != 6 || repY.ReturningCustomerCount != 4 {
		t.Fatalf("Year 2026 got active=%d returning=%d, want 6/4", repY.TotalActivePaidCustomers, repY.ReturningCustomerCount)
	}

	_ = gin.Mode()
}

func insertGroupChildBooking(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	groupID, customerID, roomID, roomTypeID, vatRateID uuid.UUID,
	status, checkInDate, checkOutDate, totalAmount string,
	createdAt time.Time,
) uuid.UUID {
	t.Helper()
	bookingID := uuid.New()
	ref := "BK-" + bookingID.String()[:8]
	stayRange := "[" + checkInDate + "," + checkOutDate + ")"
	if _, err := pool.Exec(ctx, `
		INSERT INTO bookings (
			id, reference_code, booking_group_id, customer_id, room_id, room_type_id, stay,
			adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
			subtotal_amount, vat_amount, total_amount, currency, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7::daterange,
			2, 0, $8, 1000000.00, $9, 0.1000,
			$10::numeric, 0.00, $10::numeric, 'VND', $11, $11
		)`,
		bookingID, ref, groupID, customerID, roomID, roomTypeID, stayRange, status, vatRateID, totalAmount, createdAt); err != nil {
		t.Fatalf("insert group child booking: %v", err)
	}
	return bookingID
}
