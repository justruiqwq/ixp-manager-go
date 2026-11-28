package api

import (
	"fmt"
	"net/http"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/store"
)

// ---------------------------------------------------------------------------
// Forgot / reset password and forgot username (Auth\ForgotPasswordController,
// Auth\ResetPasswordController). Public endpoints (guest middleware upstream).
// ---------------------------------------------------------------------------

// UIForgotPassword is POST /password/forgot (username) — always the same
// response, whether or not the username exists.
func (h *Handler) UIForgotPassword(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	username := strings.ToLower(strings.TrimSpace(formValue(in, "username")))
	if username == "" {
		h.respondErrors(w, formErrors{"username": {"The username field is required."}})
		return
	}
	const msg = "If your username exists on the system, then a password reset link has been sent to you."
	u, err := h.App.Store.Users.GetByUsername(r.Context(), username)
	if err != nil || h.App.Store.PasswordResets == nil {
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg}, false)
		return
	}
	token, terr := h.App.Store.PasswordResets.CreateToken(r.Context(), u.Username.String)
	if terr != nil {
		// Throttled by Laravel (RESET_THROTTLED): upstream shows the same text.
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg}, false)
		return
	}
	if err := h.App.Mailer().ForgotPassword(u.Email.String, u.Name.String, store.ResetURL(h.App.Config.App.URL, token, u.Username.String)); err != nil {
		h.App.Log.Warn("forgot-password: mail failed", "err", err.Error())
	}
	h.App.Log.Info(fmt.Sprintf("%s has forgot their password - sending email with password reset link", u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg}, false)
}

// UIForgotUsername is POST /password/forgot-username (email).
func (h *Handler) UIForgotUsername(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	email := strings.ToLower(formValue(in, "email"))
	if !emailRe.MatchString(email) {
		h.respondErrors(w, formErrors{"email": {"The email must be a valid email address."}})
		return
	}
	rows, _ := h.App.Store.Users.Search(r.Context(), email)
	var usernames []string
	for _, u := range rows {
		if strings.EqualFold(u.Email.String, email) {
			usernames = append(usernames, u.Username.String)
		}
	}
	if len(usernames) > 0 {
		if err := h.App.Mailer().ForgotUsername(email, usernames); err != nil {
			h.App.Log.Warn("forgot-username: mail failed", "err", err.Error())
		}
		h.App.Log.Info(fmt.Sprintf("forgot-username: sent %d username(s) for %s", len(usernames), email))
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "If your email matches user(s) on the system, then an email listing those users has been sent to you."}, false)
}

// UIPasswordPolicy is GET /password/policy — the password rules for the
// reset form (PasswordPolicyExplainer).
func (h *Handler) UIPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	p := h.App.Config.Password
	rules := []string{fmt.Sprintf("The password must be at least %d characters.", p.MinimumLength)}
	if p.RequireNumbers {
		rules = append(rules, "The password must contain at least one number.")
	}
	if p.RequireMixedCase {
		rules = append(rules, "The password must contain at least one uppercase and one lowercase letter.")
	}
	if p.RequireSymbols {
		rules = append(rules, "The password must contain at least one symbol.")
	}
	if p.MaximumLength > 0 && p.MaximumLength < 100000 {
		rules = append(rules, fmt.Sprintf("The password must not be greater than %d characters.", p.MaximumLength))
	}
	app.JSON(w, http.StatusOK, map[string]any{"rules": rules}, false)
}

// UIResetPassword is POST /password/reset (token, username, password, password_confirmation).
func (h *Handler) UIResetPassword(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	token := formValue(in, "token")
	username := strings.ToLower(formValue(in, "username"))
	password, confirm := formValue(in, "password"), formValue(in, "password_confirmation")
	if token == "" {
		e.add("token", "The token field is required.")
	}
	if username == "" {
		e.add("username", "The username field is required.")
	}
	if password == "" {
		e.add("password", "The password field is required.")
	} else {
		if perr := auth.CheckPasswordPolicy(h.App.Config.Password, password); perr != nil {
			if pe, ok := perr.(*auth.PasswordPolicyError); ok {
				e["password"] = append(e["password"], pe.Messages...)
			} else {
				e.add("password", perr.Error())
			}
		}
		if password != confirm {
			e.add("password", "The password confirmation does not match.")
		}
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	u, err := h.App.Store.Users.GetByUsername(r.Context(), username)
	if err != nil || h.App.Store.PasswordResets == nil || h.App.Store.PasswordResets.Validate(r.Context(), u.Username.String, token) != nil {
		// Laravel: "This password reset token is invalid."
		h.respondErrors(w, formErrors{"username": {"This password reset token is invalid."}})
		return
	}
	hash, _ := auth.HashPassword(password)
	if err := h.App.Store.Users.SetPassword(r.Context(), u.ID, hash); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.App.Store.Users.ResetLockoutState(r.Context(), u.ID)
	_ = h.App.Store.PasswordResets.Delete(r.Context(), u.Username.String)
	_ = h.App.Mailer().PasswordReset(u.Email.String, u.Name.String)
	// PasswordResetEvent: invalidate remember tokens.
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_remember_tokens WHERE user_id = ?", u.ID)
	h.App.Log.Info(fmt.Sprintf("password reset for user %s", u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Your password has been reset!", "username": u.Username.String}, false)
}

// UIPasswordResetValid is GET /password/reset/{token}?username= — the reset
// page shows the form only if the token is valid (upstream redirects back to
// the forgot form with "This password reset token is invalid.").
func (h *Handler) UIPasswordResetValid(w http.ResponseWriter, r *http.Request) {
	username := strings.ToLower(r.URL.Query().Get("username"))
	u, err := h.App.Store.Users.GetByUsername(r.Context(), username)
	valid := err == nil && h.App.Store.PasswordResets != nil && h.App.Store.PasswordResets.Validate(r.Context(), u.Username.String, urlParam(r, "token")) == nil
	if valid {
		// A disabled account cannot reset (upstream user() lookup rejects disabled users).
		valid = !u.IsDisabled()
	}
	app.JSON(w, http.StatusOK, map[string]any{"valid": valid, "username": username}, false)
}
