package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
	"ixpm/internal/store"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Customer (superuser)
// ---------------------------------------------------------------------------

// CustomerQueryPeeringDB is GET /admin/api/v4/customer/query-peeringdb/asn/{asn}
func (h *Handler) CustomerQueryPeeringDB(w http.ResponseWriter, r *http.Request) {
	asn := paramInt(r, "asn")
	netObj, err := h.peeringDBNet(ctxWithUA(r.Context()), asn)
	if err != nil {
		app.JSON(w, http.StatusOK, map[string]string{"error": err.Error()}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"net": netObj}, false)
}

// peeringDBNet fetches a network record from PeeringDB.
func (h *Handler) peeringDBNet(ctx context.Context, asn int64) (map[string]any, error) {
	url := fmt.Sprintf("%s/net.json?asn=%d&depth=2", strings.TrimRight(h.App.Config.IXPAPI.PeeringDB.URL, "/"), asn)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "IXP-Manager/"+app.ApplicationVersion)
	req.Header.Set("Accept", "application/json")
	if k := h.App.Config.IXPAPI.PeeringDB.APIKey; k != "" {
		req.Header.Set("Authorization", "Api-Key "+k)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("PeeringDB request failed: %w", err)
	}
	defer resp.Body.Close()
	var doc struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("PeeringDB response could not be decoded")
	}
	if resp.StatusCode == http.StatusNotFound || len(doc.Data) == 0 {
		return nil, fmt.Errorf("No network with AS%d found in PeeringDB", asn)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("PeeringDB returned HTTP %d", resp.StatusCode)
	}
	// PHP json_decode(.., true) turns every JSON object into an array, so an
	// empty object re-encodes as [] — reproduce that.
	var v any
	dec := json.NewDecoder(strings.NewReader(string(doc.Data[0])))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("PeeringDB response could not be decoded")
	}
	v = phpStyle(v)
	m, _ := v.(map[string]any)
	return m, nil
}

// phpStyle rewrites empty objects to empty arrays (json_decode assoc).
func phpStyle(v any) any {
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			return []any{}
		}
		for k, x := range t {
			t[k] = phpStyle(x)
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = phpStyle(x)
		}
		return t
	}
	return v
}

func ctxWithUA(ctx context.Context) context.Context { return ctx }

// CustomerSwitches is POST /admin/api/v4/customer/{cust}/switches
func (h *Handler) CustomerSwitches(w http.ResponseWriter, r *http.Request) {
	custID := paramInt(r, "cust")
	ppID := app.Atoi64(r.FormValue("patch_panel_id"))
	panel, err := h.App.Store.PatchPanels.PanelByID(r.Context(), ppID)
	if err != nil || panel.Cabinet == nil {
		app.JSONNotFound(w, r)
		return
	}
	sw, err := h.App.Store.Customers.SwitchesInLocation(r.Context(), custID, panel.Cabinet.LocationID.Int64)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switches := map[string]any{}
	for _, s := range sw {
		switches[fmt.Sprint(s.ID)] = map[string]any{"id": s.ID, "name": s.Name.String}
	}
	app.JSON(w, http.StatusOK, map[string]any{"hasSwitches": true, "switches": switches}, false)
}

// ---------------------------------------------------------------------------
// Patch panel (superuser)
// ---------------------------------------------------------------------------

// PatchPanelPortDetail is GET /admin/api/v4/patch-panel-port/{ppp}
func (h *Handler) PatchPanelPortDetail(w http.ResponseWriter, r *http.Request) {
	h.patchPanelPortDetail(w, r, false)
}

// PatchPanelPortDetailDeep is GET /admin/api/v4/patch-panel-port/deep/{ppp}
func (h *Handler) PatchPanelPortDetailDeep(w http.ResponseWriter, r *http.Request) {
	h.patchPanelPortDetail(w, r, true)
}

