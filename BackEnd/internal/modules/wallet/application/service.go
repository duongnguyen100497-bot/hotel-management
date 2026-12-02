package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
)

// Exported application-level aliases for cross-module callers.
type (
	Wallet              = domain.Wallet
	LedgerEntry         = domain.LedgerEntry
	LedgerEntryType     = domain.LedgerEntryType
	WalletHold          = domain.WalletHold
	WalletHoldStatus    = domain.WalletHoldStatus
	PaymentIntent       = domain.PaymentIntent
	PaymentIntentStatus = domain.PaymentIntentStatus
	BankReceipt         = domain.BankReceipt
	BankReceiptStatus   = domain.BankReceiptStatus
	PaymentAllocation   = domain.PaymentAllocation
	AllocationSource    = domain.AllocationSource
	Refund              = domain.Refund
	RefundTriggerType   = domain.RefundTriggerType
)

const (
	EventPaymentLateCredited   = "payment.late_transfer_credited"
	EventPaymentRefundCredited = "payment.refund_credited"
	DefaultCurrency            = "VND"
)

// Repository defines the PostgreSQL persistence contract for the wallet & payments module.
type Repository interface {
	EnsureWallet(ctx context.Context, walletID, customerID uuid.UUID, currency string, now time.Time) (domain.Wallet, error)
	GetWalletByCustomerID(ctx context.Context, customerID uuid.UUID) (domain.Wallet, error)
	GetWalletByCustomerIDForUpdate(ctx context.Context, customerID uuid.UUID) (domain.Wallet, error)
	GetWalletByIDForUpdate(ctx context.Context, walletID uuid.UUID) (domain.Wallet, error)
	UpdateWalletBalances(ctx context.Context, walletID uuid.UUID, available, held decimal.Decimal, now time.Time) (domain.Wallet, error)
	InsertWalletLedgerEntry(ctx context.Context, entry domain.LedgerEntry) (domain.LedgerEntry, error)
	GetWalletLedgerEntryByIdempotencyKey(ctx context.Context, key string) (*domain.LedgerEntry, error)
	ListWalletLedgerEntries(ctx context.Context, walletID uuid.UUID, entryType string, fromAt, toAt *time.Time, cursor string, limit int) ([]domain.LedgerEntry, *string, error)

	InsertPaymentIntent(ctx context.Context, intent domain.PaymentIntent) (domain.PaymentIntent, error)
	GetPaymentIntentByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.PaymentIntent, error)
	GetPaymentIntentByCustomerIdempotencyKey(ctx context.Context, customerID uuid.UUID, key string) (*domain.PaymentIntent, error)
	FindActivePaymentIntentsByBookingOrGroupForUpdate(ctx context.Context, bookingID uuid.UUID, bookingGroupID *uuid.UUID) ([]domain.PaymentIntent, error)
	ClaimExpiredPaymentIntents(ctx context.Context, now time.Time, limit int) ([]domain.PaymentIntent, error)
	UpdatePaymentIntentStatus(ctx context.Context, id uuid.UUID, status domain.PaymentIntentStatus, now time.Time) (domain.PaymentIntent, error)
	FailPaymentIntent(ctx context.Context, id uuid.UUID, failureCode string, now time.Time) (domain.PaymentIntent, error)

	InsertWalletHold(ctx context.Context, hold domain.WalletHold) (domain.WalletHold, error)
	GetWalletHoldByIntentIDForUpdate(ctx context.Context, intentID uuid.UUID) (*domain.WalletHold, error)
	UpdateWalletHoldStatus(ctx context.Context, id uuid.UUID, status domain.WalletHoldStatus, now time.Time) (domain.WalletHold, error)

	InsertPaymentAllocation(ctx context.Context, alloc domain.PaymentAllocation) (domain.PaymentAllocation, error)
	ListPaymentAllocationsByIntentID(ctx context.Context, intentID uuid.UUID) ([]domain.PaymentAllocation, error)
	ListPaymentAllocationsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.PaymentAllocation, error)

	GetPaymentIntentByBankReferenceForUpdate(ctx context.Context, bankRef string) (*domain.PaymentIntent, error)
	InsertBankReceiptIfNotExists(ctx context.Context, receipt domain.BankReceipt) (domain.BankReceipt, bool, error)
	GetBankReceiptByProviderTxID(ctx context.Context, providerTxID string) (domain.BankReceipt, error)
	UpdateBankReceiptOutcome(ctx context.Context, id uuid.UUID, status domain.BankReceiptStatus, matchedIntentID, creditedCustomerID *uuid.UUID) (domain.BankReceipt, error)
	GetBankReceiptByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.BankReceipt, error)
	ReconcileBankReceipt(ctx context.Context, id uuid.UUID, creditedCustomerID *uuid.UUID, reconciledBy uuid.UUID, reconciledAt time.Time, note string) (domain.BankReceipt, error)
	ListBankReceipts(ctx context.Context, status string, fromAt, toAt *time.Time, cursor string, limit int) ([]domain.BankReceipt, *string, error)

	SumPaymentAllocationsByBookingID(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error)
	SumRefundsByBookingID(ctx context.Context, bookingID uuid.UUID) (decimal.Decimal, error)
	InsertRefund(ctx context.Context, refund domain.Refund) (domain.Refund, error)
	GetRefundByIdempotencyKey(ctx context.Context, key string) (*domain.Refund, error)

	InsertTopupIntent(ctx context.Context, intent domain.WalletTopupIntent) (domain.WalletTopupIntent, error)
	GetTopupIntentByCustomerIdempotencyKey(ctx context.Context, customerID uuid.UUID, key string) (*domain.WalletTopupIntent, error)
	GetActiveTopupIntentByCustomerForUpdate(ctx context.Context, customerID uuid.UUID) (*domain.WalletTopupIntent, error)
	GetTopupIntentByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.WalletTopupIntent, error)
	GetTopupIntentByBankReferenceForUpdate(ctx context.Context, bankRef string) (*domain.WalletTopupIntent, error)
	UpdateTopupIntentStatus(ctx context.Context, id uuid.UUID, status domain.TopupIntentStatus, creditedAmount decimal.Decimal, now time.Time) (domain.WalletTopupIntent, error)
	ClaimExpiredTopupIntents(ctx context.Context, now time.Time, limit int) ([]domain.WalletTopupIntent, error)
	UpdateBankReceiptTopupOutcome(ctx context.Context, id uuid.UUID, status domain.BankReceiptStatus, matchedTopupIntentID, creditedCustomerID *uuid.UUID) (domain.BankReceipt, error)
}

