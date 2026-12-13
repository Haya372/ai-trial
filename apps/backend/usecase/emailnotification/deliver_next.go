package emailnotification

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/usecase"
)

const (
	defaultSendTimeout   = 30 * time.Second
	defaultRecordTimeout = 5 * time.Second
)

// DeliveryOutcome describes what happened to a single delivery attempt.
type DeliveryOutcome int

const (
	// OutcomeNone means no pending notification was due.
	OutcomeNone DeliveryOutcome = iota
	// OutcomeSent means the notification was accepted by the transport.
	OutcomeSent
	// OutcomeRetryScheduled means a transient failure was recorded and the
	// notification will be retried later.
	OutcomeRetryScheduled
	// OutcomeFailed means the notification was permanently failed.
	OutcomeFailed
	// OutcomeDiscarded means a stale result could not be recorded because
	// another worker already claimed the row or it was deleted.
	OutcomeDiscarded
)

// DeliveryResult carries the outcome of one Execute call.
type DeliveryResult struct {
	Outcome        DeliveryOutcome
	NotificationID uuid.UUID
	UserID         uuid.UUID
	Kind           string
	// FailureCode is set for OutcomeRetryScheduled and OutcomeFailed.
	FailureCode en.FailureCode
	// RequestedAt and SentAt are set for OutcomeSent.
	RequestedAt time.Time
	SentAt      time.Time
}

// DeliverNextEmailCommandParams groups all dependencies for
// NewDeliverNextEmailCommand. SendTimeout defaults to 30 s when zero.
type DeliverNextEmailCommandParams struct {
	Repo        en.Repository
	Transport   en.EmailTransport
	Tx          usecase.TransactionManager
	Clock       usecase.Clock
	Registry    en.TemplateRegistry
	Sender      en.Sender
	SendTimeout time.Duration
}

// DeliverNextEmailCommand claims one pending notification, renders the
// template, sends the email, and records the result (SPEC-010, ADR-038).
type DeliverNextEmailCommand struct {
	repo        en.Repository
	transport   en.EmailTransport
	tx          usecase.TransactionManager
	clock       usecase.Clock
	registry    en.TemplateRegistry
	sender      en.Sender
	sendTimeout time.Duration
}

// NewDeliverNextEmailCommand constructs a command with the given parameters.
func NewDeliverNextEmailCommand(p DeliverNextEmailCommandParams) *DeliverNextEmailCommand {
	if p.SendTimeout == 0 {
		p.SendTimeout = defaultSendTimeout
	}
	return &DeliverNextEmailCommand{
		repo:        p.Repo,
		transport:   p.Transport,
		tx:          p.Tx,
		clock:       p.Clock,
		registry:    p.Registry,
		sender:      p.Sender,
		sendTimeout: p.SendTimeout,
	}
}

// claimState is the outcome of the claim transaction.
type claimState struct {
	claimed      en.EmailNotification
	unrestorable *en.UnrestorableRecordError
}

// Execute processes one due notification. It returns OutcomeNone when no
// notification was due and a non-nil error only for unexpected failures.
func (c *DeliverNextEmailCommand) Execute(ctx context.Context) (DeliveryResult, error) {
	now := c.clock.Now()

	cs, err := c.claimOrMark(ctx, now)
	if err != nil {
		if cs.unrestorable != nil {
			return DeliveryResult{NotificationID: cs.unrestorable.ID, UserID: cs.unrestorable.UserID}, err
		}
		return DeliveryResult{}, err
	}

	if cs.unrestorable != nil {
		return unrestorableResult(cs)
	}
	if cs.claimed == nil {
		return DeliveryResult{Outcome: OutcomeNone}, nil
	}
	// A claim that failed immediately (worker_interrupted) is already terminal.
	if cs.claimed.Status() != en.StatusPending {
		return DeliveryResult{
			Outcome:        OutcomeFailed,
			NotificationID: cs.claimed.ID(),
			UserID:         cs.claimed.UserID(),
			Kind:           string(cs.claimed.Kind()),
			FailureCode:    en.FailureWorkerInterrupted,
		}, nil
	}
	return c.renderAndSend(ctx, cs.claimed)
}

// claimOrMark runs the claim transaction and returns the resulting state.
// It handles both the normal claim path and the unrestorable-record path.
func (c *DeliverNextEmailCommand) claimOrMark(ctx context.Context, now time.Time) (claimState, error) {
	var cs claimState
	err := c.tx.RunInTx(ctx, func(txCtx context.Context) error {
		n, err := c.repo.FindDueForUpdate(txCtx, now)
		if err != nil {
			if errors.As(err, &cs.unrestorable) {
				return c.repo.MarkInvalidRecord(txCtx, cs.unrestorable.ID)
			}
			return err
		}
		if n == nil {
			return nil
		}
		cl, err := n.Claim(now)
		if err != nil {
			return err
		}
		if err := c.repo.SaveClaim(txCtx, cl); err != nil {
			return err
		}
		cs.claimed = cl
		return nil
	})
	return cs, err
}