func (h *Handler) patchPanelPortDetail(w http.ResponseWriter, r *http.Request, deep bool) {
	id := paramInt(r, "ppp")
	p, err := h.App.Store.PatchPanels.PortByID(r.Context(), id)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), id)
	out := map[string]any{}
	b, _ := json.Marshal(p)
	_ = json.Unmarshal(b, &out)
	out["patch_panel_port_files"] = files
	if deep {
		panel, _ := h.App.Store.PatchPanels.PanelByID(r.Context(), p.PatchPanelID.Int64)
		out["patch_panel"] = panel
		if p.SwitchPortID.Valid {
			sp, sw, _, _, err := h.App.Store.Switches.PortWithHierarchy(r.Context(), p.SwitchPortID.Int64)
			if err == nil {
				pi, _ := h.App.Store.Switches.PortPhysicalInterface(r.Context(), sp.ID)
				out["switch_port"] = map[string]any{"switchport": sp, "switcher": sw, "physical_interface": pi}
			}
		}
	}
	app.JSON(w, http.StatusOK, out, false)
}

// PatchPanelFreePort is POST /admin/api/v4/patch-panel/{pp}/free-port
func (h *Handler) PatchPanelFreePort(w http.ResponseWriter, r *http.Request) {
	ppID := paramInt(r, "pp")
	exclude := app.Atoi64(r.FormValue("pppid"))
	var excl []int64
	if exclude != 0 {
		excl = append(excl, exclude)
	}
	ports, err := h.App.Store.PatchPanels.AvailablePorts(r.Context(), ppID, excl, 0, true)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ports == nil {
		ports = []store.AvailablePort{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"ports": ports}, false)
}

// PatchPanelFreeDuplexPort is POST /admin/api/v4/patch-panel/{pp}/free-duplex-port
func (h *Handler) PatchPanelFreeDuplexPort(w http.ResponseWriter, r *http.Request) {
	ppID := paramInt(r, "pp")
	exclude := app.Atoi64(r.FormValue("pppid"))
	var excl []int64
	if exclude != 0 {
		excl = append(excl, exclude)
	}
	ports, err := h.App.Store.PatchPanels.AvailablePorts(r.Context(), ppID, excl, 0, false)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	panel, _ := h.App.Store.PatchPanels.PanelByID(r.Context(), ppID)
	out := map[string]any{}
	for _, p := range ports {
		pp := &models.PatchPanelPort{ID: p.ID, Number: p.Number, PatchPanel: panel, DuplexMasterID: p.DuplexMasterID}
		out[fmt.Sprint(p.ID)] = map[string]any{"id": p.ID, "name": pp.Name(), "isDuplex": p.DuplexMasterID.Valid}
	}
	app.JSON(w, http.StatusOK, map[string]any{"ports": out}, false)
}

// ---------------------------------------------------------------------------
// Switch ports / switches (superuser)
// ---------------------------------------------------------------------------

