package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// ReissueRecoveryCodesInput carries the user as resolved by RequireAuth (before
// the row lock) and the credentials to verify.
type ReissueRecoveryCodesInput struct {
	User     user.User
	Password string
	Code     string
}

// ReissueRecoveryCodesOutput holds the plaintext recovery codes shown once.
type ReissueRecoveryCodesOutput struct {
	RecoveryCodes []tfc.PlainRecoveryCode
}

// ReissueRecoveryCodesCommand replaces every recovery code with new ones after
// verifying the password and the current TOTP code (SPEC-016).
type ReissueRecoveryCodesCommand struct {
	userRepo         user.Repository
	credentialRepo   tfc.Repository
	notificationRepo emailnotification.Repository
	tx               usecase.TransactionManager
	clock            usecase.Clock
	cipher           totp.SecretCipher
	hasher           tfc.RecoveryCodeHasher
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
}

func NewReissueRecoveryCodesCommand(
	ur user.Repository,
	cr tfc.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	cipher totp.SecretCipher,
	hasher tfc.RecoveryCodeHasher,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
) *ReissueRecoveryCodesCommand {
	return &ReissueRecoveryCodesCommand{
		userRepo: ur, credentialRepo: cr, notificationRepo: nr,
		tx: tx, clock: clock, cipher: cipher, hasher: hasher,
		templates: templates, origin: origin,
	}
}

// Execute reissues recovery codes if the password and TOTP code are correct.
func (c *ReissueRecoveryCodesCommand) Execute(
	ctx context.Context,
	in ReissueRecoveryCodesInput,
) (ReissueRecoveryCodesOutput, error) {
	if in.Password == "" || in.Code == "" {
		return ReissueRecoveryCodesOutput{}, &domain.ValidationError{}
	}

	// bcrypt runs before the row lock so the lock is held only briefly, and
	// before the two-factor check so both paths take as long (SPEC-016).
	matchErr := in.User.ComparePasswordOnce(in.Password)

	// A rejection is kept out of RunInTx's result because it must commit the
	// counted failure.
	var (
		rejection error
		plains    []tfc.PlainRecoveryCode
	)
	if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		rejection, plains, txErr = c.judge(ctx, in, matchErr)
		return txErr
	}); err != nil {
		return ReissueRecoveryCodesOutput{}, err
	}
	if rejection != nil {
		return ReissueRecoveryCodesOutput{}, rejection
	}
	return ReissueRecoveryCodesOutput{RecoveryCodes: plains}, nil
}

// judge runs inside the transaction. It returns the rejection, the plains
// (populated on success), and any rollback-worthy error.
func (c *ReissueRecoveryCodesCommand) judge(
	ctx context.Context,
	in ReissueRecoveryCodesInput,
	matchErr error,
) (error, []tfc.PlainRecoveryCode, error) {
	current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
	if err != nil {
		return nil, nil, fmt.Errorf("lock user: %w", err)
	}

	now := c.clock.Now()

	cred, err := c.credentialRepo.FindByUserIDForUpdate(ctx, in.User.ID())
	if err != nil {
		if errors.Is(err, tfc.ErrTwoFactorNotEnabled) {
			return tfc.ErrTwoFactorNotEnabled, nil, nil
		}
		return nil, nil, fmt.Errorf("lock credential: %w", err)
	}

	switch user.JudgeLockedRow(current, in.User, now) {
	case user.LockedRowLocked:
		return ErrAccountLocked, nil, nil
	case user.LockedRowPasswordChanged:
		return fmt.Errorf("compare password: %w", user.ErrPasswordMismatch), nil, nil
	case user.LockedRowAccepted:
	}

	return c.attemptReissue(ctx, current, cred, in, matchErr, now)
}

// attemptReissue handles the credential-verification and reissue steps,
// extracted from judge to keep its cyclomatic complexity below the project
// limit (cyclop, max 10).
func (c *ReissueRecoveryCodesCommand) attemptReissue(
	ctx context.Context,
	current user.User,
	cred tfc.TwoFactorCredential,
	in ReissueRecoveryCodesInput,
	matchErr error,
	now time.Time,
) (error, []tfc.PlainRecoveryCode, error) {
	if matchErr != nil {
		if err := c.recordFailure(ctx, current, now); err != nil {
			return nil, nil, err
		}
		return fmt.Errorf("compare password: %w", matchErr), nil, nil
	}

	verified, err := cred.VerifyCode(c.cipher, in.Code, now)
	if err != nil {
		if errors.Is(err, tfc.ErrTotpCodeMismatch) {
			if err := c.recordFailure(ctx, current, now); err != nil {
				return nil, nil, err
			}
			return tfc.ErrTotpCodeMismatch, nil, nil
		}
		return nil, nil, fmt.Errorf("verify TOTP code: %w", err)
	}

	plains, txErr := c.succeed(ctx, current, verified, now)
	return nil, plains, txErr
}

func (c *ReissueRecoveryCodesCommand) succeed(
	ctx context.Context,
	current user.User,
	verified tfc.TwoFactorCredential,
	now time.Time,
) ([]tfc.PlainRecoveryCode, error) {
	reissued, plains, err := verified.ReissueRecoveryCodes(c.hasher, now)
	if err != nil {
		return nil, fmt.Errorf("reissue recovery codes: %w", err)
	}
	if err := c.credentialRepo.UpdateVerification(ctx, reissued); err != nil {
		return nil, fmt.Errorf("update verification: %w", err)
	}
	if err := c.credentialRepo.ReplaceRecoveryCodes(ctx, reissued); err != nil {
		return nil, fmt.Errorf("replace recovery codes: %w", err)
	}
	if current.FailedLoginCount() != 0 || current.LockedUntil() != nil {
		if err := c.userRepo.Update(ctx, current.ClearLoginFailures()); err != nil {
			return nil, fmt.Errorf("clear login failures: %w", err)
		}
	}
	if err := requestEmail(ctx, c.notificationRepo, c.templates, current,
		emailnotification.EmailKindTwoFactorRecoveryCodesReissued,
		map[string]string{
			emailnotification.ParamReissuedAt:      now.In(jst).Format(changedAtLayout),
			emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL(),
		},
		now,
	); err != nil {
		return nil, err
	}
	return plains, nil
}

func (c *ReissueRecoveryCodesCommand) recordFailure(ctx context.Context, current user.User, now time.Time) error {
	next, locked := current.RecordLoginFailure(now)
	if err := c.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, c.notificationRepo, c.templates, current, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL()}, now)
}
