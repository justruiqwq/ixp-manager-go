package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
)

// ---------------------------------------------------------------------------
// IP addresses (IpAddressController): per-VLAN address pools, bulk add from
// a network, delete, delete-by-network.
// ---------------------------------------------------------------------------

// UIIPAddresses is GET /api/v4/ui/ip-addresses?protocol=4&vlan=ID.
func (h *Handler) UIIPAddresses(w http.ResponseWriter, r *http.Request) {
	protocol := app.Atoi(r.URL.Query().Get("protocol"))
	if protocol != 4 && protocol != 6 {
		protocol = 4
	}
	vlanID := app.Atoi64(r.URL.Query().Get("vlan"))
	type iprow struct {
		ID         int64   `db:"id" json:"id"`
		Address    string  `db:"address" json:"address"`
		Vlan       string  `db:"vlan" json:"vlan"`
		VlanID     int64   `db:"vlanid" json:"vlanid"`
		VliID      *int64  `db:"vliid" json:"vliid"`
		Hostname   string  `db:"hostname" json:"hostname"`
		Customer   *string `db:"customer" json:"customer"`
		CustomerID *int64  `db:"customerid" json:"customerid"`
		ViID       *int64  `db:"viid" json:"viid"`
	}
	// ipv4address.address is varchar(16); order numerically like inet_aton().
	order := "inet_aton(ip.address)"
	if protocol == 6 {
		order = "hex(inet6_aton(ip.address))"
	}
	out := []iprow{}
	if vlanID != 0 {
		q := fmt.Sprintf(`SELECT ip.id AS id, ip.address AS address, v.name AS vlan, v.id AS vlanid, vli.id AS vliid,
			COALESCE(vli.ipv%dhostname, '') AS hostname, c.name AS customer, c.id AS customerid, vi.id AS viid
			FROM ipv%daddress ip LEFT JOIN vlan v ON v.id = ip.vlanid LEFT JOIN vlaninterface vli ON vli.ipv%daddressid = ip.id
			LEFT JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid LEFT JOIN cust c ON c.id = vi.custid
			WHERE v.id = ? ORDER BY %s`, protocol, protocol, protocol, order)
		_ = h.App.Store.DB().SelectContext(r.Context(), &out, q, vlanID)
	}
	vlans, _ := h.App.Store.Interfaces.VlansAll(r.Context())
	type vrow struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	vo := []vrow{}
	for _, v := range vlans {
		if v.Private {
			continue
		}
		vo = append(vo, vrow{v.ID, fmt.Sprintf("%s (%d)", v.Name.String, v.Number.Or(0))})
	}
	app.JSON(w, http.StatusOK, map[string]any{"protocol": protocol, "vlan": vlanID, "ips": out, "vlans": vo}, false)
}

// UIIPAddressFree is GET /api/v4/ui/ip-addresses/free?vlan=&protocol=&count= — the
// first unassigned addresses of a VLAN (used by the VLAN interface wizard).
func (h *Handler) UIIPAddressFree(w http.ResponseWriter, r *http.Request) {
	vlanID := app.Atoi64(r.URL.Query().Get("vlan"))
	protocol := app.Atoi(r.URL.Query().Get("protocol"))
	if protocol != 6 {
		protocol = 4
	}
	count := app.Atoi(r.URL.Query().Get("count"))
	if count <= 0 || count > 1000 {
		count = 100
	}
	out := []map[string]any{}
	if vlanID != 0 {
		type iprow struct {
			ID      int64  `db:"id"`
			Address string `db:"address"`
		}
		var rows []iprow
		order := "inet_aton(ip.address)"
		if protocol == 6 {
			order = "hex(inet6_aton(ip.address))"
		}
		q := fmt.Sprintf(`SELECT ip.id, ip.address FROM ipv%daddress ip LEFT JOIN vlaninterface vli ON vli.ipv%daddressid = ip.id
			WHERE ip.vlanid = ? AND vli.id IS NULL ORDER BY %s LIMIT ?`, protocol, protocol, order)
		_ = h.App.Store.DB().SelectContext(r.Context(), &rows, q, vlanID, count)
		for _, r := range rows {
			out = append(out, map[string]any{"id": r.ID, "address": r.Address})
		}
	}
	app.JSON(w, http.StatusOK, out, false)
}

var reDecimalHextet = regexp.MustCompile(`^([0-9]+|)$`)

