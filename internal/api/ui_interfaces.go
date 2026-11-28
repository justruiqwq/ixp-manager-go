package api

import (
	"fmt"
	"net/http"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// ---------------------------------------------------------------------------
// Interfaces: virtual / physical / VLAN interfaces, sFlow receivers
// (upstream Interfaces\*Controller + Interfaces\Common).
// ---------------------------------------------------------------------------

// interfaceFormOpts is GET /api/v4/ui/interfaces/form.
func (h *Handler) UIInterfaceForm(w http.ResponseWriter, r *http.Request) {
	custs, _ := h.App.Store.Customers.ListAll(r.Context())
	vlans, _ := h.App.Store.Interfaces.VlansPublicProduction(r.Context())
	switches, _ := h.App.Store.Switches.SwitchesActive(r.Context())
	type opt struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	co := make([]opt, 0, len(custs))
	for _, c := range custs {
		co = append(co, opt{c.ID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)})
	}
	vo := make([]opt, 0, len(vlans))
	for _, v := range vlans {
		vo = append(vo, opt{v.ID, fmt.Sprintf("%s (%d)", v.Name.String, v.Number.Or(0))})
	}
	so := make([]opt, 0, len(switches))
	for _, s := range switches {
		so = append(so, opt{s.ID, s.Name.String})
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"customers": co, "vlans": vo, "switches": so,
		"speeds": models.PISpeeds, "duplex": models.PIDuplex, "statuses": models.PIStatesText,
		"max_prefix_enabled": h.App.Config.IXPFe.VLANInterfaces.MaxPrefixEnabled,
		"hostname_required":  h.App.Config.IXPFe.VLANInterfaces.HostnameRequired,
		"layer2_addresses":   h.App.Config.IXPFe.Layer2Addresses,
	}, false)
}

// UISwitchPortsForWizard is GET /api/v4/ui/switches/{id}/ports — switch ports
// with the physical interface (if any) using them.
func (h *Handler) UISwitchPortsForWizard(w http.ResponseWriter, r *http.Request) {
	sw := paramInt(r, "id")
	type prow struct {
		ID     int64  `db:"id" json:"id"`
		Name   string `db:"name" json:"name"`
		Type   int64  `db:"type" json:"type"`
		PiID   *int64 `db:"pi_id" json:"pi_id"`
		ViID   *int64 `db:"vi_id" json:"vi_id"`
		CustID *int64 `db:"cust_id" json:"cust_id"`
	}
	out := []prow{}
	err := h.App.Store.DB().SelectContext(r.Context(), &out, `SELECT sp.id, COALESCE(sp.name, '') AS name, COALESCE(sp.type, 0) AS type, pi.id AS pi_id, pi.virtualinterfaceid AS vi_id, vi.custid AS cust_id
		FROM switchport sp LEFT JOIN physicalinterface pi ON pi.switchportid = sp.id LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid
		WHERE sp.switchid = ? ORDER BY sp.id`, sw)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if out == nil {
		out = []prow{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"ports": out, "switch": sw}, false)
}

// interfaceDetail assembles a VI with everything below it.
func (h *Handler) interfaceDetail(r *http.Request, viID int64) (map[string]any, bool) {
	vi, err := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), viID)
	if err != nil {
		return nil, false
	}
	cust, _ := h.App.Store.Customers.GetByID(r.Context(), vi.CustID.Int64)
	// Physical interfaces with switch port + switch.
	type pirow struct {
		models.PhysicalInterface
		SwitchPortName   string `db:"spname" json:"switch_port_name"`
		SwitchPortType   int64  `db:"sptype" json:"switch_port_type"`
		SwitchID         int64  `db:"switchid" json:"switch_id"`
		SwitchName       string `db:"sname" json:"switch_name"`
		FanoutSwitchPort string `db:"fnsp" json:"fanout_switch_port"`
	}
	pis := []pirow{}
	_ = h.App.Store.DB().SelectContext(r.Context(), &pis, `SELECT pi.*, COALESCE(sp.name,'') AS spname, COALESCE(sp.type,0) AS sptype, COALESCE(sp.switchid,0) AS switchid, COALESCE(s.name,'') AS sname,
		COALESCE((SELECT sp2.name FROM physicalinterface pi2 LEFT JOIN switchport sp2 ON sp2.id = pi2.switchportid WHERE pi2.id = pi.fanout_physical_interface_id),'') AS fnsp
		FROM physicalinterface pi LEFT JOIN switchport sp ON sp.id = pi.switchportid LEFT JOIN switch s ON s.id = sp.switchid WHERE pi.virtualinterfaceid = ? ORDER BY pi.id`, viID)
	// VLAN interfaces with addresses + layer2 addresses (rendered with relations).
	raw, _ := h.App.Store.Interfaces.VlanInterfacesFor(r.Context(), viID)
	vlis := interfaceViews(r.Context(), h.App.Store, []store.VirtualInterfaceFull{{VlanInterfaces: raw}})
	vliViews := []map[string]any{}
	if len(vlis) > 0 {
		vliViews = vlis[0]["VlanInterfaces"].([]map[string]any)
	}
	sflow, _ := h.App.Store.Interfaces.SflowReceivers(r.Context(), viID)
	if sflow == nil {
		sflow = []models.SflowReceiver{}
	}
	if pis == nil {
		pis = []pirow{}
	}
	return map[string]any{"vi": vi, "customer": cust, "physical_interfaces": pis, "vlan_interfaces": vliViews, "sflow_receivers": sflow}, true
}

