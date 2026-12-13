package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

// requestEmail stores a pending email in the caller's transaction, so the
// send request commits or rolls back with the change that triggers it
// (ADR-038).
func requestEmail(
	ctx context.Context,
	repo emailnotification.Repository,
	templates emailnotification.TemplateRegistry,
	recipient user.User,
	kind emailnotification.EmailKind,
	params map[string]string,
	now time.Time,
) error {
	n, err := emailnotification.New(
		uuid.New(), recipient, kind, emailnotification.NewTemplateParams(params), templates, now,
	)
	if err != nil {
		return fmt.Errorf("build %s email: %w", kind, err)
	}
	if err := repo.Create(ctx, n); err != nil {
		return fmt.Errorf("request %s email: %w", kind, err)
	}
	return nil
}

// requestEmailToAddress is requestEmail for a kind sent to address instead
// of the owner's registered one (emailnotification.NewToAddress).
func requestEmailToAddress(
	ctx context.Context,
	repo emailnotification.Repository,
	templates emailnotification.TemplateRegistry,
	owner user.User,
	kind emailnotification.EmailKind,
	params map[string]string,
	now time.Time,
	address user.Email,
) error {
	n, err := emailnotification.NewToAddress(
		uuid.New(), owner, kind, emailnotification.NewTemplateParams(params), templates, now, address,
	)
	if err != nil {
		return fmt.Errorf("build %s email: %w", kind, err)
	}
	if err := repo.Create(ctx, n); err != nil {
		return fmt.Errorf("request %s email: %w", kind, err)
	}
	return nil
}
