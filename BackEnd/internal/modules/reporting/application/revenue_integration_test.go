package application_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	reportingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/application"
)

func TestRevenueReport_And_CSVExport(t *testing.T) {
	ctx := context.Background()
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	baseTime := time.Date(2026, 3, 15, 10, 0, 0, 0, loc)

	pool, _, _, router, authz := setupReportingEnv(t, baseTime, "report.read", "report.export")
	staffID, customerID, roomTypeID, vatRateID, roomIDs := seedBasicFixtures(t, ctx, pool, baseTime.AddDate(0, 0, -5), 5)

	// Create customer wallet with 1,000,000 VND unspent manual deposit (must NOT be counted as revenue).
	walletID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO wallets (id, customer_id, available_balance, held_balance, currency, created_at, updated_at)
		VALUES ($1, $2, 1000000.00, 0.00, 'VND', $3, $3)`,
		walletID, customerID, baseTime); err != nil {
		t.Fatalf("insert wallet: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO wallet_ledger_entries (id, wallet_id, entry_type, amount, available_after, held_after, idempotency_key, created_by, created_at)
		VALUES ($1, $2, 'manual_deposit', 1000000.00, 1000000.00, 0.00, 'dep-unspent-1', $3, $4)`,
		uuid.New(), walletID, staffID, baseTime); err != nil {
		t.Fatalf("insert manual_deposit ledger: %v", err)
	}

	// 1. Pending booking (0 collected).
	insertBookingWithAmount(t, ctx, pool, customerID, roomIDs[0], roomTypeID, vatRateID, "pending", "2026-03-15", "2026-03-16", "1000000.00", baseTime)

	// 2. Expired booking (0 collected).
	insertBookingWithAmount(t, ctx, pool, customerID, roomIDs[1], roomTypeID, vatRateID, "expired", "2026-03-15", "2026-03-16", "1000000.00", baseTime)

	// 3. Online SePay booking: 2,000,000 VND collected via payment_allocations.
	sepayBookingID := insertBookingWithAmount(t, ctx, pool, customerID, roomIDs[2], roomTypeID, vatRateID, "confirmed", "2026-03-16", "2026-03-18", "2000000.00", baseTime)
	intentID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO payment_intents (id, customer_id, booking_id, total_amount, wallet_amount, bank_amount, currency, bank_reference, status, expires_at, idempotency_key, created_at, updated_at)
		VALUES ($1, $2, $3, 2000000.00, 0.00, 2000000.00, 'VND', 'HMSREVTEST01', 'paid', $4, 'pi-sepay-1', $4, $4)`,
		intentID, customerID, sepayBookingID, baseTime); err != nil {
		t.Fatalf("insert payment_intent: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO payment_allocations (id, payment_intent_id, booking_id, amount, source, settled_at)
		VALUES ($1, $2, $3, 2000000.00, 'sepay', $4)`,
		uuid.New(), intentID, sepayBookingID, baseTime); err != nil {
		t.Fatalf("insert payment_allocation: %v", err)
	}

	// 4. Walk-in booking paid in cash at counter: 1,500,000 VND via invoice_payments.
	walkinBookingID := insertBookingWithAmount(t, ctx, pool, customerID, roomIDs[3], roomTypeID, vatRateID, "checked_out", "2026-03-15", "2026-03-16", "1500000.00", baseTime)
	stayID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO stays (id, booking_id, room_id, checked_in_at, checked_out_at, checked_in_by, checked_out_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6, $4, $5)`,
		stayID, walkinBookingID, roomIDs[3], baseTime, baseTime.Add(2*time.Hour), staffID); err != nil {
		t.Fatalf("insert walkin stay: %v", err)
	}
	invoiceID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO invoices (id, reference_code, booking_id, stay_id, customer_id, currency, subtotal_amount, vat_amount, total_amount, already_paid_amount, remaining_due_amount, status, issued_at, paid_at, created_at, updated_at)
		VALUES ($1, 'INV-REV-001', $2, $3, $4, 'VND', 1363636.36, 136363.64, 1500000.00, 1500000.00, 0.00, 'paid', $5, $5, $5, $5)`,
		invoiceID, walkinBookingID, stayID, customerID, baseTime.Add(2*time.Hour)); err != nil {
		t.Fatalf("insert walkin invoice: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO invoice_payments (id, reference_code, invoice_id, booking_id, method, amount, currency, idempotency_key, recorded_by, recorded_at)
		VALUES ($1, 'PAY-REV-001', $2, $3, 'cash', 1500000.00, 'VND', 'invpay-cash-1', $4, $5)`,
		uuid.New(), invoiceID, walkinBookingID, staffID, baseTime.Add(2*time.Hour)); err != nil {
		t.Fatalf("insert invoice_payment: %v", err)
	}

	// 5. Refund: 500,000 VND.
	refundLedgerID := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO wallet_ledger_entries (id, wallet_id, entry_type, amount, available_after, held_after, idempotency_key, created_by, created_at)
		VALUES ($1, $2, 'refund_credited', 500000.00, 1500000.00, 0.00, 'ref-ledger-1', $3, $4)`,
		refundLedgerID, walletID, staffID, baseTime.Add(3*time.Hour)); err != nil {
		t.Fatalf("insert refund ledger: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO refunds (id, booking_id, customer_id, wallet_ledger_entry_id, amount, reason, trigger_type, idempotency_key, created_by, created_at)
		VALUES ($1, $2, $3, $4, 500000.00, 'partial adjustment', 'staff_manual', 'refund-1', $5, $6)`,
		uuid.New(), sepayBookingID, customerID, refundLedgerID, staffID, baseTime.Add(3*time.Hour)); err != nil {
		t.Fatalf("insert refund: %v", err)
	}

	// Query GET /api/v1/reports/revenue
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/revenue?from=2026-03-01&to=2026-03-31&groupBy=day", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /reports/revenue status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var rep reportingapp.RevenueReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal revenue report: %v", err)
	}

	assertDecimalEq(t, "grossCollected", rep.GrossCollected, "3500000.00")
	assertDecimalEq(t, "refunds", rep.Refunds, "500000.00")
	assertDecimalEq(t, "netRevenue", rep.NetRevenue, "3000000.00")
	assertDecimalEq(t, "bookingFaceValue", rep.BookingFaceValue, "3500000.00")
	assertDecimalEq(t, "byChannel.sepay", rep.ByChannel.SePay, "2000000.00")
	assertDecimalEq(t, "byChannel.cash", rep.ByChannel.Cash, "1500000.00")
	assertDecimalEq(t, "byChannel.wallet", rep.ByChannel.Wallet, "0.00")
	assertDecimalEq(t, "byChannel.bankTransfer", rep.ByChannel.BankTransfer, "0.00")

	// Test POST /api/v1/reports/exports (CSV)
	exportBody := `{"reportType":"revenue","from":"2026-03-01","to":"2026-03-31","groupBy":"day"}`
	expReq := httptest.NewRequest(http.MethodPost, "/api/v1/reports/exports", strings.NewReader(exportBody))
	expReq.Header.Set("Content-Type", "application/json")
	expRec := httptest.NewRecorder()
	router.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("POST /reports/exports status = %d, body = %s", expRec.Code, expRec.Body.String())
	}
	if ct := expRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("expected Content-Type text/csv, got %q", ct)
	}
	rawCSV := expRec.Body.Bytes()
	if !bytes.HasPrefix(rawCSV, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM in CSV response")
	}
	rows, err := csv.NewReader(bytes.NewReader(rawCSV[3:])).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 CSV rows (header + 1 day + TOTAL), got %d", len(rows))
	}
	if rows[2][0] != "TOTAL" || rows[2][1] != "3500000.00" || rows[2][2] != "500000.00" || rows[2][3] != "3000000.00" {
		t.Fatalf("unexpected CSV TOTAL row: %v", rows[2])
	}

	// Verify audit event recorded for export.
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'reporting.export_generated'`).Scan(&auditCount); err != nil {
		t.Fatalf("count audit events: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("expected 1 export audit event, got %d", auditCount)
	}

	// Verify 403 when report.export is missing.
	delete(authz.allow, "report.export")
	expReq403 := httptest.NewRequest(http.MethodPost, "/api/v1/reports/exports", strings.NewReader(exportBody))
	expReq403.Header.Set("Content-Type", "application/json")
	expRec403 := httptest.NewRecorder()
	router.ServeHTTP(expRec403, expReq403)
	if expRec403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without report.export, got %d", expRec403.Code)
	}
}

func insertBookingWithAmount(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	customerID, roomID, roomTypeID, vatRateID uuid.UUID,
	status, checkInDate, checkOutDate, totalAmount string,
	createdAt time.Time,
) uuid.UUID {
	t.Helper()
	bookingID := uuid.New()
	ref := "BK-" + bookingID.String()[:8]
	stayRange := "[" + checkInDate + "," + checkOutDate + ")"
	if _, err := pool.Exec(ctx, `
		INSERT INTO bookings (
			id, reference_code, customer_id, room_id, room_type_id, stay,
			adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
			subtotal_amount, vat_amount, total_amount, currency, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6::daterange,
			2, 0, $7, 1000000.00, $8, 0.1000,
			$9::numeric, 0.00, $9::numeric, 'VND', $10, $10
		)`,
		bookingID, ref, customerID, roomID, roomTypeID, stayRange, status, vatRateID, totalAmount, createdAt); err != nil {
		t.Fatalf("insert booking (%s): %v", status, err)
	}
	return bookingID
}

func assertDecimalEq(t *testing.T, name string, got decimal.Decimal, wantStr string) {
	t.Helper()
	want := decimal.RequireFromString(wantStr)
	if !got.Equal(want) {
		t.Fatalf("%s = %s, want %s", name, got, want)
	}
}
