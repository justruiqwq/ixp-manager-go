package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/grapher"
	"ixpm/internal/services/lookingglass"
)

// UIConfig is GET /api/v4/ui/config — the frontend feature flags.
func (h *Handler) UIConfig(w http.ResponseWriter, r *http.Request) {
	app.JSON(w, http.StatusOK, map[string]any{
		"disabled":      h.App.Config.IXPFe.Frontend.Disabled,
		"customer_lang": h.App.Config.IXPFe.Lang.Customer,
		"identity":      map[string]string{"sitename": h.App.Config.Identity.Sitename, "orgname": h.App.Config.Identity.OrgName, "name": h.App.Config.Identity.Name},
		"version":       app.ApplicationVersion,
		"grapher":       map[string]any{"backends": h.App.Config.Grapher.Backends, "sflow": h.App.Config.Grapher.Sflow.Enabled},
	}, false)
}

// UICustomerNotes is POST /api/v4/ui/customers/{id}/notes — create a note.
func (h *Handler) UICustomerNoteCreate(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	custID := paramInt(r, "id")
	if _, err := h.App.Store.Customers.GetByID(r.Context(), custID); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in struct {
		Title, Note string
		Public      bool
	}
	decode(r, &in)
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Note) == "" {
		app.ValidationError(w, map[string][]string{"title": {"A title and note are required."}})
		return
	}
	res, err := h.App.DB.ExecContext(r.Context(), "INSERT INTO cust_notes (customer_id, private, title, note, created_at, updated_at) VALUES (?,?,?,?,?,?)",
		custID, !in.Public, in.Title, in.Note, db.Now(), db.Now())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	h.auditCreate(r, "cust_notes", "CustomerNote", id)
	if u != nil {
		u.SetPref(fmt.Sprintf("notes.last_read.%d", custID), time.Now().UTC().Format("2006-01-02 15:04:05"))
		_ = h.App.Store.Users.SavePrefs(r.Context(), u)
	}
	app.JSON(w, http.StatusOK, map[string]int64{"noteid": id}, false)
}

// UICustomerNoteUpdate is POST /api/v4/ui/customers/{id}/notes/{nid}.
func (h *Handler) UICustomerNoteUpdate(w http.ResponseWriter, r *http.Request) {
	custID, noteID := paramInt(r, "id"), paramInt(r, "nid")
	var in struct {
		Title, Note string
		Public      bool
	}
	decode(r, &in)
	var gotCust int64
	if err := h.App.DB.GetContext(r.Context(), &gotCust, "SELECT customer_id FROM cust_notes WHERE id = ?", noteID); err != nil || gotCust != custID {
		app.JSONNotFound(w, r)
		return
	}
	noteBefore := h.rowAttrs(r.Context(), "cust_notes", noteID)
	if _, err := h.App.DB.ExecContext(r.Context(), "UPDATE cust_notes SET title = ?, note = ?, private = ?, updated_at = ? WHERE id = ?", in.Title, in.Note, !in.Public, db.Now(), noteID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "cust_notes", "CustomerNote", noteID, noteBefore)
	if u := app.UserFrom(r.Context()); u != nil {
		u.SetPref(fmt.Sprintf("notes.last_read.%d", custID), time.Now().UTC().Format("2006-01-02 15:04:05"))
		_ = h.App.Store.Users.SavePrefs(r.Context(), u)
	}
	app.JSON(w, http.StatusOK, map[string]int64{"noteid": noteID}, false)
}

