package auth

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

const (
	fieldNewEmail          = "newEmail"
	CodeSameAsCurrentEmail = "SAME_AS_CURRENT"
)

// EmailChangeRequestPolicy keys on the user ID, not the IP address, because
// it limits how many emails one account can send to arbitrary addresses
// (SPEC-014).
var EmailChangeRequestPolicy = ratelimit.Policy{
	Name:   "email_change_requests",
	Limit:  5,
	Window: time.Hour,
}

// EmailChangeRequestOutcome tells the two accepted outcomes apart for the
// metric only; the response must not, so that it does not reveal whether
// the address is registered (SPEC-014).
type EmailChangeRequestOutcome string

const (
	EmailChangeRequestSent        EmailChangeRequestOutcome = "sent"
	EmailChangeRequestSilentTaken EmailChangeRequestOutcome = "silent_taken"
)

// RequestEmailChangeInput carries the session of the request and its user as
// they were read before the row lock; SAME_AS_CURRENT is judged on that read.
type RequestEmailChangeInput struct {
	User     user.User
	Session  session.Session
	NewEmail string
}

type RequestEmailChangeOutput struct {
	Outcome EmailChangeRequestOutcome
}

type RequestEmailChangeCommand struct {
	userRepo         user.Repository
	sessionRepo      session.Repository
	changeRepo       emailchangerequest.Repository
	notificationRepo emailnotification.Repository
	limiter          ratelimit.Limiter
	tx               usecase.TransactionManager
	clock            usecase.Clock
	templates        emailnotification.TemplateRegistry
	origin           WebAppOrigin
	logger           *slog.Logger
}

func NewRequestEmailChangeCommand(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	nr emailnotification.Repository,
	limiter ratelimit.Limiter,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin WebAppOrigin,
	logger *slog.Logger,
) *RequestEmailChangeCommand {
	return &RequestEmailChangeCommand{
		userRepo: ur, sessionRepo: sr, changeRepo: cr, notificationRepo: nr, limiter: limiter, tx: tx, clock: clock,
		templates: templates, origin: origin, logger: logger,
	}
}

// Execute judges the reauthentication before validating newEmail, so an
// expired session is told to reauthenticate rather than shown an input error
// (SPEC-014).
func (c *RequestEmailChangeCommand) Execute(
	ctx context.Context, in RequestEmailChangeInput,
) (RequestEmailChangeOutput, error) {
	now := c.clock.Now()
	if !in.Session.IsReauthenticated(now) {
		return RequestEmailChangeOutput{}, fmt.Errorf("check session %s: %w", in.Session.ID(), ErrReauthRequired)
	}

	trimmed := strings.TrimSpace(in.NewEmail)
	newEmail, err := user.NewEmail(trimmed)
	if err != nil {
		return RequestEmailChangeOutput{}, &domain.ValidationError{
			Details: []domain.ValidationDetail{toValidationDetail(fieldNewEmail, err)},
		}
	}
	if strings.EqualFold(trimmed, string(in.User.Email())) {
		return RequestEmailChangeOutput{}, &domain.ValidationError{Details: []domain.ValidationDetail{{
			Field: fieldNewEmail, Code: CodeSameAsCurrentEmail, Message: "New email is the same as the current one",
		}}}
	}

	var out RequestEmailChangeOutput
	err = c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var txErr error
		out, txErr = c.request(ctx, in.User.ID(), in.Session.ID(), newEmail, now)
		return txErr
	})
	return out, err
}

// request checks and records the limit while holding the users row lock, so
// concurrent requests for the same account cannot both pass the last slot
// (SPEC-014).
func (c *RequestEmailChangeCommand) request(
	ctx context.Context, userID, sessionID uuid.UUID, newEmail user.Email, now time.Time,
) (RequestEmailChangeOutput, error) {
	current, err := c.admit(ctx, userID, sessionID, now)
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}
	key := userID.String()

	// The old link is invalidated whether or not the address is taken, so
	// whether it still works does not reveal registration (SPEC-014).
	if err := c.changeRepo.DeleteByUserID(ctx, userID); err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("delete email change request: %w", err)
	}
	taken, err := c.takenByOthers(ctx, userID, newEmail)
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}
	out := RequestEmailChangeOutput{Outcome: EmailChangeRequestSilentTaken}
	if !taken {
		if err := c.issue(ctx, current, newEmail, now); err != nil {
			return RequestEmailChangeOutput{}, err
		}
		out.Outcome = EmailChangeRequestSent
	}

	// A silent request counts too, so the limit does not reveal whether the
	// address is registered. A failed Record must not fail the request
	// (ADR-045), so it is only logged.
	if err := c.limiter.Record(ctx, EmailChangeRequestPolicy, key, now); err != nil {
		c.logger.ErrorContext(ctx, "record email change rate limit", "error", err, "user_id", userID)
	}
	return out, nil
}

// admit locks the users row, then rejects a signed-out session and a reached
// limit before anything is changed.
func (c *RequestEmailChangeCommand) admit(
	ctx context.Context, userID, sessionID uuid.UUID, now time.Time,
) (user.User, error) {
	current, err := c.userRepo.FindByIDForUpdate(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}
	// A concurrent password change, setup or reset that committed first
	// deleted this session and the unused links under this lock. Issuing a
	// link now would let a signed-out session take the address (SPEC-014).
	exists, err := c.sessionRepo.ExistsByID(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("check session: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("check session %s: %w", sessionID, session.ErrSessionNotFound)
	}

	decision, err := c.limiter.Check(ctx, EmailChangeRequestPolicy, userID.String(), now)
	if err != nil {
		return nil, fmt.Errorf("check email change rate limit: %w", err)
	}
	if !decision.Allowed {
		return nil, &ratelimit.LimitExceededError{RetryAfter: decision.RetryAfter}
	}
	return current, nil
}

func (c *RequestEmailChangeCommand) takenByOthers(
	ctx context.Context, userID uuid.UUID, newEmail user.Email,
) (bool, error) {
	users, err := c.userRepo.FindAllByEmailIgnoringCase(ctx, newEmail)
	if err != nil {
		return false, fmt.Errorf("find users by new email: %w", err)
	}
	for _, u := range users {
		if u.ID() != userID {
			return true, nil
		}
	}
	return false, nil
}

func (c *RequestEmailChangeCommand) issue(
	ctx context.Context, owner user.User, newEmail user.Email, now time.Time,
) error {
	req, token, err := emailchangerequest.Issue(owner.ID(), string(newEmail), now)
	if err != nil {
		return fmt.Errorf("issue email change request: %w", err)
	}
	if err := c.changeRepo.Create(ctx, req); err != nil {
		return fmt.Errorf("create email change request: %w", err)
	}

	return requestEmailToAddress(ctx, c.notificationRepo, c.templates, owner,
		emailnotification.EmailKindEmailChangeConfirmation,
		map[string]string{emailnotification.ParamConfirmationURL: c.origin.EmailChangeURL(token)},
		now, req.NewEmail())
}
