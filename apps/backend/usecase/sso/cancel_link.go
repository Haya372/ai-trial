package sso

import (
	"context"
	"fmt"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
)

type CancelLinkCommand struct {
	repo ssolinkrequest.Repository
}

func NewCancelLinkCommand(r ssolinkrequest.Repository) *CancelLinkCommand {
	return &CancelLinkCommand{repo: r}
}

func (c *CancelLinkCommand) Execute(ctx context.Context, token ssolinkrequest.Token) error {
	if err := c.repo.DeleteByTokenHash(ctx, token.Hash()); err != nil {
		return fmt.Errorf("delete sso link request: %w", err)
	}
	return nil
}
