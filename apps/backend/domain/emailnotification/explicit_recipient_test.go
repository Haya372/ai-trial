package emailnotification_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const (
	kindConfirm   = emailnotification.EmailKindEmailChangeConfirmation
	newAddress    = "new-address@example.com"
	confirmParam  = "https://app.example.com/email-change#token=dummy"
	confirmKeyURL = emailnotification.ParamConfirmationURL
)

func newExplicitRegistry(t *testing.T) emailnotification.TemplateRegistry {
	t.Helper()
	return emailnotification.NewTemplateRegistry(map[emailnotification.EmailKind]emailnotification.EmailTemplate{
		kindReset:   mustTemplate(t, "Hi", bodyURL, keyURL),
		kindConfirm: mustTemplate(t, "Hi", "{{.confirmationUrl}}", confirmKeyURL),
	})
}

func confirmParams() emailnotification.TemplateParams {
	return emailnotification.NewTemplateParams(map[string]string{confirmKeyURL: confirmParam})
}

func TestEmailKind_AllowsExplicitRecipient(t *testing.T) {
	tests := []struct {
		kind emailnotification.EmailKind
		want bool
	}{
		{emailnotification.EmailKindAccountLocked, false},
		{emailnotification.EmailKindPasswordReset, false},
		{emailnotification.EmailKindEmailChangeConfirmation, true},
		{emailnotification.EmailKindEmailChangeNotification, false},
		{emailnotification.EmailKindTwoFactorEnabled, false},
		{emailnotification.EmailKindTwoFactorDisabled, false},
		{emailnotification.EmailKindTwoFactorRecoveryCodesReissued, false},
		{"unknown_kind", false},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			if got := tt.kind.AllowsExplicitRecipient(); got != tt.want {
				t.Errorf("AllowsExplicitRecipient() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEmailKind_newKindValues(t *testing.T) {
	if got := string(emailnotification.EmailKindEmailChangeConfirmation); got != "email_change_confirmation" {
		t.Errorf("EmailKindEmailChangeConfirmation = %q", got)
	}
	if got := string(emailnotification.EmailKindEmailChangeNotification); got != "email_change_notification" {
		t.Errorf("EmailKindEmailChangeNotification = %q", got)
	}
}

// A kind that needs an explicit recipient sent to the registered address
// would deliver, for example, an email change confirmation link to the old
// address instead of the one being verified.
func TestNew_rejectsKindRequiringExplicitRecipient(t *testing.T) {
	n, err := emailnotification.New(
		uuid.New(), newRecipient(t), kindConfirm, confirmParams(), newExplicitRegistry(t), baseTime,
	)

	if !errors.Is(err, emailnotification.ErrExplicitRecipientRequired) {
		t.Fatalf("New error = %v, want ErrExplicitRecipientRequired", err)
	}
	if n != nil {
		t.Errorf("New returned a notification with an error: %v", n)
	}
}

func TestNewToAddress_snapshotsTheGivenRecipient(t *testing.T) {
	id := uuid.New()
	u := newRecipient(t)

	n, err := emailnotification.NewToAddress(
		id, u, kindConfirm, confirmParams(), newExplicitRegistry(t), baseTime, user.Email(newAddress),
	)
	if err != nil {
		t.Fatalf("NewToAddress error = %v", err)
	}

	if n.ID() != id || n.UserID() != u.ID() {
		t.Errorf("ID/UserID = %v/%v, want %v/%v", n.ID(), n.UserID(), id, u.ID())
	}
	if n.Recipient().String() != newAddress {
		t.Errorf("Recipient() = %q, want %q", n.Recipient().String(), newAddress)
	}
	if n.Kind() != kindConfirm {
		t.Errorf("Kind() = %v", n.Kind())
	}
	if n.Status() != emailnotification.StatusPending || n.AttemptCount() != 0 {
		t.Errorf("Status/AttemptCount = %v/%d, want pending/0", n.Status(), n.AttemptCount())
	}
	if !n.RequestedAt().Equal(baseTime) {
		t.Errorf("RequestedAt() = %v, want %v", n.RequestedAt(), baseTime)
	}
	if next, ok := n.NextAttemptAt(); !ok || !next.Equal(baseTime) {
		t.Errorf("NextAttemptAt() = %v, %v, want %v, true", next, ok, baseTime)
	}
	if n.TemplateParams().Values()[confirmKeyURL] != confirmParam {
		t.Errorf("TemplateParams() = %v", n.TemplateParams().Values())
	}
}

func TestNewToAddress_rejectsInvalidRequests(t *testing.T) {
	const badAddress = "not-an-address"
	tests := []struct {
		name      string
		recipient user.User
		kind      emailnotification.EmailKind
		params    emailnotification.TemplateParams
		address   user.Email
		wantErr   error
	}{
		{
			"no user", nil, kindConfirm, confirmParams(), newAddress,
			emailnotification.ErrNoRecipient,
		},
		{
			"kind not allowing explicit recipient", newRecipient(t), kindReset,
			emailnotification.NewTemplateParams(map[string]string{keyURL: confirmParam}), newAddress,
			emailnotification.ErrExplicitRecipientNotAllowed,
		},
		{
			"invalid address", newRecipient(t), kindConfirm, confirmParams(), badAddress,
			emailnotification.ErrInvalidRecipient,
		},
		{
			"invalid params", newRecipient(t), kindConfirm,
			emailnotification.NewTemplateParams(map[string]string{}), newAddress,
			emailnotification.ErrInvalidTemplateParams,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := emailnotification.NewToAddress(
				uuid.New(), tt.recipient, tt.kind, tt.params, newExplicitRegistry(t), baseTime, tt.address,
			)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewToAddress error = %v, want %v", err, tt.wantErr)
			}
			if n != nil {
				t.Errorf("NewToAddress returned a notification with an error: %v", n)
			}
			// The address is personal data and the URL carries the token.
			msg := err.Error()
			if strings.Contains(msg, string(tt.address)) || strings.Contains(msg, confirmParam) {
				t.Errorf("error %q leaks the address or a param value", msg)
			}
			// Like ErrInvalidRecipient, a code shared with client-input
			// errors would make handlers answer a caller bug with 400.
			_, isDomainErr := errors.AsType[*domain.DomainError](err)
			if isDomainErr && !errors.Is(err, emailnotification.ErrInvalidTemplateParams) {
				t.Errorf("error %v wraps a DomainError", err)
			}
		})
	}
}

// Choosing the wrong API for a kind is a caller bug, not bad input, so
// these must not be DomainErrors that handlers map to 4xx.
func TestExplicitRecipientErrors_areNotDomainErrors(t *testing.T) {
	for _, err := range []error{
		emailnotification.ErrExplicitRecipientRequired, emailnotification.ErrExplicitRecipientNotAllowed,
	} {
		if de, ok := errors.AsType[*domain.DomainError](err); ok {
			t.Errorf("%v is a DomainError with code %q", err, de.Code())
		}
	}
}
