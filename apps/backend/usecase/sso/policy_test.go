package sso_test

import (
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

func TestAuthorizationPolicy(t *testing.T) {
	// SPEC-012: 認可リクエストの作成は同一IPアドレスから直近10分間で30回まで
	p := sso.AuthorizationPolicy
	if p.Name != "sso_authorization" {
		t.Errorf("Name = %q, want %q", p.Name, "sso_authorization")
	}
	if p.Limit != 30 {
		t.Errorf("Limit = %d, want 30", p.Limit)
	}
	if p.Window != 10*time.Minute {
		t.Errorf("Window = %v, want 10m", p.Window)
	}
}