// expandNetwork lists every address of a prefix (IPv4) or, for IPv6, the
// "decimal" subset (last hextet digits only) — IpAddressController::generateSequentialAddresses().
func expandNetwork(network string, decimal, overflow bool) ([]string, int, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(network))
	if err != nil {
		return nil, 0, fmt.Errorf("invalid network")
	}
	var out []string
	if p.Addr().Is4() {
		for a := p.Masked().Addr(); p.Contains(a); a = a.Next() {
			out = append(out, a.String())
			if len(out) > 65536 {
				break
			}
		}
		return out, 4, nil
	}
	target := 1 << (128 - p.Bits())
	if target > 65536 {
		target = 65536
	}
	n := 0
	for a := p.Masked().Addr(); p.Contains(a) && n < target; a = a.Next() {
		if decimal {
			s := a.String()
			last := s[strings.LastIndex(s, ":")+1:]
			if !reDecimalHextet.MatchString(last) {
				continue
			}
		}
		out = append(out, a.String())
		n++
	}
	_ = overflow
	return out, 6, nil
}

// UIIPAddressStore is POST /api/v4/ui/ip-addresses (vlan, network, decimal, skip, overflow).
func (h *Handler) UIIPAddressStore(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	vlanID := app.Atoi64(formValue(in, "vlan"))
	network := formValue(in, "network")
	if !h.existsRow(r, "vlan", vlanID) {
		e.add("vlan", "The selected vlan is invalid.")
	}
	if network == "" {
		e.add("network", "The network field is required.")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	addrs, protocol, err := expandNetwork(network, formBool(in, "decimal"), formBool(in, "overflow"))
	if err != nil {
		h.respondErrors(w, formErrors{"network": {"The network must be a valid IPv4/IPv6 prefix."}})
		return
	}
	skip := formBool(in, "skip")
	table := fmt.Sprintf("ipv%daddress", protocol)
	var preexisting, newAddrs []string
	tx, err := h.App.DB.BeginTxx(r.Context(), nil)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, a := range addrs {
		var n int
		_ = tx.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM "+table+" WHERE address = ? AND vlanid = ?", a, vlanID)
		if n > 0 {
			preexisting = append(preexisting, a)
			continue
		}
		if _, err := tx.ExecContext(r.Context(), "INSERT INTO "+table+" (vlanid, address, created_at, updated_at) VALUES (?,?,?,?)", vlanID, a, db.Now(), db.Now()); err != nil {
			_ = tx.Rollback()
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		newAddrs = append(newAddrs, a)
	}
	if !skip && len(preexisting) > 0 {
		_ = tx.Rollback()
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "rollback": true,
			"message": fmt.Sprintf("No addresses were added as the following addresses already exist in the database: %s. You can check skip below to add only the addresses that do not already exist.", strings.Join(preexisting, ", "))}, false)
		return
	}
	_ = tx.Commit()
	if len(newAddrs) == 0 {
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "warning": true, "protocol": protocol,
			"message": fmt.Sprintf("No addresses were added. %d already exist in the database.", len(preexisting))}, false)
		return
	}
	msg := fmt.Sprintf("%d new IP addresses added.", len(newAddrs))
	if skip && len(preexisting) > 0 {
		msg += fmt.Sprintf(" There were %d preexisting address(es).", len(preexisting))
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "protocol": protocol, "new": len(newAddrs), "preexisting": len(preexisting), "message": msg}, false)
}

// UIIPAddressDelete is POST /api/v4/ui/ip-addresses/{id}/delete?protocol=4.
func (h *Handler) UIIPAddressDelete(w http.ResponseWriter, r *http.Request) {
	protocol := app.Atoi(r.URL.Query().Get("protocol"))
	if protocol != 6 {
		protocol = 4
	}
	table := fmt.Sprintf("ipv%daddress", protocol)
	id := paramInt(r, "id")
	var vlanID int64
	if err := h.App.DB.GetContext(r.Context(), &vlanID, "SELECT vlanid FROM "+table+" WHERE id = ?", id); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	var used int
	_ = h.App.DB.GetContext(r.Context(), &used, fmt.Sprintf("SELECT COUNT(*) FROM vlaninterface WHERE ipv%daddressid = ?", protocol), id)
	if used > 0 {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "This IP address is assigned to a VLAN interface."}, false)
		return
	}
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM "+table+" WHERE id = ?", id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "The IP has been successfully deleted."}, false)
}

