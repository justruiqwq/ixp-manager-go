package store

import (
	"context"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// RoutingRepo handles routers, core bundles/links/interfaces, bgp sessions
// and route server filters.
type RoutingRepo struct {
	db *sqlx.DB
}

const routerCols = `r.id, r.pair_id, r.vlan_id, r.handle, r.protocol, r.type, r.name, r.shortname, r.router_id, r.peering_ip, r.asn,
	r.software, r.mgmt_host, r.api, r.api_type, r.lg_access, r.quarantine, r.bgp_lc, r.template, r.skip_md5, r.last_update_started,
	r.last_updated, r.pause_updates, r.rpki, r.software_version, r.operating_system, r.operating_system_version, r.rfc1997_passthru,
	r.created_at, r.updated_at`

// RouterByHandle loads a router by handle (with VLAN).
func (r *RoutingRepo) RouterByHandle(ctx context.Context, handle string) (*models.Router, error) {
	var rt models.Router
	if err := get(ctx, r.db, &rt, "SELECT "+routerCols+" FROM routers r WHERE r.handle = ? LIMIT 1", handle); err != nil {
		return nil, err
	}
	r.loadVlan(ctx, &rt)
	return &rt, nil
}

// RouterByID loads a router by id.
func (r *RoutingRepo) RouterByID(ctx context.Context, id int64) (*models.Router, error) {
	var rt models.Router
	if err := get(ctx, r.db, &rt, "SELECT "+routerCols+" FROM routers r WHERE r.id = ?", id); err != nil {
		return nil, err
	}
	r.loadVlan(ctx, &rt)
	return &rt, nil
}

func (r *RoutingRepo) loadVlan(ctx context.Context, rt *models.Router) {
	var v models.Vlan
	if err := get(ctx, r.db, &v, "SELECT "+vlanCols+" FROM vlan v WHERE v.id = ?", rt.VlanID); err == nil {
		rt.Vlan = &v
	}
}

// RoutersAll lists every router.
func (r *RoutingRepo) RoutersAll(ctx context.Context) ([]models.Router, error) {
	var out []models.Router
	if err := selectRows(ctx, r.db, &out, "SELECT "+routerCols+" FROM routers r ORDER BY r.id"); err != nil {
		return nil, err
	}
	for i := range out {
		r.loadVlan(ctx, &out[i])
	}
	return out, nil
}

// RoutersByType lists routers of a type (e.g. route servers) with VLAN.
func (r *RoutingRepo) RoutersByType(ctx context.Context, typ int) ([]models.Router, error) {
	var out []models.Router
	if err := selectRows(ctx, r.db, &out, "SELECT "+routerCols+" FROM routers r WHERE r.type = ? ORDER BY r.id", typ); err != nil {
		return nil, err
	}
	for i := range out {
		r.loadVlan(ctx, &out[i])
	}
	return out, nil
}

// RoutersForVlan lists route servers (type, protocol) on a VLAN that are
// not quarantined and have an API.
func (r *RoutingRepo) RoutersForVlan(ctx context.Context, vlanID int64, typ, protocol int, nonQuarantine bool) ([]models.Router, error) {
	q := "SELECT " + routerCols + " FROM routers r WHERE r.vlan_id = ? AND r.type = ? AND r.api_type = 1"
	args := []any{vlanID, typ}
	if protocol != 0 {
		q += " AND r.protocol = ?"
		args = append(args, protocol)
	}
	if nonQuarantine {
		q += " AND r.quarantine = 0"
	}
	q += " ORDER BY r.handle"
	var out []models.Router
	if err := selectRows(ctx, r.db, &out, q, args...); err != nil {
		return nil, err
	}
	for i := range out {
		r.loadVlan(ctx, &out[i])
	}
	return out, nil
}

// RoutersWithAPI lists routers having a Bird's Eye API (api_type=1).
func (r *RoutingRepo) RoutersWithAPI(ctx context.Context, vlanID int64) ([]models.Router, error) {
	q := "SELECT " + routerCols + " FROM routers r WHERE r.api_type = 1"
	args := []any{}
	if vlanID != 0 {
		q += " AND r.vlan_id = ?"
		args = append(args, vlanID)
	}
	q += " ORDER BY r.handle"
	var out []models.Router
	if err := selectRows(ctx, r.db, &out, q, args...); err != nil {
		return nil, err
	}
	for i := range out {
		r.loadVlan(ctx, &out[i])
	}
	return out, nil
}

// LargeCommunityRouters lists route servers with bgp_lc on a VLAN.
func (r *RoutingRepo) LargeCommunityRouters(ctx context.Context, vlanID int64) ([]models.Router, error) {
	var out []models.Router
	if err := selectRows(ctx, r.db, &out, "SELECT "+routerCols+" FROM routers r WHERE r.vlan_id = ? AND r.type = 1 AND r.bgp_lc = 1 AND r.quarantine = 0 AND r.api_type = 1 ORDER BY r.handle", vlanID); err != nil {
		return nil, err
	}
	for i := range out {
		r.loadVlan(ctx, &out[i])
	}
	return out, nil
}

// LockRouters takes a write lock on the routers table (for update locks).
func (r *RoutingRepo) LockRouters(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "LOCK TABLES routers WRITE")
	return err
}

