package emailnotification

import "errors"

// EmailKind identifies which EmailTemplate a notification uses. Constants for
// each shipped kind are declared below, one per spec that introduced them
// (ADR-019). The package only rejects the empty kind; TemplateRegistry
// rejects kinds that have no template.
type EmailKind string

// Email kind constants defined per SPEC-011.
const (
	EmailKindAccountLocked EmailKind = "account_locked"
	EmailKindPasswordReset EmailKind = "password_reset"
)

var errEmptyEmailKind = errors.New("email kind must not be empty")

func NewEmailKind(s string) (EmailKind, error) {
	if s == "" {
		return "", errEmptyEmailKind
	}
	return EmailKind(s), nil
}