// SwitchPortCustomer is GET /admin/api/v4/switch-port/{sp}/customer
func (h *Handler) SwitchPortCustomer(w http.ResponseWriter, r *http.Request) {
	pc, err := h.App.Store.Switches.PortCustomer(r.Context(), paramInt(r, "sp"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !pc.ID.Valid {
		app.JSON(w, http.StatusOK, map[string]any{"customer": nil}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"customer": pc}, false)
}

// SwitchPortPhysicalInterface is GET /admin/api/v4/switch-port/{sp}/physical-interface
func (h *Handler) SwitchPortPhysicalInterface(w http.ResponseWriter, r *http.Request) {
	pi, err := h.App.Store.Switches.PortPhysicalInterface(r.Context(), paramInt(r, "sp"))
	if err != nil {
		app.JSON(w, http.StatusOK, []any{}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"pi": map[string]any{"id": pi.ID, "status": pi.Status.Int64, "statusText": pi.StatusText()}}, false)
}

// SwitchPorts is GET /admin/api/v4/switch/{s}/ports
func (h *Handler) SwitchPorts(w http.ResponseWriter, r *http.Request) {
	types := queryInts(r, "types")
	excluded := queryInts(r, "spIdsExcluded")
	joinPI := app.Truthy(r.URL.Query().Get("notAssignToPI"))
	piNull := app.Truthy(r.URL.Query().Get("piNull"))
	ports, err := h.App.Store.Switches.PortsWithPI(r.Context(), paramInt(r, "s"), toInts(types), excluded, joinPI, piNull)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{}
	for _, p := range ports {
		typ := ""
		if p.PortType.Valid {
			typ = models.SwitchPortTypes[int(p.PortType.Int64)]
		}
		e := map[string]any{"name": p.Name.String, "porttype": p.PortType.Int64, "id": p.ID, "type": typ, "spname-sptype": fmt.Sprintf("%s (%s)", p.Name.String, typ)}
		if joinPI {
			e["pi_id"] = p.PiID
		}
		out[fmt.Sprint(p.ID)] = e
	}
	app.JSON(w, http.StatusOK, map[string]any{"ports": out}, false)
}

func toInts(in []int64) []int {
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}

func queryInts(r *http.Request, key string) []int64 {
	var out []int64
	for _, v := range app.QueryList(r, key) {
		for _, p := range strings.Split(v, ",") {
			if n, err := fmtParseInt(p); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

func fmtParseInt(s string) (int64, error) {
	var n int64
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &n)
	return n, err
}

// SwitchStatus is GET /admin/api/v4/switch/{s}/status
func (h *Handler) SwitchStatus(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "s"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	ok, msgs := switchStatus(s)
	app.JSON(w, http.StatusOK, map[string]any{"name": s.Name.String, "status": ok, "msgs": msgs}, false)
}

// switchStatus mirrors Switcher::status().
func switchStatus(s *models.Switcher) (bool, []string) {
	okay := true
	msgs := []string{}
	if !s.IsActive() {
		return true, []string{"Switch is inactive. Status tests skipped."}
	}
	if s.LastPolled.Valid {
		mins := timeSince(s.LastPolled.Time) / 60
		if mins > 10 {
			okay = false
			msgs = append(msgs, fmt.Sprintf("WARNING: last polled %s.", support.DiffForHumans(s.LastPolled.Time)))
		} else {
			msgs = append(msgs, fmt.Sprintf("Last polled %s.", support.DiffForHumans(s.LastPolled.Time)))
		}
	} else {
		okay = false
		msgs = append(msgs, "Switch has never been polled via SNMP.")
	}
	// recentlyRebooted(): throws RebootDiscoveryNotSupported when both
	// uptime columns are null.
	if !s.SNMPSystemUptime.Valid && !s.SNMPEngineTime.Valid {
		msgs = append(msgs, "Switch does not support reboot checks.")
	} else if s.SNMPSystemUptime.Valid && s.SNMPSystemUptime.Int64 > 0 && s.SNMPSystemUptime.Int64/100 < 60 {
		okay = false
		msgs = append(msgs, "CRITICAL: rebooted within the last hour (probably).")
	}
	return okay, msgs
}

// SwitchCoreBundlesStatus is GET /admin/api/v4/switch/{s}/core-bundles-status
func (h *Handler) SwitchCoreBundlesStatus(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "s"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	okay := true
	msgs := []string{}
	cbs, _ := h.App.Store.Routing.CoreBundlesForSwitch(r.Context(), s.ID)
	for _, cb := range cbs {
		a, b := cb.SwitchA, cb.SwitchB
		if a == "" {
			a = "none"
		}
		if b == "" {
			b = "none"
		}
		if cb.Enabled {
			if cb.LinksUp == cb.LinksEnabled {
				msgs = append(msgs, fmt.Sprintf("%s - %s OK - %d/%d links up", a, b, cb.LinksUp, cb.LinksEnabled))
			} else {
				okay = false
				msgs = append(msgs, fmt.Sprintf("ISSUE: %s - %s has %d/%d links up", a, b, cb.LinksUp, cb.LinksEnabled))
			}
		} else {
			msgs = append(msgs, fmt.Sprintf("Ignoring %s - %s as core bundle disabled", a, b))
		}
	}
	if len(msgs) == 0 {
		msgs = append(msgs, "No core bundles configured for this switch")
	}
	app.JSON(w, http.StatusOK, map[string]any{"status": okay, "switchname": s.Name.String, "msgs": msgs}, false)
}

func timeSince(t interface{ Unix() int64 }) int64 {
	return nowUnix() - t.Unix()
}

func nowUnix() int64 { return timeNowUnix() }

func humanDuration(secs int64) string {
	switch {
	case secs < 60:
		return fmt.Sprintf("%d seconds", secs)
	case secs < 3600:
		return fmt.Sprintf("%d minutes", secs/60)
	case secs < 86400:
		return fmt.Sprintf("%d hours", secs/3600)
	}
	return fmt.Sprintf("%d days", secs/86400)
}

// SwitchPortForPPP is POST /admin/api/v4/switch/{s}/switch-port-for-ppp
func (h *Handler) SwitchPortForPPP(w http.ResponseWriter, r *http.Request) {
	ports, err := h.App.Store.Switches.PortsForPPP(r.Context(), paramInt(r, "s"), app.Atoi64(r.FormValue("custId")), app.Atoi64(r.FormValue("spId")))
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ports == nil {
		ports = []store.PortForPPP{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"listPorts": ports}, false)
}

// SwitchPortPrewired is POST /admin/api/v4/switch/{s}/switch-port-prewired
func (h *Handler) SwitchPortPrewired(w http.ResponseWriter, r *http.Request) {
	ports, err := h.App.Store.Switches.PortsPrewired(r.Context(), paramInt(r, "s"), app.Atoi64(r.FormValue("spId")))
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ports == nil {
		ports = []store.PortForPPP{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"listPorts": ports}, false)
}

// ---------------------------------------------------------------------------
// VLAN (superuser)
// ---------------------------------------------------------------------------

// VlanIPAddresses is GET /admin/api/v4/vlan/{v}/ip-addresses
func (h *Handler) VlanIPAddresses(w http.ResponseWriter, r *http.Request) {
	v := paramInt(r, "v")
	v4, _ := h.App.Store.Interfaces.VlanAddresses(r.Context(), v, 4)
	v6, _ := h.App.Store.Interfaces.VlanAddresses(r.Context(), v, 6)
	app.JSON(w, http.StatusOK, map[string]any{"ipv4": nilString(v4), "ipv6": nilString(v6)}, false)
}

// nilString converts address rows to the PHP JSON shape (ints, null vliid).
func nilString(rows []store.IPAddressRow) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		m := map[string]any{"id": x.ID, "address": x.Address.String, "vid": x.VlanID.Int64, "vliid": nil}
		if x.VliID.Valid {
			m["vliid"] = x.VliID.Int64
		}
		out = append(out, m)
	}
	return out
}

// VlanUsedAcrossVlans is POST /admin/api/v4/vlan/ip-address/used-across-vlans
func (h *Handler) VlanUsedAcrossVlans(w http.ResponseWriter, r *http.Request) {
	ip := r.FormValue("ip")
	if ip == "" || !netutil.IsIP(ip) {
		app.JSONAbort(w, r, http.StatusUnprocessableEntity, `Invalid or no IP address - set POST "ip" parameter.`)
		return
	}
	rows, err := h.App.Store.Interfaces.AddressUsedAcrossVlans(r.Context(), ip)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{
			"cid": x.CID, "cname": x.CName.String, "cautsys": x.CAutsys.Int64, "cabbreviatedname": x.CAbbreviatedName.String,
			"viid": x.VIID.Int64, "vliid": x.VliID.Int64, "vid": x.VlanID.Int64, "vname": x.VlanName.String, "vnumber": x.VlanNumber.Int64,
		})
	}
	app.JSON(w, http.StatusOK, out, false)
}

