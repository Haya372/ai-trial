package user

import "time"

// LockedRowVerdict is what the users row read with FOR UPDATE allows, for a
// password that was compared before the lock (SPEC-011).
type LockedRowVerdict int

const (
	// LockedRowAccepted means the comparison result decides the attempt.
	LockedRowAccepted LockedRowVerdict = iota
	// LockedRowLocked rejects the attempt without changing the account.
	LockedRowLocked
	// LockedRowPasswordChanged rejects the attempt without changing the
	// account: a password reset committed after the comparison, so its
	// result says nothing about the new password.
	LockedRowPasswordChanged
)

// JudgeLockedRow lives in the aggregate so the login and the SSO link apply
// the same rules to the locked row (SPEC-011, SPEC-012).
func JudgeLockedRow(current, compared User, now time.Time) LockedRowVerdict {
	if current.IsLocked(now) {
		return LockedRowLocked
	}
	if current.PasswordHash() != compared.PasswordHash() {
		return LockedRowPasswordChanged
	}
	return LockedRowAccepted
}

// ComparePasswordOnce always spends one bcrypt comparison: a malformed
// password and an account without a password are compared against the dummy
// hash, so neither answers faster than a wrong password (#240, SPEC-012).
func (u *userEntity) ComparePasswordOnce(plain string) error {
	password, err := NewLoginPassword(plain)
	if err != nil {
		return RejectMalformedPassword(plain)
	}
	if !u.HasPassword() {
		return CompareDummyPassword(password)
	}
	return u.ComparePassword(password)
}