// UnlockTables releases table locks.
func (r *RoutingRepo) UnlockTables(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "UNLOCK TABLES")
	return err
}

// SetLastUpdated sets last_updated = now.
func (r *RoutingRepo) SetLastUpdated(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE routers SET last_updated = ?, updated_at = ? WHERE id = ?", db.Now(), db.Now(), id)
	return err
}

// SetLastUpdateStarted sets last_update_started.
func (r *RoutingRepo) SetLastUpdateStarted(ctx context.Context, id int64, t *time.Time) error {
	var v any
	if t != nil {
		v = t.UTC()
	}
	_, err := r.db.ExecContext(ctx, "UPDATE routers SET last_update_started = ?, updated_at = ? WHERE id = ?", v, db.Now(), id)
	return err
}

// ResetAllUpdateTimestamps nulls last_update_started/last_updated for all.
func (r *RoutingRepo) ResetAllUpdateTimestamps(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "UPDATE routers SET last_update_started = NULL, last_updated = NULL")
	return err
}

// PauseUpdates toggles pause_updates.
func (r *RoutingRepo) PauseUpdates(ctx context.Context, id int64, paused bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE routers SET pause_updates = ?, updated_at = ? WHERE id = ?", paused, db.Now(), id)
	return err
}

// CreateRouter inserts a router.
func (r *RoutingRepo) CreateRouter(ctx context.Context, rt *models.Router) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO routers (pair_id, vlan_id, handle, protocol, type, name, shortname, router_id, peering_ip, asn, software,
		mgmt_host, api, api_type, lg_access, quarantine, bgp_lc, template, skip_md5, last_update_started, last_updated, pause_updates, rpki,
		software_version, operating_system, operating_system_version, rfc1997_passthru, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		rt.PairID, rt.VlanID, rt.Handle, rt.Protocol, rt.Type, rt.Name, rt.Shortname, rt.RouterID, rt.PeeringIP, rt.ASN, rt.Software,
		rt.MgmtHost, rt.API, rt.APIType, rt.LGAccess, rt.Quarantine, rt.BgpLC, rt.Template, rt.SkipMD5, rt.LastUpdateStarted, rt.LastUpdated,
		rt.PauseUpdates, rt.RPKI, rt.SoftwareVersion, rt.OperatingSystem, rt.OperatingSystemVersion, rt.RFC1997Passthru, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	rt.ID = id
	return nil
}

