package application

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

// ServiceLineInput represents a single service_charge line eligible for a SERVICE promotion.
type ServiceLineInput struct {
	ServiceConsumptionID uuid.UUID
	ServiceName          string
	Subtotal             decimal.Decimal
	VatRate              decimal.Decimal
}

// ServicePromotionPreview holds the evaluated discount and proportional per-line breakdown.
type ServicePromotionPreview struct {
	Promotion        domain.PromotionCode `json:"promotion"`
	OriginalSubtotal decimal.Decimal      `json:"originalSubtotal"`
	TotalDiscount    decimal.Decimal      `json:"totalDiscount"`
	SubtotalAfter    decimal.Decimal      `json:"subtotalAfter"`
	LineDiscounts    []decimal.Decimal    `json:"lineDiscounts"`
}

// PreviewServicePromotion evaluates a SERVICE promotion code against a stay's service charges
// without persisting any application (used by POST /api/v1/stays/{id}/checkout/preview-promotion).
func (s *Service) PreviewServicePromotion(
	ctx context.Context,
	rawCode string,
	customerID uuid.UUID,
	lines []ServiceLineInput,
) (ServicePromotionPreview, error) {
	return s.evaluateServicePromotion(ctx, rawCode, customerID, lines, s.clk.Now())
}

// ConsumeServicePromotionLocked evaluates a SERVICE promotion and inserts a consumed promotion_applications
// record linked to invoiceID inside the checkout transaction.
// SERVICE promotions have unlimited uses and do NOT check payment source or decrement used_count.
func (s *Service) ConsumeServicePromotionLocked(
	ctx context.Context,
	rawCode string,
	customerID uuid.UUID,
	invoiceID uuid.UUID,
	lines []ServiceLineInput,
	now time.Time,
) (ServicePromotionPreview, domain.PromotionApplication, error) {
	preview, err := s.evaluateServicePromotion(ctx, rawCode, customerID, lines, now)
	if err != nil {
		return ServicePromotionPreview{}, domain.PromotionApplication{}, err
	}

	consumedAt := now
	app, err := s.repo.InsertPromotionApplication(ctx, domain.PromotionApplication{
		ID:               s.ids.NewUUID(),
		PromotionID:      preview.Promotion.ID,
		CustomerID:       customerID,
		Scope:            domain.ScopeService,
		InvoiceID:        &invoiceID,
		Status:           domain.ApplicationStatusConsumed,
		OriginalSubtotal: preview.OriginalSubtotal,
		DiscountAmount:   preview.TotalDiscount,
		RuleSnapshot:     domain.BuildRuleSnapshot(preview.Promotion),
		ConsumedAt:       &consumedAt,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	if err != nil {
		return ServicePromotionPreview{}, domain.PromotionApplication{}, err
	}
	return preview, app, nil
}

func (s *Service) evaluateServicePromotion(
	ctx context.Context,
	rawCode string,
	customerID uuid.UUID,
	lines []ServiceLineInput,
	now time.Time,
) (ServicePromotionPreview, error) {
	normCode := domain.NormalizeCode(rawCode)
	if normCode == "" {
		return ServicePromotionPreview{}, apperror.Validation("promotion code is required", apperror.FieldError{
			Field:   "code",
			Message: "code is required",
		})
	}
	if len(lines) == 0 {
		return ServicePromotionPreview{}, apperror.PromotionInvalidForContext("no service charges found on this stay")
	}

	promo, err := s.repo.GetPromotionCodeByCode(ctx, normCode)
	if err != nil {
		return ServicePromotionPreview{}, err
	}

	bases := make([]decimal.Decimal, len(lines))
	totalBase := decimal.Zero
	for i, l := range lines {
		bases[i] = l.Subtotal
		totalBase = totalBase.Add(l.Subtotal)
	}

	ec := domain.EvalContext{
		Scope:      domain.ScopeService,
		Now:        now,
		CustomerID: customerID,
		BaseAmount: totalBase,
	}
	quote, err := s.evaluator.Quote(promo, ec)
	if err != nil {
		return ServicePromotionPreview{}, err
	}
	if len(quote.Violations) > 0 {
		return ServicePromotionPreview{}, violationsToError(quote.Violations)
	}

	lineDiscounts := domain.AllocateDiscountProportionally(quote.Discount, bases)
	return ServicePromotionPreview{
		Promotion:        promo,
		OriginalSubtotal: totalBase,
		TotalDiscount:    quote.Discount,
		SubtotalAfter:    quote.BaseAfter,
		LineDiscounts:    lineDiscounts,
	}, nil
}
