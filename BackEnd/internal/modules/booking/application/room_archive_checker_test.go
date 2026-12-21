package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/booking/domain"
	peopleapp "github.com/trandinh0506/hotel-management/backend/internal/modules/people/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
)

type stubBookingArchiveRepo struct {
	Repository
	hasCheckedIn     bool
	hasActiveBooking bool
	hasActiveHold    bool
	activeBookings   []domain.Booking
	activeHolds      []domain.ReservationHold
	bookingsByID     map[uuid.UUID]domain.Booking

	cancelledIDs    []uuid.UUID
	releasedHoldIDs []uuid.UUID
	historyCount    int
}

func (r *stubBookingArchiveRepo) HasCheckedInBookingForRoom(_ context.Context, _ uuid.UUID) (bool, error) {
	return r.hasCheckedIn, nil
}

func (r *stubBookingArchiveRepo) HasActiveBookingForRoom(_ context.Context, _ uuid.UUID) (bool, error) {
	return r.hasActiveBooking, nil
}

func (r *stubBookingArchiveRepo) HasActiveHoldForRoom(_ context.Context, _ uuid.UUID, _ time.Time) (bool, error) {
	return r.hasActiveHold, nil
}

func (r *stubBookingArchiveRepo) CountActiveNonExpiredHoldsByRoom(_ context.Context, _ uuid.UUID, _ time.Time) (int, error) {
	return len(r.activeHolds), nil
}

func (r *stubBookingArchiveRepo) ListActiveBookingsForRoom(_ context.Context, _ uuid.UUID) ([]domain.Booking, error) {
	return r.activeBookings, nil
}

func (r *stubBookingArchiveRepo) GetBookingByIDForUpdate(_ context.Context, id uuid.UUID) (domain.Booking, error) {
	return r.bookingsByID[id], nil
}

func (r *stubBookingArchiveRepo) ListActiveNonExpiredHoldsByRoomForUpdate(_ context.Context, _ uuid.UUID, _ time.Time) ([]domain.ReservationHold, error) {
	return r.activeHolds, nil
}

func (r *stubBookingArchiveRepo) UpdateReservationHoldsStatus(_ context.Context, holdIDs []uuid.UUID, _ domain.HoldStatus, _ string, _ time.Time) error {
	r.releasedHoldIDs = append(r.releasedHoldIDs, holdIDs...)
	return nil
}

func (r *stubBookingArchiveRepo) UpdateBookingStatusCancelled(_ context.Context, bookingID uuid.UUID, reason string, _ time.Time) (domain.Booking, error) {
	r.cancelledIDs = append(r.cancelledIDs, bookingID)
	b := r.bookingsByID[bookingID]
	b.Status = domain.BookingStatusCancelled
	b.CancelReason = reason
	return b, nil
}

func (r *stubBookingArchiveRepo) InsertBookingStatusHistory(_ context.Context, _ domain.BookingStatusHistoryEntry) error {
	r.historyCount++
	return nil
}

func (r *stubBookingArchiveRepo) FindConvertedHoldsForRoomStay(_ context.Context, _ uuid.UUID, _, _ time.Time) ([]domain.ReservationHold, error) {
	return nil, nil
}

type stubLifecycleHook struct {
	cancelledBookingIDs []uuid.UUID
	freeRefundFlags     []bool
}

func (h *stubLifecycleHook) OnBookingExpired(context.Context, uuid.UUID, *uuid.UUID) error {
	return nil
}

func (h *stubLifecycleHook) OnBookingCancelled(_ context.Context, bookingID uuid.UUID, _ *uuid.UUID, _ uuid.UUID, isFreeCancelEligible bool) error {
	h.cancelledBookingIDs = append(h.cancelledBookingIDs, bookingID)
	h.freeRefundFlags = append(h.freeRefundFlags, isFreeCancelEligible)
	return nil
}

type stubOutboxEnqueuer struct {
	events []auditapp.OutboxEvent
}

func (o *stubOutboxEnqueuer) Enqueue(_ context.Context, evt auditapp.OutboxEvent) error {
	o.events = append(o.events, evt)
	return nil
}

type stubCustomerReader struct {
	peopleapp.CustomerReader
	byID map[uuid.UUID]peopleapp.Customer
}

func (c *stubCustomerReader) GetCustomerByID(_ context.Context, id uuid.UUID) (peopleapp.Customer, error) {
	return c.byID[id], nil
}

func TestEnsureRoomCanBeArchived(t *testing.T) {
	fixedNow := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)

	tests := []struct {
		name             string
		hasCheckedIn     bool
		hasActiveBooking bool
		hasActiveHold    bool
		wantCode         string
	}{
		{
			name:             "blocks checked-in stay with hard conflict",
			hasCheckedIn:     true,
			hasActiveBooking: true,
			wantCode:         apperror.CodeConflict,
		},
		{
			name:             "blocks future confirmed booking with room_has_upcoming_bookings",
			hasActiveBooking: true,
			wantCode:         apperror.CodeRoomHasUpcomingBookings,
		},
		{
			name:          "blocks active reservation hold with room_has_upcoming_bookings",
			hasActiveHold: true,
			wantCode:      apperror.CodeRoomHasUpcomingBookings,
		},
		{
			name:     "allows when room has no active bookings or holds",
			wantCode: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubBookingArchiveRepo{
				hasCheckedIn:     tc.hasCheckedIn,
				hasActiveBooking: tc.hasActiveBooking,
				hasActiveHold:    tc.hasActiveHold,
			}
			svc := NewService(nil, repo, nil, nil, nil, nil, nil, nil, nil, clock.NewFixed(fixedNow), nil)

			err := svc.EnsureRoomCanBeArchived(context.Background(), uuid.New())
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("expected nil error, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error code %q, got nil", tc.wantCode)
			}
			var appErr *apperror.Error
			if !errors.As(err, &appErr) || appErr.Code != tc.wantCode {
				t.Fatalf("expected error code %q, got %v", tc.wantCode, err)
			}
		})
	}
}

