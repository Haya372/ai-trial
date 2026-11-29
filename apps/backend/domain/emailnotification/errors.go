package emailnotification

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
)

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

// UnrestorableRecordError is returned by Repository.FindDueForUpdate when a
// pending notification row cannot be restored into the domain aggregate.
// It carries enough context to mark the row invalid_record without retrying,
// but deliberately keeps the recipient address and template params out of
// Error() (SPEC-010).
type UnrestorableRecordError struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Kind   string
	Err    error
}

func (e *UnrestorableRecordError) Error() string {
	return fmt.Sprintf("email notification %s is unrestorable: %v", e.ID, e.Err)
}

func (e *UnrestorableRecordError) Unwrap() error { return e.Err }