// UIInterfaceDetail is GET /api/v4/ui/interfaces/{id}.
func (h *Handler) UIInterfaceDetail(w http.ResponseWriter, r *http.Request) {
	d, ok := h.interfaceDetail(r, paramInt(r, "id"))
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	app.JSON(w, http.StatusOK, d, false)
}

// ---------------------------------------------------------------------------
// Bundle / fanout helpers (Interfaces\Common)
// ---------------------------------------------------------------------------

// piRelatedPortType returns the switch port type of a PI.
func (h *Handler) piPortType(r *http.Request, pi *models.PhysicalInterface) int64 {
	var t *int64
	if pi.SwitchPortID.Valid {
		_ = h.App.Store.DB().GetContext(r.Context(), &t, "SELECT type FROM switchport WHERE id = ?", pi.SwitchPortID.Int64)
	}
	if t == nil {
		return models.SwitchPortTypeUnset
	}
	return *t
}

// piRelatedInterface mirrors PhysicalInterface::relatedInterface().
func (h *Handler) piRelatedInterface(r *http.Request, pi *models.PhysicalInterface) *models.PhysicalInterface {
	typ := h.piPortType(r, pi)
	var rel models.PhysicalInterface
	if typ == models.SwitchPortTypeFanout {
		if err := h.App.Store.DB().GetContext(r.Context(), &rel, "SELECT * FROM physicalinterface WHERE fanout_physical_interface_id = ?", pi.ID); err == nil {
			return &rel
		}
	} else if typ == models.SwitchPortTypePeering && pi.FanoutPhysicalInterfaceID.Valid {
		if p, err := h.App.Store.Interfaces.PhysicalInterfaceByID(r.Context(), pi.FanoutPhysicalInterfaceID.Int64); err == nil {
			return p
		}
	}
	return nil
}

func (h *Handler) piPhysicalInterfaceForPort(r *http.Request, spID int64) *models.PhysicalInterface {
	var pi models.PhysicalInterface
	if err := h.App.Store.DB().GetContext(r.Context(), &pi, "SELECT * FROM physicalinterface WHERE switchportid = ? LIMIT 1", spID); err == nil {
		return &pi
	}
	return nil
}

// removeRelatedInterface mirrors Common::removeRelatedInterface().
func (h *Handler) removeRelatedInterface(r *http.Request, pi *models.PhysicalInterface) {
	rel := h.piRelatedInterface(r, pi)
	if rel == nil {
		return
	}
	ctx := r.Context()
	if rel.VirtualInterfaceID.Valid {
		var n int
		_ = h.App.Store.DB().GetContext(ctx, &n, "SELECT COUNT(*) FROM physicalinterface WHERE virtualinterfaceid = ?", rel.VirtualInterfaceID.Int64)
		if n == 1 {
			rvi, _ := h.App.Store.Interfaces.VirtualInterfaceByID(ctx, rel.VirtualInterfaceID.Int64)
			_ = h.App.Store.Interfaces.DeleteVirtualInterface(ctx, rel.VirtualInterfaceID.Int64)
			if rvi != nil {
				h.setBundleDetails(r, rvi)
			}
			rel.VirtualInterfaceID = db.NullInt64{}
		}
	}
	_, _ = h.App.Store.DB().ExecContext(ctx, "UPDATE physicalinterface SET switchportid = NULL WHERE id = ?", rel.ID)
	pi.FanoutPhysicalInterfaceID = db.NullInt64{}
	_ = h.App.Store.Interfaces.UpdatePhysicalInterface(ctx, pi)
	_, _ = h.App.Store.DB().ExecContext(ctx, "DELETE FROM physicalinterface WHERE id = ?", rel.ID)
}

// setBundleDetails mirrors Common::setBundleDetails().
func (h *Handler) setBundleDetails(r *http.Request, vi *models.VirtualInterface) ([]string, []string) {
	var infos, warns []string
	var n int
	_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT COUNT(*) FROM physicalinterface WHERE virtualinterfaceid = ?", vi.ID)
	if n > 0 {
		if vi.LagFraming && !vi.ChannelGroup.Valid {
			if cg, err := h.assignChannelGroup(r, vi); err == nil {
				vi.ChannelGroup = db.Int64From(cg)
				infos = append(infos, fmt.Sprintf("Channel group: %d automatically assigned for LAG.", cg))
			} else {
				warns = append(warns, err.Error())
			}
		}
		if vi.LagFraming && (!vi.Name.Valid || vi.Name.String == "") {
			var bundle string
			_ = h.App.Store.DB().GetContext(r.Context(), &bundle, `SELECT v.bundle_name FROM physicalinterface pi JOIN switchport sp ON sp.id = pi.switchportid JOIN switch s ON s.id = sp.switchid JOIN vendor v ON v.id = s.vendorid WHERE pi.virtualinterfaceid = ? LIMIT 1`, vi.ID)
			if bundle != "" {
				vi.Name = db.NullStringFrom(bundle)
				infos = append(infos, fmt.Sprintf("Bundle name: %s automatically set for LAG.", bundle))
			} else {
				warns = append(warns, "Missing bundle name not assigned as no bundle name set for this switch vendor (see Vendors).")
			}
		}
	} else {
		vi.Name, vi.ChannelGroup, vi.LagFraming, vi.FastLacp = db.NullString{}, db.NullInt64{}, false, false
	}
	_ = h.App.Store.Interfaces.UpdateVirtualInterface(r.Context(), vi)
	return infos, warns
}

