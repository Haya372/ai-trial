package auth_test

import (
	"errors"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

func TestNewWebAppOrigin_valid(t *testing.T) {
	tests := []struct {
		raw              string
		wantResetRequest string
	}{
		{"http://localhost:5173", "http://localhost:5173/password-reset/request"},
		{"https://app.example.com", "https://app.example.com/password-reset/request"},
		{"https://app.example.com:8443", "https://app.example.com:8443/password-reset/request"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			o, err := authuc.NewWebAppOrigin(tt.raw)
			if err != nil {
				t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
			}
			if got := o.ResetRequestURL(); got != tt.wantResetRequest {
				t.Errorf("ResetRequestURL() = %q, want %q", got, tt.wantResetRequest)
			}
		})
	}
}

func TestWebAppOrigin_ResetURL(t *testing.T) {
	o, err := authuc.NewWebAppOrigin("https://app.example.com:8443")
	if err != nil {
		t.Fatalf("NewWebAppOrigin() unexpected error: %v", err)
	}
	got := o.ResetURL(passwordresettoken.NewToken("abc-_123"))
	if want := "https://app.example.com:8443/password-reset#token=abc-_123"; got != want {
		t.Errorf("ResetURL() = %q, want %q", got, want)
	}
}

func TestNewWebAppOrigin_invalid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"unparsable", "http://[::1"},
		{"no scheme", "app.example.com"},
		{"unsupported scheme", "ftp://app.example.com"},
		{"empty host", "https://"},
		{"opaque", "https:app.example.com"},
		{"userinfo", "https://user:pass@app.example.com"},
		{"trailing slash", "https://app.example.com/"},
		{"path", "https://app.example.com/app"},
		{"query", "https://app.example.com?x=1"},
		{"empty query", "https://app.example.com?"},
		{"fragment", "https://app.example.com#top"},
		{"empty fragment", "https://app.example.com#"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := authuc.NewWebAppOrigin(tt.raw); !errors.Is(err, authuc.ErrInvalidWebAppOrigin) {
				t.Errorf("NewWebAppOrigin(%q) error = %v, want ErrInvalidWebAppOrigin", tt.raw, err)
			}
		})
	}
}
