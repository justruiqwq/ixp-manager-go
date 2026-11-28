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
// Core bundles (CoreBundleController, CoreLinkController) with the create /
// edit wizards.
// ---------------------------------------------------------------------------

const (
	coreBundleTypeECMP  = 0
	coreBundleTypeL2LAG = 1
	coreBundleTypeL3LAG = 2
)

// coreBundleView is a bundle with its links, sides and PIs.
type coreBundleView struct {
	models.CoreBundle
	CustomerID   int64            `json:"customer_id"`
	CustomerName string           `json:"customer_name"`
	Links        []map[string]any `json:"links"`
}

func coreBundleTypes() map[string]string {
	return map[string]string{"0": "ECMP", "1": "L2-LAG (e.g. LACP)", "2": "L3-LAG"}
}

// loadCoreBundles lists bundles with their graph.
func (h *Handler) loadCoreBundles(r *http.Request) ([]coreBundleView, error) {
	ctx := r.Context()
	var bundles []models.CoreBundle
	if err := h.App.Store.DB().SelectContext(ctx, &bundles, "SELECT * FROM corebundles ORDER BY id"); err != nil {
		return nil, err
	}
	out := make([]coreBundleView, 0, len(bundles))
	for i := range bundles {
		cb := bundles[i]
		v := coreBundleView{CoreBundle: cb, Links: []map[string]any{}}
		var links []models.CoreLink
		_ = h.App.Store.DB().SelectContext(ctx, &links, "SELECT * FROM corelinks WHERE core_bundle_id = ? ORDER BY id", cb.ID)
		for _, cl := range links {
			lm := map[string]any{"id": cl.ID, "core_bundle_id": cl.CoreBundleID, "bfd": cl.BFD, "ipv4_subnet": cl.IPv4Subnet, "ipv6_subnet": cl.IPv6Subnet, "enabled": cl.Enabled}
			for _, side := range []struct {
				key  string
				ciID int64
			}{{"a", cl.CoreInterfaceSideAID}, {"b", cl.CoreInterfaceSideBID}} {
				var ci models.CoreInterface
				if err := h.App.Store.DB().GetContext(ctx, &ci, "SELECT * FROM coreinterfaces WHERE id = ?", side.ciID); err != nil {
					continue
				}
				pi, _ := h.App.Store.Interfaces.PhysicalInterfaceByID(ctx, ci.PhysicalInterfaceID.Int64)
				if pi == nil {
					continue
				}
				if v.CustomerID == 0 {
					v.CustomerID = pi.VirtualInterfaceID.Int64
				}
				row := map[string]any{"pi": pi}
				if pi.SwitchPortID.Valid {
					var sp struct {
						ID       int64  `db:"id" json:"id"`
						Name     string `db:"name" json:"name"`
						Type     int64  `db:"type" json:"type"`
						SwitchID int64  `db:"switchid" json:"switchid"`
					}
					if err := h.App.Store.DB().GetContext(ctx, &sp, "SELECT id, name, type, switchid FROM switchport WHERE id = ?", pi.SwitchPortID.Int64); err == nil {
						row["switch_port"] = sp
						var sw struct {
							ID   int64  `db:"id" json:"id"`
							Name string `db:"name" json:"name"`
						}
						_ = h.App.Store.DB().GetContext(ctx, &sw, "SELECT id, name FROM switch WHERE id = ?", sp.SwitchID)
						row["switch"] = sw
					}
				}
				lm["side_"+side.key] = row
			}
			v.Links = append(v.Links, lm)
		}
		if v.CustomerID != 0 {
			var custID int64
			_ = h.App.Store.DB().GetContext(ctx, &custID, "SELECT custid FROM virtualinterface WHERE id = ?", v.CustomerID)
			v.CustomerID = custID
			if c, err := h.App.Store.Customers.GetByID(ctx, custID); err == nil {
				v.CustomerName = c.Name.String
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// UICoreBundles is GET /api/v4/ui/core-bundles.
func (h *Handler) UICoreBundles(w http.ResponseWriter, r *http.Request) {
	out, err := h.loadCoreBundles(r)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, out, false)
}

// coreLinkDetail is one entry of the wizard's "cl-details" array.
type coreLinkDetail struct {
	Enabled     bool   `json:"enabled-cl"`
	BFD         bool   `json:"bfd"`
	Subnet      string `json:"subnet"`
	SwitchPortA int64  `json:"hidden-sp-a"`
	SwitchPortB int64  `json:"hidden-sp-b"`
}

// parseCoreLinkDetails decodes the wizard's cl-details (array of objects).
func parseCoreLinkDetails(in map[string]any) ([]coreLinkDetail, error) {
	raw, ok := in["cl-details"]
	if !ok {
		return nil, fmt.Errorf("missing cl-details")
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("cl-details must be an array")
	}
	out := make([]coreLinkDetail, 0, len(arr))
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		d := coreLinkDetail{}
		d.Enabled = formBool(m, "enabled-cl")
		d.BFD = formBool(m, "bfd")
		d.Subnet = formValue(m, "subnet")
		d.SwitchPortA = app.Atoi64(formValue(m, "hidden-sp-a"))
		d.SwitchPortB = app.Atoi64(formValue(m, "hidden-sp-b"))
		out = append(out, d)
	}
	return out, nil
}

// validateCoreBundle mirrors CoreBundle/Store::rules().
func (h *Handler) validateCoreBundle(r *http.Request, in map[string]any, id int64) (formErrors, []coreLinkDetail) {
	e := formErrors{}
	custID := app.Atoi64(formValue(in, "custid"))
	if !h.existsRow(r, "cust", custID) {
		e.add("custid", "The selected custid is invalid.")
	}
	descr := formValue(in, "description")
	if len(descr) > 255 {
		e.add("description", "The description may not be greater than 255 characters.")
	} else if descr == "" {
		e.add("description", "The description field is required.")
	}
	title := formValue(in, "graph_title")
	if title == "" {
		e.add("graph_title", "The graph title field is required.")
	}
	typ := app.Atoi64(formValue(in, "type"))
	if typ < 0 || typ > 2 {
		e.add("type", "The selected type is invalid.")
	}
	if typ == coreBundleTypeL3LAG && strings.TrimSpace(formValue(in, "ipv4_subnet")) == "" {
		e.add("ipv4_subnet", "The ipv4 subnet field is required.")
	}
	mtu := app.Atoi64(formValue(in, "mtu"))
	if mtu < 0 || mtu > 64000 {
		e.add("mtu", "The mtu must be between 0 and 64000.")
	}
	// The per-side VI fields only exist on the wizard (create) form; the edit form
	// (upstream CoreBundle edit) does not carry them.
	if typ != coreBundleTypeECMP && id == 0 {
		for _, s := range []string{"a", "b"} {
			if strings.TrimSpace(formValue(in, "vi-name-"+s)) == "" {
				e.add("vi-name-"+s, "The vi name "+s+" field is required.")
			}
			if app.Atoi64(formValue(in, "vi-channel-number-"+s)) < 0 {
				e.add("vi-channel-number-"+s, "The vi channel number "+s+" must be at least 0.")
			}
		}
	}
	details, err := parseCoreLinkDetails(in)
	if err != nil || len(details) == 0 {
		e.add("cl-details", "At least one core link is required.")
		return e, nil
	}
	used := map[int64]bool{}
	for i, d := range details {
		if !h.existsRow(r, "switchport", d.SwitchPortA) || !h.existsRow(r, "switchport", d.SwitchPortB) {
			e.add(fmt.Sprintf("cl-details.%d", i), "Both switch ports of a core link are required.")
			continue
		}
		if d.SwitchPortA == d.SwitchPortB {
			e.add(fmt.Sprintf("cl-details.%d", i), "A core link needs two different switch ports.")
		}
		for _, sp := range []int64{d.SwitchPortA, d.SwitchPortB} {
			if used[sp] || h.switchPortInUse(r, sp) {
				e.add(fmt.Sprintf("cl-details.%d", i), "The selected switch port is already in use by another physical interface.")
			}
			used[sp] = true
		}
	}
	return e, details
}

// switchPortInUse reports whether a physical interface already occupies the port.
func (h *Handler) switchPortInUse(r *http.Request, sp int64) bool {
	var n int
	_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT COUNT(*) FROM physicalinterface WHERE switchportid = ?", sp)
	return n > 0
}

// buildCoreLink mirrors Common::buildCorelink() for one link.
func (h *Handler) buildCoreLink(r *http.Request, cb *models.CoreBundle, detail coreLinkDetail, viA, viB int64, speed, duplex string, autoneg bool) error {
	ctx := r.Context()
	typ := cb.Type
	bfd := detail.BFD
	if typ != coreBundleTypeECMP {
		bfd = false
	}
	cl := &models.CoreLink{CoreBundleID: cb.ID, BFD: bfd, Enabled: detail.Enabled, IPv4Subnet: db.StringOrNull(detail.Subnet)}
	ciIDs := map[string]int64{}
	for _, side := range []struct {
		key string
		sp  int64
		vi  int64
	}{{"a", detail.SwitchPortA, viA}, {"b", detail.SwitchPortB, viB}} {
		_, _ = h.App.Store.DB().ExecContext(ctx, "UPDATE switchport SET type = ? WHERE id = ?", models.SwitchPortTypeCore, side.sp)
		pi := &models.PhysicalInterface{SwitchPortID: db.Int64From(side.sp), VirtualInterfaceID: db.Int64From(side.vi), Speed: db.Int64From(app.Atoi64(speed)), Duplex: db.NullStringFrom(duplex), Autoneg: autoneg, Status: db.Int64From(models.PIStatusConnected)}
		if err := h.App.Store.Interfaces.CreatePhysicalInterface(ctx, pi); err != nil {
			return err
		}
		h.auditCreate(r, "physicalinterface", "PhysicalInterface", pi.ID)
		res, err := h.App.Store.DB().ExecContext(ctx, "INSERT INTO coreinterfaces (physical_interface_id, created_at, updated_at) VALUES (?,?,?)", pi.ID, db.Now(), db.Now())
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		ciIDs[side.key] = id
	}
	cl.CoreInterfaceSideAID, cl.CoreInterfaceSideBID = ciIDs["a"], ciIDs["b"]
	_, err := h.App.Store.DB().ExecContext(ctx, `INSERT INTO corelinks (core_interface_sidea_id, core_interface_sideb_id, core_bundle_id, bfd, ipv4_subnet, enabled, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`, cl.CoreInterfaceSideAID, cl.CoreInterfaceSideBID, cl.CoreBundleID, cl.BFD, cl.IPv4Subnet, cl.Enabled, db.Now(), db.Now())
	if err == nil {
		var clID int64
		_ = h.App.Store.DB().GetContext(ctx, &clID, "SELECT MAX(id) FROM corelinks")
		h.auditCreate(r, "corelinks", "CoreLink", clID)
	}
	return err
}

// UICoreBundleWizard is POST /api/v4/ui/core-bundles/wizard (create) and
// POST /api/v4/ui/core-bundles/{id}/wizard (update).
func (h *Handler) UICoreBundleWizard(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	id := paramInt(r, "id")
	e, details := h.validateCoreBundle(r, in, id)
	if id != 0 && len(details) == 0 {
		// Edits may omit cl-details (bundle fields only).
		delete(e, "cl-details")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	custID := app.Atoi64(formValue(in, "custid"))
	typ := app.Atoi64(formValue(in, "type"))
	msg := "Core bundle updated."
	var cb *models.CoreBundle
	if id == 0 {
		cb = &models.CoreBundle{
			Description: formValue(in, "description"), Type: typ, GraphTitle: formValue(in, "graph_title"),
			BFD: formBool(in, "bfd"), IPv4Subnet: db.StringOrNull(formValue(in, "ipv4_subnet")), IPv6Subnet: db.StringOrNull(formValue(in, "ipv6_subnet")),
			STP: formBool(in, "stp"), Cost: db.Int64OrNull(app.Atoi64(formValue(in, "cost"))), Preference: db.Int64OrNull(app.Atoi64(formValue(in, "preference"))),
			Enabled: formBool(in, "enabled"),
		}
		res, err := h.App.Store.DB().ExecContext(r.Context(), `INSERT INTO corebundles (description, type, graph_title, bfd, ipv4_subnet, ipv6_subnet, stp, cost, preference, enabled, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, cb.Description, cb.Type, cb.GraphTitle, cb.BFD, cb.IPv4Subnet, cb.IPv6Subnet, cb.STP, cb.Cost, cb.Preference, cb.Enabled, db.Now(), db.Now())
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cid, _ := res.LastInsertId()
		cb.ID = cid
		h.auditCreate(r, "corebundles", "CoreBundle", cb.ID)
	} else {
		cb = &models.CoreBundle{}
		if err := h.App.Store.DB().GetContext(r.Context(), cb, "SELECT * FROM corebundles WHERE id = ?", id); err != nil {
			app.JSONNotFound(w, r)
			return
		}
		cbBefore := h.rowAttrs(r.Context(), "corebundles", id)
		cb.Description, cb.GraphTitle, cb.BFD, cb.STP, cb.Enabled = formValue(in, "description"), formValue(in, "graph_title"), formBool(in, "bfd"), formBool(in, "stp"), formBool(in, "enabled")
		cb.IPv4Subnet, cb.IPv6Subnet, cb.Cost, cb.Preference, cb.Type = db.StringOrNull(formValue(in, "ipv4_subnet")), db.StringOrNull(formValue(in, "ipv6_subnet")), db.Int64OrNull(app.Atoi64(formValue(in, "cost"))), db.Int64OrNull(app.Atoi64(formValue(in, "preference"))), typ
		_, _ = h.App.Store.DB().ExecContext(r.Context(), `UPDATE corebundles SET description=?, graph_title=?, bfd=?, ipv4_subnet=?, ipv6_subnet=?, stp=?, cost=?, preference=?, enabled=?, updated_at=? WHERE id=?`,
			cb.Description, cb.GraphTitle, cb.BFD, cb.IPv4Subnet, cb.IPv6Subnet, cb.STP, cb.Cost, cb.Preference, cb.Enabled, db.Now(), cb.ID)
		h.auditUpdate(r, "corebundles", "CoreBundle", cb.ID, cbBefore)
	}
	// Virtual interfaces (sides a / b) for a new bundle.
	viA, viB := int64(0), int64(0)
	if id == 0 {
		for _, side := range []string{"a", "b"} {
			vi := &models.VirtualInterface{CustID: db.Int64From(custID), MTU: db.Int64OrNull(app.Atoi64(formValue(in, "mtu"))), Trunk: db.NullBool{Bool: formBool(in, "framing"), Valid: true}, FastLacp: formBool(in, "fast-lacp")}
			if typ == coreBundleTypeL2LAG {
				vi.LagFraming = true
			}
			if typ != coreBundleTypeECMP {
				vi.Name = db.NullStringFrom(strings.Trim(formValue(in, "vi-name-"+side), `"`))
				vi.ChannelGroup = db.Int64OrNull(app.Atoi64(formValue(in, "vi-channel-number-"+side)))
			}
			if err := h.App.Store.Interfaces.CreateVirtualInterface(r.Context(), vi); err != nil {
				app.JSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			h.auditCreate(r, "virtualinterface", "VirtualInterface", vi.ID)
			if side == "a" {
				viA = vi.ID
			} else {
				viB = vi.ID
			}
		}
	} else {
		var vis []int64
		_ = h.App.Store.DB().SelectContext(r.Context(), &vis, `SELECT DISTINCT pi.virtualinterfaceid FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id)
			JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ?`, cb.ID)
		if len(vis) > 0 {
			viA = vis[0]
		}
		if len(vis) > 1 {
			viB = vis[1]
		}
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE virtualinterface SET custid = ? WHERE id IN (?,?)", custID, viA, viB)
	}
	speed := formValue(in, "speed")
	duplex := formValue(in, "duplex")
	autoneg := formBool(in, "auto-neg")
	if id != 0 {
		// Existing links define the PI settings for new links.
		var spd string
		_ = h.App.Store.DB().GetContext(r.Context(), &spd, `SELECT pi.speed FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, cb.ID)
		if spd != "" {
			speed = spd
			_ = h.App.Store.DB().GetContext(r.Context(), &duplex, `SELECT pi.duplex FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, cb.ID)
			_ = h.App.Store.DB().GetContext(r.Context(), &autoneg, `SELECT pi.autoneg FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, cb.ID)
		}
	}
	for _, d := range details {
		if err := h.buildCoreLink(r, cb, d, viA, viB, speed, duplex, autoneg); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if id == 0 {
		msg = "Core bundle created."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "id": cb.ID}, false)
}

// UICoreBundleDelete is POST /api/v4/ui/core-bundles/{id}/delete.
func (h *Handler) UICoreBundleDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := paramInt(r, "id")
	var cb models.CoreBundle
	if err := h.App.Store.DB().GetContext(ctx, &cb, "SELECT * FROM corebundles WHERE id = ?", id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var vis []int64
	_ = h.App.Store.DB().SelectContext(ctx, &vis, `SELECT DISTINCT pi.virtualinterfaceid FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id)
		JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ?`, id)
	var links []models.CoreLink
	if err := h.App.Store.DB().SelectContext(ctx, &links, "SELECT * FROM corelinks WHERE core_bundle_id = ?", id); err != nil {
		h.App.Log.Warn("corebundle delete: link lookup failed", "err", err.Error())
	}
	cbBefore := h.rowAttrs(ctx, "corebundles", id)
	for i := range links {
		h.deleteCoreLink(r, &links[i])
	}
	for _, vi := range vis {
		viBefore := h.rowAttrs(ctx, "virtualinterface", vi)
		_ = h.App.Store.Interfaces.DeleteVirtualInterface(ctx, vi)
		h.auditDelete(r, "VirtualInterface", vi, viBefore)
	}
	_, _ = h.App.Store.DB().ExecContext(ctx, "DELETE FROM corebundles WHERE id = ?", id)
	h.auditDelete(r, "CoreBundle", id, cbBefore)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Core bundle deleted."}, false)
}

// deleteCoreLink mirrors CoreLink::deleteObject().
func (h *Handler) deleteCoreLink(r *http.Request, cl *models.CoreLink) {
	ctx := r.Context()
	// Upstream deletes the link row first (it references the core interfaces).
	clBefore := h.rowAttrs(ctx, "corelinks", cl.ID)
	_, _ = h.App.Store.DB().ExecContext(ctx, "DELETE FROM corelinks WHERE id = ?", cl.ID)
	h.auditDelete(r, "CoreLink", cl.ID, clBefore)
	for _, ciID := range []int64{cl.CoreInterfaceSideAID, cl.CoreInterfaceSideBID} {
		if ciID == 0 {
			continue
		}
		var piID *int64
		if err := h.App.Store.DB().GetContext(ctx, &piID, "SELECT physical_interface_id FROM coreinterfaces WHERE id = ?", ciID); err != nil {
			h.App.Log.Warn("corelink delete: core interface lookup failed", "ci", ciID, "err", err.Error())
			piID = nil
		}
		if piID != nil {
			_, _ = h.App.Store.DB().ExecContext(ctx, "UPDATE switchport SET type = ? WHERE id IN (SELECT switchportid FROM physicalinterface WHERE id = ? AND switchportid IS NOT NULL)", models.SwitchPortTypeUnset, *piID)
			piBefore := h.rowAttrs(ctx, "physicalinterface", *piID)
			_, _ = h.App.Store.DB().ExecContext(ctx, "DELETE FROM physicalinterface WHERE id = ?", *piID)
			h.auditDelete(r, "PhysicalInterface", *piID, piBefore)
		}
		if _, err := h.App.Store.DB().ExecContext(ctx, "DELETE FROM coreinterfaces WHERE id = ?", ciID); err != nil {
			h.App.Log.Warn("corelink delete: core interface delete failed", "ci", ciID, "err", err.Error())
		}
	}
}

// UICoreBundleAddLink is POST /api/v4/ui/core-bundles/{id}/links (CoreLinkController@store).
func (h *Handler) UICoreBundleAddLink(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	ctx := r.Context()
	id := paramInt(r, "id")
	var cb models.CoreBundle
	if err := h.App.Store.DB().GetContext(ctx, &cb, "SELECT * FROM corebundles WHERE id = ?", id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	details, err := parseCoreLinkDetails(in)
	if err != nil || len(details) == 0 {
		h.respondErrors(w, formErrors{"cl-details": {"At least one core link is required."}})
		return
	}
	e := formErrors{}
	for i, d := range details {
		if !h.existsRow(r, "switchport", d.SwitchPortA) || !h.existsRow(r, "switchport", d.SwitchPortB) || d.SwitchPortA == d.SwitchPortB {
			e.add(fmt.Sprintf("cl-details.%d", i), "A core link needs two different switch ports.")
		} else if h.switchPortInUse(r, d.SwitchPortA) || h.switchPortInUse(r, d.SwitchPortB) {
			e.add(fmt.Sprintf("cl-details.%d", i), "The selected switch port is already in use by another physical interface.")
		}
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	var vis []int64
	_ = h.App.Store.DB().SelectContext(ctx, &vis, `SELECT DISTINCT pi.virtualinterfaceid FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id)
		JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? ORDER BY pi.id`, id)
	if len(vis) < 2 {
		app.JSONError(w, http.StatusUnprocessableEntity, "core bundle has no sides")
		return
	}
	var speed, duplex string
	var autoneg bool
	_ = h.App.Store.DB().GetContext(ctx, &speed, `SELECT pi.speed FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, id)
	_ = h.App.Store.DB().GetContext(ctx, &duplex, `SELECT pi.duplex FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, id)
	_ = h.App.Store.DB().GetContext(ctx, &autoneg, `SELECT pi.autoneg FROM corelinks cl JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE cl.core_bundle_id = ? LIMIT 1`, id)
	for _, d := range details {
		if err := h.buildCoreLink(r, &cb, d, vis[0], vis[1], speed, duplex, autoneg); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Core link created."}, false)
}

// UICoreLinkDelete is POST /api/v4/ui/core-links/{id}/delete.
func (h *Handler) UICoreLinkDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := paramInt(r, "id")
	var cl models.CoreLink
	if err := h.App.Store.DB().GetContext(ctx, &cl, "SELECT * FROM corelinks WHERE id = ?", id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var n int
	_ = h.App.Store.DB().GetContext(ctx, &n, "SELECT COUNT(*) FROM corelinks WHERE core_bundle_id = ?", cl.CoreBundleID)
	if n <= 1 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Cannot delete the last core link in a core bundle"}, false)
		return
	}
	h.deleteCoreLink(r, &cl)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Core link deleted."}, false)
}

// UICoreBundleForm is GET /api/v4/ui/core-bundles/form.
func (h *Handler) UICoreBundleForm(w http.ResponseWriter, r *http.Request) {
	custs, _ := h.App.Store.Customers.ListAll(r.Context())
	switches, _ := h.App.Store.Switches.SwitchesActive(r.Context())
	type opt struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	co := []opt{}
	for _, c := range custs {
		co = append(co, opt{c.ID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)})
	}
	so := []opt{}
	for _, s := range switches {
		so = append(so, opt{s.ID, s.Name.String})
	}
	app.JSON(w, http.StatusOK, map[string]any{"customers": co, "switches": so, "types": coreBundleTypes(), "speeds": models.PISpeeds, "duplex": models.PIDuplex}, false)
}
