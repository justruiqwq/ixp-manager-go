package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/store"
	"ixpm/internal/support"
)

// ---------------------------------------------------------------------------
// Patch panels (admin) — mirrors PatchPanel\PatchPanelController.
// ---------------------------------------------------------------------------

// UIPatchPanelPorts is GET /api/v4/ui/patch-panel-ports — the port list
// (PortController@index / advancedIndex).
func (h *Handler) UIPatchPanelPorts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	o := store.PortListOptions{
		Panel:           app.Atoi64(q.Get("pp")),
		Advanced:        app.Truthy(q.Get("advanced")),
		Location:        app.Atoi64(q.Get("location")),
		Cabinet:         app.Atoi64(q.Get("cabinet")),
		CableType:       app.Atoi64(q.Get("type")),
		AvailableForUse: app.Truthy(q.Get("available")),
		PrewiredOnly:    app.Truthy(q.Get("prewiredOnly")),
	}
	rows, err := h.App.Store.PatchPanels.PortList(r.Context(), o)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rows == nil {
		rows = []store.PortListRow{}
	}
	out := map[string]any{"ports": rows}
	if o.Advanced {
		summary := "Filtered for: "
		if o.Location != 0 {
			summary += h.locationName(r, o.Location)
		} else {
			summary += "all locations"
		}
		summary += ", "
		if o.Cabinet != 0 {
			var n string
			_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT name FROM cabinet WHERE id = ?", o.Cabinet)
			summary += n
		} else {
			summary += "all cabinets"
		}
		summary += ", "
		if o.CableType != 0 {
			summary += models.CableTypes[int(o.CableType)]
		} else {
			summary += "all cable types"
		}
		if o.AvailableForUse {
			summary += ", available for use"
		}
		if o.PrewiredOnly {
			summary += ", prewired only"
		}
		summary += "."
		out["summary"] = summary
	}
	app.JSON(w, http.StatusOK, out, false)
}

func (h *Handler) locationName(r *http.Request, id int64) string {
	var n string
	_ = h.App.Store.DB().GetContext(r.Context(), &n, "SELECT name FROM location WHERE id = ?", id)
	return n
}

// patchPanelPortView assembles a port with all of its relations.
type patchPanelPortView struct {
	models.PatchPanelPort
	Name           string                      `json:"name"`
	StateText      string                      `json:"state_text"`
	PatchPanel     *models.PatchPanel          `json:"patch_panel"`
	Cabinet        *models.Cabinet             `json:"cabinet"`
	Location       *models.Location            `json:"location"`
	SwitchPort     *models.SwitchPort          `json:"switch_port"`
	Switcher       *models.Switcher            `json:"switcher"`
	PhysicalInterf *models.PhysicalInterface   `json:"physical_interface"`
	Customer       *models.Customer            `json:"customer"`
	DuplexMaster   *models.PatchPanelPort      `json:"duplex_master"`
	DuplexSlaves   []models.PatchPanelPort     `json:"duplex_slaves"`
	Files          []models.PatchPanelPortFile `json:"files"`
	Histories      []patchPanelHistoryView     `json:"histories"`
}

type patchPanelHistoryView struct {
	models.PatchPanelPortHistory
	PatchPanel   *models.PatchPanel                 `json:"patch_panel"`
	DuplexMaster *models.PatchPanelPortHistory      `json:"duplex_master"`
	Files        []models.PatchPanelPortHistoryFile `json:"files"`
}

// loadPatchPanelPort loads a port and its relations.
func (h *Handler) loadPatchPanelPort(r *http.Request, id int64) (*patchPanelPortView, error) {
	p, err := h.App.Store.PatchPanels.PortByID(r.Context(), id)
	if err != nil {
		return nil, err
	}
	v := &patchPanelPortView{PatchPanelPort: *p, Name: fmt.Sprintf("%d", p.Number), StateText: p.StateText(), DuplexSlaves: []models.PatchPanelPort{}, Files: []models.PatchPanelPortFile{}}
	if p.PatchPanelID.Valid {
		panel, _ := h.App.Store.PatchPanels.PanelByID(r.Context(), p.PatchPanelID.Int64)
		if panel != nil {
			v.PatchPanel = panel
			v.Name = panel.PortPrefix + "." + strconv.FormatInt(p.Number, 10)
			if panel.Cabinet != nil {
				v.Cabinet = panel.Cabinet
				if panel.Cabinet.Location != nil {
					v.Location = panel.Cabinet.Location
				}
			}
		}
	}
	if p.CustomerID.Valid {
		if c, err := h.App.Store.Customers.GetByID(r.Context(), p.CustomerID.Int64); err == nil {
			v.Customer = c
		}
	}
	if p.SwitchPortID.Valid {
		sp, sw, _, _, err := h.App.Store.Switches.PortWithHierarchy(r.Context(), p.SwitchPortID.Int64)
		if err == nil {
			v.SwitchPort = sp
			v.Switcher = sw
			if pi, _ := h.App.Store.Switches.PortPhysicalInterface(r.Context(), sp.ID); pi != nil {
				v.PhysicalInterf = pi
			}
		}
	}
	if p.DuplexMasterID.Valid {
		if m, _ := h.App.Store.PatchPanels.PortFull(r.Context(), p.DuplexMasterID.Int64); m != nil {
			v.DuplexMaster = m
		}
	}
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), p.ID)
	if len(slaves) > 0 {
		v.DuplexSlaves = slaves
	}
	files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), p.ID)
	if len(files) > 0 {
		v.Files = files
	}
	if p.DuplexMaster != nil && p.DuplexMaster.PatchPanel != nil {
		v.Name = p.Name()
	}
	return v, nil
}

func (h *Handler) loadHistories(r *http.Request, portID int64) ([]patchPanelHistoryView, error) {
	hists, err := h.App.Store.PatchPanels.HistoriesForPort(r.Context(), portID)
	if err != nil {
		return nil, err
	}
	out := make([]patchPanelHistoryView, 0, len(hists))
	for i := range hists {
		hv := patchPanelHistoryView{PatchPanelPortHistory: hists[i], Files: []models.PatchPanelPortHistoryFile{}}
		port, _ := h.App.Store.PatchPanels.PortFull(r.Context(), hists[i].PatchPanelPortID.Or(0))
		if port != nil {
			hv.PatchPanel = port.PatchPanel
		}
		if hists[i].DuplexMasterID.Valid {
			var m models.PatchPanelPortHistory
			if err := h.App.Store.DB().GetContext(r.Context(), &m, "SELECT * FROM patch_panel_port_history WHERE id = ?", hists[i].DuplexMasterID.Int64); err == nil {
				hv.DuplexMaster = &m
			}
		}
		files, _ := h.App.Store.PatchPanels.HistoryFiles(r.Context(), hists[i].ID)
		if len(files) > 0 {
			hv.Files = files
		}
		out = append(out, hv)
	}
	return out, nil
}

