package totpregistration_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
)

var (
	now    = time.Date(2026, 12, 25, 10, 0, 15, 0, time.UTC)
	period = time.Duration(totp.PeriodSeconds) * time.Second
)

// fixedSecret keeps the VerifyCode tests deterministic: with a random secret,
// codes of different steps can collide and make a test fail by chance.
var fixedSecret = func() totp.Secret {
	s, err := totp.NewSecret([]byte("12345678901234567890"))
	if err != nil {
		panic(err)
	}
	return s
}()

type fixture struct {
	userID    uuid.UUID
	sessionID uuid.UUID
	cipher    twofactortest.Cipher
	hasher    twofactortest.Hasher
}

func newFixture() fixture {
	return fixture{
		userID:    uuid.New(),
		sessionID: uuid.New(),
		cipher:    twofactortest.Cipher{Current: 1},
		hasher:    twofactortest.Hasher{Current: 1},
	}
}

// restoreWithFixedSecret builds a registration whose secret is fixedSecret,
// created at createdAt.
func (f fixture) restoreWithFixedSecret(
	t *testing.T,
	createdAt time.Time,
) totpregistration.TotpRegistration {
	t.Helper()
	enc, kv, err := f.cipher.Encrypt(f.userID, fixedSecret)
	if err != nil {
		t.Fatal(err)
	}
	r, err := totpregistration.Restore(totpregistration.RestoreParams{
		UserID:          f.userID,
		EncryptedSecret: enc,
		KeyVersion:      kv,
		SessionID:       f.sessionID,
		ExpiresAt:       createdAt.Add(10 * time.Minute),
		CreatedAt:       createdAt,
	})
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	return r
}

func codeAt(t *testing.T, s totp.Secret, at time.Time) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(s.Base32(), at, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func assertDomainCode(t *testing.T, err error, want string) {
	t.Helper()
	var de *domain.DomainError
	if !errors.As(err, &de) || de.Code() != want {
		t.Fatalf("error = %v, want domain error %s", err, want)
	}
}

// --- Start ---

func TestStart_setsFieldsAndExpiresTenMinutesLater(t *testing.T) {
	f := newFixture()

	r, secret, err := totpregistration.Start(totpregistration.StartParams{
		UserID:    f.userID,
		SessionID: f.sessionID,
		Now:       now,
	}, f.cipher)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	if r.UserID() != f.userID {
		t.Errorf("UserID() = %v, want %v", r.UserID(), f.userID)
	}
	if r.SessionID() != f.sessionID {
		t.Errorf("SessionID() = %v, want %v", r.SessionID(), f.sessionID)
	}
	if !r.CreatedAt().Equal(now) {
		t.Errorf("CreatedAt() = %v, want %v", r.CreatedAt(), now)
	}
	if want := now.Add(10 * time.Minute); !r.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt() = %v, want %v", r.ExpiresAt(), want)
	}
	if r.KeyVersion() != f.cipher.Current {
		t.Errorf("KeyVersion() = %d, want %d", r.KeyVersion(), f.cipher.Current)
	}
	decrypted, err := f.cipher.Decrypt(f.userID, r.EncryptedSecret(), r.KeyVersion())
	if err != nil {
		t.Fatalf("EncryptedSecret() does not decrypt for the user: %v", err)
	}
	if decrypted.Base32() != secret.Base32() {
		t.Error("EncryptedSecret() does not hold the returned secret")
	}
}

func TestStart_generatesDifferentSecretsEachCall(t *testing.T) {
	f := newFixture()
	p := totpregistration.StartParams{UserID: f.userID, SessionID: f.sessionID, Now: now}

	_, first, err := totpregistration.Start(p, f.cipher)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := totpregistration.Start(p, f.cipher)
	if err != nil {
		t.Fatal(err)
	}
	if first.Base32() == second.Base32() {
		t.Fatal("expected two started registrations to have different secrets")
	}
}

// --- Restore ---

func validRestoreParams(t *testing.T, f fixture) totpregistration.RestoreParams {
	t.Helper()
	enc, kv, err := f.cipher.Encrypt(f.userID, fixedSecret)
	if err != nil {
		t.Fatal(err)
	}
	return totpregistration.RestoreParams{
		UserID:          f.userID,
		EncryptedSecret: enc,
		KeyVersion:      kv,
		SessionID:       f.sessionID,
		ExpiresAt:       now.Add(10 * time.Minute),
		CreatedAt:       now,
	}
}

func TestRestore_returnsAccessibleFields(t *testing.T) {
	f := newFixture()
	p := validRestoreParams(t, f)

	r, err := totpregistration.Restore(p)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	if r.UserID() != p.UserID {
		t.Errorf("UserID() = %v, want %v", r.UserID(), p.UserID)
	}
	if string(r.EncryptedSecret().Bytes()) != string(p.EncryptedSecret.Bytes()) {
		t.Error("EncryptedSecret() differs from the restored value")
	}
	if r.KeyVersion() != p.KeyVersion {
		t.Errorf("KeyVersion() = %d, want %d", r.KeyVersion(), p.KeyVersion)
	}
	if r.SessionID() != p.SessionID {
		t.Errorf("SessionID() = %v, want %v", r.SessionID(), p.SessionID)
	}
	if !r.ExpiresAt().Equal(p.ExpiresAt) {
		t.Errorf("ExpiresAt() = %v, want %v", r.ExpiresAt(), p.ExpiresAt)
	}
	if !r.CreatedAt().Equal(p.CreatedAt) {
		t.Errorf("CreatedAt() = %v, want %v", r.CreatedAt(), p.CreatedAt)
	}
}