// UIIPAddressDeleteByNetwork is POST /api/v4/ui/ip-addresses/delete-by-network/{vlan}
// (network, doDelete) — preview of the free addresses in the network, or deletion.
func (h *Handler) UIIPAddressDeleteByNetwork(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	vlanID := paramInt(r, "vlan")
	if !h.existsRow(r, "vlan", vlanID) {
		app.JSONNotFound(w, r)
		return
	}
	network := formValue(in, "network")
	if network == "" {
		app.JSON(w, http.StatusOK, map[string]any{"ips": []string{}}, false)
		return
	}
	addrs, protocol, err := expandNetwork(network, false, false)
	if err != nil {
		h.respondErrors(w, formErrors{"network": {"The network must be a valid IPv4/IPv6 prefix."}})
		return
	}
	table := fmt.Sprintf("ipv%daddress", protocol)
	type iprow struct {
		ID      int64  `db:"id" json:"id"`
		Address string `db:"address" json:"address"`
	}
	var rows []iprow
	if len(addrs) > 0 {
		q := fmt.Sprintf("SELECT ip.id, ip.address FROM %s ip LEFT JOIN vlaninterface vli ON vli.ipv%daddressid = ip.id WHERE ip.vlanid = ? AND vli.id IS NULL AND ip.address IN (?%s) ORDER BY inet_aton(ip.address)", table, protocol, strings.Repeat(",?", len(addrs)-1))
		args := make([]any, 0, len(addrs)+1)
		args = append(args, vlanID)
		for _, a := range addrs {
			args = append(args, a)
		}
		_ = h.App.Store.DB().SelectContext(r.Context(), &rows, q, args...)
	}
	if formValue(in, "doDelete") == "1" {
		for _, row := range rows {
			_, _ = h.App.DB.ExecContext(r.Context(), "DELETE FROM "+table+" WHERE id = ?", row.ID)
		}
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "protocol": protocol, "message": "IP Addresses deleted.", "deleted": len(rows)}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"protocol": protocol, "ips": rows}, false)
}

// ---------------------------------------------------------------------------
// Layer2 (configured MAC) addresses and SNMP-learned MAC addresses — read-only
// lists (Layer2AddressController, MacAddressController).
// ---------------------------------------------------------------------------

