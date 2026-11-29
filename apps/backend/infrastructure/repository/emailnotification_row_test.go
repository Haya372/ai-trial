//nolint:testpackage // email notification row mapping is unexported
package repository

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	en "github.com/Haya372/ai-trial/backend/domain/emailnotification"
	query "github.com/Haya372/ai-trial/backend/infrastructure/db/generated"
)

func pendingRow(now time.Time) query.EmailNotification {
	return query.EmailNotification{
		ID:             toPgUUID(uuid.New()),
		UserID:         toPgUUID(uuid.New()),
		RecipientEmail: "to@example.com",
		Kind:           "password_reset",
		Status:         "pending",
		TemplateParams: []byte(`{"reset_url":"https://example.com/r"}`),
		AttemptCount:   1,
		RequestedAt:    pgtype.Timestamptz{Time: now, Valid: true},
		NextAttemptAt:  pgtype.Timestamptz{Time: now.Add(time.Minute), Valid: true},
	}
}

func TestEmailNotificationFromRow_RestoresPendingRow(t *testing.T) {
	now := time.Now().UTC()
	row := pendingRow(now)

	n, err := emailNotificationFromRow(row)
	if err != nil {
		t.Fatalf("from row: %v", err)
	}
	if n.ID() != uuid.UUID(row.ID.Bytes) || n.UserID() != uuid.UUID(row.UserID.Bytes) {
		t.Errorf("ids = (%v, %v)", n.ID(), n.UserID())
	}
	if n.Recipient().String() != "to@example.com" || n.Kind() != "password_reset" {
		t.Errorf("recipient/kind = (%v, %v)", n.Recipient(), n.Kind())
	}
	if n.Status() != en.StatusPending || n.AttemptCount() != 1 || !n.RequestedAt().Equal(now) {
		t.Errorf("status/attempts/requested = (%v, %d, %v)", n.Status(), n.AttemptCount(), n.RequestedAt())
	}
	if next, ok := n.NextAttemptAt(); !ok || !next.Equal(now.Add(time.Minute)) {
		t.Errorf("next attempt at = (%v, %v)", next, ok)
	}
	if _, ok := n.SentAt(); ok {
		t.Error("expected no sent time")
	}
	if _, ok := n.LastFailureCode(); ok {
		t.Error("expected no failure code")
	}
	if n.TemplateParams().Values()["reset_url"] != "https://example.com/r" {
		t.Errorf("template params = %v", n.TemplateParams().Values())
	}
}

func TestEmailNotificationFromRow_RestoresFailedRow(t *testing.T) {
	row := pendingRow(time.Now().UTC())
	row.Status = "failed"
	row.NextAttemptAt = pgtype.Timestamptz{}
	row.LastFailureCode = pgtype.Text{String: "timeout", Valid: true}
	row.TemplateParams = []byte(`{}`)

	n, err := emailNotificationFromRow(row)
	if err != nil {
		t.Fatalf("from row: %v", err)
	}
	if code, ok := n.LastFailureCode(); !ok || code != en.FailureTimeout {
		t.Errorf("last failure code = (%v, %v), want (timeout, true)", code, ok)
	}
}

func TestEmailNotificationFromRow_RejectsInvalidRows(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*query.EmailNotification)
	}{
		{"malformed template params", func(r *query.EmailNotification) { r.TemplateParams = []byte(`{`) }},
		{"non-string template param", func(r *query.EmailNotification) { r.TemplateParams = []byte(`{"k":1}`) }},
		{"invalid recipient", func(r *query.EmailNotification) { r.RecipientEmail = "not-an-email" }},
		{"empty kind", func(r *query.EmailNotification) { r.Kind = "" }},
		{"unknown failure code", func(r *query.EmailNotification) {
			r.LastFailureCode = pgtype.Text{String: "bogus", Valid: true}
		}},
		{"unknown status", func(r *query.EmailNotification) { r.Status = "bogus" }},
		{"pending without next attempt", func(r *query.EmailNotification) { r.NextAttemptAt = pgtype.Timestamptz{} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := pendingRow(time.Now().UTC())
			tt.mutate(&row)
			if _, err := emailNotificationFromRow(row); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestEmailNotificationFromRow_KeepsRecipientOutOfError(t *testing.T) {
	row := pendingRow(time.Now().UTC())
	row.RecipientEmail = "secret-address"

	_, err := emailNotificationFromRow(row)
	if err == nil {
		t.Fatal("expected an error")
	}
	// The error is logged, and the recipient is personal data (SPEC-010).
	if strings.Contains(err.Error(), "secret-address") {
		t.Errorf("error %q contains the recipient", err)
	}
}

func TestEncodeTemplateParams_EncodesEmptyParamsAsEmptyObject(t *testing.T) {
	got, err := encodeTemplateParams(en.TemplateParams{})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	// The CHECK constraint compares terminal rows with '{}', so JSON null
	// would be rejected.
	if string(got) != "{}" {
		t.Errorf("encoded = %s, want {}", got)
	}
}
