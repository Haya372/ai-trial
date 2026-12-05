package handler

// WriteDomainErrorForTest exposes writeDomainError to the external test package
// so domainerror_test.go can exercise the unexported function without
// duplicating its logic (the function is shared across all handlers, so a
// single entry point in a _test.go file is enough).
var WriteDomainErrorForTest = writeDomainError