// UICustomerNoteDelete is POST /api/v4/ui/customers/{id}/notes/{nid}/delete.
func (h *Handler) UICustomerNoteDelete(w http.ResponseWriter, r *http.Request) {
	custID, noteID := paramInt(r, "id"), paramInt(r, "nid")
	noteBefore := h.rowAttrs(r.Context(), "cust_notes", noteID)
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM cust_notes WHERE id = ? AND customer_id = ?", noteID, custID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "CustomerNote", noteID, noteBefore)
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UIUserPrivs is POST /api/v4/ui/customer-to-users/{id}/privs {privs}.
func (h *Handler) UIUserPrivs(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in struct{ Privs int64 }
	decode(r, &in)
	if in.Privs < 1 || in.Privs > 3 {
		app.ValidationError(w, map[string][]string{"privs": {"Privilege must be 1, 2 or 3."}})
		return
	}
	m, err := h.App.Store.Users.MembershipByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	// Only superusers may grant superuser; and only on internal customers.
	if in.Privs == models.AuthSuperuser && (u == nil || !u.IsSuperUser()) {
		app.JSONError(w, http.StatusForbidden, "You are not allowed to set this privilege.")
		return
	}
	if err := h.App.Store.Users.UpdateMembershipPrivs(r.Context(), m.ID, in.Privs); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.App.Store.Logs.Create(r.Context(), &models.Log{UserID: nullableUser(u), Model: "CustomerToUser", ModelID: db.Int64From(m.ID), Action: models.LogActionUpdated, Message: "Privileges updated", Models: models.JSON{"privs": in.Privs}})
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

func nullableUser(u *models.User) db.NullInt64 {
	if u == nil {
		return db.NullInt64{}
	}
	return db.Int64From(u.ID)
}

// decode fills v from a JSON body. Keys are matched case-insensitively
// after removing underscores so that snake_case API payloads (the upstream
// convention) populate camelCase struct fields without explicit tags.
func decode(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	var raw map[string]any
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	norm := make(map[string]any, len(raw))
	for k, val := range raw {
		norm[strings.ReplaceAll(k, "_", "")] = val
	}
	b, _ := json.Marshal(norm)
	return json.Unmarshal(b, v)
}

// UIProfile is POST /api/v4/ui/profile.
func (h *Handler) UIProfile(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in struct{ Name, Email, Username, ActualPassword, AuthorisedMobile string }
	decode(r, &in)
	errs := map[string][]string{}
	if !auth.VerifyPassword(u.Password.String, in.ActualPassword) {
		errs["actual_password"] = []string{"The current password is incorrect."}
	}
	if len(in.Name) < 2 {
		errs["name"] = []string{"The name must be at least 2 characters."}
	}
	if !strings.Contains(in.Email, "@") {
		errs["email"] = []string{"The email must be a valid email address."}
	}
	if ok, _ := h.App.Store.Users.UsernameExists(r.Context(), in.Username, u.ID); ok {
		errs["username"] = []string{"The username has already been taken."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	u.Name, u.Email, u.Username, u.AuthorisedMobile = db.NullStringFrom(in.Name), db.NullStringFrom(strings.ToLower(in.Email)), db.NullStringFrom(strings.ToLower(in.Username)), db.StringOrNull(in.AuthorisedMobile)
	if err := h.App.Store.Users.Update(r.Context(), u); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UIProfilePassword is POST /api/v4/ui/profile/password.
func (h *Handler) UIProfilePassword(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in struct{ CurrentPassword, NewPassword, ConfirmPassword string }
	decode(r, &in)
	errs := map[string][]string{}
	if !auth.VerifyPassword(u.Password.String, in.CurrentPassword) {
		errs["current_password"] = []string{"The current password is incorrect."}
	}
	if in.NewPassword != in.ConfirmPassword {
		errs["confirm_password"] = []string{"The passwords do not match."}
	}
	if err := auth.CheckPasswordPolicy(h.App.Config.Password, in.NewPassword); err != nil {
		if pe, ok := err.(*auth.PasswordPolicyError); ok {
			errs["new_password"] = pe.Messages
		} else {
			errs["new_password"] = []string{err.Error()}
		}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	hash, _ := auth.HashPassword(in.NewPassword)
	_ = h.App.Store.Users.SetPassword(r.Context(), u.ID, hash)
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UIApiKeys is GET /api/v4/ui/api-keys (own keys).
func (h *Handler) UIApiKeys(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	keys, _ := h.App.Store.ApiKeys.ListForUser(r.Context(), u.ID)
	if keys == nil {
		keys = []models.ApiKey{}
	}
	app.JSON(w, http.StatusOK, keys, false)
}

// UIApiKeyCreate is POST /api/v4/ui/api-keys — returns the plaintext key once.
func (h *Handler) UIApiKeyCreate(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if n, _ := h.App.Store.ApiKeys.CountForUser(r.Context(), u.ID); n >= h.App.Config.IXPFe.APIKeys.MaxKeys {
		app.JSONError(w, http.StatusUnprocessableEntity, fmt.Sprintf("You may have at most %d API keys.", h.App.Config.IXPFe.APIKeys.MaxKeys))
		return
	}
	m, _ := auth.GenerateAPIKey()
	k := &models.ApiKey{
		UserID: u.ID, TokenIdentifier: db.NullStringFrom(m.Identifier), TokenHash: db.NullStringFrom(m.SecretHash),
		Expires: db.Time{Time: time.Now().AddDate(1, 0, 0)}, Description: db.StringOrNull(r.FormValue("description")),
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in struct{ Description string }
		decode(r, &in)
		k.Description = db.StringOrNull(in.Description)
	}
	if err := h.App.Store.ApiKeys.Create(r.Context(), k); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"key": m.Key, "api_key": k}, false)
}

// UIApiKeyDelete is POST /api/v4/ui/api-keys/{id}/delete.
func (h *Handler) UIApiKeyDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	k, err := h.App.Store.ApiKeys.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil || (k.UserID != u.ID && !u.IsSuperUser()) {
		app.JSONNotFound(w, r)
		return
	}
	_ = h.App.Store.ApiKeys.Delete(r.Context(), k.ID)
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UIRouterPause toggles pause_updates (POST .../router/pause/{handle} | resume/{handle}).
func (h *Handler) UIRouterPause(w http.ResponseWriter, r *http.Request)  { h.routerPause(w, r, true) }
func (h *Handler) UIRouterResume(w http.ResponseWriter, r *http.Request) { h.routerPause(w, r, false) }

func (h *Handler) routerPause(w http.ResponseWriter, r *http.Request, pause bool) {
	rt := h.routerOr404(w, r)
	if rt == nil {
		return
	}
	if err := h.App.Store.Routing.PauseUpdates(r.Context(), rt.ID, pause); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UIResetRouterUpdateTimestamps is POST /api/v4/ui/routers/{id}/reset-update-timestamps.
func (h *Handler) UIResetRouterUpdateTimestamps(w http.ResponseWriter, r *http.Request) {
	rt, err := h.App.Store.Routing.RouterByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	_ = h.App.Store.Routing.SetLastUpdateStarted(r.Context(), rt.ID, nil)
	_, _ = h.App.DB.ExecContext(r.Context(), "UPDATE routers SET last_updated = NULL WHERE id = ?", rt.ID)
	app.JSON(w, http.StatusOK, map[string]bool{"ok": true}, false)
}

// UILookingGlass proxies Bird's Eye for the SPA: GET /api/v4/lg/{handle}/{cmd...}.
func (h *Handler) UILookingGlass(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	rt, err := h.App.Store.Routing.RouterByHandle(r.Context(), urlParam(r, "handle"))
	if err != nil || !rt.HasAPI() {
		app.JSONNotFound(w, r)
		return
	}
	if !rt.Authorise(u.Privs()) {
		app.JSONError(w, http.StatusForbidden, "Insufficient permissions")
		return
	}
	cmd := urlParam(r, "cmd")
	c := lookingglass.New(rt.API.String, u == nil)
	b, err := c.Call(r.Context(), cmd)
	if err != nil {
		app.JSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// Grapher serves /grapher/{type} images with upstream's access control.
func (h *Handler) Grapher(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	g := grapher.FromContext(r.Context())
	if g == nil {
		http.Error(w, "Grapher is not configured", http.StatusServiceUnavailable)
		return
	}
	typ := urlParam(r, "type")
	q := r.URL.Query()
	gi := grapher.New(typ)
	period := grapher.SanitisePeriod(q.Get("period"), "", typ == grapher.TypeLatency)
	if err := gi.SetPeriod(period, nil, nil); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_ = gi.SetCategory(grapher.SanitiseCategory(q.Get("category"), "", false))
	_ = gi.SetProtocol(grapher.SanitiseProtocol(q.Get("protocol"), "", typ == grapher.TypeLatency))
	_ = gi.SetFormat(grapher.SanitiseFormat(q.Get("type"), "png"))
	id := app.Atoi64(q.Get("id"))
	privs := app.Privs(r.Context())
	own := u != nil && u.CustID.Valid
	allow := false
	accessFor := func(key string) (bool, bool) { // (public, allowed-by-level)
		v := h.App.Env.StringOpt(key, "")
		if v == "" {
			return true, true
		}
		if n, ok := parseInt64(v); ok {
			return n == 0, privs >= int(n)
		}
		return false, false
	}
	switch typ {
	case grapher.TypeIXP:
		gi.Name = h.App.Config.Identity.OrgName
		pub, lvl := accessFor("GRAPHER_ACCESS_IXP")
		allow = pub || (u != nil && lvl)
	case grapher.TypeInfrastructure:
		infra, err := h.App.Store.Infra.InfraByID(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.InfrastructureID, gi.Name = infra.ID, infra.Name.String
		pub, lvl := accessFor("GRAPHER_ACCESS_INFRASTRUCTURE")
		allow = pub || (u != nil && lvl)
	case grapher.TypeVlan:
		v, err := h.App.Store.Interfaces.VlanByID(r.Context(), id)
		if err != nil || v.Private {
			http.NotFound(w, r)
			return
		}
		gi.VlanID, gi.VlanNumber, gi.Name = v.ID, v.Number.Int64, v.Name.String
		pub, lvl := accessFor("GRAPHER_ACCESS_VLAN")
		allow = pub || (u != nil && lvl)
	case grapher.TypeLocation:
		l, err := h.App.Store.Infra.LocationByID(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.LocationID, gi.Name = l.ID, l.Name.String
		pub, lvl := accessFor("GRAPHER_ACCESS_LOCATION")
		allow = pub || (u != nil && lvl)
	case grapher.TypeSwitcher:
		s, err := h.App.Store.Switches.SwitchByID(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.SwitcherID, gi.Name = s.ID, s.Name.String
		pub, lvl := accessFor("GRAPHER_ACCESS_SWITCH")
		allow = pub || (u != nil && lvl)
	case grapher.TypeCustomer:
		c, err := h.App.Store.Customers.GetByID(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.CustomerID, gi.Name = c.ID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)
		allow = h.customerGraphAllowed(u, c.ID)
	case grapher.TypePhysicalInterface, grapher.TypeVirtualInterface, grapher.TypeVlanInterface:
		custID, name, err := h.subjectFor(typ, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch typ {
		case grapher.TypePhysicalInterface:
			gi.PhysicalIntID = id
		case grapher.TypeVirtualInterface:
			gi.VirtualIntID = id
		default:
			gi.VlanIntID = id
		}
		gi.CustomerID, gi.Name = custID, name
		allow = h.customerGraphAllowed(u, custID)
	case grapher.TypeP2p:
		s, d := app.Atoi64(q.Get("svli")), app.Atoi64(q.Get("dvli"))
		svli, _, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), s)
		if err != nil || !svli.VirtualInterfaceID.Valid {
			http.NotFound(w, r)
			return
		}
		svi, _ := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), svli.VirtualInterfaceID.Int64)
		if svi == nil {
			http.NotFound(w, r)
			return
		}
		gi.SrcVlanIntID, gi.DstVlanIntID = s, d
		gi.Name = "P2P"
		pub, lvl := accessFor("GRAPHER_ACCESS_P2P")
		allow = pub || (u != nil && lvl) || (own && u.CustID.Int64 == svi.CustID.Int64)
	case grapher.TypeMultiP2p:
		gi.SrcCustomerID, gi.DstCustomerID = app.Atoi64(q.Get("scid")), app.Atoi64(q.Get("dcid"))
		gi.Name = "Customer P2P"
		pub, lvl := accessFor("GRAPHER_ACCESS_P2P")
		allow = pub || (u != nil && lvl) || (own && u.CustID.Int64 == gi.SrcCustomerID)
	case grapher.TypeLatency:
		custID, name, err := h.subjectFor(grapher.TypeVlanInterface, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.VlanIntID, gi.CustomerID, gi.Name = id, custID, name
		allow = h.customerGraphAllowed(u, custID)
	case grapher.TypeTrunk:
		gi.TrunkName = q.Get("id")
		pub, lvl := accessFor("GRAPHER_ACCESS_TRUNK")
		allow = pub || (u != nil && lvl)
	case grapher.TypeCoreBundle:
		cb, err := h.App.Store.Routing.CoreBundleByID(r.Context(), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		gi.CoreBundleID, gi.Name, gi.Side = cb.ID, cb.GraphTitle, q.Get("side")
		pub, lvl := accessFor("GRAPHER_ACCESS_TRUNK")
		allow = pub || (u != nil && lvl)
	default:
		http.NotFound(w, r)
		return
	}
	if !allow {
		http.Error(w, "This action is unauthorized.", http.StatusForbidden)
		return
	}
	if gi.Format == grapher.FormatPNG {
		png, err := g.PNG(r.Context(), gi)
		if err != nil {
			http.Error(w, "No graphing backend configured to support the requested graph type.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(png)
		return
	}
	if gi.Format == grapher.FormatLog || gi.Format == grapher.FormatJSON {
		data, err := g.Data(r.Context(), gi)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if gi.Format == grapher.FormatLog {
			w.Header().Set("Content-Type", "application/json")
			enc := json.NewEncoder(w)
			enc.SetIndent("", "    ")
			_ = enc.Encode(data)
			return
		}
		st := grapher.ComputeStatistics(data)
		app.JSON(w, http.StatusOK, map[string]any{"class": gi.Type, "params": map[string]string{"period": gi.Period, "category": gi.Category, "protocol": gi.Protocol, "type": gi.Format}, "statistics": st.All()}, false)
		return
	}
	http.Error(w, "Unsupported format", http.StatusBadRequest)
}

// subjectFor resolves the owning customer id and a display name for an
// interface graph subject (physical / virtual / vlan interface).
func (h *Handler) subjectFor(typ string, id int64) (int64, string, error) {
	ctx := context.Background()
	switch typ {
	case grapher.TypePhysicalInterface:
		var viID int64
		if err := h.App.DB.GetContext(ctx, &viID, "SELECT virtualinterfaceid FROM physicalinterface WHERE id = ?", id); err != nil {
			return 0, "", err
		}
		return h.viSubject(ctx, viID)
	case grapher.TypeVirtualInterface:
		return h.viSubject(ctx, id)
	default:
		var viID int64
		if err := h.App.DB.GetContext(ctx, &viID, "SELECT virtualinterfaceid FROM vlaninterface WHERE id = ?", id); err != nil {
			return 0, "", err
		}
		return h.viSubject(ctx, viID)
	}
}

func (h *Handler) viSubject(ctx context.Context, viID int64) (int64, string, error) {
	var custID int64
	if err := h.App.DB.GetContext(ctx, &custID, "SELECT custid FROM virtualinterface WHERE id = ?", viID); err != nil {
		return 0, "", err
	}
	c, err := h.App.Store.Customers.GetByID(ctx, custID)
	if err != nil {
		return 0, "", err
	}
	return custID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat), nil
}

func (h *Handler) customerGraphAllowed(u *models.User, custID int64) bool {
	v := h.App.Env.StringOpt("GRAPHER_ACCESS_CUSTOMER", "own_graphs_only")
	if v == "" {
		return true
	}
	if n, ok := parseInt64(v); ok {
		if n == 0 {
			return true
		}
		return u != nil && u.Privs() >= int(n)
	}
	return u != nil && u.IsSuperUser() || (u != nil && u.CustID.Int64 == custID)
}
