package emailnotification

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	// MaxAttempts is the first attempt plus two retries (SPEC-010).
	MaxAttempts = 3
	// ClaimLease is how long a claim keeps other workers away. A claim
	// whose result is not recorded by then is treated as a stopped worker.
	ClaimLease = 60 * time.Second
)

// retryDelays[i] is the delay after the (i+1)th attempt fails transiently.
var retryDelays = [MaxAttempts - 1]time.Duration{10 * time.Second, 20 * time.Second}

// These are not DomainErrors: hitting them means a bug, not bad input. The
// worker only transitions notifications it has just claimed, and a use
// case passes New a User loaded from user.Repository, which has a
// validated address (a missing user fails at the load).
var (
	ErrNotPending = errors.New("email notification is not pending")
	ErrNotClaimed = errors.New("email notification has not been claimed")
	// ErrNoRecipient is also returned by NewToAddress, where the User owns
	// the notification but is not where it is sent.
	ErrNoRecipient      = errors.New("email notification has no user")
	ErrInvalidRecipient = errors.New("email notification recipient address is invalid")
	// ErrExplicitRecipientRequired and ErrExplicitRecipientNotAllowed mean
	// the caller picked the wrong one of New and NewToAddress for the kind,
	// which is a bug too.
	ErrExplicitRecipientRequired   = errors.New("email kind requires an explicit recipient; use NewToAddress")
	ErrExplicitRecipientNotAllowed = errors.New("email kind does not allow an explicit recipient; use New")

	errBrokenInvariant = errors.New("email notification invariant broken")
)

// EmailNotification is the aggregate root for the delivery record of one
// email. Transition methods return a new value and leave the receiver as
// is. See docs/domain/emailnotification.md for the state machine.
//
//nolint:interfacebloat // one accessor per field of the aggregate plus its transitions
type EmailNotification interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	Recipient() RecipientEmail
	Kind() EmailKind
	Status() EmailStatus
	// AttemptCount counts claims, so it includes an attempt whose worker
	// stopped before recording a result.
	AttemptCount() int
	RequestedAt() time.Time
	// NextAttemptAt is set only while pending.
	NextAttemptAt() (time.Time, bool)
	// SentAt is set only when sent.
	SentAt() (time.Time, bool)
	// LastFailureCode is the failure of the latest attempt, if it failed.
	LastFailureCode() (FailureCode, bool)
	// TemplateParams is empty once the notification is sent or failed
	// (ADR-039).
	TemplateParams() TemplateParams

	// Claim starts an attempt: it increments the attempt count and pushes
	// NextAttemptAt to the end of the lease. If MaxAttempts claims have
	// already been made, the last attempt's worker stopped without a
	// result, so it fails with worker_interrupted instead.
	Claim(now time.Time) (EmailNotification, error)
	MarkSent(now time.Time) (EmailNotification, error)
	// RecordFailure schedules a retry for a transient failure while
	// attempts remain, and fails the notification otherwise.
	RecordFailure(code FailureCode, now time.Time) (EmailNotification, error)
}

type notificationEntity struct {
	id              uuid.UUID
	userID          uuid.UUID
	recipient       RecipientEmail
	kind            EmailKind
	status          EmailStatus
	attemptCount    int
	requestedAt     time.Time
	nextAttemptAt   *time.Time
	sentAt          *time.Time
	lastFailureCode *FailureCode
	params          TemplateParams
}

// New validates a send request and creates a pending notification that is
// due immediately. Saving it with Repository.Create in the requesting use
// case's transaction is the send request (outbox, ADR-038). Pass a User
// loaded from user.Repository, never one built with user.New: the types do
// not stop a caller from building a User with any address, so this rule is
// what keeps emails sent through New going only to registered addresses
// (SPEC-010). A kind whose AllowsExplicitRecipient is true is rejected here
// and must use NewToAddress instead (SPEC-014).
func New(
	id uuid.UUID, recipient user.User, kind EmailKind, params TemplateParams,
	templates TemplateRegistry, now time.Time,
) (EmailNotification, error) {
	if recipient == nil {
		return nil, ErrNoRecipient
	}
	if kind.AllowsExplicitRecipient() {
		return nil, ErrExplicitRecipientRequired
	}
	return newPending(id, recipient, kind, params, templates, now, recipient.Email())
}

// NewToAddress is New for a kind whose AllowsExplicitRecipient is true: the
// email goes to address instead of the user's registered address, such as
// the confirmation sent to a new address before it is registered (SPEC-014).
// The User still owns the notification.
func NewToAddress(
	id uuid.UUID, owner user.User, kind EmailKind, params TemplateParams,
	templates TemplateRegistry, now time.Time, address user.Email,
) (EmailNotification, error) {
	if owner == nil {
		return nil, ErrNoRecipient
	}
	if !kind.AllowsExplicitRecipient() {
		return nil, ErrExplicitRecipientNotAllowed
	}
	return newPending(id, owner, kind, params, templates, now, address)
}