// UIPatchPanelPort is GET /api/v4/ui/patch-panel-ports/{id} — the edit form data
// (PortController@edit): the port plus dropdown sources.
func (h *Handler) UIPatchPanelPort(w http.ResponseWriter, r *http.Request) {
	v, err := h.loadPatchPanelPort(r, paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	// Slave ports in a duplex pair are edited via the master.
	if v.DuplexMasterID.Valid && v.DuplexMaster != nil {
		v, err = h.loadPatchPanelPort(r, v.DuplexMasterID.Int64)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
	}
	histories, _ := h.loadHistories(r, v.ID)
	out := map[string]any{
		"ppp":              v,
		"histories":        histories,
		"states":           models.PPPStates,
		"allocated_states": models.PPPAllocatedStates,
		"chargeables":      models.Chargeables,
		"owned_by":         models.OwnedByText,
		"cable_types":      models.CableTypes,
		"connector_types":  models.ConnectorTypes,
		"mounted_at":       models.MountedAtOptions,
	}
	// Customers (trafficking, ordered by name).
	custs, _ := h.App.Store.Customers.TraffickingCurrent(r.Context())
	list := make([]map[string]any, 0, len(custs))
	for i := range custs {
		list = append(list, map[string]any{"id": custs[i].ID, "name": custs[i].Name.String, "shortname": custs[i].Shortname.String, "abbreviated_name": custs[i].AbbreviatedName.String})
	}
	out["customers"] = list
	// Switches in the panel cabinet's location.
	switches := []map[string]any{}
	if v.Location != nil {
		var sws []models.Switcher
		_ = h.App.Store.DB().SelectContext(r.Context(), &sws, "SELECT * FROM switch WHERE active = 1 AND cabinetid IN (SELECT id FROM cabinet WHERE locationid = ?) ORDER BY name", v.Location.ID)
		for i := range sws {
			switches = append(switches, map[string]any{"id": sws[i].ID, "name": sws[i].Name})
		}
	}
	out["switches"] = switches
	// Switch ports for the port's switch (free ports plus the current one).
	if v.SwitchPort != nil && v.Switcher != nil {
		ports, _ := h.App.Store.Switches.PortsForPPP(r.Context(), v.Switcher.ID, 0, v.SwitchPort.ID)
		current, _, _, _, _ := h.App.Store.Switches.PortWithHierarchy(r.Context(), v.SwitchPort.ID)
		if current != nil {
			ports = append([]store.PortForPPP{{Name: current.Name, Type: current.Type, ID: current.ID}}, ports...)
		}
		out["switch_ports"] = ports
	} else {
		out["switch_ports"] = []store.PortForPPP{}
	}
	// Partner ports for duplex allocation.
	var slaveID int64
	if len(v.DuplexSlaves) > 0 {
		slaveID = v.DuplexSlaves[0].ID
	}
	partner, _ := h.App.Store.PatchPanels.AvailablePorts(r.Context(), v.PatchPanelID.Or(0), []int64{v.ID}, slaveID, false)
	out["partner_ports"] = partner
	out["has_duplex"] = len(v.DuplexSlaves) > 0
	out["lang_customer"] = h.App.Config.IXPFe.Lang.Customer.One
	app.JSON(w, http.StatusOK, out, false)
}

// ---------------------------------------------------------------------------
// Port actions (PortController@update/changeStatus/setNotes, DangerActions)
// ---------------------------------------------------------------------------

// pppForm is the StorePatchPanelPortRequest payload.
type pppForm struct {
	SwitchPortID     int64  `json:"switch_port_id"`
	Switch           int64  `json:"switch"`
	CustomerID       int64  `json:"customer_id"`
	PartnerPort      int64  `json:"partner_port"`
	Duplex           bool   `json:"duplex"`
	State            int64  `json:"state"`
	Chargeable       int64  `json:"chargeable"`
	AssignedAt       string `json:"assigned_at"`
	ConnectedAt      string `json:"connected_at"`
	CeaseRequestedAt string `json:"cease_requested_at"`
	CeasedAt         string `json:"ceased_at"`
	Notes            string `json:"notes"`
	PrivateNotes     string `json:"private_notes"`
	InternalUse      bool   `json:"internal_use"`
	OwnedBy          int64  `json:"owned_by"`
	Description      string `json:"description"`
	ColoCircuitRef   string `json:"colo_circuit_ref"`
	ColoBillingRef   string `json:"colo_billing_ref"`
	TicketRef        string `json:"ticket_ref"`
	Allocated        bool   `json:"allocated"`
	Prewired         bool   `json:"prewired"`
	PIStatus         int64  `json:"pi_status"`
}

func parseDateOrNil(s string) db.Date {
	if strings.TrimSpace(s) == "" {
		return db.Date{}
	}
	t, err := db.ParseDate(s)
	if err != nil {
		return db.Date{}
	}
	return db.Date{Time: t, Valid: true}
}

func today() db.Date { return db.Date{Time: db.Now(), Valid: true} }

// UIPatchPanelPortUpdate is POST /api/v4/ui/patch-panel-ports/{id} (edit/allocate/prewire).
func (h *Handler) UIPatchPanelPortUpdate(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in pppForm
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	// Validation (StorePatchPanelPort::rules).
	errs := map[string][]string{}
	if _, ok := models.PPPStates[int(in.State)]; in.State != 0 && !ok {
		errs["state"] = []string{"The selected state is invalid."}
	}
	if in.Chargeable != 0 {
		if _, ok := models.Chargeables[int(in.Chargeable)]; !ok {
			errs["chargeable"] = []string{"The selected chargeable is invalid."}
		}
	}
	if in.CustomerID != 0 {
		if _, err := h.App.Store.Customers.GetByID(r.Context(), in.CustomerID); err != nil {
			errs["customer_id"] = []string{"The selected customer id is invalid."}
		}
	}
	if in.Duplex && in.PartnerPort == 0 {
		errs["partner_port"] = []string{"The partner port field is required."}
	}
	for k, v := range map[string]string{"description": in.Description, "colo_circuit_ref": in.ColoCircuitRef, "colo_billing_ref": in.ColoBillingRef, "ticket_ref": in.TicketRef} {
		if len(v) > 255 {
			errs[k] = []string{"The " + strings.ReplaceAll(k, "_", " ") + " may not be greater than 255 characters."}
		}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	fail := func(msg string) {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": msg}, false)
	}
	// Switch port handling.
	if in.SwitchPortID != 0 {
		sp, err := h.App.Store.Switches.PortByID(r.Context(), in.SwitchPortID)
		if err != nil {
			fail("The selected switch port id is invalid.")
			return
		}
		if !ppp.SwitchPortID.Valid || ppp.SwitchPortID.Int64 != sp.ID {
			if used, _ := h.App.Store.PatchPanels.PortSwitchPortInUse(r.Context(), sp.ID, 0); used {
				fail("The switch port selected is already used by an other patch panel port.")
				return
			}
			ppp.SwitchPortID = db.Int64From(sp.ID)
		}
		if in.CustomerID != 0 {
			cid, _ := h.App.Store.PatchPanels.SwitchPortCustomer(r.Context(), sp.ID)
			if cid != 0 && cid != in.CustomerID {
				fail("The selected customer does not have a relationship with the switch port")
				return
			}
		}
	} else {
		if in.CustomerID != 0 && in.Switch != 0 {
			fail("You need to select a switch port when a switch is selected")
			return
		}
		ppp.SwitchPortID = db.NullInt64{}
	}
	if in.State != 0 && ppp.State != in.State {
		ppp.State = in.State
		ppp.LastStateChange = today()
	}
	assigned := parseDateOrNil(in.AssignedAt)
	if (in.CustomerID != 0 && !assigned.Valid) || in.Allocated {
		assigned = today()
	}
	connected := parseDateOrNil(in.ConnectedAt)
	if in.State == models.PPPConnected && !connected.Valid {
		connected = today()
	}
	ceaseReq := parseDateOrNil(in.CeaseRequestedAt)
	if in.State == models.PPPAwaitingCease && !ceaseReq.Valid {
		ceaseReq = today()
	}
	ceased := parseDateOrNil(in.CeasedAt)
	if in.State == models.PPPCeased && !ceased.Valid {
		ceased = today()
	}
	loa := ppp.LoaCode
	if in.CustomerID != 0 && (!ppp.LoaCode.Valid || ppp.LoaCode.String == "") {
		loa = db.NullStringFrom(auth.RandomString(25))
	} else if in.CustomerID == 0 {
		loa = db.NullString{}
	}
	if in.CustomerID == 0 {
		ppp.CustomerID = db.NullInt64{}
	} else {
		ppp.CustomerID = db.Int64From(in.CustomerID)
	}
	ppp.Notes = db.StringOrNull(support.Clean(in.Notes))
	ppp.AssignedAt, ppp.ConnectedAt, ppp.CeaseRequestedAt, ppp.CeasedAt = assigned, connected, ceaseReq, ceased
	ppp.InternalUse = in.InternalUse
	if in.Chargeable != 0 {
		ppp.Chargeable = in.Chargeable
	}
	ppp.ColoCircuitRef = db.StringOrNull(in.ColoCircuitRef)
	ppp.TicketRef = db.StringOrNull(in.TicketRef)
	ppp.PrivateNotes = db.StringOrNull(support.Clean(in.PrivateNotes))
	if in.OwnedBy != 0 {
		ppp.OwnedBy = in.OwnedBy
	}
	ppp.LoaCode = loa
	ppp.Description = db.StringOrNull(support.Clean(in.Description))
	ppp.ColoBillingRef = db.StringOrNull(in.ColoBillingRef)
	portBefore := h.rowAttrs(r.Context(), "patch_panel_port", ppp.ID)
	if err := h.App.Store.PatchPanels.UpdatePort(r.Context(), ppp); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "patch_panel_port", "PatchPanelPort", ppp.ID, portBefore)
	// Duplex pairing.
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	if in.Duplex && in.PartnerPort != 0 {
		partner, err := h.App.Store.PatchPanels.PortByID(r.Context(), in.PartnerPort)
		if err == nil && (!partner.DuplexMasterID.Valid || partner.DuplexMasterID.Int64 != ppp.ID) {
			for i := range slaves {
				h.resetPort(r, &slaves[i])
			}
			_ = h.App.Store.PatchPanels.SetDuplexMaster(r.Context(), partner.ID, ppp.ID)
		}
	} else {
		for i := range slaves {
			h.resetPort(r, &slaves[i])
		}
	}
	// Ceased → archive + reset.
	if ppp.State == models.PPPCeased {
		h.archivePort(r, ppp)
		h.resetPort(r, ppp)
		ppp.State = models.PPPAvailable
	}
	// Physical interface status.
	if in.Allocated && in.PIStatus > 0 && ppp.SwitchPort != nil && ppp.SwitchPort.PhysicalInterface != nil {
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE physicalinterface SET status = ? WHERE id = ?", in.PIStatus, ppp.SwitchPort.PhysicalInterface.ID)
	}
	h.App.Log.Info(fmt.Sprintf("Patch panel port [%d] updated by %s", ppp.ID, u.Username.String))
	v, _ := h.loadPatchPanelPort(r, ppp.ID)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "ppp": v}, false)
}

