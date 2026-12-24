package totp_test

import (
	"encoding/base32"
	"fmt"
	"testing"
	"time"

	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

// rfcSecret is the SHA-1 seed from RFC 6238 Appendix B.
var rfcSecret = mustSecret([]byte("12345678901234567890"))

func mustSecret(b []byte) totp.Secret {
	s, err := totp.NewSecret(b)
	if err != nil {
		panic(err)
	}
	return s
}

func TestGenerateSecret_returnsDistinctSecretsOfSecretLength(t *testing.T) {
	a, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret() error = %v", err)
	}
	b, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret() error = %v", err)
	}

	if got := len(a.Bytes()); got != totp.SecretLength {
		t.Errorf("len(Bytes()) = %d, want %d", got, totp.SecretLength)
	}
	if string(a.Bytes()) == string(b.Bytes()) {
		t.Error("two generated secrets are equal, want random values")
	}
}

func TestNewSecret_rejectsWrongLength(t *testing.T) {
	for _, n := range []int{0, totp.SecretLength - 1, totp.SecretLength + 1} {
		if _, err := totp.NewSecret(make([]byte, n)); err == nil {
			t.Errorf("NewSecret(%d bytes) error = nil, want an error", n)
		}
	}
}

func TestSecret_Bytes_returnsCopy(t *testing.T) {
	s := mustSecret([]byte("12345678901234567890"))

	s.Bytes()[0] = 'x'

	if got := s.Bytes()[0]; got != '1' {
		t.Errorf("Bytes()[0] = %q after mutating a returned slice, want '1'", got)
	}
}

func TestSecret_Base32_isUppercaseWithoutPadding(t *testing.T) {
	want := base32.StdEncoding.WithPadding(base32.NoPadding).
		EncodeToString([]byte("12345678901234567890"))

	if got := rfcSecret.Base32(); got != want {
		t.Errorf("Base32() = %q, want %q", got, want)
	}
}

func TestSecret_formattingPrintsOnlyPlaceholder(t *testing.T) {
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%o", "%x", "%X"} {
		for _, arg := range []any{rfcSecret, &rfcSecret} {
			if got := fmt.Sprintf(verb, arg); got != "[REDACTED]" {
				t.Errorf("Sprintf(%q, %T) = %q, want [REDACTED]", verb, arg, got)
			}
		}
	}
}

func TestNewEncryptedSecret_rejectsEmpty(t *testing.T) {
	if _, err := totp.NewEncryptedSecret(nil); err == nil {
		t.Error("NewEncryptedSecret(nil) error = nil, want an error")
	}
	if _, err := totp.NewEncryptedSecret([]byte{1}); err != nil {
		t.Errorf("NewEncryptedSecret([1]) error = %v, want nil", err)
	}
}

func TestNewKeyVersion_acceptsOnlyPositiveSmallint(t *testing.T) {
	tests := []struct {
		in      int
		wantErr bool
	}{
		{0, true},
		{-1, true},
		{1, false},
		{totp.MaxKeyVersion, false},
		{totp.MaxKeyVersion + 1, true},
	}
	for _, tt := range tests {
		_, err := totp.NewKeyVersion(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("NewKeyVersion(%d) error = %v, wantErr %v", tt.in, err, tt.wantErr)
		}
	}
}

func TestTimeStepAt_isUnixSecondsDividedByPeriod(t *testing.T) {
	now := time.Unix(59, 0)

	if got, want := totp.TimeStepAt(now), int64(59/totp.PeriodSeconds); got != want {
		t.Errorf("TimeStepAt(59s) = %d, want %d", got, want)
	}
}

// RFC 6238 Appendix B gives 8-digit codes; a 6-digit code is the last 6 digits.
func TestMatchTimeStep_rfc6238Vectors(t *testing.T) {
	tests := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, tt := range tests {
		now := time.Unix(tt.unix, 0)
		step, ok := totp.MatchTimeStep(rfcSecret, tt.code, now, 0)
		if !ok {
			t.Errorf("MatchTimeStep(%s at %d) ok = false, want true", tt.code, tt.unix)
			continue
		}
		if want := totp.TimeStepAt(now); step != want {
			t.Errorf("MatchTimeStep(%s at %d) step = %d, want %d", tt.code, tt.unix, step, want)
		}
	}
}

