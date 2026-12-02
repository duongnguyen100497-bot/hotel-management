package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	bookingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/booking/application"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	promotionapp "github.com/trandinh0506/hotel-management/backend/internal/modules/promotion/application"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/stayops/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// CheckOutParams defines inputs for POST /api/v1/bookings/{id}/check-out (or /stays/{stayId}/checkout).
type CheckOutParams struct {
	BookingID            uuid.UUID
	Note                 string
	ServicePromotionCode string
}

// CheckoutPromotionLinePreview shows the per-service-line breakdown after applying a SERVICE promotion.
type CheckoutPromotionLinePreview struct {
	ServiceConsumptionID uuid.UUID       `json:"serviceConsumptionId"`
	ServiceName          string          `json:"serviceName"`
	OriginalSubtotal     decimal.Decimal `json:"originalSubtotal"`
	DiscountAmount       decimal.Decimal `json:"discountAmount"`
	SubtotalAfter        decimal.Decimal `json:"subtotalAfter"`
	VatAfter             decimal.Decimal `json:"vatAfter"`
	LineTotalAfter       decimal.Decimal `json:"lineTotalAfter"`
}

// CheckoutPromotionPreviewResult is returned by POST /api/v1/stays/{stayId}/checkout/preview-promotion.
type CheckoutPromotionPreviewResult struct {
	Code                    string                         `json:"code"`
	OriginalServiceSubtotal decimal.Decimal                `json:"originalServiceSubtotal"`
	ServiceDiscountAmount   decimal.Decimal                `json:"serviceDiscountAmount"`
	ServiceSubtotalAfter    decimal.Decimal                `json:"serviceSubtotalAfter"`
	ServiceVatAfter         decimal.Decimal                `json:"serviceVatAfter"`
	ServiceTotalAfter       decimal.Decimal                `json:"serviceTotalAfter"`
	Lines                   []CheckoutPromotionLinePreview `json:"lines"`
}

// PreviewCheckoutPromotion evaluates a SERVICE promotion code for a stay's service charges without persisting anything.
func (s *Service) PreviewCheckoutPromotion(ctx context.Context, actor auth.Principal, stayID uuid.UUID, code string) (CheckoutPromotionPreviewResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return CheckoutPromotionPreviewResult{}, apperror.Forbidden("only staff with stay.check_out permission can preview checkout promotions")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "stay.check_out"); err != nil {
			return CheckoutPromotionPreviewResult{}, err
		}
	}
	if s.promotions == nil {
		return CheckoutPromotionPreviewResult{}, apperror.ServiceUnavailable("promotion service is not configured")
	}
	stay, err := s.repo.GetStayByID(ctx, stayID)
	if err != nil {
		return CheckoutPromotionPreviewResult{}, err
	}
	b, err := s.bookings.GetBookingByID(ctx, stay.BookingID)
	if err != nil {
		return CheckoutPromotionPreviewResult{}, err
	}
	consumptions, err := s.repo.ListStayServiceConsumptionsByStayID(ctx, stay.ID)
	if err != nil {
		return CheckoutPromotionPreviewResult{}, err
	}
	inputs := make([]promotionapp.ServiceLineInput, len(consumptions))
	for i, c := range consumptions {
		inputs[i] = promotionapp.ServiceLineInput{
			ServiceConsumptionID: c.ID,
			ServiceName:          c.ServiceNameSnapshot,
			Subtotal:             c.SubtotalAmount,
			VatRate:              c.VatRateSnapshot,
		}
	}
	preview, err := s.promotions.PreviewServicePromotion(ctx, code, b.CustomerID, inputs)
	if err != nil {
		return CheckoutPromotionPreviewResult{}, err
	}

	currency := strings.TrimSpace(b.Currency)
	if currency == "" {
		currency = "VND"
	}
	linePreviews := make([]CheckoutPromotionLinePreview, len(consumptions))
	subAfter := decimal.Zero
	vatAfter := decimal.Zero
	totAfter := decimal.Zero
	for i, c := range consumptions {
		disc := preview.LineDiscounts[i]
		afterSub := c.SubtotalAmount.Sub(disc)
		if afterSub.IsNegative() {
			afterSub = decimal.Zero
		}
		snap, err := s.pricing.CalculateWithRate(afterSub, &pricingapp.VATRate{
			ID:   c.VatRateID,
			Rate: c.VatRateSnapshot,
		}, currency)
		if err != nil {
			return CheckoutPromotionPreviewResult{}, err
		}
		linePreviews[i] = CheckoutPromotionLinePreview{
			ServiceConsumptionID: c.ID,
			ServiceName:          c.ServiceNameSnapshot,
			OriginalSubtotal:     c.SubtotalAmount,
			DiscountAmount:       disc,
			SubtotalAfter:        snap.Subtotal,
			VatAfter:             snap.VatAmount,
			LineTotalAfter:       snap.TotalAmount,
		}
		subAfter = subAfter.Add(snap.Subtotal)
		vatAfter = vatAfter.Add(snap.VatAmount)
		totAfter = totAfter.Add(snap.TotalAmount)
	}

	return CheckoutPromotionPreviewResult{
		Code:                    preview.Promotion.Code,
		OriginalServiceSubtotal: preview.OriginalSubtotal,
		ServiceDiscountAmount:   preview.TotalDiscount,
		ServiceSubtotalAfter:    subAfter,
		ServiceVatAfter:         vatAfter,
		ServiceTotalAfter:       totAfter,
		Lines:                   linePreviews,
	}, nil
}

