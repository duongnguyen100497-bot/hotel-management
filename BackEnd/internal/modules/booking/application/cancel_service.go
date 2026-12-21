package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/booking/domain"
	propertyapp "github.com/trandinh0506/hotel-management/backend/internal/modules/property/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// CancelBookingParams defines inputs for POST /api/v1/bookings/{id}/cancel.
type CancelBookingParams struct {
	BookingID uuid.UUID
	Reason    string
}

// BatchCancelBookingsParams defines inputs for POST /api/v1/bookings/batch/cancel.
type BatchCancelBookingsParams struct {
	BookingIDs []uuid.UUID
	Reason     string
}

// CancelBooking cancels a single booking (pending or confirmed).
// Invariant: cancelling 1 child in a booking group NEVER cancels sibling rooms,
// and recomputes booking_groups.status atomically in the same transaction.
func (s *Service) CancelBooking(ctx context.Context, actor auth.Principal, params CancelBookingParams) (domain.Booking, error) {
	if params.BookingID == uuid.Nil {
		return domain.Booking{}, apperror.Validation("booking id is required", apperror.FieldError{
			Field:   "id",
			Message: "must be a valid UUID",
		})
	}
	cancelled, err := s.cancelBookingsAtomic(ctx, actor, []uuid.UUID{params.BookingID}, params.Reason)
	if err != nil {
		return domain.Booking{}, err
	}
	return cancelled[0], nil
}

// BatchCancelBookings cancels 1..50 bookings atomically (all-or-nothing) in sorted UUID lock order.
// If any booking is missing, unauthorized, or in an uncancellable status, the entire transaction rolls back.
func (s *Service) BatchCancelBookings(ctx context.Context, actor auth.Principal, params BatchCancelBookingsParams) ([]domain.Booking, error) {
	deduped := dedupeAndSortUUIDs(params.BookingIDs)
	if len(deduped) == 0 {
		return nil, apperror.Validation("bookingIds is required", apperror.FieldError{
			Field:   "bookingIds",
			Message: "provide between 1 and 50 valid booking UUIDs",
		})
	}
	if len(deduped) > domain.MaxBatchCancel {
		return nil, apperror.Validation("too many bookingIds", apperror.FieldError{
			Field:   "bookingIds",
			Message: fmt.Sprintf("at most %d booking IDs are allowed per batch", domain.MaxBatchCancel),
		})
	}
	return s.cancelBookingsAtomic(ctx, actor, deduped, params.Reason)
}

