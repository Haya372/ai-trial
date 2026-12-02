package ssoauthorization

import "github.com/Haya372/ai-trial/backend/domain/securetoken"

// State is the plaintext state of an authorization request. It goes only to
// the IdP and the sso_state cookie; callers persist only its Hash() and must
// not log it.
type State struct {
	value string
}

// GenerateState returns a new random state (ADR-033).
func GenerateState() (State, error) {
	v, err := securetoken.Generate()
	if err != nil {
		return State{}, err
	}
	return State{value: v}, nil
}

// NewState wraps a state value sent back by a client so it can be hashed and
// looked up.
func NewState(value string) State {
	return State{value: value}
}

func (s State) String() string { return s.value }

func (s State) Hash() StateHash {
	return StateHash{value: securetoken.Hash(s.value)}
}

// StateHash is the stored hash of a State. It must not be logged either, so it
// never appears in error messages.
type StateHash struct {
	value string
}

// NewStateHash wraps a hash value read from storage.
func NewStateHash(value string) StateHash {
	return StateHash{value: value}
}

func (h StateHash) String() string { return h.value }
