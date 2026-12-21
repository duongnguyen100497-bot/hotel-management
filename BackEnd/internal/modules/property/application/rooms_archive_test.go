package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/property/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
)

type stubTxRunner struct{}

func (stubTxRunner) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type stubArchiveRepo struct {
	Repository
	room        domain.Room
	archiveCall int
}

func (r *stubArchiveRepo) GetRoomByID(_ context.Context, _ uuid.UUID) (domain.Room, error) {
	return r.room, nil
}

func (r *stubArchiveRepo) GetRoomByIDForUpdate(_ context.Context, _ uuid.UUID) (domain.Room, error) {
	return r.room, nil
}

func (r *stubArchiveRepo) ArchiveRoom(_ context.Context, _ uuid.UUID, archivedAt time.Time) (domain.Room, error) {
	r.archiveCall++
	out := r.room
	out.ArchivedAt = &archivedAt
	out.Version++
	return out, nil
}

type stubRoomArchiveChecker struct {
	checkedInCount   int
	upcoming         []RoomArchiveBookingImpact
	activeHoldsCount int

	ensureErr      error
	ensureCalled   bool
	forceResult    RoomArchiveForceResult
	forceErr       error
	forceCalled    bool
	forceReason    string
	lastRoomID     uuid.UUID
	cleanupInvoked bool
}

func (c *stubRoomArchiveChecker) InspectRoomArchiveImpact(_ context.Context, roomID uuid.UUID) (int, []RoomArchiveBookingImpact, int, error) {
	c.lastRoomID = roomID
	return c.checkedInCount, c.upcoming, c.activeHoldsCount, nil
}

func (c *stubRoomArchiveChecker) EnsureRoomCanBeArchived(_ context.Context, roomID uuid.UUID) error {
	c.ensureCalled = true
	c.lastRoomID = roomID
	return c.ensureErr
}

func (c *stubRoomArchiveChecker) ForceCancelForRoomArchive(_ context.Context, _ *uuid.UUID, roomID uuid.UUID, _, _, reason string) (RoomArchiveForceResult, error) {
	c.forceCalled = true
	c.lastRoomID = roomID
	c.forceReason = reason
	res := c.forceResult
	res.PostCommitCleanup = func(context.Context) {
		c.cleanupInvoked = true
	}
	return res, c.forceErr
}

func TestGetRoomArchiveImpact_WithFutureBookings(t *testing.T) {
	roomID := uuid.New()
	repo := &stubArchiveRepo{
		room: domain.Room{
			ID:                roomID,
			Code:              "201",
			Name:              "Phòng 201",
			OperationalStatus: domain.RoomStatusAvailable,
			Version:           1,
		},
	}
	checker := &stubRoomArchiveChecker{
		upcoming: []RoomArchiveBookingImpact{
			{
				BookingID:     uuid.New(),
				ReferenceCode: "BK-FUTURE-1",
				CustomerName:  "Nguyễn Văn A",
				CustomerEmail: "a@example.com",
				CheckIn:       "2027-01-10",
				CheckOut:      "2027-01-12",
				Status:        "confirmed",
				TotalAmount:   "4200000.00",
			},
		},
	}
	svc := NewService(stubTxRunner{}, repo, nil, nil, clock.NewFixed(time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)), nil)
	svc.SetRoomArchiveChecker(checker)

	impact, err := svc.GetRoomArchiveImpact(context.Background(), auth.Principal{UserID: uuid.New()}, roomID)
	if err != nil {
		t.Fatalf("GetRoomArchiveImpact unexpected error: %v", err)
	}
	if !impact.CanArchive || !impact.RequiresForce || len(impact.UpcomingBookings) != 1 {
		t.Fatalf("unexpected impact: %+v", impact)
	}
}