// CheckOutByStayID resolves stayID -> bookingID and executes CheckOut.
func (s *Service) CheckOutByStayID(ctx context.Context, actor auth.Principal, stayID uuid.UUID, note, servicePromotionCode string) (CheckOutResult, error) {
	stay, err := s.repo.GetStayByID(ctx, stayID)
	if err != nil {
		return CheckOutResult{}, err
	}
	return s.CheckOut(ctx, actor, CheckOutParams{
		BookingID:            stay.BookingID,
		Note:                 note,
		ServicePromotionCode: servicePromotionCode,
	})
}

// CheckOutResult bundles the closed stay, updated booking, cleaning room, and immutable invoice + lines.
type CheckOutResult struct {
	Stay    domain.Stay          `json:"stay"`
	Booking bookingapp.Booking   `json:"booking"`
	Room    propertyapp.Room     `json:"room"`
	Invoice domain.Invoice       `json:"invoice"`
	Lines   []domain.InvoiceLine `json:"lines"`
}

// CheckOut executes an atomic check-out within a single PostgreSQL transaction:
//  1. Locks booking (FOR UPDATE), verifies status == checked_in, transitions -> checked_out & recomputes group status.
//  2. Locks stay (FOR UPDATE), verifies checked_out_at IS NULL, records checked_out_at & checked_out_by.
//  3. Builds immutable invoice lines from booking room snapshot + stay_service_consumptions.
//  4. Queries net pre-paid amount (payment_allocations - refunds) from wallet module.
//  5. Issues invoice as `paid` if remaining_due == 0, else `issued`.
//  6. Transitions room -> cleaning (with room_state_history & audit).
//  7. Records stayops.checked_out audit event and enqueues stay.checked_out email outbox event.
//
// If any step fails, the entire transaction rolls back cleanly with zero orphaned invoices or state changes.
func (s *Service) CheckOut(ctx context.Context, actor auth.Principal, params CheckOutParams) (CheckOutResult, error) {
	if actor.Kind != "staff" && actor.Kind != "admin" {
		return CheckOutResult{}, apperror.Forbidden("only staff with stay.check_out permission can check out guests")
	}
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "stay.check_out"); err != nil {
			return CheckOutResult{}, err
		}
	}
	if params.BookingID == uuid.Nil {
		return CheckOutResult{}, apperror.Validation("invalid booking id", apperror.FieldError{
			Field:   "bookingId",
			Message: "bookingId is required",
		})
	}

	note := strings.TrimSpace(params.Note)
	reason := "guest_checked_out"
	if note != "" {
		reason = note
	}
	actorID := actor.UserID
	now := s.clk.Now()
	var result CheckOutResult

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// 1. Lock booking (FOR UPDATE), verify status == checked_in, transition -> checked_out & recompute group.
		updatedBooking, err := s.bookings.MarkCheckedOut(txCtx, params.BookingID, &actorID, reason)
		if err != nil {
			return err
		}

		// 2. Lock stay (FOR UPDATE) and ensure it has not already checked out.
		stay, err := s.repo.GetStayByBookingIDForUpdate(txCtx, updatedBooking.ID)
		if err != nil {
			return err
		}
		if stay.CheckedOutAt != nil {
			return apperror.Conflict("stay has already been checked out")
		}
		closedStay, err := s.repo.MarkStayCheckedOut(txCtx, stay.ID, now, actorID)
		if err != nil {
			return err
		}

		// 3. Gather room snapshot line + all ancillary service consumption snapshots.
		consumptions, err := s.repo.ListStayServiceConsumptionsByStayID(txCtx, closedStay.ID)
		if err != nil {
			return err
		}

		invoiceID := s.ids.NewUUID()
		nights := updatedBooking.Nights
		if nights < 1 {
			nights = 1
		}

		currency := strings.TrimSpace(updatedBooking.Currency)
		if currency == "" {
			currency = "VND"
		}

		linesToInsert := make([]domain.InvoiceLine, 0, 1+len(consumptions))
		roomLine := domain.InvoiceLine{
			ID:             s.ids.NewUUID(),
			InvoiceID:      invoiceID,
			LineNo:         1,
			LineType:       domain.InvoiceLineTypeRoomCharge,
			Description:    fmt.Sprintf("Room charge (%s to %s, %d night(s)) - %s", updatedBooking.CheckIn, updatedBooking.CheckOut, nights, updatedBooking.ReferenceCode),
			Quantity:       decimal.NewFromInt(int64(nights)),
			UnitPrice:      updatedBooking.NightlyRateSnapshot,
			VatRate:        updatedBooking.VatRateSnapshot,
			SubtotalAmount: updatedBooking.SubtotalAmount,
			DiscountAmount: updatedBooking.DiscountAmount,
			VatAmount:      updatedBooking.VatAmount,
			LineTotal:      updatedBooking.TotalAmount,
		}
		linesToInsert = append(linesToInsert, roomLine)

		// Optional SERVICE promotion code evaluated across all service_charge lines.
		promoCode := strings.TrimSpace(params.ServicePromotionCode)
		var (
			svcInputs        []promotionapp.ServiceLineInput
			svcLineDiscounts []decimal.Decimal
			svcTotalDiscount = decimal.Zero
		)
		if promoCode != "" {
			if s.promotions == nil {
				return apperror.ServiceUnavailable("promotion service is not configured")
			}
			svcInputs = make([]promotionapp.ServiceLineInput, len(consumptions))
			for idx, c := range consumptions {
				svcInputs[idx] = promotionapp.ServiceLineInput{
					ServiceConsumptionID: c.ID,
					ServiceName:          c.ServiceNameSnapshot,
					Subtotal:             c.SubtotalAmount,
					VatRate:              c.VatRateSnapshot,
				}
			}
			preview, err := s.promotions.PreviewServicePromotion(txCtx, promoCode, updatedBooking.CustomerID, svcInputs)
			if err != nil {
				return err
			}
			svcLineDiscounts = preview.LineDiscounts
			svcTotalDiscount = preview.TotalDiscount
		}

		subtotal := roomLine.SubtotalAmount
		vat := roomLine.VatAmount
		total := roomLine.LineTotal

		for idx, c := range consumptions {
			cid := c.ID
			lineDisc := decimal.Zero
			lineSub := c.SubtotalAmount
			lineVat := c.VatAmount
			lineTotal := c.TotalAmount
			if idx < len(svcLineDiscounts) && svcLineDiscounts[idx].GreaterThan(decimal.Zero) {
				lineDisc = svcLineDiscounts[idx]
				afterSub := c.SubtotalAmount.Sub(lineDisc)
				if afterSub.IsNegative() {
					afterSub = decimal.Zero
				}
				snap, err := s.pricing.CalculateWithRate(afterSub, &pricingapp.VATRate{
					ID:   c.VatRateID,
					Rate: c.VatRateSnapshot,
				}, currency)
				if err != nil {
					return err
				}
				lineSub = snap.Subtotal
				lineVat = snap.VatAmount
				lineTotal = snap.TotalAmount
			}

			svcLine := domain.InvoiceLine{
				ID:                   s.ids.NewUUID(),
				InvoiceID:            invoiceID,
				LineNo:               idx + 2,
				LineType:             domain.InvoiceLineTypeServiceCharge,
				Description:          c.ServiceNameSnapshot,
				Quantity:             c.Quantity,
				UnitPrice:            c.UnitPriceSnapshot,
				VatRate:              c.VatRateSnapshot,
				SubtotalAmount:       lineSub,
				DiscountAmount:       lineDisc,
				VatAmount:            lineVat,
				LineTotal:            lineTotal,
				ServiceConsumptionID: &cid,
			}
			linesToInsert = append(linesToInsert, svcLine)
			subtotal = subtotal.Add(svcLine.SubtotalAmount)
			vat = vat.Add(svcLine.VatAmount)
			total = total.Add(svcLine.LineTotal)
		}

		// 4. Query net pre-paid online amount from wallet module (payment_allocations - refunds).
		alreadyPaid := decimal.Zero
		if s.wallet != nil {
			settled, err := s.wallet.GetNetSettledByBooking(txCtx, updatedBooking.ID)
			if err != nil {
				return err
			}
			alreadyPaid = settled
		}

		remainingDue := total.Sub(alreadyPaid)
		if remainingDue.IsNegative() {
			remainingDue = decimal.Zero
		}

		invStatus := domain.InvoiceStatusIssued
		var paidAt *time.Time
		if remainingDue.IsZero() {
			invStatus = domain.InvoiceStatusPaid
			t := now
			paidAt = &t
		}

		totalInvoiceDiscount := updatedBooking.DiscountAmount.Add(svcTotalDiscount)

		// 5. Persist immutable invoice + invoice lines.
		createdInvoice, err := s.repo.InsertInvoice(txCtx, domain.Invoice{
			ID:                 invoiceID,
			ReferenceCode:      domain.GenerateReferenceCode("INV", now),
			BookingID:          updatedBooking.ID,
			StayID:             closedStay.ID,
			CustomerID:         updatedBooking.CustomerID,
			Currency:           currency,
			SubtotalAmount:     subtotal,
			DiscountAmount:     totalInvoiceDiscount,
			VatAmount:          vat,
			TotalAmount:        total,
			AlreadyPaidAmount:  alreadyPaid,
			RemainingDueAmount: remainingDue,
			Status:             invStatus,
			IssuedAt:           now,
			PaidAt:             paidAt,
			CreatedAt:          now,
			UpdatedAt:          now,
			Version:            1,
		})
		if err != nil {
			return err
		}

		persistedLines := make([]domain.InvoiceLine, 0, len(linesToInsert))
		for _, ln := range linesToInsert {
			saved, err := s.repo.InsertInvoiceLine(txCtx, ln)
			if err != nil {
				return err
			}
			persistedLines = append(persistedLines, saved)
		}

		// Persist SERVICE promotion application linked to the newly created invoice (1 SERVICE code per invoice).
		if promoCode != "" && s.promotions != nil {
			if _, _, err := s.promotions.ConsumeServicePromotionLocked(txCtx, promoCode, updatedBooking.CustomerID, createdInvoice.ID, svcInputs, now); err != nil {
				return err
			}
		}

		// 6. Transition physical room -> cleaning (atomic: failure rolls back entire check-out).
		cleanedRoom, err := s.roomStates.MarkCleaning(txCtx, closedStay.RoomID, &actorID, reason)
		if err != nil {
			return err
		}

		// 7. Record audit event and enqueue stay.checked_out email outbox event.
		if s.audit != nil {
			invID := createdInvoice.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actorID,
				Action:        "stayops.checked_out",
				ResourceType:  "invoice",
				ResourceID:    &invID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        reason,
				AfterData: map[string]any{
					"stay_id":        closedStay.ID.String(),
					"booking_id":     updatedBooking.ID.String(),
					"room_id":        cleanedRoom.ID.String(),
					"invoice_id":     createdInvoice.ID.String(),
					"reference_code": createdInvoice.ReferenceCode,
					"total_amount":   createdInvoice.TotalAmount.String(),
					"already_paid":   createdInvoice.AlreadyPaidAmount.String(),
					"remaining_due":  createdInvoice.RemainingDueAmount.String(),
					"invoice_status": string(createdInvoice.Status),
				},
			}); err != nil {
				return err
			}
		}

		if s.outbox != nil {
			email := ""
			displayName := ""
			if s.customers != nil {
				if cust, err := s.customers.GetCustomerByID(txCtx, updatedBooking.CustomerID); err == nil {
					email = cust.Email
					displayName = cust.FullName
				}
			}
			payloadBytes, _ := json.Marshal(map[string]any{
				"email":              email,
				"displayName":        displayName,
				"subject":            fmt.Sprintf("Hóa đơn lưu trú %s — Hotel Management", createdInvoice.ReferenceCode),
				"summary":            fmt.Sprintf("Cảm ơn quý khách đã lưu trú. Hóa đơn %s: tổng %s %s, đã thanh toán %s %s, còn phải thanh toán %s %s (Trạng thái: %s).", createdInvoice.ReferenceCode, createdInvoice.TotalAmount.String(), createdInvoice.Currency, createdInvoice.AlreadyPaidAmount.String(), createdInvoice.Currency, createdInvoice.RemainingDueAmount.String(), createdInvoice.Currency, string(createdInvoice.Status)),
				"invoiceId":          createdInvoice.ID.String(),
				"referenceCode":      createdInvoice.ReferenceCode,
				"bookingId":          updatedBooking.ID.String(),
				"stayId":             closedStay.ID.String(),
				"totalAmount":        createdInvoice.TotalAmount.String(),
				"remainingDueAmount": createdInvoice.RemainingDueAmount.String(),
				"status":             string(createdInvoice.Status),
			})
			if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
				AggregateType: "stay",
				AggregateID:   closedStay.ID,
				EventType:     EventStayCheckedOut,
				Payload:       payloadBytes,
			}); err != nil {
				return err
			}
		}

		result = CheckOutResult{
			Stay:    closedStay,
			Booking: updatedBooking,
			Room:    cleanedRoom,
			Invoice: createdInvoice,
			Lines:   persistedLines,
		}
		return nil
	})
	return result, err
}
