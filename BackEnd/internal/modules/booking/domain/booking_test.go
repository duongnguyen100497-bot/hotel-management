package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/trandinh0506/hotel-management/backend/internal/modules/booking/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
)

func TestComputeGroupStatus_AllCombinations(t *testing.T) {
	cases := []struct {
		name     string
		children []domain.BookingStatus
		want     domain.GroupStatus
	}{
		{
			name:     "empty_holding",
			children: nil,
			want:     domain.GroupStatusHolding,
		},
		{
			name:     "all_pending",
			children: []domain.BookingStatus{domain.BookingStatusPending, domain.BookingStatusPending},
			want:     domain.GroupStatusPending,
		},
		{
			name:     "partially_confirmed_pending_and_confirmed",
			children: []domain.BookingStatus{domain.BookingStatusConfirmed, domain.BookingStatusPending, domain.BookingStatusPending},
			want:     domain.GroupStatusPartiallyConfirmed,
		},
		{
			name:     "all_confirmed",
			children: []domain.BookingStatus{domain.BookingStatusConfirmed, domain.BookingStatusConfirmed},
			want:     domain.GroupStatusConfirmed,
		},
		{
			name:     "confirmed_with_checked_in_and_checked_out",
			children: []domain.BookingStatus{domain.BookingStatusConfirmed, domain.BookingStatusCheckedIn, domain.BookingStatusCheckedOut},
			want:     domain.GroupStatusConfirmed,
		},
		{
			name:     "all_checked_out_completed",
			children: []domain.BookingStatus{domain.BookingStatusCheckedOut, domain.BookingStatusCheckedOut},
			want:     domain.GroupStatusCompleted,
		},
		{
			name:     "partially_cancelled_with_confirmed",
			children: []domain.BookingStatus{domain.BookingStatusCancelled, domain.BookingStatusConfirmed, domain.BookingStatusConfirmed},
			want:     domain.GroupStatusPartiallyCancelled,
		},
		{
			name:     "partially_cancelled_with_pending",
			children: []domain.BookingStatus{domain.BookingStatusCancelled, domain.BookingStatusPending},
			want:     domain.GroupStatusPartiallyCancelled,
		},
		{
			name:     "all_cancelled",
			children: []domain.BookingStatus{domain.BookingStatusCancelled, domain.BookingStatusCancelled},
			want:     domain.GroupStatusCancelled,
		},
		{
			name:     "all_expired",
			children: []domain.BookingStatus{domain.BookingStatusExpired, domain.BookingStatusExpired},
			want:     domain.GroupStatusExpired,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := domain.ComputeGroupStatus(tc.children)
			if got != tc.want {
				t.Fatalf("ComputeGroupStatus(%v) = %q, want %q", tc.children, got, tc.want)
			}
		})
	}
}

func TestParseStayRange_CalendarValidation(t *testing.T) {
	now := time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		checkIn  string
		checkOut string
		wantErr  bool
	}{
		{name: "invalid_feb_30_checkin", checkIn: "2027-02-30", checkOut: "2027-03-02", wantErr: true},
		{name: "invalid_feb_30_checkout", checkIn: "2027-02-27", checkOut: "2027-02-30", wantErr: true},
		{name: "invalid_non_leap_feb_29", checkIn: "2027-02-29", checkOut: "2027-03-01", wantErr: true},
		{name: "invalid_apr_31", checkIn: "2027-04-31", checkOut: "2027-05-02", wantErr: true},
		{name: "valid_leap_feb_29_2028", checkIn: "2028-02-29", checkOut: "2028-03-02", wantErr: false},
		{name: "valid_feb_28_2027", checkIn: "2027-02-28", checkOut: "2027-03-01", wantErr: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.ParseStayRange(tc.checkIn, tc.checkOut, now, time.UTC)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseStayRange(%q, %q) = nil, want validation error", tc.checkIn, tc.checkOut)
				}
				var appErr *apperror.Error
				if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidationFailed {
					t.Fatalf("expected validation_failed error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("ParseStayRange(%q, %q) unexpected error: %v", tc.checkIn, tc.checkOut, err)
			}
		})
	}
}
