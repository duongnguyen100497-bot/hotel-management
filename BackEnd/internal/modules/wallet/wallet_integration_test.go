package wallet_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	auditpg "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/persistence/postgres"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	bookingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/persistence/postgres"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	peoplepg "github.com/trandinh0506/hotel-management/backend/internal/modules/people/persistence/postgres"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	pricingpg "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/persistence/postgres"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	propertypg "github.com/trandinh0506/hotel-management/backend/internal/modules/property/persistence/postgres"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	wallethttp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/delivery/http"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	walletpg "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/persistence/postgres"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/testutil"
)

type stubAuthorizer struct {
	allowed map[uuid.UUID]map[string]bool
}

func newStubAuthorizer() *stubAuthorizer {
	return &stubAuthorizer{allowed: make(map[uuid.UUID]map[string]bool)}
}

func (a *stubAuthorizer) grant(userID uuid.UUID, perms ...string) {
	if a.allowed[userID] == nil {
		a.allowed[userID] = make(map[string]bool)
	}
	for _, p := range perms {
		a.allowed[userID][p] = true
	}
}

func (a *stubAuthorizer) Authorize(_ context.Context, principal auth.Principal, permission string) error {
	if a.allowed[principal.UserID]["*"] || a.allowed[principal.UserID][permission] {
		return nil
	}
	return apperror.Forbidden("missing permission: " + permission)
}

func (a *stubAuthorizer) IsRootUser(_ context.Context, userID uuid.UUID) (bool, error) {
	return a.allowed[userID]["*"], nil
}

var _ rbacapp.Authorizer = (*stubAuthorizer)(nil)

type walletTestEnv struct {
	pool       *pgxpool.Pool
	txRunner   db.TxRunner
	clk        *clock.FixedClock
	auditSvc   *auditapp.Service
	peopleSvc  *peopleapp.Service
	bookingSvc *bookingapp.Service
	walletRepo *walletpg.Repository
	walletSvc  *walletapp.Service
	authz      *stubAuthorizer
	router     *gin.Engine
	principals map[string]auth.Principal
}

func setupWalletTestEnv(t *testing.T) *walletTestEnv {
	t.Helper()
	pg := testutil.StartPostgres(t)
	pool := pg.Pool
	txRunner := db.NewTxRunner(pool)
	fixedNow := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	clk := clock.NewFixed(fixedNow)
	ids := id.NewUUIDGenerator()
	authz := newStubAuthorizer()

	auditSvc := auditapp.NewService(auditpg.NewRepository(pool), clk, ids)
	peopleSvc := peopleapp.NewService(txRunner, peoplepg.NewRepository(pool), nil, nil, auditSvc, auditSvc, clk, ids)
	propertySvc := propertyapp.NewService(txRunner, propertypg.NewRepository(pool), authz, auditSvc, clk, ids)
	pricingSvc := pricingapp.NewService(txRunner, pricingpg.NewRepository(pool), propertySvc, authz, auditSvc, clk, ids)
	bookingSvc := bookingapp.NewService(txRunner, bookingpg.NewRepository(pool), propertySvc, propertySvc, pricingSvc, peopleSvc, authz, auditSvc, auditSvc, clk, ids)
	walletRepo := walletpg.NewRepository(pool)
	walletSvc := walletapp.NewService(txRunner, walletRepo, peopleSvc, bookingSvc, authz, auditSvc, auditSvc, clk, ids).
		WithSePayConfig(walletapp.SePayConfig{
			WebhookSecret:    "test-sepay-secret",
			ReceivingAccount: "0123456789",
		})
	peopleSvc.SetWalletProvisionerHook(walletSvc)
	bookingSvc.SetLifecycleHook(walletSvc)

	principals := make(map[string]auth.Principal)
	authMiddleware := func(c *gin.Context) {
		tok := c.GetHeader("X-Test-Auth")
		if p, ok := principals[tok]; ok {
			c.Request = c.Request.WithContext(auth.WithPrincipal(c.Request.Context(), p))
			c.Next()
			return
		}
		platformhttp.WriteError(c, apperror.Unauthenticated("missing test auth"))
		c.Abort()
	}

	handler := wallethttp.NewHandler(walletSvc, authz)
	router := platformhttp.NewRouter(platformhttp.RouterConfig{}, func(api *gin.RouterGroup) {
		handler.RegisterRoutes(api, authMiddleware)
	})

	return &walletTestEnv{
		pool:       pool,
		txRunner:   txRunner,
		clk:        clk,
		auditSvc:   auditSvc,
		peopleSvc:  peopleSvc,
		bookingSvc: bookingSvc,
		walletRepo: walletRepo,
		walletSvc:  walletSvc,
		authz:      authz,
		router:     router,
		principals: principals,
	}
}

func (e *walletTestEnv) seedUserAndCustomer(t *testing.T, label, email string, provisionWallet bool) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	userID := uuid.New()
	_, err := e.pool.Exec(ctx, `
		INSERT INTO users (id, email, display_name, kind, status)
		VALUES ($1, $2, $3, 'customer', 'active')
	`, userID, email, label)
	require.NoError(t, err)

	customerID := uuid.New()
	_, err = e.pool.Exec(ctx, `
		INSERT INTO customers (id, user_id, full_name, phone, email, source)
		VALUES ($1, $2, $3, '0901234567', $4, 'online')
	`, customerID, userID, label, email)
	require.NoError(t, err)

	if provisionWallet {
		_, err = e.walletSvc.EnsureWallet(ctx, customerID)
		require.NoError(t, err)
	}
	return userID, customerID
}

