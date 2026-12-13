package sso

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type CancelLinkCommand struct {
	repo ssolinkrequest.Repository
	tx   usecase.TransactionManager
}

func NewCancelLinkCommand(r ssolinkrequest.Repository, tx usecase.TransactionManager) *CancelLinkCommand {
	return &CancelLinkCommand{repo: r, tx: tx}
}

func (c *CancelLinkCommand) Execute(ctx context.Context, token ssolinkrequest.Token) error {
	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := c.repo.DeleteByTokenHash(ctx, token.Hash()); err != nil {
			return fmt.Errorf("cancel sso link: %w", err)
		}
		return nil
	})
}