// A stored row breaking the invariant is data corruption, not bad client
// input, so it must not be a ValidationError or DomainError that handlers map
// to 4xx.
func TestRestore_rejectsBrokenInvariantsAsInternalError(t *testing.T) {
	tests := []struct {
		name   string
		modify func(p *totpregistration.RestoreParams)
	}{
		{
			name:   "expires at created at",
			modify: func(p *totpregistration.RestoreParams) { p.ExpiresAt = p.CreatedAt },
		},
		{
			name: "expires before created at",
			modify: func(p *totpregistration.RestoreParams) {
				p.ExpiresAt = p.CreatedAt.Add(-time.Minute)
			},
		},
		{
			name:   "empty encrypted secret",
			modify: func(p *totpregistration.RestoreParams) { p.EncryptedSecret = totp.EncryptedSecret{} },
		},
		{
			name:   "key version zero",
			modify: func(p *totpregistration.RestoreParams) { p.KeyVersion = 0 },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture()
			p := validRestoreParams(t, f)
			tt.modify(&p)

			_, err := totpregistration.Restore(p)

			if err == nil {
				t.Fatal("Restore() error = nil, want an error")
			}
			if _, ok := errors.AsType[*domain.ValidationError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.ValidationError", err)
			}
			if _, ok := errors.AsType[*domain.DomainError](err); ok {
				t.Errorf("Restore() error = %v, must not be a *domain.DomainError", err)
			}
			if !strings.Contains(err.Error(), f.userID.String()) {
				t.Errorf("error message %q should contain the user ID for diagnosis", err.Error())
			}
		})
	}
}

// --- IsExpired / CheckConfirmable ---

func TestIsExpired(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	expiresAt := now.Add(10 * time.Minute)

	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "before expiry", now: expiresAt.Add(-time.Nanosecond), want: false},
		{name: "exactly ten minutes", now: expiresAt, want: true},
		{name: "after expiry", now: expiresAt.Add(time.Nanosecond), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.IsExpired(tt.now); got != tt.want {
				t.Errorf("IsExpired(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestCheckConfirmable(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	expiresAt := now.Add(10 * time.Minute)

	tests := []struct {
		name      string
		sessionID uuid.UUID
		now       time.Time
		wantCode  string
	}{
		{name: "same session before expiry", sessionID: f.sessionID, now: expiresAt.Add(-time.Nanosecond)},
		{
			name:      "same session at expiry",
			sessionID: f.sessionID,
			now:       expiresAt,
			wantCode:  totpregistration.CodeTotpRegistrationExpired,
		},
		{
			name:      "other session",
			sessionID: uuid.New(),
			now:       now,
			wantCode:  totpregistration.CodeTotpRegistrationSessionMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := r.CheckConfirmable(tt.sessionID, tt.now)
			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("CheckConfirmable() error = %v, want nil", err)
				}
				return
			}
			assertDomainCode(t, err, tt.wantCode)
		})
	}
}

// --- VerifyCode ---

func TestVerifyCode_acceptsCurrentAndAdjacentStepsAndReturnsStep(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)

	for _, offset := range []int{-1, 0, 1} {
		t.Run(fmt.Sprintf("offset %d", offset), func(t *testing.T) {
			at := now.Add(time.Duration(offset) * period)

			step, err := r.VerifyCode(f.cipher, codeAt(t, fixedSecret, at), now)
			if err != nil {
				t.Fatalf("VerifyCode() error = %v", err)
			}
			if want := totp.TimeStepAt(at); step != want {
				t.Errorf("VerifyCode() step = %d, want %d", step, want)
			}
		})
	}
}

func TestVerifyCode_rejectsTwoStepsAwayAndMalformedCodes(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)

	codes := map[string]string{
		"two steps before": codeAt(t, fixedSecret, now.Add(-2*period)),
		"two steps after":  codeAt(t, fixedSecret, now.Add(2*period)),
		"empty":            "",
		"five digits":      "12345",
		"letters":          "abcdef",
	}
	for name, code := range codes {
		t.Run(name, func(t *testing.T) {
			_, err := r.VerifyCode(f.cipher, code, now)
			assertDomainCode(t, err, twofactorcredential.CodeTotpCodeMismatch)
		})
	}
}

func TestVerifyCode_returnsNonDomainErrorWhenDecryptFails(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	broken := brokenCipher{twofactortest.Cipher{Current: 2}}

	_, err := r.VerifyCode(broken, codeAt(t, fixedSecret, now), now)

	if err == nil {
		t.Fatal("VerifyCode() error = nil, want an error")
	}
	if _, ok := errors.AsType[*domain.DomainError](err); ok {
		t.Errorf("VerifyCode() error = %v, must not be a *domain.DomainError", err)
	}
}

