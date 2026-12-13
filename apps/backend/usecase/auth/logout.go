package auth

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/usecase"
)

type LogoutCommand struct {
	sessionRepo session.Repository
	tx          usecase.TransactionManager
}

func NewLogoutCommand(sr session.Repository, tx usecase.TransactionManager) *LogoutCommand {
	return &LogoutCommand{sessionRepo: sr, tx: tx}
}

func (c *LogoutCommand) Execute(ctx context.Context, token session.Token) error {
	return c.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := c.sessionRepo.DeleteByTokenHash(ctx, token.Hash()); err != nil {
			return fmt.Errorf("delete session: %w", err)
		}
		return nil
	})
}
