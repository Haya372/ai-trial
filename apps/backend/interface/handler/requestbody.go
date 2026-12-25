package handler

import (
	"encoding/json"
	"io"
	"net/http"
)

// decodeJSONBody decodes the request body into dst as a single JSON value.
// json.Decoder.Decode stops after the first value and accepts a body such as
// `{...}xyz`; json.Unmarshal rejects anything but whitespace after the value.
func decodeJSONBody(r *http.Request, dst any) error {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
