package freebusylink

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type DeleteLinkCommand struct {
	repo      freebusylink.Repository
	txManager usecase.TransactionManager
}

func NewDeleteLinkCommand(r freebusylink.Repository, tx usecase.TransactionManager) *DeleteLinkCommand {
	return &DeleteLinkCommand{repo: r, txManager: tx}
}

// Execute deletes the link userID issued. Deleting is how a link is disabled
// (SPEC-015), so an expired link can be deleted too. A missing link and
// another user's link both return freebusylink.ErrFreeBusyLinkNotFound.
func (c *DeleteLinkCommand) Execute(ctx context.Context, userID, id uuid.UUID) error {
	if err := c.txManager.RunInTx(ctx, func(ctx context.Context) error {
		return c.repo.DeleteByUser(ctx, id, userID)
	}); err != nil {
		return fmt.Errorf("delete free busy link: %w", err)
	}
	return nil
}
