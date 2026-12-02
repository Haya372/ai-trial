package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Haya372/ai-trial/backend/interface/handler/response"
)

// errDetailCodeInvalidFormat is the details[].code of ValidationErrorDetail in the OpenAPI schema.
const errDetailCodeInvalidFormat = "INVALID_FORMAT"

var errNotUTCDateTime = errors.New("datetime must be RFC 3339 in UTC ending with Z")

// parseUTCDateTime accepts only RFC 3339 strings ending with "Z" so that the API
// carries a single datetime notation (ADR-036), even for offsets equivalent to UTC.
func parseUTCDateTime(s string) (time.Time, error) {
	if !strings.HasSuffix(s, "Z") {
		return time.Time{}, errNotUTCDateTime
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, errNotUTCDateTime
	}
	return t, nil
}

// bodyDateTime is a datetime field of a JSON request body, read as a string.
// value is nil when the field is absent.
type bodyDateTime struct {
	field string
	value *string
}

// nonUTCDateTimeError names the body field that broke ADR-036, so the
// response can point the client at it instead of rejecting the whole body.
type nonUTCDateTimeError struct {
	field string
}

func (e *nonUTCDateTimeError) Error() string {
	return e.field + ": " + errNotUTCDateTime.Error()
}

// requireUTCDateTimes applies parseUTCDateTime to datetime fields of a JSON request body.
// encoding/json decodes any RFC 3339 offset into time.Time, so the body has to be
// re-read with these fields as strings to enforce ADR-036.
func requireUTCDateTimes(fields ...bodyDateTime) error {
	for _, f := range fields {
		if f.value == nil {
			continue
		}
		if _, err := parseUTCDateTime(*f.value); err != nil {
			return &nonUTCDateTimeError{field: f.field}
		}
	}
	return nil
}

// writeInvalidBody answers a request body that could not be decoded or
// broke ADR-036. Only the latter knows its field, so only it gets details.
func writeInvalidBody(w http.ResponseWriter, err error) {
	if ne, ok := errors.AsType[*nonUTCDateTimeError](err); ok {
		response.WriteValidationError(w, []response.ErrorDetail{{
			Field:   ne.field,
			Code:    errDetailCodeInvalidFormat,
			Message: "Datetime must be RFC 3339 in UTC ending with Z",
		}})
		return
	}
	response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
}