// archivePort mirrors PatchPanelPort::archive(): a history row for the port,
// rows for its slaves, and its public files moved to history files.
func (h *Handler) archivePort(r *http.Request, ppp *models.PatchPanelPort) *models.PatchPanelPortHistory {
	custName := ""
	var custID db.NullInt64
	if ppp.Customer != nil {
		custName = ppp.Customer.Name.String
		custID = db.Int64From(ppp.Customer.ID)
	}
	spName := ""
	if ppp.SwitchPort != nil {
		if _, sw, _, _, err := h.App.Store.Switches.PortWithHierarchy(r.Context(), ppp.SwitchPort.ID); err == nil && sw != nil {
			spName = sw.Name.String + "::" + ppp.SwitchPort.Name.String
		}
	}
	hist := &models.PatchPanelPortHistory{
		PatchPanelPortID: db.Int64From(ppp.ID), State: ppp.State, Notes: ppp.Notes, AssignedAt: ppp.AssignedAt, ConnectedAt: ppp.ConnectedAt,
		CeaseRequestedAt: ppp.CeaseRequestedAt, CeasedAt: ppp.CeasedAt, InternalUse: ppp.InternalUse, Chargeable: ppp.Chargeable,
		Customer: db.StringOrNull(custName), Switchport: db.StringOrNull(spName), Number: ppp.Number, ColoCircuitRef: ppp.ColoCircuitRef,
		TicketRef: ppp.TicketRef, PrivateNotes: ppp.PrivateNotes, OwnedBy: ppp.OwnedBy, Description: ppp.Description,
		ColoBillingRef: ppp.ColoBillingRef, CustID: custID,
	}
	if !hist.CeasedAt.Valid {
		hist.CeasedAt = today()
	}
	if err := h.App.Store.PatchPanels.CreateHistory(r.Context(), hist); err != nil {
		return nil
	}
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	for i := range slaves {
		sh := *hist
		sh.ID, sh.DuplexMasterID, sh.Number, sh.PatchPanelPortID = 0, db.Int64From(hist.ID), slaves[i].Number, db.Int64From(slaves[i].ID)
		_ = h.App.Store.PatchPanels.CreateHistory(r.Context(), &sh)
	}
	files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), ppp.ID)
	for i := range files {
		if files[i].IsPrivate {
			continue
		}
		_ = h.App.Store.PatchPanels.CreateHistoryFile(r.Context(), &models.PatchPanelPortHistoryFile{
			PatchPanelPortHistoryID: db.Int64From(hist.ID), Name: files[i].Name, Type: files[i].Type, UploadedAt: files[i].UploadedAt,
			UploadedBy: files[i].UploadedBy, Size: files[i].Size, IsPrivate: files[i].IsPrivate, StorageLocation: files[i].StorageLocation,
		})
		_ = h.App.Store.PatchPanels.DeletePortFile(r.Context(), files[i].ID)
	}
	return hist
}

// resetPort mirrors PatchPanelPort::reset() including slave resets.
func (h *Handler) resetPort(r *http.Request, ppp *models.PatchPanelPort) {
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	for i := range slaves {
		h.resetPort(r, &slaves[i])
		_ = h.App.Store.PatchPanels.SetDuplexMaster(r.Context(), slaves[i].ID, 0)
	}
	_ = h.App.Store.PatchPanels.ResetPort(r.Context(), ppp.ID)
}

// UIPatchPanelPortStatus is POST /api/v4/ui/patch-panel-ports/{id}/status/{status}
// (PortController@changeStatus).
func (h *Handler) UIPatchPanelPortStatus(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	status := paramInt(r, "status")
	if _, ok := models.PPPStates[int(status)]; !ok {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "The status is invalid."}, false)
		return
	}
	now := today()
	switch status {
	case models.PPPAvailable:
		if ppp.State == models.PPPPrewired {
			if ppp.DuplexMasterID.Valid {
				slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
				for i := range slaves {
					slaves[i].State = models.PPPAvailable
					_ = h.App.Store.PatchPanels.UpdatePort(r.Context(), &slaves[i])
					_ = h.App.Store.PatchPanels.SetDuplexMaster(r.Context(), slaves[i].ID, 0)
				}
			}
			ppp.SwitchPortID = db.NullInt64{}
		}
		ppp.State = models.PPPAvailable
	case models.PPPConnected:
		ppp.State, ppp.ConnectedAt = models.PPPConnected, now
	case models.PPPAwaitingCease:
		ppp.State, ppp.CeaseRequestedAt = models.PPPAwaitingCease, now
	case models.PPPCeased:
		ppp.State, ppp.CeasedAt = models.PPPCeased, now
	default:
		ppp.State = status
	}
	ppp.LastStateChange = now
	portBefore := h.rowAttrs(r.Context(), "patch_panel_port", ppp.ID)
	if err := h.App.Store.PatchPanels.UpdatePort(r.Context(), ppp); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "patch_panel_port", "PatchPanelPort", ppp.ID, portBefore)
	msg := map[string]any{"success": true, "state": ppp.State, "state_text": ppp.StateText()}
	if status == models.PPPCeased {
		if ppp.SwitchPort != nil {
			msg["info"] = "The patch panel port has been set to available again. Consider setting it as  prewired if the cable is still in place."
		}
		h.archivePort(r, ppp)
		h.resetPort(r, ppp)
	}
	h.App.Log.Info(fmt.Sprintf("Patch panel port [%d] set to %s by %s", ppp.ID, ppp.StateText(), u.Username.String))
	app.JSON(w, http.StatusOK, msg, false)
}

