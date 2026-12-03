package sso_test

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/mock/gomock"

	ssolinkrequestmock "github.com/Haya372/ai-trial/backend/domain/ssolinkrequest/generated"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

func TestCancelLinkCommand_Execute_DeletesByTokenHash(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().DeleteByTokenHash(gomock.Any(), linkToken.Hash()).Return(nil)

	if err := sso.NewCancelLinkCommand(repo).Execute(context.Background(), linkToken); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCancelLinkCommand_Execute_RepoError_Propagates(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := ssolinkrequestmock.NewMockRepository(ctrl)
	repo.EXPECT().DeleteByTokenHash(gomock.Any(), gomock.Any()).Return(errLinkDBFail)

	err := sso.NewCancelLinkCommand(repo).Execute(context.Background(), linkToken)
	if !errors.Is(err, errLinkDBFail) {
		t.Errorf("expected wrapped db error, got %v", err)
	}
}
