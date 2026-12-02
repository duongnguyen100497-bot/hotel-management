package promotion_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	promotionpg "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/persistence/postgres"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	propertypg "github.com/trandinh0506/hotel-management/backend/internal/modules/property/persistence/postgres"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	stayopspg "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/persistence/postgres"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	walletpg "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/persistence/postgres"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/testutil"
)

type stubAuthorizer struct{}

func (stubAuthorizer) Authorize(_ context.Context, _ auth.Principal, _ string) error { return nil }
func (stubAuthorizer) IsRootUser(_ context.Context, _ uuid.UUID) (bool, error)       { return true, nil }

var _ rbacapp.Authorizer = stubAuthorizer{}

type promoEnv struct {
	pool       *pgxpool.Pool
	clk        *clock.FixedClock
	admin      auth.Principal
	promoSvc   *promotionapp.Service
	bookingSvc *bookingapp.Service
	walletSvc  *walletapp.Service
	stayopsSvc *stayopsapp.Service
	vatRateID  uuid.UUID
	roomTypeID uuid.UUID
	serviceID  uuid.UUID
	roomSeq    atomic.Int32
}

func setupPromoEnv(t *testing.T) *promoEnv {
	t.Helper()
	pg := testutil.StartPostgres(t)
	pool := pg.Pool
	txRunner := db.NewTxRunner(pool)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := clock.NewFixed(now)
	ids := id.NewUUIDGenerator()
	authz := stubAuthorizer{}

	auditSvc := auditapp.NewService(auditpg.NewRepository(pool), clk, ids)
	peopleSvc := peopleapp.NewService(txRunner, peoplepg.NewRepository(pool), nil, nil, auditSvc, auditSvc, clk, ids)
	propertySvc := propertyapp.NewService(txRunner, propertypg.NewRepository(pool), authz, auditSvc, clk, ids)
	pricingSvc := pricingapp.NewService(txRunner, pricingpg.NewRepository(pool), propertySvc, authz, auditSvc, clk, ids)
	bookingSvc := bookingapp.NewService(txRunner, bookingpg.NewRepository(pool), propertySvc, propertySvc, pricingSvc, peopleSvc, authz, auditSvc, auditSvc, clk, ids)
	promoSvc := promotionapp.NewService(txRunner, promotionpg.NewRepository(pool), promotionapp.NewDefaultRegistry(), bookingSvc, pricingSvc, peopleSvc, authz, auditSvc, clk, ids)
	walletSvc := walletapp.NewService(txRunner, walletpg.NewRepository(pool), peopleSvc, bookingSvc, authz, auditSvc, auditSvc, clk, ids).
		WithSePayConfig(walletapp.SePayConfig{
			WebhookSecret:    "promo-sepay-secret",
			ReceivingAccount: "999888777",
		})
	walletSvc.SetPromotionService(promoSvc)
	promoSvc.SetActiveIntentChecker(walletSvc)
	peopleSvc.SetWalletProvisionerHook(walletSvc)
	bookingSvc.SetLifecycleHook(walletSvc)
	stayopsSvc := stayopsapp.NewService(txRunner, stayopspg.NewRepository(pool), bookingSvc, propertySvc, propertySvc, pricingSvc, walletSvc, peopleSvc, authz, auditSvc, auditSvc, clk, ids)
	stayopsSvc.SetPromotionService(promoSvc)

	ctx := context.Background()
	adminUserID := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO users (id, email, display_name, kind, status) VALUES ($1, $2, 'Admin', 'admin', 'active')`, adminUserID, "admin@test.local")
	require.NoError(t, err)
	admin := auth.Principal{UserID: adminUserID, Kind: "admin"}

	var vatRateID uuid.UUID
	err = pool.QueryRow(ctx, `UPDATE vat_rates SET rate = 0.1000 WHERE is_active = true RETURNING id`).Scan(&vatRateID)
	require.NoError(t, err)

	trueVal := true
	rt, err := propertySvc.CreateRoomType(ctx, admin, propertyapp.CreateRoomTypeParams{
		Code:            "DLX",
		Name:            "Deluxe",
		Capacity:        2,
		BaseNightlyRate: decimal.NewFromInt(1000000),
		IsBookable:      &trueVal,
	})
	require.NoError(t, err)

	svcCat, err := propertySvc.CreateService(ctx, admin, propertyapp.CreateServiceParams{
		Code:      "SPA",
		Name:      "Spa Massage",
		Category:  "wellness",
		UnitPrice: decimal.NewFromInt(500000),
		IsActive:  &trueVal,
	})
	require.NoError(t, err)

	return &promoEnv{
		pool:       pool,
		clk:        clk,
		admin:      admin,
		promoSvc:   promoSvc,
		bookingSvc: bookingSvc,
		walletSvc:  walletSvc,
		stayopsSvc: stayopsSvc,
		vatRateID:  vatRateID,
		roomTypeID: rt.ID,
		serviceID:  svcCat.ID,
	}
}

func (e *promoEnv) createCustomerWithWallet(t *testing.T, label string, balance int64) (auth.Principal, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	uid := uuid.New()
	cid := uuid.New()
	_, err := e.pool.Exec(ctx, `INSERT INTO users (id, email, display_name, kind, status) VALUES ($1, $2, $3, 'customer', 'active')`,
		uid, fmt.Sprintf("%s-%s@test.local", label, uid.String()[:8]), label)
	require.NoError(t, err)
	_, err = e.pool.Exec(ctx, `INSERT INTO customers (id, user_id, full_name, email, phone, source) VALUES ($1, $2, $3, $4, '0900000000', 'online')`,
		cid, uid, label, fmt.Sprintf("%s-%s@test.local", label, uid.String()[:8]))
	require.NoError(t, err)
	_, err = e.walletSvc.EnsureWallet(ctx, cid)
	require.NoError(t, err)
	if balance > 0 {
		_, err = e.walletSvc.ManualDeposit(ctx, e.admin, walletapp.ManualDepositParams{
			CustomerID:     cid,
			Amount:         decimal.NewFromInt(balance),
			IdempotencyKey: "seed-dep-" + cid.String(),
			Note:           "test seed",
		})
		require.NoError(t, err)
	}
	return auth.Principal{UserID: uid, Kind: "customer"}, cid
}

func (e *promoEnv) createPendingBooking(t *testing.T, customerID uuid.UUID, subtotal int64) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	seq := e.roomSeq.Add(1)
	roomID := uuid.New()
	_, err := e.pool.Exec(ctx, `INSERT INTO rooms (id, code, name, room_type_id, floor, capacity, operational_status) VALUES ($1, $2, $3, $4, 1, 2, 'available')`,
		roomID, fmt.Sprintf("R-%04d", seq), fmt.Sprintf("Room %04d", seq), e.roomTypeID)
	require.NoError(t, err)

	bid := uuid.New()
	sub := decimal.NewFromInt(subtotal)
	vat := sub.Mul(decimal.RequireFromString("0.10")).Round(0)
	tot := sub.Add(vat)
	exp := e.clk.Now().Add(30 * time.Minute)
	_, err = e.pool.Exec(ctx, `
		INSERT INTO bookings (
			id, reference_code, customer_id, room_id, room_type_id, stay,
			adults, children, status, nightly_rate_snapshot, vat_rate_id, vat_rate_snapshot,
			subtotal_amount, vat_amount, total_amount, currency, expires_at
		) VALUES (
			$1, $2, $3, $4, $5, daterange('2026-12-10'::date, '2026-12-11'::date, '[)'),
			2, 0, 'pending', $6, $7, 0.1000, $6, $8, $9, 'VND', $10
		)`,
		bid, fmt.Sprintf("BK-%04d", seq), customerID, roomID, e.roomTypeID,
		sub, e.vatRateID, vat, tot, exp,
	)
	require.NoError(t, err)
	return bid
}

func intPtr(v int) *int { return &v }

// Scenario 1: Last-slot concurrency race (max_uses=1, 20 concurrent wallet payments).
func TestPromotion_LastSlotConcurrencyRace_Wallet(t *testing.T) {
	env := setupPromoEnv(t)
	ctx := context.Background()
	now := env.clk.Now()

	promo, err := env.promoSvc.CreatePromotion(ctx, env.admin, promotionapp.CreatePromotionParams{
		Code:           "LASTSLOT",
		Scope:          promotionapp.ScopeRoom,
		Description:    "1 slot only",
		DiscountType:   promotionapp.DiscountTypeFixedAmount,
		DiscountParams: json.RawMessage(`{"amount":200000}`),
		ValidFrom:      now.Add(-time.Hour),
		ValidUntil:     now.Add(24 * time.Hour),
		MaxUses:        intPtr(1),
	})
	require.NoError(t, err)

	const N = 20
	type racer struct {
		principal auth.Principal
		custID    uuid.UUID
		bookingID uuid.UUID
	}
	racers := make([]racer, N)
	for i := 0; i < N; i++ {
		p, cid := env.createCustomerWithWallet(t, fmt.Sprintf("racer-%d", i), 2000000)
		bid := env.createPendingBooking(t, cid, 1000000) // subtotal 1,000,000 -> after 200k discount = 800k + 80k VAT = 880,000
		res, err := env.promoSvc.ApplyRoomPromotion(ctx, p, promotionapp.ApplyRoomPromotionParams{
			BookingID: &bid,
			Code:      "LASTSLOT",
		})
		require.NoError(t, err)
		require.True(t, res.TotalAfter.Equal(decimal.NewFromInt(880000)))
		racers[i] = racer{principal: p, custID: cid, bookingID: bid}
	}

	// Verify applying does NOT consume any slot.
	pBefore, err := env.promoSvc.GetPromotion(ctx, env.admin, promo.ID)
	require.NoError(t, err)
	require.Equal(t, 0, pBefore.UsedCount)

	var (
		wg        sync.WaitGroup
		startCh   = make(chan struct{})
		succeeded atomic.Int32
		exhausted atomic.Int32
	)
	for i := 0; i < N; i++ {
		r := racers[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			bid := r.bookingID
			_, payErr := env.walletSvc.CreatePaymentIntent(ctx, r.principal, walletapp.CreatePaymentIntentParams{
				BookingID:      &bid,
				WalletAmount:   decimal.NewFromInt(880000),
				IdempotencyKey: "race-" + bid.String(),
			})
			if payErr == nil {
				succeeded.Add(1)
				return
			}
			appErr, ok := apperror.As(payErr)
			if ok && appErr.Code == apperror.CodePromotionExhausted {
				exhausted.Add(1)
				return
			}
			t.Errorf("unexpected error for %s: %v", r.custID, payErr)
		}()
	}
	close(startCh)
	wg.Wait()

	require.Equal(t, int32(1), succeeded.Load(), "exactly 1 payment must win the last slot")
	require.Equal(t, int32(N-1), exhausted.Load(), "all other 19 must receive PROMOTION_EXHAUSTED")

	pAfter, err := env.promoSvc.GetPromotion(ctx, env.admin, promo.ID)
	require.NoError(t, err)
	require.Equal(t, 1, pAfter.UsedCount)

	// Verify losers' wallets were NOT debited and their bookings were restored to original 1,100,000 VND.
	paidWallets := 0
	untouchedWallets := 0
	for _, r := range racers {
		cid := r.custID
		w, err := env.walletSvc.GetWallet(ctx, r.principal, &cid)
		require.NoError(t, err)
		b, err := env.bookingSvc.GetBookingByID(ctx, r.bookingID)
		require.NoError(t, err)
		if w.AvailableBalance.Equal(decimal.NewFromInt(2000000 - 880000)) {
			paidWallets++
			require.Equal(t, "confirmed", string(b.Status))
		} else {
			require.True(t, w.AvailableBalance.Equal(decimal.NewFromInt(2000000)), "loser wallet must not be debited")
			require.True(t, b.TotalAmount.Equal(decimal.NewFromInt(1100000)), "loser booking must be restored to original price")
			require.Equal(t, "pending", string(b.Status))
			untouchedWallets++
		}
	}
	require.Equal(t, 1, paidWallets)
	require.Equal(t, N-1, untouchedWallets)
}

// Scenario 2: SePay webhook arrives after last slot is exhausted -> credits full bank transfer to wallet,
// fails intent with PROMOTION_EXHAUSTED, cancels booking immediately, and webhook replay is idempotent.
func TestPromotion_SePayWebhookExhausted_CreditsWalletAndCancelsBooking(t *testing.T) {
	env := setupPromoEnv(t)
	ctx := context.Background()
	now := env.clk.Now()

	_, err := env.promoSvc.CreatePromotion(ctx, env.admin, promotionapp.CreatePromotionParams{
		Code:           "SEPAY1",
		Scope:          promotionapp.ScopeRoom,
		DiscountType:   promotionapp.DiscountTypeFixedAmount,
		DiscountParams: json.RawMessage(`{"amount":200000}`),
		ValidFrom:      now.Add(-time.Hour),
		ValidUntil:     now.Add(24 * time.Hour),
		MaxUses:        intPtr(1),
	})
	require.NoError(t, err)

	// Customer A applies SEPAY1 and creates bank-only SePay intent for 880,000 VND.
	pA, cidA := env.createCustomerWithWallet(t, "custA", 0)
	bidA := env.createPendingBooking(t, cidA, 1000000)
	_, err = env.promoSvc.ApplyRoomPromotion(ctx, pA, promotionapp.ApplyRoomPromotionParams{BookingID: &bidA, Code: "SEPAY1"})
	require.NoError(t, err)
	intentResA, err := env.walletSvc.CreatePaymentIntent(ctx, pA, walletapp.CreatePaymentIntentParams{
		BookingID:      &bidA,
		WalletAmount:   decimal.Zero,
		IdempotencyKey: "sepay-a",
	})
	require.NoError(t, err)
	require.True(t, intentResA.Intent.BankAmount.Equal(decimal.NewFromInt(880000)))

	// Customer B takes the last slot via wallet before A's webhook arrives.
	pB, cidB := env.createCustomerWithWallet(t, "custB", 2000000)
	bidB := env.createPendingBooking(t, cidB, 1000000)
	_, err = env.promoSvc.ApplyRoomPromotion(ctx, pB, promotionapp.ApplyRoomPromotionParams{BookingID: &bidB, Code: "SEPAY1"})
	require.NoError(t, err)
	_, err = env.walletSvc.CreatePaymentIntent(ctx, pB, walletapp.CreatePaymentIntentParams{
		BookingID:      &bidB,
		WalletAmount:   decimal.NewFromInt(880000),
		IdempotencyKey: "wallet-b",
	})
	require.NoError(t, err)

	// Now SePay webhook for Customer A arrives.
	payload := walletapp.SePayWebhookPayload{
		ID:             90001,
		Gateway:        "Vietcombank",
		AccountNumber:  "999888777",
		TransferType:   "in",
		TransferAmount: decimal.NewFromInt(880000),
		Content:        "Thanh toan " + intentResA.Intent.BankReference,
		Code:           intentResA.Intent.BankReference,
	}
	rawBody, _ := json.Marshal(payload)
	whRes, err := env.walletSvc.HandleSePayWebhook(ctx, "Apikey promo-sepay-secret", rawBody, payload)
	require.NoError(t, err)
	require.True(t, whRes.Success)
	require.False(t, whRes.Duplicate)
	require.Equal(t, "late_credited_wallet", string(whRes.Receipt.Status))

	// Customer A's wallet credited 880,000 VND.
	wA, err := env.walletSvc.GetWallet(ctx, pA, &cidA)
	require.NoError(t, err)
	require.True(t, wA.AvailableBalance.Equal(decimal.NewFromInt(880000)))

	// Intent is failed with failureCode = PROMOTION_EXHAUSTED.
	failedIntent, err := env.walletSvc.GetPaymentIntent(ctx, pA, intentResA.Intent.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", string(failedIntent.Status))
	require.Equal(t, apperror.CodePromotionExhausted, failedIntent.FailureCode)

	// Booking A is cancelled immediately (room released).
	bA, err := env.bookingSvc.GetBookingByID(ctx, bidA)
	require.NoError(t, err)
	require.Equal(t, "cancelled", string(bA.Status))
	require.Equal(t, apperror.CodePromotionExhausted, bA.CancelReason)

	// Replay same webhook -> duplicate=true, wallet NOT credited a second time.
	whReplay, err := env.walletSvc.HandleSePayWebhook(ctx, "Apikey promo-sepay-secret", rawBody, payload)
	require.NoError(t, err)
	require.True(t, whReplay.Duplicate)
	wA2, err := env.walletSvc.GetWallet(ctx, pA, &cidA)
	require.NoError(t, err)
	require.True(t, wA2.AvailableBalance.Equal(decimal.NewFromInt(880000)))
}

// Scenario 3: 0-VND booking (discount >= base) -> CreatePaymentIntent returns PAYMENT_NOT_REQUIRED,
// ConfirmFreeBooking confirms booking and consumes 1 slot.
func TestPromotion_ZeroPayableConfirmFree(t *testing.T) {
	env := setupPromoEnv(t)
	ctx := context.Background()
	now := env.clk.Now()

	promo, err := env.promoSvc.CreatePromotion(ctx, env.admin, promotionapp.CreatePromotionParams{
		Code:           "FREEALL",
		Scope:          promotionapp.ScopeRoom,
		DiscountType:   promotionapp.DiscountTypeFixedAmount,
		DiscountParams: json.RawMessage(`{"amount":10000000}`),
		ValidFrom:      now.Add(-time.Hour),
		ValidUntil:     now.Add(24 * time.Hour),
		MaxUses:        intPtr(2),
	})
	require.NoError(t, err)

	p, cid := env.createCustomerWithWallet(t, "freeuser", 0)
	bid := env.createPendingBooking(t, cid, 1000000)
	res, err := env.promoSvc.ApplyRoomPromotion(ctx, p, promotionapp.ApplyRoomPromotionParams{BookingID: &bid, Code: "FREEALL"})
	require.NoError(t, err)
	require.True(t, res.DiscountAmount.Equal(decimal.NewFromInt(1000000)))
	require.True(t, res.TotalAfter.IsZero())

	// CreatePaymentIntent must reject with PAYMENT_NOT_REQUIRED.
	_, err = env.walletSvc.CreatePaymentIntent(ctx, p, walletapp.CreatePaymentIntentParams{
		BookingID:      &bid,
		WalletAmount:   decimal.Zero,
		IdempotencyKey: "free-pi",
	})
	appErr, ok := apperror.As(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodePaymentNotRequired, appErr.Code)

	// ConfirmFreeBooking confirms and consumes 1 slot.
	confirmed, err := env.promoSvc.ConfirmFreeBooking(ctx, p, &bid, nil)
	require.NoError(t, err)
	require.Len(t, confirmed, 1)
	require.Equal(t, "confirmed", string(confirmed[0].Status))

	pAfter, err := env.promoSvc.GetPromotion(ctx, env.admin, promo.ID)
	require.NoError(t, err)
	require.Equal(t, 1, pAfter.UsedCount)
}

// Scenario 4: Payment source rule, scope conflict, cancel before/after payment does not refund slot,
// and SERVICE promotion unlimited reuse + expiration at checkout.
func TestPromotion_PaymentSource_ScopeConflict_And_ServiceCheckout(t *testing.T) {
	env := setupPromoEnv(t)
	ctx := context.Background()
	now := env.clk.Now()

	// Wallet-only ROOM promotion.
	roomPromo, err := env.promoSvc.CreatePromotion(ctx, env.admin, promotionapp.CreatePromotionParams{
		Code:           "WALLETONLY",
		Scope:          promotionapp.ScopeRoom,
		DiscountType:   promotionapp.DiscountTypePercentage,
		DiscountParams: json.RawMessage(`{"percent":10,"maxDiscount":500000}`),
		Constraints: []promotionapp.ConstraintSpec{
			{Kind: "payment_source", Params: json.RawMessage(`{"allowed":["wallet"]}`)},
		},
		ValidFrom:          now.Add(-time.Hour),
		ValidUntil:         now.Add(24 * time.Hour),
		MaxUses:            intPtr(5),
		MaxUsesPerCustomer: intPtr(1),
	})
	require.NoError(t, err)

	// Unlimited SERVICE promotion.
	_, err = env.promoSvc.CreatePromotion(ctx, env.admin, promotionapp.CreatePromotionParams{
		Code:           "SVC50",
		Scope:          promotionapp.ScopeService,
		DiscountType:   promotionapp.DiscountTypePercentage,
		DiscountParams: json.RawMessage(`{"percent":50}`),
		ValidFrom:      now.Add(-time.Hour),
		ValidUntil:     now.Add(2 * time.Hour),
	})
	require.NoError(t, err)

	p, cid := env.createCustomerWithWallet(t, "combo", 5000000)
	bid := env.createPendingBooking(t, cid, 1000000)

	// Apply ROOM promo (10% of 1M = 100k -> subtotal 900k, VAT 90k, total 990k).
	_, err = env.promoSvc.ApplyRoomPromotion(ctx, p, promotionapp.ApplyRoomPromotionParams{BookingID: &bid, Code: "WALLETONLY"})
	require.NoError(t, err)

	// Applying a second ROOM promo fails with PROMOTION_SCOPE_CONFLICT.
	_, err = env.promoSvc.ApplyRoomPromotion(ctx, p, promotionapp.ApplyRoomPromotionParams{BookingID: &bid, Code: "WALLETONLY"})
	appErr, ok := apperror.As(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodePromotionScopeConflict, appErr.Code)

	// Attempting SePay or split payment fails with PROMOTION_PAYMENT_SOURCE_NOT_ALLOWED.
	_, err = env.walletSvc.CreatePaymentIntent(ctx, p, walletapp.CreatePaymentIntentParams{
		BookingID:      &bid,
		WalletAmount:   decimal.NewFromInt(500000),
		IdempotencyKey: "mix-fail",
	})
	appErr, ok = apperror.As(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodePromotionPaymentSourceNotAllowed, appErr.Code)

	// Wallet-only succeeds.
	_, err = env.walletSvc.CreatePaymentIntent(ctx, p, walletapp.CreatePaymentIntentParams{
		BookingID:      &bid,
		WalletAmount:   decimal.NewFromInt(990000),
		IdempotencyKey: "wallet-ok",
	})
	require.NoError(t, err)

	// Same customer cannot use WALLETONLY again (max_uses_per_customer = 1).
	bid2 := env.createPendingBooking(t, cid, 1000000)
	_, err = env.promoSvc.ApplyRoomPromotion(ctx, p, promotionapp.ApplyRoomPromotionParams{BookingID: &bid2, Code: "WALLETONLY"})
	appErr, ok = apperror.As(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodePromotionCustomerLimit, appErr.Code)

	// Check-in bid, add service (500,000 VND), preview & checkout with SERVICE code SVC50 (1 ROOM + 1 SERVICE allowed).
	ciRes, err := env.stayopsSvc.CheckIn(ctx, env.admin, stayopsapp.CheckInParams{BookingID: bid})
	require.NoError(t, err)
	_, err = env.stayopsSvc.AddStayService(ctx, env.admin, stayopsapp.AddStayServiceParams{
		StayID:    ciRes.Stay.ID,
		ServiceID: env.serviceID,
		Quantity:  decimal.NewFromInt(1),
	})
	require.NoError(t, err)

	preview, err := env.stayopsSvc.PreviewCheckoutPromotion(ctx, env.admin, ciRes.Stay.ID, "SVC50")
	require.NoError(t, err)
	require.True(t, preview.ServiceDiscountAmount.Equal(decimal.NewFromInt(250000)))
	require.True(t, preview.ServiceSubtotalAfter.Equal(decimal.NewFromInt(250000)))
	require.True(t, preview.ServiceVatAfter.Equal(decimal.NewFromInt(25000)))

	coRes, err := env.stayopsSvc.CheckOut(ctx, env.admin, stayopsapp.CheckOutParams{
		BookingID:            bid,
		ServicePromotionCode: "SVC50",
	})
	require.NoError(t, err)
	// Room total 990,000 + Service after 50% discount 275,000 = 1,265,000; already paid 990,000 -> remaining 275,000.
	require.True(t, coRes.Invoice.TotalAmount.Equal(decimal.NewFromInt(1265000)))
	require.True(t, coRes.Invoice.DiscountAmount.Equal(decimal.NewFromInt(350000))) // 100k room + 250k service
	require.True(t, coRes.Invoice.RemainingDueAmount.Equal(decimal.NewFromInt(275000)))

	// SERVICE code can be reused on another stay, and is blocked after valid_until.
	p2, cid2 := env.createCustomerWithWallet(t, "svc-reuse", 2000000)
	bid3 := env.createPendingBooking(t, cid2, 1000000)
	_, err = env.walletSvc.CreatePaymentIntent(ctx, p2, walletapp.CreatePaymentIntentParams{
		BookingID:      &bid3,
		WalletAmount:   decimal.NewFromInt(1100000),
		IdempotencyKey: "reuse-pay",
	})
	require.NoError(t, err)
	ciRes2, err := env.stayopsSvc.CheckIn(ctx, env.admin, stayopsapp.CheckInParams{BookingID: bid3})
	require.NoError(t, err)
	_, err = env.stayopsSvc.AddStayService(ctx, env.admin, stayopsapp.AddStayServiceParams{
		StayID:    ciRes2.Stay.ID,
		ServiceID: env.serviceID,
		Quantity:  decimal.NewFromInt(1),
	})
	require.NoError(t, err)

	// Reuse succeeds while still valid.
	_, err = env.stayopsSvc.PreviewCheckoutPromotion(ctx, env.admin, ciRes2.Stay.ID, "SVC50")
	require.NoError(t, err)

	// Advance clock past valid_until -> blocked with PROMOTION_EXPIRED.
	env.clk.Advance(3 * time.Hour)
	_, err = env.stayopsSvc.CheckOut(ctx, env.admin, stayopsapp.CheckOutParams{
		BookingID:            bid3,
		ServicePromotionCode: "SVC50",
	})
	appErr, ok = apperror.As(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodePromotionExpired, appErr.Code)

	// Verify roomPromo used_count stayed 1.
	rp, err := env.promoSvc.GetPromotion(ctx, env.admin, roomPromo.ID)
	require.NoError(t, err)
	require.Equal(t, 1, rp.UsedCount)
}
