package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// Handler serves promotion admin CRUD, ROOM promotion apply/remove, and confirm-free endpoints.
type Handler struct {
	svc        *promotionapp.Service
	authorizer rbacapp.Authorizer
}

// NewHandler constructs a promotion HTTP handler.
func NewHandler(svc *promotionapp.Service, authorizer rbacapp.Authorizer) *Handler {
	return &Handler{
		svc:        svc,
		authorizer: authorizer,
	}
}

// RegisterRoutes mounts promotion routes under /api/v1.
func (h *Handler) RegisterRoutes(api *gin.RouterGroup, authMiddleware gin.HandlerFunc) {
	secured := api.Group("")
	if authMiddleware != nil {
		secured.Use(authMiddleware)
	}

	// Admin CRUD
	secured.POST("/promotions", rbacapp.RequirePermission(h.authorizer, "promotion.manage"), h.handleCreate)
	secured.GET("/promotions", rbacapp.RequirePermission(h.authorizer, "promotion.manage"), h.handleList)
	secured.GET("/promotions/:id", rbacapp.RequirePermission(h.authorizer, "promotion.manage"), h.handleGet)
	secured.PUT("/promotions/:id", rbacapp.RequirePermission(h.authorizer, "promotion.manage"), h.handleUpdate)
	secured.POST("/promotions/:id/disable", rbacapp.RequirePermission(h.authorizer, "promotion.manage"), h.handleDisable)

	// Customer / staff ROOM promotion apply, inspect, remove, and 0-VND confirm-free
	secured.POST("/bookings/:id/promotion", h.handleApplyBookingPromotion)
	secured.DELETE("/bookings/:id/promotion", h.handleRemoveBookingPromotion)
	secured.GET("/bookings/:id/promotion", h.handleGetBookingPromotion)
	secured.POST("/bookings/:id/confirm-free", h.handleConfirmFreeBooking)

	secured.POST("/booking-groups/:id/promotion", h.handleApplyGroupPromotion)
	secured.DELETE("/booking-groups/:id/promotion", h.handleRemoveGroupPromotion)
	secured.GET("/booking-groups/:id/promotion", h.handleGetGroupPromotion)
	secured.POST("/booking-groups/:id/confirm-free", h.handleConfirmFreeGroup)
}

type createPromotionRequest struct {
	Code               string                        `json:"code"`
	Scope              promotionapp.Scope            `json:"scope"`
	Description        string                        `json:"description"`
	DiscountType       promotionapp.DiscountType     `json:"discountType"`
	DiscountParams     json.RawMessage               `json:"discountParams"`
	Constraints        []promotionapp.ConstraintSpec `json:"constraints"`
	ValidFrom          time.Time                     `json:"validFrom"`
	ValidUntil         time.Time                     `json:"validUntil"`
	MaxUses            *int                          `json:"maxUses,omitempty"`
	MaxUsesPerCustomer *int                          `json:"maxUsesPerCustomer,omitempty"`
}

type updatePromotionRequest struct {
	Description        string                        `json:"description"`
	DiscountParams     json.RawMessage               `json:"discountParams"`
	Constraints        []promotionapp.ConstraintSpec `json:"constraints"`
	ValidFrom          time.Time                     `json:"validFrom"`
	ValidUntil         time.Time                     `json:"validUntil"`
	MaxUses            *int                          `json:"maxUses,omitempty"`
	MaxUsesPerCustomer *int                          `json:"maxUsesPerCustomer,omitempty"`
	Version            int                           `json:"version,omitempty"`
}

type applyPromotionRequest struct {
	Code string `json:"code"`
}

