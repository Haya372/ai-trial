package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// CompleteTwoFactorLoginInput takes exactly one of Code and RecoveryCode; a
// blank value counts as not given.
type CompleteTwoFactorLoginInput struct {
	Token        twofactorchallenge.Token
	Code         *string
	RecoveryCode *string
}

// CompleteTwoFactorLoginOutput carries SecondFactor even with an error once
// the input is valid, so the metric can tell which factor was tried.
type CompleteTwoFactorLoginOutput struct {
	SecondFactor SecondFactor
	User         user.User
	SessionToken session.Token
	// RecoveryCodeRemaining is set only for a login with a recovery code
	// (SPEC-016).
	RecoveryCodeRemaining *int
}

type CompleteTwoFactorLoginDeps struct {
	Users         user.Repository
	Sessions      session.Repository
	Notifications emailnotification.Repository
	Credentials   twofactorcredential.Repository
	Challenges    twofactorchallenge.Repository
	Tx            usecase.TransactionManager
	Clock         usecase.Clock
	Templates     emailnotification.TemplateRegistry
	Origin        WebAppOrigin
	Cipher        totp.SecretCipher
	Hasher        twofactorcredential.RecoveryCodeHasher
}

type CompleteTwoFactorLoginCommand struct {
	d CompleteTwoFactorLoginDeps
}

func NewCompleteTwoFactorLoginCommand(d CompleteTwoFactorLoginDeps) *CompleteTwoFactorLoginCommand {
	return &CompleteTwoFactorLoginCommand{d: d}
}

type secondFactorAttempt struct {
	factor SecondFactor
	value  string
}

func (c *CompleteTwoFactorLoginCommand) Execute(
	ctx context.Context, in CompleteTwoFactorLoginInput,
) (CompleteTwoFactorLoginOutput, error) {
	attempt, err := parseSecondFactor(in)
	if err != nil {
		return CompleteTwoFactorLoginOutput{SecondFactor: SecondFactorUnknown}, err
	}
	out := CompleteTwoFactorLoginOutput{SecondFactor: attempt.factor}

	// The users row must be locked before the challenge row, so the user ID
	// is read without a lock first (SPEC-016).
	challenge, err := c.d.Challenges.FindByTokenHash(ctx, in.Token.Hash())
	if err != nil {
		return out, fmt.Errorf("find two-factor challenge: %w", err)
	}
	if challenge.IsExpired(c.d.Clock.Now()) {
		return out, twofactorchallenge.ErrTwoFactorChallengeExpired
	}

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var rejection error
	if err := c.d.Tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		rejection, txErr = c.judge(ctx, challenge, attempt, &out)
		return txErr
	}); err != nil {
		return out, err
	}
	return out, rejection
}

func parseSecondFactor(in CompleteTwoFactorLoginInput) (secondFactorAttempt, error) {
	code, recovery := given(in.Code), given(in.RecoveryCode)
	switch {
	case code != "" && recovery == "":
		return secondFactorAttempt{factor: SecondFactorAuthenticator, value: code}, nil
	case recovery != "" && code == "":
		return secondFactorAttempt{factor: SecondFactorRecoveryCode, value: recovery}, nil
	default:
		return secondFactorAttempt{}, &domain.ValidationError{Details: []domain.ValidationDetail{{
			Code: "REQUIRED", Message: "exactly one of code and recoveryCode is required",
		}}}
	}
}

