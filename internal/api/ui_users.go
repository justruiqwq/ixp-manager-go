package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// ---------------------------------------------------------------------------
// Users (UserController, CustomerToUserController, User2FAController)
// ---------------------------------------------------------------------------

var reUsername = regexp.MustCompile(`^[a-z0-9\-_\.]{3,255}$`)

// UIUserForm is GET /api/v4/ui/users/form.
func (h *Handler) UIUserForm(w http.ResponseWriter, r *http.Request) {
	custs, _ := h.App.Store.Customers.ListAll(r.Context())
	type opt struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	co := make([]opt, 0, len(custs))
	for _, c := range custs {
		co = append(co, opt{c.ID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)})
	}
	privs := map[string]string{"1": "Customer User", "2": "Customer Administrator", "3": "Superuser"}
	if !app.IsSuperUser(r.Context()) {
		privs = map[string]string{"1": "Customer User", "2": "Customer Administrator"}
	}
	app.JSON(w, http.StatusOK, map[string]any{"customers": co, "privileges": privs}, false)
}

// UIUserCheckEmail is POST /api/v4/ui/users/check-email (UserController@createCheckEmail):
// tells the form whether the email already belongs to a user.
func (h *Handler) UIUserCheckEmail(w http.ResponseWriter, r *http.Request) {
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
	out := map[string]any{"exists": false, "email": email}
	if u, err := h.App.Store.Users.GetByEmail(r.Context(), email); err == nil {
		ms, _ := h.App.Store.Users.Memberships(r.Context(), u.ID)
		customers := make([]map[string]any, 0, len(ms))
		for _, m := range ms {
			c, _ := h.App.Store.Customers.GetByID(r.Context(), m.CustomerID)
			customers = append(customers, map[string]any{"id": m.CustomerID, "privs": m.Privs, "name": c.Name.String})
		}
		out["exists"] = true
		out["user"] = map[string]any{"id": u.ID, "username": u.Username.String, "name": u.Name.String, "customers": customers}
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIUserStore is POST /api/v4/ui/users (UserController@store).
func (h *Handler) UIUserStore(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	name := formValue(in, "name")
	username := strings.ToLower(formValue(in, "username"))
	email := strings.ToLower(formValue(in, "email"))
	mobile := formValue(in, "authorisedMobile")
	custID := app.Atoi64(formValue(in, "custid"))
	privs := app.Atoi64(formValue(in, "privs"))
	if name == "" {
		e.add("name", "The name field is required.")
	} else if len(name) > 255 {
		e.add("name", "The name may not be greater than 255 characters.")
	}
	if username == "" {
		e.add("username", "The username field is required.")
	} else if !reUsername.MatchString(username) {
		e.add("username", "The username must be 3-255 characters of a-z, 0-9, -, _, .")
	} else if exists, _ := h.App.Store.Users.UsernameExists(r.Context(), username, 0); exists {
		e.add("username", "The username has already been taken.")
	}
	if !emailRe.MatchString(email) {
		e.add("email", "The email must be a valid email address.")
	}
	if m := phoneMsg(mobile); m != "" {
		e.add("authorisedMobile", m)
	}
	if !h.existsRow(r, "cust", custID) {
		e.add("custid", "The selected custid is invalid.")
	}
	if privs < 1 || privs > 3 || (privs == 3 && !us.IsSuperUser()) {
		e.add("privs", "The selected privs is invalid.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	if !us.IsSuperUser() {
		custID = us.CustID.Int64
	}
	// Str::password(32): a random policy-compliant password the user never sees.
	pw := auth.GeneratePassword(h.App.Config.Password, 32)
	hash, _ := auth.HashPassword(pw)
	u := &models.User{
		Creator: db.NullStringFrom(us.Username.String), Password: db.NullStringFrom(hash), Name: db.NullStringFrom(name),
		AuthorisedMobile: db.StringOrNull(mobile), Username: db.NullStringFrom(username), Email: db.NullStringFrom(email),
		Disabled: db.Int64From(0), LastUpdatedBy: db.Int64From(us.ID), CustID: db.Int64From(custID), ExtraAttributes: models.JSON{}, Prefs: models.JSON{},
	}
	// The form shows "enabled"; the column stores "disabled".
	if _, ok := in["enabled"]; ok && !formBool(in, "enabled") {
		u.Disabled = db.Int64From(1)
	}
	if err := h.App.Store.Users.Create(r.Context(), u); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := h.App.Store.Users.AddMembership(r.Context(), u.ID, custID, privs, models.JSON{"created_by": map[string]any{"type": "user", "user_id": u.ID}}); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mid := h.membershipID(r, u.ID, custID); mid != 0 {
		h.auditCreate(r, "customer_to_users", "CustomerToUser", mid)
	}
	h.App.Log.Info(fmt.Sprintf("%s created a user with ID %d", us.Username.String, u.ID))
	// Welcome email with a password reset link.
	if h.App.Store.PasswordResets != nil {
		if token, err := h.App.Store.PasswordResets.CreateToken(r.Context(), username); err == nil {
			_ = h.App.Mailer().WelcomeUser(u.Email.String, u.Name.String, u.Username.String, store.ResetURL(h.App.Config.App.URL, token, u.Username.String), false)
		}
	}
	warning := ""
	if privs == models.AuthSuperuser {
		warning = "Please note that you have given this user full administrative access."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "id": u.ID, "warning": warning,
		"message": fmt.Sprintf("User created. A welcome email is being sent to %s with instructions on how to set their password. ", u.Email.String)}, false)
}

// UIUserUpdate is POST /api/v4/ui/users/{id} (UserController@update).
func (h *Handler) UIUserUpdate(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	u, err := h.App.Store.Users.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	isSuper := us.IsSuperUser()
	if isSuper || u.ID == us.ID {
		name := formValue(in, "name")
		if name == "" {
			e.add("name", "The name field is required.")
		}
		u.Name = db.NullStringFrom(name)
		u.AuthorisedMobile = db.StringOrNull(formValue(in, "authorisedMobile"))
		if m := phoneMsg(formValue(in, "authorisedMobile")); m != "" {
			e.add("authorisedMobile", m)
		}
	}
	if isSuper {
		username := strings.ToLower(formValue(in, "username"))
		email := strings.ToLower(formValue(in, "email"))
		if !reUsername.MatchString(username) {
			e.add("username", "The username must be 3-255 characters of a-z, 0-9, -, _, .")
		} else if exists, _ := h.App.Store.Users.UsernameExists(r.Context(), username, u.ID); exists {
			e.add("username", "The username has already been taken.")
		}
		if !emailRe.MatchString(email) {
			e.add("email", "The email must be a valid email address.")
		}
		u.Username, u.Email = db.NullStringFrom(username), db.NullStringFrom(email)
		enabled := true
		if _, ok := in["enabled"]; ok && !formBool(in, "enabled") {
			enabled = false
		}
		u.Disabled = db.Int64From(0)
		if !enabled {
			u.Disabled = db.Int64From(1)
		}
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	u.LastUpdatedBy = db.Int64From(us.ID)
	if err := h.App.Store.Users.Update(r.Context(), u); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if isSuper {
		if !u.IsDisabled() {
			_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_remember_tokens WHERE user_id = ?", u.ID)
		}
	} else {
		m, merr := h.App.Store.Users.MembershipFor(r.Context(), u.ID, us.CustID.Int64)
		if merr != nil {
			app.JSONNotFound(w, r)
			return
		}
		privs := app.Atoi64(formValue(in, "privs"))
		if privs < 1 || privs > 2 {
			e.add("privs", "The selected privs is invalid.")
			h.respondErrors(w, e)
			return
		}
		if us.ID == u.ID && privs < m.Privs {
			if n, _ := h.App.Store.Users.ActiveCountWithPrivilege(r.Context(), us.CustID.Int64, m.Privs); n == 1 {
				app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "You are the only user with that privilege so the change is not allowed."}, false)
				return
			}
		}
		before := h.rowAttrs(r.Context(), "customer_to_users", m.ID)
		_ = h.App.Store.Users.UpdateMembershipPrivs(r.Context(), m.ID, privs)
		h.auditUpdate(r, "customer_to_users", "CustomerToUser", m.ID, before)
	}
	h.App.Log.Info(fmt.Sprintf("%s updated a user with ID %d", us.Username.String, u.ID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "User updated"}, false)
}

// UIUserDelete is POST /api/v4/ui/users/{id}/delete (UserController@delete).
func (h *Handler) UIUserDelete(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	u, err := h.App.Store.Users.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM api_keys WHERE user_id = ?", u.ID)
	ms, _ := h.App.Store.Users.Memberships(r.Context(), u.ID)
	for _, m := range ms {
		before := h.rowAttrs(r.Context(), "customer_to_users", m.ID)
		_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_logins WHERE customer_to_user_id = ?", m.ID)
		_ = h.App.Store.Users.RemoveMembership(r.Context(), m.ID)
		h.auditDelete(r, "CustomerToUser", m.ID, before)
	}
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM app_passwords_last_logins WHERE id IN (SELECT id FROM app_passwords WHERE user_id = ?)", u.ID)
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM app_passwords WHERE user_id = ?", u.ID)
	if h.App.Store.PasswordResets != nil {
		_ = h.App.Store.PasswordResets.Delete(r.Context(), u.Username.String)
	}
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_2fa WHERE user_id = ?", u.ID)
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_remember_tokens WHERE user_id = ?", u.ID)
	if err := h.App.Store.Users.Delete(r.Context(), u.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.App.Log.Info(fmt.Sprintf("%s deleted user %s", us.Username.String, u.Username.String))
	msg := "User deleted."
	if us.ID == u.ID {
		msg = "You have deleted your own account and have been logged out."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "self": us.ID == u.ID}, false)
}

// UIUserResendWelcome is POST /api/v4/ui/users/{id}/resend-welcome.
func (h *Handler) UIUserResendWelcome(w http.ResponseWriter, r *http.Request) {
	u, err := h.App.Store.Users.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if h.App.Store.PasswordResets == nil {
		app.JSONError(w, http.StatusInternalServerError, "password reset broker not configured")
		return
	}
	token, err := h.App.Store.PasswordResets.CreateToken(r.Context(), u.Username.String)
	if err != nil {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "A reset link was already requested for this user less than a minute ago."}, false)
		return
	}
	if err := h.App.Mailer().WelcomeUser(u.Email.String, u.Name.String, u.Username.String, store.ResetURL(h.App.Config.App.URL, token, u.Username.String), true); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.App.Log.Info(fmt.Sprintf("The user welcome email has been resent to %s", u.Email.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "The welcome email has been resent"}, false)
}

