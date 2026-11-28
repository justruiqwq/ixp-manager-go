package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ixpm/internal/auth"
	"ixpm/internal/models"
	"ixpm/internal/session"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Session
// ---------------------------------------------------------------------------

// StatusRecorder captures the response status for logging/alerts.
type StatusRecorder struct {
	http.ResponseWriter
	Status int
	Bytes  int
}

// WriteHeader records the status.
func (r *StatusRecorder) WriteHeader(code int) {
	if r.Status == 0 {
		r.Status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

// Write records bytes written.
func (r *StatusRecorder) Write(b []byte) (int, error) {
	if r.Status == 0 {
		r.Status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.Bytes += n
	return n, err
}

// Flush implements http.Flusher when the wrapped writer does.
func (r *StatusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Session loads the request session and persists it on the way out.
//
// The response is buffered so that the session cookie (which may change when
// a handler regenerates the session id on login) can be set after the
// handler has run — mirroring Laravel's AddQueuedCookiesToResponse.
func (a *App) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := a.Sessions.Load(r)
		if err != nil {
			a.Log.Error("session load", "err", err)
			s = session.New()
		}
		buf := &bufferedResponse{header: w.Header(), w: w}
		sr := &StatusRecorder{ResponseWriter: buf}
		next.ServeHTTP(sr, r.WithContext(WithSession(r.Context(), s)))
		if err := a.Sessions.Save(r, buf, s); err != nil {
			a.Log.Error("session save", "err", err)
		}
		_ = buf.flush()
	})
}

// bufferedResponse captures status, headers and body until flushed.
type bufferedResponse struct {
	w       http.ResponseWriter
	header  http.Header
	status  int
	body    []byte
	flushed bool
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	b.body = append(b.body, p...)
	return len(p), nil
}
func (b *bufferedResponse) Flush() {}
func (b *bufferedResponse) flush() error {
	if b.flushed {
		return nil
	}
	b.flushed = true
	if b.status == 0 {
		b.status = http.StatusOK
	}
	b.w.WriteHeader(b.status)
	if len(b.body) > 0 {
		_, err := b.w.Write(b.body)
		return err
	}
	return nil
}

// ---------------------------------------------------------------------------
// CSRF
// ---------------------------------------------------------------------------

// CSRFTokenKey is the session key holding the token.
const CSRFTokenKey = "_token"

// csrfExcept lists paths that bypass CSRF (VerifyCsrfToken::$except).
var csrfExcept = map[string]bool{"login": true}

// CSRFToken returns (creating if needed) the session's CSRF token.
func CSRFToken(ctx context.Context) string {
	s := SessionFrom(ctx)
	if s == nil {
		return ""
	}
	t, ok := s.Peek(CSRFTokenKey)
	if !ok {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		t = hex.EncodeToString(b)
		s.Set(CSRFTokenKey, t)
	}
	return t.(string)
}

// CSRF validates the token on unsafe methods (web middleware group). As
// with Laravel's VerifyCsrfToken, validation is skipped when the
// application runs in the "testing" environment (runningUnitTests()).
func (a *App) CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Config.App.Env == "testing" {
			next.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
			next.ServeHTTP(w, r)
			return
		}
		path := strings.Trim(r.URL.Path, "/")
		if csrfExcept[path] {
			next.ServeHTTP(w, r)
			return
		}
		s := SessionFrom(r.Context())
		if s == nil {
			next.ServeHTTP(w, r)
			return
		}
		want, ok := s.Peek(CSRFTokenKey)
		if !ok {
			a.csrfFail(w, r)
			return
		}
		got := r.Header.Get("X-CSRF-TOKEN")
		if got == "" {
			got = r.Header.Get("X-XSRF-TOKEN")
		}
		if got == "" && r.Header.Get("Content-Type") != "" && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			_ = r.ParseMultipartForm(32 << 20)
			got = r.FormValue("_token")
		} else if got == "" {
			got = r.PostFormValue("_token")
		}
		if got == "" || !hmac.Equal([]byte(got), []byte(want.(string))) {
			a.csrfFail(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) csrfFail(w http.ResponseWriter, r *http.Request) {
	if support.ExpectsJSON(r) {
		jsonError(w, http.StatusLocked, "CSRF token mismatch.")
		return
	}
	http.Error(w, "CSRF token mismatch.", http.StatusLocked)
}

// ---------------------------------------------------------------------------
// Authentication
// ---------------------------------------------------------------------------

// apiKeyAuthResult is what the API key middleware resolved.
type apiKeyAuthResult struct {
	key  *models.ApiKey
	user *models.User
	err  string // plain text 401 body on failure
}

// authenticateAPIKey ports ApiAuthenticate's key handling. It returns the
// user and an error message (plain text) when the key is invalid.
func (a *App) authenticateAPIKey(ctx context.Context, r *http.Request) (*models.User, string) {
	keyStr := r.Header.Get("X-IXP-Manager-API-Key")
	if keyStr == "" {
		if q := r.URL.Query().Get("apikey"); q != "" {
			// Deprecated GET parameter: only honoured when enabled.
			a.Log.Warn("DEPRECATED usage of API Key in GET parameter: " + r.URL.Path + " from " + support.ClientIP(r))
			if a.Config.IXPAPI.AllowAPIKeysGetParameter {
				keyStr = q
			}
		}
	}
	if keyStr == "" {
		return nil, "Unauthorized."
	}
	var key *models.ApiKey
	if strings.HasPrefix(keyStr, models.APIKeyPrefix) {
		id, secret, err := auth.ParseAPIKey(keyStr)
		if err != nil {
			return nil, err.Error()
		}
		k, kerr := a.Store.ApiKeys.GetByIdentifier(ctx, id)
		if kerr != nil || !k.TokenHash.Valid || !auth.ConstantTimeEqual(k.TokenHash.String, auth.HashAPISecret(secret)) {
			return nil, "Invalid credentials"
		}
		key = k
	} else {
		k, kerr := a.Store.ApiKeys.GetByLegacyKey(ctx, keyStr)
		if kerr != nil {
			return nil, "Valid API key required"
		}
		key = k
	}
	if key.Expires.Time.Before(time.Now()) {
		return nil, "API key expired"
	}
	u, err := a.Store.Users.GetByID(ctx, key.UserID)
	if err != nil {
		return nil, "User is disabled"
	}
	if u.IsDisabled() {
		return nil, "User is disabled"
	}
	if ok, _ := a.CustomerActiveOrNotDeleted(ctx, u.CustID.Int64); !ok {
		return nil, "Member of the user is disabled"
	}
	_ = a.Store.Users.LoadPrivs(ctx, u)
	// NB: the 2FA session check applies only to cookie sessions (upstream
	// ApiAuthenticate checks is2faAuthRequiredForSession() in the session
	// branch only); API keys are credential enough.
	_ = a.Store.ApiKeys.UpdateLastSeen(ctx, key.ID, support.ClientIP(r))
	return u, ""
}

func (a *App) CustomerActiveOrNotDeleted(ctx context.Context, custID int64) (bool, error) {
	if custID == 0 {
		return false, nil
	}
	return a.Store.Customers.IsActiveOrNotDeleted(ctx, custID)
}

// is2faRequiredForSession ports User::is2faAuthRequiredForSession().
func (a *App) is2FARequiredForSession(u *models.User, s *session.Session) bool {
	if !a.Config.Google2FA.Enabled {
		return false
	}
	t, err := a.Store.Users.TwoFA(context.Background(), u.ID)
	if err != nil || !t.Enabled {
		// No 2FA configured: required only if enforcement applies.
		return a.Config.Google2FA.EnforceForUsers != 0 && u.Privs() >= a.Config.Google2FA.EnforceForUsers
	}
	if s == nil {
		return false
	}
	return !s.GetBool(Session2FAKey, false)
}

// loadSessionUser resolves the user stored in the session and applies the
// account/customer checks. Returns nil when not logged in or invalid.
func (a *App) loadSessionUser(ctx context.Context, s *session.Session) *models.User {
	uid := int64(s.GetInt(SessionUserKey, 0))
	if uid == 0 {
		return nil
	}
	u, err := a.Store.Users.GetByID(ctx, uid)
	if err != nil {
		return nil
	}
	if err := a.Store.Users.LoadPrivs(ctx, u); err != nil {
		return nil
	}
	if u.CurrentCustomerToUser == nil && a.Config.Google2FA.Enabled {
		// No membership for the current customer: force re-login.
		return nil
	}
	return u
}

// APIAuth is the `apiauth` middleware (credentials required).
func (a *App) APIAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		s := SessionFrom(ctx)
		if u := a.loadSessionUser(ctx, s); u != nil {
			if u.IsDisabled() {
				textError(w, http.StatusUnauthorized, "User is disabled")
				return
			}
			if ok, _ := a.CustomerActiveOrNotDeleted(ctx, u.CustID.Int64); !ok {
				textError(w, http.StatusUnauthorized, "Member of the user is disabled")
				return
			}
			if a.is2FARequiredForSession(u, s) {
				textError(w, http.StatusUnauthorized, "User has not completed 2FA authentication")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(ctx, u, AuthViaSession)))
			return
		}
		u, msg := a.authenticateAPIKey(ctx, r)
		if u == nil {
			textError(w, http.StatusUnauthorized, msg)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(ctx, u, AuthViaAPIKey)))
	})
}

