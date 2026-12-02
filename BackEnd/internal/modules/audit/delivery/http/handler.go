package http

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// Handler exposes HTTP query endpoints for append-only audit logs.
type Handler struct {
	svc   *application.Service
	authz rbacapp.Authorizer
}

// NewHandler constructs an audit HTTP handler.
func NewHandler(svc *application.Service, authz rbacapp.Authorizer) *Handler {
	return &Handler{svc: svc, authz: authz}
}

// RegisterRoutes mounts audit routes under /api/v1.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	api.GET("/audit-events", authMiddleware, rbacapp.RequirePermission(h.authz, "audit.read"), h.handleListAuditEvents)
}

func (h *Handler) handleListAuditEvents(c *gin.Context) {
	limit, cursor, err := platformhttp.ParseCursorParams(c, 20, 100)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}

	q := application.AuditEventQuery{
		Action:       strings.TrimSpace(c.Query("action")),
		ResourceType: strings.TrimSpace(c.Query("resourceType")),
		Cursor:       cursor,
		Limit:        limit,
	}

	if raw := strings.TrimSpace(c.Query("actorUserId")); raw != "" {
		uid, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid actorUserId", apperror.FieldError{
				Field:   "actorUserId",
				Message: "must be a valid UUID",
			}))
			return
		}
		q.ActorUserID = &uid
	}

	if raw := strings.TrimSpace(c.Query("resourceId")); raw != "" {
		rid, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid resourceId", apperror.FieldError{
				Field:   "resourceId",
				Message: "must be a valid UUID",
			}))
			return
		}
		q.ResourceID = &rid
	}

	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		t, parseErr := parseFlexibleTimestamp(raw, false)
		if parseErr != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid from timestamp", apperror.FieldError{
				Field:   "from",
				Message: "must be RFC3339 or YYYY-MM-DD",
			}))
			return
		}
		q.From = &t
	}

	if raw := strings.TrimSpace(c.Query("to")); raw != "" {
		t, parseErr := parseFlexibleTimestamp(raw, true)
		if parseErr != nil {
			platformhttp.WriteError(c, apperror.Validation("invalid to timestamp", apperror.FieldError{
				Field:   "to",
				Message: "must be RFC3339 or YYYY-MM-DD",
			}))
			return
		}
		q.To = &t
	}

	page, err := h.svc.ListAuditEvents(c.Request.Context(), q)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, page)
}

func parseFlexibleTimestamp(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 999999999, time.UTC), nil
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), nil
}
