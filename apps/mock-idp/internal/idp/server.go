// Package idp implements a minimal OpenID Connect provider for local
// development and E2E tests. It must never be used in production.
package idp

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	CodeTTL    = time.Minute
	IDTokenTTL = 5 * time.Minute

	responseTypeCode = "code"
	claimEmail       = "email"
	paramError       = "error"
)

// authorizeParamNames are carried from the authorization request into the
// login form, so that the POST is validated the same way as the GET.
var authorizeParamNames = []string{
	"response_type", "client_id", "redirect_uri", "scope",
	"state", "nonce", "code_challenge", "code_challenge_method",
}

//go:embed authorize.html
var authorizeHTML string

var authorizeTemplate = template.Must(template.New("authorize").Parse(authorizeHTML))

type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURIs []string
}

type authCode struct {
	redirectURI   string
	codeChallenge string
	nonce         string
	email         string
	name          string
	emailVerified bool
	authTime      time.Time
	expiresAt     time.Time
}

type server struct {
	cfg    Config
	signer *Signer
	now    func() time.Time

	mu    sync.Mutex
	codes map[string]authCode
}

func NewServer(cfg Config, signer *Signer, now func() time.Time) http.Handler {
	s := &server{cfg: cfg, signer: signer, now: now, codes: map[string]authCode{}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("GET /jwks", s.jwks)
	mux.HandleFunc("GET /authorize", s.showAuthorize)
	mux.HandleFunc("POST /authorize", s.submitAuthorize)
	mux.HandleFunc("POST /token", s.token)

	return mux
}

func (s *server) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                s.cfg.Issuer,
		"authorization_endpoint":                s.cfg.Issuer + "/authorize",
		"token_endpoint":                        s.cfg.Issuer + "/token",
		"jwks_uri":                              s.cfg.Issuer + "/jwks",
		"response_types_supported":              []string{responseTypeCode},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{algRS256},
		"scopes_supported":                      []string{"openid", claimEmail, "profile"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"claims_supported": []string{
			"iss", "sub", "aud", "exp", "iat", "auth_time", "nonce", claimEmail, "email_verified", "name",
		},
	})
}

func (s *server) jwks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.signer.JWKS())
}

type authorizePage struct {
	Params        map[string]string
	Email         string
	Name          string
	EmailVerified bool
	MissingEmail  bool
}

// showAuthorize always asks for a login, so every request already behaves as
// prompt=login and max_age=0 require.
func (s *server) showAuthorize(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	if !s.validateAuthorize(w, r, params) {
		return
	}

	renderAuthorize(w, http.StatusOK, authorizePage{Params: pick(params), EmailVerified: true})
}

func (s *server) submitAuthorize(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)

		return
	}

	form := r.PostForm
	if !s.validateAuthorize(w, r, form) {
		return
	}

	if form.Get("action") == "cancel" {
		redirectWithParams(w, r, form, url.Values{paramError: {"access_denied"}})

		return
	}

	email := form.Get(claimEmail)
	if email == "" {
		renderAuthorize(w, http.StatusBadRequest, authorizePage{
			Params:        pick(form),
			Name:          form.Get("name"),
			EmailVerified: form.Get("email_verified") != "",
			MissingEmail:  true,
		})

		return
	}

	code := rand.Text()
	now := s.now()

	s.mu.Lock()
	s.codes[code] = authCode{
		redirectURI:   form.Get("redirect_uri"),
		codeChallenge: form.Get("code_challenge"),
		nonce:         form.Get("nonce"),
		email:         email,
		name:          form.Get("name"),
		emailVerified: form.Get("email_verified") != "",
		authTime:      now,
		expiresAt:     now.Add(CodeTTL),
	}
	s.mu.Unlock()

	redirectWithParams(w, r, form, url.Values{responseTypeCode: {code}})
}

