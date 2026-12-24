package emailnotification_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	testAccountLockedURL = "https://app.example.com/password-reset/request?foo=1&bar=2"
	// The fragment key follows SPEC-011's reset link format; the value is a dummy.
	testPasswordResetURL = "https://app.example.com/password-reset#token=abc&x=1"
	// The fragment key follows SPEC-014's confirmation link format; the value is a dummy.
	testEmailChangeURL = "https://app.example.com/email-change#token=abc&x=1"
	testChangedAt      = "2026-12-09 19:00 JST"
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

func TestNewDefaultTemplateRegistry_emailChangeKeys(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tests := []struct {
		kind emailnotification.EmailKind
		key  string
	}{
		{emailnotification.EmailKindEmailChangeConfirmation, "confirmationUrl"},
		{emailnotification.EmailKindEmailChangeNotification, "changedAt"},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			tmpl, err := registry.Template(tt.kind)
			if err != nil {
				t.Fatalf("Template(%q) error = %v", tt.kind, err)
			}
			if got := tmpl.Keys(); len(got) != 1 || got[0] != tt.key {
				t.Errorf("Keys() = %q, want [%q]", got, tt.key)
			}
		})
	}
}

func TestNewDefaultTemplateRegistry_emailChangeConfirmationRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindEmailChangeConfirmation)
	if err != nil {
		t.Fatalf("Template(EmailKindEmailChangeConfirmation) error = %v", err)
	}

	got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamConfirmationURL: testEmailChangeURL,
	}))
	if err != nil {
		t.Fatalf("Render error = %v", err)
	}

	wantSubject := "メールアドレス変更の確認"
	if got.Subject != wantSubject {
		t.Errorf("Subject = %q, want %q", got.Subject, wantSubject)
	}

	wantBody := "メールアドレスの変更を受け付けました。\n" +
		"以下のリンクを開き、「変更を確定する」を押して変更を完了してください。\n" +
		testEmailChangeURL + "\n\n" +
		"このリンクの有効期限は24時間です。期限を過ぎた場合は、アカウント設定からもう一度申請してください。\n\n" +
		"変更を申請した覚えがない場合は、このメールを無視してください。メールアドレスは変更されません。\n"
	// The URL contains "&", so an exact match also shows it is not escaped.
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}
}

func TestNewDefaultTemplateRegistry_emailChangeNotificationRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindEmailChangeNotification)
	if err != nil {
		t.Fatalf("Template(EmailKindEmailChangeNotification) error = %v", err)
	}

	got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamChangedAt: testChangedAt,
	}))
	if err != nil {
		t.Fatalf("Render error = %v", err)
	}

	wantSubject := "メールアドレスが変更されました"
	if got.Subject != wantSubject {
		t.Errorf("Subject = %q, want %q", got.Subject, wantSubject)
	}

	wantBody := "お使いのアカウントの登録メールアドレスが変更されました。\n" +
		"変更日時: " + testChangedAt + "\n\n" +
		"ご自身で変更した覚えがない場合、第三者にアカウントを使われている可能性があります。\n"
	if got.Body != wantBody {
		t.Errorf("Body =\n%q\nwant\n%q", got.Body, wantBody)
	}
}

// The copy states the expiry in hours, so it must change whenever the
// domain constant does.
func TestNewDefaultTemplateRegistry_emailChangeExpiryMatchesDomainConstant(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tmpl, err := registry.Template(emailnotification.EmailKindEmailChangeConfirmation)
	if err != nil {
		t.Fatalf("Template error = %v", err)
	}
	got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
		emailnotification.ParamConfirmationURL: testEmailChangeURL,
	}))
	if err != nil {
		t.Fatalf("Render error = %v", err)
	}
	// The surrounding words are part of the match so that, say, 4 hours is
	// not found inside "24時間".
	want := fmt.Sprintf("有効期限は%d時間です", int(emailchangerequest.ExpiryDuration.Hours()))
	if !strings.Contains(got.Body, want) {
		t.Errorf("Body does not mention %q:\n%s", want, got.Body)
	}
}

const (
	testTwoFactorResetRequestURL = "https://app.example.com/password-reset/request?foo=1&bar=2"
	testTwoFactorOperatedAt      = "2026-12-24 10:30 JST"
)

