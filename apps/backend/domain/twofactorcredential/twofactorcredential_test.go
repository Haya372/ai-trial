package twofactorcredential_test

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
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
)

var (
	now    = time.Date(2026, 12, 24, 10, 0, 15, 0, time.UTC)
	period = time.Duration(totp.PeriodSeconds) * time.Second
)

const crockford = "0123456789abcdefghjkmnpqrstvwxyz"

type fixture struct {
	userID uuid.UUID
	secret totp.Secret
	cipher twofactortest.Cipher
	hasher twofactortest.Hasher
}

// fixedSecret keeps the VerifyCode tests deterministic: with a random secret,
// codes of different steps can collide and make a test fail by chance.
var fixedSecret = func() totp.Secret {
	s, err := totp.NewSecret([]byte("12345678901234567890"))
	if err != nil {
		panic(err)
	}
	return s
}()

func newFixture(t *testing.T) fixture {
	t.Helper()
	windowCodes(t, fixedSecret)
	return fixture{
		userID: uuid.New(),
		secret: fixedSecret,
		cipher: twofactortest.Cipher{Current: 1},
		hasher: twofactortest.Hasher{Current: 1},
	}
}

func (f fixture) enable(
	t *testing.T,
	lastUsed int64,
) (twofactorcredential.TwoFactorCredential, []twofactorcredential.PlainRecoveryCode) {
	t.Helper()
	enc, kv, err := f.cipher.Encrypt(f.userID, f.secret)
	if err != nil {
		t.Fatal(err)
	}
	c, codes, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID:           f.userID,
		EncryptedSecret:  enc,
		KeyVersion:       kv,
		LastUsedTimeStep: lastUsed,
		Now:              now,
	}, f.hasher)
	if err != nil {
		t.Fatalf("Enable() error = %v", err)
	}
	return c, codes
}