// DepositSettingsReader reads the admin-configured deposit multiplier from hotel_settings.
type DepositSettingsReader interface {
	GetDepositMultiplier(ctx context.Context) (int, error)
}

// PromotionPaymentPort is the optional port wired to the promotion module for ROOM promotion
// validation, atomic consumption on settlement, and release on failure.
type PromotionPaymentPort interface {
	ValidateRoomPromotionForPayment(ctx context.Context, target bookingapp.PayableTarget, paymentSources []promotionapp.PaymentSource, now time.Time) (*promotionapp.PromotionApplication, error)
	ConsumeRoomPromotionLocked(ctx context.Context, target bookingapp.PayableTarget, paymentSources []promotionapp.PaymentSource, now time.Time) (*promotionapp.PromotionApplication, error)
	ReleaseRoomPromotionLocked(ctx context.Context, bookingID, bookingGroupID *uuid.UUID, now time.Time) error
	ReleaseAndRestoreRoomPromotion(ctx context.Context, bookingID, bookingGroupID *uuid.UUID) error
}

// SePayConfig holds SePay incoming webhook verification and receiving account settings.
type SePayConfig struct {
	WebhookSecret    string
	ReceivingAccount string
	BankCode         string
	AccountName      string
}

// Service implements wallet, payment intent, top-up intent, SePay webhook, reconciliation, and refund workflows.
type Service struct {
	txRunner        db.TxRunner
	repo            Repository
	customers       peopleapp.CustomerReader
	bookings        bookingapp.BookingStatusService
	promotions      PromotionPaymentPort
	authz           rbacapp.Authorizer
	audit           auditapp.Recorder
	outbox          auditapp.OutboxEnqueuer
	depositSettings DepositSettingsReader
	sepay           SePayConfig
	clk             clock.Clock
	ids             id.Generator
	logger          *slog.Logger
}

// Compile-time interface assertions.
var (
	_ peopleapp.WalletProvisionerHook = (*Service)(nil)
	_ bookingapp.BookingLifecycleHook = (*Service)(nil)
	_ promotionapp.ActiveIntentChecker = (*Service)(nil)
)

// NewService constructs a wallet application service.
func NewService(
	txRunner db.TxRunner,
	repo Repository,
	customers peopleapp.CustomerReader,
	bookings bookingapp.BookingStatusService,
	authz rbacapp.Authorizer,
	audit auditapp.Recorder,
	outbox auditapp.OutboxEnqueuer,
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
		txRunner:  txRunner,
		repo:      repo,
		customers: customers,
		bookings:  bookings,
		authz:     authz,
		audit:     audit,
		outbox:    outbox,
		clk:       clk,
		ids:       ids,
		logger:    slog.Default(),
	}
}

// WithSePayConfig sets SePay webhook secret and receiving bank account details.
func (s *Service) WithSePayConfig(cfg SePayConfig) *Service {
	bankCode := strings.TrimSpace(cfg.BankCode)
	if bankCode == "" {
		bankCode = "VCB"
	}
	s.sepay = SePayConfig{
		WebhookSecret:    strings.TrimSpace(cfg.WebhookSecret),
		ReceivingAccount: strings.TrimSpace(cfg.ReceivingAccount),
		BankCode:         bankCode,
		AccountName:      strings.TrimSpace(cfg.AccountName),
	}
	return s
}

// WithDepositSettingsReader wires the admin deposit multiplier settings reader.
func (s *Service) WithDepositSettingsReader(reader DepositSettingsReader) *Service {
	s.depositSettings = reader
	return s
}

