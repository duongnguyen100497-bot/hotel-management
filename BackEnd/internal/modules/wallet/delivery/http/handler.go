package http

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/money"
)

// Handler exposes HTTP endpoints for wallets, payment intents, SePay webhooks, reconciliation, and refunds.
type Handler struct {
	service *walletapp.Service
	authz   rbacapp.Authorizer
}

// NewHandler constructs a wallet HTTP handler.
func NewHandler(service *walletapp.Service, authz rbacapp.Authorizer) *Handler {
	return &Handler{
		service: service,
		authz:   authz,
	}
}

// RegisterRoutes mounts wallet and payment routes under /api/v1.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	// Provider-authenticated incoming SePay webhook (uses Authorization: Apikey <secret>, NOT JWT).
	api.POST("/webhooks/sepay", h.handleSePayWebhook)

	authed := api.Group("")
	authed.Use(authMiddleware)
	{
		authed.GET("/wallet", h.handleGetWallet)
		authed.GET("/wallet/ledger", h.handleListWalletLedger)
		authed.POST("/wallet/deposits", h.handleManualDeposit)
		authed.POST("/wallet/withdrawals", h.handleWithdrawDemo)
		authed.POST("/wallet/topup-intents", h.handleCreateTopupIntent)
		authed.GET("/wallet/topup-intents/active", h.handleGetActiveTopupIntent)
		authed.POST("/wallet/topup-intents/:id/cancel", h.handleCancelTopupIntent)
		authed.POST("/payment-intents", h.handleCreatePaymentIntent)
		authed.GET("/payment-intents/active", h.handleGetActivePaymentIntent)
		authed.GET("/payment-intents/:id", h.handleGetPaymentIntent)
		authed.POST("/payment-intents/:id/cancel", h.handleCancelPaymentIntent)
		authed.GET("/admin/bank-receipts", h.handleListBankReceipts)
		authed.POST("/admin/bank-receipts/:id/reconcile", h.handleReconcileBankReceipt)
		authed.POST("/refunds", h.handleCreateRefund)
	}
}

func (h *Handler) handleGetWallet(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	customerID, err := parseOptionalUUIDQuery(c, "customerId")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	wallet, err := h.service.GetWallet(c.Request.Context(), actor, customerID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, wallet)
}

func (h *Handler) handleListWalletLedger(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	customerID, err := parseOptionalUUIDQuery(c, "customerId")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	fromAt, err := parseOptionalTimeQuery(c, "from")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	toAt, err := parseOptionalTimeQuery(c, "to")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	limit, cursor, err := platformhttp.ParseCursorParams(c, 20, 100)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	resp, err := h.service.ListLedger(c.Request.Context(), actor, walletapp.ListLedgerFilter{
		CustomerID: customerID,
		EntryType:  strings.TrimSpace(c.Query("entryType")),
		FromAt:     fromAt,
		ToAt:       toAt,
		Cursor:     cursor,
		Limit:      limit,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, resp)
}

type manualDepositRequest struct {
	CustomerID string `json:"customerId"`
	Amount     string `json:"amount"`
	Note       string `json:"note"`
}

func (h *Handler) handleManualDeposit(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req manualDepositRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	customerID, err := uuid.Parse(strings.TrimSpace(req.CustomerID))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid customerId", apperror.FieldError{
			Field:   "customerId",
			Message: "must be a valid UUID",
		}))
		return
	}

	amount, err := money.Parse(req.Amount)
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid amount", apperror.FieldError{
			Field:   "amount",
			Message: err.Error(),
		}))
		return
	}

	res, err := h.service.ManualDeposit(c.Request.Context(), actor, walletapp.ManualDepositParams{
		CustomerID:     customerID,
		Amount:         amount,
		Note:           req.Note,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	platformhttp.WriteJSON(c, status, res)
}

type withdrawDemoRequest struct {
	Amount string `json:"amount"`
	Note   string `json:"note"`
}

func (h *Handler) handleWithdrawDemo(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req withdrawDemoRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	amount, err := money.Parse(req.Amount)
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid amount", apperror.FieldError{
			Field:   "amount",
			Message: err.Error(),
		}))
		return
	}

	res, err := h.service.WithdrawDemo(c.Request.Context(), actor, walletapp.WithdrawDemoParams{
		Amount:         amount,
		Note:           req.Note,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	platformhttp.WriteJSON(c, status, res)
}

type createTopupIntentRequest struct {
	WalletAmount string `json:"walletAmount"`
}

func (h *Handler) handleCreateTopupIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req createTopupIntentRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	walletAmount, err := money.Parse(strings.TrimSpace(req.WalletAmount))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid walletAmount", apperror.FieldError{
			Field:   "walletAmount",
			Message: err.Error(),
		}))
		return
	}

	res, err := h.service.CreateTopupIntent(c.Request.Context(), actor, walletapp.CreateTopupIntentParams{
		WalletAmount:   walletAmount,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	platformhttp.WriteJSON(c, status, res)
}

func (h *Handler) handleGetActiveTopupIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	intent, err := h.service.GetActiveTopupIntent(c.Request.Context(), actor)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"intent": intent})
}

func (h *Handler) handleCancelTopupIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	intentID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid top-up intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	cancelled, err := h.service.CancelTopupIntent(c.Request.Context(), actor, intentID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": cancelled})
}

type createPaymentIntentRequest struct {
	BookingID      string `json:"bookingId"`
	BookingGroupID string `json:"bookingGroupId"`
	WalletAmount   string `json:"walletAmount"`
}

