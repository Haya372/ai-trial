package securetoken_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
)

func TestGenerate_returnsUnpaddedBase64URLOf32RandomBytes(t *testing.T) {
	got, err := securetoken.Generate()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("Generate() = %q is not unpadded base64url: %v", got, err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded length = %d bytes, want 32", len(raw))
	}
}

func TestGenerate_returnsDifferentValuesEachCall(t *testing.T) {
	first, err := securetoken.Generate()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, err := securetoken.Generate()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first == second {
		t.Fatalf("expected two calls to differ, both were %q", first)
	}
}

func TestHash_isHexEncodedSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("some-token"))
	want := hex.EncodeToString(sum[:])

	if got := securetoken.Hash("some-token"); got != want {
		t.Errorf("Hash() = %q, want %q", got, want)
	}
}
