package user

import (
	"fmt"
	"strings"

	"github.com/Haya372/ai-trial/backend/domain"
)

const (
	CodeDisplayNameTooLong = "TOO_LONG"
	maxDisplayNameLength   = 50
)

var ErrDisplayNameTooLong = domain.NewDomainError(
	CodeDisplayNameTooLong, "Display name must be at most 50 characters")

func NewDisplayName(s string) (string, error) {
	if len([]rune(s)) > maxDisplayNameLength {
		return "", fmt.Errorf("%w", ErrDisplayNameTooLong)
	}
	return s, nil
}

// DisplayNameFromIdP derives a display name from the IdP's name claim and the
// account's email. The trimmed name is used when it is non-empty and at most
// 50 runes; otherwise the local part of the email is used. When the local part
// exceeds 50 runes it is truncated to 50 (SPEC-012).
func DisplayNameFromIdP(name string, email string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed != "" && len([]rune(trimmed)) <= maxDisplayNameLength {
		return trimmed
	}
	at := strings.IndexByte(email, '@')
	local := email
	if at >= 0 {
		local = email[:at]
	}
	runes := []rune(local)
	if len(runes) > maxDisplayNameLength {
		return string(runes[:maxDisplayNameLength])
	}
	return local
}
