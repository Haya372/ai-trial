package eventsubscription

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	domaineventshare "github.com/Haya372/ai-trial/backend/domain/eventshare"
	domaineventsubscription "github.com/Haya372/ai-trial/backend/domain/eventsubscription"
	"github.com/Haya372/ai-trial/backend/domain/service/validshare"
	"github.com/Haya372/ai-trial/backend/usecase"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
)

type SubscribeToShareInput struct {
	Token  domaineventshare.Token
	UserID uuid.UUID
}

type SubscribeToShareOutput struct {
	SubscriptionID uuid.UUID
	EventID        uuid.UUID
	CreatedAt      time.Time
	Created        bool
}

type SubscribeToShareCommand struct {
	validShare *validshare.Finder
	eventQuery eventuc.QueryService
	subsRepo   domaineventsubscription.Repository
	tx         usecase.TransactionManager
}

func NewSubscribeToShareCommand(
	vs *validshare.Finder, qs eventuc.QueryService, s domaineventsubscription.Repository,
	tx usecase.TransactionManager,
) *SubscribeToShareCommand {
	return &SubscribeToShareCommand{validShare: vs, eventQuery: qs, subsRepo: s, tx: tx}
}

// Execute implements SPEC-004's idempotent "add to my calendar": a repeat
// request for an already-subscribed (event, user) pair returns the existing
// subscription instead of erroring.
func (c *SubscribeToShareCommand) Execute(
	ctx context.Context, in SubscribeToShareInput,
) (SubscribeToShareOutput, error) {
	share, err := c.validShare.Find(ctx, in.Token)
	if err != nil {
		return SubscribeToShareOutput{}, err
	}
	ev, err := c.eventQuery.FindByID(ctx, share.EventID())
	if err != nil {
		return SubscribeToShareOutput{}, fmt.Errorf("load event for share: %w", err)
	}

	if ev.UserID == in.UserID {
		return SubscribeToShareOutput{}, domaineventsubscription.ErrCannotSubscribeToOwnEvent
	}

	existing, err := c.subsRepo.FindByEventAndUserID(ctx, ev.ID, in.UserID)
	if err == nil {
		return toSubscribeOutput(existing, false), nil
	}
	if !errors.Is(err, domaineventsubscription.ErrEventSubscriptionNotFound) {
		return SubscribeToShareOutput{}, err
	}

	sub := domaineventsubscription.New(uuid.New(), ev.ID, in.UserID, time.Now())
	var created domaineventsubscription.EventSubscription
	err = c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var err error
		created, err = c.subsRepo.Create(ctx, sub)
		return err
	})
	if err != nil {
		// A concurrent request may have created the subscription between the
		// FindByEventAndUserID check above and this Create; treat that race
		// the same as the idempotent path instead of surfacing a conflict.
		// The re-read runs here, after the rollback, because PostgreSQL
		// rejects further queries in a transaction that hit an error.
		if errors.Is(err, domaineventsubscription.ErrAlreadySubscribed) {
			existing, ferr := c.subsRepo.FindByEventAndUserID(ctx, ev.ID, in.UserID)
			if ferr != nil {
				return SubscribeToShareOutput{}, ferr
			}
			return toSubscribeOutput(existing, false), nil
		}
		return SubscribeToShareOutput{}, err
	}
	return toSubscribeOutput(created, true), nil
}

func toSubscribeOutput(s domaineventsubscription.EventSubscription, created bool) SubscribeToShareOutput {
	return SubscribeToShareOutput{
		SubscriptionID: s.ID(),
		EventID:        s.EventID(),
		CreatedAt:      s.CreatedAt(),
		Created:        created,
	}
}
