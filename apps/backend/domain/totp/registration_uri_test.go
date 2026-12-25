package totp_test

import (
	"fmt"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

func TestNewRegistrationURI_followsSpecFormatAndEscapesAccountName(t *testing.T) {
	cases := map[string]struct {
		account string
		label   string
	}{
		"plain":          {"alice@example.com", "alice@example.com"},
		"reserved chars": {"a/b?c#d@example.com", "a%2Fb%3Fc%23d@example.com"},
		"space and plus": {"a b+c@example.com", "a%20b+c@example.com"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			want := "otpauth://totp/AI%20Trial:" + tc.label +
				"?secret=" + rfcSecret.Base32() +
				"&issuer=AI%20Trial&algorithm=SHA1&digits=6&period=30"

			if got := totp.NewRegistrationURI(rfcSecret, tc.account).Value(); got != want {
				t.Errorf("Value() = %q, want %q", got, want)
			}
		})
	}
}

func TestRegistrationURI_formattingPrintsOnlyPlaceholder(t *testing.T) {
	uri := totp.NewRegistrationURI(rfcSecret, "alice@example.com")
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
		for _, arg := range []any{uri, &uri} {
			if got := fmt.Sprintf(verb, arg); got != "[REDACTED]" {
				t.Errorf("Sprintf(%q, %T) = %q, want [REDACTED]", verb, arg, got)
			}
		}
	}
}
