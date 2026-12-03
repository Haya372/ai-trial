package user

import (
	"regexp"

	"github.com/Haya372/ai-trial/backend/domain"
)

type Email string

const CodeInvalidEmailFormat = "INVALID_FORMAT"

var (
	ErrInvalidEmail = domain.NewDomainError(CodeInvalidEmailFormat, "Invalid email format")
	emailRegex      = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
)

func NewEmail(s string) (Email, error) {
	if !emailRegex.MatchString(s) {
		// The input is left out because callers wrap and log this error
		// (data-handling-guidelines).
		return "", ErrInvalidEmail
	}
	return Email(s), nil
}
