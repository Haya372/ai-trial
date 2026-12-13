// package repository (not repository_test): startDBSpan/endDBSpan are
// unexported plumbing with no public API surface worth exporting solely
// for tests.
//
//nolint:testpackage // tests unexported functions, see above
package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/google/uuid"
)

func TestToPgUUID_wrapsIDAsValid(t *testing.T) {
	id := uuid.New()

	got := toPgUUID(id)

	if !got.Valid {
		t.Fatal("expected Valid=true")
	}
	if got.Bytes != id {
		t.Errorf("expected Bytes=%v, got %v", id, got.Bytes)
	}
}

func TestCheckNotFound_reportsNotNotFound_whenErrNil(t *testing.T) {
	notFound, wasNoRows, err := checkNotFound(nil, errBoom)

	if notFound {
		t.Error("expected notFound=false for a nil error")
	}
	if wasNoRows {
		t.Error("expected wasNoRows=false for a nil error")
	}
	if err != nil {
		t.Errorf("expected nil error, got %v", err)
	}
}

func TestCheckNotFound_mapsToNotFoundErr_whenErrNoRows(t *testing.T) {
	notFound, wasNoRows, err := checkNotFound(pgx.ErrNoRows, errBoom)

	if !notFound {
		t.Error("expected notFound=true for pgx.ErrNoRows")
	}
	if !wasNoRows {
		t.Error("expected wasNoRows=true for pgx.ErrNoRows")
	}
	if !errors.Is(err, errBoom) {
		t.Errorf("expected mapped error %v, got %v", errBoom, err)
	}
}

func TestCheckNotFound_allowsNilNotFoundErr(t *testing.T) {
	notFound, wasNoRows, err := checkNotFound(pgx.ErrNoRows, nil)

	if !notFound {
		t.Error("expected notFound=true for pgx.ErrNoRows")
	}
	if !wasNoRows {
		t.Error("expected wasNoRows=true for pgx.ErrNoRows")
	}
	if err != nil {
		t.Errorf("expected nil mapped error, got %v", err)
	}
}

func TestCheckNotFound_passesThroughOtherErrors_unchanged(t *testing.T) {
	notFound, wasNoRows, err := checkNotFound(errBoom, errNotFoundTester)

	if !notFound {
		t.Error("expected notFound=true for a non-NoRows error")
	}
	if wasNoRows {
		t.Error("expected wasNoRows=false for a non-NoRows error")
	}
	if !errors.Is(err, errBoom) {
		t.Errorf("expected the original error %v unchanged, got %v", errBoom, err)
	}
}

var (
	errBoom           = errors.New("boom")
	errNotFoundTester = errors.New("not found sentinel")
)

func newTracedRepository(t *testing.T) (*baseRepository, *tracetest.InMemoryExporter) {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() {
		if err := tp.Shutdown(context.Background()); err != nil {
			t.Errorf("tp.Shutdown: %v", err)
		}
	})

	return &baseRepository{tracer: tp.Tracer("test")}, exp
}

func TestStartDBSpan_recordsNameAndAttributes(t *testing.T) {
	r, exp := newTracedRepository(t)

	_, span := r.startDBSpan(context.Background(), "SELECT", "events")
	span.End()

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Name != "db.query" {
		t.Errorf("expected span name db.query, got %s", spans[0].Name)
	}

	attrs := map[string]string{}
	for _, kv := range spans[0].Attributes {
		attrs[string(kv.Key)] = kv.Value.String()
	}
	if attrs["db.system"] != "postgresql" {
		t.Errorf("expected db.system=postgresql, got %q", attrs["db.system"])
	}
	if attrs["db.operation"] != "SELECT" {
		t.Errorf("expected db.operation=SELECT, got %q", attrs["db.operation"])
	}
	if attrs["db.table"] != "events" {
		t.Errorf("expected db.table=events, got %q", attrs["db.table"])
	}
}

func TestEndDBSpan_setsErrorStatus_whenErrNonNil(t *testing.T) {
	r, exp := newTracedRepository(t)

	_, span := r.startDBSpan(context.Background(), "SELECT", "events")
	endDBSpan(span, errBoom)

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Status.Code != codes.Error {
		t.Errorf("expected status Error, got %v", spans[0].Status.Code)
	}
}

func TestEndDBSpan_leavesStatusUnset_whenErrNil(t *testing.T) {
	r, exp := newTracedRepository(t)

	_, span := r.startDBSpan(context.Background(), "SELECT", "events")
	endDBSpan(span, nil)

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Status.Code == codes.Error {
		t.Error("expected status to not be Error")
	}
}

func TestEndDBSpanNotFound_leavesStatusUnset_forErrNoRows(t *testing.T) {
	r, exp := newTracedRepository(t)

	_, span := r.startDBSpan(context.Background(), "SELECT", "events")
	endDBSpanNotFound(span, pgx.ErrNoRows)

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Status.Code == codes.Error {
		t.Error("pgx.ErrNoRows is an expected outcome and must not mark the span as Error")
	}
}

func TestEndDBSpanNotFound_setsErrorStatus_forOtherErrors(t *testing.T) {
	r, exp := newTracedRepository(t)

	_, span := r.startDBSpan(context.Background(), "SELECT", "events")
	endDBSpanNotFound(span, errBoom)

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Status.Code != codes.Error {
		t.Errorf("expected status Error for a real failure, got %v", spans[0].Status.Code)
	}
}

func TestUniqueViolationConstraint(t *testing.T) {
	tests := []struct {
		name           string
		err            error
		wantConstraint string
		wantOK         bool
	}{
		{
			name:           "wrapped unique violation returns its constraint",
			err:            fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", ConstraintName: "idx_a"}),
			wantConstraint: "idx_a",
			wantOK:         true,
		},
		{
			name: "other SQLSTATE is not a unique violation",
			err:  &pgconn.PgError{Code: "23503", ConstraintName: "fk_a"},
		},
		{
			name: "non-pg error is not a unique violation",
			err:  pgx.ErrNoRows,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := uniqueViolationConstraint(tt.err)
			if got != tt.wantConstraint || ok != tt.wantOK {
				t.Errorf("uniqueViolationConstraint(%v) = (%q, %v), want (%q, %v)",
					tt.err, got, ok, tt.wantConstraint, tt.wantOK)
			}
		})
	}
}

func TestTxQuerier_rejectsContextWithoutTransaction(t *testing.T) {
	r := &baseRepository{}

	q, err := r.txQuerier(context.Background())

	if !errors.Is(err, errNoTransaction) {
		t.Errorf("expected errNoTransaction, got %v", err)
	}
	if q != nil {
		t.Errorf("expected no querier, got %v", q)
	}
}
