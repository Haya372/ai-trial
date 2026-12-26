package response

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type ErrorDetail struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []ErrorDetail `json:"details,omitempty"`
}

// validationErrorBody keeps details even when empty, because the OpenAPI
// ValidationErrorResponse requires it and generated clients read it as an array.
type validationErrorBody struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []ErrorDetail `json:"details"`
}

const codeValidation = "VALIDATION_ERROR"

func writeJSON(w http.ResponseWriter, status int, body errorBody) {
	var v any = body
	if body.Code == codeValidation {
		details := body.Details
		if details == nil {
			details = []ErrorDetail{}
		}
		v = validationErrorBody{Code: body.Code, Message: body.Message, Details: details}
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Code: code, Message: message})
}

func WriteValidationError(w http.ResponseWriter, details []ErrorDetail) {
	writeJSON(w, http.StatusBadRequest, errorBody{
		Code:    codeValidation,
		Message: "Validation failed",
		Details: details,
	})
}

// WriteErrorWithDetails writes an error response with a details slice, used
// when the error body carries structured sub-codes (e.g. conflict details).
func WriteErrorWithDetails(w http.ResponseWriter, status int, code, message string, details []ErrorDetail) {
	writeJSON(w, status, errorBody{Code: code, Message: message, Details: details})
}
