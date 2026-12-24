package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

const fieldPassword = "password"

type SignupInput struct {
	Email       string
	Password    string
	DisplayName string
}

type SignupCommand struct {
	userRepo    user.Repository
	sessionRepo session.Repository
	txManager   usecase.TransactionManager
	clock       usecase.Clock
}

func NewSignupCommand(
	ur user.Repository, sr session.Repository, tx usecase.TransactionManager, clock usecase.Clock,
) *SignupCommand {
	return &SignupCommand{userRepo: ur, sessionRepo: sr, txManager: tx, clock: clock}
}

func (c *SignupCommand) Execute(ctx context.Context, in SignupInput) (*AuthOutput, error) {
	var details []domain.ValidationDetail

	email, emailErr := user.NewEmail(in.Email)
	if emailErr != nil {
		details = append(details, toValidationDetail("email", emailErr))
	}

	password, pwErr := user.NewPassword(in.Password)
	if pwErr != nil {
		details = append(details, toValidationDetail(fieldPassword, pwErr))
	}

	if _, dnErr := user.NewDisplayName(in.DisplayName); dnErr != nil {
		details = append(details, toValidationDetail("displayName", dnErr))
	}

	if len(details) > 0 {
		return nil, &domain.ValidationError{Details: details}
	}

	displayName := in.DisplayName
	if displayName == "" {
		displayName = strings.SplitN(in.Email, "@", 2)[0]
	}

	var out *AuthOutput
	if err := c.txManager.RunInTx(ctx, func(ctx context.Context) error {
		u, err := c.userRepo.Create(ctx, email, displayName, password)
		if err != nil {
			return err
		}
		token, err := session.GenerateToken()
		if err != nil {
			return fmt.Errorf("generate session token: %w", err)
		}
		// Only the token's hash is stored (ADR-033).
		if _, err := c.sessionRepo.Create(
			ctx, u.ID(), token.Hash(), session.ExpiresAt(c.clock.Now()), session.IssuedViaPassword,
		); err != nil {
			return fmt.Errorf("create session: %w", err)
		}
		out = &AuthOutput{User: u, SessionToken: token}
		return nil
	}); err != nil {
		return nil, err
	}

	return out, nil
}

func toValidationDetail(field string, err error) domain.ValidationDetail {
	if domErr, ok := errors.AsType[*domain.DomainError](err); ok {
		return domain.ValidationDetail{Field: field, Code: domErr.Code(), Message: domErr.Message()}
	}
	return domain.ValidationDetail{Field: field, Code: "INVALID", Message: err.Error()}
}