// UIPatchPanelPortNotes is POST /api/v4/ui/patch-panel-ports/{id}/notes (setNotes).
func (h *Handler) UIPatchPanelPortNotes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Notes          string `json:"notes"`
		PrivateNotes   string `json:"private_notes"`
		PIStatus       int64  `json:"pi_status"`
		ColoCircuitRef string `json:"colo_circuit_ref"`
	}
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	ppp.Notes = db.StringOrNull(support.Clean(in.Notes))
	ppp.PrivateNotes = db.StringOrNull(support.Clean(in.PrivateNotes))
	if in.ColoCircuitRef != "" {
		ppp.ColoCircuitRef = db.StringOrNull(support.Clean(in.ColoCircuitRef))
	}
	portBefore := h.rowAttrs(r.Context(), "patch_panel_port", ppp.ID)
	if err := h.App.Store.PatchPanels.UpdatePort(r.Context(), ppp); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "patch_panel_port", "PatchPanelPort", ppp.ID, portBefore)
	if in.PIStatus > 0 && ppp.SwitchPort != nil && ppp.SwitchPort.PhysicalInterface != nil {
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE physicalinterface SET status = ? WHERE id = ?", in.PIStatus, ppp.SwitchPort.PhysicalInterface.ID)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true}, false)
}

// UIPatchPanelPortMoveForm is GET /api/v4/ui/patch-panel-ports/{id}/move-form.
func (h *Handler) UIPatchPanelPortMoveForm(w http.ResponseWriter, r *http.Request) {
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var locID int64
	if ppp.PatchPanel != nil {
		locID, _ = h.App.Store.PatchPanels.PanelLocationID(r.Context(), ppp.PatchPanel.ID)
	}
	panels, _ := h.App.Store.PatchPanels.PanelsForLocationAndCable(r.Context(), locID, ppp.PatchPanel.CableType)
	out := make([]map[string]any, 0, len(panels))
	for _, p := range panels {
		ports, _ := h.App.Store.PatchPanels.PortsForPanel(r.Context(), p.ID)
		for _, po := range ports {
			out = append(out, map[string]any{"id": po.ID, "name": fmt.Sprintf("%s.%d", p.PortPrefix, po.Number), "panel": p.Name, "available": po.IsAvailableForUse(), "duplex": po.DuplexMasterID.Valid})
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"ppp": ppp, "targets": out}, false)
}

// UIPatchPanelPortMove is POST /api/v4/ui/patch-panel-ports/{id}/move (DangerActionsController@move).
func (h *Handler) UIPatchPanelPortMove(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in struct {
		PortID  int64 `json:"port_id"`
		SlaveID int64 `json:"slave_id"`
	}
	if err := decodeJSON(r, &in); err != nil || in.PortID == 0 {
		app.ValidationError(w, map[string][]string{"port_id": {"The port id field is required."}})
		return
	}
	dest, err := h.App.Store.PatchPanels.PortFull(r.Context(), in.PortID)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	var slave *models.PatchPanelPort
	if len(slaves) > 0 {
		destSlaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), dest.ID)
		if len(destSlaves) > 0 {
			slave = &destSlaves[0]
		} else {
			s, err := h.App.Store.PatchPanels.PortByID(r.Context(), in.SlaveID)
			if err != nil {
				app.ValidationError(w, map[string][]string{"slave_id": {"The slave id field is required."}})
				return
			}
			if s.DuplexMasterID.Valid {
				app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "The slave port is port of a duplex port. The slave port has to be a single port."}, false)
				return
			}
			slave = s
		}
		if slave == nil || !slave.IsAvailableForUse() {
			app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Source is duplex but no slave / free slave provided"}, false)
			return
		}
	}
	if !dest.IsAvailableForUse() {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Destination port is not available for use"}, false)
		return
	}
	// Move files to the destination port.
	files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), ppp.ID)
	for i := range files {
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port_file SET patch_panel_port_id = ? WHERE id = ?", dest.ID, files[i].ID)
	}
	hist := h.archivePort(r, ppp)
	// Copy the source's data onto the destination.
	srcName, srcPanel := ppp.Name(), ""
	if ppp.PatchPanel != nil {
		srcPanel = ppp.PatchPanel.Name
	}
	old := *ppp
	spid := ppp.SwitchPortID
	dest.SwitchPortID = spid
	dest.CustomerID, dest.State, dest.Notes, dest.AssignedAt, dest.ConnectedAt = old.CustomerID, old.State, old.Notes, old.AssignedAt, old.ConnectedAt
	dest.CeaseRequestedAt, dest.CeasedAt, dest.LastStateChange, dest.InternalUse, dest.Chargeable = old.CeaseRequestedAt, old.CeasedAt, old.LastStateChange, old.InternalUse, old.Chargeable
	dest.ColoCircuitRef, dest.TicketRef, dest.OwnedBy, dest.LoaCode, dest.Description = old.ColoCircuitRef, old.TicketRef, old.OwnedBy, old.LoaCode, old.Description
	dest.DuplexMasterID = db.NullInt64{}
	dest.PrivateNotes = db.NullStringFrom(fmt.Sprintf("### %s - IXP Manager\n\nMoved from %s/%s by %s on %s.\n\n%s",
		db.Now().Format("2006-01-02"), srcPanel, srcName, u.Username.String, db.Now().Format("2006-01-02"), old.PrivateNotes.String))
	portBefore := h.rowAttrs(r.Context(), "patch_panel_port", dest.ID)
	if err := h.App.Store.PatchPanels.UpdatePort(r.Context(), dest); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "patch_panel_port", "PatchPanelPort", dest.ID, portBefore)
	if slave != nil {
		_ = h.App.Store.PatchPanels.SetDuplexMaster(r.Context(), slave.ID, dest.ID)
	}
	h.resetPort(r, ppp)
	if hist != nil {
		destPanel := ""
		if dest.PatchPanel != nil {
			destPanel = dest.PatchPanel.Name
		}
		nFiles, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), dest.ID)
		see := ""
		if len(nFiles) > 0 {
			see = "See new port for files.\n\n"
		}
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port_history SET private_notes = ? WHERE id = ?",
			fmt.Sprintf("### %s - IXP Manager\n\nMoved to %s/%s by %s on %s.\n\n%s%s", db.Now().Format("2006-01-02"), destPanel, dest.Name(), u.Username.String, db.Now().Format("2006-01-02"), see, hist.PrivateNotes.String), hist.ID)
	}
	h.App.Log.Info(fmt.Sprintf("Patch panel port [%d] moved to [%d] by %s", ppp.ID, dest.ID, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Patch panel port moved.", "patch_panel_id": dest.PatchPanelID}, false)
}

// UIPatchPanelPortSplit is POST /api/v4/ui/patch-panel-ports/{id}/split.
func (h *Handler) UIPatchPanelPortSplit(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	if len(slaves) == 0 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This patch panel port does not have any slave port."}, false)
		return
	}
	for i := range slaves {
		slave := &slaves[i]
		slavePrefix := ""
		if slaveFull, _ := h.App.Store.PatchPanels.PortFull(r.Context(), slave.ID); slaveFull != nil && slaveFull.PatchPanel != nil {
			slavePrefix = slaveFull.PatchPanel.PortPrefix
		}
		ppp.PrivateNotes = db.NullStringFrom(fmt.Sprintf("### %s - %s\n\nThis port had a slave port: %s%d which was split by %s on %s.\n\n%s",
			db.Now().Format("2006-01-02"), u.Username.String, slavePrefix, slave.Number, u.Username.String, db.Now().Format("2006-01-02"), ppp.PrivateNotes.String))
		portBefore := h.rowAttrs(r.Context(), "patch_panel_port", ppp.ID)
		_ = h.App.Store.PatchPanels.UpdatePort(r.Context(), ppp)
		h.auditUpdate(r, "patch_panel_port", "PatchPanelPort", ppp.ID, portBefore)
		prefix := ""
		if ppp.PatchPanel != nil {
			prefix = ppp.PatchPanel.PortPrefix
		}
		h.resetPort(r, slave)
		_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port SET private_notes = ? WHERE id = ?",
			fmt.Sprintf("### %s - %s\n\nThis port was a duplex slave port with %s%d and was split by %s on %s.\n\n",
				db.Now().Format("2006-01-02"), u.Username.String, prefix, ppp.Number, u.Username.String, db.Now().Format("2006-01-02")), slave.ID)
	}
	h.App.Log.Info(fmt.Sprintf("Patch panel port [%d] split by %s", ppp.ID, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Patch Panel port splited."}, false)
}

// UIPatchPanelPortDelete is POST /api/v4/ui/patch-panel-ports/{id}/delete (remove()).
func (h *Handler) UIPatchPanelPortDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	panelID := ppp.PatchPanelID
	h.removePort(r, ppp, u.Username.String)
	h.App.Log.Info(fmt.Sprintf("Patch panel port [%d] deleted by %s", ppp.ID, u.Username.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Patch Panel port deleted.", "patch_panel_id": panelID}, false)
}

func (h *Handler) removePort(r *http.Request, ppp *models.PatchPanelPort, user string) {
	slaves, _ := h.App.Store.PatchPanels.DuplexSlaves(r.Context(), ppp.ID)
	for i := range slaves {
		h.removePort(r, &slaves[i], user)
	}
	hists, _ := h.App.Store.PatchPanels.HistoriesForPort(r.Context(), ppp.ID)
	for i := range hists {
		var linked []models.PatchPanelPortHistory
		_ = h.App.Store.DB().SelectContext(r.Context(), &linked, "SELECT * FROM patch_panel_port_history WHERE duplex_master_id = ?", hists[i].ID)
		for _, d := range linked {
			_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port_history SET duplex_master_id = NULL, private_notes = ? WHERE id = ?",
				fmt.Sprintf("### %s - IXP Manager \n\nHad a master port that was deleted by %s on %s\n\n%s", db.Now().Format("2006-01-02"), user, db.Now().Format("2006-01-02"), d.PrivateNotes.String), d.ID)
		}
		files, _ := h.App.Store.PatchPanels.HistoryFiles(r.Context(), hists[i].ID)
		for _, f := range files {
			_ = h.App.Store.PatchPanels.DeleteHistoryFile(r.Context(), f.ID)
			_ = os.Remove(filepath.Join(h.storageDir("ppp"), f.Path()))
		}
		_ = h.App.Store.PatchPanels.DeleteHistory(r.Context(), hists[i].ID)
	}
	files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), ppp.ID)
	for _, f := range files {
		_ = h.App.Store.PatchPanels.DeletePortFile(r.Context(), f.ID)
		_ = os.Remove(filepath.Join(h.storageDir("ppp"), f.Path()))
	}
	portBefore := h.rowAttrs(r.Context(), "patch_panel_port", ppp.ID)
	_ = h.App.Store.PatchPanels.DeletePort(r.Context(), ppp.ID)
	h.auditDelete(r, "PatchPanelPort", ppp.ID, portBefore)
}

