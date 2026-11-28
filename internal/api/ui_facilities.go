package api

import (
	"net/http"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/models"
)

// Lists for the facilities entities that have joined columns (console servers,
// console server connections, colocated customer equipment). Writes go through
// the generic entitySpecs in ui_crud.go.

// UIConsoleServers is GET /api/v4/ui/console-servers (ConsoleServerController::listGetData).
func (h *Handler) UIConsoleServers(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.ConsoleServer
		VendorID       int64  `db:"vendorid" json:"vendor_id"`
		Vendor         string `db:"vendor" json:"vendor"`
		CabinetID      int64  `db:"cabinetid" json:"cabinet_id"`
		Cabinet        string `db:"cabinet" json:"cabinet"`
		LocationID     int64  `db:"locationid" json:"location_id"`
		Facility       string `db:"facility" json:"facility"`
		NumConnections int64  `db:"num_connections" json:"num_connections"`
	}
	out := []row{}
	err := h.App.DB.SelectContext(r.Context(), &out, `SELECT cs.*, COALESCE(v.id,0) AS vendorid, COALESCE(v.name,'') AS vendor,
		COALESCE(c.id,0) AS cabinetid, COALESCE(c.name,'') AS cabinet, COALESCE(l.id,0) AS locationid, COALESCE(l.shortname,'') AS facility,
		COUNT(DISTINCT csc.id) AS num_connections
		FROM console_server cs
		LEFT JOIN consoleserverconnection csc ON csc.console_server_id = cs.id
		LEFT JOIN cabinet c ON c.id = cs.cabinet_id
		LEFT JOIN location l ON l.id = c.locationid
		LEFT JOIN vendor v ON v.id = cs.vendor_id
		GROUP BY cs.id ORDER BY cs.id`)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIConsoleServerConnections is GET /api/v4/ui/console-server-connections[?cs=ID]
// (ConsoleServerConnectionController::list / listPort).
func (h *Handler) UIConsoleServerConnections(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.ConsoleServerConnection
		Customer      string `db:"customer" json:"customer"`
		ConsoleServer string `db:"console_server" json:"console_server"`
	}
	out := []row{}
	q := `SELECT csc.*, COALESCE(c.name,'') AS customer, COALESCE(cs.name,'') AS console_server
		FROM consoleserverconnection csc
		LEFT JOIN cust c ON c.id = csc.custid
		LEFT JOIN console_server cs ON cs.id = csc.console_server_id`
	args := []any{}
	if cs := app.Atoi64(r.URL.Query().Get("cs")); cs > 0 {
		q += " WHERE csc.console_server_id = ?"
		args = append(args, cs)
	}
	q += " ORDER BY cs.name, (csc.port + 0), csc.port, csc.id"
	if err := h.App.DB.SelectContext(r.Context(), &out, q, args...); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UICustKit is GET /api/v4/ui/cust-kit (CustKitController::listGetData).
func (h *Handler) UICustKit(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.CustomerEquipment
		Customer string `db:"customer" json:"customer"`
		Cabinet  string `db:"cabinet" json:"cabinet"`
	}
	out := []row{}
	if err := h.App.DB.SelectContext(r.Context(), &out, `SELECT ck.*, COALESCE(c.name,'') AS customer, COALESCE(cb.name,'') AS cabinet
		FROM custkit ck LEFT JOIN cabinet cb ON cb.id = ck.cabinetid LEFT JOIN cust c ON c.id = ck.custid ORDER BY ck.name`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UISelectOptions is GET /api/v4/ui/options/{name}: option lists for form
// selects that are not plain entity rows (e.g. racks with colocation).
func (h *Handler) UISelectOptions(w http.ResponseWriter, r *http.Request) {
	type opt struct {
		ID   int64  `db:"id" json:"id"`
		Name string `db:"name" json:"name"`
	}
	var out []opt
	var err error
	switch strings.ToLower(urlParam(r, "name")) {
	case "cabinets":
		// Cabinet::selectRaw("id, concat(name, ' [', colocation, ']') AS name")
		err = h.App.DB.SelectContext(r.Context(), &out, "SELECT id, CONCAT(name, ' [', COALESCE(colocation,''), ']') AS name FROM cabinet ORDER BY name")
	case "vendors":
		err = h.App.DB.SelectContext(r.Context(), &out, "SELECT id, name FROM vendor ORDER BY name")
	case "customers":
		err = h.App.DB.SelectContext(r.Context(), &out, "SELECT id, name FROM cust ORDER BY name")
	case "console-servers":
		err = h.App.DB.SelectContext(r.Context(), &out, "SELECT id, name FROM console_server ORDER BY name")
	default:
		app.JSONNotFound(w, r)
		return
	}
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if out == nil {
		out = []opt{}
	}
	app.JSON(w, http.StatusOK, out, false)
}
