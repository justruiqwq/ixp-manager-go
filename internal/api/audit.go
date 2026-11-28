package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Change logging mirroring IXP\Traits\Observable: every create / update /
// delete of an observed model writes a row to `log` with the model's
// attributes (new / old / changed) and a readable message. The rows feed the
// admin Logs screen (LogController) and the per-object history panels.

const (
	auditCreated = "CREATED"
	auditUpdated = "UPDATED"
	auditDeleted = "DELETED"
)

// rowAttrs loads a row as a map (nil when it does not exist).
func (h *Handler) rowAttrs(ctx context.Context, table string, id int64) map[string]any {
	rows, err := h.App.DB.QueryxContext(ctx, "SELECT * FROM `"+table+"` WHERE id = ?", id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	if !rows.Next() {
		return nil
	}
	m := map[string]any{}
	if err := rows.MapScan(m); err != nil {
		return nil
	}
	for k, v := range m {
		switch x := v.(type) {
		case []byte:
			m[k] = string(x)
		case time.Time:
			m[k] = x.Format("2006-01-02 15:04:05")
		}
	}
	return m
}

// auditImplodeAssoc mirrors Observable::logImplodeAssoc().
func auditImplodeAssoc(attrs map[string]any) string {
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := attrs[k]
		switch x := v.(type) {
		case nil:
			v = ""
		case bool:
			if x {
				v = 1
			} else {
				v = 0
			}
		}
		fmt.Fprintf(&b, "{ %s => %v } ", k, v)
	}
	return strings.TrimSpace(b.String())
}

// lookupCol fetches one column of a row ("" when missing).
func (h *Handler) lookupCol(ctx context.Context, table, col string, id int64) string {
	var s string
	_ = h.App.DB.GetContext(ctx, &s, "SELECT `"+col+"` FROM `"+table+"` WHERE id = ?", id)
	return s
}

// attrInt reads an int attribute from a row map.
func attrInt(a map[string]any, k string) int64 {
	if a == nil {
		return 0
	}
	switch x := a[k].(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case []byte:
		return app.Atoi64(string(x))
	case string:
		return app.Atoi64(x)
	case float64:
		return int64(x)
	case nil:
		return 0
	}
	return app.Atoi64(fmt.Sprint(a[k]))
}

