package emailnotification

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeEmailTemplateNotRegistered = "EMAIL_TEMPLATE_NOT_REGISTERED"
	CodeInvalidTemplateParams      = "EMAIL_INVALID_TEMPLATE_PARAMS"
)

var (
	ErrEmailTemplateNotRegistered = domain.NewDomainError(
		CodeEmailTemplateNotRegistered, "email template is not registered for the kind",
	)
	// ErrInvalidTemplateParams is returned when the parameter keys do not
	// match the template's keys exactly (SPEC-010: missing or extra keys).
	ErrInvalidTemplateParams = domain.NewDomainError(
		CodeInvalidTemplateParams, "template params do not match the template keys",
	)
)
