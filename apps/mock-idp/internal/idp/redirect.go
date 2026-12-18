package idp

import (
	"maps"
	"net/http"
	"net/url"
)

// The only redirect to a client URI lives in this file, so the gosec G710
// exclusion in .golangci.yml covers this one call and no other.

// redirectWithParams must only be called after the redirect URI has been
// checked against the registered ones.
func redirectWithParams(w http.ResponseWriter, r *http.Request, params, extra url.Values) {
	target, err := url.Parse(params.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)

		return
	}

	q := target.Query()
	maps.Copy(q, extra)

	if state := params.Get("state"); state != "" {
		q.Set("state", state)
	}

	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}