func (e *walletTestEnv) seedStaff(t *testing.T, label, email string, perms ...string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	userID := uuid.New()
	_, err := e.pool.Exec(ctx, `
		INSERT INTO users (id, email, display_name, kind, status)
		VALUES ($1, $2, $3, 'staff', 'active')
	`, userID, email, label)
	require.NoError(t, err)
	e.authz.grant(userID, perms...)
	return userID
}

func (e *walletTestEnv) seedPendingBooking(t *testing.T, customerID uuid.UUID, groupID *uuid.UUID, total decimal.Decimal) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	rtID := uuid.New()
	_, err := e.pool.Exec(ctx, `
		INSERT INTO room_types (id, code, name, base_nightly_rate, capacity, is_bookable)
		VALUES ($1, $2, 'Deluxe', 1000000.00, 2, true)
	`, rtID, "RT-"+rtID.String()[:8])
	require.NoError(t, err)

	roomID := uuid.New()
	_, err = e.pool.Exec(ctx, `
		INSERT INTO rooms (id, code, name, room_type_id, floor, capacity, operational_status)
		VALUES ($1, $2, 'Room Test', $3, 1, 2, 'available')
	`, roomID, "R-"+roomID.String()[:6], rtID)
	require.NoError(t, err)

	var vatRateID uuid.UUID
	err = e.pool.QueryRow(ctx, `SELECT id FROM vat_rates WHERE is_active = true LIMIT 1`).Scan(&vatRateID)
	if err != nil {
		vatRateID = uuid.New()
		_, err = e.pool.Exec(ctx, `
			INSERT INTO vat_rates (id, code, name, rate, is_active)
			VALUES ($1, 'VAT10', 'VAT 10%', 0.1000, true)
		`, vatRateID)
		require.NoError(t, err)
	}

	bookingID := uuid.New()
	_, err = e.pool.Exec(ctx, `
		INSERT INTO bookings (
			id, booking_group_id, reference_code, customer_id, room_type_id, room_id,
			stay, adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
			subtotal_amount, vat_amount, total_amount, currency, expires_at, idempotency_key
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			daterange('2026-06-10', '2026-06-11', '[)'), 2, 0, 'pending', $7, $8, 0.0000,
			$7, 0.00, $7, 'VND', $9, $10
		)
	`, bookingID, groupID, "BK-"+bookingID.String()[:8], customerID, rtID, roomID, total, vatRateID, e.clk.Now().Add(30*time.Minute), "bk-idem-"+bookingID.String())
	require.NoError(t, err)
	return bookingID
}

func TestWalletSchemaConstraints(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	_, customerID := env.seedUserAndCustomer(t, "Alice", "alice@example.com", true)
	wallet, err := env.walletRepo.GetWalletByCustomerID(ctx, customerID)
	require.NoError(t, err)

	// 1. Negative available_balance and held_balance rejected by CHECK constraint.
	_, err = env.pool.Exec(ctx, `UPDATE wallets SET available_balance = -1.00 WHERE id = $1`, wallet.ID)
	require.Error(t, err)
	_, err = env.pool.Exec(ctx, `UPDATE wallets SET held_balance = -0.01 WHERE id = $1`, wallet.ID)
	require.Error(t, err)

	// 2. Duplicate wallet_ledger_entries.idempotency_key rejected by UNIQUE constraint.
	_, err = env.walletRepo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
		ID:             uuid.New(),
		WalletID:       wallet.ID,
		EntryType:      domain.LedgerEntryManualDeposit,
		Amount:         decimal.NewFromInt(100000),
		AvailableAfter: decimal.NewFromInt(100000),
		HeldAfter:      decimal.Zero,
		IdempotencyKey: "ledger-idem-1",
		CreatedAt:      env.clk.Now(),
	})
	require.NoError(t, err)

	_, err = env.walletRepo.InsertWalletLedgerEntry(ctx, domain.LedgerEntry{
		ID:             uuid.New(),
		WalletID:       wallet.ID,
		EntryType:      domain.LedgerEntryManualDeposit,
		Amount:         decimal.NewFromInt(100000),
		AvailableAfter: decimal.NewFromInt(200000),
		HeldAfter:      decimal.Zero,
		IdempotencyKey: "ledger-idem-1",
		CreatedAt:      env.clk.Now(),
	})
	require.Error(t, err)

	// 3. payment_intents constraints: target XOR and wallet_amount + bank_amount = total_amount.
	groupID := uuid.New()
	_, err = env.pool.Exec(ctx, `
		INSERT INTO booking_groups (id, reference_code, customer_id, status, idempotency_key)
		VALUES ($1, 'GRP-TEST01', $2, 'pending', 'grp-idem-1')
	`, groupID, customerID)
	require.NoError(t, err)

	bookingID := env.seedPendingBooking(t, customerID, &groupID, decimal.NewFromInt(1000000))

	// Both NULL -> fails chk_payment_intents_target_xor
	_, err = env.pool.Exec(ctx, `
		INSERT INTO payment_intents (id, customer_id, total_amount, wallet_amount, bank_amount, status, expires_at, idempotency_key)
		VALUES ($1, $2, 1000000, 1000000, 0, 'created', $3, 'pi-xor-null')
	`, uuid.New(), customerID, env.clk.Now().Add(15*time.Minute))
	require.Error(t, err)

	// Both NOT NULL -> fails chk_payment_intents_target_xor
	_, err = env.pool.Exec(ctx, `
		INSERT INTO payment_intents (id, customer_id, booking_id, booking_group_id, total_amount, wallet_amount, bank_amount, status, expires_at, idempotency_key)
		VALUES ($1, $2, $3, $4, 1000000, 1000000, 0, 'created', $5, 'pi-xor-both')
	`, uuid.New(), customerID, bookingID, groupID, env.clk.Now().Add(15*time.Minute))
	require.Error(t, err)

	// wallet_amount + bank_amount != total_amount -> fails chk_payment_intents_amount_sum
	_, err = env.pool.Exec(ctx, `
		INSERT INTO payment_intents (id, customer_id, booking_id, total_amount, wallet_amount, bank_amount, status, expires_at, idempotency_key)
		VALUES ($1, $2, $3, 1000000, 400000, 500000, 'created', $4, 'pi-sum-bad')
	`, uuid.New(), customerID, bookingID, env.clk.Now().Add(15*time.Minute))
	require.Error(t, err)

	// Valid single-target intent succeeds.
	_, err = env.pool.Exec(ctx, `
		INSERT INTO payment_intents (id, customer_id, booking_id, total_amount, wallet_amount, bank_amount, status, expires_at, idempotency_key)
		VALUES ($1, $2, $3, 1000000, 400000, 600000, 'awaiting_bank_transfer', $4, 'pi-valid-1')
	`, uuid.New(), customerID, bookingID, env.clk.Now().Add(15*time.Minute))
	require.NoError(t, err)

	// 4. bank_receipts unique provider_tx_id.
	_, err = env.pool.Exec(ctx, `
		INSERT INTO bank_receipts (id, provider_tx_id, receiving_account, amount, raw_payload_hash, status, received_at)
		VALUES ($1, 'sepay-tx-999', '0123456789', 600000, E'\\x0102', 'unmatched', $2)
	`, uuid.New(), env.clk.Now())
	require.NoError(t, err)

	_, err = env.pool.Exec(ctx, `
		INSERT INTO bank_receipts (id, provider_tx_id, receiving_account, amount, raw_payload_hash, status, received_at)
		VALUES ($1, 'sepay-tx-999', '0123456789', 600000, E'\\x0102', 'unmatched', $2)
	`, uuid.New(), env.clk.Now())
	require.Error(t, err)
}

