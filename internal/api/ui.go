package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Session endpoints for the SPA (cookie session + CSRF header). These are
// Go-only additions: the upstream UI logs in via an HTML form post.
// ---------------------------------------------------------------------------

type sessionUser struct {
	ID                  int64         `json:"id"`
	Username            string        `json:"username"`
	Email               string        `json:"email"`
	Name                string        `json:"name"`
	Privs               int           `json:"privs"`
	PrivsText           string        `json:"privs_text"`
	IsSuperUser         bool          `json:"is_superuser"`
	CustomerID          int64         `json:"customer_id"`
	CustomerName        string        `json:"customer_name"`
	CustomerShortname   string        `json:"customer_shortname"`
	CustomerASN         int64         `json:"customer_asn"`
	TwoFactorEnabled    bool          `json:"two_factor_enabled"`
	TwoFactorConfigured bool          `json:"two_factor_configured"`
	TwoFactorPending    bool          `json:"two_factor_pending"`
	TwoFactorRequired   bool          `json:"two_factor_required"`
	SwitchedFrom        *int64        `json:"switched_from,omitempty"`
	Customers           []sessionCust `json:"customers"`
}

type sessionCust struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Shortname string `json:"shortname"`
	ASN       int64  `json:"asn"`
	Privs     int    `json:"privs"`
	Current   bool   `json:"current"`
}

func (h *Handler) sessionView(r *http.Request, u *models.User) sessionUser {
	cust, _ := h.App.Store.Customers.GetByID(r.Context(), u.CustID.Or(0))
	s := sessionUser{
		ID: u.ID, Username: u.Username.String, Email: u.Email.String, Name: u.Name.String,
		Privs: u.Privs(), PrivsText: models.PrivilegesTextAll[u.Privs()], IsSuperUser: u.IsSuperUser(),
		CustomerID: u.CustID.Or(0),
	}
	if cust != nil {
		s.CustomerName, s.CustomerShortname, s.CustomerASN = cust.Name.String, cust.Shortname.String, cust.ASN()
	}
	if t, err := h.App.Store.Users.TwoFA(r.Context(), u.ID); err == nil {
		s.TwoFactorConfigured = true
		s.TwoFactorEnabled = t.Enabled
	}
	sess := app.SessionFrom(r.Context())
	if sess != nil {
		s.TwoFactorPending = sess.Peek2(app.Session2FAKey + "_pending")
		s.TwoFactorRequired = h.is2FAEnforced(r.Context(), u) && !sess.Peek2(app.Session2FAKey)
		if v, ok := sess.Peek(app.SessionSwitchedFromKey); ok {
			switch x := v.(type) {
			case int:
				id := int64(x)
				s.SwitchedFrom = &id
			case int64:
				s.SwitchedFrom = &x
			case float64:
				id := int64(x)
				s.SwitchedFrom = &id
			}
		}
	}
	memberships, _ := h.App.Store.Users.Memberships(r.Context(), u.ID)
	for _, m := range memberships {
		c, err := h.App.Store.Customers.GetByID(r.Context(), m.CustomerID)
		if err != nil {
			continue
		}
		s.Customers = append(s.Customers, sessionCust{ID: c.ID, Name: c.Name.String, Shortname: c.Shortname.String, ASN: c.ASN(), Privs: int(m.Privs), Current: c.ID == s.CustomerID})
	}
	if s.Customers == nil {
		s.Customers = []sessionCust{}
	}
	return s
}

// SessionMe is GET /api/v4/session — the current user or {user: null}.
func (h *Handler) SessionMe(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSON(w, http.StatusOK, map[string]any{"user": nil, "authenticated": false}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"user": h.sessionView(r, u), "authenticated": true}, false)
}

