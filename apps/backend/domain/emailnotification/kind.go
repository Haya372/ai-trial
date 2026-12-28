package emailnotification

import "errors"

// EmailKind identifies which EmailTemplate a notification uses. Constants for
// each shipped kind are declared below, one per spec that introduced them. The
// package only rejects the empty kind; TemplateRegistry rejects kinds that
// have no template.
type EmailKind string

const (
	EmailKindAccountLocked EmailKind = "account_locked"
	EmailKindPasswordReset EmailKind = "password_reset"
)

const (
	EmailKindEmailChangeConfirmation EmailKind = "email_change_confirmation"
	EmailKindEmailChangeNotification EmailKind = "email_change_notification"
)

const (
	EmailKindTwoFactorEnabled               EmailKind = "two_factor_enabled"
	EmailKindTwoFactorDisabled              EmailKind = "two_factor_disabled"
	EmailKindTwoFactorRecoveryCodesReissued EmailKind = "two_factor_recovery_codes_reissued"
)

var errEmptyEmailKind = errors.New("email kind must not be empty")

func NewEmailKind(s string) (EmailKind, error) {
	if s == "" {
		return "", errEmptyEmailKind
	}
	return EmailKind(s), nil
}

// AllowsExplicitRecipient reports whether the kind must be sent with
// NewToAddress instead of New. Only a kind that has to reach an address other
// than the registered one (the confirmation for a new address) returns true,
// so emails go to registered addresses by default.
func (k EmailKind) AllowsExplicitRecipient() bool {
	return k == EmailKindEmailChangeConfirmation
}