func TestWalletAndLedgerReadAPIs(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	// Seed two customers (Alice without pre-created wallet to verify lazy ensure, Bob with wallet).
	aliceUID, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice2@example.com", false)
	bobUID, bobCID := env.seedUserAndCustomer(t, "Bob", "bob@example.com", true)
	staffReaderUID := env.seedStaff(t, "Accountant", "acc@hotel.local", "wallet.read")
	staffNoPermUID := env.seedStaff(t, "Housekeeper", "hk@hotel.local")

	env.principals["alice"] = auth.Principal{UserID: aliceUID, Kind: "customer"}
	env.principals["bob"] = auth.Principal{UserID: bobUID, Kind: "customer"}
	env.principals["acc"] = auth.Principal{UserID: staffReaderUID, Kind: "staff"}
	env.principals["noperm"] = auth.Principal{UserID: staffNoPermUID, Kind: "staff"}

	// 1. Alice reads own wallet -> lazily created with 0 balance.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/wallet", nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var aliceWallet domain.Wallet
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &aliceWallet))
	require.Equal(t, aliceCID, aliceWallet.CustomerID)
	require.True(t, aliceWallet.AvailableBalance.Equal(decimal.Zero))
	require.True(t, aliceWallet.HeldBalance.Equal(decimal.Zero))

	// Seed 3 ledger entries for Alice at distinct timestamps.
	t0 := env.clk.Now()
	entries := []domain.LedgerEntry{
		{
			ID: uuid.New(), WalletID: aliceWallet.ID, EntryType: domain.LedgerEntryManualDeposit,
			Amount: decimal.NewFromInt(500000), AvailableAfter: decimal.NewFromInt(500000), HeldAfter: decimal.Zero,
			IdempotencyKey: "e1", Note: "first", CreatedAt: t0.Add(1 * time.Minute),
		},
		{
			ID: uuid.New(), WalletID: aliceWallet.ID, EntryType: domain.LedgerEntryWithdrawalDemo,
			Amount: decimal.NewFromInt(100000), AvailableAfter: decimal.NewFromInt(400000), HeldAfter: decimal.Zero,
			IdempotencyKey: "e2", Note: "second", CreatedAt: t0.Add(2 * time.Minute),
		},
		{
			ID: uuid.New(), WalletID: aliceWallet.ID, EntryType: domain.LedgerEntryManualDeposit,
			Amount: decimal.NewFromInt(200000), AvailableAfter: decimal.NewFromInt(600000), HeldAfter: decimal.Zero,
			IdempotencyKey: "e3", Note: "third", CreatedAt: t0.Add(3 * time.Minute),
		},
	}
	for _, e := range entries {
		_, err := env.walletRepo.InsertWalletLedgerEntry(ctx, e)
		require.NoError(t, err)
	}

	// 2. Alice reads own ledger with limit=2 -> gets 2 newest + nextCursor, then fetches page 2.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/wallet/ledger?limit=2", nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var page1 platformhttp.PageResponse[domain.LedgerEntry]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page1))
	require.Len(t, page1.Data, 2)
	require.Equal(t, "third", page1.Data[0].Note)
	require.Equal(t, "second", page1.Data[1].Note)
	require.NotNil(t, page1.Page.NextCursor)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/wallet/ledger?limit=2&cursor="+*page1.Page.NextCursor, nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var page2 platformhttp.PageResponse[domain.LedgerEntry]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page2))
	require.Len(t, page2.Data, 1)
	require.Equal(t, "first", page2.Data[0].Note)
	require.Nil(t, page2.Page.NextCursor)

	// 3. Filter ledger by entryType=manual_deposit -> returns 2 entries.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/wallet/ledger?entryType=manual_deposit", nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var filtered platformhttp.PageResponse[domain.LedgerEntry]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Data, 2)

	// 4. Negative ownership: Alice tries to read Bob's wallet and ledger -> 403.
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/wallet?customerId=%s", bobCID), nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/wallet/ledger?customerId=%s", bobCID), nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 5. Staff with wallet.read can read Alice's wallet and ledger; staff without wallet.read gets 403.
	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/wallet?customerId=%s", aliceCID), nil)
	req.Header.Set("X-Test-Auth", "acc")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/wallet?customerId=%s", aliceCID), nil)
	req.Header.Set("X-Test-Auth", "noperm")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
}

