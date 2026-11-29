package api

import (
	"fmt"
	"net/http"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Customer notes helpers (unread list / read all) and the profile page's
// notification preference + mailing list subscriptions (upstream
// CustomerNotesController, ProfileController). The mailing-list API v4
// endpoints live in apiv4_ext.go.

func userPrefs(u *models.User) map[string]any {
	if u.Prefs == nil {
		return map[string]any{}
	}
	return map[string]any(u.Prefs)
}

func notesPrefs(u *models.User) map[string]any {
	p := userPrefs(u)
	if n, ok := p["notes"].(map[string]any); ok {
		return n
	}
	return map[string]any{}
}

func (h *Handler) savePrefs(r *http.Request, u *models.User) {
	_ = h.App.Store.Users.SavePrefs(r.Context(), u)
}

// UICustomerNoteUnread is GET /api/v4/ui/customer-note/unread-notes.
func (h *Handler) UICustomerNoteUnread(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	type row struct {
		CID        int64       `db:"cid" json:"cust_id"`
		CName      string      `db:"cname" json:"name"`
		CShortname string      `db:"cshortname" json:"shortname"`
		Latest     db.NullTime `db:"latest" json:"latest"`
	}
	var rows []row
	_ = h.App.DB.SelectContext(r.Context(), &rows, `SELECT cust.id AS cid, cust.name AS cname, cust.shortname AS cshortname, MAX(cn.updated_at) AS latest
		FROM cust JOIN cust_notes cn ON cn.customer_id = cust.id GROUP BY cust.id, cust.name, cust.shortname ORDER BY latest DESC`)
	notes := notesPrefs(u)
	lastRead, _ := notes["last_read"].(map[string]any)
	readUpto, _ := notes["read_upto"].(string)
	out := []row{}
	for _, c := range rows {
		latest := ""
		if c.Latest.Valid {
			latest = c.Latest.Time.Format("2006-01-02 15:04:05")
		}
		lr := ""
		if lastRead != nil {
			lr, _ = lastRead[fmt.Sprint(c.CID)].(string)
		}
		if (readUpto == "" || readUpto < latest) && (lr == "" || lr < latest) {
			out = append(out, c)
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"notes": out}, false)
}

// UICustomerNoteReadAll is POST /api/v4/ui/customer-note/read-all.
func (h *Handler) UICustomerNoteReadAll(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	u.SetPref("notes.last_read", nil)
	u.SetPref("notes.read_upto", db.Now().Format("2006-01-02 15:04:05"))
	h.savePrefs(r, u)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "All notes have been mark as read."}, false)
}

// UIProfileOptions is GET /api/v4/ui/profile/options: mailing lists and the
// user's current notification / subscription preferences.
func (h *Handler) UIProfileOptions(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	type ml struct {
		Key     string `json:"key"`
		Name    string `json:"name"`
		Desc    string `json:"desc"`
		Email   string `json:"email"`
		Archive string `json:"archive"`
	}
	lists := []ml{}
	for k, l := range h.App.Config.MailLists.Lists {
		lists = append(lists, ml{Key: k, Name: l.Name, Desc: l.Desc, Email: l.Email, Archive: l.Archive})
	}
	subs := map[string]string{}
	if m, ok := userPrefs(u)["mailinglist"].(map[string]any); ok {
		for k := range h.App.Config.MailLists.Lists {
			if v, ok := m[k].(string); ok {
				subs[k] = v
			}
		}
	}
	notif, _ := notesPrefs(u)["global_notifs"].(string)
	notes := notesPrefs(u)
	cw, _ := notes["customer_watching"].(map[string]any)
	nw, _ := notes["note_watching"].(map[string]any)
	if cw == nil {
		cw = map[string]any{}
	}
	if nw == nil {
		nw = map[string]any{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"mailing_lists_enabled": h.App.Config.MailLists.Enabled, "mailing_lists": lists, "subscriptions": subs, "notify": notif, "customer_watching": cw, "note_watching": nw}, false)
}

// UIProfileNotification is POST /api/v4/ui/profile/notification {notify: none|watched|all}.
func (h *Handler) UIProfileNotification(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	notify := formValue(in, "notify")
	if notify != "none" && notify != "watched" && notify != "all" {
		h.respondErrors(w, formErrors{"notify": {"The selected notify is invalid."}})
		return
	}
	u.SetPref("notes.global_notifs", notify)
	h.savePrefs(r, u)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Notification preference updated."}, false)
}

// UIProfileMailingLists is POST /api/v4/ui/profile/mailing-lists {ml_<key>: "0"|"1"}.
func (h *Handler) UIProfileMailingLists(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	if !h.App.Config.MailLists.Enabled {
		app.JSON(w, http.StatusOK, map[string]any{"success": false, "message": "Mailing list subscriptions is not enabled."}, false)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	for name := range h.App.Config.MailLists.Lists {
		if _, ok := in["ml_"+name]; ok {
			if formBool(in, "ml_"+name) {
				u.SetPref("mailinglist."+name, "1")
			} else {
				u.SetPref("mailinglist."+name, "0")
			}
		}
	}
	h.savePrefs(r, u)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Mailing list subscriptions updated and will take effect within 12 hours."}, false)
}