// brokenCipher decrypts with its own key version instead of the stored one.
type brokenCipher struct {
	twofactortest.Cipher
}

func (b brokenCipher) Decrypt(
	userID uuid.UUID,
	encrypted totp.EncryptedSecret,
	_ totp.KeyVersion,
) (totp.Secret, error) {
	return b.Cipher.Decrypt(userID, encrypted, b.Current)
}

// --- Confirm ---

func confirmParams(f fixture, code string) totpregistration.ConfirmParams {
	return totpregistration.ConfirmParams{SessionID: f.sessionID, PlainCode: code, Now: now}
}

func TestConfirm_createsCredentialFromRegistration(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	code := codeAt(t, fixedSecret, now)

	c, codes, err := r.Confirm(confirmParams(f, code), f.cipher, f.hasher)
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}

	if c.UserID() != f.userID {
		t.Errorf("UserID() = %v, want %v", c.UserID(), f.userID)
	}
	if string(c.EncryptedSecret().Bytes()) != string(r.EncryptedSecret().Bytes()) {
		t.Error("EncryptedSecret() differs from the registration's")
	}
	if c.KeyVersion() != r.KeyVersion() {
		t.Errorf("KeyVersion() = %d, want %d", c.KeyVersion(), r.KeyVersion())
	}
	if want := totp.TimeStepAt(now); c.LastUsedTimeStep() != want {
		t.Errorf("LastUsedTimeStep() = %d, want %d", c.LastUsedTimeStep(), want)
	}
	if !c.EnabledAt().Equal(now) {
		t.Errorf("EnabledAt() = %v, want %v", c.EnabledAt(), now)
	}
	if len(codes) != twofactorcredential.RecoveryCodeCount {
		t.Errorf("len(codes) = %d, want %d", len(codes), twofactorcredential.RecoveryCodeCount)
	}
	if len(c.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount {
		t.Errorf(
			"len(RecoveryCodes()) = %d, want %d",
			len(c.RecoveryCodes()),
			twofactorcredential.RecoveryCodeCount,
		)
	}
	// The confirming code must not be accepted again for sign-in (SPEC-016).
	if _, err := c.VerifyCode(f.cipher, code, now); err == nil {
		t.Error("credential accepted the code that confirmed the registration")
	}
}

func TestConfirm_reencryptsWithNewestKeyVersion(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	newer := twofactortest.Cipher{Current: 2}

	c, _, err := r.Confirm(confirmParams(f, codeAt(t, fixedSecret, now)), newer, f.hasher)
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}

	if c.KeyVersion() != 2 {
		t.Errorf("KeyVersion() = %d, want 2", c.KeyVersion())
	}
	decrypted, err := newer.Decrypt(f.userID, c.EncryptedSecret(), c.KeyVersion())
	if err != nil {
		t.Fatalf("EncryptedSecret() does not decrypt with the newest key: %v", err)
	}
	if decrypted.Base32() != fixedSecret.Base32() {
		t.Error("re-encrypted secret differs from the registration's")
	}
}

func TestConfirm_rejectsUnconfirmableRegistrationsAndWrongCodes(t *testing.T) {
	f := newFixture()
	r := f.restoreWithFixedSecret(t, now)
	code := codeAt(t, fixedSecret, now)

	tests := []struct {
		name     string
		params   totpregistration.ConfirmParams
		wantCode string
	}{
		{
			name:     "other session",
			params:   totpregistration.ConfirmParams{SessionID: uuid.New(), PlainCode: code, Now: now},
			wantCode: totpregistration.CodeTotpRegistrationSessionMismatch,
		},
		{
			name: "expired",
			params: totpregistration.ConfirmParams{
				SessionID: f.sessionID,
				PlainCode: codeAt(t, fixedSecret, now.Add(10*time.Minute)),
				Now:       now.Add(10 * time.Minute),
			},
			wantCode: totpregistration.CodeTotpRegistrationExpired,
		},
		{
			name:     "wrong code",
			params:   confirmParams(f, codeAt(t, fixedSecret, now.Add(2*period))),
			wantCode: twofactorcredential.CodeTotpCodeMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := r.Confirm(tt.params, f.cipher, f.hasher)
			assertDomainCode(t, err, tt.wantCode)
		})
	}
}

// --- errors ---

func TestErrors_haveStableCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{err: totpregistration.ErrTotpRegistrationNotFound, code: "TOTP_REGISTRATION_NOT_FOUND"},
		{err: totpregistration.ErrTotpRegistrationExpired, code: "TOTP_REGISTRATION_EXPIRED"},
		{
			err:  totpregistration.ErrTotpRegistrationSessionMismatch,
			code: "TOTP_REGISTRATION_SESSION_MISMATCH",
		},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			assertDomainCode(t, tt.err, tt.code)
		})
	}
}
