package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type RequestPasswordResetInput struct {
	Email string
}

type RequestPasswordResetCommand struct {
	userRepo         user.Repository
	tokenRepo        passwordresettoken.Repository
	notificationRepo emailnotification.Repository
	tx               usecase.TransactionManager
	clock            usecase.Clock
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
}

func NewRequestPasswordResetCommand(
	ur user.Repository,
	tr passwordresettoken.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
) *RequestPasswordResetCommand {
	return &RequestPasswordResetCommand{
		userRepo: ur, tokenRepo: tr, notificationRepo: nr, tx: tx, clock: clock, templates: templates, origin: origin,
	}
}

// Execute returns nil for an unknown email too, so the response cannot tell
// whether the email is registered (SPEC-011).
func (c *RequestPasswordResetCommand) Execute(ctx context.Context, in RequestPasswordResetInput) error {
	email, err := user.NewEmail(in.Email)
	if err != nil {
		return &domain.ValidationError{Details: []domain.ValidationDetail{toValidationDetail("email", err)}}
	}

	u, err := c.userRepo.FindByEmail(ctx, email)
	if errors.Is(err, user.ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find user: %w", err)
	}

	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		return c.issue(ctx, u)
	})
}

// issue locks the users row first, so concurrent requests for the same
// account serialize and the lock order matches the reset flow, which locks
// users before password_reset_tokens (SPEC-011).
func (c *RequestPasswordResetCommand) issue(ctx context.Context, recipient user.User) error {
	if _, err := c.userRepo.FindByIDForUpdate(ctx, recipient.ID()); err != nil {
		if errors.Is(err, user.ErrUserNotFound) {
			return nil
		}
		return fmt.Errorf("lock user: %w", err)
	}
	if err := c.tokenRepo.DeleteByUserID(ctx, recipient.ID()); err != nil {
		return fmt.Errorf("delete password reset token: %w", err)
	}

	now := c.clock.Now()
	token, plain, err := passwordresettoken.Issue(recipient.ID(), now)
	if err != nil {
		return fmt.Errorf("issue password reset token: %w", err)
	}
	if err := c.tokenRepo.Create(ctx, token); err != nil {
		return fmt.Errorf("create password reset token: %w", err)
	}

	params := emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamResetURL: c.origin.ResetURL(plain),
	})
	n, err := emailnotification.New(
		uuid.New(), recipient, emailnotification.EmailKindPasswordReset, params, c.templates, now,
	)
	if err != nil {
		return fmt.Errorf("build password reset email: %w", err)
	}
	if err := c.notificationRepo.Create(ctx, n); err != nil {
		return fmt.Errorf("request password reset email: %w", err)
	}
	return nil
}
