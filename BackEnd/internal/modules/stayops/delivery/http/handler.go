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
	secured.POST("/stays/:stayId/services", rbacapp.RequirePermission(h.authorizer, "stay.service.manage"), h.handleAddStayService)
	secured.GET("/stays/:stayId/services", h.handleListStayServices)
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
	Note string `json:"note"`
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
		BookingID: bookingID,
		Note:      req.Note,
	})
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
