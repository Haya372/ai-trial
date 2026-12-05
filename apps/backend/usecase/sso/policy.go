package sso

import (
	"time"

	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

// AuthorizationPolicy is the rate limit for creating SSO authorizations:
// 30 per IP per 10 minutes (SPEC-012).
var AuthorizationPolicy = ratelimit.Policy{
	Name:   "sso_authorization",
	Limit:  30,
	Window: 10 * time.Minute,
}