// validateAuthorize writes the error response and returns false when the
// request is invalid. An unknown client or redirect URI is answered here
// instead of by redirecting, so the service cannot be used as an open
// redirector (RFC 6749 section 4.1.2.1).
func (s *server) validateAuthorize(w http.ResponseWriter, r *http.Request, params url.Values) bool {
	if params.Get("client_id") != s.cfg.ClientID || !slices.Contains(s.cfg.RedirectURIs, params.Get("redirect_uri")) {
		http.Error(w, "unknown client_id or unregistered redirect_uri", http.StatusBadRequest)

		return false
	}

	var errCode string

	switch {
	case params.Get("response_type") != responseTypeCode:
		errCode = "unsupported_response_type"
	case !slices.Contains(strings.Fields(params.Get("scope")), "openid"):
		errCode = "invalid_scope"
	case params.Get("code_challenge") == "" || params.Get("code_challenge_method") != "S256":
		errCode = "invalid_request"
	default:
		return true
	}

	redirectWithParams(w, r, params, url.Values{paramError: {errCode}})

	return false
}

func (s *server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeTokenError(w, http.StatusBadRequest, "invalid_request")

		return
	}

	if !s.authenticateClient(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="mock-idp"`)
		writeTokenError(w, http.StatusUnauthorized, "invalid_client")

		return
	}

	if r.PostForm.Get("grant_type") != "authorization_code" {
		writeTokenError(w, http.StatusBadRequest, "unsupported_grant_type")

		return
	}

	code, ok := s.takeCode(r.PostForm.Get("code"))
	if !ok ||
		!s.now().Before(code.expiresAt) ||
		code.redirectURI != r.PostForm.Get("redirect_uri") ||
		!verifyChallenge(r.PostForm.Get("code_verifier"), code.codeChallenge) {
		writeTokenError(w, http.StatusBadRequest, "invalid_grant")

		return
	}

	idToken, err := s.signer.Sign(s.idTokenClaims(code))
	if err != nil {
		slog.Error("sign id token", "error", err)
		writeTokenError(w, http.StatusInternalServerError, "server_error")

		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": rand.Text(),
		"token_type":   "Bearer",
		"expires_in":   int(IDTokenTTL.Seconds()),
		"id_token":     idToken,
	})
}

func (s *server) idTokenClaims(code authCode) map[string]any {
	now := s.now()
	claims := map[string]any{
		"iss":            s.cfg.Issuer,
		"sub":            Subject(code.email),
		"aud":            s.cfg.ClientID,
		"iat":            now.Unix(),
		"exp":            now.Add(IDTokenTTL).Unix(),
		"auth_time":      code.authTime.Unix(),
		claimEmail:       code.email,
		"email_verified": code.emailVerified,
	}

	if code.nonce != "" {
		claims["nonce"] = code.nonce
	}

	// An empty name is left out so that tests can exercise the relying
	// party's fallback for a missing name claim.
	if code.name != "" {
		claims["name"] = code.name
	}

	return claims
}

func (s *server) authenticateClient(r *http.Request) bool {
	id, secret, ok := r.BasicAuth()
	if ok {
		// RFC 6749 section 2.3.1: clients form-encode both values before
		// Base64, as golang.org/x/oauth2 does.
		var errID, errSecret error

		id, errID = url.QueryUnescape(id)
		secret, errSecret = url.QueryUnescape(secret)

		if errID != nil || errSecret != nil {
			return false
		}
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}

	return id == s.cfg.ClientID && subtle.ConstantTimeCompare([]byte(secret), []byte(s.cfg.ClientSecret)) == 1
}

// takeCode removes the code before it is checked, so that a code is
// unusable after one attempt even if the attempt fails (RFC 6749 section 4.1.2).
func (s *server) takeCode(code string) (authCode, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.codes[code]
	delete(s.codes, code)

	return c, ok
}

func verifyChallenge(verifier, challenge string) bool {
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])

	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

func pick(params url.Values) map[string]string {
	picked := make(map[string]string, len(authorizeParamNames))
	for _, name := range authorizeParamNames {
		if params.Has(name) {
			picked[name] = params.Get(name)
		}
	}

	return picked
}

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
	//nolint:gosec // G710: callers redirect only to a URI matched against cfg.RedirectURIs.
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func renderAuthorize(w http.ResponseWriter, status int, page authorizePage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	if err := authorizeTemplate.Execute(w, page); err != nil {
		slog.Error("render authorize page", "error", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "error", err)
	}
}

func writeTokenError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{paramError: code})
}
