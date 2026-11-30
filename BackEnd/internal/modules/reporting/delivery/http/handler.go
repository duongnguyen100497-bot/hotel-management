package http

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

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
	reports.GET("/revenue", rbacapp.RequirePermission(h.authz, "report.read"), h.handleGetRevenueReport)
	reports.GET("/returning-customers", rbacapp.RequirePermission(h.authz, "report.read"), h.handleGetReturningCustomersReport)
	reports.POST("/exports", rbacapp.RequirePermission(h.authz, "report.export"), h.handleExportReport)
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

func (h *Handler) handleGetRevenueReport(c *gin.Context) {
	principal, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	report, err := h.svc.GetRevenueReport(c.Request.Context(), principal, application.RevenueReportParams{
		From:    c.Query("from"),
		To:      c.Query("to"),
		GroupBy: c.Query("groupBy"),
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, report)
}

type exportReportRequest struct {
	ReportType string `json:"reportType"`
	From       string `json:"from"`
	To         string `json:"to"`
	GroupBy    string `json:"groupBy"`
	Period     string `json:"period"`
}

func (h *Handler) handleExportReport(c *gin.Context) {
	principal, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	var req exportReportRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	res, err := h.svc.ExportReportCSV(c.Request.Context(), principal, application.ExportReportParams{
		ReportType: req.ReportType,
		From:       req.From,
		To:         req.To,
		GroupBy:    req.GroupBy,
		Period:     req.Period,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, res.Filename))
	c.Data(http.StatusOK, res.ContentType, res.Data)
}

func (h *Handler) handleGetReturningCustomersReport(c *gin.Context) {
	principal, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}

	year, err := parseOptionalIntQuery(c, "year")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	month, err := parseOptionalIntQuery(c, "month")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	quarter, err := parseOptionalIntQuery(c, "quarter")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	report, err := h.svc.GetReturningCustomersReport(c.Request.Context(), principal, application.ReturningCustomersParams{
		Period:     c.Query("period"),
		AnchorDate: c.Query("anchorDate"),
		Year:       year,
		Month:      month,
		Quarter:    quarter,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, report)
}

func parseOptionalIntQuery(c *gin.Context, name string) (*int, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return nil, apperror.Validation("invalid query parameter", apperror.FieldError{
			Field:   name,
			Message: "must be an integer",
		})
	}
	return &v, nil
}
