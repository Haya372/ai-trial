package twofactor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	CodeInvalidFormat = "INVALID_FORMAT"

	// activatedAtLayout is how the notification email shows the time
	// (SPEC-016), the same as the other account notification emails.
	activatedAtLayout = "2006-01-02 15:04 MST"
)

var jst = time.FixedZone("JST", 9*60*60)

// EnableInput carries the session of the request and its user as they were
// read before the row lock, and the code the user typed.
type EnableInput struct {
	User    user.User
	Session session.Session
	Code    string
}

// EnableOutput holds the plaintext recovery codes, which only this response
// returns (SPEC-016).
type EnableOutput struct {
	RecoveryCodes []twofactorcredential.PlainRecoveryCode
}

// EnableCommand confirms the pending registration with a code and enables
// two-factor authentication (SPEC-016).
type EnableCommand struct {
	userRepo         user.Repository
	credentialRepo   twofactorcredential.Repository
	registrationRepo totpregistration.Repository
	notificationRepo emailnotification.Repository
	cipher           totp.SecretCipher
	hasher           twofactorcredential.RecoveryCodeHasher
	templates        emailnotification.TemplateRegistry
	origin           authuc.WebAppOrigin
	tx               usecase.TransactionManager
	clock            usecase.Clock
}

func NewEnableCommand(
	ur user.Repository,
	cr twofactorcredential.Repository,
	rr totpregistration.Repository,
	nr emailnotification.Repository,
	cipher totp.SecretCipher,
	hasher twofactorcredential.RecoveryCodeHasher,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) *EnableCommand {
	return &EnableCommand{
		userRepo: ur, credentialRepo: cr, registrationRepo: rr, notificationRepo: nr,
		cipher: cipher, hasher: hasher, templates: templates, origin: origin,
		tx: tx, clock: clock,
	}
}

// Execute does not check the reauthentication: starting checked it, and
// scanning the QR code may take most of the registration's 10 minutes
// (SPEC-016). A wrong code is not counted as a failed login, because a
// signed-in, reauthenticated session is no path for a third party to guess
// the second factor (SPEC-016), so a mismatch rolls back instead of
// committing a failure count.
func (c *EnableCommand) Execute(ctx context.Context, in EnableInput) (EnableOutput, error) {
	code := strings.TrimSpace(in.Code)
	if err := validateCode(code); err != nil {
		return EnableOutput{}, err
	}

	var out EnableOutput
	err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
		// The users row lock is the one starting takes, so a start in
		// another tab cannot replace the registration while it is confirmed.
		current, err := c.userRepo.FindByIDForUpdate(ctx, in.User.ID())
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		// Read after the lock, so a registration that expires while the
		// request waits for it is not accepted (SPEC-016: expires_at <= NOW()).
		now := c.clock.Now()
		if err := c.checkNotEnabled(ctx, current); err != nil {
			return err
		}
		reg, err := c.registrationRepo.FindByUserIDForUpdate(ctx, current.ID())
		if err != nil {
			return fmt.Errorf("lock registration: %w", err)
		}
		cred, plains, err := reg.Confirm(totpregistration.ConfirmParams{
			SessionID: in.Session.ID(), PlainCode: code, Now: now,
		}, c.cipher, c.hasher)
		if err != nil {
			return fmt.Errorf("confirm registration (user %s): %w", current.ID(), err)
		}
		if err := c.save(ctx, current, cred, now); err != nil {
			return err
		}
		out = EnableOutput{RecoveryCodes: plains}
		return nil
	})
	if err != nil {
		return EnableOutput{}, err
	}
	return out, nil
}

func validateCode(code string) error {
	if code == "" {
		return &domain.ValidationError{}
	}
	if !totp.IsSixDigits(code) {
		return &domain.ValidationError{Details: []domain.ValidationDetail{{
			Field: "code", Code: CodeInvalidFormat, Message: "code must be 6 digits",
		}}}
	}
	return nil
}

func (c *EnableCommand) checkNotEnabled(ctx context.Context, u user.User) error {
	_, err := c.credentialRepo.FindByUserID(ctx, u.ID())
	switch {
	case err == nil:
		return fmt.Errorf("enable (user %s): %w", u.ID(), twofactorcredential.ErrTwoFactorAlreadyEnabled)
	case errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled):
		return nil
	default:
		return fmt.Errorf("find credential: %w", err)
	}
}

func (c *EnableCommand) save(
	ctx context.Context, current user.User, cred twofactorcredential.TwoFactorCredential, now time.Time,
) error {
	if err := c.credentialRepo.Create(ctx, cred); err != nil {
		return fmt.Errorf("create credential: %w", err)
	}
	n, err := emailnotification.New(
		uuid.New(), current, emailnotification.EmailKindTwoFactorEnabled,
		emailnotification.NewTemplateParams(map[string]string{
			emailnotification.ParamActivatedAt:     now.In(jst).Format(activatedAtLayout),
			emailnotification.ParamResetRequestURL: c.origin.ResetRequestURL(),
		}),
		c.templates, now,
	)
	if err != nil {
		return fmt.Errorf("build %s email: %w", emailnotification.EmailKindTwoFactorEnabled, err)
	}
	if err := c.notificationRepo.Create(ctx, n); err != nil {
		return fmt.Errorf("request %s email: %w", emailnotification.EmailKindTwoFactorEnabled, err)
	}
	if err := c.registrationRepo.DeleteByUserID(ctx, current.ID()); err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	return nil
}