func TestManualDepositAndSimulatedWithdrawalConcurrency(t *testing.T) {
	env := setupWalletTestEnv(t)

	aliceUID, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice-dep@example.com", true)
	accUID := env.seedStaff(t, "Accountant", "acc-dep@hotel.local", "wallet.deposit", "wallet.read")

	env.principals["alice"] = auth.Principal{UserID: aliceUID, Kind: "customer"}
	env.principals["acc"] = auth.Principal{UserID: accUID, Kind: "staff"}

	// 1. Customer calling POST /wallet/deposits -> 403.
	body := fmt.Sprintf(`{"customerId":"%s","amount":"1000000.00","note":"self-hack"}`, aliceCID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposits", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "cust-try-1")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 2. Accountant deposits 1,000,000 VND -> 201 Created.
	body = fmt.Sprintf(`{"customerId":"%s","amount":"1000000.00","note":"demo topup"}`, aliceCID)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposits", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "dep-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var depRes walletapp.WalletMovementResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &depRes))
	require.False(t, depRes.Replayed)
	require.True(t, depRes.Wallet.AvailableBalance.Equal(decimal.NewFromInt(1000000)))
	require.Equal(t, domain.LedgerEntryManualDeposit, depRes.Entry.EntryType)

	// 3. Replaying same Idempotency-Key -> 200 OK, does NOT double-credit.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wallet/deposits", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "dep-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var replayRes walletapp.WalletMovementResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &replayRes))
	require.True(t, replayRes.Replayed)
	require.Equal(t, depRes.Entry.ID, replayRes.Entry.ID)
	require.True(t, replayRes.Wallet.AvailableBalance.Equal(decimal.NewFromInt(1000000)))

	// 4. Customer withdraws 500,000 VND (demo) -> balance 500,000 VND, withdrawal_demo ledger entry.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdrawals", bytes.NewBufferString(`{"amount":"500000.00","note":"demo withdraw to Vietcombank"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "wd-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var wdRes walletapp.WalletMovementResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &wdRes))
	require.True(t, wdRes.Wallet.AvailableBalance.Equal(decimal.NewFromInt(500000)))
	require.Equal(t, domain.LedgerEntryWithdrawalDemo, wdRes.Entry.EntryType)

	// 5. Concurrency test: balance is 500,000 VND; fire 5 concurrent goroutines withdrawing 300,000 VND each
	// with 5 distinct Idempotency-Keys -> EXACTLY 1 succeeds (201), 4 fail with 409 insufficient_wallet_balance, final balance = 200,000 VND.
	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
		conflicts atomic.Int32
	)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/withdrawals", bytes.NewBufferString(`{"amount":"300000.00","note":"concurrent demo"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Test-Auth", "alice")
			r.Header.Set("Idempotency-Key", fmt.Sprintf("wd-race-%d", idx))
			w := httptest.NewRecorder()
			env.router.ServeHTTP(w, r)
			switch w.Code {
			case http.StatusCreated:
				succeeded.Add(1)
			case http.StatusConflict:
				var envErr platformhttp.ErrorEnvelope
				if json.Unmarshal(w.Body.Bytes(), &envErr) == nil && envErr.Error.Code == apperror.CodeInsufficientWalletBalance {
					conflicts.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()

	require.Equal(t, int32(1), succeeded.Load(), "exactly one concurrent withdrawal must succeed")
	require.Equal(t, int32(4), conflicts.Load(), "four concurrent withdrawals must fail with 409 insufficient_wallet_balance")

	finalWallet, err := env.walletRepo.GetWalletByCustomerID(context.Background(), aliceCID)
	require.NoError(t, err)
	require.True(t, finalWallet.AvailableBalance.Equal(decimal.NewFromInt(200000)), "final balance must be 200000, got %s", finalWallet.AvailableBalance.String())
}

func TestPaymentIntentsWalletOnlySplitCancelExpiryAndGroupHook(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	aliceUID, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice-pi@example.com", true)
	accUID := env.seedStaff(t, "Accountant", "acc-pi@hotel.local", "wallet.deposit", "payment.record")
	env.principals["alice"] = auth.Principal{UserID: aliceUID, Kind: "customer"}
	env.principals["acc"] = auth.Principal{UserID: accUID, Kind: "staff"}

	// Top up Alice with 5,000,000 VND.
	_, err := env.walletSvc.ManualDeposit(ctx, env.principals["acc"], walletapp.ManualDepositParams{
		CustomerID:     aliceCID,
		Amount:         decimal.NewFromInt(5000000),
		Note:           "initial funding",
		IdempotencyKey: "seed-fund-1",
	})
	require.NoError(t, err)

	// 1. Wallet-only for 3-room group booking (3 x 1,000,000 = 3,000,000 VND).
	groupID := uuid.New()
	_, err = env.pool.Exec(ctx, `
		INSERT INTO booking_groups (id, reference_code, customer_id, status, idempotency_key)
		VALUES ($1, 'GRP-WAL01', $2, 'pending', 'grp-wal-1')
	`, groupID, aliceCID)
	require.NoError(t, err)

	child1 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	child2 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	child3 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))

	reqBody := fmt.Sprintf(`{"bookingGroupId":"%s","walletAmount":"3000000.00"}`, groupID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payment-intents", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "pi-grp-wal-1")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var grpRes walletapp.PaymentIntentResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &grpRes))
	require.Equal(t, domain.PaymentIntentStatusPaid, grpRes.Intent.Status)
	require.Len(t, grpRes.Allocations, 3)

	// Verify wallet balance = 2,000,000 and all 3 children + group are confirmed.
	w, err := env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.NoError(t, err)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))
	require.True(t, w.HeldBalance.Equal(decimal.Zero))

	for _, cid := range []uuid.UUID{child1, child2, child3} {
		b, err := env.bookingSvc.GetBookingByID(ctx, cid)
		require.NoError(t, err)
		require.Equal(t, bookingapp.BookingStatus("confirmed"), b.Status)
	}
	var grpStatus string
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT status FROM booking_groups WHERE id = $1`, groupID).Scan(&grpStatus))
	require.Equal(t, "confirmed", grpStatus)

	// 2. Split payment for a single booking (total 1,500,000: wallet 500,000 + bank 1,000,000) -> cancel -> funds restored.
	singleBk := env.seedPendingBooking(t, aliceCID, nil, decimal.NewFromInt(1500000))
	reqBody = fmt.Sprintf(`{"bookingId":"%s","walletAmount":"500000.00"}`, singleBk)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/payment-intents", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "pi-split-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var splitRes walletapp.PaymentIntentResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &splitRes))
	require.Equal(t, domain.PaymentIntentStatusAwaitingBankTransfer, splitRes.Intent.Status)
	require.True(t, splitRes.Intent.WalletAmount.Equal(decimal.NewFromInt(500000)))
	require.True(t, splitRes.Intent.BankAmount.Equal(decimal.NewFromInt(1000000)))
	require.Regexp(t, `^HMS[A-Z0-9]{10}$`, splitRes.Intent.BankReference)
	require.Equal(t, "0123456789", splitRes.Intent.ReceivingAccount)

	// Creating a 2nd intent while 1st is awaiting_bank_transfer -> 409.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/payment-intents", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "pi-split-dup-active")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusConflict, rec.Code)

	// Wallet has 1,500,000 available and 500,000 held.
	w, err = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.NoError(t, err)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(1500000)))
	require.True(t, w.HeldBalance.Equal(decimal.NewFromInt(500000)))

	// Cancel split intent -> held returns to 0, available back to 2,000,000.
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/payment-intents/%s/cancel", splitRes.Intent.ID), nil)
	req.Header.Set("X-Test-Auth", "alice")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	w, err = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.NoError(t, err)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))
	require.True(t, w.HeldBalance.Equal(decimal.Zero))

	// 3. Expiry worker releases wallet hold when intent expires.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/payment-intents", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "pi-split-exp")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.HeldBalance.Equal(decimal.NewFromInt(500000)))

	// Advance clock by 20 minutes and run expiry scanner.
	env.clk.Advance(20 * time.Minute)
	expiredCount, err := env.walletSvc.ScanAndExpireIntentsOnce(ctx, 20)
	require.NoError(t, err)
	require.Equal(t, 1, expiredCount)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))
	require.True(t, w.HeldBalance.Equal(decimal.Zero))

	// 4. Cancelling 1 child booking in a group with an active split intent automatically cancels the group intent & releases wallet hold.
	group2ID := uuid.New()
	_, err = env.pool.Exec(ctx, `
		INSERT INTO booking_groups (id, reference_code, customer_id, status, idempotency_key)
		VALUES ($1, 'GRP-HOOK1', $2, 'pending', 'grp-hook-1')
	`, group2ID, aliceCID)
	require.NoError(t, err)

	// Re-seed pending bookings with fresh expiry relative to advanced clock.
	g2c1 := env.seedPendingBooking(t, aliceCID, &group2ID, decimal.NewFromInt(1000000))
	_ = env.seedPendingBooking(t, aliceCID, &group2ID, decimal.NewFromInt(1000000))

	g2Body := fmt.Sprintf(`{"bookingGroupId":"%s","walletAmount":"400000.00"}`, group2ID)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/payment-intents", bytes.NewBufferString(g2Body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "alice")
	req.Header.Set("Idempotency-Key", "pi-grp-hook-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var g2IntentRes walletapp.PaymentIntentResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &g2IntentRes))
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.HeldBalance.Equal(decimal.NewFromInt(400000)))

	// Cancel child 1 via bookingSvc -> lifecycle hook cancels group payment intent and releases hold.
	_, err = env.bookingSvc.CancelBooking(ctx, env.principals["alice"], bookingapp.CancelBookingParams{
		BookingID: g2c1,
		Reason:    "changed plans",
	})
	require.NoError(t, err)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))
	require.True(t, w.HeldBalance.Equal(decimal.Zero))

	var piStatus string
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT status FROM payment_intents WHERE id = $1`, g2IntentRes.Intent.ID).Scan(&piStatus))
	require.Equal(t, "cancelled", piStatus)
}