// windowCodes returns the codes of the steps two before to two after now and
// fails the test unless they all differ, which the VerifyCode tests rely on.
func windowCodes(t *testing.T, s totp.Secret) map[string]bool {
	t.Helper()
	codes := map[string]bool{}
	for offset := -2; offset <= 2; offset++ {
		codes[codeAt(t, s, now.Add(time.Duration(offset)*period))] = true
	}
	if len(codes) != 5 {
		t.Fatalf("codes around now are not distinct: %v", codes)
	}
	return codes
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

// --- Enable ---

func TestEnable_setsFieldsAndIssuesRecoveryCodes(t *testing.T) {
	f := newFixture(t)
	lastUsed := totp.TimeStepAt(now)

	c, codes := f.enable(t, lastUsed)

	if c.UserID() != f.userID {
		t.Errorf("UserID() = %v, want %v", c.UserID(), f.userID)
	}
	if c.KeyVersion() != f.cipher.Current {
		t.Errorf("KeyVersion() = %d, want %d", c.KeyVersion(), f.cipher.Current)
	}
	if c.LastUsedTimeStep() != lastUsed {
		t.Errorf("LastUsedTimeStep() = %d, want %d", c.LastUsedTimeStep(), lastUsed)
	}
	if !c.EnabledAt().Equal(now) || !c.CreatedAt().Equal(now) {
		t.Errorf(
			"EnabledAt() = %v, CreatedAt() = %v, want both %v",
			c.EnabledAt(),
			c.CreatedAt(),
			now,
		)
	}
	if len(codes) != twofactorcredential.RecoveryCodeCount {
		t.Fatalf(
			"len(plain codes) = %d, want %d",
			len(codes),
			twofactorcredential.RecoveryCodeCount,
		)
	}
	if len(c.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount {
		t.Errorf(
			"len(RecoveryCodes()) = %d, want %d",
			len(c.RecoveryCodes()),
			twofactorcredential.RecoveryCodeCount,
		)
	}
	for i, rc := range c.RecoveryCodes() {
		if rc.KeyVersion() != f.hasher.Current {
			t.Errorf(
				"RecoveryCodes()[%d].KeyVersion() = %d, want %d",
				i,
				rc.KeyVersion(),
				f.hasher.Current,
			)
		}
		if !rc.CreatedAt().Equal(now) {
			t.Errorf("RecoveryCodes()[%d].CreatedAt() = %v, want %v", i, rc.CreatedAt(), now)
		}
	}
}

func TestEnable_rejectsBrokenInvariants(t *testing.T) {
	f := newFixture(t)
	enc, _, err := f.cipher.Encrypt(f.userID, f.secret)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		p    twofactorcredential.EnableParams
	}{
		{
			"empty encrypted secret",
			twofactorcredential.EnableParams{UserID: f.userID, KeyVersion: 1, Now: now},
		},
		{
			"zero key version",
			twofactorcredential.EnableParams{UserID: f.userID, EncryptedSecret: enc, Now: now},
		},
		{
			"negative last used step",
			twofactorcredential.EnableParams{
				UserID:           f.userID,
				EncryptedSecret:  enc,
				KeyVersion:       1,
				LastUsedTimeStep: -1,
				Now:              now,
			},
		},
	}
	for _, tt := range tests {
		if _, _, err := twofactorcredential.Enable(tt.p, f.hasher); err == nil {
			t.Errorf("%s: Enable() error = nil, want an error", tt.name)
		}
	}
}

// --- PlainRecoveryCode ---

func TestPlainRecoveryCodes_areCrockfordInGroupsOfFiveAndDistinct(t *testing.T) {
	f := newFixture(t)
	_, codes := f.enable(t, 0)

	seen := map[string]bool{}
	for _, code := range codes {
		d := code.Display()
		parts := strings.Split(d, "-")
		if len(parts) != 2 || len(parts[0]) != 5 || len(parts[1]) != 5 {
			t.Errorf("Display() = %q, want xxxxx-xxxxx", d)
		}
		for _, r := range parts[0] + parts[1] {
			if !strings.ContainsRune(crockford, r) {
				t.Errorf("Display() = %q contains %q, outside Crockford Base32", d, r)
			}
		}
		if seen[d] {
			t.Errorf("duplicate recovery code %q", d)
		}
		seen[d] = true
	}
}

func TestPlainRecoveryCode_formattingPrintsOnlyPlaceholder(t *testing.T) {
	f := newFixture(t)
	_, codes := f.enable(t, 0)

	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%o", "%x", "%X"} {
		for _, arg := range []any{codes[0], &codes[0]} {
			if got := fmt.Sprintf(verb, arg); got != "[REDACTED]" {
				t.Errorf("Sprintf(%q, %T) = %q, want [REDACTED]", verb, arg, got)
			}
		}
	}
}

// --- Restore ---

func validRestoreParams(t *testing.T, f fixture) twofactorcredential.RestoreParams {
	t.Helper()
	c, _ := f.enable(t, 5)
	return twofactorcredential.RestoreParams{
		UserID:           c.UserID(),
		EncryptedSecret:  c.EncryptedSecret(),
		KeyVersion:       c.KeyVersion(),
		LastUsedTimeStep: c.LastUsedTimeStep(),
		EnabledAt:        c.EnabledAt(),
		CreatedAt:        c.CreatedAt(),
		RecoveryCodes:    c.RecoveryCodes(),
	}
}

func TestRestore_acceptsValidParams(t *testing.T) {
	f := newFixture(t)
	p := validRestoreParams(t, f)
	p.RecoveryCodes = nil

	c, err := twofactorcredential.Restore(p)
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if c.LastUsedTimeStep() != 5 || len(c.RecoveryCodes()) != 0 {
		t.Errorf(
			"LastUsedTimeStep() = %d, len(RecoveryCodes()) = %d, want 5 and 0",
			c.LastUsedTimeStep(),
			len(c.RecoveryCodes()),
		)
	}
}

func recoveryCode(t *testing.T, hash string, version totp.KeyVersion) twofactorcredential.RecoveryCode {
	t.Helper()
	h, err := twofactorcredential.NewCodeHash(hash)
	if err != nil {
		t.Fatal(err)
	}
	return twofactorcredential.NewRecoveryCode(h, version, now)
}

