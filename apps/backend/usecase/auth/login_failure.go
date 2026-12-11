package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

// loginFailureRecorder counts a wrong password the same way wherever the
// user types it (SPEC-011, SPEC-014).
type loginFailureRecorder struct {
	userRepo         user.Repository
	notificationRepo emailnotification.Repository
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
}

// record must run in the transaction that locked current's row.
func (r loginFailureRecorder) record(ctx context.Context, current user.User, now time.Time) error {
	next, locked := current.RecordLoginFailure(now)
	if err := r.userRepo.Update(ctx, next); err != nil {
		return fmt.Errorf("record login failure: %w", err)
	}
	if !locked {
		return nil
	}
	return requestEmail(ctx, r.notificationRepo, r.templates, current, emailnotification.EmailKindAccountLocked,
		map[string]string{emailnotification.ParamResetRequestURL: r.origin.ResetRequestURL()}, now)
}