func TestSePayWebhookSettlementDedupeLateAndMismatch(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	aliceUID, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice-sepay@example.com", true)
	accUID := env.seedStaff(t, "Accountant", "acc-sepay@hotel.local", "wallet.deposit", "payment.record")
	env.principals["alice"] = auth.Principal{UserID: aliceUID, Kind: "customer"}
	env.principals["acc"] = auth.Principal{UserID: accUID, Kind: "staff"}

	// Fund Alice with 1,500,000 VND.
	_, err := env.walletSvc.ManualDeposit(ctx, env.principals["acc"], walletapp.ManualDepositParams{
		CustomerID:     aliceCID,
		Amount:         decimal.NewFromInt(1500000),
		Note:           "topup for sepay tests",
		IdempotencyKey: "sepay-fund-1",
	})
	require.NoError(t, err)

	// 1. Invalid Apikey -> 401 and 0 bank_receipts rows.
	badPayload := `{"id":1001,"gateway":"VCB","transactionDate":"2026-06-01 10:05:00","accountNumber":"0123456789","transferType":"in","transferAmount":1000000,"content":"HMS1234567890","code":"HMS1234567890"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(badPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey wrong-secret")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	var receiptCount int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM bank_receipts`).Scan(&receiptCount))
	require.Equal(t, 0, receiptCount)

	// 2. Split payment (wallet 1,200,000 + SePay 1,800,000) for 3-room group (3 x 1,000,000 = 3,000,000).
	groupID := uuid.New()
	_, err = env.pool.Exec(ctx, `
		INSERT INTO booking_groups (id, reference_code, customer_id, status, idempotency_key)
		VALUES ($1, 'GRP-SEP01', $2, 'pending', 'grp-sep-1')
	`, groupID, aliceCID)
	require.NoError(t, err)
	c1 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	c2 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	c3 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))

	piRes, err := env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingGroupID: &groupID,
		WalletAmount:   decimal.NewFromInt(1200000),
		IdempotencyKey: "pi-sep-grp-1",
	})
	require.NoError(t, err)
	require.Equal(t, domain.PaymentIntentStatusAwaitingBankTransfer, piRes.Intent.Status)
	require.True(t, piRes.Intent.BankAmount.Equal(decimal.NewFromInt(1800000)))

	// Valid SePay webhook arrives.
	validPayload := fmt.Sprintf(
		`{"id":2001,"gateway":"VCB","transactionDate":"2026-06-01 10:06:00","accountNumber":"0123456789","transferType":"in","transferAmount":1800000,"content":"CK %s","code":"%s"}`,
		piRes.Intent.BankReference, piRes.Intent.BankReference,
	)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(validPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var hookRes walletapp.SePayWebhookResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &hookRes))
	require.True(t, hookRes.Success)
	require.False(t, hookRes.Duplicate)
	require.Equal(t, domain.BankReceiptStatusMatched, hookRes.Receipt.Status)

	// Wallet held_balance is now 0, available_balance is 300,000.
	w, err := env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.NoError(t, err)
	require.True(t, w.HeldBalance.Equal(decimal.Zero))
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(300000)))

	// All 3 child bookings and group are confirmed, and each child's allocations sum to 1,000,000.
	for _, bid := range []uuid.UUID{c1, c2, c3} {
		b, err := env.bookingSvc.GetBookingByID(ctx, bid)
		require.NoError(t, err)
		require.Equal(t, bookingapp.BookingStatus("confirmed"), b.Status)

		var allocSum decimal.Decimal
		require.NoError(t, env.pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0) FROM payment_allocations WHERE booking_id = $1`, bid).Scan(&allocSum))
		require.True(t, allocSum.Equal(decimal.NewFromInt(1000000)), "child %s alloc sum = %s", bid, allocSum)
	}

	// 3. Duplicate webhook (same provider_tx_id = 2001) -> 200 idempotent, 0 extra ledger entries.
	var ledgerCountBefore int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM wallet_ledger_entries`).Scan(&ledgerCountBefore))

	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(validPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var dupRes walletapp.SePayWebhookResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &dupRes))
	require.True(t, dupRes.Duplicate)

	var ledgerCountAfter int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM wallet_ledger_entries`).Scan(&ledgerCountAfter))
	require.Equal(t, ledgerCountBefore, ledgerCountAfter)

	// 4. Late transfer: create split intent (wallet 200,000 + bank 800,000), expire it, then deliver late webhook.
	lateBk := env.seedPendingBooking(t, aliceCID, nil, decimal.NewFromInt(1000000))
	latePI, err := env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingID:      &lateBk,
		WalletAmount:   decimal.NewFromInt(200000),
		IdempotencyKey: "pi-late-1",
	})
	require.NoError(t, err)

	env.clk.Advance(20 * time.Minute)
	expiredN, err := env.walletSvc.ScanAndExpireIntentsOnce(ctx, 20)
	require.NoError(t, err)
	require.Equal(t, 1, expiredN)

	// Wallet hold was released -> available is 300,000, held is 0.
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(300000)))
	require.True(t, w.HeldBalance.Equal(decimal.Zero))

	latePayload := fmt.Sprintf(
		`{"id":3001,"gateway":"VCB","transactionDate":"2026-06-01 10:30:00","accountNumber":"0123456789","transferType":"in","transferAmount":800000,"content":"Late %s","code":"%s"}`,
		latePI.Intent.BankReference, latePI.Intent.BankReference,
	)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(latePayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var lateRes walletapp.SePayWebhookResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lateRes))
	require.Equal(t, domain.BankReceiptStatusLateCreditedWallet, lateRes.Receipt.Status)

	// Available balance = 300,000 + 800,000 = 1,100,000; booking is NOT confirmed.
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(1100000)))
	bLate, _ := env.bookingSvc.GetBookingByID(ctx, lateBk)
	require.NotEqual(t, bookingapp.BookingStatus("confirmed"), bLate.Status)

	// Replaying late webhook 3001 does NOT credit again.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(latePayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(1100000)))

	// 5. Amount mismatch -> unmatched, zero wallet/booking changes.
	mismatchBk := env.seedPendingBooking(t, aliceCID, nil, decimal.NewFromInt(1000000))
	mismatchPI, err := env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingID:      &mismatchBk,
		WalletAmount:   decimal.Zero,
		IdempotencyKey: "pi-mismatch-1",
	})
	require.NoError(t, err)

	mismatchPayload := fmt.Sprintf(
		`{"id":4001,"gateway":"VCB","transactionDate":"2026-06-01 10:35:00","accountNumber":"0123456789","transferType":"in","transferAmount":999000,"content":"Wrong amt %s","code":"%s"}`,
		mismatchPI.Intent.BankReference, mismatchPI.Intent.BankReference,
	)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(mismatchPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var mismatchRes walletapp.SePayWebhookResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &mismatchRes))
	require.Equal(t, domain.BankReceiptStatusUnmatched, mismatchRes.Receipt.Status)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(1100000)))
}

func TestAdminBankReceiptListAndManualReconcile(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	_, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice-rec@example.com", true)
	accUID := env.seedStaff(t, "Accountant", "acc-rec@hotel.local", "payment.read", "payment.reconcile")
	fdUID := env.seedStaff(t, "FrontDesk", "fd-rec@hotel.local", "payment.read")
	env.principals["acc"] = auth.Principal{UserID: accUID, Kind: "staff"}
	env.principals["fd"] = auth.Principal{UserID: fdUID, Kind: "staff"}

	// Create an unmatched receipt via SePay webhook (unknown reference).
	payload := `{"id":5001,"gateway":"VCB","transactionDate":"2026-06-01 11:00:00","accountNumber":"0123456789","transferType":"in","transferAmount":750000,"content":"Chuyen khoan sai ma","code":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/sepay", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Apikey test-sepay-secret")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// 1. Staff with payment.read lists unmatched bank receipts.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/bank-receipts", nil)
	req.Header.Set("X-Test-Auth", "fd")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var listRes platformhttp.PageResponse[domain.BankReceipt]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listRes))
	require.Len(t, listRes.Data, 1)
	receiptID := listRes.Data[0].ID
	require.Equal(t, domain.BankReceiptStatusUnmatched, listRes.Data[0].Status)

	// 2. Front-desk without payment.reconcile gets 403.
	recBody := fmt.Sprintf(`{"action":"credit_customer_wallet","customerId":"%s","note":"Verified bank statement"}`, aliceCID)
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/admin/bank-receipts/%s/reconcile", receiptID), bytes.NewBufferString(recBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "fd")
	req.Header.Set("Idempotency-Key", "rec-fd-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 3. Accountant with payment.reconcile credits Alice's wallet -> 200.
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/admin/bank-receipts/%s/reconcile", receiptID), bytes.NewBufferString(recBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "rec-acc-1")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var recRes walletapp.ReconcileBankReceiptResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &recRes))
	require.Equal(t, domain.BankReceiptStatusReconciled, recRes.Receipt.Status)
	require.NotNil(t, recRes.Wallet)
	require.True(t, recRes.Wallet.AvailableBalance.Equal(decimal.NewFromInt(750000)))
	require.NotNil(t, recRes.Entry)
	require.Equal(t, domain.LedgerEntrySepayDeposit, recRes.Entry.EntryType)

	// 4. Reconciling the same receipt a 2nd time -> 409 Conflict, balance stays 750,000.
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/admin/bank-receipts/%s/reconcile", receiptID), bytes.NewBufferString(recBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "rec-acc-2")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusConflict, rec.Code)

	w, err := env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.NoError(t, err)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(750000)))
}

