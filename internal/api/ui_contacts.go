package api

import (
	"fmt"
	"net/http"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// ---------------------------------------------------------------------------
// Contacts (Contact\ContactController): CRUD with contact-group membership.
// ---------------------------------------------------------------------------

// UIContacts is GET /api/v4/ui/contacts?customer= — contacts with their groups.
func (h *Handler) UIContacts(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	custID := app.Atoi64(r.URL.Query().Get("customer"))
	type crow struct {
		models.Contact
		CustomerName string                `json:"customer_name"`
		Groups       []models.ContactGroup `json:"groups"`
	}
	out := []crow{}
	var rows []models.Contact
	if custID != 0 {
		rows, _ = h.App.Store.Contacts.ContactsForCustomer(r.Context(), custID)
	} else {
		_ = h.App.Store.DB().SelectContext(r.Context(), &rows, "SELECT * FROM contact ORDER BY name")
	}
	for i := range rows {
		c := rows[i]
		cname := ""
		if c.CustID.Valid {
			if cu, _ := h.App.Store.Customers.GetByID(r.Context(), c.CustID.Int64); cu != nil {
				cname = cu.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)
			}
		}
		if !match(p.Q, c.Name, c.Email.String, c.Position.String, cname) {
			continue
		}
		groups, _ := h.App.Store.Contacts.ContactGroupsForContact(r.Context(), c.ID)
		if groups == nil {
			groups = []models.ContactGroup{}
		}
		out = append(out, crow{Contact: c, CustomerName: cname, Groups: groups})
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIContactStore is POST /api/v4/ui/contacts (create) and POST /api/v4/ui/contacts/{id} (update).
func (h *Handler) UIContactStore(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	var c *models.Contact
	if id != 0 {
		c, err = h.App.Store.Contacts.ContactByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	} else {
		c = &models.Contact{}
	}
	e := formErrors{}
	name := formValue(in, "name")
	if name == "" {
		e.add("name", "The name field is required.")
	} else if len(name) > 255 {
		e.add("name", "The name may not be greater than 255 characters.")
	}
	for k, max := range map[string]int{"position": 255, "email": 255, "phone": 25, "mobile": 25, "notes": 255} {
		if v := formValue(in, k); len(v) > max {
			e.add(k, "The "+k+" may not be greater than "+fmt.Sprint(max)+" characters.")
		}
	}
	if v := formValue(in, "email"); v != "" && !emailRe.MatchString(v) {
		e.add("email", "The email must be a valid email address.")
	}
	for _, k := range []string{"phone", "mobile"} {
		if m := phoneMsg(formValue(in, k)); m != "" {
			e.add(k, m)
		}
	}
	custID := app.Atoi64(formValue(in, "custid"))
	if !us.IsSuperUser() {
		custID = us.CustID.Int64
	} else if !h.existsRow(r, "cust", custID) {
		e.add("custid", "The selected custid is invalid.")
	}
	// Group memberships.
	var groupIDs []int64
	if raw, ok := in["groups"]; ok {
		switch g := raw.(type) {
		case []any:
			for _, x := range g {
				if n := app.Atoi64(fmt.Sprint(x)); n != 0 {
					groupIDs = append(groupIDs, n)
				}
			}
		case string:
			for _, s := range strings.Split(g, ",") {
				if n := app.Atoi64(s); n != 0 {
					groupIDs = append(groupIDs, n)
				}
			}
		}
	}
	all, _ := h.App.Store.Contacts.ContactGroups(r.Context())
	known := map[int64]bool{}
	for _, g := range all {
		known[g.ID] = true
	}
	for _, gid := range groupIDs {
		if !known[gid] {
			e.add("groups", "The selected contact group is invalid.")
			break
		}
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	c.CustID, c.Name = db.Int64From(custID), name
	c.Position, c.Email, c.Phone, c.Mobile, c.Notes = db.StringOrNull(formValue(in, "position")), db.StringOrNull(formValue(in, "email")), db.StringOrNull(formValue(in, "phone")), db.StringOrNull(formValue(in, "mobile")), db.StringOrNull(formValue(in, "notes"))
	c.LastUpdatedBy = db.Int64From(us.ID)
	msg := "Contact updated."
	before := map[string]any(nil)
	if id != 0 {
		before = h.rowAttrs(r.Context(), "contact", id)
	}
	if id == 0 {
		c.Creator = db.NullStringFrom(us.Username.String)
		if err := h.App.Store.Contacts.CreateContact(r.Context(), c); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "contact", "Contact", c.ID)
		msg = "Contact created."
	} else if err := h.App.Store.Contacts.UpdateContact(r.Context(), c); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else {
		h.auditUpdate(r, "contact", "Contact", c.ID, before)
	}
	if _, ok := in["groups"]; ok {
		if err := h.App.Store.Contacts.SyncContactGroups(r.Context(), c.ID, groupIDs); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": c.ID}, false)
}

// UIContactDelete is POST /api/v4/ui/contacts/{id}/delete.
func (h *Handler) UIContactDelete(w http.ResponseWriter, r *http.Request) {
	us := app.UserFrom(r.Context())
	c, err := h.App.Store.Contacts.ContactByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !us.IsSuperUser() && c.CustID.Int64 != us.CustID.Int64 {
		app.JSONAbort(w, r, http.StatusForbidden, "This action is unauthorized.")
		return
	}
	before := h.rowAttrs(r.Context(), "contact", c.ID)
	if err := h.App.Store.Contacts.DeleteContact(r.Context(), c.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "Contact", c.ID, before)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Contact deleted."}, false)
}
