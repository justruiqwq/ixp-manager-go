package store

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// SwitchRepo handles switch, switchport, cabinet, location, vendor,
// console_server and consoleserverconnection.
type SwitchRepo struct {
	db *sqlx.DB
}

// SwitchByID loads a switch by id.
func (r *SwitchRepo) SwitchByID(ctx context.Context, id int64) (*models.Switcher, error) {
	var s models.Switcher
	if err := get(ctx, r.db, &s, "SELECT * FROM switch WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &s, nil
}

// SwitchByName loads a switch by name.
func (r *SwitchRepo) SwitchByName(ctx context.Context, name string) (*models.Switcher, error) {
	var s models.Switcher
	if err := get(ctx, r.db, &s, "SELECT * FROM switch WHERE name = ?", name); err != nil {
		return nil, err
	}
	return &s, nil
}

// SwitchesActive lists active switches.
func (r *SwitchRepo) SwitchesActive(ctx context.Context) ([]models.Switcher, error) {
	var out []models.Switcher
	err := selectRows(ctx, r.db, &out, "SELECT * FROM switch WHERE active = 1 ORDER BY name")
	return out, err
}

// AllSwitches lists all switches with cabinet/location/vendor loaded.
func (r *InfraRepo) AllSwitches(ctx context.Context) []SwitchHierarchy {
	var sws []models.Switcher
	if err := selectRows(ctx, r.db, &sws, "SELECT * FROM switch ORDER BY name"); err != nil {
		return nil
	}
	out := make([]SwitchHierarchy, 0, len(sws))
	for _, s := range sws {
		h := SwitchHierarchy{Switcher: s}
		if s.CabinetID.Valid {
			if c, err := r.CabinetByID(ctx, s.CabinetID.Int64); err == nil {
				h.Cabinet = c
				h.Location = c.Location
			}
		}
		if s.VendorID.Valid {
			if v, err := r.VendorByID(ctx, s.VendorID.Int64); err == nil {
				h.Vendor = v
			}
		}
		out = append(out, h)
	}
	return out
}

// SwitchesAll lists all switches.
func (r *SwitchRepo) SwitchesAll(ctx context.Context) ([]models.Switcher, error) {
	var out []models.Switcher
	err := selectRows(ctx, r.db, &out, "SELECT * FROM switch ORDER BY name")
	return out, err
}

// SwitchesToPoll lists active switches with polling enabled.
func (r *SwitchRepo) SwitchesToPoll(ctx context.Context) ([]models.Switcher, error) {
	var out []models.Switcher
	err := selectRows(ctx, r.db, &out, "SELECT * FROM switch WHERE active = 1 AND poll = 1 ORDER BY name")
	return out, err
}

// SwitchesForInfrastructure lists switches of an infrastructure.
func (r *SwitchRepo) SwitchesForInfrastructure(ctx context.Context, infraID int64) ([]models.Switcher, error) {
	var out []models.Switcher
	err := selectRows(ctx, r.db, &out, "SELECT * FROM switch WHERE infrastructure = ? ORDER BY name", infraID)
	return out, err
}

// SwitchList is the provisioner switch list row.
type SwitchList struct {
	Name           db.NullString `db:"name" json:"name"`
	ID             int64         `db:"id" json:"id"`
	Infrastructure db.NullInt64  `db:"infrastructure" json:"infrastructure"`
	Active         db.NullBool   `db:"active" json:"active"`
}

// SwitchList mirrors SwitcherAggregator provisioner list.
func (r *SwitchRepo) SwitchList(ctx context.Context) ([]SwitchList, error) {
	var out []SwitchList
	err := selectRows(ctx, r.db, &out, `SELECT s.name AS name, s.id AS id, i.id AS infrastructure, s.active AS active
		FROM switch s LEFT JOIN infrastructure AS i ON s.infrastructure = i.id ORDER BY i.id, s.id ASC`)
	return out, err
}

// SwitchPorts lists all ports of a switch.
func (r *SwitchRepo) SwitchPorts(ctx context.Context, switchID int64) ([]models.SwitchPort, error) {
	var out []models.SwitchPort
	err := selectRows(ctx, r.db, &out, "SELECT * FROM switchport WHERE switchid = ? ORDER BY id", switchID)
	return out, err
}

// PortWithHierarchy loads a port + switch + cabinet + location.
func (r *SwitchRepo) PortWithHierarchy(ctx context.Context, spID int64) (*models.SwitchPort, *models.Switcher, *models.Cabinet, *models.Location, error) {
	var sp models.SwitchPort
	if err := get(ctx, r.db, &sp, "SELECT * FROM switchport WHERE id = ?", spID); err != nil {
		return nil, nil, nil, nil, err
	}
	var sw *models.Switcher
	var cab *models.Cabinet
	var loc *models.Location
	if sp.SwitchID.Valid {
		var s models.Switcher
		if err := get(ctx, r.db, &s, "SELECT * FROM switch WHERE id = ?", sp.SwitchID.Int64); err == nil {
			sw = &s
			sp.Switcher = sw
			if s.CabinetID.Valid {
				var c models.Cabinet
				if err := get(ctx, r.db, &c, "SELECT * FROM cabinet WHERE id = ?", s.CabinetID.Int64); err == nil {
					cab = &c
					s.Cabinet = cab
					if c.LocationID.Valid {
						var l models.Location
						if err := get(ctx, r.db, &l, "SELECT * FROM location WHERE id = ?", c.LocationID.Int64); err == nil {
							loc = &l
							c.Location = loc
						}
					}
				}
			}
		}
	}
	return &sp, sw, cab, loc, nil
}

// PortByID loads a switch port.
func (r *SwitchRepo) PortByID(ctx context.Context, id int64) (*models.SwitchPort, error) {
	var sp models.SwitchPort
	if err := get(ctx, r.db, &sp, "SELECT * FROM switchport WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &sp, nil
}

// PortsWithPIForSwitch lists ports with PI info (api switch/{s}/ports).
type PortWithPI struct {
	Name     db.NullString `db:"name" json:"name"`
	PortType db.NullInt64  `db:"porttype" json:"porttype"`
	ID       int64         `db:"id" json:"id"`
	PiID     *int64        `db:"pi_id" json:"pi_id"`
}

// PortsWithPI mirrors SwitcherAggregator::allPorts().
func (r *SwitchRepo) PortsWithPI(ctx context.Context, switchID int64, types []int, excludeIDs []int64, joinPI, piNull bool) ([]PortWithPI, error) {
	q := "SELECT sp.name AS name, sp.type AS porttype, sp.id AS id"
	if joinPI {
		q += ", pi.id AS pi_id"
	}
	q += " FROM switchport sp"
	if joinPI {
		q += " LEFT JOIN physicalinterface pi ON pi.switchportid = sp.id"
	}
	q += " WHERE sp.switchid = ?"
	args := []any{switchID}
	if piNull {
		q += " AND pi.id IS NULL"
	}
	if len(types) > 0 {
		q += " AND sp.type IN (" + placeholders(len(types)) + ")"
		args = append(args, intArgs(types)...)
	}
	if len(excludeIDs) > 0 {
		q += " AND sp.id NOT IN (" + placeholders(len(excludeIDs)) + ")"
		args = append(args, intArgs(excludeIDs)...)
	}
	q += " ORDER BY sp.id"
	var out []PortWithPI
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// PortCustomer is the result of api switch-port/{sp}/customer.
type PortCustomer struct {
	Nb   int64         `db:"nb" json:"nb"`
	ID   db.NullInt64  `db:"id" json:"id"`
	Name db.NullString `db:"name" json:"name"`
}

// PortCustomer finds the customer attached via a PI to a switch port.
func (r *SwitchRepo) PortCustomer(ctx context.Context, spID int64) (*PortCustomer, error) {
	var pc PortCustomer
	if err := get(ctx, r.db, &pc, `SELECT COUNT(c.id) as nb, c.id, c.name FROM switchport AS sp
		LEFT JOIN physicalinterface pi ON pi.switchportid = sp.id
		LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid
		LEFT JOIN cust c ON c.id = vi.custid
		WHERE sp.id = ? GROUP BY c.id`, spID); err != nil {
		return nil, err
	}
	return &pc, nil
}

// PortPhysicalInterfaceByID loads a PI by id with its switch hierarchy.
func (r *SwitchRepo) PortPhysicalInterfaceByID(ctx context.Context, id int64) (*PIWithSwitch, error) {
	var pi models.PhysicalInterface
	if err := get(ctx, r.db, &pi, "SELECT * FROM physicalinterface WHERE id = ?", id); err != nil {
		return nil, err
	}
	out := &PIWithSwitch{PhysicalInterface: pi}
	if pi.SwitchPortID.Valid {
		sp, sw, cab, loc, err := r.PortWithHierarchy(ctx, pi.SwitchPortID.Int64)
		if err != nil {
			return nil, err
		}
		out.SwitchPort, out.Switcher, out.Cabinet, out.Location = sp, sw, cab, loc
	}
	return out, nil
}

// PortPhysicalInterface returns the PI on a switch port.
func (r *SwitchRepo) PortPhysicalInterface(ctx context.Context, spID int64) (*models.PhysicalInterface, error) {
	var pi models.PhysicalInterface
	if err := get(ctx, r.db, &pi, "SELECT * FROM physicalinterface WHERE switchportid = ? LIMIT 1", spID); err != nil {
		return nil, err
	}
	return &pi, nil
}

// PortForPPP is a port option for patch panel port allocation.
type PortForPPP struct {
	Name db.NullString `db:"name" json:"name"`
	Type db.NullInt64  `db:"type" json:"type"`
	ID   int64         `db:"id" json:"id"`
}

// PortsForPPP lists ports for a switch usable for patch panel allocation.
func (r *SwitchRepo) PortsForPPP(ctx context.Context, switchID int64, custID int64, excludeSPID int64) ([]PortForPPP, error) {
	q := `SELECT sp.name AS name, sp.type AS type, sp.id AS id FROM switchport sp
		LEFT JOIN patch_panel_port ppp ON ppp.switch_port_id = sp.id`
	args := []any{}
	if custID != 0 {
		q += ` LEFT JOIN physicalinterface pi ON pi.switchportid = sp.id
			LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid`
	}
	q += " WHERE sp.switchid = ?"
	args = append(args, switchID)
	if custID != 0 {
		q += " AND vi.custid = ?"
		args = append(args, custID)
	} else if excludeSPID == 0 {
		q += " AND ppp.switch_port_id IS NULL"
	}
	if excludeSPID != 0 {
		q += " AND sp.id != ?"
		args = append(args, excludeSPID)
	}
	q += " ORDER BY sp.id"
	var out []PortForPPP
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// PortsPrewired lists ports with no PI, no PPP and type unset/peering.
func (r *SwitchRepo) PortsPrewired(ctx context.Context, switchID int64, excludeSPID int64) ([]PortForPPP, error) {
	q := `SELECT sp.name AS name, sp.type AS type, sp.id AS id FROM switchport sp
		LEFT JOIN patch_panel_port ppp ON ppp.switch_port_id = sp.id
		WHERE sp.switchid = ? AND sp.id NOT IN (SELECT pi.switchportid FROM physicalinterface pi WHERE pi.switchportid IS NOT NULL)
		AND ppp.switch_port_id IS NULL AND sp.type IN (0,1)`
	args := []any{switchID}
	if excludeSPID != 0 {
		q += " AND sp.id != ?"
		args = append(args, excludeSPID)
	}
	q += " ORDER BY sp.id"
	var out []PortForPPP
	err := selectRows(ctx, r.db, &out, q, args...)
	return out, err
}

// UpdateSwitch persists SNMP-polled switch fields.
func (r *SwitchRepo) UpdateSwitch(ctx context.Context, s *models.Switcher) error {
	_, err := r.db.ExecContext(ctx, `UPDATE switch SET cabinetid=?, vendorid=?, name=?, ipv4addr=?, ipv6addr=?, snmppasswd=?, infrastructure=?,
		model=?, active=?, notes=?, hostname=?, os=?, osDate=?, osVersion=?, serialNumber=?, lastPolled=?, mauSupported=?, asn=?,
		loopback_ip=?, loopback_name=?, mgmt_mac_address=?, snmp_engine_time=?, snmp_system_uptime=?, snmp_engine_boots=?, poll=?, updated_at=?
		WHERE id=?`,
		s.CabinetID, s.VendorID, s.Name, s.IPv4Addr, s.IPv6Addr, s.SNMPPasswd, s.Infrastructure, s.Model, s.Active, s.Notes, s.Hostname,
		s.OS, s.OSDate, s.OSVersion, s.SerialNumber, s.LastPolled, s.MauSupported, s.ASN, s.LoopbackIP, s.LoopbackName, s.MgmtMACAddress,
		s.SNMPEngineTime, s.SNMPSystemUptime, s.SNMPEngineBoots, s.Poll, db.Now(), s.ID)
	return err
}

// UpdatePort persists SNMP-polled switch port fields.
func (r *SwitchRepo) UpdatePort(ctx context.Context, sp *models.SwitchPort) error {
	_, err := r.db.ExecContext(ctx, `UPDATE switchport SET switchid=?, type=?, name=?, ifName=?, ifAlias=?, ifHighSpeed=?, ifMtu=?, ifPhysAddress=?,
		ifAdminStatus=?, ifOperStatus=?, ifLastChange=?, lastSnmpPoll=?, ifIndex=?, active=?, lagIfIndex=?, mauType=?, mauState=?,
		mauAvailability=?, mauJacktype=?, mauAutoNegSupported=?, mauAutoNegAdminState=?, updated_at=? WHERE id=?`,
		sp.SwitchID, sp.Type, sp.Name, sp.IfName, sp.IfAlias, sp.IfHighSpeed, sp.IfMtu, sp.IfPhysAddress, sp.IfAdminStatus, sp.IfOperStatus,
		sp.IfLastChange, sp.LastSnmpPoll, sp.IfIndex, sp.Active, sp.LagIfIndex, sp.MauType, sp.MauState, sp.MauAvailability, sp.MauJacktype,
		sp.MauAutoNegSupported, sp.MauAutoNegAdminState, db.Now(), sp.ID)
	return err
}

// CreatePort inserts a switch port discovered via SNMP.
func (r *SwitchRepo) CreatePort(ctx context.Context, sp *models.SwitchPort) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO switchport (switchid, type, name, ifName, ifAlias, ifHighSpeed, ifMtu, ifPhysAddress, ifAdminStatus,
		ifOperStatus, ifLastChange, lastSnmpPoll, ifIndex, active, lagIfIndex, mauType, mauState, mauAvailability, mauJacktype, mauAutoNegSupported,
		mauAutoNegAdminState, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sp.SwitchID, sp.Type, sp.Name, sp.IfName, sp.IfAlias, sp.IfHighSpeed, sp.IfMtu, sp.IfPhysAddress, sp.IfAdminStatus, sp.IfOperStatus,
		sp.IfLastChange, sp.LastSnmpPoll, sp.IfIndex, true, sp.LagIfIndex, sp.MauType, sp.MauState, sp.MauAvailability, sp.MauJacktype,
		sp.MauAutoNegSupported, sp.MauAutoNegAdminState, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	sp.ID = id
	return nil
}

// ---- Infrastructure / location / cabinet / vendor ----

// InfraRepo handles infrastructure, location, cabinet, vendor.
type InfraRepo struct {
	db *sqlx.DB
}

// Infrastructures lists all infrastructures.
func (r *InfraRepo) Infrastructures(ctx context.Context) ([]models.Infrastructure, error) {
	var out []models.Infrastructure
	err := selectRows(ctx, r.db, &out, "SELECT * FROM infrastructure ORDER BY id")
	return out, err
}

// InfraByID loads one infrastructure.
func (r *InfraRepo) InfraByID(ctx context.Context, id int64) (*models.Infrastructure, error) {
	var i models.Infrastructure
	if err := get(ctx, r.db, &i, "SELECT * FROM infrastructure WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &i, nil
}

// InfraByShortname loads one infrastructure by shortname.
func (r *InfraRepo) InfraByShortname(ctx context.Context, shortname string) (*models.Infrastructure, error) {
	var i models.Infrastructure
	if err := get(ctx, r.db, &i, "SELECT * FROM infrastructure WHERE shortname = ? LIMIT 1", shortname); err != nil {
		return nil, err
	}
	return &i, nil
}

// CreateInfra inserts an infrastructure.
func (r *InfraRepo) CreateInfra(ctx context.Context, i *models.Infrastructure) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO infrastructure (name, shortname, isPrimary, peeringdb_ix_id, ixf_ix_id, exclude_from_ixf_export, country, notes, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, i.Name, i.Shortname, i.IsPrimary, i.PeeringDBIxID, i.IXFIxID, i.ExcludeFromIXFExport, i.Country, i.Notes, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	i.ID = id
	return nil
}

// Locations lists all locations.
func (r *InfraRepo) Locations(ctx context.Context) ([]models.Location, error) {
	var out []models.Location
	err := selectRows(ctx, r.db, &out, "SELECT * FROM location ORDER BY name")
	return out, err
}

// LocationByID loads a location.
func (r *InfraRepo) LocationByID(ctx context.Context, id int64) (*models.Location, error) {
	var l models.Location
	if err := get(ctx, r.db, &l, "SELECT * FROM location WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &l, nil
}

// Cabinets lists all cabinets.
func (r *InfraRepo) Cabinets(ctx context.Context) ([]models.Cabinet, error) {
	var out []models.Cabinet
	err := selectRows(ctx, r.db, &out, "SELECT * FROM cabinet ORDER BY name")
	return out, err
}

// CabinetByID loads a cabinet with its location.
func (r *InfraRepo) CabinetByID(ctx context.Context, id int64) (*models.Cabinet, error) {
	var c models.Cabinet
	if err := get(ctx, r.db, &c, "SELECT * FROM cabinet WHERE id = ?", id); err != nil {
		return nil, err
	}
	if c.LocationID.Valid {
		var l models.Location
		if err := get(ctx, r.db, &l, "SELECT * FROM location WHERE id = ?", c.LocationID.Int64); err == nil {
			c.Location = &l
		}
	}
	return &c, nil
}

// Vendors lists all vendors.
func (r *InfraRepo) Vendors(ctx context.Context) ([]models.Vendor, error) {
	var out []models.Vendor
	err := selectRows(ctx, r.db, &out, "SELECT * FROM vendor ORDER BY name")
	return out, err
}

// VendorByID loads a vendor.
func (r *InfraRepo) VendorByID(ctx context.Context, id int64) (*models.Vendor, error) {
	var v models.Vendor
	if err := get(ctx, r.db, &v, "SELECT * FROM vendor WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &v, nil
}

// NetworkInfoForInfra lists networkinfo for export_to_ixf VLANs of an infra.
type NetworkInfoRow struct {
	ID       int64         `db:"id" json:"id"`
	Name     db.NullString `db:"name" json:"name"`
	VlanID   int64         `db:"vlanid" json:"vlanid"`
	VlanName db.NullString `db:"vlan_name" json:"vlan_name"`
	Protocol int64         `db:"protocol" json:"protocol"`
	Network  db.NullString `db:"network" json:"network"`
	Masklen  db.NullInt64  `db:"masklen" json:"masklen"`
}

// NetworkInfoForInfra mirrors the IXF vlan query.
func (r *InfraRepo) NetworkInfoForInfra(ctx context.Context, infraID int64) ([]NetworkInfoRow, error) {
	var out []NetworkInfoRow
	err := selectRows(ctx, r.db, &out, `SELECT ni.id, v.name, ni.vlanid, v.name AS vlan_name, ni.protocol, ni.network, ni.masklen
		FROM networkinfo ni JOIN vlan v ON v.id = ni.vlanid WHERE v.infrastructureid = ? AND v.export_to_ixf = 1 ORDER BY ni.id`, infraID)
	return out, err
}

// SwitchesWithHierarchy lists active switches with cabinet+location for the IXF export.
type SwitchHierarchy struct {
	models.Switcher
	Cabinet  *models.Cabinet
	Location *models.Location
	Vendor   *models.Vendor
}

// SwitchesForInfraWithHierarchy loads switches for an infrastructure with relations.
func (r *InfraRepo) SwitchesForInfraWithHierarchy(ctx context.Context, infraID int64) ([]SwitchHierarchy, error) {
	var sws []models.Switcher
	if err := selectRows(ctx, r.db, &sws, "SELECT * FROM switch WHERE infrastructure = ? AND active = 1 ORDER BY name", infraID); err != nil {
		return nil, err
	}
	out := make([]SwitchHierarchy, 0, len(sws))
	for _, s := range sws {
		h := SwitchHierarchy{Switcher: s}
		if s.CabinetID.Valid {
			c, err := r.CabinetByID(ctx, s.CabinetID.Int64)
			if err != nil {
				return nil, err
			}
			h.Cabinet = c
			h.Location = c.Location
		}
		if s.VendorID.Valid {
			v, err := r.VendorByID(ctx, s.VendorID.Int64)
			if err != nil {
				return nil, err
			}
			h.Vendor = v
		}
		out = append(out, h)
	}
	return out, nil
}

// CreateCabinet inserts a cabinet.
func (r *InfraRepo) CreateCabinet(ctx context.Context, c *models.Cabinet) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO cabinet (locationid, name, colocation, height, type, notes, u_counts_from, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		c.LocationID, c.Name, c.Colocation, c.Height, c.Type, c.Notes, c.UCountsFrom, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	c.ID = id
	return nil
}

// CreateLocation inserts a location.
func (r *InfraRepo) CreateLocation(ctx context.Context, l *models.Location) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO location (name, shortname, tag, address, nocphone, nocfax, nocemail, officephone, officefax, officeemail, notes, pdb_facility_id, city, country, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		l.Name, l.Shortname, l.Tag, l.Address, l.NocPhone, l.NocFax, l.NocEmail, l.OfficePhone, l.OfficeFax, l.OfficeEmail, l.Notes, l.PdbFacilityID, l.City, l.Country, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	l.ID = id
	return nil
}

// CreateVendor inserts a vendor.
func (r *InfraRepo) CreateVendor(ctx context.Context, v *models.Vendor) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO vendor (name, shortname, nagios_name, bundle_name, created_at, updated_at) VALUES (?,?,?,?,?,?)",
		v.Name, v.Shortname, v.NagiosName, v.BundleName, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	v.ID = id
	return nil
}

// CreateSwitch inserts a switch.
func (r *InfraRepo) CreateSwitch(ctx context.Context, s *models.Switcher) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, `INSERT INTO switch (cabinetid, vendorid, name, ipv4addr, ipv6addr, snmppasswd, infrastructure, model, active, notes, hostname, os, osDate, osVersion, serialNumber, lastPolled, mauSupported, asn, loopback_ip, loopback_name, mgmt_mac_address, snmp_engine_time, snmp_system_uptime, snmp_engine_boots, poll, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.CabinetID, s.VendorID, s.Name, s.IPv4Addr, s.IPv6Addr, s.SNMPPasswd, s.Infrastructure, s.Model, s.Active, s.Notes, s.Hostname, s.OS,
		s.OSDate, s.OSVersion, s.SerialNumber, s.LastPolled, s.MauSupported, s.ASN, s.LoopbackIP, s.LoopbackName, s.MgmtMACAddress,
		s.SNMPEngineTime, s.SNMPSystemUptime, s.SNMPEngineBoots, s.Poll, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	s.ID = id
	return nil
}

// SwitchExists checks name/hostname uniqueness.
func (r *InfraRepo) SwitchExists(ctx context.Context, name, hostname string, excludeID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, "SELECT COUNT(*) FROM switch WHERE (name = ? OR hostname = ?) AND id != ?", name, hostname, excludeID)
	return n > 0, err
}

// unused import guard
var _ = strings.TrimSpace
