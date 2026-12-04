package auth

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// ComparePasswordOnce runs the single bcrypt comparison for a known user.
// A malformed password pays the same bcrypt cost as a wrong one and returns
// ErrPasswordMismatch. An account without a password does the same (SPEC-012).
func ComparePasswordOnce(u user.User, plain string) error {
	password, err := user.NewLoginPassword(plain)
	if err != nil {
		return user.RejectMalformedPassword(plain)
	}
	if !u.HasPassword() {
		return user.CompareDummyPassword(password)
	}
	return u.ComparePassword(password)
}

// LoginFailureRecorder records a login failure for an account: it increments
// the failure counter, persists it, and requests the account_locked email when
// the counter reaches the threshold (SPEC-011, SPEC-012).
type LoginFailureRecorder struct {
	userRepo         user.Repository
	notificationRepo emailnotification.Repository
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
	clock            usecase.Clock
}

// NewLoginFailureRecorder creates a LoginFailureRecorder. All arguments are
// required; pass the same values as the surrounding usecase command.
func NewLoginFailureRecorder(
	ur user.Repository,
	nr emailnotification.Repository,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
	clock usecase.Clock,
) *LoginFailureRecorder {
	return &LoginFailureRecorder{
		userRepo: ur, notificationRepo: nr, templates: templates, origin: origin, clock: clock,
	}
}

// Record increments the failure counter on current, persists it, and requests
// the account_locked email when the threshold is reached. recipient is the
// address the notification is sent to (may differ from current when a password
// reset changed the email between the comparison and the row lock). Call it
// inside the caller's transaction so the counter update commits with the
// surrounding work.
func (r *LoginFailureRecorder) Record(ctx context.Context, recipient, current user.User) error {
	now := r.clock.Now()
	next, locked := current.RecordLoginFailure(now)
	if err := r.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, r.notificationRepo, r.templates, recipient, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: r.origin.ResetRequestURL()}, now)
}
