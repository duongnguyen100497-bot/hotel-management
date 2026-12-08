package validate

import (
	"fmt"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxEmailLength          = 254
	MaxNameLength           = 150
	MaxTitleLength          = 120
	MaxNationalityLength    = 8
	MaxGovernmentIDLength   = 64
	MaxAddressLength        = 500
	MaxSpecialRequestLength = 1000
)

// NormalizeAndValidatePhone strips common formatting separators (spaces, dashes, dots, parentheses)
// and validates an optional leading '+' followed by 8..15 ASCII digits (VN & E.164 international format).
func NormalizeAndValidatePhone(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("phone is required")
	}

	var b strings.Builder
	b.Grow(len(trimmed))
	digits := 0
	for i, r := range trimmed {
		switch {
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
			digits++
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
			continue
		default:
			return "", fmt.Errorf("phone must contain only digits and optional leading '+'")
		}
	}

	if digits < 8 || digits > 15 {
		return "", fmt.Errorf("phone must contain between 8 and 15 digits")
	}
	return b.String(), nil
}

// NormalizeAndValidateEmail trims, lowercases, and validates an email address.
// Rejects control characters, display-name wrappers ("Name <a@b.com>"), and missing domain TLD.
func NormalizeAndValidateEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", fmt.Errorf("email is required")
	}
	if len(trimmed) > MaxEmailLength {
		return "", fmt.Errorf("email must be at most %d characters", MaxEmailLength)
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", fmt.Errorf("must be a valid email address")
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("must be a valid email address")
		}
	}

	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || !strings.EqualFold(parsed.Address, trimmed) {
		return "", fmt.Errorf("must be a valid email address")
	}

	local, domain, ok := strings.Cut(trimmed, "@")
	if !ok || local == "" || domain == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", fmt.Errorf("must be a valid email address")
	}
	return trimmed, nil
}

// ExceedsMaxRunes returns true if s has more than max Unicode characters.
func ExceedsMaxRunes(s string, max int) bool {
	return utf8.RuneCountInString(s) > max
}