// auditSubject mirrors the models' logSubject() overrides (the readable
// message stored with each change); models without an override use the
// attribute dump.
func (h *Handler) auditSubject(r *http.Request, model string, a map[string]any) string {
	ctx := r.Context()
	id := attrInt(a, "id")
	str := func(k string) string {
		if a == nil || a[k] == nil {
			return ""
		}
		return fmt.Sprint(a[k])
	}
	lk := func(table string, id int64, col string) string { return h.lookupCol(ctx, table, col, id) }
	switch model {
	case "Customer":
		return fmt.Sprintf("Customer [id:%d] '%s'", id, str("name"))
	case "CustomerNote":
		return fmt.Sprintf("Customer Note [id:%d] belonging to Customer [id:%d] '%s'", id, attrInt(a, "customer_id"), lk("cust", attrInt(a, "customer_id"), "name"))
	case "CustomerToUser":
		cid, uid := attrInt(a, "customer_id"), attrInt(a, "user_id")
		return fmt.Sprintf("Customer To User [id:%d] belonging to Customer [id:%d] '%s' and User [id:%d] '%s'", id, cid, lk("cust", cid, "name"), uid, lk("user", uid, "username"))
	case "CompanyBillingDetail", "CompanyRegisteredDetail":
		var cid int64
		_ = h.App.DB.GetContext(ctx, &cid, "SELECT id FROM cust WHERE company_billing_detail_id = ? OR company_registered_detail_id = ? LIMIT 1", id, id)
		what := "Billing Detail"
		if model == "CompanyRegisteredDetail" {
			what = "Registered Detail"
		}
		return fmt.Sprintf("%s [id:%d] belonging to Customer [id:%d] '%s'", what, id, cid, lk("cust", cid, "shortname"))
	case "Cabinet":
		return fmt.Sprintf("Rack (Cabinet) [id:%d] '%s'", id, str("name"))
	case "Location":
		return fmt.Sprintf("Facility (Location) [id:%d] '%s'", id, str("name"))
	case "Vendor", "Infrastructure", "Switcher", "ConsoleServer":
		return fmt.Sprintf("%s [id:%d] '%s'", model, id, str("name"))
	case "Vlan":
		inf := attrInt(a, "infrastructureid")
		return fmt.Sprintf("Vlan [id:%d] '%s' belonging to Infrastructure [id:%d] '%s'", id, str("name"), inf, lk("infrastructure", inf, "name"))
	case "IrrdbConfig":
		return fmt.Sprintf("IRRDB Config [id:%d] '%s', '%s'", id, str("host"), str("source"))
	case "NetworkInfo":
		vid := attrInt(a, "vlanid")
		return fmt.Sprintf("Network Info [id:%d] '%s' belonging to Vlan [id:%d] '%s'", id, str("network"), vid, lk("vlan", vid, "name"))
	case "Router":
		vid := attrInt(a, "vlan_id")
		return fmt.Sprintf("Router [id:%d] '%s' belonging to Vlan [id:%d] '%s'", id, str("handle"), vid, lk("vlan", vid, "name"))
	case "Contact":
		cid := attrInt(a, "custid")
		return fmt.Sprintf("Contact [id:%d] belonging to Customer [id:%d] '%s'", id, cid, lk("cust", cid, "shortname"))
	case "VirtualInterface":
		cid := attrInt(a, "custid")
		return fmt.Sprintf("Virtual Interface [id:%d] belonging to Customer [id:%d] '%s'", id, cid, lk("cust", cid, "name"))
	case "PhysicalInterface":
		return fmt.Sprintf("Physical Interface [id:%d] belonging to Virtual Interface [id:%d]", id, attrInt(a, "virtualinterfaceid"))
	case "VlanInterface":
		return fmt.Sprintf("VLAN Interface [id:%d] belonging to Virtual Interface [id:%d]", id, attrInt(a, "virtualinterfaceid"))
	case "SflowReceiver":
		return fmt.Sprintf("Sflow Receiver [id:%d] '%s' belonging to Vlan [id:%d]", id, str("dst_ip"), attrInt(a, "virtual_interface_id"))
	case "Layer2Address":
		return fmt.Sprintf("Layer2Address [id:%d] '%s' belonging to VlanInterface [id:%d]", id, models.FormatMAC(str("mac"), ":"), attrInt(a, "vlan_interface_id"))
	case "CoreBundle":
		return fmt.Sprintf("Core Bundle [id:%d] '%s'", id, str("description"))
	case "CoreLink":
		cb := attrInt(a, "core_bundle_id")
		return fmt.Sprintf("Core Link [id:%d] belonging to Core Bundle [id:%d] '%s'", id, cb, lk("corebundles", cb, "description"))
	case "ConsoleServerConnection":
		cs := attrInt(a, "console_server_id")
		return fmt.Sprintf("Console Server Connection [id:%d] belonging to Console Server [id:%d] '%s'", id, cs, lk("console_server", cs, "name"))
	case "CustomerEquipment":
		cab := attrInt(a, "cabinetid")
		return fmt.Sprintf("Colocated Equipment (Customer Equipment) [id:%d] belonging to Rack (Cabinet) [id:%d] '%s'", id, cab, lk("cabinet", cab, "name"))
	case "PatchPanel":
		return fmt.Sprintf("Patch Panel [id:%d] '%s'", id, str("name"))
	case "PatchPanelPort":
		pp := attrInt(a, "patch_panel_id")
		var name string
		_ = h.App.DB.GetContext(ctx, &name, "SELECT CONCAT(COALESCE(pp.port_prefix,''), ppp.number) FROM patch_panel_port ppp LEFT JOIN patch_panel pp ON pp.id = ppp.patch_panel_id WHERE ppp.id = ?", id)
		return fmt.Sprintf("Patch Panel Port [id:%d] '%s' belonging to Patch Panel [id:%d] '%s'", id, name, pp, lk("patch_panel", pp, "name"))
	case "PatchPanelPortFile":
		port := attrInt(a, "patch_panel_port_id")
		var name string
		_ = h.App.DB.GetContext(ctx, &name, "SELECT CONCAT(COALESCE(pp.port_prefix,''), ppp.number) FROM patch_panel_port ppp LEFT JOIN patch_panel pp ON pp.id = ppp.patch_panel_id WHERE ppp.id = ?", port)
		return fmt.Sprintf("Patch Panel Port File [id:%d] '%s' belonging to Patch Panel Port [id:%d] '%s'", id, str("name"), port, name)
	case "DocstoreFile":
		return fmt.Sprintf("Docstore File [id:%d] '%s'", id, str("name"))
	case "Logo":
		cid := attrInt(a, "customer_id")
		return fmt.Sprintf("Logo [id:%d] belonging to Customer [id:%d] '%s'", id, cid, lk("cust", cid, "name"))
	case "DocstoreCustomerFile":
		cid := attrInt(a, "cust_id")
		return fmt.Sprintf("Docstore File [id:%d] '%s' belonging to Customer [id:%d] '%s'", id, str("name"), cid, lk("cust", cid, "name"))
	}
	return auditImplodeAssoc(a)
}

