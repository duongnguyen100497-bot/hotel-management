package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	stayopsapp "github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// Handler serves HTTP endpoints for stay operations (check-in, services, check-out, invoices, counter payments).
type Handler struct {
	svc        *stayopsapp.Service
	authorizer rbacapp.Authorizer
}

// NewHandler constructs a stayops HTTP handler.
func NewHandler(svc *stayopsapp.Service, authorizer rbacapp.Authorizer) *Handler {
	return &Handler{
		svc:        svc,
		authorizer: authorizer,
	}
}

// RegisterRoutes mounts stayops routes on api (/api/v1).
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	secured := api.Group("")
	if authMiddleware != nil {
		secured.Use(authMiddleware)
	}

	secured.POST("/bookings/:id/check-in", rbacapp.RequirePermission(h.authorizer, "stay.check_in"), h.handleCheckIn)
	secured.POST("/bookings/:id/check-out", rbacapp.RequirePermission(h.authorizer, "stay.check_out"), h.handleCheckOut)
	secured.POST("/stays/:stayId/checkout", rbacapp.RequirePermission(h.authorizer, "stay.check_out"), h.handleCheckOutByStay)
	secured.POST("/stays/:stayId/checkout/preview-promotion", rbacapp.RequirePermission(h.authorizer, "stay.check_out"), h.handlePreviewCheckoutPromotion)
	secured.POST("/stays/:stayId/services", rbacapp.RequirePermission(h.authorizer, "stay.service.manage"), h.handleAddStayService)
	secured.GET("/stays/:stayId/services", h.handleListStayServices)

	secured.POST("/invoices/:id/payments", rbacapp.RequirePermission(h.authorizer, "payment.record"), h.handleRecordInvoicePayment)
	secured.GET("/invoices", rbacapp.RequirePermission(h.authorizer, "invoice.read"), h.handleListInvoices)
	secured.GET("/invoices/:id", h.handleGetInvoiceDetail)
	secured.GET("/me/invoices", h.handleListMyInvoices)
}

type checkInRequest struct {
	Note string `json:"note"`
}

func (h *Handler) handleCheckIn(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid booking id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	var req checkInRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := platformhttp.DecodeJSON(c, &req); err != nil && !errors.Is(err, io.EOF) {
			platformhttp.WriteError(c, err)
			return
		}
	}

	res, err := h.svc.CheckIn(c.Request.Context(), actor, stayopsapp.CheckInParams{
		BookingID: bookingID,
		Note:      req.Note,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusCreated, gin.H{"data": res})
}

type checkOutRequest struct {
	Note                 string `json:"note"`
	ServicePromotionCode string `json:"servicePromotionCode,omitempty"`
}

type previewPromotionRequest struct {
	Code string `json:"code"`
}

func (h *Handler) handleCheckOut(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid booking id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	var req checkOutRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := platformhttp.DecodeJSON(c, &req); err != nil && !errors.Is(err, io.EOF) {
			platformhttp.WriteError(c, err)
			return
		}
	}

	res, err := h.svc.CheckOut(c.Request.Context(), actor, stayopsapp.CheckOutParams{
		BookingID:            bookingID,
		Note:                 req.Note,
		ServicePromotionCode: req.ServicePromotionCode,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": res})
}

func (h *Handler) handleCheckOutByStay(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	stayID, err := uuid.Parse(c.Param("stayId"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid stay id", apperror.FieldError{
			Field:   "stayId",
			Message: "must be a valid UUID",
		}))
		return
	}
	var req checkOutRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := platformhttp.DecodeJSON(c, &req); err != nil && !errors.Is(err, io.EOF) {
			platformhttp.WriteError(c, err)
			return
		}
	}
	res, err := h.svc.CheckOutByStayID(c.Request.Context(), actor, stayID, req.Note, req.ServicePromotionCode)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": res})
}

func (h *Handler) handlePreviewCheckoutPromotion(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	stayID, err := uuid.Parse(c.Param("stayId"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid stay id", apperror.FieldError{
			Field:   "stayId",
			Message: "must be a valid UUID",
		}))
		return
	}
	var req previewPromotionRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	res, err := h.svc.PreviewCheckoutPromotion(c.Request.Context(), actor, stayID, req.Code)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": res})
}

type addStayServiceRequest struct {
	ServiceID  string          `json:"serviceId"`
	Quantity   json.RawMessage `json:"quantity"`
	ConsumedAt *string         `json:"consumedAt,omitempty"`
}

