package app

import (
	"context"
	"net/http"

	"ixpm/internal/models"
	"ixpm/internal/session"
	"ixpm/internal/support"
)

type ctxKey int

const (
	ctxKeyUser ctxKey = iota
	ctxKeySession
	ctxKeyAuthVia
	ctxKeyController
)

// AuthVia values.
const (
	AuthViaSession = "session"
	AuthViaAPIKey  = "apikey"
)

// WithUser stores the authenticated user in the context.
func WithUser(ctx context.Context, u *models.User, via string) context.Context {
	ctx = context.WithValue(ctx, ctxKeyUser, u)
	return context.WithValue(ctx, ctxKeyAuthVia, via)
}

// UserFrom returns the authenticated user or nil.
func UserFrom(ctx context.Context) *models.User {
	if v, ok := ctx.Value(ctxKeyUser).(*models.User); ok {
		return v
	}
	return nil
}

// AuthViaFrom returns how the current request was authenticated.
func AuthViaFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyAuthVia).(string); ok {
		return v
	}
	return ""
}

// IsAuthenticated reports whether a user is present.
func IsAuthenticated(ctx context.Context) bool { return UserFrom(ctx) != nil }

// Privs returns the current privilege level (0 = public).
func Privs(ctx context.Context) int {
	if u := UserFrom(ctx); u != nil {
		return u.Privs()
	}
	return models.AuthPublic
}

// IsSuperUser reports whether the current user is a superuser.
func IsSuperUser(ctx context.Context) bool { return Privs(ctx) == models.AuthSuperuser }

// WithSession stores the session in the context.
func WithSession(ctx context.Context, s *session.Session) context.Context {
	return context.WithValue(ctx, ctxKeySession, s)
}

// SessionFrom returns the request session or nil.
func SessionFrom(ctx context.Context) *session.Session {
	if v, ok := ctx.Value(ctxKeySession).(*session.Session); ok {
		return v
	}
	return nil
}

// WithControllerKey attaches the frontend "disabled" key.
func WithControllerKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, ctxKeyController, key)
}

// ControllerKeyFrom returns the controller key or "".
func ControllerKeyFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyController).(string); ok {
		return v
	}
	return ""
}

// SessionUserKey is the session data key holding the logged in user id.
const SessionUserKey = "auth.user_id"

// Session2FAKey marks that 2FA was completed in this session.
const Session2FAKey = "auth.2fa_passed"

// SessionSwitchedFromKey holds the original user id when a superuser
// switched to another user.
const SessionSwitchedFromKey = "auth.switched_from"

// ClientIP returns the request's client IP using the IXP helper.
func ClientIP(r *http.Request) string { return support.ClientIP(r) }
