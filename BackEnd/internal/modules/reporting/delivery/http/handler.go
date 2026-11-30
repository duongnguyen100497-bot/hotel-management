package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// Handler exposes HTTP endpoints for the reporting module.
type Handler struct {
	svc   *application.Service
	authz rbacapp.Authorizer
}

// NewHandler constructs a reporting HTTP handler.
func NewHandler(svc *application.Service, authz rbacapp.Authorizer) *Handler {
	return &Handler{svc: svc, authz: authz}
}

// RegisterRoutes mounts reporting routes under /api/v1.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	reports := api.Group("/reports", authMiddleware)
	reports.GET("/occupancy", rbacapp.RequirePermission(h.authz, "report.read"), h.handleGetOccupancyReport)
}

func (h *Handler) handleGetOccupancyReport(c *gin.Context) {
	principal, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	report, err := h.svc.GetOccupancyReport(c.Request.Context(), principal, application.OccupancyReportParams{
		Period: c.Query("period"),
		From:   c.Query("from"),
		To:     c.Query("to"),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, report)
}