// APIMaybeAuth is the `apimaybeauth` middleware (credentials optional).
func (a *App) APIMaybeAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		s := SessionFrom(ctx)
		if u := a.loadSessionUser(ctx, s); u != nil {
			if u.IsDisabled() {
				textError(w, http.StatusUnauthorized, "User is disabled")
				return
			}
			if ok, _ := a.CustomerActiveOrNotDeleted(ctx, u.CustID.Int64); !ok {
				textError(w, http.StatusUnauthorized, "Member of the user is disabled")
				return
			}
			if a.is2FARequiredForSession(u, s) {
				textError(w, http.StatusUnauthorized, "User has not completed 2FA authentication")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(ctx, u, AuthViaSession)))
			return
		}
		hasKey := r.Header.Get("X-IXP-Manager-API-Key") != "" || r.URL.Query().Get("apikey") != ""
		if !hasKey {
			next.ServeHTTP(w, r)
			return
		}
		u, msg := a.authenticateAPIKey(ctx, r)
		if u == nil {
			textError(w, http.StatusUnauthorized, msg)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(ctx, u, AuthViaAPIKey)))
	})
}

// WebAuth is the `auth` middleware: redirects guests to the login page.
func (a *App) WebAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		s := SessionFrom(ctx)
		u := a.loadSessionUser(ctx, s)
		if u == nil {
			if support.IsAjax(r) {
				textError(w, http.StatusUnauthorized, "Unauthorized.")
				return
			}
			redirect(w, r, a.Route("login@showForm"))
			return
		}
		if u.IsDisabled() {
			s.Invalidate()
			a.flashAlert(s, "Your account is disabled.", "danger")
			http.Redirect(w, r, a.Route("login@showForm"), http.StatusFound)
			return
		}
		if ok, _ := a.CustomerActiveOrNotDeleted(ctx, u.CustID.Int64); !ok {
			s.Invalidate()
			http.Redirect(w, r, a.Route("login@showForm"), http.StatusFound)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(ctx, u, AuthViaSession)))
	})
}