func (h *Handler) handleCreate(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	var req createPromotionRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	created, err := h.svc.CreatePromotion(c.Request.Context(), actor, promotionapp.CreatePromotionParams{
		Code:               req.Code,
		Scope:              req.Scope,
		Description:        req.Description,
		DiscountType:       req.DiscountType,
		DiscountParams:     req.DiscountParams,
		Constraints:        req.Constraints,
		ValidFrom:          req.ValidFrom,
		ValidUntil:         req.ValidUntil,
		MaxUses:            req.MaxUses,
		MaxUsesPerCustomer: req.MaxUsesPerCustomer,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusCreated, gin.H{"data": created})
}

func (h *Handler) handleList(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))
	items, err := h.svc.ListPromotions(c.Request.Context(), actor, c.Query("scope"), c.Query("status"), limit, offset)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": items})
}

func (h *Handler) handleGet(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	promo, err := h.svc.GetPromotion(c.Request.Context(), actor, id)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": promo})
}

func (h *Handler) handleUpdate(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	var req updatePromotionRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	updated, err := h.svc.UpdatePromotion(c.Request.Context(), actor, promotionapp.UpdatePromotionParams{
		ID:                 id,
		Description:        req.Description,
		DiscountParams:     req.DiscountParams,
		Constraints:        req.Constraints,
		ValidFrom:          req.ValidFrom,
		ValidUntil:         req.ValidUntil,
		MaxUses:            req.MaxUses,
		MaxUsesPerCustomer: req.MaxUsesPerCustomer,
		ExpectedVersion:    req.Version,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": updated})
}

func (h *Handler) handleDisable(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	disabled, err := h.svc.DisablePromotion(c.Request.Context(), actor, id)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": disabled})
}

func (h *Handler) handleApplyBookingPromotion(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	var req applyPromotionRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	res, err := h.svc.ApplyRoomPromotion(c.Request.Context(), actor, promotionapp.ApplyRoomPromotionParams{
		BookingID: &id,
		Code:      req.Code,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": res})
}

func (h *Handler) handleRemoveBookingPromotion(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	if err := h.svc.RemoveRoomPromotion(c.Request.Context(), actor, &id, nil); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": gin.H{"removed": true}})
}

func (h *Handler) handleGetBookingPromotion(c *gin.Context) {
	if _, ok := auth.PrincipalFromContext(c.Request.Context()); !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	app, err := h.svc.GetAppliedRoomPromotion(c.Request.Context(), &id, nil)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": app})
}

func (h *Handler) handleConfirmFreeBooking(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	confirmed, err := h.svc.ConfirmFreeBooking(c.Request.Context(), actor, &id, nil)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": confirmed})
}

func (h *Handler) handleApplyGroupPromotion(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	var req applyPromotionRequest
	if err := platformhttp.DecodeJSON(c, &req); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	res, err := h.svc.ApplyRoomPromotion(c.Request.Context(), actor, promotionapp.ApplyRoomPromotionParams{
		BookingGroupID: &id,
		Code:           req.Code,
	})
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": res})
}

func (h *Handler) handleRemoveGroupPromotion(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	if err := h.svc.RemoveRoomPromotion(c.Request.Context(), actor, nil, &id); err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": gin.H{"removed": true}})
}

func (h *Handler) handleGetGroupPromotion(c *gin.Context) {
	if _, ok := auth.PrincipalFromContext(c.Request.Context()); !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	app, err := h.svc.GetAppliedRoomPromotion(c.Request.Context(), nil, &id)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": app})
}

func (h *Handler) handleConfirmFreeGroup(c *gin.Context) {
	actor, ok := auth.PrincipalFromContext(c.Request.Context())
	if !ok {
		platformhttp.WriteError(c, apperror.Unauthenticated("authentication required"))
		return
	}
	id, err := parseUUIDParam(c, "id")
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	confirmed, err := h.svc.ConfirmFreeBooking(c.Request.Context(), actor, nil, &id)
	if err != nil {
		platformhttp.WriteError(c, err)
		return
	}
	platformhttp.WriteJSON(c, http.StatusOK, gin.H{"data": confirmed})
}

func parseUUIDParam(c *gin.Context, key string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param(key))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperror.Validation("invalid id parameter", apperror.FieldError{
			Field:   key,
			Message: "must be a valid UUID",
		})
	}
	return id, nil
}