func TestEmailKind_twoFactorKindValues(t *testing.T) {
	tests := []struct {
		kind emailnotification.EmailKind
		want string
	}{
		{emailnotification.EmailKindTwoFactorEnabled, "two_factor_enabled"},
		{emailnotification.EmailKindTwoFactorDisabled, "two_factor_disabled"},
		{emailnotification.EmailKindTwoFactorRecoveryCodesReissued, "two_factor_recovery_codes_reissued"},
	}
	for _, tt := range tests {
		if got := string(tt.kind); got != tt.want {
			t.Errorf("kind = %q, want %q", got, tt.want)
		}
	}
}

// Only the operation time and the reset request link are parameters, so the
// secret, the recovery codes and the registration URI cannot reach the
// email (SPEC-016).
func TestNewDefaultTemplateRegistry_twoFactorRender(t *testing.T) {
	registry, err := emailnotification.NewDefaultTemplateRegistry()
	if err != nil {
		t.Fatalf("NewDefaultTemplateRegistry error = %v", err)
	}
	tests := []struct {
		kind        emailnotification.EmailKind
		timeKey     string
		wantKeys    []string
		wantSubject string
		wantBody    string
	}{
		{
			kind:        emailnotification.EmailKindTwoFactorEnabled,
			timeKey:     "activatedAt",
			wantKeys:    []string{"activatedAt", emailnotification.ParamResetRequestURL},
			wantSubject: "2要素認証が有効になりました",
			wantBody: "お使いのアカウントで2要素認証が有効になりました。\n" +
				"有効にした日時: " + testTwoFactorOperatedAt + "\n\n" +
				"ご自身で操作した覚えがない場合、第三者にアカウントを使われている可能性があります。\n" +
				"以下のページからパスワードの再設定を申請してください。\n" +
				testTwoFactorResetRequestURL + "\n",
		},
		{
			kind:        emailnotification.EmailKindTwoFactorDisabled,
			timeKey:     "disabledAt",
			wantKeys:    []string{"disabledAt", emailnotification.ParamResetRequestURL},
			wantSubject: "2要素認証が無効になりました",
			wantBody: "お使いのアカウントで2要素認証が無効になりました。\n" +
				"無効にした日時: " + testTwoFactorOperatedAt + "\n\n" +
				"ご自身で操作した覚えがない場合、第三者にアカウントを使われている可能性があります。\n" +
				"以下のページからパスワードの再設定を申請してください。\n" +
				testTwoFactorResetRequestURL + "\n",
		},
		{
			kind:        emailnotification.EmailKindTwoFactorRecoveryCodesReissued,
			timeKey:     "reissuedAt",
			wantKeys:    []string{"reissuedAt", emailnotification.ParamResetRequestURL},
			wantSubject: "リカバリーコードが再発行されました",
			wantBody: "お使いのアカウントで2要素認証のリカバリーコードが再発行されました。\n" +
				"今までのリカバリーコードは使えなくなりました。\n" +
				"再発行した日時: " + testTwoFactorOperatedAt + "\n\n" +
				"ご自身で操作した覚えがない場合、第三者にアカウントを使われている可能性があります。\n" +
				"以下のページからパスワードの再設定を申請してください。\n" +
				testTwoFactorResetRequestURL + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			tmpl, err := registry.Template(tt.kind)
			if err != nil {
				t.Fatalf("Template(%q) error = %v", tt.kind, err)
			}
			if got := tmpl.Keys(); !slices.Equal(got, tt.wantKeys) {
				t.Errorf("Keys() = %q, want %q", got, tt.wantKeys)
			}
			got, err := tmpl.Render(emailnotification.NewTemplateParams(map[string]string{
				tt.timeKey:                             testTwoFactorOperatedAt,
				emailnotification.ParamResetRequestURL: testTwoFactorResetRequestURL,
			}))
			if err != nil {
				t.Fatalf("Render error = %v", err)
			}
			if got.Subject != tt.wantSubject {
				t.Errorf("Subject = %q, want %q", got.Subject, tt.wantSubject)
			}
			// The URL contains "&", so an exact match also shows it is not escaped.
			if got.Body != tt.wantBody {
				t.Errorf("Body =\n%q\nwant\n%q", got.Body, tt.wantBody)
			}
		})
	}
}
