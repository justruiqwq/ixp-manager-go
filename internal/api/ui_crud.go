package api

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Create / edit forms for infrastructure objects (upstream RouterController,
// SwitcherController, VlanController, LocationController, CabinetController,
// VendorController, InfrastructureController, IrrdbConfigController).
// ---------------------------------------------------------------------------

// validation errors helper: collects Laravel-style messages.
type formErrors map[string][]string

func (e formErrors) add(field, msg string) { e[field] = append(e[field], msg) }
func (e formErrors) ok() bool              { return len(e) == 0 }

func formValue(in map[string]any, key string) string {
	switch v := in[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		// JSON numbers arrive as float64; render integral values without exponent.
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "1"
		}
		return "0"
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func formBool(in map[string]any, key string) bool {
	v := formValue(in, key)
	return v == "1" || strings.EqualFold(v, "true")
}

func parseForm(r *http.Request) (map[string]any, error) {
	var in map[string]any
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if in == nil {
		in = map[string]any{}
	}
	return in, nil
}

var reAlphaDash = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var reMAC = regexp.MustCompile(`^[a-fA-F0-9:.\-]{12,17}$`)

func isIP(v string, want4, want6 bool) bool {
	ip := net.ParseIP(v)
	if ip == nil {
		return false
	}
	if ip.To4() != nil {
		return want4
	}
	return want6
}

// existsRow reports whether a row with the given id exists in a table.
func (h *Handler) existsRow(r *http.Request, table string, id int64) bool {
	if id == 0 {
		return false
	}
	var n int
	_ = h.App.DB.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM `"+table+"` WHERE id = ?", id)
	return n > 0
}

func (h *Handler) isUnique(r *http.Request, table, column, value string, excludeID int64) bool {
	var n int
	q := "SELECT COUNT(*) FROM `" + table + "` WHERE `" + column + "` = ?"
	args := []any{value}
	if excludeID != 0 {
		q += " AND id != ?"
		args = append(args, excludeID)
	}
	_ = h.App.DB.GetContext(r.Context(), &n, q, args...)
	return n == 0
}

func (h *Handler) respondErrors(w http.ResponseWriter, e formErrors) {
	app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "The given data was invalid.", "errors": e}, false)
}

// ---------------------------------------------------------------------------
// Routers
// ---------------------------------------------------------------------------

// UIRouterForm is GET /api/v4/ui/routers/form — option lists for the router form.
func (h *Handler) UIRouterForm(w http.ResponseWriter, r *http.Request) {
	vlans, _ := h.App.Store.Interfaces.VlansAll(r.Context())
	routers, _ := h.App.Store.Routing.RoutersAll(r.Context())
	type opt struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	vo := make([]opt, 0, len(vlans))
	for _, v := range vlans {
		vo = append(vo, opt{v.ID, fmt.Sprintf("VLAN %d · %s", v.Number.Or(0), v.Name.String)})
	}
	ro := make([]opt, 0, len(routers))
	for _, rt := range routers {
		ro = append(ro, opt{rt.ID, rt.Handle})
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"vlans": vo, "routers": ro,
		"protocols": models.RouterProtocols, "types": models.RouterTypes, "softwares": models.RouterSoftwares,
		"api_types": models.RouterAPITypes, "privileges": models.PrivilegesText,
		"templates": []string{"api/v4/router/server/bird/standard", "api/v4/router/server/bird2/standard", "api/v4/router/server/bird2-2025/standard", "api/v4/router/collector/bird/standard", "api/v4/router/collector/bird2/standard", "api/v4/router/collector/bird2-2025/standard", "api/v4/router/as112/bird/standard", "api/v4/router/as112/bird2/standard"},
	}, false)
}