// ---------------------------------------------------------------------------
// Port files (FileController) and history files (HistoryFileController)
// ---------------------------------------------------------------------------

// UIPatchPanelPortFileUpload is POST /api/v4/ui/patch-panel-ports/{id}/files (multipart "file").
func (h *Handler) UIPatchPanelPortFileUpload(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	ppp, err := h.App.Store.PatchPanels.PortFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	src, hdr, err := r.FormFile("file")
	if err != nil {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "You need to upload a file."}, false)
		return
	}
	defer src.Close()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d-%s", ppp.ID, hdr.Filename)))
	hash := hex.EncodeToString(sum[:])
	dir := filepath.Join(h.storageDir("ppp"), "ppp", hash[0:1], hash[1:2])
	path := filepath.Join(dir, hash)
	if _, err := os.Stat(path); err == nil {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This port already has a file with the same name."}, false)
		return
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Could not save file to storage location"}, false)
		return
	}
	size, err := io.Copy(dst, src)
	dst.Close()
	if err != nil {
		_ = os.Remove(path)
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Could not save file to storage location"}, false)
		return
	}
	typ, _ := h.mimeTypeFor(path, hdr.Filename)
	f := &models.PatchPanelPortFile{PatchPanelPortID: db.Int64From(ppp.ID), Name: hdr.Filename, Type: typ, UploadedAt: db.Time{Time: db.Now()}, UploadedBy: u.Username.String, Size: size, StorageLocation: hash}
	if err := h.App.Store.PatchPanels.CreatePortFile(r.Context(), f); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "patch_panel_port_file", "PatchPanelPortFile", f.ID)
	h.App.Log.Info(fmt.Sprintf("File [%d|%s] uploaded by %s for the patch panel port [%d|%s]", f.ID, f.Name, u.Username.String, ppp.ID, ppp.Name()))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "File uploaded.", "id": f.ID, "file": f}, false)
}

// mimeTypeFor mirrors Storage::mimeType(): content sniffing with the extension as a hint.
func (h *Handler) mimeTypeFor(path, name string) (string, error) {
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); ct != "" {
		return ct, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream", err
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	return http.DetectContentType(buf[:n]), nil
}

// UIPatchPanelPortFileDelete is POST /api/v4/ui/patch-panel-port-files/{id}/delete.
func (h *Handler) UIPatchPanelPortFileDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	f, err := h.App.Store.PatchPanels.PortFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	path := filepath.Join(h.storageDir("ppp"), f.Path())
	ok := false
	if _, err := os.Stat(path); err == nil {
		ok = os.Remove(path) == nil
		if ok {
			fileBefore := h.rowAttrs(r.Context(), "patch_panel_port_file", f.ID)
			_ = h.App.Store.PatchPanels.DeletePortFile(r.Context(), f.ID)
			h.auditDelete(r, "PatchPanelPortFile", f.ID, fileBefore)
		}
	}
	ppp, _ := h.App.Store.PatchPanels.PortByID(r.Context(), f.PatchPanelPortID.Or(0))
	if ppp != nil {
		h.App.Log.Info(fmt.Sprintf("File [%d|%s] deleted by %s for the patch panel port [%d|%s]", f.ID, f.Name, u.Username.String, ppp.ID, ppp.Name()))
	}
	msg, status := "Patch Panel Port File deleted.", http.StatusOK
	if !ok {
		msg, status = "Patch Panel Port File could not be deleted.", http.StatusUnprocessableEntity
	}
	app.JSON(w, status, map[string]any{"success": ok, "message": msg}, false)
}

// UIPatchPanelPortFilePrivacy is POST /api/v4/ui/patch-panel-port-files/{id}/toggle-privacy.
func (h *Handler) UIPatchPanelPortFilePrivacy(w http.ResponseWriter, r *http.Request) {
	f, err := h.App.Store.PatchPanels.PortFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	priv, err := h.App.Store.PatchPanels.TogglePortFilePrivacy(r.Context(), f.ID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "isPrivate": priv}, false)
}

// UIPatchPanelPortHistoryFileDelete is POST /api/v4/ui/patch-panel-port-history-files/{id}/delete.
func (h *Handler) UIPatchPanelPortHistoryFileDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	f, err := h.App.Store.PatchPanels.HistoryFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	path := filepath.Join(h.storageDir("ppp"), f.Path())
	ok := false
	if _, err := os.Stat(path); err == nil {
		ok = os.Remove(path) == nil
		if ok {
			_ = h.App.Store.PatchPanels.DeleteHistoryFile(r.Context(), f.ID)
		}
	}
	h.App.Log.Info(fmt.Sprintf("History file [%d|%s] deleted by %s", f.ID, f.Name, u.Username.String))
	msg := "Patch Panel Port History File deleted."
	if !ok {
		msg = "Patch Panel Port History File could not be deleted."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg}, false)
}

// UIPatchPanelPortHistoryFilePrivacy is POST /api/v4/ui/patch-panel-port-history-files/{id}/toggle-privacy.
func (h *Handler) UIPatchPanelPortHistoryFilePrivacy(w http.ResponseWriter, r *http.Request) {
	f, err := h.App.Store.PatchPanels.HistoryFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	priv, err := h.App.Store.PatchPanels.ToggleHistoryFilePrivacy(r.Context(), f.ID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "isPrivate": priv}, false)
}

