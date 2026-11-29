package emailnotification_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	testAccountLockedURL = "https://app.example.com/password-reset/request?foo=1&bar=2"
	// The fragment key follows SPEC-011's reset link format; the value is a dummy.
	//nolint:gosec // G101: dummy reset link for a test, not a credential
	testPasswordResetURL = "https://app.example.com/password-reset#token=abc&x=1"
)

func TestNewDefaultTemplateRegistry_returnsWithoutError(t *testing.T) {
	_, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
}

func TestNewDefaultTemplateRegistry_accountLockedKeys(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindAccountLocked)
	if err != nil {
		t.Fatalf("Template(EmailKindAccountLocked) error = %v", err)
	}
	keys := tmpl.Keys()
	if len(keys) != 1 || keys[0] != emailnotification.ParamResetRequestURL {
		t.Errorf("Keys() = %v, want [%s]", keys, emailnotification.ParamResetRequestURL)
	}
}

func TestNewDefaultTemplateRegistry_passwordResetKeys(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindPasswordReset)
	if err != nil {
		t.Fatalf("Template(EmailKindPasswordReset) error = %v", err)
	}
	keys := tmpl.Keys()
	if len(keys) != 1 || keys[0] != emailnotification.ParamResetURL {
		t.Errorf("Keys() = %v, want [%s]", keys, emailnotification.ParamResetURL)
	}
}

//nolint:gosmopolitan // pins the shipped Japanese copy independently of the template files
func TestNewDefaultTemplateRegistry_accountLockedRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindAccountLocked)
	if err != nil {
		t.Fatalf("Template(EmailKindAccountLocked) error = %v", err)
	}

	got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamResetRequestURL: testAccountLockedURL,
	}))
	if err != nil {
		t.Fatalf("Render error = %v", err)
	}

	wantSubject := "アカウントをロックしました"
	if got.Subject != wantSubject {
		t.Errorf("Subject = %q, want %q", got.Subject, wantSubject)
	}

	wantBody := "パスワードの入力誤りが続いたため、お使いのアカウントを一時的にロックしました。\n" +
		"ロックは15分後に自動で解除されます。\n\n" +
		"パスワードをお忘れの場合は、以下のページから再設定を申請してください。\n" +
		testAccountLockedURL + "\n\n" +
		"ご自身で操作した覚えがない場合、第三者がログインを試みた可能性があります。\n" +
		"パスワードの再設定をおすすめします。\n"
	// The URL contains "&", so an exact match also shows it is not escaped.
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}
}

//nolint:gosmopolitan // pins the shipped Japanese copy independently of the template files
func TestNewDefaultTemplateRegistry_passwordResetRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindPasswordReset)
	if err != nil {
		t.Fatalf("Template(EmailKindPasswordReset) error = %v", err)
	}

	got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamResetURL: testPasswordResetURL,
	}))
	if err != nil {
		t.Fatalf("Render error = %v", err)
	}

	wantSubject := "パスワード再設定のご案内"
	if got.Subject != wantSubject {
		t.Errorf("Subject = %q, want %q", got.Subject, wantSubject)
	}

	wantBody := "パスワードの再設定を受け付けました。\n" +
		"以下のリンクから新しいパスワードを設定してください。\n" +
		testPasswordResetURL + "\n\n" +
		"このリンクの有効期限は30分です。期限を過ぎた場合は、もう一度申請してください。\n\n" +
		"再設定を申請した覚えがない場合は、このメールを無視してください。パスワードは変更されません。\n"
	// The URL contains "&", so an exact match also shows it is not escaped.
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}
}

// The copy states the lock and expiry durations in minutes, so it must
// change whenever the domain constants do.
//
//nolint:gosmopolitan // the minute unit is part of the shipped Japanese copy
func TestNewDefaultTemplateRegistry_durationsMatchDomainConstants(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tests := []struct {
		kind     emailnotification.EmailKind
		params   map[string]string
		duration time.Duration
	}{
		{
			emailnotification.EmailKindAccountLocked,
			map[string]string{emailnotification.ParamResetRequestURL: testAccountLockedURL},
			user.LockDuration,
		},
		{
			emailnotification.EmailKindPasswordReset,
			map[string]string{emailnotification.ParamResetURL: testPasswordResetURL},
			passwordresettoken.ExpiryDuration,
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			tmpl, err := registry.Template(tt.kind)
			if err != nil {
				t.Fatalf("Template(%q) error = %v", tt.kind, err)
			}
			got, err := tmpl.Render(emailnotification.NewTemplateParams(tt.params))
			if err != nil {
				t.Fatalf("Render error = %v", err)
			}
			want := fmt.Sprintf("%d分", int(tt.duration.Minutes()))
			if !strings.Contains(got.Body, want) {
				t.Errorf("Body does not mention %q:\n%s", want, got.Body)
			}
		})
	}
}
