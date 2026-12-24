package session

import (
	"errors"
	"fmt"
)

// IssuedVia records how a session was issued. Disabling two-factor
// authentication accepts the password alone only for sso sessions
// (SPEC-016).
type IssuedVia string

const (
	IssuedViaPassword IssuedVia = "password"
	IssuedViaSSO      IssuedVia = "sso"
)

// errUnknownIssuedVia is not a DomainError: the value comes from storage or
// from the issuing use case, never from user input, so an unknown one means
// corrupted data or a bug.
var errUnknownIssuedVia = errors.New("unknown session issued_via")

func NewIssuedVia(s string) (IssuedVia, error) {
	switch v := IssuedVia(s); v {
	case IssuedViaPassword, IssuedViaSSO:
		return v, nil
	}
	return "", fmt.Errorf("%w: %q", errUnknownIssuedVia, s)
}
