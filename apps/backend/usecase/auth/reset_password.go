package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type ResetPasswordInput struct {
	Token    string
	Password string
}

type ResetPasswordCommand struct {
	userRepo      user.Repository
	tokenRepo     passwordresettoken.Repository
	sessionRepo   session.Repository
	changeRepo    emailchangerequest.Repository
	challengeRepo twofactorchallenge.Repository
	tx            usecase.TransactionManager
	clock         usecase.Clock
}

func NewResetPasswordCommand(
	ur user.Repository,
	tr passwordresettoken.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *ResetPasswordCommand {
	return &ResetPasswordCommand{
		userRepo: ur, tokenRepo: tr, sessionRepo: sr, changeRepo: cr, challengeRepo: chr, tx: tx, clock: clock,
	}
}

// Execute validates the password before looking at the token, so a malformed
// password never consumes the reset link (SPEC-011). Errors never carry the
// token or its hash (data-handling-guidelines).
func (c *ResetPasswordCommand) Execute(ctx context.Context, in ResetPasswordInput) error {
	if err := user.ValidatePassword(in.Password); err != nil {
		return &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail(fieldPassword, err)}}
	}
	if in.Token == "" {
		return &domain.ValidationError{}
	}

	hash := passwordresettoken.NewToken(in.Token).Hash()
	// The lookup happens before BEGIN only to learn the user ID: the users row
	// must be locked before the token row (SPEC-011).
	found, err := c.tokenRepo.FindByTokenHash(ctx, hash)
	if err != nil {
		return fmt.Errorf("find password reset token: %w", err)
	}
	if found.IsExpired(c.clock.Now()) {
		return fmt.Errorf("check password reset token %s: %w", found.ID(), passwordresettoken.ErrPasswordResetTokenExpired)
	}

	// bcrypt runs before taking row locks so the locks are held briefly.
	password, err := user.NewPassword(in.Password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		return c.reset(ctx, found.UserID(), hash, password)
	})
}

func (c *ResetPasswordCommand) reset(
	ctx context.Context, userID uuid.UUID, hash passwordresettoken.TokenHash, password user.Password,
) error {
	u, err := c.userRepo.FindByIDForUpdate(ctx, userID)
	if errors.Is(err, user.ErrUserNotFound) {
		// A deleted user is reported like an invalid link (SPEC-011).
		return fmt.Errorf("lock user %s: %w", userID, passwordresettoken.ErrPasswordResetTokenNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}

	// Re-reading under the lock makes a concurrent reset with the same token
	// see the row already deleted.
	token, err := c.tokenRepo.FindByTokenHashForUpdate(ctx, hash)
	if err != nil {
		return fmt.Errorf("lock password reset token: %w", err)
	}
	if token.IsExpired(c.clock.Now()) {
		return fmt.Errorf("check password reset token %s: %w", token.ID(), passwordresettoken.ErrPasswordResetTokenExpired)
	}

	if err := c.userRepo.Update(ctx, u.ResetPassword(password)); err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if err := c.sessionRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete sessions: %w", err)
	}
	// An unused email change link must not outlive a password reset that may
	// be recovering a hijacked account (SPEC-014).
	if err := c.changeRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete email change request: %w", err)
	}
	// A challenge issued with the old password must not let its holder finish
	// signing in (SPEC-016).
	if err := c.challengeRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete two-factor challenges: %w", err)
	}
	if err := c.tokenRepo.Delete(ctx, token.ID()); err != nil {
		return fmt.Errorf("delete password reset token: %w", err)
	}
	return nil
}
