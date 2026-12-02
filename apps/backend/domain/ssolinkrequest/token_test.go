package ssolinkrequest_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
)

func TestGenerateToken_returnsUnpaddedBase64URLOf32Bytes(t *testing.T) {
	token, err := ssolinkrequest.GenerateToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token.String())
	if err != nil {
		t.Fatalf("token is not unpadded base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded token length = %d bytes, want 32", len(raw))
	}
}

func TestNewToken_roundTripsTheGivenValue(t *testing.T) {
	if got := ssolinkrequest.NewToken("plain-token").String(); got != "plain-token" {
		t.Errorf("String() = %q, want %q", got, "plain-token")
	}
}

func TestToken_Hash_isHexEncodedSHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("some-token"))
	want := hex.EncodeToString(sum[:])

	if got := ssolinkrequest.NewToken("some-token").Hash(); got.String() != want {
		t.Errorf("Hash() = %q, want %q", got.String(), want)
	}
}

func TestNewTokenHash_roundTripsTheGivenValue(t *testing.T) {
	if got := ssolinkrequest.NewTokenHash("stored-hash").String(); got != "stored-hash" {
		t.Errorf("String() = %q, want %q", got, "stored-hash")
	}
}