// assignChannelGroup mirrors Common::assignChannelGroup().
func (h *Handler) assignChannelGroup(r *http.Request, vi *models.VirtualInterface) (int64, error) {
	var used []int64
	_ = h.App.Store.DB().SelectContext(r.Context(), &used, `SELECT DISTINCT vi.channelgroup FROM virtualinterface vi JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
		JOIN switchport sp ON sp.id = pi.switchportid WHERE vi.channelgroup IS NOT NULL AND sp.switchid IN
		(SELECT sp2.switchid FROM switchport sp2 JOIN physicalinterface pi2 ON pi2.switchportid = sp2.id WHERE pi2.virtualinterfaceid = ?)`, vi.ID)
	start, end := int64(h.App.Config.IXPFe.Interfaces.ChannelGroupStart), int64(h.App.Config.IXPFe.Interfaces.ChannelGroupEnd)
	if start == 0 {
		min := int64(0)
		for _, u := range used {
			if u >= 1 && u < end && (min == 0 || u < min) {
				min = u
			}
		}
		if min == 0 {
			min = 1
		}
		start = min
	}
	if start < 1 || end <= start {
		return 0, fmt.Errorf("the channel group range configuration is invalid")
	}
	for i := start; i < end; i++ {
		free := true
		for _, u := range used {
			if u == i {
				free = false
			}
		}
		if free {
			return i, nil
		}
	}
	return 0, fmt.Errorf("could not assign a free channel group number")
}

// processFanout mirrors Common::processFanoutPhysicalInterface().
func (h *Handler) processFanout(r *http.Request, pi *models.PhysicalInterface, vi *models.VirtualInterface, fanout bool, fanoutSwitchPort int64) (bool, string) {
	if !fanout {
		h.removeRelatedInterface(r, pi)
		return true, ""
	}
	if fanoutSwitchPort == 0 {
		return false, "The switch port fanout field is required."
	}
	_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE switchport SET type = ? WHERE id = ?", models.SwitchPortTypeFanout, fanoutSwitchPort)
	fnpi := h.piPhysicalInterfaceForPort(r, fanoutSwitchPort)
	if fnpi == nil {
		fnpi = &models.PhysicalInterface{SwitchPortID: db.Int64From(fanoutSwitchPort)}
		_ = h.App.Store.Interfaces.CreatePhysicalInterface(r.Context(), fnpi)
	} else if rel := h.piRelatedInterface(r, fnpi); rel != nil && rel.ID != pi.ID {
		return false, "The selected fanout switch port already belongs to another physical interface."
	}
	rel := h.piRelatedInterface(r, pi)
	if rel != nil && rel.ID != fnpi.ID {
		if !fnpi.VirtualInterfaceID.Valid {
			fnpi.VirtualInterfaceID = rel.VirtualInterfaceID
			_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), fnpi)
		}
		h.removeRelatedInterface(r, pi)
	} else if !fnpi.VirtualInterfaceID.Valid {
		reseller, _ := h.App.Store.Customers.ResellerOf(r.Context(), vi.CustID.Int64)
		if reseller == 0 {
			return false, "Missing reseller for the customer: the fanout port is owned by the reseller."
		}
		fnvi := &models.VirtualInterface{CustID: db.Int64From(reseller)}
		_ = h.App.Store.Interfaces.CreateVirtualInterface(r.Context(), fnvi)
		fnpi.VirtualInterfaceID = db.Int64From(fnvi.ID)
	}
	pi.FanoutPhysicalInterfaceID = db.Int64From(fnpi.ID)
	_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), pi)
	fnpi.Speed, fnpi.Status, fnpi.Duplex = pi.Speed, pi.Status, pi.Duplex
	_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), fnpi)
	return true, ""
}

// deletePi mirrors Common::deletePi().
func (h *Handler) deletePi(r *http.Request, pi *models.PhysicalInterface, related, setBundle bool) {
	typ := h.piPortType(r, pi)
	viID := pi.VirtualInterfaceID.Int64
	if typ == models.SwitchPortTypePeering && pi.FanoutPhysicalInterfaceID.Valid {
		if fp, err := h.App.Store.Interfaces.PhysicalInterfaceByID(r.Context(), pi.FanoutPhysicalInterfaceID.Int64); err == nil {
			pi.SwitchPortID = db.NullInt64{}
			_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), pi)
			if fp.SwitchPortID.Valid {
				_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE switchport SET type = ? WHERE id = ?", models.SwitchPortTypePeering, fp.SwitchPortID.Int64)
			}
		}
	} else if typ == models.SwitchPortTypeFanout {
		if rel := h.piRelatedInterface(r, pi); rel != nil {
			if related {
				h.removeRelatedInterface(r, pi)
			}
			rel.FanoutPhysicalInterfaceID = db.NullInt64{}
			_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), rel)
		}
	}
	if related {
		if rel := h.piRelatedInterface(r, pi); rel != nil {
			h.removeRelatedInterface(r, pi)
		}
	}
	_ = h.App.Store.Interfaces.DeletePhysicalInterface(r.Context(), pi.ID)
	if setBundle {
		if vi, err := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), viID); err == nil {
			h.setBundleDetails(r, vi)
		}
	}
}

// ---------------------------------------------------------------------------
// Virtual interfaces
// ---------------------------------------------------------------------------