// SessionLogin is POST /api/v4/session (JSON {username,password,remember}).
func (h *Handler) SessionLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			app.JSONError(w, http.StatusBadRequest, "Invalid JSON body")
			return
		}
	} else {
		in.Username, in.Password, in.Remember = r.FormValue("username"), r.FormValue("password"), r.FormValue("remember") == "1"
	}
	ip := app.ClientIP(r)
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if in.Username == "" || in.Password == "" {
		// Track unknown-username lockout like upstream.
		if in.Username != "" {
			_ = h.recordUnknownUserFailure(r, in.Username)
		}
		app.JSONError(w, http.StatusUnauthorized, "Invalid username or password")
		return
	}
	u, err := h.App.Store.Users.GetByUsername(r.Context(), in.Username)
	if err != nil || !auth.VerifyPassword(u.Password.String, in.Password) {
		if err == nil && u != nil {
			_ = h.recordUserFailure(r, u)
		} else {
			_ = h.recordUnknownUserFailure(r, in.Username)
		}
		h.App.Log.Warn("login failed", "username", in.Username, "ip", ip)
		app.JSONError(w, http.StatusUnauthorized, "Invalid username or password")
		return
	}
	if u.IsDisabled() {
		app.JSONError(w, http.StatusUnauthorized, "Your account is disabled.")
		return
	}
	if ok, _ := h.App.CustomerActiveOrNotDeleted(r.Context(), u.CustID.Or(0)); !ok {
		app.JSONError(w, http.StatusUnauthorized, "Your account is disabled.")
		return
	}
	// Lockout policy.
	if u.NoLoginUntil.Valid && u.NoLoginUntil.Time.After(time.Now()) {
		app.JSONError(w, http.StatusTooManyRequests, "Too many failed login attempts. Please try again later.")
		return
	}
	if err := h.App.Store.Users.LoadPrivs(r.Context(), u); err != nil || u.CurrentCustomerToUser == nil {
		app.JSONError(w, http.StatusUnauthorized, "Your account is not associated with a customer.")
		return
	}
	_ = h.App.Store.Users.ResetLockoutState(r.Context(), u.ID)
	sess := app.SessionFrom(r.Context())
	if sess == nil {
		app.JSONError(w, http.StatusInternalServerError, "Session unavailable")
		return
	}
	sess.RegenerateID()
	sess.Set(app.SessionUserKey, int(u.ID))
	sess.Forget(app.SessionSwitchedFromKey)
	tfa, _ := h.App.Store.Users.TwoFA(r.Context(), u.ID)
	needs2fa := h.App.Config.Google2FA.Enabled && tfa != nil && tfa.Enabled
	enforced := h.App.Config.Google2FA.Enabled && h.App.Config.Google2FA.EnforceForUsers != 0 &&
		u.Privs() >= h.App.Config.Google2FA.EnforceForUsers && (tfa == nil || !tfa.Enabled)
	switch {
	case needs2fa:
		// A remember-me token flagged 2FA-complete lets the user skip the prompt.
		if c, err := r.Cookie("ixpm_remember"); err == nil {
			if tok, err := h.App.Store.Users.RememberTokenFind(r.Context(), u.ID, c.Value); err == nil && tok.Is2FAComplete {
				sess.Set(app.Session2FAKey, true)
				break
			}
		}
		sess.Set(app.Session2FAKey+"_pending", true)
		sess.Forget(app.Session2FAKey)
	case enforced:
		// Upstream sends the user to the 2FA configuration page.
		sess.Forget(app.Session2FAKey)
		sess.Forget(app.Session2FAKey + "_pending")
	default:
		sess.Set(app.Session2FAKey, true)
		sess.Forget(app.Session2FAKey + "_pending")
	}
	if in.Remember {
		tok, err := h.App.Store.Users.RememberTokenCreate(r.Context(), u.ID, auth.RandomToken(), r.UserAgent(), ip,
			time.Now().Add(time.Duration(h.App.Config.Auth.RememberTokenExpireMin)*time.Minute))
		if err == nil {
			http.SetCookie(w, &http.Cookie{
				Name: "ixpm_remember", Value: tok.Token, Path: "/", HttpOnly: true,
				Secure: h.App.Config.Session.Secure, SameSite: http.SameSiteLaxMode,
				Expires: tok.Expires.Time, MaxAge: int(time.Until(tok.Expires.Time).Seconds()),
			})
		}
	}
	_ = h.App.Store.Users.UpdateLastLogin(r.Context(), u.CurrentCustomerToUser.ID, ip, "Login")
	if h.App.Config.IXPFe.LoginHistory.Enabled {
		_ = h.App.Store.Users.RecordLogin(r.Context(), u.ID, u.CurrentCustomerToUser.ID, ip, "Login")
	}
	h.App.Log.Info("login", "username", in.Username, "ip", ip)
	if needs2fa {
		app.JSON(w, http.StatusOK, map[string]any{"authenticated": false, "two_factor_required": true}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": h.sessionView(r, u)}, false)
}

// recordUserFailure applies PasswordLockoutPolicy for a known user.
func (h *Handler) recordUserFailure(r *http.Request, u *models.User) error {
	attempts := u.PasswordFailCount + 1
	var until *time.Time
	threshold := int64(h.App.Config.Auth.PasswordAttempts)
	if attempts >= threshold {
		mins := auth.NoLoginUntilMinutes(int(attempts))
		if mins > h.App.Config.Auth.MaxLoginThrottleMin {
			mins = h.App.Config.Auth.MaxLoginThrottleMin
		}
		t := time.Now().Add(time.Duration(mins) * time.Minute)
		until = &t
	}
	return h.App.Store.Users.RecordFailure(r.Context(), u.ID, attempts, until)
}

func (h *Handler) recordUnknownUserFailure(r *http.Request, username string) error {
	ctx := r.Context()
	ua, err := h.App.Store.Users.UnknownUserLockout(ctx, username)
	if err != nil {
		return err
	}
	attempts := ua.PasswordFailCount + 1
	var until *time.Time
	if attempts >= int64(h.App.Config.Auth.PasswordAttempts) {
		mins := auth.NoLoginUntilMinutes(int(attempts))
		if mins > h.App.Config.Auth.MaxLoginThrottleMin {
			mins = h.App.Config.Auth.MaxLoginThrottleMin
		}
		t := time.Now().Add(time.Duration(mins) * time.Minute)
		until = &t
	}
	return h.App.Store.Users.UnknownUserRecordFailure(ctx, ua.ID, attempts, until)
}

// SessionLogout is POST /api/v4/session/logout (also GET /logout for links).
func (h *Handler) SessionLogout(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	sess := app.SessionFrom(r.Context())
	if u != nil && sess != nil {
		_ = h.App.Store.Users.UpdateLastLogin(r.Context(), 0, "", "")
	}
	if c, err := r.Cookie("ixpm_remember"); err == nil && u != nil {
		_ = h.App.Store.Users.RememberTokenDelete(r.Context(), u.ID, c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "ixpm_remember", Value: "", Path: "/", MaxAge: -1})
	if sess != nil {
		sess.Invalidate()
	}
	if support.ExpectsJSON(r) {
		app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
		return
	}
	http.Redirect(w, r, "/login", http.StatusFound)
}

// SessionTwoFactor is POST /api/v4/session/2fa {one_time_password}.
func (h *Handler) SessionTwoFactor(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONError(w, http.StatusUnauthorized, "Unauthorized.")
		return
	}
	sess := app.SessionFrom(r.Context())
	if u == nil || sess == nil {
		app.JSONError(w, http.StatusUnauthorized, "Unauthorized.")
		return
	}
	var in struct {
		OneTimePassword string `json:"one_time_password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.OneTimePassword == "" {
		in.OneTimePassword = r.FormValue("one_time_password")
	}
	t, err := h.App.Store.Users.TwoFA(r.Context(), u.ID)
	if err != nil || !t.Enabled || !t.Secret.Valid {
		app.JSONError(w, http.StatusBadRequest, "Two-factor authentication is not enabled for this account.")
		return
	}
	if t.FailCount >= auth.TwoFAMaxFailures {
		app.JSONError(w, http.StatusTooManyRequests, "Too many failed attempts. Please try again later.")
		return
	}
	if !auth.TOTPValidate(t.Secret.String, in.OneTimePassword, h.App.Config.Google2FA.Window) {
		n, _ := h.App.Store.Users.TwoFAIncrementFail(r.Context(), u.ID)
		if n >= auth.TwoFAMaxFailures {
			app.JSONError(w, http.StatusTooManyRequests, "Too many failed attempts. Please try again later.")
			return
		}
		app.JSONError(w, http.StatusUnauthorized, h.App.Config.Google2FA.ErrorWrongOTP)
		return
	}
	_ = h.App.Store.Users.TwoFAResetLockout(r.Context(), u.ID)
	sess.Set(app.Session2FAKey, true)
	sess.Forget(app.Session2FAKey + "_pending")
	if c, err := r.Cookie("ixpm_remember"); err == nil {
		_ = h.App.Store.Users.RememberTokenMark2FA(r.Context(), u.ID, c.Value)
	}
	_ = h.App.Store.Users.UpdateLastLogin(r.Context(), u.CurrentCustomerToUser.ID, app.ClientIP(r), "Login")
	if h.App.Config.IXPFe.LoginHistory.Enabled {
		_ = h.App.Store.Users.RecordLogin(r.Context(), u.ID, u.CurrentCustomerToUser.ID, app.ClientIP(r), "Login")
	}
	app.JSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": h.sessionView(r, u)}, false)
}

// SessionSwitchCustomer is POST /api/v4/session/customer {id}.
func (h *Handler) SessionSwitchCustomer(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in struct {
		ID int64 `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.ID == 0 {
		in.ID = app.Atoi64(r.FormValue("id"))
	}
	m, err := h.App.Store.Users.MembershipFor(r.Context(), u.ID, in.ID)
	if err != nil {
		app.JSONError(w, http.StatusForbidden, "You are not a member of that customer.")
		return
	}
	_ = m
	if err := h.App.Store.Users.SwitchCustomer(r.Context(), u, in.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"user": h.sessionView(r, u)}, false)
}