// UIRouterStore is POST /api/v4/ui/routers (create) and POST /api/v4/ui/routers/{id} (update).
func (h *Handler) UIRouterStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	var rt *models.Router
	if id != 0 {
		rt, err = h.App.Store.Routing.RouterByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	} else {
		rt = &models.Router{}
	}
	e := formErrors{}
	// handle: strip everything but a-z0-9-, lowercase, unique.
	handle := reNonHandle.ReplaceAllString(strings.ToLower(formValue(in, "handle")), "")
	if handle == "" {
		e.add("handle", "The handle field is required.")
	} else if len(handle) > 255 {
		e.add("handle", "The handle may not be greater than 255 characters.")
	} else if !h.isUnique(r, "routers", "handle", handle, id) {
		e.add("handle", "The handle has already been taken.")
	}
	pairID := app.Atoi64(formValue(in, "pair_id"))
	if pairID != 0 && (pairID == id || !h.existsRow(r, "routers", pairID)) {
		e.add("pair_id", "The selected pair id is invalid.")
	}
	vlanID := app.Atoi64(formValue(in, "vlan_id"))
	if !h.existsRow(r, "vlan", vlanID) {
		e.add("vlan_id", "The selected vlan id is invalid.")
	}
	protocol := app.Atoi64(formValue(in, "protocol"))
	if _, ok := models.RouterProtocols[strconv.FormatInt(protocol, 10)]; !ok {
		e.add("protocol", "The selected protocol is invalid.")
	}
	typ := app.Atoi64(formValue(in, "type"))
	if _, ok := models.RouterTypes[int(typ)]; !ok {
		e.add("type", "The selected type is invalid.")
	}
	name, shortname := formValue(in, "name"), formValue(in, "shortname")
	if name == "" {
		e.add("name", "The name field is required.")
	}
	if shortname == "" {
		e.add("shortname", "The shortname field is required.")
	} else if len(shortname) > 30 {
		e.add("shortname", "The shortname may not be greater than 30 characters.")
	}
	routerID := formValue(in, "router_id")
	if !isIP(routerID, true, false) {
		e.add("router_id", "The router id must be a valid IPv4 address.")
	}
	peeringIP := formValue(in, "peering_ip")
	if !isIP(peeringIP, protocol == 4, protocol == 6) {
		e.add("peering_ip", "The peering ip must be a valid IP address.")
	}
	asn := app.Atoi64(formValue(in, "asn"))
	if asn == 0 {
		e.add("asn", "The asn field is required.")
	}
	software := app.Atoi64(formValue(in, "software"))
	if _, ok := models.RouterSoftwares[int(software)]; !ok {
		e.add("software", "The selected software is invalid.")
	}
	for k, v := range map[string]string{"software_version": formValue(in, "software_version"), "operating_system": formValue(in, "operating_system"), "operating_system_version": formValue(in, "operating_system_version")} {
		if len(v) > 255 {
			e.add(k, "The "+strings.ReplaceAll(k, "_", " ")+" may not be greater than 255 characters.")
		}
	}
	mgmtHost := formValue(in, "mgmt_host")
	if mgmtHost == "" {
		e.add("mgmt_host", "The mgmt host field is required.")
	}
	apiType := app.Atoi64(formValue(in, "api_type"))
	if _, ok := models.RouterAPITypes[int(apiType)]; !ok {
		e.add("api_type", "The selected api type is invalid.")
	}
	api := formValue(in, "api")
	if apiType != models.RouterAPITypeNone {
		if api == "" {
			e.add("api", "The api field is required.")
		} else if !urlRe.MatchString(api) || strings.HasSuffix(api, "/") {
			e.add("api", "The api format is invalid.")
		}
	}
	lgAccess := app.Atoi64(formValue(in, "lg_access"))
	if api != "" {
		if _, ok := models.PrivilegesText[int(lgAccess)]; !ok {
			e.add("lg_access", "The selected lg access is invalid.")
		}
	}
	template := formValue(in, "template")
	validTmpl := false
	for _, tp := range []string{"api/v4/router/server/bird/standard", "api/v4/router/server/bird2/standard", "api/v4/router/server/bird2-2025/standard", "api/v4/router/collector/bird/standard", "api/v4/router/collector/bird2/standard", "api/v4/router/collector/bird2-2025/standard", "api/v4/router/as112/bird/standard", "api/v4/router/as112/bird2/standard"} {
		if template == tp {
			validTmpl = true
		}
	}
	if !validTmpl {
		e.add("template", "The template you entered cannot be found. Please check the help message for more information.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	rt.PairID = db.Int64OrNull(pairID)
	rt.VlanID, rt.Handle, rt.Protocol, rt.Type = vlanID, handle, protocol, typ
	rt.Name, rt.Shortname, rt.RouterID, rt.PeeringIP = name, shortname, routerID, peeringIP
	rt.ASN = db.Int64From(asn)
	rt.Software = db.NullStringFrom(fmt.Sprint(software))
	rt.SoftwareVersion = db.StringOrNull(formValue(in, "software_version"))
	rt.OperatingSystem = db.StringOrNull(formValue(in, "operating_system"))
	rt.OperatingSystemVersion = db.StringOrNull(formValue(in, "operating_system_version"))
	rt.MgmtHost = mgmtHost
	rt.APIType = apiType
	rt.API = db.StringOrNull(api)
	rt.LGAccess = db.Int64OrNull(lgAccess)
	rt.Quarantine = formBool(in, "quarantine")
	rt.BgpLC = formBool(in, "bgp_lc")
	rt.RPKI = formBool(in, "rpki")
	rt.SkipMD5 = formBool(in, "skip_md5")
	rt.RFC1997Passthru = formBool(in, "rfc1997_passthru")
	rt.Template = template
	msg := "Router updated."
	before := map[string]any(nil)
	if id != 0 {
		before = h.rowAttrs(r.Context(), "router", id)
	}
	if id == 0 {
		msg = "Router created."
		if err := h.App.Store.Routing.CreateRouter(r.Context(), rt); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "router", "Router", rt.ID)
	} else if err := h.App.Store.Routing.UpdateRouter(r.Context(), rt); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else {
		h.auditUpdate(r, "router", "Router", rt.ID, before)
	}
	warn := ""
	if rt.Type == models.RouterTypeRouteServer && rt.ASN.Int64 > 65535 {
		warn = "You are strongly advised to use / request a dedicated 16-bit ASN from your RIR for route server use."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "warning": warn, "id": rt.ID}, false)
}

