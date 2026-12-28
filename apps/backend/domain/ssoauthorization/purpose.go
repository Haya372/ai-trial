package ssoauthorization

// Purpose is what an authorization request is for. Its values are managed here
// rather than by a database constraint.
type Purpose string

const (
	// PurposeLogin covers signing in, signing up and linking.
	PurposeLogin Purpose = "login"
	// PurposeReauth confirms the identity of a signed-in user who has no password.
	PurposeReauth Purpose = "reauth"
)
