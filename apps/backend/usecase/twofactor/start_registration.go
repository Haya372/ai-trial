// Package twofactor holds the use cases that enable, disable and manage
// two-factor authentication of the signed-in user (SPEC-016).
package twofactor

import (
	"context"
	"errors"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// StartRegistrationInput carries the session of the request and its user as
// they were read before the row lock.
type StartRegistrationInput struct {
	User    user.User
	Session session.Session
}

// StartRegistrationOutput holds the plaintext secret, which only this
// response returns (SPEC-016).
type StartRegistrationOutput struct {
	Secret          totp.Secret
	RegistrationURI totp.RegistrationURI
}

type StartRegistrationCommand struct {
	userRepo         user.Repository
	sessionRepo      session.Repository
	credentialRepo   twofactorcredential.Repository
	registrationRepo totpregistration.Repository
	cipher           totp.SecretCipher
	tx               usecase.TransactionManager
	clock            usecase.Clock
}

func NewStartRegistrationCommand(
	ur user.Repository,
	sr session.Repository,
	cr twofactorcredential.Repository,
	rr totpregistration.Repository,
	cipher totp.SecretCipher,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *StartRegistrationCommand {
	return &StartRegistrationCommand{
		userRepo: ur, sessionRepo: sr, credentialRepo: cr, registrationRepo: rr,
		cipher: cipher, tx: tx, clock: clock,
	}
}

// Execute judges the reauthentication first, as SPEC-014 does, and the rest
// under the users row lock that enabling also takes (SPEC-016), so a
// concurrent enable cannot slip in between the check and the save.
func (c *StartRegistrationCommand) Execute(
	ctx context.Context, in StartRegistrationInput,
) (StartRegistrationOutput, error) {
	now := c.clock.Now()
	if !in.Session.IsReauthenticated(now) {
		return StartRegistrationOutput{}, fmt.Errorf("check session %s: %w", in.Session.ID(), authuc.ErrReauthRequired)
	}

	var out StartRegistrationOutput
	err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		// The registration references the session, so the session is locked
		// against deletion: a logout, which does not take the users row lock,
		// would otherwise delete it before the save and fail the foreign key.
		// One already deleted is answered as signed out (SPEC-016).
		exists, err := c.sessionRepo.LockByID(ctx, in.Session.ID())
		if err != nil {
			return fmt.Errorf("check session: %w", err)
		}
		if !exists {
			return fmt.Errorf("check session %s: %w", in.Session.ID(), session.ErrSessionNotFound)
		}
		if !current.HasPassword() {
			return fmt.Errorf("start registration (user %s): %w", current.ID(), totpregistration.ErrPasswordRequired)
		}
		if err := c.checkNotEnabled(ctx, current); err != nil {
			return err
		}

		reg, secret, err := totpregistration.Start(totpregistration.StartParams{
			UserID: current.ID(), SessionID: in.Session.ID(), Now: now,
		}, c.cipher)
		if err != nil {
			return fmt.Errorf("start registration: %w", err)
		}
		if err := c.registrationRepo.Save(ctx, reg); err != nil {
			return fmt.Errorf("save registration: %w", err)
		}
		out = StartRegistrationOutput{
			Secret:          secret,
			RegistrationURI: totp.NewRegistrationURI(secret, string(current.Email())),
		}
		return nil
	})
	if err != nil {
		return StartRegistrationOutput{}, err
	}
	return out, nil
}

func (c *StartRegistrationCommand) checkNotEnabled(ctx context.Context, u user.User) error {
	_, err := c.credentialRepo.FindByUserID(ctx, u.ID())
	switch {
	case err == nil:
		return fmt.Errorf("start registration (user %s): %w", u.ID(), twofactorcredential.ErrTwoFactorAlreadyEnabled)
	case errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled):
		return nil
	default:
		return fmt.Errorf("find credential: %w", err)
	}
}