// UpdateRouter persists a router.
func (r *RoutingRepo) UpdateRouter(ctx context.Context, rt *models.Router) error {
	_, err := r.db.ExecContext(ctx, `UPDATE routers SET pair_id=?, vlan_id=?, handle=?, protocol=?, type=?, name=?, shortname=?, router_id=?, peering_ip=?,
		asn=?, software=?, mgmt_host=?, api=?, api_type=?, lg_access=?, quarantine=?, bgp_lc=?, template=?, skip_md5=?, pause_updates=?, rpki=?,
		software_version=?, operating_system=?, operating_system_version=?, rfc1997_passthru=?, updated_at=? WHERE id=?`,
		rt.PairID, rt.VlanID, rt.Handle, rt.Protocol, rt.Type, rt.Name, rt.Shortname, rt.RouterID, rt.PeeringIP, rt.ASN, rt.Software,
		rt.MgmtHost, rt.API, rt.APIType, rt.LGAccess, rt.Quarantine, rt.BgpLC, rt.Template, rt.SkipMD5, rt.PauseUpdates, rt.RPKI,
		rt.SoftwareVersion, rt.OperatingSystem, rt.OperatingSystemVersion, rt.RFC1997Passthru, db.Now(), rt.ID)
	return err
}

// DeleteRouter removes a router.
func (r *RoutingRepo) DeleteRouter(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM routers WHERE id = ?", id)
	return err
}

// RouterExistsByHandle reports handle uniqueness.
func (r *RoutingRepo) RouterExistsByHandle(ctx context.Context, handle string, excludeID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM routers WHERE handle = ? AND id != ?", handle, excludeID)
	return n > 0, err
}

// ---- Core bundles ----

// CoreBundlesAll lists all core bundles.
func (r *RoutingRepo) CoreBundlesAll(ctx context.Context) ([]models.CoreBundle, error) {
	var out []models.CoreBundle
	err := selectRows(ctx, r.db, &out, "SELECT * FROM corebundles ORDER BY id")
	return out, err
}

