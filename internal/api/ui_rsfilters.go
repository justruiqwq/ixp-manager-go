package api

import (
	"fmt"
	"net/http"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
)

// Route server filters, UI edition (upstream RsFilterController +
// RouteServerFilterAggregator): staged rules in route_server_filters, a
// production copy in route_server_filters_prod, revert / commit between them.

var rsfAdvertiseText = map[string]string{models.RSFilterAsIs: "Advertise As Is", models.RSFilterNoAdvertise: "Do Not Advertise", models.RSFilterPrependOnce: "Prepend My ASN x1", models.RSFilterPrependTwice: "Prepend My ASN x2", models.RSFilterPrependThrice: "Prepend My ASN x3"}
var rsfReceiveText = map[string]string{models.RSFilterAsIs: "Receive As Is", models.RSFilterNoAdvertise: "Do Not Receive (Drop)", models.RSFilterPrependOnce: "Prepend Peer's ASN x1", models.RSFilterPrependTwice: "Prepend Peer's ASN x2", models.RSFilterPrependThrice: "Prepend Peer's ASN x3"}

// rsfCustomerAuthorised mirrors the RouteServerFilterPolicy: superusers for any
// customer, customer admins for their own customer.
func (h *Handler) rsfCustomerAuthorised(r *http.Request, custID int64, allowCustUser bool) bool {
	u := app.UserFrom(r.Context())
	if u == nil {
		return false
	}
	if u.IsSuperUser() {
		return true
	}
	if u.CustID.Int64 != custID {
		return false
	}
	if !(u.IsCustAdmin() || (allowCustUser && u.IsCustUser())) {
		return false
	}
	var rs int
	_ = h.App.DB.GetContext(r.Context(), &rs, "SELECT COUNT(*) FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid WHERE vi.custid = ? AND vli.rsclient = 1", custID)
	return rs > 0
}

func (h *Handler) rsfCustomer(w http.ResponseWriter, r *http.Request, custID int64) *models.Customer {
	c, err := h.App.Store.Customers.GetByID(r.Context(), custID)
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return nil
	}
	if !h.rsfCustomerAuthorised(r, custID, r.Method == http.MethodGet) {
		app.JSONAbort(w, r, http.StatusForbidden, "This action is unauthorized.")
		return nil
	}
	return c
}

// rsfView is a filter with its peer / vlan names.
type rsfView struct {
	ID               int64        `db:"id" json:"id"`
	CustomerID       int64        `db:"customer_id" json:"customer_id"`
	PeerID           *int64       `db:"peer_id" json:"peer_id"`
	VlanID           *int64       `db:"vlan_id" json:"vlan_id"`
	ReceivedPrefix   *string      `db:"received_prefix" json:"received_prefix"`
	AdvertisedPrefix *string      `db:"advertised_prefix" json:"advertised_prefix"`
	Protocol         *int64       `db:"protocol" json:"protocol"`
	ActionAdvertise  *string      `db:"action_advertise" json:"action_advertise"`
	ActionReceive    *string      `db:"action_receive" json:"action_receive"`
	Enabled          bool         `db:"enabled" json:"enabled"`
	OrderBy          int64        `db:"order_by" json:"order_by"`
	Live             string       `db:"live" json:"live"`
	CreatedAt        *db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt        *db.NullTime `db:"updated_at" json:"updated_at"`
	PeerName         string       `db:"peer_name" json:"peer_name"`
	VlanName         string       `db:"vlan_name" json:"vlan_name"`
}

func (h *Handler) rsfList(r *http.Request, table string, custID int64) []rsfView {
	out := []rsfView{}
	q := "SELECT f.*, COALESCE(p.name,'') AS peer_name, COALESCE(v.name,'') AS vlan_name FROM `" + table + "` f LEFT JOIN cust p ON p.id = f.peer_id LEFT JOIN vlan v ON v.id = f.vlan_id WHERE f.customer_id = ? ORDER BY f.order_by, f.id"
	if err := h.App.DB.SelectContext(r.Context(), &out, q, custID); err != nil {
		h.App.Log.Warn("rs-filter list", "err", err.Error())
	}
	return out
}