func (s *Service) cancelBookingsAtomic(ctx context.Context, actor auth.Principal, sortedIDs []uuid.UUID, reasonRaw string) ([]domain.Booking, error) {
	isStaff := actor.Kind == "staff" || actor.Kind == "admin"
	var actorCustomerID uuid.UUID
	if isStaff {
		if s.authz != nil {
			if err := s.authz.Authorize(ctx, actor, "booking.cancel"); err != nil {
				return nil, err
			}
		}
	} else {
		if actor.UserID == uuid.Nil {
			return nil, apperror.Unauthenticated("authentication required")
		}
		cust, err := s.customers.GetCustomerByUserID(ctx, actor.UserID)
		if err != nil {
			return nil, err
		}
		actorCustomerID = cust.ID
	}

	cfg, err := s.settings.GetSettings(ctx)
	if err != nil {
		return nil, err
	}

	reason := strings.TrimSpace(reasonRaw)
	if reason == "" {
		reason = "cancelled_by_user"
		if isStaff {
			reason = "cancelled_by_staff"
		}
	}
	var actorID *uuid.UUID
	if actor.UserID != uuid.Nil {
		uid := actor.UserID
		actorID = &uid
	}

	now := s.clk.Now()
	var (
		cancelledBookings []domain.Booking
		releaseBatches    []redisReleaseBatch
	)

	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		// Phase 1: Lock ALL target bookings in ascending UUID order and validate every single one BEFORE mutating.
		locked := make([]domain.Booking, 0, len(sortedIDs))
		for _, bid := range sortedIDs {
			b, err := s.repo.GetBookingByIDForUpdate(txCtx, bid)
			if err != nil {
				return err
			}
			if !isStaff && b.CustomerID != actorCustomerID {
				return apperror.Forbidden(fmt.Sprintf("you do not own booking %s", bid.String()))
			}
			if b.Status != domain.BookingStatusPending && b.Status != domain.BookingStatusConfirmed {
				return apperror.Conflict(fmt.Sprintf("booking %s cannot be cancelled from status %s", bid.String(), b.Status))
			}
			locked = append(locked, b)
		}

		// Phase 2: All bookings validated — apply cancellations, history, hooks, audit, outbox, and group recompute.
		groupSet := make(map[uuid.UUID]struct{})
		for _, before := range locked {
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
				ActorUserID:   actorID,
				Reason:        reason,
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				OccurredAt:    now,
			}); err != nil {
				return err
			}

			freeCancelEligible := isFreeCancelEligible(now, before.CheckInTime, cfg)
			if s.lifecycleHook != nil {
				if err := s.lifecycleHook.OnBookingCancelled(txCtx, before.ID, before.BookingGroupID, before.CustomerID, freeCancelEligible); err != nil {
					return err
				}
			}

			if s.audit != nil {
				idCopy := before.ID
				if err := s.audit.Record(txCtx, auditapp.AuditEntry{
					ActorUserID:   actorID,
					Action:        "booking.cancelled",
					ResourceType:  "booking",
					ResourceID:    &idCopy,
					RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
					CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
					BeforeData:    map[string]any{"status": string(before.Status)},
					AfterData: map[string]any{
						"status":               string(updated.Status),
						"reason":               reason,
						"free_cancel_eligible": freeCancelEligible,
					},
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
					"summary":            fmt.Sprintf("Đặt phòng %s của quý khách đã được hủy (Lý do: %s).", updated.ReferenceCode, reason),
					"bookingId":          updated.ID.String(),
					"referenceCode":      updated.ReferenceCode,
					"customerId":         updated.CustomerID.String(),
					"reason":             reason,
					"freeCancelEligible": freeCancelEligible,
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

			if before.Status == domain.BookingStatusPending {
				if holds, err := s.repo.FindConvertedHoldsForRoomStay(txCtx, before.RoomID, before.CheckInTime, before.CheckOutTime); err == nil {
					for _, h := range holds {
						releaseBatches = append(releaseBatches, redisReleaseBatch{
							keys:  []string{h.RedisKey},
							token: h.HoldToken,
						})
					}
				}
			}

			if before.BookingGroupID != nil {
				groupSet[*before.BookingGroupID] = struct{}{}
			}

			full, err := s.repo.GetBookingByID(txCtx, before.ID)
			if err != nil {
				return err
			}
			cancelledBookings = append(cancelledBookings, full)
		}

		// Recompute all affected booking groups in deterministic sorted UUID order.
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
		return nil, err
	}

	// Post-commit best-effort Redis hold key release.
	if s.holdStore != nil {
		for _, b := range releaseBatches {
			if _, relErr := s.holdStore.ReleaseHoldKeys(ctx, b.keys, b.token); relErr != nil {
				s.logger.Warn("post-cancel redis hold release failed", slog.Any("error", relErr))
			}
		}
	}

	return cancelledBookings, nil
}