func unrestorableResult(cs claimState) (DeliveryResult, error) {
	return DeliveryResult{
		Outcome:        OutcomeFailed,
		NotificationID: cs.unrestorable.ID,
		UserID:         cs.unrestorable.UserID,
		Kind:           cs.unrestorable.Kind,
		FailureCode:    en.FailureInvalidRecord,
	}, nil
}

// renderAndSend renders the template, sends the email, and records the result.
// ctx is the outer (non-transactional) context.
func (c *DeliverNextEmailCommand) renderAndSend(
	ctx context.Context, n en.EmailNotification,
) (DeliveryResult, error) {
	tmpl, err := c.registry.Template(n.Kind())
	if err != nil {
		return c.recordFailureResult(ctx, n, en.FailureTemplateRenderFailed)
	}
	rendered, err := tmpl.Render(n.TemplateParams())
	if err != nil {
		return c.recordFailureResult(ctx, n, en.FailureTemplateRenderFailed)
	}

	email := en.Email{
		To:      n.Recipient(),
		From:    c.sender,
		Subject: rendered.Subject,
		Body:    rendered.Body,
	}

	sendResult := c.sendWithTimeout(ctx, email)

	code, failed := sendResult.FailureCode()
	if !failed {
		return c.markSentResult(ctx, n)
	}
	return c.recordFailureResult(ctx, n, code)
}

// sendWithTimeout calls transport.Send on a detached context with a hard
// deadline. Using context.WithoutCancel prevents a shutdown-triggered ctx
// cancellation from turning a live send into a transient failure (design doc).
func (c *DeliverNextEmailCommand) sendWithTimeout(ctx context.Context, email en.Email) en.SendResult {
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.sendTimeout)
	defer cancel()

	type result struct{ r en.SendResult }
	ch := make(chan result, 1)
	go func() {
		ch <- result{c.transport.Send(sendCtx, email)}
	}()

	select {
	case r := <-ch:
		return r.r
	case <-sendCtx.Done():
		return en.SendFailed(en.FailureTimeout)
	}
}

func (c *DeliverNextEmailCommand) markSentResult(
	ctx context.Context, n en.EmailNotification,
) (DeliveryResult, error) {
	sentAt := c.clock.Now()
	sent, err := n.MarkSent(sentAt)
	if err != nil {
		return claimedResult(n), err
	}
	ok, err := c.recordResult(ctx, sent)
	if err != nil {
		return claimedResult(n), err
	}
	if !ok {
		discarded := claimedResult(n)
		discarded.Outcome = OutcomeDiscarded
		return discarded, nil
	}
	return DeliveryResult{
		Outcome:        OutcomeSent,
		NotificationID: n.ID(),
		UserID:         n.UserID(),
		Kind:           string(n.Kind()),
		RequestedAt:    n.RequestedAt(),
		SentAt:         sentAt,
	}, nil
}

// recordResult commits the result in its own transaction, separate from the
// claim's, since the email has already been sent. It ignores the caller's
// cancellation so that a shutdown does not drop the result of a sent email.
func (c *DeliverNextEmailCommand) recordResult(ctx context.Context, n en.EmailNotification) (bool, error) {
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultRecordTimeout)
	defer cancel()

	var ok bool
	err := c.tx.RunInTx(recordCtx, func(txCtx context.Context) error {
		var err error
		ok, err = c.repo.RecordResult(txCtx, n)
		return err
	})
	return ok, err
}

func (c *DeliverNextEmailCommand) recordFailureResult(
	ctx context.Context, n en.EmailNotification, code en.FailureCode,
) (DeliveryResult, error) {
	failed, err := n.RecordFailure(code, c.clock.Now())
	if err != nil {
		return claimedResult(n), err
	}
	ok, err := c.recordResult(ctx, failed)
	if err != nil {
		return claimedResult(n), err
	}
	if !ok {
		discarded := claimedResult(n)
		discarded.Outcome = OutcomeDiscarded
		return discarded, nil
	}

	outcome := OutcomeRetryScheduled
	if failed.Status() == en.StatusFailed {
		outcome = OutcomeFailed
	}
	result := DeliveryResult{
		Outcome:        outcome,
		NotificationID: n.ID(),
		UserID:         n.UserID(),
		Kind:           string(n.Kind()),
		FailureCode:    code,
	}
	return result, nil
}

// claimedResult identifies a claimed notification. Execute returns it with
// an error so the worker can log which notification may be sent again once
// its claim expires.
func claimedResult(n en.EmailNotification) DeliveryResult {
	return DeliveryResult{NotificationID: n.ID(), UserID: n.UserID()}
}