func (h *Handler) handleAddStayService(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	stayID, err := uuid.Parse(c.Param("stayId"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid stayId", apperror.FieldError{
			Field:   "stayId",
			Message: "must be a valid UUID",
		}))
		return
	}

	var req addStayServiceRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	serviceID, err := uuid.Parse(strings.TrimSpace(req.ServiceID))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid serviceId", apperror.FieldError{
			Field:   "serviceId",
			Message: "must be a valid UUID",
		}))
		return
	}

	qty, err := parseDecimalJSON(req.Quantity)
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid quantity", apperror.FieldError{
			Field:   "quantity",
			Message: "must be a valid positive decimal number",
		}))
		return
	}

	var consumedAt *time.Time
	if req.ConsumedAt != nil && strings.TrimSpace(*req.ConsumedAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ConsumedAt))
		if err != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid consumedAt", apperror.FieldError{
				Field:   "consumedAt",
				Message: "must be an RFC3339 timestamp",
			}))
			return
		}
		consumedAt = &parsed
	}

	item, err := h.svc.AddStayService(c.Request.Context(), actor, stayopsapp.AddStayServiceParams{
		StayID:     stayID,
		ServiceID:  serviceID,
		Quantity:   qty,
		ConsumedAt: consumedAt,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusCreated, gin.H{"data": item})
}

func (h *Handler) handleListStayServices(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	stayID, err := uuid.Parse(c.Param("stayId"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid stayId", apperror.FieldError{
			Field:   "stayId",
			Message: "must be a valid UUID",
		}))
		return
	}

	summary, err := h.svc.ListStayServices(c.Request.Context(), actor, stayID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": summary})
}

func parseDecimalJSON(raw json.RawMessage) (decimal.Decimal, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return decimal.Zero, errors.New("empty decimal")
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var unquoted string
		if err := json.Unmarshal(raw, &unquoted); err != nil {
			return decimal.Zero, err
		}
		s = strings.TrimSpace(unquoted)
	}
	return decimal.NewFromString(s)
}

type recordInvoicePaymentRequest struct {
	Method string          `json:"method"`
	Amount json.RawMessage `json:"amount"`
	Note   string          `json:"note"`
}

func (h *Handler) handleRecordInvoicePayment(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	invoiceID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid invoice id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	var req recordInvoicePaymentRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	amount, err := parseDecimalJSON(req.Amount)
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid amount", apperror.FieldError{
			Field:   "amount",
			Message: "must be a valid positive decimal number",
		}))
		return
	}

	res, err := h.svc.RecordInvoicePayment(c.Request.Context(), actor, stayopsapp.RecordInvoicePaymentParams{
		InvoiceID:      invoiceID,
		Method:         stayopsapp.InvoicePaymentMethod(strings.TrimSpace(req.Method)),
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
	platformhttp.WriteJSON(c, status, gin.H{"data": res})
}

func (h *Handler) handleListInvoices(c *gin.Context) {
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

	page, err := h.svc.ListInvoices(c.Request.Context(), actor, stayopsapp.ListInvoicesFilter{
		CustomerID: customerID,
		Status:     strings.TrimSpace(c.Query("status")),
		FromAt:     fromAt,
		ToAt:       toAt,
		Cursor:     cursor,
		Limit:      limit,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, page)
}

func (h *Handler) handleListMyInvoices(c *gin.Context) {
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

	page, err := h.svc.ListMyInvoices(c.Request.Context(), actor, stayopsapp.ListInvoicesFilter{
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
	platformhttp.WriteJSON(c, http.StatusOK, page)
}

func (h *Handler) handleGetInvoiceDetail(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	invoiceID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		platformhttp.WriteError(c, apperror.Validation("invalid invoice id", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		}))
		return
	}

	detail, err := h.svc.GetInvoiceDetail(c.Request.Context(), actor, invoiceID)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": detail})
}

func parseOptionalUUIDQuery(c *gin.Context, name string) (*uuid.UUID, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation("invalid "+name, apperror.FieldError{
			Field:   name,
			Message: "must be a valid UUID",
		})
	}
	return &id, nil
}

func parseOptionalTimeQuery(c *gin.Context, name string) (*time.Time, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return &ts, nil
	}
	if d, err := time.Parse("2006-01-02", raw); err == nil {
		if name == "to" {
			endOfDay := d.Add(24*time.Hour - time.Nanosecond)
			return &endOfDay, nil
		}
		return &d, nil
	}
	return nil, apperror.Validation("invalid "+name, apperror.FieldError{
		Field:   name,
		Message: "must be RFC3339 or YYYY-MM-DD",
	})
}
