package idp_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/mock-idp/internal/idp"
)

func newTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

func decodeSegment(t *testing.T, segment string, v any) {
	t.Helper()

	raw, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		t.Fatalf("decode segment %q: %v", segment, err)
	}

	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("unmarshal segment %q: %v", raw, err)
	}
}

// publicKeyFromJWK rebuilds the key the way a relying party does, so the
// test fails if the JWKS does not describe the signing key.
func publicKeyFromJWK(t *testing.T, jwk idp.JWK) *rsa.PublicKey {
	t.Helper()

	n, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil {
		t.Fatalf("decode n: %v", err)
	}

	e, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil {
		t.Fatalf("decode e: %v", err)
	}

	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
}

func TestSigner_Sign_ProducesRS256TokenVerifiableWithJWKS(t *testing.T) {
	signer := idp.NewSigner(newTestKey(t))

	token, err := signer.Sign(map[string]any{"sub": "abc", "email_verified": true})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d segments, want 3: %q", len(parts), token)
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	decodeSegment(t, parts[0], &header)

	jwks := signer.JWKS()
	if len(jwks.Keys) != 1 {
		t.Fatalf("JWKS has %d keys, want 1", len(jwks.Keys))
	}

	jwk := jwks.Keys[0]
	if header.Alg != "RS256" || header.Typ != "JWT" || header.Kid == "" || header.Kid != jwk.Kid {
		t.Errorf("header = %+v, want alg RS256, typ JWT and kid %q", header, jwk.Kid)
	}

	if jwk.Kty != "RSA" || jwk.Use != "sig" || jwk.Alg != "RS256" {
		t.Errorf("jwk = %+v, want kty RSA, use sig, alg RS256", jwk)
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(publicKeyFromJWK(t, jwk), crypto.SHA256, digest[:], sig); err != nil {
		t.Errorf("signature does not verify with the JWKS key: %v", err)
	}

	var claims map[string]any
	decodeSegment(t, parts[1], &claims)

	if claims["sub"] != "abc" || claims["email_verified"] != true {
		t.Errorf("claims = %v, want sub abc and email_verified true", claims)
	}
}