// AssertPrivilege is `assert.privilege:N`.
func (a *App) AssertPrivilege(priv int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if Privs(r.Context()) != priv {
				textError(w, http.StatusForbidden, "Insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// TwoFactor enforces 2FA completion for web sessions.
func (a *App) TwoFactor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Config.Google2FA.Enabled {
			next.ServeHTTP(w, r)
			return
		}
		u := UserFrom(r.Context())
		if u == nil {
			next.ServeHTTP(w, r)
			return
		}
		s := SessionFrom(r.Context())
		if a.is2FARequiredForSession(u, s) {
			http.Redirect(w, r, a.Route("2fa@showForm"), http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ControllerKey marks the route's frontend feature key for ControllerEnabled.
func ControllerKey(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(WithControllerKey(r.Context(), key)))
		})
	}
}

// ControllerEnabled redirects home when the feature is disabled.
func (a *App) ControllerEnabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := ControllerKeyFrom(r.Context())
		if key != "" && a.Config.IXPFe.Frontend.Disabled[key] {
			if s := SessionFrom(r.Context()); s != nil {
				a.flashAlert(s, "This controller has been disabled (see: config/ixp_fe.php).", "danger")
			}
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------------------
// Response helpers
// ---------------------------------------------------------------------------

func textError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(msg))
}

// ---------------------------------------------------------------------------
// Alerts (flash messages)
// ---------------------------------------------------------------------------

// Alert is a flash alert (IXP\Utils\View\Alert).
type Alert struct {
	Message string `json:"message"`
	Class   string `json:"class"` // success | info | warning | danger
}

const alertsKey = "ixp.utils.view.alerts"

// Alert classes.
const (
	AlertSuccess = "success"
	AlertInfo    = "info"
	AlertWarning = "warning"
	AlertDanger  = "danger"
)

// redirect emits a 302 with Laravel's redirect body (parity for
// non-AJAX clients).
func redirect(w http.ResponseWriter, r *http.Request, to string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusFound)
	abs := to
	if !strings.HasPrefix(to, "http") {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		abs = scheme + "://" + r.Host + to
	}
	fmt.Fprintf(w, `<!DOCTYPE html>
<html>
    <head>
        <meta charset="UTF-8" />
        <meta http-equiv="refresh" content="0;url='%s'" />

        <title>Redirecting to %s</title>
    </head>
    <body>
        Redirecting to <a href="%s">%s</a>.
    </body>
</html>`, htmlEscapeURL(abs), htmlEscapeURL(abs), htmlEscapeURL(abs), htmlEscapeURL(abs))
}