// UIPatchPanelPortHistoryFileDownload is GET /api/v4/ui/patch-panel-port-history-files/{id}/download.
func (h *Handler) UIPatchPanelPortHistoryFileDownload(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	f, err := h.App.Store.PatchPanels.HistoryFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() {
		if !f.PatchPanelPortHistoryID.Valid {
			app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
			return
		}
		var custID db.NullInt64
		_ = h.App.Store.DB().GetContext(r.Context(), &custID, "SELECT cust_id FROM patch_panel_port_history WHERE id = ?", f.PatchPanelPortHistoryID.Int64)
		if !custID.Valid || custID.Int64 != u.CustID.Or(0) || f.IsPrivate {
			h.App.Log.Warn(fmt.Sprintf("%s tried to access a PPP history file with ID:%d but does not have permission", u.Username.String, f.ID))
			app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
			return
		}
	}
	if !serveStoredFile(w, r, filepath.Join(h.storageDir("ppp"), f.Path()), f.Name) {
		app.JSONAbort(w, r, http.StatusNotFound, "File not found.")
	}
}

// ---------------------------------------------------------------------------
// Customer-facing (PortController@view, FileController@download)
// ---------------------------------------------------------------------------

// UIPatchPanelPortView is GET /api/v4/ui/patch-panel-ports/{id}/view — the port
// as seen by a customer user (own ports only) or a superuser (with history).
func (h *Handler) UIPatchPanelPortView(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	v, err := h.loadPatchPanelPort(r, paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() && (v.Customer == nil || v.CustomerID.Or(0) != u.CustID.Or(0)) {
		app.JSONNotFound(w, r)
		return
	}
	out := map[string]any{"ppp": v, "states": models.PPPStates, "chargeables": models.Chargeables, "owned_by": models.OwnedByText}
	if u.IsSuperUser() {
		histories, _ := h.loadHistories(r, v.ID)
		out["histories"] = histories
	}
	// A customer user only sees public files.
	if !u.IsSuperUser() {
		pub := make([]models.PatchPanelPortFile, 0, len(v.Files))
		for _, f := range v.Files {
			if !f.IsPrivate {
				pub = append(pub, f)
			}
		}
		v.Files = pub
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIPatchPanelPortFileDownload is GET /api/v4/ui/patch-panel-port-files/{id}/download.
func (h *Handler) UIPatchPanelPortFileDownload(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	f, err := h.App.Store.PatchPanels.PortFileByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() {
		ppp, _ := h.App.Store.PatchPanels.PortByID(r.Context(), f.PatchPanelPortID.Or(0))
		if ppp == nil || !ppp.CustomerID.Valid || ppp.CustomerID.Int64 != u.CustID.Or(0) || f.IsPrivate {
			h.App.Log.Warn(fmt.Sprintf("%s tried to access a PPP file with ID:%d but does not have permission", u.Username.String, f.ID))
			app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
			return
		}
	}
	if !serveStoredFile(w, r, filepath.Join(h.storageDir("ppp"), f.Path()), f.Name) {
		app.JSONAbort(w, r, http.StatusNotFound, "File not found.")
	}
}

// UIPatchPanelLoa is GET /api/v4/ui/patch-panel-ports/{id}/loa[?download=1] —
// the LoA PDF/HTML for a port (LoaController). Rendered as HTML; ?download=1
// forces an attachment.
func (h *Handler) UIPatchPanelLoa(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	v, err := h.loadPatchPanelPort(r, paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() && (v.Customer == nil || v.CustomerID.Or(0) != u.CustID.Or(0)) {
		app.JSONNotFound(w, r)
		return
	}
	if !v.LoaCode.Valid || v.LoaCode.String == "" {
		app.JSONAbort(w, r, http.StatusNotFound, "No LoA code for this port.")
		return
	}
	cust := ""
	if v.Customer != nil {
		cust = v.Customer.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)
	}
	locName, cabName := "", ""
	if v.Location != nil {
		locName = v.Location.Name.String
	}
	if v.Cabinet != nil {
		cabName = v.Cabinet.Name.String
	}
	html := fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Letter of Authority %s</title>
<style>body{font-family:Helvetica,Arial,sans-serif;margin:3em;color:#222}h1{font-size:1.4em}table{border-collapse:collapse;margin-top:1em}td{padding:.3em .8em .3em 0;vertical-align:top}td:first-child{font-weight:bold;white-space:nowrap}</style></head>
<body><h1>Letter of Authority &mdash; Cross Connect</h1>
<p>%s authorises the colocation provider (<strong>%s</strong>, <strong>%s</strong>) to connect the following port on their behalf:</p>
<table>
<tr><td>Customer</td><td>%s</td></tr>
<tr><td>Facility / Cabinet</td><td>%s / %s</td></tr>
<tr><td>Patch Panel Port</td><td>%s</td></tr>
<tr><td>Switch Port</td><td>%s</td></tr>
<tr><td>Circuit Reference</td><td>%s</td></tr>
<tr><td>LoA Code</td><td><strong>%s</strong></td></tr>
<tr><td>Date</td><td>%s</td></tr>
</table>
<p>Please quote the LoA code in any correspondence about this cross connect.</p>
</body></html>`,
		htmlEscape(v.Name), htmlEscape(cust), htmlEscape(locName), htmlEscape(cabName), htmlEscape(cust), htmlEscape(locName), htmlEscape(cabName),
		htmlEscape(v.Name), htmlEscape(switchPortName(v)), htmlEscape(v.ColoCircuitRef.String), htmlEscape(v.LoaCode.String), db.Now().Format("2006-01-02"))
	if app.Truthy(r.URL.Query().Get("download")) {
		w.Header().Set("Content-Disposition", `attachment; filename="loa-`+v.LoaCode.String+`.html"`)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(html))
}

func switchPortName(v *patchPanelPortView) string {
	if v.SwitchPort == nil {
		return ""
	}
	if v.Switcher != nil {
		return v.Switcher.Name.String + "::" + v.SwitchPort.Name.String
	}
	return v.SwitchPort.Name.String
}

// ---------------------------------------------------------------------------
// Per-customer patch panel file listings (DocstoreCustomer\DirectoryController)
// ---------------------------------------------------------------------------

type customerPPPFileRow struct {
	models.PatchPanelPortFile
	PortName   string `json:"port_name"`
	PortID     int64  `json:"port_id"`
	Number     int64  `json:"number"`
	Prefix     string `json:"prefix"`
	State      int64  `json:"state"`
	StateText  string `json:"state_text"`
	CircuitRef string `json:"circuit_ref"`
}

// customerPatchPanelPortFiles lists a customer's port files (public only
// unless includePrivate), each decorated with its port.
func (h *Handler) customerPatchPanelPortFiles(r *http.Request, custID int64, includePrivate bool) ([]customerPPPFileRow, error) {
	ports, err := h.App.Store.PatchPanels.PortsForCustomer(r.Context(), custID)
	if err != nil {
		return nil, err
	}
	out := []customerPPPFileRow{}
	for i := range ports {
		full, _ := h.App.Store.PatchPanels.PortFull(r.Context(), ports[i].ID)
		files, _ := h.App.Store.PatchPanels.PortFiles(r.Context(), ports[i].ID)
		for _, f := range files {
			if f.IsPrivate && !includePrivate {
				continue
			}
			row := customerPPPFileRow{PatchPanelPortFile: f, PortName: fmt.Sprintf("%d", ports[i].Number), PortID: ports[i].ID, Number: ports[i].Number, State: ports[i].State, StateText: ports[i].StateText(), CircuitRef: ports[i].ColoCircuitRef.String}
			if full != nil {
				row.PortName = full.Name()
				if full.PatchPanel != nil {
					row.Prefix = full.PatchPanel.PortPrefix
				}
			}
			out = append(out, row)
		}
	}
	return out, nil
}

type customerPPPHistoryFileRow struct {
	models.PatchPanelPortHistoryFile
	HistoryID int64  `json:"history_id"`
	PortName  string `json:"port_name"`
	Number    int64  `json:"number"`
	CeasedAt  string `json:"ceased_at"`
}

// customerPatchPanelPortHistoryFiles lists a customer's history files.
func (h *Handler) customerPatchPanelPortHistoryFiles(r *http.Request, custID int64) ([]customerPPPHistoryFileRow, error) {
	hists, err := h.App.Store.PatchPanels.HistoriesForCustomer(r.Context(), custID)
	if err != nil {
		return nil, err
	}
	out := []customerPPPHistoryFileRow{}
	for i := range hists {
		files, _ := h.App.Store.PatchPanels.HistoryFiles(r.Context(), hists[i].ID)
		port, _ := h.App.Store.PatchPanels.PortFull(r.Context(), hists[i].PatchPanelPortID.Or(0))
		for _, f := range files {
			row := customerPPPHistoryFileRow{PatchPanelPortHistoryFile: f, HistoryID: hists[i].ID, Number: hists[i].Number, CeasedAt: hists[i].CeasedAt.Format("2006-01-02")}
			if port != nil {
				row.PortName = port.Name()
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func (h *Handler) customerHasPatchPanelPortHistoryFiles(r *http.Request, custID int64) (bool, error) {
	rows, err := h.customerPatchPanelPortHistoryFiles(r, custID)
	return len(rows) > 0, err
}

// UIDocstorecPPPFiles is GET /api/v4/ui/docstorec/{cust}/patch-panel-port-files.
func (h *Handler) UIDocstorecPPPFiles(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	cust, ok := h.docstorecCust(r)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() && u.CustID.Or(0) != cust.ID {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	files, err := h.customerPatchPanelPortFiles(r, cust.ID, u.IsSuperUser())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"cust": cust, "history": false, "files": files}, false)
}

// UIDocstorecPPPHistoryFiles is GET /api/v4/ui/docstorec/{cust}/patch-panel-port-history-files (superuser).
func (h *Handler) UIDocstorecPPPHistoryFiles(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	cust, ok := h.docstorecCust(r)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() {
		app.JSONAbort(w, r, http.StatusUnauthorized, "This action is unauthorized.")
		return
	}
	files, err := h.customerPatchPanelPortHistoryFiles(r, cust.ID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"cust": cust, "history": true, "files": files}, false)
}

// ---------------------------------------------------------------------------
// Patch panel CRUD (PatchPanelController)
// ---------------------------------------------------------------------------

// panelForm is the StorePatchPanelRequest payload.
type panelForm struct {
	Name                string `json:"name"`
	ColoReference       string `json:"colo_reference"`
	CabinetID           int64  `json:"cabinet_id"`
	CableType           int64  `json:"cable_type"`
	ConnectorType       int64  `json:"connector_type"`
	InstallationDate    string `json:"installation_date"`
	PortPrefix          string `json:"port_prefix"`
	UPosition           int64  `json:"u_position"`
	ColoPPType          int64  `json:"colo_pp_type"`
	MountedAt           int64  `json:"mounted_at"`
	LocationNotes       string `json:"location_notes"`
	Chargeable          int64  `json:"chargeable"`
	NumberOfPorts       int64  `json:"numberOfPorts"`
	Active              bool   `json:"active"`
	CreatePortsAsDuplex bool   `json:"create_ports_as_duplex"`
	InitialPortState    int64  `json:"initial_port_state"`
}

func (h *Handler) validatePanelForm(in *panelForm, errs map[string][]string) {
	if strings.TrimSpace(in.Name) == "" {
		errs["name"] = []string{"The name field is required."}
	} else if len(in.Name) > 255 {
		errs["name"] = []string{"The name may not be greater than 255 characters."}
	}
	if strings.TrimSpace(in.ColoReference) == "" {
		errs["colo_reference"] = []string{"The colo reference field is required."}
	}
	if in.CabinetID == 0 {
		errs["cabinet_id"] = []string{"The cabinet id field is required."}
	}
	if in.CableType == 0 {
		errs["cable_type"] = []string{"The cable type field is required."}
	}
	if in.ConnectorType == 0 {
		errs["connector_type"] = []string{"The connector type field is required."}
	}
	if in.MountedAt != 0 {
		if _, ok := models.MountedAtOptions[int(in.MountedAt)]; !ok {
			errs["mounted_at"] = []string{"The selected mounted at is invalid."}
		}
	}
	if in.InitialPortState != 0 {
		if !support.Contains(models.PPPInitialPortStates, int(in.InitialPortState)) {
			errs["initial_port_state"] = []string{"The selected initial port state is invalid."}
		}
	}
}

// UIPatchPanelForm is GET /api/v4/ui/patch-panels/form — cabinets and option lists.
func (h *Handler) UIPatchPanelForm(w http.ResponseWriter, r *http.Request) {
	cabs, _ := h.App.Store.PatchPanels.Cabinets(r.Context())
	if cabs == nil {
		cabs = []models.Cabinet{}
	}
	out := map[string]any{
		"cabinets": cabs, "cable_types": models.CableTypes, "connector_types": models.ConnectorTypes,
		"mounted_at": models.MountedAtOptions, "colo_pp_types": map[int]string{models.ColoPPTypeSimplex: "Simplex", models.ColoPPTypeDuplex: "Duplex"},
		"chargeables": models.Chargeables, "initial_port_states": models.PPPInitialPortStates, "states": models.PPPStates,
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIPatchPanelDetail is GET /api/v4/ui/patch-panels/{id}.
func (h *Handler) UIPatchPanelDetail(w http.ResponseWriter, r *http.Request) {
	p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	ports, _ := h.App.Store.PatchPanels.PortsForPanel(r.Context(), p.ID)
	if ports == nil {
		ports = []models.PatchPanelPort{}
	}
	total, avail, _ := h.App.Store.PatchPanels.PanelPortCounts(r.Context(), p.ID)
	cabs, _ := h.App.Store.PatchPanels.Cabinets(r.Context())
	type panelView struct {
		models.PatchPanel
		CabinetName  string `json:"cabinet_name"`
		LocationName string `json:"location_name"`
	}
	pv := panelView{PatchPanel: *p}
	if p.Cabinet != nil {
		pv.CabinetName = p.Cabinet.Name.String
		if p.Cabinet.Location != nil {
			pv.LocationName = p.Cabinet.Location.Name.String
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"pp": pv, "ports": ports, "total_ports": total, "available_ports": avail, "cabinets": cabs,
		"cable_types": models.CableTypes, "connector_types": models.ConnectorTypes, "mounted_at": models.MountedAtOptions,
		"colo_pp_types": map[int]string{models.ColoPPTypeSimplex: "Simplex", models.ColoPPTypeDuplex: "Duplex"}, "chargeables": models.Chargeables, "states": models.PPPStates,
	}, false)
}

// UIPatchPanelStore is POST /api/v4/ui/patch-panels (create) and
// POST /api/v4/ui/patch-panels/{id} (update).
func (h *Handler) UIPatchPanelStore(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	var in panelForm
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	errs := map[string][]string{}
	h.validatePanelForm(&in, errs)
	if in.NumberOfPorts < 0 {
		errs["numberOfPorts"] = []string{"The number of ports must be at least 0."}
	}
	if len(errs) > 0 {
		app.ValidationError(w, errs)
		return
	}
	id := paramInt(r, "id")
	instDate := db.Date{}
	if t, err := db.ParseDate(in.InstallationDate); err == nil {
		instDate = db.Date{Time: t, Valid: true}
	}
	if id == 0 {
		p := &models.PatchPanel{
			Name: in.Name, ColoReference: in.ColoReference, CabinetID: db.Int64From(in.CabinetID), CableType: in.CableType, ConnectorType: in.ConnectorType,
			InstallationDate: instDate, PortPrefix: in.PortPrefix, Active: in.Active, ColoPPType: in.ColoPPType, Chargeable: db.Int64OrNull(in.Chargeable),
			LocationNotes: support.Clean(in.LocationNotes), UPosition: db.Int64OrNull(in.UPosition), MountedAt: db.Int64OrNull(in.MountedAt),
		}
		if p.Chargeable.Int64 == 0 && p.Chargeable.Valid {
			p.Chargeable = db.NullInt64{}
		}
		if err := h.App.Store.PatchPanels.CreatePanel(r.Context(), p); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditCreate(r, "patch_panel", "PatchPanel", p.ID)
		if err := h.App.Store.PatchPanels.CreatePanelPorts(r.Context(), p.ID, int(in.NumberOfPorts), p.Chargeable.Or(0)); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		state := in.InitialPortState
		if state == 0 {
			state = models.PPPAvailable
		}
		_, _ = h.App.Store.PatchPanels.SetUnusedPortsStateScoped(r.Context(), p.ID, int(state), nil, nil)
		if in.CreatePortsAsDuplex {
			_, _ = h.App.Store.PatchPanels.PairUnusedPortsAsDuplex(r.Context(), p.ID)
		}
		h.App.Log.Info(fmt.Sprintf("Patch panel [%d|%s] created by %s", p.ID, p.Name, u.Username.String))
		id = p.ID
	} else {
		p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), id)
		if err != nil {
			app.JSONNotFound(w, r)
			return
		}
		if p.Active != in.Active {
			total, avail, _ := h.App.Store.PatchPanels.PanelPortCounts(r.Context(), p.ID)
			if total != avail {
				status := "inactive"
				if in.Active {
					status = "active"
				}
				app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "To make a patch panel " + status + ", all ports must be available for use."}, false)
				return
			}
		}
		p.Name, p.ColoReference, p.CabinetID, p.CableType, p.ConnectorType = in.Name, in.ColoReference, db.Int64From(in.CabinetID), in.CableType, in.ConnectorType
		p.InstallationDate, p.PortPrefix, p.Active, p.ColoPPType = instDate, in.PortPrefix, in.Active, in.ColoPPType
		p.Chargeable, p.LocationNotes, p.UPosition, p.MountedAt = db.Int64OrNull(in.Chargeable), support.Clean(in.LocationNotes), db.Int64OrNull(in.UPosition), db.Int64OrNull(in.MountedAt)
		panelBefore := h.rowAttrs(r.Context(), "patch_panel", p.ID)
		if err := h.App.Store.PatchPanels.UpdatePanel(r.Context(), p); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.auditUpdate(r, "patch_panel", "PatchPanel", p.ID, panelBefore)
		if in.NumberOfPorts > 0 {
			if err := h.App.Store.PatchPanels.CreatePanelPorts(r.Context(), p.ID, int(in.NumberOfPorts), p.Chargeable.Or(0)); err != nil {
				app.JSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		h.App.Log.Info(fmt.Sprintf("Patch panel [%d|%s] updated by %s", p.ID, p.Name, u.Username.String))
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "id": id}, false)
}

// UIPatchPanelStatus is POST /api/v4/ui/patch-panels/{id}/status (changeStatus).
func (h *Handler) UIPatchPanelStatus(w http.ResponseWriter, r *http.Request) {
	p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var in struct {
		Active bool `json:"active"`
	}
	if err := decodeJSON(r, &in); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	total, avail, _ := h.App.Store.PatchPanels.PanelPortCounts(r.Context(), p.ID)
	status := "inactive"
	if in.Active {
		status = "active"
	}
	if total != avail {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "To make a patch panel " + status + ", all ports must be available for use."}, false)
		return
	}
	p.Active = in.Active
	panelBefore := h.rowAttrs(r.Context(), "patch_panel", p.ID)
	_ = h.App.Store.PatchPanels.UpdatePanel(r.Context(), p)
	h.auditUpdate(r, "patch_panel", "PatchPanel", p.ID, panelBefore)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "The patch panel has been marked as " + status}, false)
}

// UIPatchPanelUnusedPortsState is POST /api/v4/ui/patch-panels/{id}/unused-ports/{scope}/{state}.
func (h *Handler) UIPatchPanelUnusedPortsState(w http.ResponseWriter, r *http.Request) {
	p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	scope := urlParam(r, "scope")
	state := paramInt(r, "state")
	if !support.Contains(models.PPPInitialPortStates, int(state)) {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "The port state is invalid."}, false)
		return
	}
	var include, exclude []int
	description := ""
	switch scope {
	case "all":
		exclude, description = []int{models.PPPBroken}, "unused"
	case "reserved":
		include, description = []int{models.PPPReserved}, "unused reserved"
	case "unreserved":
		exclude, description = []int{models.PPPReserved, models.PPPBroken}, "unused unreserved"
	default:
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "The unused port scope is invalid."}, false)
		return
	}
	n, err := h.App.Store.PatchPanels.SetUnusedPortsStateScoped(r.Context(), p.ID, int(state), include, exclude)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "updated": n, "message": fmt.Sprintf("%d %s port(s) set to %s.", n, description, models.PPPStates[int(state)])}, false)
}

// UIPatchPanelUnusedPortsDuplex is POST /api/v4/ui/patch-panels/{id}/unused-ports/duplex/{mode}.
func (h *Handler) UIPatchPanelUnusedPortsDuplex(w http.ResponseWriter, r *http.Request) {
	p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	mode := urlParam(r, "mode")
	var n int64
	var msg string
	switch mode {
	case "duplex":
		n, err = h.App.Store.PatchPanels.PairUnusedPortsAsDuplex(r.Context(), p.ID)
		msg = fmt.Sprintf("%d unused port pair(s) set as duplex.", n)
	case "simplex":
		n, err = h.App.Store.PatchPanels.SetUnusedPortsAsSimplex(r.Context(), p.ID)
		msg = fmt.Sprintf("%d unused port pair(s) set as simplex.", n)
	default:
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "The duplex mode is invalid."}, false)
		return
	}
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "updated": n, "message": msg}, false)
}

// UIPatchPanelExpunge is GET /api/v4/ui/patch-panels/{id}/expunge (counts) and
// POST (doExpunge).
func (h *Handler) UIPatchPanelExpunge(w http.ResponseWriter, r *http.Request) {
	p, err := h.App.Store.PatchPanels.PanelByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if p.Active {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": p.Name + " is active and cannot be expunged."}, false)
		return
	}
	if r.Method == http.MethodGet {
		c, _ := h.App.Store.PatchPanels.PanelExpungeStats(r.Context(), p.ID)
		app.JSON(w, http.StatusOK, map[string]any{"pp": p, "stats": c}, false)
		return
	}
	// Reset foreign keys before deleting.
	_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port_history SET duplex_master_id = NULL WHERE patch_panel_port_id IN (SELECT id FROM patch_panel_port WHERE patch_panel_id = ?)", p.ID)
	_, _ = h.App.Store.DB().ExecContext(r.Context(), "UPDATE patch_panel_port SET duplex_master_id = NULL WHERE patch_panel_id = ?", p.ID)
	locs, _ := h.App.Store.PatchPanels.PanelFileLocations(r.Context(), p.ID)
	c, err := h.App.Store.PatchPanels.ExpungePanel(r.Context(), p.ID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	failed := 0
	for _, loc := range locs {
		pf := models.PatchPanelPortFile{StorageLocation: loc}
		if err := os.Remove(filepath.Join(h.storageDir("ppp"), pf.Path())); err != nil && !os.IsNotExist(err) {
			failed++
		}
	}
	h.App.Log.Info(fmt.Sprintf("Expunged patch panel %s - with %d ports, %d port files, %d port histories, and %d port history files", p.Name, c.Ports, c.Files, c.Histories, c.HistoryFiles))
	msg := "The patch panel has been expunged."
	if failed > 0 {
		msg = "Some errors occurred while deleting files from the filesystem. See application logs for details."
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "stats": c}, false)
}
