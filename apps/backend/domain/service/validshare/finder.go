// Package validshare finds a share that its token still opens.
package validshare

import (
	"context"

	"github.com/Haya372/ai-trial/backend/domain/eventshare"
)

type Finder struct {
	repo eventshare.Repository
}

func NewFinder(repo eventshare.Repository) *Finder {
	return &Finder{repo: repo}
}

// Find returns eventshare.ErrEventShareExpired for an expired share, which
// eventshare.Repository.FindByToken still returns.
func (f *Finder) Find(ctx context.Context, token eventshare.Token) (eventshare.EventShare, error) {
	share, err := f.repo.FindByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if share.IsExpired() {
		return nil, eventshare.ErrEventShareExpired
	}
	return share, nil
}
