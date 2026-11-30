package http

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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