// UIVirtualInterfaceStore is POST /api/v4/ui/virtual-interfaces (create) and
// POST /api/v4/ui/virtual-interfaces/{id} (update) — StoreVirtualInterface rules.
func (h *Handler) UIVirtualInterfaceStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	vi := &models.VirtualInterface{}
	if id != 0 {
		vi, err = h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	}
	e := formErrors{}
	custID := app.Atoi64(formValue(in, "custid"))
	if !h.existsRow(r, "cust", custID) {
		e.add("custid", "The selected custid is invalid.")
	}
	name, descr := formValue(in, "name"), formValue(in, "description")
	if len(name) > 255 || len(descr) > 255 {
		e.add("name", "The name may not be greater than 255 characters.")
	}
	mtu := app.Atoi64(formValue(in, "mtu"))
	if formValue(in, "mtu") != "" && (mtu < 1 || mtu > 64000) {
		e.add("mtu", "The mtu must be between 1 and 64000.")
	}
	cg := app.Atoi64(formValue(in, "channelgroup"))
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	vi.CustID, vi.Name, vi.Description = db.Int64From(custID), db.StringOrNull(name), db.StringOrNull(descr)
	vi.MTU, vi.ChannelGroup = db.Int64OrNull(mtu), db.Int64OrNull(cg)
	vi.LagFraming, vi.FastLacp = formBool(in, "lag_framing"), formBool(in, "fastlacp")
	msg := "Virtual interface updated."
	if id == 0 {
		msg = "Virtual interface created."
		if err := h.App.Store.Interfaces.CreateVirtualInterface(r.Context(), vi); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if err := h.App.Store.Interfaces.UpdateVirtualInterface(r.Context(), vi); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": vi.ID}, false)
}

// UIVirtualInterfaceDelete is POST /api/v4/ui/virtual-interfaces/{id}/delete.
func (h *Handler) UIVirtualInterfaceDelete(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if _, err := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var coreLinks int
	_ = h.App.Store.DB().GetContext(r.Context(), &coreLinks, "SELECT COUNT(*) FROM corelink cl JOIN coreinterface ci ON (ci.id = cl.coreinterface_sidea_id OR ci.id = cl.coreinterface_sideb_id) JOIN physicalinterface pi ON pi.id = ci.physicalinterfaceid WHERE pi.virtualinterfaceid = ?", id)
	if coreLinks > 0 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This virtual interface has physical interfaces that are members of core links. Remove them from the core bundle first."}, false)
		return
	}
	if err := h.App.Store.Interfaces.DeleteVirtualInterface(r.Context(), id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Virtual interface deleted."}, false)
}

// UIWizardStore is POST /api/v4/ui/virtual-interfaces/wizard — the three-step
// wizard (StoreVirtualInterfaceWizard): customer + VLAN + switch port + PI +
// IPv4/IPv6 in one transaction.
func (h *Handler) UIWizardStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := h.validatePI(r, in, 0)
	custID := app.Atoi64(formValue(in, "custid"))
	vlanID := app.Atoi64(formValue(in, "vlanid"))
	if !h.existsRow(r, "cust", custID) {
		e.add("custid", "The selected custid is invalid.")
	}
	if !h.existsRow(r, "vlan", vlanID) {
		e.add("vlanid", "The selected vlanid is invalid.")
	}
	h.validateVLI(r, in, e)
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	tx, err := h.App.Store.BeginTx(r.Context())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback()
	vi := &models.VirtualInterface{CustID: db.Int64From(custID), Trunk: db.NullBool{Bool: formBool(in, "trunk"), Valid: true}}
	if err := tx.CreateVI(r.Context(), vi); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pi := &models.PhysicalInterface{
		SwitchPortID: db.Int64From(app.Atoi64(formValue(in, "switchportid"))), VirtualInterfaceID: db.Int64From(vi.ID),
		Status: db.Int64From(app.Atoi64(formValue(in, "status"))), Speed: db.Int64From(app.Atoi64(formValue(in, "speed"))),
		Duplex: db.NullStringFrom(formValue(in, "duplex")), RateLimit: db.Int64OrNull(app.Atoi64(formValue(in, "rate_limit"))),
		Autoneg: formBool(in, "autoneg"),
	}
	if err := tx.CreatePI(r.Context(), pi); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = tx.Exec(r.Context(), "UPDATE switchport SET type = ? WHERE id = ?", models.SwitchPortTypePeering, pi.SwitchPortID.Int64)
	vli := h.vliFromForm(in)
	vli.VirtualInterfaceID, vli.VlanID, vli.BusyHost = db.Int64From(vi.ID), db.Int64From(vlanID), db.NullBool{Bool: false, Valid: true}
	if !h.setIp(r, tx, vlanID, vli, in, false) || !h.setIp(r, tx, vlanID, vli, in, true) {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": h.ipError}, false)
		return
	}
	if err := tx.CreateVLI(r.Context(), vli); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "virtualinterface", "VirtualInterface", vi.ID)
	h.auditCreate(r, "physicalinterface", "PhysicalInterface", pi.ID)
	h.auditCreate(r, "vlaninterface", "VlanInterface", vli.ID)
	d, _ := h.interfaceDetail(r, vi.ID)
	out := map[string]any{"success": true, "message": "Virtual interface created.", "id": vi.ID, "interface": d}
	if warn := h.irrdbWarning(r, vli, vi); warn != "" {
		out["warning"] = warn
	}
	app.JSON(w, http.StatusOK, out, false)
}