var reNonHandle = regexp.MustCompile(`[^a-z0-9\-]`)

// UIRouterDelete is POST /api/v4/ui/routers/{id}/delete.
func (h *Handler) UIRouterDelete(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if _, err := h.App.Store.Routing.RouterByID(r.Context(), id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	// Route server filters reference the router; remove them first (upstream cascades).
	before := h.rowAttrs(r.Context(), "router", id)
	_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM route_server_filters WHERE peer_id = ?", id)
	if err := h.App.Store.Routing.DeleteRouter(r.Context(), id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "Router", id, before)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Router deleted."}, false)
}

// ---------------------------------------------------------------------------
// Switches
// ---------------------------------------------------------------------------

// UISwitchForm is GET /api/v4/ui/switches/form.
func (h *Handler) UISwitchForm(w http.ResponseWriter, r *http.Request) {
	type opt struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	vendors := []opt{}
	vendorRows, _ := h.App.Store.Infra.Vendors(r.Context())
	for _, v := range vendorRows {
		vendors = append(vendors, opt{v.ID, v.Name.String})
	}
	cabinets := []opt{}
	cabinetRows, _ := h.App.Store.Infra.Cabinets(r.Context())
	for _, c := range cabinetRows {
		name := c.Name.String
		if c.Location != nil {
			name += " — " + c.Location.Name.String
		}
		cabinets = append(cabinets, opt{c.ID, name})
	}
	infras := []opt{}
	infraRows, _ := h.App.Store.Infra.Infrastructures(r.Context())
	for _, i := range infraRows {
		infras = append(infras, opt{i.ID, i.Name.String})
	}
	app.JSON(w, http.StatusOK, map[string]any{"vendors": vendors, "cabinets": cabinets, "infrastructures": infras}, false)
}

// UISwitchStore is POST /api/v4/ui/switches (create) and POST /api/v4/ui/switches/{id} (update).
func (h *Handler) UISwitchStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	var s *models.Switcher
	if id != 0 {
		s, err = h.App.Store.Switches.SwitchByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	} else {
		s = &models.Switcher{Active: db.NullBool{Bool: true, Valid: true}, Poll: true, MauSupported: db.NullBool{Bool: false, Valid: true}}
	}
	e := formErrors{}
	name, hostname := formValue(in, "name"), formValue(in, "hostname")
	if name == "" {
		e.add("name", "The name field is required.")
	} else if !h.isUnique(r, "switch", "name", name, id) {
		e.add("name", "The name has already been taken.")
	}
	if hostname == "" {
		e.add("hostname", "The hostname field is required.")
	} else if !h.isUnique(r, "switch", "hostname", hostname, id) {
		e.add("hostname", "The hostname has already been taken.")
	}
	cabinetID := app.Atoi64(formValue(in, "cabinetid"))
	if !h.existsRow(r, "cabinet", cabinetID) {
		e.add("cabinetid", "The selected cabinetid is invalid.")
	}
	infra := app.Atoi64(formValue(in, "infrastructure"))
	if !h.existsRow(r, "infrastructure", infra) {
		e.add("infrastructure", "The selected infrastructure is invalid.")
	}
	vendorID := app.Atoi64(formValue(in, "vendorid"))
	if !h.existsRow(r, "vendor", vendorID) {
		e.add("vendorid", "The selected vendorid is invalid.")
	}
	ipv4, ipv6 := formValue(in, "ipv4addr"), formValue(in, "ipv6addr")
	if ipv4 != "" && !isIP(ipv4, true, false) {
		e.add("ipv4addr", "The ipv4addr must be a valid IPv4 address.")
	}
	if ipv6 != "" && !isIP(ipv6, false, true) {
		e.add("ipv6addr", "The ipv6addr must be a valid IPv6 address.")
	}
	for k, max := range map[string]int{"snmppasswd": 255, "model": 255, "loopback_ip": 39, "loopback_name": 255, "os": 255, "osVersion": 255, "serialNumber": 255} {
		if v := formValue(in, k); len(v) > max {
			e.add(k, "The "+k+" may not be greater than "+fmt.Sprint(max)+" characters.")
		}
	}
	if v := formValue(in, "loopback_ip"); v != "" && !h.isUnique(r, "switch", "loopback_ip", v, id) {
		e.add("loopback_ip", "The loopback ip has already been taken.")
	}
	asn := app.Atoi64(formValue(in, "asn"))
	if asn != 0 && asn < 1 {
		e.add("asn", "The asn must be at least 1.")
	}
	mac := formValue(in, "mgmt_mac_address")
	if mac != "" && !reMAC.MatchString(mac) {
		e.add("mgmt_mac_address", "The mgmt mac address format is invalid.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	s.Name, s.Hostname = db.NullStringFrom(name), db.NullStringFrom(hostname)
	s.CabinetID, s.VendorID, s.Infrastructure = db.Int64From(cabinetID), db.Int64From(vendorID), db.Int64From(infra)
	s.SNMPPasswd = db.StringOrNull(formValue(in, "snmppasswd"))
	s.IPv4Addr, s.IPv6Addr = db.StringOrNull(ipv4), db.StringOrNull(ipv6)
	s.Model = db.StringOrNull(formValue(in, "model"))
	s.ASN = db.Int64OrNull(asn)
	s.LoopbackIP = db.StringOrNull(formValue(in, "loopback_ip"))
	s.LoopbackName = db.StringOrNull(formValue(in, "loopback_name"))
	s.MgmtMACAddress = db.StringOrNull(mac)
	s.OS, s.OSVersion, s.SerialNumber = db.StringOrNull(formValue(in, "os")), db.StringOrNull(formValue(in, "osVersion")), db.StringOrNull(formValue(in, "serialNumber"))
	s.Notes = db.NullStringFrom(formValue(in, "notes"))
	s.Active = db.NullBool{Bool: formBool(in, "active"), Valid: true}
	s.Poll = formBool(in, "poll")
	msg := "Switch updated."
	before := map[string]any(nil)
	if id != 0 {
		before = h.rowAttrs(r.Context(), "switch", id)
	}
	if id == 0 {
		msg = "Switch created."
		if err := h.App.Store.Infra.CreateSwitch(r.Context(), s); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "switch", "Switcher", s.ID)
	} else if err := h.App.Store.Switches.UpdateSwitch(r.Context(), s); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else {
		h.auditUpdate(r, "switch", "Switcher", s.ID, before)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": s.ID}, false)
}

// UISwitchDelete is POST /api/v4/ui/switches/{id}/delete.
func (h *Handler) UISwitchDelete(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if _, err := h.App.Store.Switches.SwitchByID(r.Context(), id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	before := h.rowAttrs(r.Context(), "switch", id)
	var used int
	_ = h.App.DB.GetContext(r.Context(), &used, "SELECT COUNT(*) FROM switchport sp WHERE sp.switchid = ? AND sp.id IN (SELECT switchportid FROM physicalinterface)", id)
	if used > 0 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This switch has ports that are in use by physical interfaces. Remove them first."}, false)
		return
	}
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM switchport WHERE switchid = ?", id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM switch WHERE id = ?", id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "Switcher", id, before)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Switch deleted."}, false)
}

// ---------------------------------------------------------------------------
// Simple entities: vlans, locations, cabinets, vendors, infrastructures, irrdb-configs
// ---------------------------------------------------------------------------

type entityField struct {
	col       string
	kind      string // string | int | bool | text
	required  bool
	max       int
	alphaDash bool
	check     func(h *Handler, r *http.Request, v string, id int64, in map[string]any) string // returns an error message or ""
}

type entitySpec struct {
	table    string
	label    string
	fields   []entityField
	defaults map[string]any
	// rowCheck is an extra whole-row validation (e.g. VLAN duplicate check).
	rowCheck func(h *Handler, r *http.Request, in map[string]any, id int64) string
	// rowCheckField is the field the rowCheck message is attached to (default "number").
	rowCheckField string
	// preDelete runs before the DELETE; a non-empty return value aborts with that message.
	preDelete func(h *Handler, r *http.Request, id int64) string
}

var entitySpecs = map[string]entitySpec{
	"vlans": {"vlan", "VLAN", []entityField{
		{"name", "string", true, 255, false, nil},
		{"number", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			n := app.Atoi64(v)
			if n < 1 || n > 4096 {
				return "The number must be between 1 and 4096."
			}
			return ""
		}},
		{"config_name", "string", true, 32, true, nil},
		{"infrastructureid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "infrastructure", app.Atoi64(v)) {
				return "The selected infrastructureid is invalid."
			}
			return ""
		}},
		{"notes", "text", false, 0, false, nil},
		{"private", "bool", false, 0, false, nil},
		{"peering_matrix", "bool", false, 0, false, nil},
		{"peering_manager", "bool", false, 0, false, nil},
		{"export_to_ixf", "bool", false, 0, false, nil},
	}, map[string]any{"export_to_ixf": 1}, func(h *Handler, r *http.Request, in map[string]any, id int64) string {
		// checkVlanDuplicate(): same number and name in the infrastructure.
		var n int
		_ = h.App.DB.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM vlan WHERE number = ? AND name = ? AND infrastructureid = ? AND id != ?", app.Atoi64(formValue(in, "number")), formValue(in, "name"), app.Atoi64(formValue(in, "infrastructureid")), id)
		if n > 0 {
			return "VLAN with this name / number already exists in this infrastructure."
		}
		return ""
	}, "", nil},
	"locations": {"location", "Facility", []entityField{
		{"name", "string", true, 255, false, nil},
		{"shortname", "string", true, 255, false, func(h *Handler, r *http.Request, v string, id int64, _ map[string]any) string {
			if !h.isUnique(r, "location", "shortname", v, id) {
				return "The shortname has already been taken."
			}
			return ""
		}},
		{"tag", "string", true, 255, false, nil},
		{"address", "string", false, 255, false, nil},
		{"city", "string", true, 50, false, nil},
		{"country", "string", true, 2, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if !support.IsCountryCode(strings.ToUpper(v)) {
				return "The country is invalid."
			}
			return ""
		}},
		{"nocphone", "string", false, 25, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return phoneMsg(v) }},
		{"nocfax", "string", false, 25, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return phoneMsg(v) }},
		{"nocemail", "string", false, 255, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return emailMsg(v) }},
		{"officephone", "string", false, 25, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return phoneMsg(v) }},
		{"officefax", "string", false, 25, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return phoneMsg(v) }},
		{"officeemail", "string", false, 255, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string { return emailMsg(v) }},
		{"pdb_facility_id", "int", false, 0, false, nil},
		{"notes", "text", false, 0, false, nil},
	}, nil, nil, "", nil},
	"cabinets": {"cabinet", "Rack", []entityField{
		{"name", "string", true, 255, false, nil},
		{"locationid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "location", app.Atoi64(v)) {
				return "The selected locationid is invalid."
			}
			return ""
		}},
		{"colocation", "string", true, 255, false, nil},
		{"height", "int", false, 0, false, nil},
		{"type", "string", false, 255, false, nil},
		{"notes", "text", false, 0, false, nil},
		{"u_counts_from", "int", true, 0, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if app.Atoi64(v) != models.UCountsFromTop && app.Atoi64(v) != models.UCountsFromBottom {
				return "The selected u counts from is invalid."
			}
			return ""
		}},
	}, map[string]any{"u_counts_from": models.UCountsFromTop}, nil, "", nil},
	"vendors": {"vendor", "Vendor", []entityField{
		{"name", "string", true, 255, false, nil},
		{"shortname", "string", true, 255, false, nil},
		{"nagios_name", "string", false, 255, false, nil},
		{"bundle_name", "string", false, 255, false, nil},
	}, nil, nil, "", nil},
	"infrastructures": {"infrastructure", "Infrastructure", []entityField{
		{"name", "string", true, 255, false, func(h *Handler, r *http.Request, v string, id int64, _ map[string]any) string {
			if !h.isUnique(r, "infrastructure", "name", v, id) {
				return "The name has already been taken."
			}
			return ""
		}},
		{"shortname", "string", true, 255, false, nil},
		{"country", "string", true, 2, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if !support.IsCountryCode(strings.ToUpper(v)) {
				return "The country is invalid."
			}
			return ""
		}},
		{"isPrimary", "bool", false, 0, false, nil},
		{"peeringdb_ix_id", "int", false, 0, false, nil},
		{"ixf_ix_id", "int", false, 0, false, nil},
		{"exclude_from_ixf_export", "bool", false, 0, false, nil},
		{"notes", "text", false, 0, false, nil},
	}, nil, nil, "", nil},
	"contact-groups": {"contact_group", "Contact group", []entityField{
		{"name", "string", true, 20, false, func(h *Handler, r *http.Request, v string, id int64, _ map[string]any) string {
			if !h.isUnique(r, "contact_group", "name", v, id) {
				return "The name has already been taken."
			}
			return ""
		}},
		{"description", "string", true, 255, false, nil},
		{"type", "string", true, 20, false, func(h *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if _, ok := h.App.Config.ContactGroup.Types[v]; !ok {
				return "The selected type is invalid."
			}
			return ""
		}},
		{"limited_to", "int", true, 0, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if app.Atoi64(v) < 0 {
				return "The limited to must be at least 0."
			}
			return ""
		}},
		{"active", "bool", false, 0, false, nil},
	}, map[string]any{"active": 1, "limited_to": 0, "type": "ROLE"}, nil, "", nil},
	"customer-tags": {"cust_tag", "Customer tag", []entityField{
		{"tag", "string", true, 255, false, func(h *Handler, r *http.Request, v string, id int64, _ map[string]any) string {
			if !h.isUnique(r, "cust_tag", "tag", v, id) {
				return "The tag has already been taken."
			}
			return ""
		}},
		{"display_as", "string", true, 255, false, nil},
		{"description", "text", false, 0, false, nil},
		{"internal_only", "bool", false, 0, false, nil},
	}, nil, nil, "", nil},
	"network-info": {"networkinfo", "Network info", []entityField{
		{"vlanid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "vlan", app.Atoi64(v)) {
				return "The selected vlanid is invalid."
			}
			return ""
		}},
		{"protocol", "int", true, 0, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if app.Atoi64(v) != 4 && app.Atoi64(v) != 6 {
				return "The selected protocol is invalid."
			}
			return ""
		}},
		{"network", "string", true, 255, false, func(_ *Handler, _ *http.Request, v string, _ int64, in map[string]any) string {
			if !isIP(v, formValue(in, "protocol") == "4", formValue(in, "protocol") == "6") {
				return "The network must be a valid IP address for the protocol."
			}
			return ""
		}},
		{"masklen", "int", true, 0, false, func(_ *Handler, _ *http.Request, v string, _ int64, in map[string]any) string {
			n := app.Atoi64(v)
			if formValue(in, "protocol") == "4" && (n < 16 || n > 29) {
				return "The masklen must be between 16 and 29."
			}
			if formValue(in, "protocol") == "6" && (n < 32 || n > 64) {
				return "The masklen must be between 32 and 64."
			}
			return ""
		}},
		{"rs1address", "string", false, 40, false, nil},
		{"rs2address", "string", false, 40, false, nil},
		{"dnsfile", "string", false, 255, false, nil},
	}, nil, nil, "", nil},
	"irrdb-configs": {"irrdbconfig", "IRRDB source", []entityField{
		{"host", "string", true, 255, false, nil},
		{"source", "string", true, 255, false, nil},
		{"notes", "text", false, 0, false, nil},
	}, nil, nil, "", nil},
	// Console servers (upstream ConsoleServerController::checkForm()).
	"console-servers": {"console_server", "Console server", []entityField{
		{"name", "string", true, 255, false, func(h *Handler, r *http.Request, v string, id int64, _ map[string]any) string {
			if !h.isUnique(r, "console_server", "name", v, id) {
				return "The name has already been taken."
			}
			return ""
		}},
		{"vendor_id", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "vendor", app.Atoi64(v)) {
				return "The selected vendor id is invalid."
			}
			return ""
		}},
		{"cabinet_id", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "cabinet", app.Atoi64(v)) {
				return "The selected cabinet id is invalid."
			}
			return ""
		}},
		{"model", "string", false, 255, false, nil},
		{"serialNumber", "string", false, 255, false, nil},
		{"notes", "text", false, 0, false, nil},
		{"hostname", "string", true, 255, false, func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
			if !isHostname(v) {
				return "The hostname must be a valid host name."
			}
			return ""
		}},
		{"active", "bool", false, 0, false, nil},
	}, map[string]any{"active": 1}, nil, "", func(h *Handler, r *http.Request, id int64) string {
		// upstream preDelete(): drop the server's connections first.
		_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM consoleserverconnection WHERE console_server_id = ?", id)
		return ""
	}},
	// Console server connections (upstream ConsoleServerConnectionController).
	"console-server-connections": {"consoleserverconnection", "Console server connection", []entityField{
		{"description", "string", true, 255, false, nil},
		{"custid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "cust", app.Atoi64(v)) {
				return "The selected custid is invalid."
			}
			return ""
		}},
		{"console_server_id", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "console_server", app.Atoi64(v)) {
				return "The selected console server id is invalid."
			}
			return ""
		}},
		{"port", "string", true, 255, false, nil},
		{"speed", "int", false, 0, false, nil},
		{"parity", "int", false, 0, false, constCheck(map[string]int{"1": 1, "2": 2, "3": 3}, "The selected parity is invalid.")},
		{"stopbits", "int", false, 0, false, constCheck(map[string]int{"1": 1, "2": 2}, "The selected stopbits is invalid.")},
		{"flowcontrol", "int", false, 0, false, constCheck(map[string]int{"1": 1, "2": 2, "3": 3}, "The selected flowcontrol is invalid.")},
		{"notes", "text", false, 0, false, nil},
		{"autobaud", "bool", false, 0, false, nil},
	}, nil, func(h *Handler, r *http.Request, in map[string]any, id int64) string {
		var n int
		_ = h.App.DB.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM consoleserverconnection WHERE console_server_id = ? AND port = ? AND id != ?", app.Atoi64(formValue(in, "console_server_id")), formValue(in, "port"), id)
		if n > 0 {
			return "This port is already used by this console server."
		}
		return ""
	}, "port", nil},
	// Colocated customer equipment (upstream CustKitController::checkForm()).
	"cust-kit": {"custkit", "Colocated equipment", []entityField{
		{"name", "string", true, 255, false, nil},
		{"custid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "cust", app.Atoi64(v)) {
				return "The selected custid is invalid."
			}
			return ""
		}},
		{"cabinetid", "int", true, 0, false, func(h *Handler, r *http.Request, v string, _ int64, _ map[string]any) string {
			if !h.existsRow(r, "cabinet", app.Atoi64(v)) {
				return "The selected cabinetid is invalid."
			}
			return ""
		}},
		{"descr", "string", false, 255, false, nil},
	}, nil, nil, "", nil},
}