type l2row struct {
	ID           int64         `db:"id" json:"id"`
	MAC          string        `db:"mac" json:"mac"`
	FirstSeen    db.NullTime   `db:"firstseen" json:"firstseen"`
	LastSeen     db.NullTime   `db:"lastseen" json:"lastseen"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	VliID        int64         `db:"vliid" json:"vliid"`
	ViID         int64         `db:"viid" json:"viid"`
	Vlan         string        `db:"vlan" json:"vlan"`
	VlanID       int64         `db:"vlanid" json:"vlanid"`
	Customer     string        `db:"customer" json:"customer"`
	CustomerID   int64         `db:"customerid" json:"customerid"`
	SwitchName   db.NullString `db:"switchname" json:"switchname"`
	SwitchPort   db.NullString `db:"switchport" json:"switchport"`
	IP4          db.NullString `db:"ip4" json:"ip4"`
	IP6          db.NullString `db:"ip6" json:"ip6"`
	Organisation string        `db:"organisation" json:"organisation"`
}

// UILayer2Addresses is GET /api/v4/ui/layer2-addresses[?vli=] — configured MAC addresses.
func (h *Handler) UILayer2Addresses(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	vliID := app.Atoi64(r.URL.Query().Get("vli"))
	q := `SELECT l.id, l.mac, l.firstseen, l.lastseen, l.created_at, vli.id AS vliid, vi.id AS viid, vl.name AS vlan, vl.id AS vlanid,
		c.abbreviatedName AS customer, c.id AS customerid, s.name AS switchname,
		(SELECT GROUP_CONCAT(sp2.name) FROM physicalinterface pi2 LEFT JOIN switchport sp2 ON sp2.id = pi2.switchportid WHERE pi2.virtualinterfaceid = vi.id) AS switchport,
		(SELECT GROUP_CONCAT(DISTINCT ipv4.address) FROM vlaninterface v2 LEFT JOIN ipv4address ipv4 ON ipv4.id = v2.ipv4addressid WHERE v2.id = vli.id) AS ip4,
		(SELECT GROUP_CONCAT(DISTINCT ipv6.address) FROM vlaninterface v3 LEFT JOIN ipv6address ipv6 ON ipv6.id = v3.ipv6addressid WHERE v3.id = vli.id) AS ip6,
		COALESCE(o.organisation, 'Unknown') AS organisation
		FROM l2address l JOIN vlaninterface vli ON vli.id = l.vlan_interface_id JOIN vlan vl ON vl.id = vli.vlanid
		JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid JOIN cust c ON c.id = vi.custid
		LEFT JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id LEFT JOIN switchport sp ON sp.id = pi.switchportid
		LEFT JOIN switch s ON s.id = sp.switchid LEFT JOIN oui o ON o.oui = SUBSTRING(l.mac, 1, 6)
		WHERE 1 = 1`
	args := []any{}
	if vliID != 0 {
		q += " AND vli.id = ?"
		args = append(args, vliID)
	}
	q += " GROUP BY l.id ORDER BY c.abbreviatedName, l.mac"
	rows := []l2row{}
	_ = h.App.Store.DB().SelectContext(r.Context(), &rows, q, args...)
	out := rows[:0]
	for _, r := range rows {
		if !match(p.Q, r.MAC, r.Customer, r.SwitchPort.String, r.IP4.String, r.IP6.String) {
			continue
		}
		out = append(out, r)
	}
	if out == nil {
		out = []l2row{}
	}
	// The per-VLI page also needs the limits for the add-MAC form.
	app.JSON(w, http.StatusOK, map[string]any{"l2addresses": out, "vli": vliID, "limits": map[string]any{
		"min_addresses": h.App.Config.IXPFe.Layer2Addresses.MinAddresses, "max_addresses": h.App.Config.IXPFe.Layer2Addresses.MaxAddresses,
		"customer_can_edit": h.App.Config.IXPFe.Layer2Addresses.CustomerCanEdit}}, false)
}

// EmptyLayer2 is the configured-MAC listing for callers without a VLAN interface.
func (h *Handler) EmptyLayer2() map[string]any {
	return map[string]any{"l2addresses": []struct{}{}, "vli": 0, "limits": map[string]any{
		"min_addresses": h.App.Config.IXPFe.Layer2Addresses.MinAddresses, "max_addresses": h.App.Config.IXPFe.Layer2Addresses.MaxAddresses,
		"customer_can_edit": h.App.Config.IXPFe.Layer2Addresses.CustomerCanEdit}}
}

// UIMacAddresses is GET /api/v4/ui/mac-addresses — SNMP-learned MAC addresses.
func (h *Handler) UIMacAddresses(w http.ResponseWriter, r *http.Request) {
	p := listParamsFrom(r)
	q := `SELECT m.mac, MIN(m.id) AS id, MIN(m.created_at) AS created_at, vi.id AS viid, c.abbreviatedName AS customer, c.id AS customerid, s.name AS switchname,
		(SELECT GROUP_CONCAT(DISTINCT sp2.name) FROM physicalinterface pi2 LEFT JOIN switchport sp2 ON sp2.id = pi2.switchportid WHERE pi2.virtualinterfaceid = vi.id) AS switchport,
		GROUP_CONCAT(DISTINCT ipv4.address) AS ip4, GROUP_CONCAT(DISTINCT ipv6.address) AS ip6,
		COALESCE(o.organisation, 'Unknown') AS organisation
		FROM macaddress m JOIN virtualinterface vi ON vi.id = m.virtualinterfaceid JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		LEFT JOIN ipv4address ipv4 ON ipv4.id = vli.ipv4addressid LEFT JOIN ipv6address ipv6 ON ipv6.id = vli.ipv6addressid
		JOIN cust c ON c.id = vi.custid LEFT JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
		LEFT JOIN switchport sp ON sp.id = pi.switchportid LEFT JOIN switch s ON s.id = sp.switchid
		LEFT JOIN oui o ON o.oui = SUBSTRING(m.mac, 1, 6)
		GROUP BY m.mac, vi.id, c.id, c.abbreviatedName, s.name, o.organisation ORDER BY c.abbreviatedName, m.mac`
	rows := []l2row{}
	_ = h.App.Store.DB().SelectContext(r.Context(), &rows, q)
	out := []l2row{}
	for _, r := range rows {
		if !match(p.Q, r.MAC, r.Customer, r.SwitchPort.String, r.IP4.String, r.IP6.String) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Customer < out[j].Customer || (out[i].Customer == out[j].Customer && out[i].MAC < out[j].MAC)
	})
	app.JSON(w, http.StatusOK, out, false)
}