func (h *Handler) irrdbWarning(r *http.Request, vli *models.VlanInterface, vi *models.VirtualInterface) string {
	if !(vli.RSClient.Valid && vli.RSClient.Bool && vli.IrrdbFilter.Valid && vli.IrrdbFilter.Bool) {
		return ""
	}
	c, err := h.App.Store.Customers.GetByID(r.Context(), vi.CustID.Int64)
	if err != nil || c.IrrdbID.Valid {
		return ""
	}
	return "You have enabled IRRDB filtering for this VLAN interface's route server sessions. However, the customer does not have an IRRDB source set. As such, the route servers will block all prefix advertisements. To rectify this, edit the customer and set an IRRDB source."
}

// validatePI applies StorePhysicalInterface rules.
func (h *Handler) validatePI(req *http.Request, in map[string]any, piID int64) formErrors {
	e := formErrors{}
	if !h.existsRow(req, "switch", app.Atoi64(formValue(in, "switch"))) {
		e.add("switch", "The selected switch is invalid.")
	}
	spID := app.Atoi64(formValue(in, "switchportid"))
	if !h.existsRow(req, "switchport", spID) {
		e.add("switchportid", "The selected switchportid is invalid.")
	} else {
		// A switch port can only carry one physical interface.
		var n int
		_ = h.App.Store.DB().GetContext(req.Context(), &n, "SELECT COUNT(*) FROM physicalinterface WHERE switchportid = ? AND id != ?", spID, piID)
		if n > 0 {
			e.add("switchportid", "The selected switch port is already in use by another physical interface.")
		}
	}
	if _, ok := models.PIStatesText[app.Atoi(formValue(in, "status"))]; !ok {
		e.add("status", "The selected status is invalid.")
	}
	if _, ok := models.PISpeeds[app.Atoi(formValue(in, "speed"))]; !ok {
		e.add("speed", "The selected speed is invalid.")
	}
	if _, ok := models.PIDuplex[formValue(in, "duplex")]; !ok {
		e.add("duplex", "The selected duplex is invalid.")
	}
	if v := formValue(in, "rate_limit"); v != "" && app.Atoi64(v) < 0 {
		e.add("rate_limit", "The rate limit must be at least 0.")
	}
	if formBool(in, "fanout") {
		if !h.existsRow(req, "switchport", app.Atoi64(formValue(in, "switch-port-fanout"))) {
			e.add("switch-port-fanout", "The selected switch port fanout is invalid.")
		}
	}
	return e
}

// validateVLI applies StoreVlanInterface rules.
func (h *Handler) validateVLI(req *http.Request, in map[string]any, e formErrors) {
	hostnameRequired := h.App.Config.IXPFe.VLANInterfaces.HostnameRequired
	for _, p := range []struct {
		proto    int
		enabled  string
		address  string
		hostname string
		secret   string
		maxpfx   string
	}{
		{4, "ipv4enabled", "ipv4address", "ipv4hostname", "ipv4bgpmd5secret", "ipv4maxbgpprefix"},
		{6, "ipv6enabled", "ipv6address", "ipv6hostname", "ipv6bgpmd5secret", "ipv6maxbgpprefix"},
	} {
		enabled := formBool(in, p.enabled)
		addr := formValue(in, p.address)
		if enabled && addr == "" {
			e.add(p.address, "The "+strings.ReplaceAll(p.address, "ipv", "ipv ")+" field is required.")
		}
		if addr != "" && !isIP(addr, p.proto == 4, p.proto == 6) {
			e.add(p.address, fmt.Sprintf("The %s must be a valid IPv%d address.", p.address, p.proto))
		}
		host := formValue(in, p.hostname)
		if len(host) > 255 {
			e.add(p.hostname, "The "+p.hostname+" may not be greater than 255 characters.")
		}
		if enabled && hostnameRequired && host == "" {
			e.add(p.hostname, "The "+p.hostname+" field is required.")
		}
		if len(formValue(in, p.secret)) > 255 {
			e.add(p.secret, "The "+p.secret+" may not be greater than 255 characters.")
		}
		if v := formValue(in, p.maxpfx); v != "" && !app.IsInt(v) {
			e.add(p.maxpfx, "The "+p.maxpfx+" must be an integer.")
		}
	}
	_ = req
}

// vliFromForm builds a VLI from the request (booleans default false).
func (h *Handler) vliFromForm(in map[string]any) *models.VlanInterface {
	b := func(k string) db.NullBool { return db.NullBool{Bool: formBool(in, k), Valid: true} }
	s := func(k string) db.NullString {
		if _, ok := in[k]; ok {
			return db.NullStringFrom(formValue(in, k))
		}
		return db.NullString{}
	}
	return &models.VlanInterface{
		McastEnabled: b("mcastenabled"), IrrdbFilter: b("irrdbfilter"), RSClient: b("rsclient"), RSMoreSpecifics: formBool(in, "rsmorespecifics"),
		AS112Client: b("as112client"), BusyHost: b("busyhost"),
		IPv4Enabled: b("ipv4enabled"), IPv4Hostname: s("ipv4hostname"), IPv4Bgpmd5secret: s("ipv4bgpmd5secret"),
		IPv4MaxBgpPrefix: db.Int64OrNull(app.Atoi64(formValue(in, "ipv4maxbgpprefix"))), IPv4CanPing: b("ipv4canping"), IPv4MonitorRCBGP: b("ipv4monitorrcbgp"),
		IPv6Enabled: b("ipv6enabled"), IPv6Hostname: s("ipv6hostname"), IPv6Bgpmd5secret: s("ipv6bgpmd5secret"),
		IPv6MaxBgpPrefix: db.Int64OrNull(app.Atoi64(formValue(in, "ipv6maxbgpprefix"))), IPv6CanPing: b("ipv6canping"), IPv6MonitorRCBGP: b("ipv6monitorrcbgp"),
		Notes: db.StringOrNull(formValue(in, "notes")),
	}
}