// UIRsFilterCustomers is GET /api/v4/ui/rs-filters/customers (admin list-customers).
func (h *Handler) UIRsFilterCustomers(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID        int64  `db:"id" json:"id"`
		Name      string `db:"name" json:"name"`
		ProdRules int64  `db:"prod_rules" json:"prod_rules"`
	}
	rows := []row{}
	_ = h.App.DB.SelectContext(r.Context(), &rows, "SELECT cust.id, cust.name, COUNT(route_server_filters_prod.id) AS prod_rules FROM cust JOIN route_server_filters_prod ON cust.id = route_server_filters_prod.customer_id GROUP BY cust.id, cust.name ORDER BY cust.name")
	if rows == nil {
		rows = []row{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// rsfInSync mirrors RouteServerFilterAggregator::inSync().
func rsfInSync(u, p []rsfView) bool {
	if len(u) > 0 && len(p) == 0 {
		return false
	}
	if len(u) != len(p) {
		return false
	}
	for i := range u {
		a, b := u[i], p[i]
		if a.CustomerID != b.CustomerID || !eqPtr(a.PeerID, b.PeerID) || !eqPtr(a.VlanID, b.VlanID) || !eqPtr(a.ReceivedPrefix, b.ReceivedPrefix) || !eqPtr(a.AdvertisedPrefix, b.AdvertisedPrefix) ||
			!eqPtr(a.Protocol, b.Protocol) || !eqPtr(a.ActionAdvertise, b.ActionAdvertise) || !eqPtr(a.ActionReceive, b.ActionReceive) || a.Enabled != b.Enabled || a.OrderBy != b.OrderBy {
			return false
		}
	}
	return true
}

// UIRsFilterList is GET /api/v4/ui/rs-filters/{cust}.
func (h *Handler) UIRsFilterList(w http.ResponseWriter, r *http.Request) {
	c := h.rsfCustomer(w, r, paramInt(r, "cust"))
	if c == nil {
		return
	}
	u, p := h.rsfList(r, "route_server_filters", c.ID), h.rsfList(r, "route_server_filters_prod", c.ID)
	app.JSON(w, http.StatusOK, map[string]any{"customer": map[string]any{"id": c.ID, "name": c.Name.String, "formatted_name": c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)}, "filters": u, "filters_prod": p, "in_sync": rsfInSync(u, p), "ttl": h.App.Config.IXPFe.RSFilters.TTL, "advertise_actions": rsfAdvertiseText, "receive_actions": rsfReceiveText}, false)
}

func (h *Handler) rsfCopy(r *http.Request, from, to string, custID int64) error {
	ctx := r.Context()
	tx, err := h.App.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	var all []models.RouteServerFilter
	if err := tx.SelectContext(ctx, &all, "SELECT customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol, action_advertise, action_receive, enabled, order_by, live FROM `"+from+"` WHERE customer_id = ?", custID); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM `"+to+"` WHERE customer_id = ?", custID); err != nil {
		_ = tx.Rollback()
		return err
	}
	for _, x := range all {
		if _, err := tx.ExecContext(ctx, "INSERT INTO `"+to+"` (customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol, action_advertise, action_receive, enabled, order_by, live, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
			x.CustomerID, x.PeerID, x.VlanID, x.ReceivedPrefix, x.AdvertisedPrefix, x.Protocol, x.ActionAdvertise, x.ActionReceive, x.Enabled, x.OrderBy, x.Live, db.Now(), db.Now()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// UIRsFilterRevert is POST /api/v4/ui/rs-filters/{cust}/revert.
func (h *Handler) UIRsFilterRevert(w http.ResponseWriter, r *http.Request) {
	c := h.rsfCustomer(w, r, paramInt(r, "cust"))
	if c == nil {
		return
	}
	if err := h.rsfCopy(r, "route_server_filters_prod", "route_server_filters", c.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Staged changes reverted."}, false)
}

// UIRsFilterCommit is POST /api/v4/ui/rs-filters/{cust}/commit.
func (h *Handler) UIRsFilterCommit(w http.ResponseWriter, r *http.Request) {
	c := h.rsfCustomer(w, r, paramInt(r, "cust"))
	if c == nil {
		return
	}
	if err := h.rsfCopy(r, "route_server_filters", "route_server_filters_prod", c.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.App.Log.Info(userLabel(r) + " commited route server filter changes")
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Staged changes commited. " + h.App.Config.IXPFe.RSFilters.TTL}, false)
}

// UIRsFilterForm is GET /api/v4/ui/rs-filters/{cust}/form[?id=]: options for the edit form.
func (h *Handler) UIRsFilterForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := h.rsfCustomer(w, r, paramInt(r, "cust"))
	if c == nil {
		return
	}
	id := app.Atoi64(r.URL.Query().Get("id"))
	var rsf *models.RouteServerFilter
	if id != 0 {
		rsf, _ = h.App.Store.Routing.RSFilterByID(ctx, id)
		if rsf == nil || rsf.CustomerID.Int64 != c.ID {
			app.JSONNotFound(w, r)
			return
		}
	}
	type opt struct {
		ID   int64  `db:"id" json:"id"`
		Name string `db:"name" json:"name"`
	}
	vlans := []opt{{ID: 0, Name: "All LANs"}}
	var vopts []opt
	_ = h.App.DB.SelectContext(ctx, &vopts, `SELECT DISTINCT v.id, v.name FROM vlan v LEFT JOIN vlaninterface vli ON vli.vlanid = v.id LEFT JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid
		WHERE vi.custid = ? AND v.private = 0 AND v.peering_manager = 1 AND vli.rsclient = 1 ORDER BY v.name`, c.ID)
	vlans = append(vlans, vopts...)
	var vlanID, proto int64
	if rsf != nil {
		vlanID, proto = rsf.VlanID.Int64, rsf.Protocol.Int64
	}
	peers := []opt{{ID: 0, Name: "All Peers"}}
	var popts []opt
	q := `SELECT DISTINCT c.id, c.name FROM cust c LEFT JOIN virtualinterface vi ON vi.custid = c.id LEFT JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		LEFT JOIN vlan v ON v.id = vli.vlanid LEFT JOIN routers r ON r.vlan_id = v.id WHERE vli.rsclient = 1`
	args := []any{}
	if proto == 4 || proto == 6 {
		q += " AND r.protocol = ? AND vli.ipv?enabled = 1"
		args = append(args, proto, proto)
	} else {
		q += " AND (r.protocol = 4 OR r.protocol = 6) AND (vli.ipv4enabled = 1 OR vli.ipv6enabled = 1)"
	}
	if vlanID > 0 {
		q += " AND v.id = ?"
		args = append(args, vlanID)
	}
	var poptsRaw []opt
	_ = h.App.DB.SelectContext(ctx, &poptsRaw, q+" ORDER BY c.name", args...)
	for _, p := range poptsRaw {
		if p.ID != c.ID {
			popts = append(popts, p)
		}
	}
	peers = append(peers, popts...)
	prefixes := []string{}
	if c.MaxPrefixes.Int64 < 2000 {
		_ = h.App.DB.SelectContext(ctx, &prefixes, "SELECT prefix FROM irrdb_prefix WHERE customer_id = ? AND protocol = ? ORDER BY prefix", c.ID, proto)
	}
	if prefixes == nil {
		prefixes = []string{}
	}
	var rsfJSON any
	if rsf != nil {
		var one []rsfView
		if err := h.App.DB.SelectContext(ctx, &one, "SELECT f.*, COALESCE(p.name,'') AS peer_name, COALESCE(v.name,'') AS vlan_name FROM route_server_filters f LEFT JOIN cust p ON p.id = f.peer_id LEFT JOIN vlan v ON v.id = f.vlan_id WHERE f.id = ?", rsf.ID); err != nil {
			h.App.Log.Warn("rs-filter form", "err", err.Error())
		}
		if len(one) > 0 {
			rsfJSON = one[0]
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"rsf": rsfJSON, "vlans": vlans, "protocols": models.RouterProtocols, "peers": peers, "advertised_prefixes": prefixes, "advertise_actions": rsfAdvertiseText, "receive_actions": rsfReceiveText}, false)
}

// rsfValidate mirrors Requests\RouteServerFilter\Store::rules().
func (h *Handler) rsfValidate(r *http.Request, in map[string]any, e formErrors) {
	ctx := r.Context()
	proto := app.Atoi64(formValue(in, "protocol"))
	if v := app.Atoi64(formValue(in, "peer_id")); v != 0 {
		if !h.existsRow(r, "cust", v) {
			e.add("peer_id", "Customer is invalid / does not exist.")
		}
	}
	if v := app.Atoi64(formValue(in, "vlan_id")); v != 0 {
		if !h.existsRow(r, "vlan", v) {
			e.add("vlan_id", "Vlan is invalid / does not exist.")
		}
	}
	if proto != 0 && proto != 4 && proto != 6 {
		e.add("protocol", "The selected protocol is invalid.")
	}
	checkPrefix := func(field string) {
		v := formValue(in, field)
		if v == "" || v == "*" {
			return
		}
		if len(v) > 43 {
			e.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" may not be greater than 43 characters.")
			return
		}
		okCIDR := netutil.IsIPv6CIDR(v)
		if proto == 4 {
			okCIDR = netutil.IsIPv4CIDR(v)
		}
		if !okCIDR {
			e.add(field, "Invalid IPv"+fmt.Sprint(proto)+" CIDR")
			return
		}
		bits := 128
		minSize := h.App.Config.IXP.IRRDB.MinV6SubnetSize
		if proto == 4 {
			bits, minSize = 32, h.App.Config.IXP.IRRDB.MinV4SubnetSize
		}
		if maskLen(v) < minSize || maskLen(v) > bits {
			e.add(field, fmt.Sprintf("The %s must be at least a /%d", strings.ReplaceAll(field, "_", " "), minSize))
		}
		_ = ctx
	}
	checkPrefix("advertised_prefix")
	checkPrefix("received_prefix")
	for field, allowed := range map[string]map[string]string{"action_advertise": rsfAdvertiseText, "action_receive": rsfReceiveText} {
		v := formValue(in, field)
		if v == "" || v == "Null" {
			continue
		}
		if _, ok := allowed[v]; !ok {
			e.add(field, "The selected "+strings.ReplaceAll(field, "_", " ")+" is invalid.")
		}
	}
}

func maskLen(cidr string) int {
	if i := strings.LastIndex(cidr, "/"); i > 0 {
		return int(app.Atoi64(cidr[i+1:]))
	}
	return -1
}

// UIRsFilterStore is POST /api/v4/ui/rs-filters/{cust} (create) and POST /api/v4/ui/rs-filters/{cust}/{id} (update).
func (h *Handler) UIRsFilterStore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := h.rsfCustomer(w, r, paramInt(r, "cust"))
	if c == nil {
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	e := formErrors{}
	h.rsfValidate(r, in, e)
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	nullableID := func(k string) db.NullInt64 {
		if v := app.Atoi64(formValue(in, k)); v != 0 {
			return db.Int64From(v)
		}
		return db.NullInt64{}
	}
	nullablePrefix := func(k string) db.NullString {
		v := formValue(in, k)
		if v == "" || v == "*" {
			return db.NullString{}
		}
		return db.NullStringFrom(v)
	}
	nullableAction := func(k string) db.NullString {
		v := formValue(in, k)
		if v == "" || v == "Null" {
			return db.NullString{}
		}
		return db.NullStringFrom(v)
	}
	var proto db.NullInt64
	if p := app.Atoi64(formValue(in, "protocol")); p != 0 {
		proto = db.Int64From(p)
	}
	if id == 0 {
		var maxOrder int64
		_ = h.App.DB.GetContext(ctx, &maxOrder, "SELECT COALESCE(MAX(order_by),0) FROM route_server_filters WHERE customer_id = ?", c.ID)
		res, err := h.App.DB.ExecContext(ctx, "INSERT INTO route_server_filters (customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol, action_advertise, action_receive, enabled, order_by, live, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,1,?,?,NOW(),NOW())",
			c.ID, nullableID("peer_id"), nullableID("vlan_id"), nullablePrefix("received_prefix"), nullablePrefix("advertised_prefix"), proto, nullableAction("action_advertise"), nullableAction("action_receive"), maxOrder+1, "1")
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		newID, _ := res.LastInsertId()
		h.auditCreate(r, "route_server_filters", "RouteServerFilter", newID)
		h.App.Log.Info(userLabel(r) + " created a route server filter with ID " + fmt.Sprint(newID))
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Route Server Filter created", "id": newID}, false)
		return
	}
	rsf, _ := h.App.Store.Routing.RSFilterByID(ctx, id)
	if rsf == nil || rsf.CustomerID.Int64 != c.ID {
		app.JSONNotFound(w, r)
		return
	}
	before := h.rowAttrs(ctx, "route_server_filters", id)
	if _, err := h.App.DB.ExecContext(ctx, "UPDATE route_server_filters SET peer_id=?, vlan_id=?, received_prefix=?, advertised_prefix=?, protocol=?, action_advertise=?, action_receive=?, updated_at=NOW() WHERE id=?",
		nullableID("peer_id"), nullableID("vlan_id"), nullablePrefix("received_prefix"), nullablePrefix("advertised_prefix"), proto, nullableAction("action_advertise"), nullableAction("action_receive"), id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "route_server_filters", "RouteServerFilter", id, before)
	h.App.Log.Info(userLabel(r) + " updated a route server filter with ID " + fmt.Sprint(id))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Route Server Filter updated", "id": id}, false)
}

func (h *Handler) rsfLoad(w http.ResponseWriter, r *http.Request) *models.RouteServerFilter {
	rsf, err := h.App.Store.Routing.RSFilterByID(r.Context(), paramInt(r, "id"))
	if err != nil || rsf == nil {
		app.JSONNotFound(w, r)
		return nil
	}
	if !h.rsfCustomerAuthorised(r, rsf.CustomerID.Int64, false) {
		app.JSONAbort(w, r, http.StatusForbidden, "This action is unauthorized.")
		return nil
	}
	return rsf
}

// UIRsFilterToggle is POST /api/v4/ui/rs-filters/{cust}/{id}/toggle/{enable}.
func (h *Handler) UIRsFilterToggle(w http.ResponseWriter, r *http.Request) {
	rsf := h.rsfLoad(w, r)
	if rsf == nil {
		return
	}
	enable := app.Atoi64(urlParam(r, "enable")) == 1
	before := h.rowAttrs(r.Context(), "route_server_filters", rsf.ID)
	_, _ = h.App.DB.ExecContext(r.Context(), "UPDATE route_server_filters SET enabled = ?, updated_at = NOW() WHERE id = ?", enable, rsf.ID)
	h.auditUpdate(r, "route_server_filters", "RouteServerFilter", rsf.ID, before)
	status := "disabled"
	if enable {
		status = "enabled"
	}
	h.App.Log.Info(fmt.Sprintf("%s %s a route server filter with ID %d", userLabel(r), status, rsf.ID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Route server filter " + status + "."}, false)
}

// UIRsFilterOrder is POST /api/v4/ui/rs-filters/{cust}/{id}/order/{up|down}.
func (h *Handler) UIRsFilterOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rsf := h.rsfLoad(w, r)
	if rsf == nil {
		return
	}
	up := urlParam(r, "dir") == "up"
	dirText := "down"
	if up {
		dirText = "up"
	}
	list := h.rsfList(r, "route_server_filters", rsf.CustomerID.Int64)
	idx := -1
	for i := range list {
		if list[i].ID == rsf.ID {
			idx = i
		}
	}
	newIdx := idx + 1
	if up {
		newIdx = idx - 1
	}
	if idx < 0 || newIdx < 0 || newIdx >= len(list) {
		app.JSON(w, http.StatusOK, map[string]any{"success": false, "message": "Not possible to move that route server filter " + dirText}, false)
		return
	}
	other := list[newIdx]
	_, _ = h.App.DB.ExecContext(ctx, "UPDATE route_server_filters SET order_by = 0 WHERE id = ?", other.ID)
	_, _ = h.App.DB.ExecContext(ctx, "UPDATE route_server_filters SET order_by = ? WHERE id = ?", other.OrderBy, rsf.ID)
	_, _ = h.App.DB.ExecContext(ctx, "UPDATE route_server_filters SET order_by = ? WHERE id = ?", rsf.OrderBy, other.ID)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Route server filter moved " + dirText}, false)
}

// UIRsFilterDelete is POST /api/v4/ui/rs-filters/{cust}/{id}/delete.
func (h *Handler) UIRsFilterDelete(w http.ResponseWriter, r *http.Request) {
	rsf := h.rsfLoad(w, r)
	if rsf == nil {
		return
	}
	before := h.rowAttrs(r.Context(), "route_server_filters", rsf.ID)
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM route_server_filters WHERE id = ?", rsf.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "RouteServerFilter", rsf.ID, before)
	h.App.Log.Info(userLabel(r) + " deleted the route server filter with the ID:" + fmt.Sprint(rsf.ID))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Route server filter deleted."}, false)
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