func TestForceCancelForRoomArchive_CancelsRefundsAndEnqueuesApologyEmail(t *testing.T) {
	fixedNow := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	roomID := uuid.New()
	bookingID := uuid.New()
	customerID := uuid.New()
	holdID := uuid.New()

	futureBooking := domain.Booking{
		ID:            bookingID,
		ReferenceCode: "BK-20270110-01",
		CustomerID:    customerID,
		RoomID:        roomID,
		Status:        domain.BookingStatusConfirmed,
		CheckIn:       "2027-01-10",
		CheckOut:      "2027-01-12",
		CheckInTime:   time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC),
		CheckOutTime:  time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC),
		TotalAmount:   decimal.NewFromInt(4200000),
	}

	repo := &stubBookingArchiveRepo{
		activeBookings: []domain.Booking{futureBooking},
		bookingsByID:   map[uuid.UUID]domain.Booking{bookingID: futureBooking},
		activeHolds: []domain.ReservationHold{
			{ID: holdID, RoomID: roomID, Status: domain.HoldStatusActive},
		},
	}
	hook := &stubLifecycleHook{}
	outbox := &stubOutboxEnqueuer{}
	customers := &stubCustomerReader{
		byID: map[uuid.UUID]peopleapp.Customer{
			customerID: {ID: customerID, FullName: "Trần Thị B", Email: "tran.b@example.com"},
		},
	}

	svc := NewService(nil, repo, nil, nil, nil, customers, nil, nil, outbox, clock.NewFixed(fixedNow), nil)
	svc.SetLifecycleHook(hook)

	actorID := uuid.New()
	res, err := svc.ForceCancelForRoomArchive(context.Background(), &actorID, roomID, "201", "Phòng 201", "Bảo trì điều hòa")
	if err != nil {
		t.Fatalf("ForceCancelForRoomArchive unexpected error: %v", err)
	}
	if res.CancelledBookingsCount != 1 || res.ReleasedHoldsCount != 1 {
		t.Fatalf("unexpected result counts: %+v", res)
	}
	if len(repo.cancelledIDs) != 1 || repo.cancelledIDs[0] != bookingID {
		t.Fatalf("expected booking %s to be cancelled, got %v", bookingID, repo.cancelledIDs)
	}
	if len(repo.releasedHoldIDs) != 1 || repo.releasedHoldIDs[0] != holdID {
		t.Fatalf("expected hold %s to be released, got %v", holdID, repo.releasedHoldIDs)
	}
	if len(hook.freeRefundFlags) != 1 || !hook.freeRefundFlags[0] {
		t.Fatalf("expected lifecycle hook OnBookingCancelled to be called with isFreeCancelEligible=true for 100%% refund")
	}
	if len(outbox.events) != 1 || outbox.events[0].EventType != EventBookingCancelled {
		t.Fatalf("expected 1 booking.cancelled outbox event, got %+v", outbox.events)
	}

	var payload map[string]any
	if err := json.Unmarshal(outbox.events[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal outbox payload: %v", err)
	}
	if payload["email"] != "tran.b@example.com" {
		t.Fatalf("expected email tran.b@example.com, got %v", payload["email"])
	}
	subject, _ := payload["subject"].(string)
	summary, _ := payload["summary"].(string)
	if !strings.Contains(subject, "Xin lỗi") || !strings.Contains(summary, "xin lỗi") || !strings.Contains(summary, "hoàn") {
		t.Fatalf("expected apology & refund message in email payload, got subject=%q summary=%q", subject, summary)
	}
}

func TestForceCancelForRoomArchive_RefusesCheckedInStay(t *testing.T) {
	fixedNow := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	roomID := uuid.New()
	bookingID := uuid.New()
	checkedIn := domain.Booking{
		ID:     bookingID,
		RoomID: roomID,
		Status: domain.BookingStatusCheckedIn,
	}
	repo := &stubBookingArchiveRepo{
		activeBookings: []domain.Booking{checkedIn},
		bookingsByID:   map[uuid.UUID]domain.Booking{bookingID: checkedIn},
	}
	svc := NewService(nil, repo, nil, nil, nil, nil, nil, nil, nil, clock.NewFixed(fixedNow), nil)

	_, err := svc.ForceCancelForRoomArchive(context.Background(), nil, roomID, "201", "Phòng 201", "")
	if err == nil {
		t.Fatalf("expected conflict error for checked-in stay, got nil")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeConflict {
		t.Fatalf("expected conflict error, got %v", err)
	}
}
