package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// SecondFactor is what proved the second factor of a disablement, for the
// metric (SPEC-016).
type SecondFactor string

const (
	SecondFactorPasswordOnly  SecondFactor = "password_only"
	SecondFactorAuthenticator SecondFactor = "authenticator"
	SecondFactorRecoveryCode  SecondFactor = "recovery_code"
	SecondFactorUnknown       SecondFactor = "unknown"
)

// DisableTwoFactorInput carries the session of the request and its user as
// they were read before the row lock.
type DisableTwoFactorInput struct {
	User     user.User
	Session  session.Session
	Password string
	Code     string
}

type DisableTwoFactorDeps struct {
	Users         user.Repository
	Credentials   twofactorcredential.Repository
	Registrations totpregistration.Repository
	Challenges    twofactorchallenge.Repository
	Notifications emailnotification.Repository
	Tx            usecase.TransactionManager
	Clock         usecase.Clock
	Templates     emailnotification.TemplateRegistry
	Origin        WebAppOrigin
	Cipher        totp.SecretCipher
	Hasher        twofactorcredential.RecoveryCodeHasher
}

type DisableTwoFactorCommand struct {
	d DisableTwoFactorDeps
}

func NewDisableTwoFactorCommand(d DisableTwoFactorDeps) *DisableTwoFactorCommand {
	return &DisableTwoFactorCommand{d: d}
}

// Execute returns SecondFactorUnknown with any error.
func (c *DisableTwoFactorCommand) Execute(ctx context.Context, in DisableTwoFactorInput) (SecondFactor, error) {
	if in.Password == "" {
		return SecondFactorUnknown, &domain.ValidationError{}
	}
	// bcrypt runs before the row lock so the lock is held only briefly
	// (SPEC-016, as SPEC-011).
	matchErr := in.User.ComparePasswordOnce(in.Password)

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var factor SecondFactor
	var rejection error
	if err := c.d.Tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		factor, rejection, txErr = c.judge(ctx, in, matchErr)
		return txErr
	}); err != nil {
		return SecondFactorUnknown, err
	}
	if rejection != nil {
		return SecondFactorUnknown, rejection
	}
	return factor, nil
}

// judge decides on the rows it locks, so concurrent attempts on the same
// account serialize. It returns the rejection, then any failure that must
// roll back.
func (c *DisableTwoFactorCommand) judge(
	ctx context.Context, in DisableTwoFactorInput, matchErr error,
) (SecondFactor, error, error) {
	current, err := c.d.Users.FindByIDForUpdate(ctx, in.User.ID())
	if err != nil {
		return "", nil, fmt.Errorf("lock user: %w", err)
	}
	cred, err := c.d.Credentials.FindByUserIDForUpdate(ctx, current.ID())
	if err != nil {
		if errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
			return "", fmt.Errorf("lock two-factor credential: %w", err), nil
		}
		return "", nil, fmt.Errorf("lock two-factor credential: %w", err)
	}

	now := c.d.Clock.Now()
	switch user.JudgeLockedRow(current, in.User, now) {
	case user.LockedRowLocked:
		return "", ErrAccountLocked, nil
	case user.LockedRowPasswordChanged:
		return "", fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil
	case user.LockedRowAccepted:
	}

	if matchErr != nil {
		return c.reject(ctx, current, now, fmt.Errorf("compare password: %w", matchErr))
	}
	factor, codeErr := c.verifySecondFactor(in, cred, now)
	if codeErr != nil {
		return c.reject(ctx, current, now, codeErr)
	}
	return factor, nil, c.disable(ctx, current, now)
}

// reject counts only a wrong password or code. A failure of bcrypt, the
// cipher or the hasher is the server's, so it rolls back uncounted instead of
// locking a user who typed everything right (SPEC-016).
func (c *DisableTwoFactorCommand) reject(
	ctx context.Context, current user.User, now time.Time, err error,
) (SecondFactor, error, error) {
	if !errors.Is(err, user.ErrPasswordMismatch) &&
		!errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) &&
		!errors.Is(err, twofactorcredential.ErrRecoveryCodeMismatch) {
		return "", nil, err
	}
	return "", err, c.recordFailure(ctx, current, now)
}

// verifySecondFactor treats six digits as an authenticator code and anything
// else, even a missing code, as a recovery code, so the response never tells
// a malformed code from a wrong one (SPEC-016).
func (c *DisableTwoFactorCommand) verifySecondFactor(
	in DisableTwoFactorInput, cred twofactorcredential.TwoFactorCredential, now time.Time,
) (SecondFactor, error) {
	if in.Session.IssuedVia() == session.IssuedViaSSO {
		return SecondFactorPasswordOnly, nil
	}
	// The verified credential is not saved: it is deleted with the
	// disablement, so neither the used step nor the used recovery code needs
	// recording (SPEC-016).
	if code := stripCodeSeparators(in.Code); totp.IsSixDigits(code) {
		if _, err := cred.VerifyCode(c.d.Cipher, code, now); err != nil {
			return "", fmt.Errorf("verify authenticator code: %w", err)
		}
		return SecondFactorAuthenticator, nil
	}
	if _, err := cred.ConsumeRecoveryCode(c.d.Hasher, in.Code); err != nil {
		return "", fmt.Errorf("verify recovery code: %w", err)
	}
	return SecondFactorRecoveryCode, nil
}

// stripCodeSeparators removes whitespace and hyphens anywhere, because
// authenticator apps show a code as "123 456" and SPEC-016 accepts it so.
func stripCodeSeparators(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func (c *DisableTwoFactorCommand) disable(ctx context.Context, current user.User, now time.Time) error {
	if err := c.d.Credentials.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete two-factor credential: %w", err)
	}
	if err := c.d.Registrations.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete totp registration: %w", err)
	}
	if err := c.d.Challenges.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete two-factor challenges: %w", err)
	}
	if err := c.d.Users.Update(ctx, current.ClearLoginFailures()); err != nil {
		return fmt.Errorf("clear login failures: %w", err)
	}
	return requestEmail(ctx, c.d.Notifications, c.d.Templates, current, emailnotification.EmailKindTwoFactorDisabled,
		map[string]string{
			emailnotification.ParamDisabledAt:      now.In(jst).Format(changedAtLayout),
			emailnotification.ParamResetRequestURL: c.d.Origin.ResetRequestURL(),
		}, now)
}

func (c *DisableTwoFactorCommand) recordFailure(ctx context.Context, current user.User, now time.Time) error {
	next, locked := current.RecordLoginFailure(now)
	if err := c.d.Users.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, c.d.Notifications, c.d.Templates, current, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: c.d.Origin.ResetRequestURL()}, now)
}