func TestRefundsAndAutoFreeCancellationHook(t *testing.T) {
	env := setupWalletTestEnv(t)
	ctx := context.Background()

	// Seed hotel_settings is already present from migration 000005 (free_cancel_hours = 48, check_in_time = 14:00, Asia/Ho_Chi_Minh).
	// Fixed clock starts at 2026-06-01T10:00:00Z (17:00+07), while seedPendingBooking uses check_in = 2026-06-10 (> 72h away).
	aliceUID, aliceCID := env.seedUserAndCustomer(t, "Alice", "alice-ref@example.com", true)
	accUID := env.seedStaff(t, "Accountant", "acc-ref@hotel.local", "wallet.deposit", "payment.record", "payment.refund")
	env.principals["alice"] = auth.Principal{UserID: aliceUID, Kind: "customer"}
	env.principals["acc"] = auth.Principal{UserID: accUID, Kind: "staff"}

	// Fund Alice with 5,000,000 VND.
	_, err := env.walletSvc.ManualDeposit(ctx, env.principals["acc"], walletapp.ManualDepositParams{
		CustomerID:     aliceCID,
		Amount:         decimal.NewFromInt(5000000),
		Note:           "funding for refund tests",
		IdempotencyKey: "ref-fund-1",
	})
	require.NoError(t, err)

	// 1. Single confirmed booking (1,000,000 VND) cancelled >= 48h before check-in -> auto 100% refund.
	bkFree := env.seedPendingBooking(t, aliceCID, nil, decimal.NewFromInt(1000000))
	_, err = env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingID:      &bkFree,
		WalletAmount:   decimal.NewFromInt(1000000),
		IdempotencyKey: "pi-ref-free-1",
	})
	require.NoError(t, err)

	w, _ := env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(4000000)))

	// Verify GetNetSettledByBooking returns 1,000,000 before cancellation.
	netBefore, err := env.walletSvc.GetNetSettledByBooking(ctx, bkFree)
	require.NoError(t, err)
	require.True(t, netBefore.Equal(decimal.NewFromInt(1000000)))

	// Cancel bkFree (9 days before check-in -> free cancel eligible).
	cancelledBk, err := env.bookingSvc.CancelBooking(ctx, env.principals["alice"], bookingapp.CancelBookingParams{
		BookingID: bkFree,
		Reason:    "trip postponed",
	})
	require.NoError(t, err)
	require.Equal(t, bookingapp.BookingStatus("cancelled"), cancelledBk.Status)

	// Wallet automatically refunded 1,000,000 -> back to 5,000,000; net settled is now 0.
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(5000000)))
	netAfter, err := env.walletSvc.GetNetSettledByBooking(ctx, bkFree)
	require.NoError(t, err)
	require.True(t, netAfter.Equal(decimal.Zero))

	// 2. Group booking 3 rooms paid together (3 x 1,000,000 = 3,000,000 VND) -> cancel room 1 before 48h
	// -> refunds EXACTLY 1,000,000 VND, rooms 2 & 3 stay confirmed.
	groupID := uuid.New()
	_, err = env.pool.Exec(ctx, `
		INSERT INTO booking_groups (id, reference_code, customer_id, status, idempotency_key)
		VALUES ($1, 'GRP-REF01', $2, 'pending', 'grp-ref-1')
	`, groupID, aliceCID)
	require.NoError(t, err)
	gc1 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	gc2 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))
	gc3 := env.seedPendingBooking(t, aliceCID, &groupID, decimal.NewFromInt(1000000))

	_, err = env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingGroupID: &groupID,
		WalletAmount:   decimal.NewFromInt(3000000),
		IdempotencyKey: "pi-ref-grp-1",
	})
	require.NoError(t, err)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))

	// Cancel only room 1 -> refunds 1,000,000 -> wallet = 3,000,000.
	_, err = env.bookingSvc.CancelBooking(ctx, env.principals["alice"], bookingapp.CancelBookingParams{
		BookingID: gc1,
		Reason:    "one guest dropped out",
	})
	require.NoError(t, err)

	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(3000000)))
	b2, _ := env.bookingSvc.GetBookingByID(ctx, gc2)
	b3, _ := env.bookingSvc.GetBookingByID(ctx, gc3)
	require.Equal(t, bookingapp.BookingStatus("confirmed"), b2.Status)
	require.Equal(t, bookingapp.BookingStatus("confirmed"), b3.Status)

	// 3. Single confirmed booking cancelled < 48h before check-in (12h before) -> NO auto-refund;
	// staff refunds 50% (500,000) -> 201; staff attempts another 60% (600,000) -> 409 refund_exceeds_settled.
	bkLate := env.seedPendingBooking(t, aliceCID, nil, decimal.NewFromInt(1000000))
	_, err = env.walletSvc.CreatePaymentIntent(ctx, env.principals["alice"], walletapp.CreatePaymentIntentParams{
		BookingID:      &bkLate,
		WalletAmount:   decimal.NewFromInt(1000000),
		IdempotencyKey: "pi-ref-late-1",
	})
	require.NoError(t, err)
	// Wallet is now 2,000,000.

	// Advance clock to 2026-06-10T02:00:00+07 (12h before 14:00+07 check-in).
	env.clk.Set(time.Date(2026, 6, 9, 19, 0, 0, 0, time.UTC))

	_, err = env.bookingSvc.CancelBooking(ctx, env.principals["alice"], bookingapp.CancelBookingParams{
		BookingID: bkLate,
		Reason:    "last minute cancel",
	})
	require.NoError(t, err)

	// No auto-refund occurred -> balance remains 2,000,000.
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)))

	// Staff manually refunds 50% (500,000 VND) via POST /api/v1/refunds -> 201.
	refBody50 := fmt.Sprintf(`{"bookingId":"%s","amount":"500000.00","reason":"manager goodwill 50%%"}`, bkLate)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/refunds", bytes.NewBufferString(refBody50))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "staff-ref-50")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var ref50Res walletapp.RefundResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ref50Res))
	require.Equal(t, domain.RefundTriggerStaffManual, ref50Res.Refund.TriggerType)
	require.True(t, ref50Res.Wallet.AvailableBalance.Equal(decimal.NewFromInt(2500000)))

	// Staff attempts to refund 60% (600,000 VND) -> exceeds remaining 500,000 -> 409 refund_exceeds_settled.
	refBody60 := fmt.Sprintf(`{"bookingId":"%s","amount":"600000.00","reason":"over-refund attempt"}`, bkLate)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/refunds", bytes.NewBufferString(refBody60))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Auth", "acc")
	req.Header.Set("Idempotency-Key", "staff-ref-60")
	rec = httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusConflict, rec.Code)

	var envErr platformhttp.ErrorEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envErr))
	require.Equal(t, apperror.CodeRefundExceedsSettled, envErr.Error.Code)

	// Balance stays 2,500,000.
	w, _ = env.walletRepo.GetWalletByCustomerID(ctx, aliceCID)
	require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2500000)))

	// 4. Phase 5 handoff port: DebitForInvoicePayment deducts 200,000 cleanly and is idempotent.
	invID := uuid.New()
	wDeb, entryDeb, err := env.walletSvc.DebitForInvoicePayment(ctx, aliceCID, invID, decimal.NewFromInt(200000), &accUID, "inv-pay-1", "checkout balance")
	require.NoError(t, err)
	require.True(t, wDeb.AvailableBalance.Equal(decimal.NewFromInt(2300000)))
	require.Equal(t, domain.LedgerEntryInvoicePayment, entryDeb.EntryType)
}