func htmlEscapeURL(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "'", "&#039;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// RememberCookie restores a session from the remember-me cookie when the
// session has no user (Laravel's recaller).
func (a *App) RememberCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := SessionFrom(r.Context())
		if s != nil && !s.Has(SessionUserKey) {
			if c, err := r.Cookie("ixpm_remember"); err == nil && len(c.Value) >= 40 {
				var userID int64
				row := a.DB.QueryRowContext(r.Context(), "SELECT user_id FROM user_remember_tokens WHERE token = ? AND expires > ? LIMIT 1", c.Value, time.Now().UTC())
				if err := row.Scan(&userID); err == nil {
					if u, err := a.Store.Users.GetByID(r.Context(), userID); err == nil {
						_ = a.Store.Users.LoadPrivs(r.Context(), u)
						if !u.IsDisabled() {
							s.Set(SessionUserKey, int(userID))
							tfa, _ := a.Store.Users.TwoFA(r.Context(), userID)
							if tfa == nil || !tfa.Enabled {
								s.Set(Session2FAKey, true)
							} else if tok, err := a.Store.Users.RememberTokenFind(r.Context(), userID, c.Value); err == nil && tok.Is2FAComplete {
								s.Set(Session2FAKey, true)
							}
						}
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// PushAlert adds an alert for the next request.
func PushAlert(ctx context.Context, msg, class string) {
	s := SessionFrom(ctx)
	if s == nil {
		return
	}
	var list []Alert
	if v, ok := s.Peek(alertsKey); ok {
		list, _ = v.([]Alert)
	}
	list = append(list, Alert{Message: msg, Class: class})
	s.Flash(alertsKey, list)
}

func (a *App) flashAlert(s *session.Session, msg, class string) {
	if s == nil {
		return
	}
	var list []Alert
	if v, ok := s.Peek(alertsKey); ok {
		list, _ = v.([]Alert)
	}
	list = append(list, Alert{Message: msg, Class: class})
	s.Flash(alertsKey, list)
}

// PopAlerts returns and clears the flashed alerts.
func PopAlerts(ctx context.Context) []Alert {
	s := SessionFrom(ctx)
	if s == nil {
		return nil
	}
	if v, ok := s.Get(alertsKey); ok {
		if list, ok := v.([]Alert); ok {
			return list
		}
		// After a JSON round trip the alerts come back as []any.
		if list, ok := v.([]any); ok {
			out := make([]Alert, 0, len(list))
			for _, it := range list {
				if m, ok := it.(map[string]any); ok {
					out = append(out, Alert{Message: fmtString(m["message"]), Class: fmtString(m["class"])})
				}
			}
			return out
		}
	}
	return nil
}

func fmtString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// RequestLogger logs each request (status, method, path, duration).
func (a *App) RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sr := &StatusRecorder{ResponseWriter: w}
		next.ServeHTTP(sr, r)
		if a.Log != nil {
			a.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sr.Status, "bytes", sr.Bytes, "ms", time.Since(start).Milliseconds(), "ip", support.ClientIP(r))
		}
	})
}

// APIDeprecated logs use of the unsecured (non-admin-prefixed) API mount.
func (a *App) APIDeprecated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Log != nil {
			a.Log.Warn("UNPREPENDED/DEPRECATED usage of API request " + r.URL.Path + " from " + support.ClientIP(r))
		}
		next.ServeHTTP(w, r)
	})
}

// Grapher is the grapher service accessor (set by the server package).

// SessionUser loads the logged-in user from the session without enforcing
// the 2FA session check (used by the session/2FA setup endpoints so the SPA
// can guide a user through configuring two-factor authentication).
func (a *App) SessionUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := SessionFrom(r.Context())
		u := a.loadSessionUser(r.Context(), s)
		if u == nil {
			textError(w, http.StatusUnauthorized, "Unauthorized.")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u, AuthViaSession)))
	})
}

// MaybeSessionUser attaches the logged-in user (if any) without enforcing
// authentication or the 2FA check — the session probe for guests returns
// {authenticated:false} rather than a 401.
func (a *App) MaybeSessionUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := a.loadSessionUser(r.Context(), SessionFrom(r.Context())); u != nil {
			r = r.WithContext(WithUser(r.Context(), u, AuthViaSession))
		}
		next.ServeHTTP(w, r)
	})
}
