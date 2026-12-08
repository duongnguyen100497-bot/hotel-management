package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/booking/domain"
	pricingapp "github.com/trandinh0506/hotel-management/backend/internal/modules/pricing/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// BookingDiscountUpdate specifies the discounted pricing for a single pending booking.
type BookingDiscountUpdate struct {
	BookingID   uuid.UUID
	Discount    decimal.Decimal
	NewSubtotal decimal.Decimal
	NewVat      decimal.Decimal
}

// ApplyBookingDiscounts atomically updates pending bookings with discounted subtotal/vat/total
// (preserving original_subtotal_amount). Must be called inside a transaction if grouped with promotion writes.
func (s *Service) ApplyBookingDiscounts(ctx context.Context, updates []BookingDiscountUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	sorted := make([]BookingDiscountUpdate, len(updates))
	copy(sorted, updates)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].BookingID.String() < sorted[j].BookingID.String()
	})

	now := s.clk.Now()
	return s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		for _, u := range sorted {
			ok, err := s.repo.ApplyBookingPromotionPricing(txCtx, u.BookingID, u.Discount, u.NewSubtotal, u.NewVat, now)
			if err != nil {
				return err
			}
			if !ok {
				return apperror.Conflict("booking is not eligible for promotion pricing update")
			}
		}
		return nil
	})
}

// RestoreBookingPricing reverts discounted pending bookings back to their original pre-discount pricing.
func (s *Service) RestoreBookingPricing(ctx context.Context, bookingIDs []uuid.UUID) error {
	if len(bookingIDs) == 0 {
		return nil
	}
	sorted := dedupeAndSortUUIDs(bookingIDs)
	now := s.clk.Now()
	return s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		for _, bid := range sorted {
			b, err := s.repo.GetBookingByIDForUpdate(txCtx, bid)
			if err != nil {
				return err
			}
			if b.OriginalSubtotalAmount == nil {
				continue
			}
			origSub := *b.OriginalSubtotalAmount
			snap, err := s.pricing.CalculateWithRate(origSub, &pricingapp.VATRate{
				ID:   b.VatRateID,
				Rate: b.VatRateSnapshot,
			}, b.Currency)
			if err != nil {
				return err
			}
			if _, err := s.repo.RestoreBookingPromotionPricing(txCtx, bid, snap.Subtotal, snap.VatAmount, snap.TotalAmount, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// CancelPendingBookingsForSystem cancels pending bookings due to a system event (such as
// PROMOTION_EXHAUSTED during SePay webhook settlement) and releases their rooms immediately
// without invoking the refund lifecycle hook (caller already handled funds).
func (s *Service) CancelPendingBookingsForSystem(ctx context.Context, bookingIDs []uuid.UUID, reason string) error {
	if len(bookingIDs) == 0 {
		return nil
	}
	sorted := dedupeAndSortUUIDs(bookingIDs)
	now := s.clk.Now()
	var releaseBatches []redisReleaseBatch

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		groupSet := make(map[uuid.UUID]struct{})
		for _, bid := range sorted {
			before, err := s.repo.GetBookingByIDForUpdate(txCtx, bid)
			if err != nil {
				return err
			}
			if before.Status != domain.BookingStatusPending {
				continue
			}
			updated, err := s.repo.UpdateBookingStatusCancelled(txCtx, before.ID, reason, now)
			if err != nil {
				return err
			}
			fromSt := before.Status
			if err := s.repo.InsertBookingStatusHistory(txCtx, domain.BookingStatusHistoryEntry{
				ID:            s.ids.NewUUID(),
				BookingID:     before.ID,
				FromStatus:    &fromSt,
				ToStatus:      domain.BookingStatusCancelled,
				Reason:        reason,
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				OccurredAt:    now,
			}); err != nil {
				return err
			}
			if s.audit != nil {
				idCopy := before.ID
				if err := s.audit.Record(txCtx, auditapp.AuditEntry{
					Action:        "booking.cancelled",
					ResourceType:  "booking",
					ResourceID:    &idCopy,
					RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
					CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
					BeforeData:    map[string]any{"status": string(before.Status)},
					AfterData:     map[string]any{"status": string(updated.Status), "reason": reason},
				}); err != nil {
					return err
				}
			}
			if s.outbox != nil {
				email := ""
				displayName := ""
				if s.customers != nil {
					if cust, err := s.customers.GetCustomerByID(txCtx, updated.CustomerID); err == nil {
						email = cust.Email
						displayName = cust.FullName
					}
				}
				payload, _ := json.Marshal(map[string]any{
					"email":              email,
					"displayName":        displayName,
					"subject":            fmt.Sprintf("Thông báo hủy đặt phòng (%s) — Grand Saigon Hotel", updated.ReferenceCode),
					"summary":            fmt.Sprintf("Đặt phòng %s của quý khách đã bị hủy (%s).", updated.ReferenceCode, reason),
					"bookingId":          updated.ID.String(),
					"referenceCode":      updated.ReferenceCode,
					"customerId":         updated.CustomerID.String(),
					"reason":             reason,
					"freeCancelEligible": false,
				})
				if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
					AggregateType: "booking",
					AggregateID:   updated.ID,
					EventType:     EventBookingCancelled,
					Payload:       payload,
				}); err != nil {
					return err
				}
			}
			if holds, err := s.repo.FindConvertedHoldsForRoomStay(txCtx, before.RoomID, before.CheckInTime, before.CheckOutTime); err == nil {
				for _, h := range holds {
					releaseBatches = append(releaseBatches, redisReleaseBatch{
						keys:  []string{h.RedisKey},
						token: h.HoldToken,
					})
				}
			}
			if before.BookingGroupID != nil {
				groupSet[*before.BookingGroupID] = struct{}{}
			}
		}
		groupIDs := make([]uuid.UUID, 0, len(groupSet))
		for gid := range groupSet {
			groupIDs = append(groupIDs, gid)
		}
		sort.Slice(groupIDs, func(i, j int) bool { return groupIDs[i].String() < groupIDs[j].String() })
		for _, gid := range groupIDs {
			if _, err := s.repo.RecomputeBookingGroupStatus(txCtx, gid, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if s.holdStore != nil {
		for _, b := range releaseBatches {
			if _, relErr := s.holdStore.ReleaseHoldKeys(ctx, b.keys, b.token); relErr != nil {
				s.logger.Warn("post-system-cancel redis hold release failed", slog.Any("error", relErr))
			}
		}
	}
	return nil
}