// ForceCancelForRoomArchive runs inside the room-archive DB transaction (txCtx) when staff confirms
// archiving a room that still has upcoming/pending bookings or active holds.
// It refuses if any checked-in stay exists on the room; otherwise it atomically:
//  1. Releases all active non-expired reservation holds on the room,
//  2. Cancels all pending/confirmed bookings in deterministic UUID lock order,
//  3. Triggers 100% automatic refund to customer wallets via lifecycleHook (isFreeCancelEligible=true),
//  4. Enqueues apology + cancellation emails in the transactional outbox,
//  5. Recomputes affected booking_groups statuses.
func (s *Service) ForceCancelForRoomArchive(
	txCtx context.Context,
	actorUserID *uuid.UUID,
	roomID uuid.UUID,
	roomCode string,
	roomName string,
	reasonRaw string,
) (propertyapp.RoomArchiveForceResult, error) {
	now := s.clk.Now()

	hotelName := "Grand Saigon Hotel"
	if s.settings != nil {
		if cfg, err := s.settings.GetSettings(txCtx); err == nil && strings.TrimSpace(cfg.Name) != "" {
			hotelName = strings.TrimSpace(cfg.Name)
		}
	}

	cancelReason := strings.TrimSpace(reasonRaw)
	if cancelReason == "" {
		cancelReason = "Phòng ngừng khai thác / được lưu trữ bởi khách sạn"
	}

	activeBookings, err := s.repo.ListActiveBookingsForRoom(txCtx, roomID)
	if err != nil {
		return propertyapp.RoomArchiveForceResult{}, err
	}

	candidateIDs := make([]uuid.UUID, 0, len(activeBookings))
	guestFallback := make(map[uuid.UUID]*domain.GuestSnapshot, len(activeBookings))
	for _, b := range activeBookings {
		if b.Status == domain.BookingStatusCheckedIn {
			return propertyapp.RoomArchiveForceResult{}, apperror.Conflict("cannot archive room with an active checked-in stay")
		}
		if b.Status == domain.BookingStatusPending || b.Status == domain.BookingStatusConfirmed {
			candidateIDs = append(candidateIDs, b.ID)
			if b.RepresentativeGuest != nil {
				gCopy := *b.RepresentativeGuest
				guestFallback[b.ID] = &gCopy
			}
		}
	}
	sortedIDs := dedupeAndSortUUIDs(candidateIDs)

	// Lock all target bookings in deterministic ascending UUID order and re-verify statuses.
	lockedBookings := make([]domain.Booking, 0, len(sortedIDs))
	for _, bid := range sortedIDs {
		b, err := s.repo.GetBookingByIDForUpdate(txCtx, bid)
		if err != nil {
			return propertyapp.RoomArchiveForceResult{}, err
		}
		if b.Status == domain.BookingStatusCheckedIn {
			return propertyapp.RoomArchiveForceResult{}, apperror.Conflict("cannot archive room with an active checked-in stay")
		}
		if b.Status == domain.BookingStatusPending || b.Status == domain.BookingStatusConfirmed {
			lockedBookings = append(lockedBookings, b)
		}
	}

	// Lock and release all active non-expired holds on this room.
	var releaseBatches []redisReleaseBatch
	activeHolds, err := s.repo.ListActiveNonExpiredHoldsByRoomForUpdate(txCtx, roomID, now)
	if err != nil {
		return propertyapp.RoomArchiveForceResult{}, err
	}
	if len(activeHolds) > 0 {
		holdIDs := make([]uuid.UUID, 0, len(activeHolds))
		for _, h := range activeHolds {
			holdIDs = append(holdIDs, h.ID)
			if h.RedisKey != "" {
				releaseBatches = append(releaseBatches, redisReleaseBatch{
					keys:  []string{h.RedisKey},
					token: h.HoldToken,
				})
			}
		}
		if err := s.repo.UpdateReservationHoldsStatus(txCtx, holdIDs, domain.HoldStatusReleased, "room_archived", now); err != nil {
			return propertyapp.RoomArchiveForceResult{}, err
		}
	}

	cancelledIDs := make([]uuid.UUID, 0, len(lockedBookings))
	groupSet := make(map[uuid.UUID]struct{})

	roomDisplay := strings.TrimSpace(roomName)
	if roomDisplay == "" {
		roomDisplay = "Phòng " + strings.TrimSpace(roomCode)
	}
	roomCodeLabel := strings.TrimSpace(roomCode)

	for _, before := range lockedBookings {
		updated, err := s.repo.UpdateBookingStatusCancelled(txCtx, before.ID, cancelReason, now)
		if err != nil {
			return propertyapp.RoomArchiveForceResult{}, err
		}

		fromSt := before.Status
		if err := s.repo.InsertBookingStatusHistory(txCtx, domain.BookingStatusHistoryEntry{
			ID:            s.ids.NewUUID(),
			BookingID:     before.ID,
			FromStatus:    &fromSt,
			ToStatus:      domain.BookingStatusCancelled,
			ActorUserID:   actorUserID,
			Reason:        cancelReason,
			CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
			OccurredAt:    now,
		}); err != nil {
			return propertyapp.RoomArchiveForceResult{}, err
		}

		// Hotel-initiated room archival always grants a 100% refund of settled payments (isFreeCancelEligible=true).
		if s.lifecycleHook != nil {
			if err := s.lifecycleHook.OnBookingCancelled(txCtx, before.ID, before.BookingGroupID, before.CustomerID, true); err != nil {
				return propertyapp.RoomArchiveForceResult{}, err
			}
		}

		if s.audit != nil {
			idCopy := before.ID
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   actorUserID,
				Action:        "booking.cancelled",
				ResourceType:  "booking",
				ResourceID:    &idCopy,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        cancelReason,
				BeforeData:    map[string]any{"status": string(before.Status)},
				AfterData: map[string]any{
					"status":                 string(updated.Status),
					"reason":                 cancelReason,
					"free_cancel_eligible":   true,
					"forced_by_room_archive": true,
					"room_id":                roomID.String(),
					"room_code":              roomCodeLabel,
				},
			}); err != nil {
				return propertyapp.RoomArchiveForceResult{}, err
			}
		}

		if s.outbox != nil {
			email := ""
			displayName := ""
			if s.customers != nil {
				if cust, err := s.customers.GetCustomerByID(txCtx, updated.CustomerID); err == nil {
					email = strings.TrimSpace(cust.Email)
					displayName = strings.TrimSpace(cust.FullName)
				}
			}
			if g := guestFallback[before.ID]; g != nil {
				if email == "" {
					email = strings.TrimSpace(g.Email)
				}
				if displayName == "" {
					displayName = strings.TrimSpace(g.FullName)
				}
			}

			checkInLabel := before.CheckInTime.Format("02/01/2006")
			checkOutLabel := before.CheckOutTime.Format("02/01/2006")
			roomText := roomDisplay
			if roomCodeLabel != "" && !strings.Contains(roomText, roomCodeLabel) {
				roomText = fmt.Sprintf("%s (%s)", roomDisplay, roomCodeLabel)
			}

			summary := fmt.Sprintf(
				"Chúng tôi thành thật xin lỗi quý khách vì sự bất tiện ngoài ý muốn này.\n"+
					"Do %s phải ngừng khai thác và lưu trữ trên hệ thống (Lý do: %s), đơn đặt phòng %s (nhận phòng %s – trả phòng %s) của quý khách buộc phải hủy.\n"+
					"Nếu quý khách đã thanh toán, 100%% số tiền đã thanh toán đã được tự động hoàn vào ví khách hàng của quý khách trên hệ thống.\n"+
					"Chúng tôi rất mong quý khách thông cảm và hy vọng được đón tiếp quý khách ở hạng phòng khác hoặc trong dịp lưu trú sắp tới.",
				roomText,
				cancelReason,
				updated.ReferenceCode,
				checkInLabel,
				checkOutLabel,
			)

			payload, _ := json.Marshal(map[string]any{
				"email":               email,
				"displayName":         displayName,
				"subject":             fmt.Sprintf("Xin lỗi & Thông báo hủy đặt phòng (%s) — %s", updated.ReferenceCode, hotelName),
				"summary":             summary,
				"bookingId":           updated.ID.String(),
				"referenceCode":       updated.ReferenceCode,
				"customerId":          updated.CustomerID.String(),
				"roomId":              roomID.String(),
				"roomCode":            roomCodeLabel,
				"reason":              cancelReason,
				"freeCancelEligible":  true,
				"forcedByRoomArchive": true,
			})
			if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
				AggregateType: "booking",
				AggregateID:   updated.ID,
				EventType:     EventBookingCancelled,
				Payload:       payload,
			}); err != nil {
				return propertyapp.RoomArchiveForceResult{}, err
			}
		}

		if before.Status == domain.BookingStatusPending {
			if holds, err := s.repo.FindConvertedHoldsForRoomStay(txCtx, before.RoomID, before.CheckInTime, before.CheckOutTime); err == nil {
				for _, h := range holds {
					releaseBatches = append(releaseBatches, redisReleaseBatch{
						keys:  []string{h.RedisKey},
						token: h.HoldToken,
					})
				}
			}
		}

		if before.BookingGroupID != nil {
			groupSet[*before.BookingGroupID] = struct{}{}
		}
		cancelledIDs = append(cancelledIDs, before.ID)
	}

	groupIDs := make([]uuid.UUID, 0, len(groupSet))
	for gid := range groupSet {
		groupIDs = append(groupIDs, gid)
	}
	sort.Slice(groupIDs, func(i, j int) bool { return groupIDs[i].String() < groupIDs[j].String() })
	for _, gid := range groupIDs {
		if _, err := s.repo.RecomputeBookingGroupStatus(txCtx, gid, now); err != nil {
			return propertyapp.RoomArchiveForceResult{}, err
		}
	}

	var cleanup func(ctx context.Context)
	if s.holdStore != nil && len(releaseBatches) > 0 {
		batchesCopy := releaseBatches
		cleanup = func(postCtx context.Context) {
			for _, b := range batchesCopy {
				if _, relErr := s.holdStore.ReleaseHoldKeys(postCtx, b.keys, b.token); relErr != nil {
					s.logger.Warn("post-room-archive redis hold release failed", slog.Any("error", relErr))
				}
			}
		}
	}

	return propertyapp.RoomArchiveForceResult{
		CancelledBookingIDs:    cancelledIDs,
		CancelledBookingsCount: len(cancelledIDs),
		ReleasedHoldsCount:     len(activeHolds),
		PostCommitCleanup:      cleanup,
	}, nil
}

// isFreeCancelEligible checks whether now <= (checkInDate at hotel checkInTime in hotel timezone) - freeCancelHours.
func isFreeCancelEligible(now time.Time, checkInDate time.Time, cfg propertyapp.HotelSettings) bool {
	loc, err := cfg.Location()
	if err != nil || loc == nil {
		loc = time.UTC
	}
	hour, min := 14, 0
	parts := strings.Split(strings.TrimSpace(cfg.CheckInTime), ":")
	if len(parts) == 2 {
		if h, err := strconv.Atoi(parts[0]); err == nil {
			hour = h
		}
		if m, err := strconv.Atoi(parts[1]); err == nil {
			min = m
		}
	}
	checkInLocal := time.Date(checkInDate.Year(), checkInDate.Month(), checkInDate.Day(), hour, min, 0, 0, loc)
	cutoff := checkInLocal.Add(-cfg.FreeCancelWindow())
	return !now.After(cutoff)
}
