package emailchangerequest

import "github.com/Haya372/ai-trial/backend/domain/securetoken"

// Token is the plaintext token of a confirmation link. It is embedded only in
// the confirmation e-mail; callers must persist only its Hash() and must not
// log it.
type Token struct {
	value string
}

// GenerateToken returns a new random plaintext token (ADR-033).
func GenerateToken() (Token, error) {
	v, err := securetoken.Generate()
	if err != nil {
		return Token{}, err
	}
	return Token{value: v}, nil
}

// NewToken wraps a plaintext token value submitted by a client so it can be
// hashed and looked up.
func NewToken(value string) Token {
	return Token{value: value}
}

func (t Token) String() string { return t.value }

// Hash returns the value stored and looked up instead of the plaintext
// (ADR-033).
func (t Token) Hash() TokenHash {
	return TokenHash{value: securetoken.Hash(t.value)}
}

// TokenHash is the stored hash of a plaintext Token. It must not be logged
// either, so it never appears in error messages.
type TokenHash struct {
	value string
}

// NewTokenHash wraps a hash value read from storage.
func NewTokenHash(value string) TokenHash {
	return TokenHash{value: value}
}

func (h TokenHash) String() string { return h.value }
