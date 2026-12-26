package response_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Haya372/ai-trial/backend/interface/handler/response"
)

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	var got map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return got
}

func TestWriteError_validationError_includesEmptyDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	response.WriteError(rec, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid request body")

	if got := string(decodeBody(t, rec)["details"]); got != "[]" {
		t.Errorf("details = %q, want []", got)
	}
}

func TestWriteError_otherCode_omitsDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	response.WriteError(rec, http.StatusNotFound, "NOT_FOUND", "Not found")

	if got, ok := decodeBody(t, rec)["details"]; ok {
		t.Errorf("details = %s, want none", got)
	}
}

func TestWriteErrorWithDetails_validationErrorWithNilDetails_includesEmptyDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	response.WriteErrorWithDetails(rec, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid", nil)

	if got := string(decodeBody(t, rec)["details"]); got != "[]" {
		t.Errorf("details = %q, want []", got)
	}
}

func TestWriteValidationError_nilDetails_includesEmptyDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	response.WriteValidationError(rec, nil)

	if got := string(decodeBody(t, rec)["details"]); got != "[]" {
		t.Errorf("details = %q, want []", got)
	}
}

func TestWriteValidationError_withDetails_writesThem(t *testing.T) {
	rec := httptest.NewRecorder()

	response.WriteValidationError(rec, []response.ErrorDetail{{Field: "name", Code: "REQUIRED", Message: "required"}})

	want := `[{"field":"name","code":"REQUIRED","message":"required"}]`
	if got := string(decodeBody(t, rec)["details"]); got != want {
		t.Errorf("details = %s, want %s", got, want)
	}
}
