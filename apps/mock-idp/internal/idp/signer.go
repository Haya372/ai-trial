package idp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
)

const algRS256 = "RS256"

type JWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type JWKS struct {
	Keys []JWK `json:"keys"`
}

// Signer signs ID tokens with RS256, which go-oidc accepts by default
// (SPEC-012). Implemented with the standard library so that this dev-only
// service adds no dependency to keep up to date.
type Signer struct {
	key *rsa.PrivateKey
	jwk JWK
}

func NewSigner(key *rsa.PrivateKey) *Signer {
	n := base64.RawURLEncoding.EncodeToString(key.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())

	return &Signer{
		key: key,
		jwk: JWK{Kty: "RSA", Use: "sig", Alg: algRS256, Kid: thumbprint(n, e), N: n, E: e},
	}
}

// thumbprint is the RFC 7638 JWK thumbprint: a kid that changes whenever the
// key does, so a relying party never reuses a cached key from an earlier run.
func thumbprint(n, e string) string {
	// The members must be in lexicographic order with no whitespace.
	sum := sha256.Sum256([]byte(`{"e":"` + e + `","kty":"RSA","n":"` + n + `"}`))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Signer) Sign(claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": algRS256, "kid": s.jwk.Kid, "typ": "JWT"})
	if err != nil {
		return "", fmt.Errorf("marshal header: %w", err)
	}

	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))

	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign: %w", err)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (s *Signer) JWKS() JWKS {
	return JWKS{Keys: []JWK{s.jwk}}
}
