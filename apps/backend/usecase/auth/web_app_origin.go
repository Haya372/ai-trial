package auth

import (
	"errors"
	"net/url"
	"strings"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
)

// ErrInvalidWebAppOrigin never quotes the rejected value, so a mistyped
// secret pasted into WEB_APP_ORIGIN does not reach the startup log.
var ErrInvalidWebAppOrigin = errors.New(
	"invalid WEB_APP_ORIGIN: must be an http or https origin with no userinfo, path, query, fragment or trailing slash",
)

// WebAppOrigin is the web app's origin (scheme, host and optional port) that
// links in emails are built on.
type WebAppOrigin struct {
	origin string
}

// NewWebAppOrigin accepts only a bare origin so that appending a path always
// yields the intended URL (SPEC-011).
func NewWebAppOrigin(raw string) (WebAppOrigin, error) {
	if strings.Contains(raw, "#") {
		return WebAppOrigin{}, ErrInvalidWebAppOrigin
	}
	u, err := url.Parse(raw)
	if err != nil {
		return WebAppOrigin{}, ErrInvalidWebAppOrigin
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery {
		return WebAppOrigin{}, ErrInvalidWebAppOrigin
	}
	return WebAppOrigin{origin: raw}, nil
}

// ResetRequestURL is the password reset request page linked from the
// account lock email.
func (o WebAppOrigin) ResetRequestURL() string {
	return o.origin + "/password-reset/request"
}

// ResetURL is the password reset page with the plaintext token in the
// fragment, which browsers do not send to servers or put in Referer
// (SPEC-011). The result must not be logged.
func (o WebAppOrigin) ResetURL(token passwordresettoken.Token) string {
	return o.origin + "/password-reset#token=" + token.String()
}

// EmailChangeURL is the email change page with the plaintext token in the
// fragment, for the same reason as ResetURL (SPEC-014). The result must not
// be logged.
func (o WebAppOrigin) EmailChangeURL(token emailchangerequest.Token) string {
	return o.origin + "/email-change#token=" + token.String()
}
