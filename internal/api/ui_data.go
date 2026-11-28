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
// UI data API — JSON endpoints consumed by the SPA (Go-only). Mounted under
// /api/v4/ui with session/API-key auth; superuser-only for admin data.
// ---------------------------------------------------------------------------

// listParams captures the common list query parameters.
type listParams struct {
	Q       string // free-text filter
	Page    int
	PerPage int
}

func listParamsFrom(r *http.Request) listParams {
	p := listParams{Q: strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), Page: app.Atoi(r.URL.Query().Get("page")), PerPage: app.Atoi(r.URL.Query().Get("per_page"))}
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PerPage < 1 || p.PerPage > 1000 {
		p.PerPage = 500
	}
	return p
}

func match(q string, fields ...string) bool {
	if q == "" {
		return true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// UILocations is GET /api/v4/ui/locations.
func (h *Handler) UILocations(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Infra.Locations(r.Context())
	if rows == nil {
		rows = []models.Location{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UICabinets is GET /api/v4/ui/cabinets.
func (h *Handler) UICabinets(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Infra.Cabinets(r.Context())
	if rows == nil {
		rows = []models.Cabinet{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UIVendors is GET /api/v4/ui/vendors.
func (h *Handler) UIVendors(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Infra.Vendors(r.Context())
	if rows == nil {
		rows = []models.Vendor{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UIInfrastructures is GET /api/v4/ui/infrastructures.
func (h *Handler) UIInfrastructures(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Infra.Infrastructures(r.Context())
	if rows == nil {
		rows = []models.Infrastructure{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UIVlans is GET /api/v4/ui/vlans (with infrastructure).
func (h *Handler) UIVlans(w http.ResponseWriter, r *http.Request) {
	vlans, _ := h.App.Store.Interfaces.VlansAll(r.Context())
	type row struct {
		models.Vlan
		InfrastructureName string `json:"infrastructure_name"`
		Interfaces         int64  `json:"interfaces"`
		IPv4Used           int64  `json:"ipv4_used"`
		IPv6Used           int64  `json:"ipv6_used"`
	}
	out := []row{}
	for _, v := range vlans {
		rr := row{Vlan: v}
		if v.Infrastructure != nil {
			rr.InfrastructureName = v.Infrastructure.Name.String
		}
		_ = h.App.DB.GetContext(r.Context(), &rr.Interfaces, "SELECT COUNT(*) FROM vlaninterface WHERE vlanid = ?", v.ID)
		_ = h.App.DB.GetContext(r.Context(), &rr.IPv4Used, "SELECT COUNT(*) FROM vlaninterface vli JOIN ipv4address a ON vli.ipv4addressid = a.id WHERE vli.vlanid = ?", v.ID)
		_ = h.App.DB.GetContext(r.Context(), &rr.IPv6Used, "SELECT COUNT(*) FROM vlaninterface vli JOIN ipv6address a ON vli.ipv6addressid = a.id WHERE vli.vlanid = ?", v.ID)
		out = append(out, rr)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UISwitches is GET /api/v4/ui/switches (with cabinet/location/vendor, port counts).
func (h *Handler) UISwitches(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	infra := app.Atoi64(r.URL.Query().Get("infrastructure"))
	type swrow struct {
		models.Switcher
		VendorName         string `json:"vendor_name"`
		CabinetName        string `json:"cabinet_name"`
		LocationName       string `json:"location_name"`
		InfrastructureID   int64  `json:"infrastructure_id"`
		InfrastructureName string `json:"infrastructure_name"`
		Ports              int64  `json:"ports"`
		ActivePorts        int64  `json:"active_ports"`
	}
	out := []swrow{}
	for _, sh := range h.App.Store.Infra.AllSwitches(r.Context()) {
		s := sh.Switcher
		if infra != 0 && s.Infrastructure.Int64 != infra {
			continue
		}
		row := swrow{Switcher: s, InfrastructureID: s.Infrastructure.Int64}
		if s.Cabinet != nil {
			row.CabinetName = s.Cabinet.Name.String
			if s.Cabinet.Location != nil {
				row.LocationName = s.Cabinet.Location.Name.String
			}
		}
		if s.Vendor != nil {
			row.VendorName = s.Vendor.Name.String
		}
		if i, _ := h.App.Store.Infra.InfraByID(r.Context(), s.Infrastructure.Int64); i != nil {
			row.InfrastructureName = i.Name.String
		}
		_ = h.App.DB.GetContext(r.Context(), &row.Ports, "SELECT COUNT(*) FROM switchport WHERE switchid = ?", s.ID)
		_ = h.App.DB.GetContext(r.Context(), &row.ActivePorts, "SELECT COUNT(*) FROM switchport WHERE switchid = ? AND active = 1", s.ID)
		if !match(p.Q, s.Name.String, s.Hostname.String, row.VendorName, row.LocationName) {
			continue
		}
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIRouters is GET /api/v4/ui/routers.
func (h *Handler) UIRouters(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	routers, _ := h.App.Store.Routing.RoutersAll(r.Context())
	type rrow struct {
		models.Router
		VlanName     string `json:"vlan_name"`
		VlanTag      int64  `json:"vlan_tag"`
		TypeText     string `json:"type_text"`
		SoftwareText string `json:"software_text"`
		ProtocolText string `json:"protocol_text"`
		Updating     *bool  `json:"updating"`
	}
	out := []rrow{}
	for _, rt := range routers {
		row := rrow{Router: rt, TypeText: rt.TypeText(), SoftwareText: rt.SoftwareText(), ProtocolText: models.RouterProtocols[rt.ProtocolString()]}
		if rt.Vlan != nil {
			row.VlanName, row.VlanTag = rt.Vlan.Name.String, rt.Vlan.Number.Int64
		}
		row.Updating = routerIsUpdating(&rt)
		if !match(p.Q, rt.Handle, rt.Name, rt.Shortname) {
			continue
		}
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

func routerIsUpdating(rt *models.Router) *bool {
	if !rt.LastUpdateStarted.Valid && !rt.LastUpdated.Valid {
		return nil
	}
	if rt.LastUpdateStarted.Valid && !rt.LastUpdated.Valid {
		t := true
		return &t
	}
	f := rt.LastUpdated.Time.Unix() < rt.LastUpdateStarted.Time.Unix()
	return &f
}

// UICustomers is GET /api/v4/ui/customers.
func (h *Handler) UICustomers(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	status := app.Atoi64(r.URL.Query().Get("status"))
	typ := app.Atoi64(r.URL.Query().Get("type"))
	var custs []models.Customer
	var err error
	switch {
	case r.URL.Query().Get("scope") == "current":
		custs, err = h.App.Store.Customers.CurrentActive(r.Context(), store.CurrentActiveOptions{})
	case r.URL.Query().Get("scope") == "connected":
		cc, e := h.App.Store.Customers.GetConnected(r.Context(), false)
		err = e
		for _, c := range cc {
			custs = append(custs, c.Customer)
		}
	default:
		custs, err = h.App.Store.Customers.ListAll(r.Context())
	}
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type crow struct {
		models.Customer
		StatusText    string `json:"status_text"`
		TypeText      string `json:"type_text"`
		Formatted     string `json:"formatted_name"`
		Reseller      string `json:"reseller_name"`
		VIs           int64  `json:"virtual_interfaces"`
		PIs           int64  `json:"physical_interfaces"`
		VLIs          int64  `json:"vlan_interfaces"`
		Users         int64  `json:"users"`
		RSClient      bool   `json:"rs_client"`
		IrrdbFiltered bool   `json:"irrdb_filtered"`
	}
	out := []crow{}
	for _, c := range custs {
		if status != 0 && c.Status.Int64 != status {
			continue
		}
		if typ != 0 && c.Type.Int64 != typ {
			continue
		}
		if !match(p.Q, c.Name.String, c.Shortname.String, c.AbbreviatedName.String, fmt.Sprint(c.ASN())) {
			continue
		}
		row := crow{Customer: c, StatusText: c.StatusText(), TypeText: c.TypeText(), Formatted: c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)}
		if c.Reseller.Valid {
			if rc, _ := h.App.Store.Customers.GetByID(r.Context(), c.Reseller.Int64); rc != nil {
				row.Reseller = rc.Name.String
			}
		}
		_ = h.App.DB.GetContext(r.Context(), &row.VIs, "SELECT COUNT(*) FROM virtualinterface WHERE custid = ?", c.ID)
		_ = h.App.DB.GetContext(r.Context(), &row.PIs, "SELECT COUNT(*) FROM physicalinterface pi JOIN virtualinterface vi ON pi.virtualinterfaceid = vi.id WHERE vi.custid = ?", c.ID)
		_ = h.App.DB.GetContext(r.Context(), &row.VLIs, "SELECT COUNT(*) FROM vlaninterface vli JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id WHERE vi.custid = ?", c.ID)
		_ = h.App.DB.GetContext(r.Context(), &row.Users, "SELECT COUNT(*) FROM customer_to_users WHERE customer_id = ?", c.ID)
		row.RSClient, _ = h.App.Store.Customers.RouteServerClient(r.Context(), c.ID, 0)
		row.IrrdbFiltered, _ = h.App.Store.Customers.IRRDBFiltered(r.Context(), c.ID)
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UICustomer is GET /api/v4/ui/customers/{id} — the full record for the
// overview page (mirrors CustomerController@overview's data).
func (h *Handler) UICustomer(w http.ResponseWriter, r *http.Request) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	ctx := r.Context()
	type detail struct {
		models.Customer
		FormattedName      string                           `json:"formatted_name"`
		StatusText         string                           `json:"status_text"`
		TypeText           string                           `json:"type_text"`
		Billing            *models.CompanyBillingDetail     `json:"billing"`
		Registered         *models.CompanyRegisteredDetail  `json:"registered"`
		Reseller           *models.Customer                 `json:"reseller"`
		Resold             []models.Customer                `json:"resold"`
		IrrdbConfig        *models.IrrdbConfig              `json:"irrdb_config"`
		Tags               []models.CustomerTag             `json:"tags"`
		Contacts           []models.Contact                 `json:"contacts"`
		Notes              []models.CustomerNote            `json:"notes"`
		Users              []map[string]any                 `json:"users"`
		Interfaces         []store.VirtualInterfaceFull     `json:"-"`
		InterfacesJSON     []map[string]any                 `json:"interfaces"`
		Equipment          []models.CustomerEquipment       `json:"equipment"`
		ConsoleConnections []models.ConsoleServerConnection `json:"console_connections"`
		Peers              []models.PeeringManager          `json:"peers"`
		RouteServerFilters []models.RouteServerFilter       `json:"route_server_filters"`
		Logo               *models.Logo                     `json:"logo"`
		RSClient           bool                             `json:"rs_client"`
		IrrdbFiltered      bool                             `json:"irrdb_filtered"`
		FullyIrrdbFiltered bool                             `json:"fully_irrdb_filtered"`
		AS112Client        bool                             `json:"as112_client"`
		IPv4Enabled        bool                             `json:"ipv4_enabled"`
		IPv6Enabled        bool                             `json:"ipv6_enabled"`
		PrivateVlans       map[int64][]models.Customer      `json:"private_vlans"`
		BillingDetailsID   int64                            `json:"billing_details_id"`
		RegisteredDetailID int64                            `json:"registered_detail_id"`
	}
	d := detail{Customer: *c, FormattedName: c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat), StatusText: c.StatusText(), TypeText: c.TypeText(),
		BillingDetailsID: c.CompanyBillingDetailsID.Int64, RegisteredDetailID: c.CompanyRegisteredDetailID.Int64}
	if c.CompanyBillingDetailsID.Valid {
		d.Billing, _ = h.App.Store.Customers.BillingDetail(ctx, c.CompanyBillingDetailsID.Int64)
	}
	if c.CompanyRegisteredDetailID.Valid {
		d.Registered, _ = h.App.Store.Customers.RegisteredDetail(ctx, c.CompanyRegisteredDetailID.Int64)
	}
	if c.Reseller.Valid {
		d.Reseller, _ = h.App.Store.Customers.GetByID(ctx, c.Reseller.Int64)
	}
	d.Resold, _ = h.App.Store.Customers.ResoldCustomers(ctx, c.ID)
	if c.IrrdbID.Valid {
		d.IrrdbConfig, _ = h.App.Store.Irrdb.IrrdbConfigByID(ctx, c.IrrdbID.Int64)
	}
	d.Tags, _ = h.App.Store.Customers.TagsFor(ctx, c.ID)
	d.Contacts, _ = h.App.Store.Contacts.ContactsForCustomer(ctx, c.ID)
	_ = h.App.DB.SelectContext(ctx, &d.Notes, "SELECT * FROM cust_notes WHERE customer_id = ? ORDER BY id DESC", c.ID)
	d.Users = []map[string]any{}
	members, _ := h.App.Store.Users.MembershipsForCustomer(ctx, c.ID)
	for _, m := range members {
		u, err := h.App.Store.Users.GetByID(ctx, m.UserID)
		if err != nil {
			continue
		}
		d.Users = append(d.Users, map[string]any{"user": u, "privs": m.Privs, "privs_text": models.PrivilegesTextAll[int(m.Privs)], "last_login_date": m.LastLoginDate, "last_login_from": m.LastLoginFrom, "extra_attributes": m.ExtraAttributes, "id": m.ID})
	}
	if d.Users == nil {
		d.Users = []map[string]any{}
	}
	ifaces, _ := h.App.Store.Customers.InterfacesFor(ctx, c.ID)
	if ifaces == nil {
		ifaces = []store.VirtualInterfaceFull{}
	}
	d.Interfaces = ifaces
	d.Equipment, _ = h.App.Store.Infra.CustomerEquipments(ctx, c.ID)
	d.ConsoleConnections, _ = h.App.Store.Infra.ConsoleConnections(ctx, c.ID)
	_ = h.App.DB.SelectContext(ctx, &d.Peers, "SELECT * FROM peering_manager WHERE custid = ? ORDER BY id", c.ID)
	d.RouteServerFilters, _ = h.App.Store.Routing.RSFiltersForCustomerFull(ctx, c.ID, h.App.Store.Interfaces)
	_ = h.App.DB.GetContext(ctx, &d.Logo, "SELECT * FROM logos WHERE customer_id = ? LIMIT 1", c.ID)
	d.RSClient, _ = h.App.Store.Customers.RouteServerClient(ctx, c.ID, 0)
	d.IrrdbFiltered, _ = h.App.Store.Customers.IRRDBFiltered(ctx, c.ID)
	d.FullyIrrdbFiltered, _ = h.App.Store.Customers.FullyIRRDBFiltered(ctx, c.ID)
	d.AS112Client, _ = h.App.Store.Customers.IsAS112Client(ctx, c.ID)
	d.IPv4Enabled, _ = h.App.Store.Customers.IsIPvXEnabled(ctx, c.ID, 4)
	d.IPv6Enabled, _ = h.App.Store.Customers.IsIPvXEnabled(ctx, c.ID, 6)
	d.PrivateVlans, _ = h.App.Store.Customers.PrivateVlanDetails(ctx, c.ID)
	if d.Resold == nil {
		d.Resold = []models.Customer{}
	}
	if d.Tags == nil {
		d.Tags = []models.CustomerTag{}
	}
	if d.Contacts == nil {
		d.Contacts = []models.Contact{}
	}
	if d.Notes == nil {
		d.Notes = []models.CustomerNote{}
	}
	if d.Interfaces == nil {
		d.Interfaces = []store.VirtualInterfaceFull{}
	}
	d.InterfacesJSON = interfaceViews(ctx, h.App.Store, d.Interfaces)
	if d.Equipment == nil {
		d.Equipment = []models.CustomerEquipment{}
	}
	if d.ConsoleConnections == nil {
		d.ConsoleConnections = []models.ConsoleServerConnection{}
	}
	if d.Peers == nil {
		d.Peers = []models.PeeringManager{}
	}
	if d.RouteServerFilters == nil {
		d.RouteServerFilters = []models.RouteServerFilter{}
	}
	app.JSON(w, http.StatusOK, d, false)
}

// UIUsers is GET /api/v4/ui/users.
func (h *Handler) UIUsers(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	custID := app.Atoi64(r.URL.Query().Get("customer"))
	rows, _ := h.App.Store.Users.Search(r.Context(), "")
	if rows == nil {
		rows = []store.UserSearchRow{}
	}
	// Search("") matches everything via LIKE '%%'.
	type urow struct {
		store.UserSearchRow
		Disabled         bool          `json:"disabled"`
		AuthorisedMobile db.NullString `json:"authorisedMobile"`
		CustID           db.NullInt64  `json:"custid"`
		Creator          db.NullString `json:"creator"`
		CreatedAt        db.Time       `json:"created_at"`
		TwoFactorEnabled bool          `json:"two_factor_enabled"`
	}
	out := []urow{}
	members := map[int64]bool{}
	if custID != 0 {
		ms, _ := h.App.Store.Users.MembershipsForCustomer(r.Context(), custID)
		for _, m := range ms {
			members[m.UserID] = true
		}
	}
	for _, u := range rows {
		if custID != 0 && !members[u.ID] {
			continue
		}
		if !match(p.Q, u.Username.String, u.Email.String, u.Name.String) {
			continue
		}
		full, err := h.App.Store.Users.GetByID(r.Context(), u.ID)
		if err != nil {
			continue
		}
		row := urow{UserSearchRow: u, Disabled: full.IsDisabled(), AuthorisedMobile: full.AuthorisedMobile, CustID: full.CustID, Creator: full.Creator, CreatedAt: full.CreatedAt}
		if tf, err := h.App.Store.Users.TwoFA(r.Context(), full.ID); err == nil {
			row.TwoFactorEnabled = tf.Enabled
		}
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIVirtualInterfaces is GET /api/v4/ui/virtual-interfaces?customer=.
func (h *Handler) UIVirtualInterfaces(w http.ResponseWriter, r *http.Request) {
	custID := app.Atoi64(r.URL.Query().Get("customer"))
	orphaned := app.Truthy(r.URL.Query().Get("orphaned"))
	out := []store.VirtualInterfaceFull{}
	if custID != 0 {
		v, err := h.App.Store.Customers.InterfacesFor(r.Context(), custID)
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = v
	} else {
		custs, _ := h.App.Store.Customers.ListAll(r.Context())
		for _, c := range custs {
			v, _ := h.App.Store.Customers.InterfacesFor(r.Context(), c.ID)
			out = append(out, v...)
		}
	}
	if out == nil {
		out = []store.VirtualInterfaceFull{}
	}
	if orphaned {
		var keep []store.VirtualInterfaceFull
		for _, v := range out {
			if len(v.PhysicalInterfaces) == 0 {
				keep = append(keep, v)
			}
		}
		out = keep
	}
	if out == nil {
		out = []store.VirtualInterfaceFull{}
	}
	views := interfaceViews(r.Context(), h.App.Store, out)
	if views == nil {
		views = []map[string]any{}
	}
	app.JSON(w, http.StatusOK, views, false)
}

// UIPatchPanels is GET /api/v4/ui/patch-panels.
func (h *Handler) UIPatchPanels(w http.ResponseWriter, r *http.Request) {
	panels, _ := h.App.Store.PatchPanels.PanelsAll(r.Context())
	type prow struct {
		models.PatchPanel
		CabinetName       string `json:"cabinet_name"`
		LocationName      string `json:"location_name"`
		Ports             int64  `json:"ports"`
		Available         int64  `json:"available"`
		CableTypeText     string `json:"cable_type_text"`
		ConnectorTypeText string `json:"connector_type_text"`
	}
	out := []prow{}
	for _, p := range panels {
		row := prow{PatchPanel: p, CableTypeText: p.CableTypeText(), ConnectorTypeText: p.ConnectorTypeText()}
		if p.Cabinet != nil {
			row.CabinetName = p.Cabinet.Name.String
			if p.Cabinet.Location != nil {
				row.LocationName = p.Cabinet.Location.Name.String
			}
		}
		_ = h.App.DB.GetContext(r.Context(), &row.Ports, "SELECT COUNT(*) FROM patch_panel_port WHERE patch_panel_id = ?", p.ID)
		_ = h.App.DB.GetContext(r.Context(), &row.Available, "SELECT COUNT(*) FROM patch_panel_port WHERE patch_panel_id = ? AND customer_id IS NULL AND switch_port_id IS NULL", p.ID)
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIIrrdbConfigs is GET /api/v4/ui/irrdb-configs.
func (h *Handler) UIIrrdbConfigs(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Irrdb.IrrdbConfigs(r.Context())
	if rows == nil {
		rows = []models.IrrdbConfig{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UINetworkInfo is GET /api/v4/ui/network-info.
func (h *Handler) UINetworkInfo(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Infra.NetworkInfoAll(r.Context())
	type nrow struct {
		models.NetworkInfo
		VlanName string `json:"vlan_name"`
	}
	out := []nrow{}
	for _, n := range rows {
		row := nrow{NetworkInfo: n}
		if v, _ := h.App.Store.Interfaces.VlanByID(r.Context(), n.VlanID.Int64); v != nil {
			row.VlanName = v.Name.String
		}
		out = append(out, row)
	}
	app.JSON(w, http.StatusOK, out, false)
}

// UIContactGroups is GET /api/v4/ui/contact-groups.
func (h *Handler) UIContactGroups(w http.ResponseWriter, r *http.Request) {
	rows, _ := h.App.Store.Contacts.ContactGroups(r.Context())
	if rows == nil {
		rows = []models.ContactGroup{}
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UIDashboard is GET /api/v4/ui/dashboard — summary counts for the dashboards.
func (h *Handler) UIDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(r.Context())
	d := map[string]any{}
	if u != nil && u.IsSuperUser() {
		var customers, trafficking, connected, switches, vlans, users, routers, notes int64
		_ = h.App.DB.GetContext(ctx, &customers, "SELECT COUNT(*) FROM cust")
		_ = h.App.DB.GetContext(ctx, &trafficking, "SELECT COUNT(*) FROM cust WHERE "+models.CustScope(models.SQLCustCurrent, "cust")+" AND "+models.CustScope(models.SQLCustTrafficking, "cust")+" AND "+models.CustScope(models.SQLCustActive, "cust"))
		_ = h.App.DB.GetContext(ctx, &connected, "SELECT COUNT(DISTINCT c.id) FROM cust c JOIN virtualinterface vi ON vi.custid = c.id JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id WHERE "+models.CustScope(models.SQLCustCurrent, "c")+" AND pi.status = 1")
		_ = h.App.DB.GetContext(ctx, &switches, "SELECT COUNT(*) FROM switch WHERE active = 1")
		_ = h.App.DB.GetContext(ctx, &vlans, "SELECT COUNT(*) FROM vlan WHERE private = 0")
		_ = h.App.DB.GetContext(ctx, &users, "SELECT COUNT(*) FROM user WHERE disabled = 0")
		_ = h.App.DB.GetContext(ctx, &routers, "SELECT COUNT(*) FROM routers WHERE type = 1")
		_ = h.App.DB.GetContext(ctx, &notes, "SELECT COUNT(*) FROM cust_notes")
		// Router update health.
		var stale int64
		_ = h.App.DB.GetContext(ctx, &stale, "SELECT COUNT(*) FROM routers WHERE (last_updated IS NULL OR last_updated < NOW() - INTERVAL 1 DAY) AND pause_updates = 0")
		// Switch SNMP health.
		var neverPolled, stalePolled int64
		_ = h.App.DB.GetContext(ctx, &neverPolled, "SELECT COUNT(*) FROM switch WHERE active = 1 AND poll = 1 AND lastPolled IS NULL")
		_ = h.App.DB.GetContext(ctx, &stalePolled, "SELECT COUNT(*) FROM switch WHERE active = 1 AND poll = 1 AND lastPolled < NOW() - INTERVAL 10 MINUTE")
		// Members by type / status.
		byType := map[string]int64{}
		byStatus := map[string]int64{}
		// (rows may be nil when the request context is cancelled mid-flight — guard it)
		if rows, err := h.App.DB.QueryContext(ctx, "SELECT type, COUNT(*) FROM cust GROUP BY type"); err == nil {
			for rows.Next() {
				var t, n int64
				_ = rows.Scan(&t, &n)
				byType[models.CustTypesText[int(t)]] = n
			}
			rows.Close()
		}
		if rows2, err := h.App.DB.QueryContext(ctx, "SELECT status, COUNT(*) FROM cust GROUP BY status"); err == nil {
			for rows2.Next() {
				var s, n int64
				_ = rows2.Scan(&s, &n)
				byStatus[models.CustStatusText[int(s)]] = n
			}
			rows2.Close()
		}
		// Recent customers.
		recent := []models.Customer{}
		_ = h.App.DB.SelectContext(ctx, &recent, "SELECT * FROM cust ORDER BY id DESC LIMIT 8")
		d["admin"] = map[string]any{
			"customers": customers, "trafficking": trafficking, "connected": connected, "switches": switches, "vlans": vlans,
			"users": users, "routers": routers, "routers_stale": stale, "notes": notes,
			"switches_never_polled": neverPolled, "switches_stale": stalePolled,
			"customers_by_type": byType, "customers_by_status": byStatus, "recent_customers": recent,
		}
	}
	if u != nil {
		cust, _ := h.App.Store.Customers.GetByID(ctx, u.CustID.Or(0))
		if cust != nil {
			cc, _ := h.App.Store.Customers.InterfacesFor(ctx, cust.ID)
			if cc == nil {
				cc = []store.VirtualInterfaceFull{}
			}
			var notesUnread int64
			d["customer"] = map[string]any{
				"customer": cust, "interfaces": interfaceViews(ctx, h.App.Store, cc), "unread_notes": notesUnread,
				"rs_client": func() bool { b, _ := h.App.Store.Customers.RouteServerClient(ctx, cust.ID, 0); return b }(),
			}
		}
	}
	d["version"] = app.ApplicationVersion
	d["generated_at"] = timeNowUnix()
	app.JSON(w, http.StatusOK, d, false)
}