// ---------------------------------------------------------------------------
// Docstore file info (superuser)
// ---------------------------------------------------------------------------

// DocstoreFileInfo is GET /admin/api/v4/docstore/file/info/{file}
func (h *Handler) DocstoreFileInfo(w http.ResponseWriter, r *http.Request) {
	f, err := h.App.Store.Docstore.FileByID(r.Context(), paramInt(r, "file"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	info := h.docstoreInfo(f.CreatedBy.Int64, f.Name, f.Disk, f.Path, f.FileLastUpdated.Time, "")
	app.JSON(w, http.StatusOK, info, false)
}

// DocstoreCustomerFileInfo is GET /admin/api/v4/docstorec/file/info/{file}
func (h *Handler) DocstoreCustomerFileInfo(w http.ResponseWriter, r *http.Request) {
	f, err := h.App.Store.Docstore.CustomerFileByID(r.Context(), paramInt(r, "file"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	cust, _ := h.App.Store.Customers.GetByID(r.Context(), f.CustID)
	cname := ""
	if cust != nil {
		cname = cust.Name.String
	}
	info := h.docstoreInfo(f.CreatedBy.Int64, f.Name, f.Disk, f.Path, f.FileLastUpdated.Time, cname)
	app.JSON(w, http.StatusOK, info, false)
}

func (h *Handler) docstoreInfo(createdBy int64, name, disk, path string, lastUpdated interface{ Format(string) string }, customer string) map[string]any {
	var createdByStr any
	if createdBy != 0 {
		if u, err := h.App.Store.Users.GetByID(context.Background(), createdBy); err == nil {
			createdByStr = fmt.Sprintf("%s (%s)", u.Username.String, u.Name.String)
		}
	}
	dspath := h.diskRoot(disk) + "/" + path
	out := map[string]any{
		"file_name": name, "created_by": createdByStr, "dspath": dspath,
		"created_at": nil, "last_modified": lastUpdated.Format("2006-01-02 15:04:05"),
	}
	if st, err := os.Stat(dspath); err == nil {
		out["size"] = st.Size()
	} else {
		out["size"] = 0
	}
	if customer != "" {
		out["customer"] = customer
	}
	return out
}

// diskRoot maps a disk name to its root (filesystems.disks.*.root).
func (h *Handler) diskRoot(disk string) string {
	switch disk {
	case "local":
		return filepath.Join(h.baseDir(), "storage", "app")
	case "docstore":
		return filepath.Join(h.baseDir(), "storage", "docstore")
	case "docstore_customers":
		return filepath.Join(h.baseDir(), "storage", "docstore_customers")
	}
	return disk
}

func (h *Handler) baseDir() string {
	if b := h.App.GetService("baseDir"); b != nil {
		if s, ok := b.(string); ok {
			return s
		}
	}
	return "."
}

// ---------------------------------------------------------------------------
// IRRDB config (superuser)
// ---------------------------------------------------------------------------

// IrrdbConfigStore is POST /admin/api/v4/store
func (h *Handler) IrrdbConfigStore(w http.ResponseWriter, r *http.Request) {
	c := &models.IrrdbConfig{Host: db.StringOrNull(r.FormValue("host")), Source: db.StringOrNull(r.FormValue("source")), Notes: db.StringOrNull(r.FormValue("notes"))}
	errs := map[string][]string{}
	if len(c.Source.String) > 255 {
		errs["source"] = []string{"The source may not be greater than 255 characters."}
	}
	if c.Source.String == "" {
		errs["source"] = []string{"The source field is required."}
	} else if !regexpMatch(`^[A-Z0-9-]+$`, c.Source.String) {
		errs["source"] = []string{"The source must only contain uppercase letters and numbers and the - character."}
	}
	if len(c.Host.String) > 255 {
		errs["host"] = []string{"The host may not be greater than 255 characters."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	if err := h.App.Store.Irrdb.CreateIrrdbConfig(r.Context(), c); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, c, false)
}

// nullIntString renders a nullable int as PHP's string cast would.
func nullIntString(v db.NullInt64) string { return fmt.Sprint(v.Int64) }

var _ = sort.Strings