func TestRestore_rejectsBrokenInvariants(t *testing.T) {
	f := newFixture(t)

	tests := []struct {
		name   string
		mutate func(*twofactorcredential.RestoreParams)
	}{
		{
			"empty encrypted secret",
			func(p *twofactorcredential.RestoreParams) { p.EncryptedSecret = totp.EncryptedSecret{} },
		},
		{"zero key version", func(p *twofactorcredential.RestoreParams) { p.KeyVersion = 0 }},
		{
			"negative last used step",
			func(p *twofactorcredential.RestoreParams) { p.LastUsedTimeStep = -1 },
		},
		{"more recovery codes than RecoveryCodeCount", func(p *twofactorcredential.RestoreParams) {
			p.RecoveryCodes = append(p.RecoveryCodes, recoveryCode(t, "extra", 1))
		}},
		{"recovery code with zero key version", func(p *twofactorcredential.RestoreParams) {
			p.RecoveryCodes[0] = recoveryCode(t, "zero-version", 0)
		}},
		{"duplicate recovery code hash", func(p *twofactorcredential.RestoreParams) {
			p.RecoveryCodes[1] = p.RecoveryCodes[0]
		}},
	}
	for _, tt := range tests {
		p := validRestoreParams(t, f)
		tt.mutate(&p)
		if _, err := twofactorcredential.Restore(p); err == nil {
			t.Errorf("%s: Restore() error = nil, want an error", tt.name)
		}
	}
}

func TestRecoveryCodes_returnsCopy(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)

	c.RecoveryCodes()[0] = twofactorcredential.RecoveryCode{}

	if c.RecoveryCodes()[0].Hash() == (twofactorcredential.CodeHash{}) {
		t.Error("mutating the returned slice changed the aggregate")
	}
}

// --- VerifyCode ---

func TestVerifyCode_acceptsCurrentAndAdjacentStepsAndRecordsStep(t *testing.T) {
	tests := []struct {
		name   string
		offset int64
	}{
		{"current step", 0},
		{"previous step", -1},
		{"next step", 1},
	}
	for _, tt := range tests {
		f := newFixture(t)
		c, _ := f.enable(t, 0)
		code := codeAt(t, f.secret, now.Add(time.Duration(tt.offset)*period))

		got, err := c.VerifyCode(f.cipher, code, now)
		if err != nil {
			t.Fatalf("%s: VerifyCode() error = %v", tt.name, err)
		}
		if want := totp.TimeStepAt(now) + tt.offset; got.LastUsedTimeStep() != want {
			t.Errorf("%s: LastUsedTimeStep() = %d, want %d", tt.name, got.LastUsedTimeStep(), want)
		}
		if c.LastUsedTimeStep() != 0 {
			t.Errorf(
				"%s: receiver LastUsedTimeStep() = %d, want it unchanged (0)",
				tt.name,
				c.LastUsedTimeStep(),
			)
		}
	}
}

func TestVerifyCode_rejectsTwoStepsAway(t *testing.T) {
	for _, offset := range []int64{-2, 2} {
		f := newFixture(t)
		c, _ := f.enable(t, 0)

		_, err := c.VerifyCode(f.cipher, codeAt(t, f.secret, now.Add(time.Duration(offset)*period)), now)

		assertDomainCode(t, err, twofactorcredential.CodeTotpCodeMismatch)
	}
}

func TestVerifyCode_rejectsReuseOfAcceptedStep(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)
	code := codeAt(t, f.secret, now)

	verified, err := c.VerifyCode(f.cipher, code, now)
	if err != nil {
		t.Fatalf("first VerifyCode() error = %v", err)
	}
	_, err = verified.VerifyCode(f.cipher, code, now)

	assertDomainCode(t, err, twofactorcredential.CodeTotpCodeMismatch)
}

func TestVerifyCode_rejectsStepBeforeLastUsed(t *testing.T) {
	f := newFixture(t)
	// The next step's code was already accepted, so the current one is older.
	c, _ := f.enable(t, totp.TimeStepAt(now)+1)

	_, err := c.VerifyCode(f.cipher, codeAt(t, f.secret, now), now)

	assertDomainCode(t, err, twofactorcredential.CodeTotpCodeMismatch)
}

