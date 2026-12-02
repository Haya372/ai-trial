package ssoauthorization_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
)

func TestGenerateState_returnsUnpaddedBase64URLOf32Bytes(t *testing.T) {
	state, err := ssoauthorization.GenerateState()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(state.String())
	if err != nil {
		t.Fatalf("state is not unpadded base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded state length = %d bytes, want 32", len(raw))
	}
}

func TestNewState_roundTripsTheGivenValue(t *testing.T) {
	if got := ssoauthorization.NewState("plain-state").String(); got != "plain-state" {
		t.Errorf("String() = %q, want %q", got, "plain-state")
	}
}

func TestState_Hash_isHexEncodedSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("some-state"))
	want := hex.EncodeToString(sum[:])

	if got := ssoauthorization.NewState("some-state").Hash(); got.String() != want {
		t.Errorf("Hash() = %q, want %q", got.String(), want)
	}
}

func TestNewStateHash_roundTripsTheGivenValue(t *testing.T) {
	if got := ssoauthorization.NewStateHash("stored-hash").String(); got != "stored-hash" {
		t.Errorf("String() = %q, want %q", got, "stored-hash")
	}
}