// audit writes one log row. newAttrs / oldAttrs may be nil depending on action.
func (h *Handler) audit(r *http.Request, model string, id int64, action string, newAttrs, oldAttrs map[string]any) {
	if h.App.Config.IXPFe.Frontend.Disabled["logs"] {
		return
	}
	msg := newAttrs
	if action == auditDeleted {
		msg = oldAttrs
	}
	message := h.auditSubject(r, model, msg)
	changed := map[string]any{}
	if action == auditUpdated {
		for k, v := range newAttrs {
			if ov, ok := oldAttrs[k]; !ok || fmt.Sprint(ov) != fmt.Sprint(v) {
				changed[k] = v
			}
		}
	}
	modelsJSON := models.JSON{"new": nil, "old": nil, "changed": nil}
	if action != auditDeleted {
		modelsJSON["new"] = newAttrs
	}
	if action != auditCreated {
		modelsJSON["old"] = oldAttrs
	}
	if action == auditUpdated {
		modelsJSON["changed"] = changed
	}
	l := &models.Log{Model: model, ModelID: db.Int64From(id), Action: action, Message: message, Models: modelsJSON}
	if u := app.UserFrom(r.Context()); u != nil {
		l.UserID = db.Int64From(u.ID)
	}
	_ = h.App.Store.Logs.Create(r.Context(), l)
}

// auditCreate logs a created row.
func (h *Handler) auditCreate(r *http.Request, table, model string, id int64) {
	h.audit(r, model, id, auditCreated, h.rowAttrs(r.Context(), table, id), nil)
}

// auditUpdate logs an updated row; `before` is the attribute map captured
// before the change (rowAttrs), nil when the object was not loaded first.
func (h *Handler) auditUpdate(r *http.Request, table, model string, id int64, before map[string]any) {
	if before == nil {
		return // nothing to diff against: skip rather than log an empty "old"
	}
	h.audit(r, model, id, auditUpdated, h.rowAttrs(r.Context(), table, id), before)
}

// auditDelete logs a deleted row from its pre-delete attributes.
func (h *Handler) auditDelete(r *http.Request, model string, id int64, before map[string]any) {
	if before == nil {
		return
	}
	h.audit(r, model, id, auditDeleted, nil, before)
}