func (h *Handler) handleCreatePaymentIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req createPaymentIntentRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	var bookingID *uuid.UUID
	if raw := strings.TrimSpace(req.BookingID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid bookingId", apperror.FieldError{
				Field:   "bookingId",
				Message: "must be a valid UUID",
			}))
			return
		}
		bookingID = &parsed
	}

	var groupID *uuid.UUID
	if raw := strings.TrimSpace(req.BookingGroupID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid bookingGroupId", apperror.FieldError{
				Field:   "bookingGroupId",
				Message: "must be a valid UUID",
			}))
			return
		}
		groupID = &parsed
	}

	walletAmount := decimal.Zero
	if raw := strings.TrimSpace(req.WalletAmount); raw != "" {
		parsed, err := money.Parse(raw)
		if err != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid walletAmount", apperror.FieldError{
				Field:   "walletAmount",
				Message: err.Error(),
			}))
			return
		}
		walletAmount = parsed
	}

	res, err := h.service.CreatePaymentIntent(c.Request.Context(), actor, walletapp.CreatePaymentIntentParams{
		BookingID:      bookingID,
		BookingGroupID: groupID,
		WalletAmount:   walletAmount,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	platformhttp.WriteJSON(c, status, res)
}

func (h *Handler) handleGetActivePaymentIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	bookingID, err := parseOptionalUUIDQuery(c, "bookingId")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	groupID, err := parseOptionalUUIDQuery(c, "bookingGroupId")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	intent, err := h.service.GetActivePaymentIntent(c.Request.Context(), actor, bookingID, groupID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"intent": intent})
}

func (h *Handler) handleGetPaymentIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	intentID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid payment intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	intent, err := h.service.GetPaymentIntent(c.Request.Context(), actor, intentID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, intent)
}

func (h *Handler) handleCancelPaymentIntent(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	intentID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid payment intent id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	intent, err := h.service.CancelPaymentIntent(c.Request.Context(), actor, intentID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, intent)
}

func (h *Handler) handleSePayWebhook(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	if err := h.service.VerifySePayAuthorization(authHeader); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("failed to read webhook payload"))
		return
	}

	var payload walletapp.SePayWebhookPayload
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid JSON webhook payload"))
		return
	}

	res, err := h.service.HandleSePayWebhook(c.Request.Context(), authHeader, rawBody, payload)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, res)
}

func (h *Handler) handleListBankReceipts(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	fromAt, err := parseOptionalTimeQuery(c, "from")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	toAt, err := parseOptionalTimeQuery(c, "to")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	limit, cursor, err := platformhttp.ParseCursorParams(c, 20, 100)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	resp, err := h.service.ListBankReceipts(c.Request.Context(), actor, walletapp.ListBankReceiptsFilter{
		Status: strings.TrimSpace(c.Query("status")),
		FromAt: fromAt,
		ToAt:   toAt,
		Cursor: cursor,
		Limit:  limit,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, resp)
}

type reconcileBankReceiptRequest struct {
	Action     string `json:"action"`
	CustomerID string `json:"customerId"`
	Note       string `json:"note"`
}

func (h *Handler) handleReconcileBankReceipt(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	receiptID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid receipt id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	var req reconcileBankReceiptRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	var customerID *uuid.UUID
	if raw := strings.TrimSpace(req.CustomerID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid customerId", apperror.FieldError{
				Field:   "customerId",
				Message: "must be a valid UUID",
			}))
			return
		}
		customerID = &parsed
	}

	res, err := h.service.ReconcileBankReceipt(c.Request.Context(), actor, walletapp.ReconcileBankReceiptParams{
		ReceiptID:      receiptID,
		Action:         req.Action,
		CustomerID:     customerID,
		Note:           req.Note,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, res)
}

type createRefundRequest struct {
	BookingID string `json:"bookingId"`
	Amount    string `json:"amount"`
	Reason    string `json:"reason"`
}

func (h *Handler) handleCreateRefund(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req createRefundRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	bookingID, err := uuid.Parse(strings.TrimSpace(req.BookingID))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid bookingId", apperror.FieldError{
			Field:   "bookingId",
			Message: "must be a valid UUID",
		}))
		return
	}

	amount, err := money.Parse(req.Amount)
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid amount", apperror.FieldError{
			Field:   "amount",
			Message: err.Error(),
		}))
		return
	}

	res, err := h.service.CreateRefund(c.Request.Context(), actor, walletapp.CreateRefundParams{
		BookingID:      bookingID,
		Amount:         amount,
		Reason:         req.Reason,
		IdempotencyKey: platformhttp.IdempotencyKey(c),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	}
	platformhttp.WriteJSON(c, status, res)
}

func parseOptionalUUIDQuery(c *gin.Context, param string) (*uuid.UUID, error) {
	raw := strings.TrimSpace(c.Query(param))
	if raw == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation("invalid "+param, apperror.FieldError{
			Field:   param,
			Message: "must be a valid UUID",
		})
	}
	return &parsed, nil
}

func parseOptionalTimeQuery(c *gin.Context, param string) (*time.Time, error) {
	raw := strings.TrimSpace(c.Query(param))
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, nil
	}
	if d, err := time.Parse("2006-01-02", raw); err == nil {
		if param == "to" {
			end := d.Add(24*time.Hour - time.Nanosecond)
			return &end, nil
		}
		return &d, nil
	}
	return nil, apperror.Validation("invalid "+param, apperror.FieldError{
		Field:   param,
		Message: "must be RFC3339 timestamp or YYYY-MM-DD date",
	})
}