// setIp mirrors Common::setIp(): find-or-create the address in the VLAN pool,
// refusing addresses used by another VLI. Uses the request-scoped tx (or the
// DB directly for updates).
func (h *Handler) setIp(r *http.Request, tx *store.Tx, vlanID int64, vli *models.VlanInterface, in map[string]any, ipv6 bool) bool {
	proto := 4
	pfx := "ipv4"
	if ipv6 {
		proto, pfx = 6, "ipv6"
	}
	address := strings.TrimSpace(formValue(in, pfx+"address"))
	set := func(id int64) {
		if ipv6 {
			vli.IPv6AddressID = db.Int64From(id)
		} else {
			vli.IPv4AddressID = db.Int64From(id)
		}
	}
	if address != "" {
		var id int64
		tbl := models.AddressTable(proto)
		err := tx.Get(r.Context(), &id, "SELECT id FROM "+tbl+" WHERE vlanid = ? AND address = ?", vlanID, address)
		if err != nil {
			id, err = tx.EnsureAddress(r.Context(), vlanID, proto, address)
			if err != nil {
				h.ipError = "Could not create the IP address."
				return false
			}
		} else {
			col := models.AddressColumn(proto)
			var other int64
			_ = h.App.Store.DB().GetContext(r.Context(), &other, "SELECT id FROM vlaninterface WHERE "+col+" = ?", id)
			if other != 0 && other != vli.ID {
				h.ipError = fmt.Sprintf("%s address %s is already in use by another VLAN interface on the same VLAN.", strings.ToUpper(pfx), address)
				return false
			}
		}
		set(id)
	} else if ipv6 {
		vli.IPv6AddressID = db.NullInt64{}
	} else {
		vli.IPv4AddressID = db.NullInt64{}
	}
	if _, ok := in[pfx+"hostname"]; ok {
		if ipv6 {
			vli.IPv6Hostname = db.NullStringFrom(formValue(in, pfx+"hostname"))
		} else {
			vli.IPv4Hostname = db.NullStringFrom(formValue(in, pfx+"hostname"))
		}
	}
	if ipv6 {
		vli.IPv6Enabled = db.NullBool{Bool: formBool(in, "ipv6enabled"), Valid: true}
		if _, ok := in["ipv6bgpmd5secret"]; ok {
			vli.IPv6Bgpmd5secret = db.NullStringFrom(formValue(in, "ipv6bgpmd5secret"))
		}
		vli.IPv6CanPing, vli.IPv6MonitorRCBGP = db.NullBool{Bool: formBool(in, "ipv6canping"), Valid: true}, db.NullBool{Bool: formBool(in, "ipv6monitorrcbgp"), Valid: true}
	} else {
		vli.IPv4Enabled = db.NullBool{Bool: formBool(in, "ipv4enabled"), Valid: true}
		if _, ok := in["ipv4bgpmd5secret"]; ok {
			vli.IPv4Bgpmd5secret = db.NullStringFrom(formValue(in, "ipv4bgpmd5secret"))
		}
		vli.IPv4CanPing, vli.IPv4MonitorRCBGP = db.NullBool{Bool: formBool(in, "ipv4canping"), Valid: true}, db.NullBool{Bool: formBool(in, "ipv4monitorrcbgp"), Valid: true}
	}
	return true
}

// ---------------------------------------------------------------------------
// Physical interfaces
// ---------------------------------------------------------------------------

// UIPhysicalInterfaceStore is POST /api/v4/ui/physical-interfaces (create) and
// POST /api/v4/ui/physical-interfaces/{id} (update).
func (h *Handler) UIPhysicalInterfaceStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	var pi *models.PhysicalInterface
	if id != 0 {
		pi, err = h.App.Store.Interfaces.PhysicalInterfaceByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	}
	e := h.validatePI(r, in, id)
	viID := app.Atoi64(formValue(in, "virtualinterfaceid"))
	if !h.existsRow(r, "virtualinterface", viID) {
		e.add("virtualinterfaceid", "The selected virtualinterfaceid is invalid.")
	}
	if len(formValue(in, "notes")) > 65535 {
		e.add("notes", "The notes may not be greater than 65535 characters.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	vi, err := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), viID)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if pi == nil {
		pi = &models.PhysicalInterface{}
	}
	spID := app.Atoi64(formValue(in, "switchportid"))
	pi.VirtualInterfaceID, pi.SwitchPortID = db.Int64From(viID), db.Int64From(spID)
	pi.Status, pi.Speed = db.Int64From(app.Atoi64(formValue(in, "status"))), db.Int64From(app.Atoi64(formValue(in, "speed")))
	pi.Duplex, pi.RateLimit, pi.Notes, pi.Autoneg = db.NullStringFrom(formValue(in, "duplex")), db.Int64OrNull(app.Atoi64(formValue(in, "rate_limit"))), db.StringOrNull(formValue(in, "notes")), formBool(in, "autoneg")
	// Switch port typing (upstream store/update).
	if h.piPortType(r, pi) != models.SwitchPortTypeReseller {
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE switchport SET type = ? WHERE id = ?", models.SwitchPortTypePeering, spID)
	}
	infos, warns := h.setBundleDetails(r, vi)
	msg := "Physical interface updated."
	before := map[string]any(nil)
	if id != 0 {
		before = h.rowAttrs(r.Context(), "physicalinterface", id)
	}
	if id == 0 {
		msg = "Physical interface created."
		if err := h.App.Store.Interfaces.CreatePhysicalInterface(r.Context(), pi); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "physicalinterface", "PhysicalInterface", pi.ID)
	} else if err := h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), pi); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	} else {
		h.auditUpdate(r, "physicalinterface", "PhysicalInterface", pi.ID, before)
	}
	if ok, ferr := h.processFanout(r, pi, vi, formBool(in, "fanout"), app.Atoi64(formValue(in, "switch-port-fanout"))); !ok {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": ferr}, false)
		return
	}
	// Related (fanout) interface mirrors speed / status / duplex.
	if rel := h.piRelatedInterface(r, pi); rel != nil {
		rel.Speed, rel.Status, rel.Duplex = pi.Speed, pi.Status, pi.Duplex
		_ = h.App.Store.Interfaces.UpdatePhysicalInterface(r.Context(), rel)
	}
	d, _ := h.interfaceDetail(r, viID)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": pi.ID, "infos": infos, "warnings": warns, "interface": d}, false)
}