func TestMatchTimeStep_acceptsAdjacentStepsOnly(t *testing.T) {
	codeTime := time.Unix(1111111109, 0)
	codeStep := totp.TimeStepAt(codeTime)
	period := time.Duration(totp.PeriodSeconds) * time.Second

	tests := []struct {
		name   string
		now    time.Time
		wantOK bool
	}{
		{"same step", codeTime, true},
		{"one step later (code from T-1)", codeTime.Add(period), true},
		{"one step earlier (code from T+1)", codeTime.Add(-period), true},
		{"two steps later (code from T-2)", codeTime.Add(2 * period), false},
		{"two steps earlier (code from T+2)", codeTime.Add(-2 * period), false},
	}
	for _, tt := range tests {
		step, ok := totp.MatchTimeStep(rfcSecret, "081804", tt.now, 0)
		if ok != tt.wantOK {
			t.Errorf("%s: ok = %v, want %v", tt.name, ok, tt.wantOK)
			continue
		}
		if ok && step != codeStep {
			t.Errorf("%s: step = %d, want the code's step %d", tt.name, step, codeStep)
		}
	}
}

func TestMatchTimeStep_rejectsStepAtOrBeforeLastUsed(t *testing.T) {
	now := time.Unix(1111111109, 0)
	codeStep := totp.TimeStepAt(now)

	if _, ok := totp.MatchTimeStep(rfcSecret, "081804", now, codeStep); ok {
		t.Error("ok = true with lastUsed equal to the code's step, want false (reuse)")
	}
	if _, ok := totp.MatchTimeStep(rfcSecret, "081804", now, codeStep+1); ok {
		t.Error("ok = true with lastUsed after the code's step, want false")
	}
	if _, ok := totp.MatchTimeStep(rfcSecret, "081804", now, codeStep-1); !ok {
		t.Error("ok = false with lastUsed just before the code's step, want true")
	}
}

func TestMatchTimeStep_trimsSurroundingSpaceAndRejectsMalformed(t *testing.T) {
	now := time.Unix(1111111109, 0)

	if _, ok := totp.MatchTimeStep(rfcSecret, " 081804\t", now, 0); !ok {
		t.Error("ok = false for a correct code with surrounding spaces, want true")
	}
	for _, code := range []string{"", "81804", "0818040", "08 1804", "０８１８０４", "abcdef", "08180a"} {
		if _, ok := totp.MatchTimeStep(rfcSecret, code, now, 0); ok {
			t.Errorf("MatchTimeStep(%q) ok = true, want false", code)
		}
	}
}

func TestMatchTimeStep_rejectsWrongCode(t *testing.T) {
	if _, ok := totp.MatchTimeStep(rfcSecret, "000000", time.Unix(1111111109, 0), 0); ok {
		t.Error("ok = true for a wrong code, want false")
	}
}

func TestMatchTimeStep_rejectsZeroSecret(t *testing.T) {
	now := time.Unix(1111111109, 0)
	var empty totp.Secret
	code, err := pqtotp.GenerateCodeCustom("", now, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := totp.MatchTimeStep(empty, code, now, 0); ok {
		t.Error("ok = true for the code of an empty key, want false")
	}
}

// collidingSecret's codes for the steps before and at 1111111109 are both
// 279833; it was found by searching 20-byte secrets.
var collidingSecret = mustSecret(append(make([]byte, 16), 0x00, 0x2f, 0xfe, 0x5b))

func TestMatchTimeStep_returnsNewestMatchingStepSoTheCodeCannotBeReused(t *testing.T) {
	now := time.Unix(1111111109, 0)
	current := totp.TimeStepAt(now)

	step, ok := totp.MatchTimeStep(collidingSecret, "279833", now, 0)
	if !ok || step != current {
		t.Fatalf("MatchTimeStep() = %d, %v, want the current step %d", step, ok, current)
	}
	if _, ok := totp.MatchTimeStep(collidingSecret, "279833", now, step); ok {
		t.Error("the same code was accepted again within the same step")
	}
}
