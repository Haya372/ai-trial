package ctxkey

type contextKey string

const (
	User     contextKey = "auth_user"
	Session  contextKey = "auth_session"
	ClientIP contextKey = "client_ip"
)
