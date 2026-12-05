package ctxkey

type contextKey string

const (
	User     contextKey = "auth_user"
	ClientIP contextKey = "client_ip"
)