func TestVerifyCode_rejectsMalformedAndWrongCodes(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)
	good := codeAt(t, f.secret, now)
	wrong := good[:5] + string(rune('0'+(good[5]-'0'+1)%10))
	if windowCodes(t, f.secret)[wrong] {
		t.Fatalf("wrong code %s equals a code around now", wrong)
	}

	for _, code := range []string{"", "12345", "abcdef", good + "0", wrong} {
		_, err := c.VerifyCode(f.cipher, code, now)
		if err == nil {
			t.Errorf("VerifyCode(%q) error = nil, want mismatch", code)
			continue
		}
		assertDomainCode(t, err, twofactorcredential.CodeTotpCodeMismatch)
	}
	if _, err := c.VerifyCode(f.cipher, " "+good+" ", now); err != nil {
		t.Errorf("VerifyCode(code with surrounding spaces) error = %v, want nil", err)
	}
}

func TestVerifyCode_keepsCiphertextWhenKeyVersionIsCurrent(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)

	got, err := c.VerifyCode(f.cipher, codeAt(t, f.secret, now), now)
	if err != nil {
		t.Fatal(err)
	}

	if got.KeyVersion() != c.KeyVersion() ||
		string(got.EncryptedSecret().Bytes()) != string(c.EncryptedSecret().Bytes()) {
		t.Error("VerifyCode() re-encrypted although the key version is current")
	}
}

func TestVerifyCode_reencryptsWithNewestKeyVersion(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)
	rotated := twofactortest.Cipher{Current: f.cipher.Current + 1}

	got, err := c.VerifyCode(rotated, codeAt(t, f.secret, now), now)
	if err != nil {
		t.Fatalf("VerifyCode() error = %v", err)
	}

	if got.KeyVersion() != rotated.Current {
		t.Errorf("KeyVersion() = %d, want %d", got.KeyVersion(), rotated.Current)
	}
	decrypted, err := rotated.Decrypt(f.userID, got.EncryptedSecret(), got.KeyVersion())
	if err != nil {
		t.Fatalf("decrypting the re-encrypted secret: %v", err)
	}
	if decrypted.Base32() != f.secret.Base32() {
		t.Error("re-encrypted secret differs from the original")
	}
}

func TestVerifyCode_returnsNonDomainErrorWhenDecryptFails(t *testing.T) {
	f := newFixture(t)
	c, _ := f.enable(t, 0)
	otherUser := newFixture(t)
	p := validRestoreParams(t, otherUser)
	p.EncryptedSecret = c.EncryptedSecret() // ciphertext bound to another user
	moved, err := twofactorcredential.Restore(p)
	if err != nil {
		t.Fatal(err)
	}

	_, err = moved.VerifyCode(f.cipher, codeAt(t, f.secret, now), now)

	var de *domain.DomainError
	if err == nil || errors.As(err, &de) {
		t.Errorf("error = %v, want a non-domain (internal) error", err)
	}
}

// --- ConsumeRecoveryCode ---