// constCheck builds a field check accepting only the given integer values.
func constCheck(allowed map[string]int, msg string) func(*Handler, *http.Request, string, int64, map[string]any) string {
	return func(_ *Handler, _ *http.Request, v string, _ int64, _ map[string]any) string {
		if _, ok := allowed[v]; !ok {
			return msg
		}
		return ""
	}
}

// isHostname mirrors IXP\Rules\IdnValidate (FILTER_VALIDATE_DOMAIN on the IDN-ASCII form).
func isHostname(v string) bool {
	v = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), ".")
	if v == "" || len(v) > 253 {
		return false
	}
	for _, label := range strings.Split(v, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func phoneMsg(v string) string {
	if v != "" && !isPhone(v) {
		return "The phone format is invalid. Allowed characters besides digits are: +, -, (, ), ."
	}
	return ""
}

func emailMsg(v string) string {
	if v != "" && !emailRe.MatchString(v) {
		return "The email must be a valid email address."
	}
	return ""
}

// UIEntityStore is POST /api/v4/ui/{entity} (create) and POST /api/v4/ui/{entity}/{id} (update)
// for the simple infrastructure entities.
func (h *Handler) UIEntityStore(w http.ResponseWriter, r *http.Request) {
	key := strings.ToLower(urlParam(r, "entity"))
	spec, ok := entitySpecs[key]
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	e := formErrors{}
	cols, args := []string{}, []any{}
	for _, f := range spec.fields {
		v := formValue(in, f.col)
		if f.kind == "bool" {
			cols = append(cols, "`"+f.col+"`")
			if !hasKey(in, f.col) {
				if dv, ok := spec.defaults[f.col]; ok && id == 0 {
					args = append(args, dv) // omitted by the caller: column default
					continue
				}
			}
			args = append(args, formBool(in, f.col))
			continue
		}
		if v == "" {
			if f.required {
				e.add(f.col, "The "+strings.ReplaceAll(f.col, "_", " ")+" field is required.")
			}
			cols = append(cols, "`"+f.col+"`")
			if dv, ok := spec.defaults[f.col]; ok && id == 0 {
				args = append(args, dv) // column default when the form omits it
			} else {
				args = append(args, nil)
			}
			continue
		}
		if f.max > 0 && len(v) > f.max {
			e.add(f.col, "The "+strings.ReplaceAll(f.col, "_", " ")+" may not be greater than "+fmt.Sprint(f.max)+" characters.")
		}
		if f.alphaDash && !reAlphaDash.MatchString(v) {
			e.add(f.col, "The "+strings.ReplaceAll(f.col, "_", " ")+" may only contain letters, numbers, dashes and underscores.")
		}
		if f.kind == "int" {
			if !app.IsInt(v) {
				e.add(f.col, "The "+strings.ReplaceAll(f.col, "_", " ")+" must be an integer.")
			} else {
				cols = append(cols, "`"+f.col+"`")
				args = append(args, app.Atoi64(v))
				if f.check != nil {
					if m := f.check(h, r, v, id, in); m != "" {
						e.add(f.col, m)
					}
				}
				continue
			}
		}
		if f.check != nil {
			if m := f.check(h, r, v, id, in); m != "" {
				e.add(f.col, m)
			}
		}
		cols = append(cols, "`"+f.col+"`")
		args = append(args, v)
	}
	if spec.rowCheck != nil {
		if m := spec.rowCheck(h, r, in, id); m != "" {
			field := spec.rowCheckField
			if field == "" {
				field = "number"
			}
			e.add(field, m)
		}
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	if id != 0 {
		// Keep unspecified columns untouched: only update provided keys.
		sets, uargs := []string{}, []any{}
		for i, c := range cols {
			name := strings.Trim(c, "`")
			if in[name] == nil && !hasKey(in, name) {
				continue
			}
			sets = append(sets, c+" = ?")
			uargs = append(uargs, args[i])
		}
		if len(sets) == 0 {
			app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": spec.label + " updated."}, false)
			return
		}
		uargs = append(uargs, db.Now(), id)
		before := h.rowAttrs(r.Context(), spec.table, id)
		if _, err := h.App.DB.ExecContext(r.Context(), "UPDATE `"+spec.table+"` SET "+strings.Join(sets, ", ")+", updated_at = ? WHERE id = ?", uargs...); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if m := entityModels[key]; m != "" {
			h.auditUpdate(r, spec.table, m, id, before)
		}
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": spec.label + " updated.", "id": id}, false)
		return
	}
	cols = append(cols, "`created_at`", "`updated_at`")
	now := db.Now()
	args = append(args, now, now)
	ph := strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")
	res, err := h.App.DB.ExecContext(r.Context(), "INSERT INTO `"+spec.table+"` ("+strings.Join(cols, ", ")+") VALUES ("+ph+")", args...)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	newID, _ := res.LastInsertId()
	if m := entityModels[key]; m != "" {
		h.auditCreate(r, spec.table, m, newID)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": spec.label + " created.", "id": newID}, false)
}

// entityModels maps generic entity keys to the upstream Observable model names
// (empty = not logged upstream).
var entityModels = map[string]string{
	"vlans":                      "Vlan",
	"locations":                  "Location",
	"cabinets":                   "Cabinet",
	"vendors":                    "Vendor",
	"infrastructures":            "Infrastructure",
	"irrdb-configs":              "IrrdbConfig",
	"network-info":               "NetworkInfo",
	"console-servers":            "ConsoleServer",
	"console-server-connections": "ConsoleServerConnection",
	"cust-kit":                   "CustomerEquipment",
}

func hasKey(in map[string]any, k string) bool {
	_, ok := in[k]
	return ok
}

// UIEntityDelete is POST /api/v4/ui/{entity}/{id}/delete.
func (h *Handler) UIEntityDelete(w http.ResponseWriter, r *http.Request) {
	key := strings.ToLower(urlParam(r, "entity"))
	spec, ok := entitySpecs[key]
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	id := paramInt(r, "id")
	if !h.existsRow(r, spec.table, id) {
		app.JSONNotFound(w, r)
		return
	}
	before := h.rowAttrs(r.Context(), spec.table, id)
	if spec.preDelete != nil {
		if m := spec.preDelete(h, r, id); m != "" {
			app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": m}, false)
			return
		}
	}
	// Referential integrity guards mirroring upstream "in use" checks.
	inUse := map[string]string{
		"vlan":           "SELECT COUNT(*) FROM vlaninterface WHERE vlanid = ?",
		"location":       "SELECT COUNT(*) FROM cabinet WHERE locationid = ?",
		"infrastructure": "SELECT (SELECT COUNT(*) FROM vlan WHERE infrastructureid = ?) + (SELECT COUNT(*) FROM switch WHERE infrastructure = ?) + (SELECT COUNT(*) FROM cust WHERE infrastructure = ?)",
		"irrdbconfig":    "SELECT COUNT(*) FROM cust WHERE irrdb = ?",
		"contact_group":  "SELECT COUNT(*) FROM contact_to_group WHERE contact_group_id = ?",
		"cabinet":        "(SELECT COUNT(*) FROM switch WHERE cabinetid = ?) + (SELECT COUNT(*) FROM console_server WHERE cabinet_id = ?) + (SELECT COUNT(*) FROM custkit WHERE cabinetid = ?)",
		"vendor":         "(SELECT COUNT(*) FROM switch WHERE vendorid = ?) + (SELECT COUNT(*) FROM console_server WHERE vendor_id = ?)",
	}
	if q, ok := inUse[spec.table]; ok {
		var n int
		placeholders := strings.Count(q, "?")
		args := make([]any, placeholders)
		for i := range args {
			args[i] = id
		}
		_ = h.App.DB.GetContext(r.Context(), &n, q, args...)
		if n > 0 {
			app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": spec.label + " is in use and cannot be deleted."}, false)
			return
		}
	}
	var derr error
	if spec.table == "irrdbconfig" {
		derr = h.App.Store.Irrdb.DeleteIrrdbConfig(r.Context(), id)
	} else if spec.table == "contact_group" {
		derr = h.App.Store.Contacts.DeleteContactGroup(r.Context(), id)
	} else {
		_, derr = h.App.DB.ExecContext(r.Context(), "DELETE FROM `"+spec.table+"` WHERE id = ?", id)
	}
	if derr != nil {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": spec.label + " is in use and cannot be deleted."}, false)
		return
	}
	if m := entityModels[key]; m != "" {
		h.auditDelete(r, m, id, before)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": spec.label + " deleted."}, false)
}