// UIPhysicalInterfaceDelete is POST /api/v4/ui/physical-interfaces/{id}/delete.
func (h *Handler) UIPhysicalInterfaceDelete(w http.ResponseWriter, r *http.Request) {
	pi, err := h.App.Store.Interfaces.PhysicalInterfaceByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in map[string]any
	_ = decodeJSON(r, &in)
	var coreLink int
	_ = h.App.Store.DB().GetContext(r.Context(), &coreLink, "SELECT COUNT(*) FROM coreinterface WHERE physicalinterfaceid = ?", pi.ID)
	if coreLink > 0 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This physical interface is member of a core link. You can manage it on the core bundle page."}, false)
		return
	}
	h.deletePi(r, pi, formBool(in, "related"), true)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Physical interface deleted."}, false)
}

// ---------------------------------------------------------------------------
// VLAN interfaces
// ---------------------------------------------------------------------------

// UIVlanInterfaceStore is POST /api/v4/ui/vlan-interfaces (create) and
// POST /api/v4/ui/vlan-interfaces/{id} (update).
func (h *Handler) UIVlanInterfaceStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	e := formErrors{}
	vlanID := app.Atoi64(formValue(in, "vlanid"))
	viID := app.Atoi64(formValue(in, "virtualinterfaceid"))
	if !h.existsRow(r, "vlan", vlanID) {
		e.add("vlanid", "The selected vlanid is invalid.")
	}
	if !h.existsRow(r, "virtualinterface", viID) {
		e.add("virtualinterfaceid", "The selected virtualinterfaceid is invalid.")
	}
	h.validateVLI(r, in, e)
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	var vli *models.VlanInterface
	if id != 0 {
		existing, _, ferr := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), id)
		if ferr != nil || existing == nil {
			app.JSONNotFound(w, r)
			return
		}
		nv := h.vliFromForm(in)
		nv.ID, nv.VlanID, nv.VirtualInterfaceID = existing.ID, db.Int64From(vlanID), db.Int64From(viID)
		nv.IPv4AddressID, nv.IPv6AddressID = existing.IPv4AddressID, existing.IPv6AddressID
		vli = nv
	} else {
		vli = h.vliFromForm(in)
		vli.VlanID, vli.VirtualInterfaceID = db.Int64From(vlanID), db.Int64From(viID)
	}
	tx, err := h.App.Store.BeginTx(r.Context())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback()
	if !h.setIp(r, tx, vlanID, vli, in, false) || !h.setIp(r, tx, vlanID, vli, in, true) {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": h.ipError}, false)
		return
	}
	// Insert / update inside the same transaction as the address rows so the FK
	// on ipv4addressid / ipv6addressid can see an address created by setIp.
	msg := "VLAN interface updated."
	vliBefore := map[string]any(nil)
	if id != 0 {
		vliBefore = h.rowAttrs(r.Context(), "vlaninterface", id)
	}
	if id == 0 {
		msg = "VLAN interface created."
		if err := tx.CreateVLI(r.Context(), vli); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if err := tx.UpdateVLI(r.Context(), vli); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = tx.Commit()
	if id == 0 {
		h.auditCreate(r, "vlaninterface", "VlanInterface", vli.ID)
	} else {
		h.auditUpdate(r, "vlaninterface", "VlanInterface", vli.ID, vliBefore)
	}
	vi, _ := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), viID)
	out := map[string]any{"success": true, "message": msg, "id": vli.ID}
	if vi != nil {
		if warn := h.irrdbWarning(r, vli, vi); warn != "" {
			out["warning"] = warn
		}
	}
	d, _ := h.interfaceDetail(r, viID)
	out["interface"] = d
	app.JSON(w, http.StatusOK, out, false)
}

// UIVlanInterfaceDelete is POST /api/v4/ui/vlan-interfaces/{id}/delete.
func (h *Handler) UIVlanInterfaceDelete(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if vli, _, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), id); err != nil || vli == nil {
		app.JSONNotFound(w, r)
		return
	}
	before := h.rowAttrs(r.Context(), "vlaninterface", id)
	_ = h.App.Store.Interfaces.DeleteVlanInterface(r.Context(), id)
	h.auditDelete(r, "VlanInterface", id, before)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "VLAN interface deleted."}, false)
}

