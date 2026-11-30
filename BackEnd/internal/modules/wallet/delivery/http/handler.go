package http

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	walletapp "github.com/trandinh0506/hotel-management/backend/internal/modules/wallet/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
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
	authed := api.Group("")
	authed.Use(authMiddleware)
	{
		authed.GET("/wallet", h.handleGetWallet)
		authed.GET("/wallet/ledger", h.handleListWalletLedger)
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