// UIUser2FADelete is POST /api/v4/ui/users/{id}/2fa/delete (User2FAController@delete).
func (h *Handler) UIUser2FADelete(w http.ResponseWriter, r *http.Request) {
	if !h.App.Config.Google2FA.Enabled {
		app.JSONNotFound(w, r)
		return
	}
	u, err := h.App.Store.Users.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if err := h.App.Store.Users.TwoFADelete(r.Context(), u.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "2FA disabled for this user."}, false)
}

// UICustomerToUserStore is POST /api/v4/ui/customer-to-users (CustomerToUserController@store).
func (h *Handler) UICustomerToUserStore(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	userID := app.Atoi64(formValue(in, "user_id"))
	custID := app.Atoi64(formValue(in, "customer_id"))
	privs := app.Atoi64(formValue(in, "privs"))
	if !h.existsRow(r, "user", userID) {
		e.add("user_id", "The selected user id is invalid.")
	}
	if us.IsSuperUser() && !h.existsRow(r, "cust", custID) {
		e.add("customer_id", "The selected customer id is invalid.")
	}
	if !us.IsSuperUser() {
		custID = us.CustID.Int64
	}
	if privs < 1 || privs > 3 || (privs == 3 && !us.IsSuperUser()) {
		e.add("privs", "The selected privs is invalid.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	// One membership per (user, customer).
	if _, err := h.App.Store.Users.MembershipFor(r.Context(), userID, custID); err == nil {
		h.respondErrors(w, formErrors{"user_id": {"This user is already associated with this customer."}})
		return
	}
	if _, err := h.App.Store.Users.AddMembership(r.Context(), userID, custID, privs, models.JSON{"created_by": map[string]any{"type": "user", "user_id": userID}}); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	u, _ := h.App.Store.Users.GetByID(r.Context(), userID)
	c, _ := h.App.Store.Customers.GetByID(r.Context(), custID)
	msg := "User added to customer."
	if u != nil && c != nil {
		msg = fmt.Sprintf("%s/%s has been created to %s", u.Name.String, u.Username.String, c.Name.String)
	}
	h.App.Log.Info(fmt.Sprintf("%s created customer_to_user for user %d to customer %d", us.Username.String, userID, custID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "user_id": userID, "customer_id": custID}, false)
}

// UICustomerToUserDelete is POST /api/v4/ui/customer-to-users/{id}/delete.
func (h *Handler) UICustomerToUserDelete(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	m, err := h.App.Store.Users.MembershipByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !us.IsSuperUser() && m.CustomerID != us.CustID.Int64 {
		app.JSONAbort(w, r, http.StatusForbidden, "This action is unauthorized.")
		return
	}
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM user_logins WHERE customer_to_user_id = ?", m.ID)
	_ = h.App.Store.Users.RemoveMembership(r.Context(), m.ID)
	u, _ := h.App.Store.Users.GetByID(r.Context(), m.UserID)
	if u != nil && u.CustID.Int64 == m.CustomerID {
		ms, _ := h.App.Store.Users.Memberships(r.Context(), u.ID)
		u.CustID = db.NullInt64{}
		if len(ms) > 0 {
			u.CustID = db.Int64From(ms[0].CustomerID)
		}
		_ = h.App.Store.Users.Update(r.Context(), u)
	}
	c, _ := h.App.Store.Customers.GetByID(r.Context(), m.CustomerID)
	msg := "User removed from customer."
	if u != nil && c != nil {
		msg = fmt.Sprintf("%s/%s deleted from %s", u.Name.String, u.Username.String, c.Name.String)
	}
	h.App.Log.Info(fmt.Sprintf("%s deleted a customer_to_user (%d)", us.Username.String, m.ID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "customer_id": m.CustomerID}, false)
}

// membershipID returns the customer_to_users id for a user / customer pair (0 if none).
func (h *Handler) membershipID(r *http.Request, userID, custID int64) int64 {
	var id int64
	_ = h.App.DB.GetContext(r.Context(), &id, "SELECT id FROM customer_to_users WHERE user_id = ? AND customer_id = ? ORDER BY id LIMIT 1", userID, custID)
	return id
}