// UIVlanInterfaceDuplicate is POST /api/v4/ui/vlan-interfaces/{id}/duplicate.
func (h *Handler) UIVlanInterfaceDuplicate(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	src, _, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), paramInt(r, "id"))
	if err != nil || src == nil {
		app.JSONNotFound(w, r)
		return
	}
	e := formErrors{}
	vlanID := app.Atoi64(formValue(in, "vlanid"))
	if !h.existsRow(r, "vlan", vlanID) {
		e.add("vlanid", "The selected vlanid is invalid.")
	}
	h.validateVLI(r, in, e)
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	tx, _ := h.App.Store.BeginTx(r.Context())
	defer tx.Rollback()
	vli := h.vliFromForm(in)
	vli.VirtualInterfaceID, vli.VlanID = src.VirtualInterfaceID, db.Int64From(vlanID)
	if !h.setIp(r, tx, vlanID, vli, in, false) || !h.setIp(r, tx, vlanID, vli, in, true) {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": h.ipError}, false)
		return
	}
	if err := tx.CreateVLI(r.Context(), vli); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = tx.Exec(r.Context(), "INSERT INTO l2address (vlan_interface_id, mac, firstseen, lastseen, created_at, updated_at) SELECT ?, mac, firstseen, lastseen, NOW(), NOW() FROM l2address WHERE vlan_interface_id = ?", vli.ID, src.ID)
	_ = tx.Commit()
	h.auditCreate(r, "vlaninterface", "VlanInterface", vli.ID)
	out := map[string]any{"success": true, "message": "VLAN interface duplicated.", "id": vli.ID}
	if vi, err := h.App.Store.Interfaces.VirtualInterfaceByID(r.Context(), src.VirtualInterfaceID.Int64); err == nil {
		if warn := h.irrdbWarning(r, vli, vi); warn != "" {
			out["warning"] = warn
		}
	}
	d, _ := h.interfaceDetail(r, src.VirtualInterfaceID.Int64)
	out["interface"] = d
	app.JSON(w, http.StatusOK, out, false)
}

// ---------------------------------------------------------------------------
// sFlow receivers
// ---------------------------------------------------------------------------

// UISflowReceivers is GET /api/v4/ui/sflow-receivers?vi=.
func (h *Handler) UISflowReceivers(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Interfaces.SflowReceivers(r.Context(), app.Atoi64(r.URL.Query().Get("vi")))
	if rows == nil {
		rows = []models.SflowReceiver{}
	}
	if app.Atoi64(r.URL.Query().Get("vi")) == 0 {
		type row struct {
			models.SflowReceiver
			Customer string `db:"customer" json:"customer"`
		}
		var out []row
		_ = h.App.Store.DB().SelectContext(r.Context(), &out, `SELECT s.*, COALESCE(c.abbreviatedName,'') AS customer FROM sflow_receiver s LEFT JOIN virtualinterface vi ON vi.id = s.virtual_interface_id LEFT JOIN cust c ON c.id = vi.custid ORDER BY s.id`)
		if out == nil {
			out = []row{}
		}
		app.JSON(w, http.StatusOK, out, false)
		return
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UISflowReceiverStore is POST /api/v4/ui/sflow-receivers (create) and
// POST /api/v4/ui/sflow-receivers/{id} (update).
func (h *Handler) UISflowReceiverStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	viID := app.Atoi64(formValue(in, "virtual_interface_id"))
	dstIP := formValue(in, "dst_ip")
	port := app.Atoi64(formValue(in, "dst_port"))
	if !h.existsRow(r, "virtualinterface", viID) {
		e.add("virtual_interface_id", "The selected virtual interface id is invalid.")
	}
	if !isIP(dstIP, true, true) {
		e.add("dst_ip", "The dst ip must be a valid IP address.")
	}
	if port == 0 {
		e.add("dst_port", "The dst port field is required.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	id := paramInt(r, "id")
	s := &models.SflowReceiver{VirtualInterfaceID: db.Int64From(viID), DstIP: dstIP, DstPort: port}
	msg := "sFlow receiver updated."
	sBefore := map[string]any(nil)
	if id != 0 {
		s.ID = id
		sBefore = h.rowAttrs(r.Context(), "sflow_receiver", id)
		if err := h.App.Store.Interfaces.UpdateSflowReceiver(r.Context(), s); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditUpdate(r, "sflow_receiver", "SflowReceiver", s.ID, sBefore)
	} else {
		msg = "sFlow receiver created."
		if err := h.App.Store.Interfaces.CreateSflowReceiver(r.Context(), s); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "sflow_receiver", "SflowReceiver", s.ID)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": s.ID}, false)
}

// UISflowReceiverDelete is POST /api/v4/ui/sflow-receivers/{id}/delete.
func (h *Handler) UISflowReceiverDelete(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if _, err := h.App.Store.Interfaces.SflowReceiverByID(r.Context(), id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	before := h.rowAttrs(r.Context(), "sflow_receiver", id)
	_ = h.App.Store.Interfaces.DeleteSflowReceiver(r.Context(), id)
	h.auditDelete(r, "SflowReceiver", id, before)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "sFlow receiver deleted."}, false)
}

// piAttrs converts a physical interface model into an attribute map for audit
// logging (used when the row has already been loaded before deletion).
func (h *Handler) piAttrs(p *models.PhysicalInterface) map[string]any {
	if p == nil {
		return nil
	}
	return map[string]any{"id": p.ID, "switchportid": p.SwitchPortID.Int64, "virtualinterfaceid": p.VirtualInterfaceID.Int64, "status": p.Status.Int64,
		"speed": p.Speed.Int64, "duplex": p.Duplex.String, "rate_limit": p.RateLimit.Int64, "notes": p.Notes.String, "autoneg": p.Autoneg}
}