// WithLogger sets a structured logger on the wallet service.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// EnsureCustomerWallet implements peopleapp.WalletProvisionerHook so newly created customers
// receive a zero-balance wallet inside the same transaction.
func (s *Service) EnsureCustomerWallet(ctx context.Context, customerID, _ uuid.UUID) error {
	_, err := s.EnsureWallet(ctx, customerID)
	return err
}

// EnsureWallet idempotently provisions and returns a wallet for customerID.
func (s *Service) EnsureWallet(ctx context.Context, customerID uuid.UUID) (domain.Wallet, error) {
	if customerID == uuid.Nil {
		return domain.Wallet{}, apperror.Validation("customerId is required")
	}
	return s.repo.EnsureWallet(ctx, s.ids.NewUUID(), customerID, DefaultCurrency, s.clk.Now())
}

// GetWallet returns the wallet for the authenticated customer or for a target customerId (requires staff wallet.read).
func (s *Service) GetWallet(ctx context.Context, actor auth.Principal, targetCustomerID *uuid.UUID) (domain.Wallet, error) {
	customerID, err := s.resolveWalletTargetCustomer(ctx, actor, targetCustomerID)
	if err != nil {
		return domain.Wallet{}, err
	}
	return s.EnsureWallet(ctx, customerID)
}

// ListLedgerFilter defines query parameters for GET /api/v1/wallet/ledger.
type ListLedgerFilter struct {
	CustomerID *uuid.UUID
	EntryType  string
	FromAt     *time.Time
	ToAt       *time.Time
	Cursor     string
	Limit      int
}

// ListLedger returns cursor-paginated immutable wallet ledger entries for the authorized owner or staff (`wallet.read`).
func (s *Service) ListLedger(ctx context.Context, actor auth.Principal, filter ListLedgerFilter) (platformhttp.PageResponse[domain.LedgerEntry], error) {
	customerID, err := s.resolveWalletTargetCustomer(ctx, actor, filter.CustomerID)
	if err != nil {
		return platformhttp.PageResponse[domain.LedgerEntry]{}, err
	}
	if entryType := strings.TrimSpace(filter.EntryType); entryType != "" {
		if !domain.IsValidLedgerEntryType(domain.LedgerEntryType(entryType)) {
			return platformhttp.PageResponse[domain.LedgerEntry]{}, apperror.Validation("invalid entryType", apperror.FieldError{
				Field:   "entryType",
				Message: "unsupported wallet ledger entryType",
			})
		}
	}
	if filter.FromAt != nil && filter.ToAt != nil && filter.FromAt.After(*filter.ToAt) {
		return platformhttp.PageResponse[domain.LedgerEntry]{}, apperror.Validation("invalid date range", apperror.FieldError{
			Field:   "from",
			Message: "from must be before or equal to to",
		})
	}

	w, err := s.EnsureWallet(ctx, customerID)
	if err != nil {
		return platformhttp.PageResponse[domain.LedgerEntry]{}, err
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	items, nextCursor, err := s.repo.ListWalletLedgerEntries(ctx, w.ID, filter.EntryType, filter.FromAt, filter.ToAt, filter.Cursor, limit)
	if err != nil {
		return platformhttp.PageResponse[domain.LedgerEntry]{}, err
	}
	var curPtr *string
	if strings.TrimSpace(filter.Cursor) != "" {
		c := strings.TrimSpace(filter.Cursor)
		curPtr = &c
	}
	return platformhttp.PageResponse[domain.LedgerEntry]{
		Data: items,
		Page: platformhttp.PageInfo{
			Limit:      limit,
			Cursor:     curPtr,
			NextCursor: nextCursor,
		},
	}, nil
}

// resolveWalletTargetCustomer enforces ownership for customers and wallet.read for staff.
func (s *Service) resolveWalletTargetCustomer(ctx context.Context, actor auth.Principal, targetCustomerID *uuid.UUID) (uuid.UUID, error) {
	if actor.UserID == uuid.Nil {
		return uuid.Nil, apperror.Unauthenticated("authentication required")
	}
	if actor.Kind == "staff" || actor.Kind == "admin" {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "wallet.read"); err != nil {
				return uuid.Nil, err
			}
		}
		if targetCustomerID == nil || *targetCustomerID == uuid.Nil {
			return uuid.Nil, apperror.Validation("customerId query parameter is required for staff wallet lookup", apperror.FieldError{
				Field:   "customerId",
				Message: "must be a valid customer UUID",
			})
		}
		// Verify customer exists before lazily ensuring a wallet.
		if _, err := s.customers.GetCustomerByID(ctx, *targetCustomerID); err != nil {
			return uuid.Nil, err
		}
		return *targetCustomerID, nil
	}

	cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
	if err != nil {
		return uuid.Nil, err
	}
	if targetCustomerID != nil && *targetCustomerID != uuid.Nil && *targetCustomerID != cust.ID {
		return uuid.Nil, apperror.Forbidden("you do not have access to another customer's wallet")
	}
	return cust.ID, nil
}
