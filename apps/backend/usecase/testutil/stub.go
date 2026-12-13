package testutil

import (
	"context"
	"errors"
	"time"
)

// StubTxManager executes the function directly without a real transaction.
// Use in unit tests where actual DB transactions are not needed.
type StubTxManager struct{}

func (s *StubTxManager) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// FixedClock is a usecase.Clock that always returns Time.
// Use in unit tests to make time-dependent logic deterministic.
type FixedClock struct {
	Time time.Time
}

func (c FixedClock) Now() time.Time { return c.Time }

type inTxKey struct{}

// ErrNestedTx mirrors the real transaction manager's refusal to nest
// RunInTx (ADR-047).
var ErrNestedTx = errors.New("RunInTx must not be nested")

// MarkingTxManager runs fn directly, like StubTxManager, but marks the
// context it hands to fn so InTx can tell whether a repository call ran
// inside the transaction, and rejects a nested RunInTx (ADR-047).
type MarkingTxManager struct{}

func (m *MarkingTxManager) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if (InTx{}).Matches(ctx) {
		return ErrNestedTx
	}
	return fn(context.WithValue(ctx, inTxKey{}, true))
}

// InTx is a gomock matcher for a context handed out by MarkingTxManager.
// Wrap it in gomock.Not to require a context outside the transaction.
type InTx struct{}

func (InTx) Matches(x any) bool {
	ctx, ok := x.(context.Context)
	return ok && ctx.Value(inTxKey{}) == true
}

func (InTx) String() string { return "context inside the transaction" }