// CoreBundleByID loads a bundle.
func (r *RoutingRepo) CoreBundleByID(ctx context.Context, id int64) (*models.CoreBundle, error) {
	var cb models.CoreBundle
	if err := get(ctx, r.db, &cb, "SELECT * FROM corebundles WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &cb, nil
}

// CoreLinksForBundle lists links of a bundle with interfaces/PIs/switches.
type CoreLinkFull struct {
	models.CoreLink
	SideA *PhysicalInterfaceFull
	SideB *PhysicalInterfaceFull
}

// CoreLinksForBundle loads the links with both sides resolved.
func (r *RoutingRepo) CoreLinksForBundle(ctx context.Context, bundleID int64, ir *InterfaceRepo) ([]CoreLinkFull, error) {
	var links []models.CoreLink
	if err := selectRows(ctx, r.db, &links, "SELECT * FROM corelinks WHERE core_bundle_id = ? ORDER BY id", bundleID); err != nil {
		return nil, err
	}
	out := make([]CoreLinkFull, 0, len(links))
	for _, l := range links {
		clf := CoreLinkFull{CoreLink: l}
		var err error
		if clf.SideA, err = coreInterfacePI(ctx, r.db, ir, l.CoreInterfaceSideAID); err != nil {
			return nil, err
		}
		if clf.SideB, err = coreInterfacePI(ctx, r.db, ir, l.CoreInterfaceSideBID); err != nil {
			return nil, err
		}
		out = append(out, clf)
	}
	return out, nil
}

func coreInterfacePI(ctx context.Context, q Querier, ir *InterfaceRepo, ciID int64) (*PhysicalInterfaceFull, error) {
	var ci models.CoreInterface
	if err := get(ctx, q, &ci, "SELECT * FROM coreinterfaces WHERE id = ?", ciID); err != nil {
		return nil, err
	}
	if !ci.PhysicalInterfaceID.Valid {
		return nil, nil
	}
	var pi models.PhysicalInterface
	if err := get(ctx, q, &pi, "SELECT * FROM physicalinterface WHERE id = ?", ci.PhysicalInterfaceID.Int64); err != nil {
		return nil, err
	}
	pf := PhysicalInterfaceFull{PhysicalInterface: pi}
	if pi.SwitchPortID.Valid {
		sp, sw, cab, loc, err := ir.switchHierarchy(ctx, pi.SwitchPortID.Int64)
		if err != nil {
			return nil, err
		}
		pf.SwitchPort, pf.Switcher, pf.Cabinet, pf.Location = sp, sw, cab, loc
	}
	return &pf, nil
}

// Layer3Link is a row of YamlController@coreLinkForSwitch.
type Layer3Link struct {
	Type        int64         `db:"type"`
	Subnet      db.NullString `db:"cbSubnet"`
	ClSubnet    db.NullString `db:"clSubnet"`
	CbEnabled   bool          `db:"cbEnabled"`
	ClEnabled   bool          `db:"clEnabled"`
	Description string        `db:"description"`
	BFD         bool          `db:"bfd"`
	SPName      db.NullString `db:"name"`
	Speed       db.NullInt64  `db:"speed"`
	Autoneg     bool          `db:"autoneg"`
	SaID        int64         `db:"saId"`
}

// Layer3LinksForSwitch lists L3 core links (ECMP / L3-LAG) for one side
// ("a" or "b") of a switch exactly as the PHP query does.
func (r *RoutingRepo) Layer3LinksForSwitch(ctx context.Context, switchID int64, side string) ([]Layer3Link, error) {
	S := strings.ToUpper(side)
	q := `SELECT cb.type, cb.ipv4_subnet AS cbSubnet, cb.enabled AS cbEnabled, cl.enabled AS clEnabled, cb.description, cl.bfd, sp` + S + `.name,
		pi` + S + `.speed, pi` + S + `.autoneg, cl.ipv4_subnet AS clSubnet, s` + S + `.id AS saId
		FROM corebundles AS cb
		LEFT JOIN corelinks AS cl ON cl.core_bundle_id = cb.id
		LEFT JOIN coreinterfaces AS ci` + S + ` ON ci` + S + `.id = cl.core_interface_side` + S + `_id
		LEFT JOIN physicalinterface AS pi` + S + ` ON pi` + S + `.id = ci` + S + `.physical_interface_id
		LEFT JOIN switchport AS sp` + S + ` ON sp` + S + `.id = pi` + S + `.switchportid
		LEFT JOIN switch AS s` + S + ` ON s` + S + `.id = sp` + S + `.switchid
		WHERE cb.type IN (1,3) AND s` + S + `.id = ?`
	var out []Layer3Link
	err := selectRows(ctx, r.db, &out, q, switchID)
	return out, err
}

// CoreBundleNeighbour is one row of SwitcherAggregator::coreBundleNeighbors.
type CoreBundleNeighbour struct {
	Type       int64         `db:"type"`
	CbSubnet   db.NullString `db:"cbSubnet"`
	Cost       db.NullInt64  `db:"cost"`
	Preference db.NullInt64  `db:"preference"`
	ClSubnet   db.NullString `db:"clSubnet"`
	SAid       db.NullInt64  `db:"sAid"`
	SBid       db.NullInt64  `db:"sBid"`
	SAname     db.NullString `db:"sAname"`
	SBname     db.NullString `db:"sBname"`
	SAasn      db.NullInt64  `db:"sAasn"`
	SBasn      db.NullInt64  `db:"sBasn"`
}

// CoreBundleNeighbors mirrors SwitcherAggregator::coreBundleNeighbors().
func (r *RoutingRepo) CoreBundleNeighbors(ctx context.Context, switchID int64) ([]CoreBundleNeighbour, error) {
	var out []CoreBundleNeighbour
	err := selectRows(ctx, r.db, &out, `SELECT cb.type, cb.ipv4_subnet AS cbSubnet, cb.cost, cb.preference, cl.ipv4_subnet AS clSubnet,
		sA.id AS sAid, sB.id AS sBid, sA.name AS sAname, sB.name AS sBname, sA.asn AS sAasn, sB.asn AS sBasn
		FROM corelinks AS cl
		LEFT JOIN corebundles AS cb ON cb.id = cl.core_bundle_id
		LEFT JOIN coreinterfaces AS ciA ON ciA.id = cl.core_interface_sidea_id
		LEFT JOIN coreinterfaces AS ciB ON ciB.id = cl.core_interface_sideb_id
		LEFT JOIN physicalinterface AS piA ON piA.id = ciA.physical_interface_id
		LEFT JOIN physicalinterface AS piB ON piB.id = ciB.physical_interface_id
		LEFT JOIN switchport AS spA ON spA.id = piA.switchportid
		LEFT JOIN switchport AS spB ON spB.id = piB.switchportid
		LEFT JOIN switch AS sA ON sA.id = spA.switchid
		LEFT JOIN switch AS sB ON sB.id = spB.switchid
		WHERE (sA.id = ? OR sB.id = ?) AND cb.type IN (1,3)`, switchID, switchID)
	return out, err
}

// SwitchCoreBundle is a core bundle touching a switch, with the side-A and
// side-B switch names and link counters for the status endpoint.
type SwitchCoreBundle struct {
	models.CoreBundle
	SwitchA      string
	SwitchB      string
	LinksUp      int
	LinksEnabled int
}

// CoreBundlesForSwitch mirrors Switcher::getCoreBundles() + the counters
// used by SwitchController@coreBundlesStatus().
func (r *RoutingRepo) CoreBundlesForSwitch(ctx context.Context, switchID int64) ([]SwitchCoreBundle, error) {
	var ids []int64
	err := selectRows(ctx, r.db, &ids, `SELECT DISTINCT cb.id FROM switchport sp
		JOIN physicalinterface pi ON pi.switchportid = sp.id
		JOIN coreinterfaces ci ON ci.physical_interface_id = pi.id
		JOIN corelinks cl ON cl.core_interface_sidea_id = ci.id OR cl.core_interface_sideb_id = ci.id
		JOIN corebundles cb ON cb.id = cl.core_bundle_id
		WHERE sp.switchid = ? ORDER BY cb.id`, switchID)
	if err != nil {
		return nil, err
	}
	out := make([]SwitchCoreBundle, 0, len(ids))
	for _, id := range ids {
		cb, err := r.CoreBundleByID(ctx, id)
		if err != nil {
			return nil, err
		}
		scb := SwitchCoreBundle{CoreBundle: *cb}
		var names []string
		_ = selectRows(ctx, r.db, &names, `SELECT s.name FROM corelinks cl
			JOIN coreinterfaces ci ON ci.id = cl.core_interface_sidea_id
			JOIN physicalinterface pi ON pi.id = ci.physical_interface_id
			JOIN switchport sp ON sp.id = pi.switchportid
			JOIN switch s ON s.id = sp.switchid WHERE cl.core_bundle_id = ? ORDER BY cl.id LIMIT 1`, id)
		if len(names) > 0 {
			scb.SwitchA = names[0]
		}
		names = nil
		_ = selectRows(ctx, r.db, &names, `SELECT s.name FROM corelinks cl
			JOIN coreinterfaces ci ON ci.id = cl.core_interface_sideb_id
			JOIN physicalinterface pi ON pi.id = ci.physical_interface_id
			JOIN switchport sp ON sp.id = pi.switchportid
			JOIN switch s ON s.id = sp.switchid WHERE cl.core_bundle_id = ? ORDER BY cl.id LIMIT 1`, id)
		if len(names) > 0 {
			scb.SwitchB = names[0]
		}
		_ = get(ctx, r.db, &scb.LinksUp, `SELECT COUNT(*) FROM corebundles cb
			LEFT JOIN corelinks cl ON cl.core_bundle_id = cb.id
			LEFT JOIN coreinterfaces cia ON cia.id = cl.core_interface_sidea_id
			LEFT JOIN coreinterfaces cib ON cib.id = cl.core_interface_sideb_id
			LEFT JOIN physicalinterface pia ON pia.id = cia.physical_interface_id
			LEFT JOIN physicalinterface pib ON pib.id = cib.physical_interface_id
			LEFT JOIN switchport spa ON spa.id = pia.switchportid
			LEFT JOIN switchport spb ON spb.id = pib.switchportid
			WHERE spa.ifOperStatus = 1 AND spb.ifOperStatus = 1 AND cb.id = ? AND cl.enabled = 1`, id)
		_ = get(ctx, r.db, &scb.LinksEnabled, "SELECT COUNT(*) FROM corelinks WHERE core_bundle_id = ? AND enabled = 1", id)
		out = append(out, scb)
	}
	return out, nil
}

// SwitchesWithLoopback lists loopback IPs of other active switches in the
// same infrastructure (bgp flood list).
func (r *RoutingRepo) SwitchesWithLoopback(ctx context.Context, switchID int64) ([]string, error) {
	var out []string
	err := selectRows(ctx, r.db, &out, `SELECT loopback_ip FROM switch WHERE infrastructure = (SELECT infrastructure FROM switch WHERE id = ?)
		AND loopback_ip IS NOT NULL AND active = 1 AND id != ?`, switchID, switchID)
	return out, err
}

// ---- Route server filters ----

// RSFiltersForCustomer lists the user's staged filters ordered.
func (r *RoutingRepo) RSFiltersForCustomer(ctx context.Context, custID int64, prod bool) ([]models.RouteServerFilter, error) {
	tbl := "route_server_filters"
	if prod {
		tbl = "route_server_filters_prod"
	}
	var out []models.RouteServerFilter
	err := selectRows(ctx, r.db, &out, "SELECT * FROM "+tbl+" WHERE customer_id = ? ORDER BY order_by", custID)
	return out, err
}

// RSFiltersForRouter lists enabled production filters applying to a
// customer on a VLAN/protocol (null vlan/protocol matches all), ordered.
func (r *RoutingRepo) RSFiltersForRouter(ctx context.Context, custID, vlanID int64, protocol int64) ([]models.RouteServerFilter, error) {
	var out []models.RouteServerFilter
	err := selectRows(ctx, r.db, &out, `SELECT * FROM route_server_filters_prod
		WHERE customer_id = ? AND enabled = 1 AND (vlan_id IS NULL OR vlan_id = ?) AND (protocol IS NULL OR protocol = ?)
		ORDER BY order_by`, custID, vlanID, protocol)
	return out, err
}

// RSFilterByID loads a filter by id (staged table).
func (r *RoutingRepo) RSFilterByID(ctx context.Context, id int64) (*models.RouteServerFilter, error) {
	var f models.RouteServerFilter
	if err := get(ctx, r.db, &f, "SELECT * FROM route_server_filters WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &f, nil
}

// RSFiltersForCustomerFull loads filters with peer/vlan relations.
func (r *RoutingRepo) RSFiltersForCustomerFull(ctx context.Context, custID int64, ir *InterfaceRepo) ([]models.RouteServerFilter, error) {
	filters, err := r.RSFiltersForCustomer(ctx, custID, false)
	if err != nil {
		return nil, err
	}
	for i := range filters {
		if filters[i].PeerID.Valid {
			filters[i].Peer, _ = r.customer(ctx, filters[i].PeerID.Int64)
		}
		if filters[i].VlanID.Valid {
			filters[i].Vlan, _ = ir.VlanByID(ctx, filters[i].VlanID.Int64)
		}
	}
	return filters, nil
}

func (r *RoutingRepo) customer(ctx context.Context, id int64) (*models.Customer, error) {
	var c models.Customer
	if err := get(ctx, r.db, &c, "SELECT "+customerCols+" FROM cust c WHERE c.id = ?", id); err != nil {
		return nil, err
	}
	return &c, nil
}

// CreateRSFilter inserts a staged filter.
func (r *RoutingRepo) CreateRSFilter(ctx context.Context, f *models.RouteServerFilter) error {
	now := db.Now()
	var maxOrder db.NullInt64
	_ = get(ctx, r.db, &maxOrder, "SELECT MAX(order_by) FROM route_server_filters WHERE customer_id = ?", f.CustomerID.Int64)
	order := maxOrder.Or(0) + 1
	res, err := r.db.ExecContext(ctx, `INSERT INTO route_server_filters (customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol,
		action_advertise, action_receive, enabled, order_by, live, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.CustomerID, f.PeerID, f.VlanID, f.ReceivedPrefix, f.AdvertisedPrefix, f.Protocol, f.ActionAdvertise, f.ActionReceive, f.Enabled, order, f.Live, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	f.ID = id
	f.OrderBy = order
	return nil
}

// UpdateRSFilter persists a staged filter.
func (r *RoutingRepo) UpdateRSFilter(ctx context.Context, f *models.RouteServerFilter) error {
	_, err := r.db.ExecContext(ctx, `UPDATE route_server_filters SET peer_id=?, vlan_id=?, received_prefix=?, advertised_prefix=?, protocol=?,
		action_advertise=?, action_receive=?, enabled=?, updated_at=? WHERE id=?`,
		f.PeerID, f.VlanID, f.ReceivedPrefix, f.AdvertisedPrefix, f.Protocol, f.ActionAdvertise, f.ActionReceive, f.Enabled, db.Now(), f.ID)
	return err
}

// DeleteRSFilter removes a staged filter.
func (r *RoutingRepo) DeleteRSFilter(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM route_server_filters WHERE id = ?", id)
	return err
}

// RSFilterRevert copies prod → staged for a customer.
func (r *RoutingRepo) RSFilterRevert(ctx context.Context, custID int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM route_server_filters WHERE customer_id = ?", custID); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO route_server_filters (customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol,
		action_advertise, action_receive, enabled, order_by, live, created_at, updated_at)
		SELECT customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol, action_advertise, action_receive, enabled, order_by, live, NOW(), NOW()
		FROM route_server_filters_prod WHERE customer_id = ?`, custID)
	return err
}

// RSFilterCommit copies staged → prod for a customer.
func (r *RoutingRepo) RSFilterCommit(ctx context.Context, custID int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM route_server_filters_prod WHERE customer_id = ?", custID); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO route_server_filters_prod (customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol,
		action_advertise, action_receive, enabled, order_by, live, created_at, updated_at)
		SELECT customer_id, peer_id, vlan_id, received_prefix, advertised_prefix, protocol, action_advertise, action_receive, enabled, order_by, live, NOW(), NOW()
		FROM route_server_filters WHERE customer_id = ?`, custID)
	return err
}

// RSFiltersInSync reports whether staged == prod (ignoring ids/timestamps/live).
func (r *RoutingRepo) RSFiltersInSync(ctx context.Context, custID int64) (bool, error) {
	type cmp struct {
		Peer, Vlan, Recv, Adv, Proto, AdvAct, RecvAct db.NullString
		Enabled                                       bool
		Order                                         int64 `db:"order_by"`
	}
	q := `SELECT CAST(peer_id AS CHAR) peer, CAST(vlan_id AS CHAR) vlan, received_prefix recv, advertised_prefix adv, CAST(protocol AS CHAR) proto,
		action_advertise advact, action_receive recvact, enabled, order_by FROM `
	var a, b []cmp
	if err := selectRows(ctx, r.db, &a, q+"route_server_filters WHERE customer_id = ? ORDER BY order_by", custID); err != nil {
		return false, err
	}
	if err := selectRows(ctx, r.db, &b, q+"route_server_filters_prod WHERE customer_id = ? ORDER BY order_by", custID); err != nil {
		return false, err
	}
	if len(a) != len(b) {
		return false, nil
	}
	for i := range a {
		if a[i] != b[i] {
			return false, nil
		}
	}
	return true, nil
}

// RSFilterChangeOrder swaps a filter with its neighbour.
func (r *RoutingRepo) RSFilterChangeOrder(ctx context.Context, id int64, up bool) error {
	var f models.RouteServerFilter
	err := get(ctx, r.db, &f, "SELECT * FROM route_server_filters WHERE id = ?", id)
	if err != nil {
		return err
	}
	cmp := ">"
	order := "ASC"
	if !up {
		cmp = "<"
		order = "DESC"
	}
	var other models.RouteServerFilter
	err = get(ctx, r.db, &other, "SELECT * FROM route_server_filters WHERE customer_id = ? AND order_by "+cmp+" ? ORDER BY order_by "+order+" LIMIT 1", f.CustomerID.Int64, f.OrderBy)
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	_, err = r.db.ExecContext(ctx, "UPDATE route_server_filters SET order_by = ? WHERE id = ?", other.OrderBy, f.ID)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, "UPDATE route_server_filters SET order_by = ? WHERE id = ?", f.OrderBy, other.ID)
	return err
}

// RSFilterToggleEnable flips enabled.
func (r *RoutingRepo) RSFilterToggleEnable(ctx context.Context, id int64, enable bool) error {
	_, err := r.db.ExecContext(ctx, "UPDATE route_server_filters SET enabled = ?, updated_at = ? WHERE id = ?", enable, db.Now(), id)
	return err
}
