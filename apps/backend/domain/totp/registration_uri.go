package totp

import (
	"fmt"
	"net/url"
)

// issuerEscaped is "AI Trial" escaped as the URI format of SPEC-016 writes it.
const issuerEscaped = "AI%20Trial"

// RegistrationURI is the otpauth URI an authenticator app reads from the QR
// code. It contains the secret, so formatting it with fmt prints Redacted
// (data-handling-guidelines).
type RegistrationURI struct {
	v string
}

// NewRegistrationURI builds the URI of SPEC-016 for accountName, the user's
// email address. PathEscape keeps '@' readable in the app's account name,
// while escaping the characters that would end the label.
func NewRegistrationURI(secret Secret, accountName string) RegistrationURI {
	return RegistrationURI{v: fmt.Sprintf(
		"otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d",
		issuerEscaped, url.PathEscape(accountName), secret.Base32(), issuerEscaped, Digits, PeriodSeconds,
	)}
}

// Value returns the URI itself, for the response that shows it.
func (u RegistrationURI) Value() string { return u.v }

func (RegistrationURI) String() string { return Redacted }

// Format prints the placeholder for every verb, for the reason Secret.Format
// gives.
func (RegistrationURI) Format(f fmt.State, _ rune) {
	// fmt.State writes to fmt's in-memory buffer, which never fails, and
	// Format has no way to report an error anyway.
	if _, err := f.Write([]byte(Redacted)); err != nil {
		return
	}
}
