package application

import (
	"regexp"
	"testing"
)

func TestResolveEmployeeCodeTag(t *testing.T) {
	tests := []struct {
		name          string
		roleCodes     []string
		positionTitle string
		want          string
	}{
		{
			name:          "system administrator role",
			roleCodes:     []string{"system-administrator"},
			positionTitle: "Admin",
			want:          "ADM",
		},
		{
			name:          "hotel manager role",
			roleCodes:     []string{"hotel-manager"},
			positionTitle: "Quản lý",
			want:          "MGR",
		},
		{
			name:          "front desk role",
			roleCodes:     []string{"front-desk"},
			positionTitle: "Lễ tân",
			want:          "FD",
		},
		{
			name:          "accounting role",
			roleCodes:     []string{"accounting"},
			positionTitle: "Kế toán",
			want:          "ACC",
		},
		{
			name:          "multi-role priority prefers highest role",
			roleCodes:     []string{"accounting", "front-desk", "hotel-manager"},
			positionTitle: "Staff",
			want:          "MGR",
		},
		{
			name:          "custom role initials",
			roleCodes:     []string{"housekeeping-lead"},
			positionTitle: "Tổ trưởng buồng phòng",
			want:          "HL",
		},
		{
			name:          "fallback to position title initials when no role",
			roleCodes:     nil,
			positionTitle: "Night Auditor",
			want:          "NA",
		},
		{
			name:          "fallback to STF when single word",
			roleCodes:     []string{"intern"},
			positionTitle: "Staff",
			want:          "STF",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveEmployeeCodeTag(tc.roleCodes, tc.positionTitle); got != tc.want {
				t.Fatalf("resolveEmployeeCodeTag(%v, %q) = %q, want %q", tc.roleCodes, tc.positionTitle, got, tc.want)
			}
		})
	}
}

func TestGenerateEmployeeCodeFormatAndUniqueness(t *testing.T) {
	pattern := regexp.MustCompile(`^EMP-FD-[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{6}$`)
	c1, err := generateEmployeeCode("FD")
	if err != nil {
		t.Fatalf("generateEmployeeCode failed: %v", err)
	}
	c2, err := generateEmployeeCode("FD")
	if err != nil {
		t.Fatalf("generateEmployeeCode failed: %v", err)
	}
	if !pattern.MatchString(c1) {
		t.Fatalf("generated code %q does not match expected pattern", c1)
	}
	if !pattern.MatchString(c2) {
		t.Fatalf("generated code %q does not match expected pattern", c2)
	}
	if c1 == c2 {
		t.Fatalf("expected distinct codes on consecutive generations, got %q twice", c1)
	}
}