func given(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// judge locks users, the challenge and the credential in that order, the
// order the other two-factor use cases take, so they cannot deadlock. It
// returns the rejection, then any failure that must roll back.
func (c *CompleteTwoFactorLoginCommand) judge(
	ctx context.Context,
	found twofactorchallenge.TwoFactorChallenge,
	attempt secondFactorAttempt,
	out *CompleteTwoFactorLoginOutput,
) (error, error) {
	current, cred, err := c.lock(ctx, found)
	if err != nil {
		return nil, err
	}

	now := c.d.Clock.Now()
	verified, verifyErr := c.verify(cred, attempt, now)
	if verifyErr != nil && !isSecondFactorMismatch(verifyErr) {
		// A failure of the cipher or the hasher is the server's, so it is not
		// counted against a user who may have typed the right code.
		return nil, verifyErr
	}
	// The code is still compared while locked, so the response time does
	// not tell the lock apart (SPEC-016, as SPEC-011).
	if current.IsLocked(now) {
		return ErrAccountLocked, nil
	}
	if verifyErr != nil {
		return verifyErr, c.recordFailure(ctx, current, now)
	}
	return nil, c.succeed(ctx, current, found.TokenHash(), attempt, verified, now, out)
}

// lock reports a deleted user, challenge or credential as a missing
// challenge: deleting the account, disabling two-factor authentication and
// changing the password all delete the challenges too, so the user has to
// start over from the password (SPEC-016).
func (c *CompleteTwoFactorLoginCommand) lock(
	ctx context.Context, found twofactorchallenge.TwoFactorChallenge,
) (user.User, twofactorcredential.TwoFactorCredential, error) {
	current, err := c.d.Users.FindByIDForUpdate(ctx, found.UserID())
	if errors.Is(err, user.ErrUserNotFound) {
		return nil, nil, fmt.Errorf("lock user: %w", twofactorchallenge.ErrTwoFactorChallengeNotFound)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("lock user: %w", err)
	}

	// Locking the challenge lets only one of concurrent submissions use it.
	challenge, err := c.d.Challenges.FindByTokenHashForUpdate(ctx, found.TokenHash())
	if err != nil {
		return nil, nil, fmt.Errorf("lock two-factor challenge: %w", err)
	}
	if challenge.IsExpired(c.d.Clock.Now()) {
		return nil, nil, fmt.Errorf("lock two-factor challenge: %w", twofactorchallenge.ErrTwoFactorChallengeExpired)
	}

	cred, err := c.d.Credentials.FindByUserIDForUpdate(ctx, current.ID())
	if errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled) {
		return nil, nil, fmt.Errorf("lock two-factor credential: %w", twofactorchallenge.ErrTwoFactorChallengeNotFound)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("lock two-factor credential: %w", err)
	}
	return current, cred, nil
}

type verifiedSecondFactor struct {
	credential  twofactorcredential.TwoFactorCredential
	consumption twofactorcredential.RecoveryCodeConsumption
}

func (c *CompleteTwoFactorLoginCommand) verify(
	cred twofactorcredential.TwoFactorCredential, attempt secondFactorAttempt, now time.Time,
) (verifiedSecondFactor, error) {
	if attempt.factor == SecondFactorAuthenticator {
		next, err := cred.VerifyCode(c.d.Cipher, attempt.value, now)
		if err != nil {
			return verifiedSecondFactor{}, fmt.Errorf("verify authenticator code: %w", err)
		}
		return verifiedSecondFactor{credential: next}, nil
	}
	consumption, err := cred.ConsumeRecoveryCode(c.d.Hasher, attempt.value)
	if err != nil {
		return verifiedSecondFactor{}, fmt.Errorf("verify recovery code: %w", err)
	}
	return verifiedSecondFactor{consumption: consumption}, nil
}

func isSecondFactorMismatch(err error) bool {
	return errors.Is(err, twofactorcredential.ErrTotpCodeMismatch) ||
		errors.Is(err, twofactorcredential.ErrRecoveryCodeMismatch)
}

// succeed records the used factor so it cannot be used again, clears the
// counted failures and starts the session in the caller's transaction.
func (c *CompleteTwoFactorLoginCommand) succeed(
	ctx context.Context,
	current user.User,
	challengeHash twofactorchallenge.TokenHash,
	attempt secondFactorAttempt,
	verified verifiedSecondFactor,
	now time.Time,
	out *CompleteTwoFactorLoginOutput,
) error {
	if attempt.factor == SecondFactorAuthenticator {
		if err := c.d.Credentials.UpdateVerification(ctx, verified.credential); err != nil {
			return fmt.Errorf("update two-factor verification: %w", err)
		}
	} else {
		if err := c.d.Credentials.DeleteRecoveryCode(ctx, current.ID(), verified.consumption.Consumed); err != nil {
			return fmt.Errorf("delete recovery code: %w", err)
		}
		remaining := verified.consumption.Remaining
		out.RecoveryCodeRemaining = &remaining
	}

	// With two-factor authentication the password step keeps the counted
	// failures, so they are cleared only here (SPEC-016).
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.d.Users.Update(ctx, current.ClearLoginFailures()); err != nil {
			return fmt.Errorf("clear login failures: %w", err)
		}
	}
	if err := c.d.Challenges.Delete(ctx, challengeHash); err != nil {
		return fmt.Errorf("delete two-factor challenge: %w", err)
	}

	token, err := session.GenerateToken()
	if err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	// Only the token's hash is stored (ADR-033).
	if _, err := c.d.Sessions.Create(
		ctx, current.ID(), token.Hash(), session.ExpiresAt(now), session.IssuedViaPassword,
	); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	out.User = current
	out.SessionToken = token
	return nil
}

func (c *CompleteTwoFactorLoginCommand) recordFailure(ctx context.Context, current user.User, now time.Time) error {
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