func TestConsumeRecoveryCode_removesMatchedCode(t *testing.T) {
	f := newFixture(t)
	c, codes := f.enable(t, 0)

	got, err := c.ConsumeRecoveryCode(f.hasher, codes[3].Display())
	if err != nil {
		t.Fatalf("ConsumeRecoveryCode() error = %v", err)
	}

	if want := twofactorcredential.RecoveryCodeCount - 1; got.Remaining != want ||
		len(got.Credential.RecoveryCodes()) != want {
		t.Errorf(
			"Remaining = %d, len(RecoveryCodes()) = %d, want both %d",
			got.Remaining,
			len(got.Credential.RecoveryCodes()),
			want,
		)
	}
	if got.Consumed != c.RecoveryCodes()[3] {
		t.Error("Consumed is not the matched recovery code")
	}
	for _, rc := range got.Credential.RecoveryCodes() {
		if rc == got.Consumed {
			t.Error("consumed code is still in the aggregate")
		}
	}
	if len(c.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount {
		t.Error("receiver was modified")
	}
}

func TestConsumeRecoveryCode_normalizesInput(t *testing.T) {
	f := newFixture(t)
	c, codes := f.enable(t, 0)
	d := codes[0].Display()
	compact := strings.ReplaceAll(d, "-", "")

	inputs := []string{
		"  " + strings.ToUpper(d) + "\t",
		compact,
		compact[:3] + " " + compact[3:7] + "-" + compact[7:],
	}
	for _, in := range inputs {
		if _, err := c.ConsumeRecoveryCode(f.hasher, in); err != nil {
			t.Errorf("ConsumeRecoveryCode(%q) error = %v, want a match", in, err)
		}
	}
}

func TestConsumeRecoveryCode_rejectsWrongLengthUnknownAndUsedCodes(t *testing.T) {
	f := newFixture(t)
	c, codes := f.enable(t, 0)
	compact := strings.ReplaceAll(codes[0].Display(), "-", "")
	used, err := c.ConsumeRecoveryCode(f.hasher, compact)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		cred twofactorcredential.TwoFactorCredential
		in   string
	}{
		{"empty", c, ""},
		{"too short", c, compact[:9]},
		{"too long", c, compact + "0"},
		{"unknown", c, "0000000000"},
		{"already used", used.Credential, compact},
	}
	for _, tt := range tests {
		_, err := tt.cred.ConsumeRecoveryCode(f.hasher, tt.in)
		if err == nil {
			t.Errorf("%s: error = nil, want mismatch", tt.name)
			continue
		}
		assertDomainCode(t, err, twofactorcredential.CodeRecoveryCodeMismatch)
	}
}

func TestConsumeRecoveryCode_matchesCodeHashedWithOlderKeyVersion(t *testing.T) {
	f := newFixture(t)
	c, codes := f.enable(t, 0)
	rotated := twofactortest.Hasher{Current: f.hasher.Current + 1}

	if _, err := c.ConsumeRecoveryCode(rotated, codes[0].Display()); err != nil {
		t.Errorf("ConsumeRecoveryCode() after key rotation error = %v, want a match", err)
	}
}

// --- ReissueRecoveryCodes ---

func TestReissueRecoveryCodes_replacesAllCodes(t *testing.T) {
	f := newFixture(t)
	c, oldCodes := f.enable(t, 0)
	partly, err := c.ConsumeRecoveryCode(f.hasher, oldCodes[0].Display())
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Hour)
	rotated := twofactortest.Hasher{Current: f.hasher.Current + 1}

	got, plain, err := partly.Credential.ReissueRecoveryCodes(rotated, later)
	if err != nil {
		t.Fatalf("ReissueRecoveryCodes() error = %v", err)
	}

	if len(plain) != twofactorcredential.RecoveryCodeCount ||
		len(got.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount {
		t.Fatalf(
			"len(plain) = %d, len(RecoveryCodes()) = %d, want both %d",
			len(plain),
			len(got.RecoveryCodes()),
			twofactorcredential.RecoveryCodeCount,
		)
	}
	for _, rc := range got.RecoveryCodes() {
		if rc.KeyVersion() != rotated.Current || !rc.CreatedAt().Equal(later) {
			t.Errorf(
				"recovery code KeyVersion() = %d, CreatedAt() = %v, want %d and %v",
				rc.KeyVersion(),
				rc.CreatedAt(),
				rotated.Current,
				later,
			)
		}
	}
	if _, err := got.ConsumeRecoveryCode(rotated, oldCodes[1].Display()); err == nil {
		t.Error("an old recovery code still matches after reissue")
	}
	if _, err := got.ConsumeRecoveryCode(rotated, plain[0].Display()); err != nil {
		t.Errorf("a reissued recovery code does not match: %v", err)
	}
	if len(partly.Credential.RecoveryCodes()) != twofactorcredential.RecoveryCodeCount-1 {
		t.Error("receiver was modified")
	}
}