func TestArchiveRoom_BlockedWithoutForceWhenRoomHasFutureConfirmedBooking(t *testing.T) {
	roomID := uuid.New()
	repo := &stubArchiveRepo{
		room: domain.Room{
			ID:                roomID,
			Code:              "201",
			Name:              "Phòng 201",
			OperationalStatus: domain.RoomStatusAvailable,
			Version:           1,
		},
	}
	checker := &stubRoomArchiveChecker{
		ensureErr: apperror.RoomHasUpcomingBookings("room has active or upcoming bookings"),
	}
	svc := NewService(stubTxRunner{}, repo, nil, nil, clock.NewFixed(time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)), nil)
	svc.SetRoomArchiveChecker(checker)

	_, err := svc.ArchiveRoom(context.Background(), auth.Principal{UserID: uuid.New()}, roomID, nil)
	if err == nil {
		t.Fatalf("expected error when room has future confirmed booking without force, got nil")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeRoomHasUpcomingBookings {
		t.Fatalf("expected room_has_upcoming_bookings error, got %v", err)
	}
	if !checker.ensureCalled || checker.forceCalled || repo.archiveCall != 0 {
		t.Fatalf("expected ensureCalled=true, forceCalled=false, archiveCall=0; got %v %v %d", checker.ensureCalled, checker.forceCalled, repo.archiveCall)
	}
}

func TestArchiveRoomWithOptions_ForceCancelsAndArchives(t *testing.T) {
	roomID := uuid.New()
	repo := &stubArchiveRepo{
		room: domain.Room{
			ID:                roomID,
			Code:              "201",
			Name:              "Phòng 201",
			OperationalStatus: domain.RoomStatusAvailable,
			Version:           1,
		},
	}
	checker := &stubRoomArchiveChecker{
		forceResult: RoomArchiveForceResult{
			CancelledBookingIDs:    []uuid.UUID{uuid.New(), uuid.New()},
			CancelledBookingsCount: 2,
			ReleasedHoldsCount:     1,
		},
	}
	svc := NewService(stubTxRunner{}, repo, nil, nil, clock.NewFixed(time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)), nil)
	svc.SetRoomArchiveChecker(checker)

	res, err := svc.ArchiveRoomWithOptions(context.Background(), auth.Principal{UserID: uuid.New()}, ArchiveRoomParams{
		RoomID: roomID,
		Force:  true,
		Reason: "Bảo trì dài hạn",
	})
	if err != nil {
		t.Fatalf("expected force archive to succeed, got %v", err)
	}
	if res.Room.ArchivedAt == nil || res.CancelledBookingsCount != 2 || res.ReleasedHoldsCount != 1 {
		t.Fatalf("unexpected force archive result: %+v", res)
	}
	if !checker.forceCalled || checker.forceReason != "Bảo trì dài hạn" || !checker.cleanupInvoked || repo.archiveCall != 1 {
		t.Fatalf("expected force cancellation, post-commit cleanup, and archive to run")
	}
}

func TestArchiveRoomWithOptions_OccupiedRoomRejectedEvenWithForce(t *testing.T) {
	roomID := uuid.New()
	repo := &stubArchiveRepo{
		room: domain.Room{
			ID:                roomID,
			Code:              "203",
			Name:              "Phòng 203",
			OperationalStatus: domain.RoomStatusOccupied,
			Version:           1,
		},
	}
	checker := &stubRoomArchiveChecker{}
	svc := NewService(stubTxRunner{}, repo, nil, nil, clock.NewFixed(time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)), nil)
	svc.SetRoomArchiveChecker(checker)

	_, err := svc.ArchiveRoomWithOptions(context.Background(), auth.Principal{UserID: uuid.New()}, ArchiveRoomParams{
		RoomID: roomID,
		Force:  true,
	})
	if err == nil {
		t.Fatalf("expected occupied room archive to fail even with force=true")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeConflict {
		t.Fatalf("expected conflict error, got %v", err)
	}
	if checker.forceCalled || repo.archiveCall != 0 {
		t.Fatalf("expected neither force cancel nor archive to run for occupied room")
	}
}
