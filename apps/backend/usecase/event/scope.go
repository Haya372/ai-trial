package event

// Scope values of PUT and DELETE /events/{id}. An omitted scope is "".
const (
	scopeSingle = "single"
	scopeFuture = "future"
	scopeAll    = "all"
)

// validateScope depends only on the request, so the commands call it before
// the transaction.
func validateScope(scope string) error {
	switch scope {
	case "", scopeSingle, scopeFuture, scopeAll:
		return nil
	default:
		return validationDetail("scope", "INVALID_FORMAT", "scope must be single, future or all")
	}
}

// checkOneOffScope rejects the scopes that need a series.
func checkOneOffScope(scope string) error {
	if scope == scopeFuture || scope == scopeAll {
		return validationDetail("scope", "NOT_IN_SERIES", "The event does not belong to a series")
	}
	return nil
}

func scopeRequired() error {
	return validationDetail("scope", "REQUIRED", "scope is required for an occurrence of a series")
}

func scopeNotAllowed() error {
	return validationDetail("scope", "SCOPE_NOT_ALLOWED", "The scope cannot apply this change to the recurrence")
}
