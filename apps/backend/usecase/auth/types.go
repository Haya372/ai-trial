package auth

import (
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

type AuthOutput struct {
	User         user.User
	SessionToken session.Token
}
