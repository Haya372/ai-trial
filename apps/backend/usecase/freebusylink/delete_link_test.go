package freebusylink_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	fblmock "github.com/Haya372/ai-trial/backend/domain/freebusylink/generated"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/testutil"
)

func TestDeleteLinkCommand_Execute_DeletesUsersLinkInsideTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := fblmock.NewMockRepository(ctrl)
	userID := uuid.New()
	linkID := uuid.New()

	repo.EXPECT().DeleteByUser(testutil.InTx{}, linkID, userID).Return(nil)

	cmd := freebusylinkuc.NewDeleteLinkCommand(repo, &testutil.MarkingTxManager{})
	if err := cmd.Execute(context.Background(), userID, linkID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteLinkCommand_Execute_ReturnsRepositoryErrors(t *testing.T) {
	tests := []struct {
		name    string
		repoErr error
	}{
		// Covers a missing link, an already deleted one and another user's one.
		{name: "not found", repoErr: freebusylink.ErrFreeBusyLinkNotFound},
		{name: "db failure", repoErr: errDBFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := fblmock.NewMockRepository(ctrl)
			repo.EXPECT().DeleteByUser(gomock.Any(), gomock.Any(), gomock.Any()).Return(tt.repoErr)

			cmd := freebusylinkuc.NewDeleteLinkCommand(repo, &testutil.MarkingTxManager{})
			err := cmd.Execute(context.Background(), uuid.New(), uuid.New())

			if !errors.Is(err, tt.repoErr) {
				t.Errorf("got %v, want %v", err, tt.repoErr)
			}
		})
	}
}
