package twofactorchallenge_test

import (
	"encoding/base64"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
)

func TestGenerateToken_returnsUnpaddedBase64URLOf32Bytes(t *testing.T) {
	token, err := twofactorchallenge.GenerateToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token.String())
	if err != nil {
		t.Fatalf("token %q is not unpadded base64url: %v", token.String(), err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded token length = %d bytes, want 32", len(raw))
	}
}

func TestNewToken_roundTripsTheGivenValue(t *testing.T) {
	if got := twofactorchallenge.NewToken("plain").String(); got != "plain" {
		t.Errorf("String() = %q, want %q", got, "plain")
	}
}

func TestToken_Hash_isHexEncodedSHA256(t *testing.T) {
	got := twofactorchallenge.NewToken("some-token").Hash()

	if want := securetoken.Hash("some-token"); got.String() != want {
		t.Errorf("Hash() = %q, want %q", got.String(), want)
	}
}

func TestNewTokenHash_roundTripsTheGivenValue(t *testing.T) {
	if got := twofactorchallenge.NewTokenHash("stored").String(); got != "stored" {
		t.Errorf("String() = %q, want %q", got, "stored")
	}
}