func newPending(
	id uuid.UUID, owner user.User, kind EmailKind, params TemplateParams,
	templates TemplateRegistry, now time.Time, address user.Email,
) (EmailNotification, error) {
	// The repository restores the address with NewRecipientEmail, so an
	// address it rejects would leave a row the worker can never claim. The
	// cause is dropped so that callers match ErrInvalidRecipient: its code,
	// INVALID_FORMAT, is shared with client-input errors, so a handler
	// mapping that code would answer this as a 400.
	recipient, err := NewRecipientEmail(string(address))
	if err != nil {
		return nil, ErrInvalidRecipient
	}
	if err := templates.CheckRequest(kind, params); err != nil {
		return nil, err
	}
	return &notificationEntity{
		id:            id,
		userID:        owner.ID(),
		recipient:     recipient,
		kind:          kind,
		status:        StatusPending,
		requestedAt:   now,
		nextAttemptAt: &now,
		params:        params,
	}, nil
}

type RestoreParams struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	Recipient       RecipientEmail
	Kind            EmailKind
	Status          EmailStatus
	AttemptCount    int
	RequestedAt     time.Time
	NextAttemptAt   *time.Time
	SentAt          *time.Time
	LastFailureCode *FailureCode
	TemplateParams  TemplateParams
}

// Restore rebuilds a stored notification and rejects one that breaks the
// aggregate's invariants.
func Restore(p RestoreParams) (EmailNotification, error) {
	n := &notificationEntity{
		id:              p.ID,
		userID:          p.UserID,
		recipient:       p.Recipient,
		kind:            p.Kind,
		status:          p.Status,
		attemptCount:    p.AttemptCount,
		requestedAt:     p.RequestedAt,
		nextAttemptAt:   p.NextAttemptAt,
		sentAt:          p.SentAt,
		lastFailureCode: p.LastFailureCode,
		params:          p.TemplateParams,
	}
	if err := n.checkInvariants(); err != nil {
		return nil, err
	}
	return n, nil
}

func (n *notificationEntity) ID() uuid.UUID             { return n.id }
func (n *notificationEntity) UserID() uuid.UUID         { return n.userID }
func (n *notificationEntity) Recipient() RecipientEmail { return n.recipient }
func (n *notificationEntity) Kind() EmailKind           { return n.kind }
func (n *notificationEntity) Status() EmailStatus       { return n.status }
func (n *notificationEntity) AttemptCount() int         { return n.attemptCount }
func (n *notificationEntity) RequestedAt() time.Time    { return n.requestedAt }
func (n *notificationEntity) TemplateParams() TemplateParams {
	return n.params
}

func (n *notificationEntity) NextAttemptAt() (time.Time, bool) { return deref(n.nextAttemptAt) }
func (n *notificationEntity) SentAt() (time.Time, bool)        { return deref(n.sentAt) }
func (n *notificationEntity) LastFailureCode() (FailureCode, bool) {
	return deref(n.lastFailureCode)
}

func deref[T any](p *T) (T, bool) {
	if p == nil {
		var zero T
		return zero, false
	}
	return *p, true
}

func (n *notificationEntity) Claim(now time.Time) (EmailNotification, error) {
	if n.status != StatusPending {
		return nil, fmt.Errorf("%w: %s", ErrNotPending, n.status)
	}
	if n.attemptCount >= MaxAttempts {
		return n.fail(FailureWorkerInterrupted), nil
	}
	copied := *n
	copied.attemptCount++
	leaseEnd := now.Add(ClaimLease)
	copied.nextAttemptAt = &leaseEnd
	return &copied, nil
}

func (n *notificationEntity) MarkSent(now time.Time) (EmailNotification, error) {
	if err := n.checkClaimed(); err != nil {
		return nil, err
	}
	copied := *n
	copied.status = StatusSent
	copied.sentAt = &now
	copied.lastFailureCode = nil
	copied.nextAttemptAt = nil
	copied.params = TemplateParams{}
	return &copied, nil
}

func (n *notificationEntity) RecordFailure(code FailureCode, now time.Time) (EmailNotification, error) {
	if err := n.checkClaimed(); err != nil {
		return nil, err
	}
	if !code.IsTransient() || n.attemptCount >= MaxAttempts {
		return n.fail(code), nil
	}
	copied := *n
	copied.lastFailureCode = &code
	next := now.Add(retryDelays[n.attemptCount-1])
	copied.nextAttemptAt = &next
	return &copied, nil
}

func (n *notificationEntity) checkClaimed() error {
	if n.status != StatusPending {
		return fmt.Errorf("%w: %s", ErrNotPending, n.status)
	}
	if n.attemptCount == 0 {
		return ErrNotClaimed
	}
	return nil
}

func (n *notificationEntity) fail(code FailureCode) EmailNotification {
	copied := *n
	copied.status = StatusFailed
	copied.lastFailureCode = &code
	copied.nextAttemptAt = nil
	copied.params = TemplateParams{}
	return &copied
}

func (n *notificationEntity) checkInvariants() error {
	if _, err := NewEmailStatus(string(n.status)); err != nil {
		return err
	}
	if broken := n.brokenInvariant(); broken != "" {
		return fmt.Errorf("%w: %s (id %s)", errBrokenInvariant, broken, n.id)
	}
	return nil
}

func (n *notificationEntity) brokenInvariant() string {
	switch {
	case n.attemptCount < 0:
		return "attempt count is negative"
	case (n.status == StatusPending) != (n.nextAttemptAt != nil):
		return "next attempt time must be set exactly while pending"
	case n.status == StatusSent && n.sentAt == nil:
		return "sent notification has no sent time"
	case n.status == StatusFailed && n.lastFailureCode == nil:
		return "failed notification has no failure code"
	case n.status.IsTerminal() && !n.params.IsEmpty():
		return "terminal notification still has template params"
	}
	return ""
}
