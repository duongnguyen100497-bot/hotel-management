package validate

import (
	"strings"
	"testing"
)

func TestNormalizeAndValidatePhone(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "vn_local", in: "0912345678", want: "0912345678"},
		{name: "vn_e164_plus", in: "+84912345678", want: "+84912345678"},
		{name: "formatted_spaces_dashes", in: " +84 (912) 345-678 ", want: "+84912345678"},
		{name: "dots", in: "0912.345.678", want: "0912345678"},
		{name: "empty", in: "   ", wantErr: true},
		{name: "too_short", in: "0912345", wantErr: true},
		{name: "too_long", in: "+8412345678901234", wantErr: true},
		{name: "letters", in: "0912abc678", wantErr: true},
		{name: "plus_in_middle", in: "0912+345678", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAndValidatePhone(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNormalizeAndValidateEmail(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "standard", in: " Support@GrandSaigonHotels.store ", want: "support@grandsaigonhotels.store"},
		{name: "internal_local", in: "admin@hotel.local", want: "admin@hotel.local"},
		{name: "empty", in: "", wantErr: true},
		{name: "missing_tld", in: "user@localhost", wantErr: true},
		{name: "display_name_wrapper", in: "User <user@example.com>", wantErr: true},
		{name: "crlf_injection", in: "user@example.com\r\nBcc: evil@example.com", wantErr: true},
		{name: "too_long", in: strings.Repeat("a", 250) + "@example.com", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAndValidateEmail(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
