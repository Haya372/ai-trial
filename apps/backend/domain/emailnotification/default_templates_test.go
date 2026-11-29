package emailnotification_test

import (
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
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

//nolint:gosmopolitan // the expected text pins the Japanese copy fixed by SPEC-011 independently of the template files
func TestNewDefaultTemplateRegistry_accountLockedRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, _ := registry.Template(emailnotification.EmailKindAccountLocked)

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
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}

	if strings.Contains(got.Body, "&amp;") {
		t.Errorf("Body contains HTML-escaped ampersand: %q", got.Body)
	}
}

//nolint:gosmopolitan // the expected text pins the Japanese copy fixed by SPEC-011 independently of the template files
func TestNewDefaultTemplateRegistry_passwordResetRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, _ := registry.Template(emailnotification.EmailKindPasswordReset)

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
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}

	if strings.Contains(got.Body, "&amp;") {
		t.Errorf("Body contains HTML-escaped ampersand: %q", got.Body)
	}
}
