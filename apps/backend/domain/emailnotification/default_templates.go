package emailnotification

import (
	_ "embed"
	"fmt"
)

// Parameter key constants for the default templates (SPEC-011).
// The names follow the spec's TemplateParams key table, not ADR-041's example.
const (
	ParamResetRequestURL = "resetRequestUrl"
	ParamResetURL        = "resetUrl"
)

// Parameter key constants for the default templates (SPEC-014).
const (
	ParamConfirmationURL = "confirmationUrl"
	ParamChangedAt       = "changedAt"
)

// The template texts live in separate files so that the Japanese copy stays
// out of Go source (gosmopolitan). Subject files must not end with a newline:
// NewEmailTemplate rejects subjects containing line breaks (ADR-041). Body
// files end with exactly one newline, which terminates the last line of the
// plain-text body.
var (
	//go:embed templates/account_locked_subject.txt
	accountLockedSubject string
	//go:embed templates/account_locked_body.txt
	accountLockedBody string
	//go:embed templates/password_reset_subject.txt
	passwordResetSubject string
	//go:embed templates/password_reset_body.txt
	passwordResetBody string
	//go:embed templates/email_change_confirmation_subject.txt
	emailChangeConfirmationSubject string
	//go:embed templates/email_change_confirmation_body.txt
	emailChangeConfirmationBody string
	//go:embed templates/email_change_notification_subject.txt
	emailChangeNotificationSubject string
	//go:embed templates/email_change_notification_body.txt
	emailChangeNotificationBody string
)

// NewDefaultTemplateRegistry builds the TemplateRegistry that ships with the
// application. Each template is validated at construction time so that a
// mistake in the template text fails at startup, not at send time (ADR-041).
func NewDefaultTemplateRegistry() (TemplateRegistry, error) {
	accountLockedTmpl, err := NewEmailTemplate(
		accountLockedSubject,
		accountLockedBody,
		[]string{ParamResetRequestURL},
	)
	if err != nil {
		return TemplateRegistry{}, fmt.Errorf("build account_locked template: %w", err)
	}

	passwordResetTmpl, err := NewEmailTemplate(
		passwordResetSubject,
		passwordResetBody,
		[]string{ParamResetURL},
	)
	if err != nil {
		return TemplateRegistry{}, fmt.Errorf("build password_reset template: %w", err)
	}

	emailChangeConfirmationTmpl, err := NewEmailTemplate(
		emailChangeConfirmationSubject,
		emailChangeConfirmationBody,
		[]string{ParamConfirmationURL},
	)
	if err != nil {
		return TemplateRegistry{}, fmt.Errorf("build email_change_confirmation template: %w", err)
	}

	emailChangeNotificationTmpl, err := NewEmailTemplate(
		emailChangeNotificationSubject,
		emailChangeNotificationBody,
		[]string{ParamChangedAt},
	)
	if err != nil {
		return TemplateRegistry{}, fmt.Errorf("build email_change_notification template: %w", err)
	}

	return NewTemplateRegistry(map[EmailKind]EmailTemplate{
		EmailKindAccountLocked:           accountLockedTmpl,
		EmailKindPasswordReset:           passwordResetTmpl,
		EmailKindEmailChangeConfirmation: emailChangeConfirmationTmpl,
		EmailKindEmailChangeNotification: emailChangeNotificationTmpl,
	}), nil
}