// SessionCSRF is GET /api/v4/csrf-token.
func (h *Handler) SessionCSRF(w http.ResponseWriter, r *http.Request) {
	app.JSON(w, http.StatusOK, map[string]string{"token": app.CSRFToken(r.Context())}, false)
}

// LoginFromRememberCookie restores a session from the remember-me cookie.
func (h *Handler) LoginFromRememberCookie(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if app.UserFrom(r.Context()) == nil {
			if c, err := r.Cookie("ixpm_remember"); err == nil && len(c.Value) >= 40 {
				if id, ok := h.rememberUser(r.Context(), c.Value); ok {
					if sess := app.SessionFrom(r.Context()); sess != nil {
						sess.Set(app.SessionUserKey, int(id))
						if u, err := h.App.Store.Users.GetByID(r.Context(), id); err == nil {
							_ = h.App.Store.Users.LoadPrivs(r.Context(), u)
							if t, _ := h.App.Store.Users.TwoFA(r.Context(), id); t != nil && t.Enabled {
								if tok, err := h.App.Store.Users.RememberTokenFind(r.Context(), id, c.Value); err == nil && tok.Is2FAComplete {
									sess.Set(app.Session2FAKey, true)
								}
							} else {
								sess.Set(app.Session2FAKey, true)
							}
							next.ServeHTTP(w, r.WithContext(app.WithUser(r.Context(), u, app.AuthViaSession)))
							return
						}
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// rememberUser resolves a remember token to a user id.
func (h *Handler) rememberUser(ctx context.Context, token string) (int64, bool) {
	var userID int64
	row := h.App.DB.QueryRowContext(ctx, "SELECT user_id FROM user_remember_tokens WHERE token = ? AND expires > ? LIMIT 1", token, db.Now())
	if err := row.Scan(&userID); err != nil {
		return 0, false
	}
	return userID, true
}

// TwoFASetup is GET /api/v4/ui/2fa/setup — returns a new TOTP secret (stored
// disabled) with an otpauth:// URL for QR codes.
func (h *Handler) TwoFASetup(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONError(w, http.StatusUnauthorized, "Unauthorized.")
		return
	}
	secret, err := auth.TOTPGenerateSecret(u.Email.String)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.App.Store.Users.TwoFASetup(r.Context(), u.ID, secret); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]string{"secret": secret, "otpauth": auth.TOTPProvisioningURI(secret, u.Email.String), "issuer": "IXP Manager", "account": u.Email.String}, false)
}

// TwoFAEnable is POST /api/v4/ui/2fa/enable {one_time_password}.
func (h *Handler) TwoFAEnable(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONError(w, http.StatusUnauthorized, "Unauthorized.")
		return
	}
	var in struct{ OneTimePassword string }
	decode(r, &in)
	if in.OneTimePassword == "" {
		in.OneTimePassword = r.FormValue("one_time_password")
	}
	t, err := h.App.Store.Users.TwoFA(r.Context(), u.ID)
	if err != nil || !t.Secret.Valid {
		app.JSONError(w, http.StatusBadRequest, "No two-factor secret has been generated. Start the setup again.")
		return
	}
	if !auth.TOTPValidate(t.Secret.String, in.OneTimePassword, h.App.Config.Google2FA.Window) {
		app.JSONError(w, http.StatusUnprocessableEntity, h.App.Config.Google2FA.ErrorWrongOTP)
		return
	}
	_ = h.App.Store.Users.TwoFAEnable(r.Context(), u.ID, true)
	sess := app.SessionFrom(r.Context())
	if sess != nil {
		sess.Set(app.Session2FAKey, true)
		sess.Forget(app.Session2FAKey + "_pending")
	}
	_ = h.App.Store.Users.RememberTokenReset2FA(r.Context(), u.ID)
	app.JSON(w, http.StatusOK, map[string]any{"ok": true, "user": h.sessionView(r, u)}, false)
}

// TwoFADisable is POST /api/v4/ui/2fa/disable (superuser-only in upstream UI).
func (h *Handler) TwoFADisable(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil || !u.IsSuperUser() {
		app.JSONError(w, http.StatusForbidden, "Only superusers may disable two-factor authentication.")
		return
	}
	_ = h.App.Store.Users.TwoFADelete(r.Context(), u.ID)
	if sess := app.SessionFrom(r.Context()); sess != nil {
		sess.Forget(app.Session2FAKey)
	}
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// is2FAEnforced mirrors User::is2faEnforced(): 2FA is on, the user's
// privilege level is covered and they have not (fully) configured it.
func (h *Handler) is2FAEnforced(ctx context.Context, u *models.User) bool {
	t, err := h.App.Store.Users.TwoFA(ctx, u.ID)
	if err != nil || !t.Enabled {
		return h.App.Config.Google2FA.Enabled && h.App.Config.Google2FA.EnforceForUsers != 0 && u.Privs() >= h.App.Config.Google2FA.EnforceForUsers
	}
	return false
}
