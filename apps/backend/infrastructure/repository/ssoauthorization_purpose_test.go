package repository_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
)

func TestSSOAuthorizationRepository_Create_reauthRequest_returnsError(t *testing.T) {
	a, _, err := ssoauthorization.IssueForReauth("mock", strings.Repeat("a", 43), uuid.New(), time.Now())
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	// There is no pool, so reaching the database panics.
	repo := repository.NewSSOAuthorizationRepository(nil, noop.NewTracerProvider())

	if err := repo.Create(t.Context(), a); err == nil {
		t.Error("Create() error = nil, want an error while purpose cannot be stored")
	}
}
