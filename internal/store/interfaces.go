package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
	"ixpm/internal/models"
)

// InterfaceRepo handles virtualinterface, physicalinterface,
// vlaninterface, l2address, macaddress, ipv4address, ipv6address and vlan.
type InterfaceRepo struct {
	db *sqlx.DB
}

const vlanCols = `v.id, v.name, v.number, v.notes, v.private, v.infrastructureid, v.peering_matrix, v.peering_manager, v.export_to_ixf, v.config_name, v.created_at, v.updated_at`

// ---- VLANs ----

// VlanByID loads a VLAN with its infrastructure.
func (r *InterfaceRepo) VlanByID(ctx context.Context, id int64) (*models.Vlan, error) {
	var v models.Vlan
	if err := get(ctx, r.db, &v, "SELECT "+vlanCols+" FROM vlan v WHERE v.id = ?", id); err != nil {
		return nil, err
	}
	var infra models.Infrastructure
	if err := get(ctx, r.db, &infra, "SELECT * FROM infrastructure WHERE id = ?", v.InfrastructureID); err == nil {
		v.Infrastructure = &infra
	}
	return &v, nil
}

// VlansAll lists all VLANs.
func (r *InterfaceRepo) VlansAll(ctx context.Context) ([]models.Vlan, error) {
	var out []models.Vlan
	err := selectRows(ctx, r.db, &out, "SELECT "+vlanCols+" FROM vlan v ORDER BY v.id")
	return out, err
}

// VlansPublicProduction lists public (export_to_ixf) VLANs.
func (r *InterfaceRepo) VlansPublicProduction(ctx context.Context) ([]models.Vlan, error) {
	var out []models.Vlan
	err := selectRows(ctx, r.db, &out, "SELECT "+vlanCols+" FROM vlan v WHERE v.private = 0 AND v.export_to_ixf = 1 ORDER BY v.number")
	return out, err
}

// VlansForInfrastructure lists VLANs of an infrastructure.
func (r *InterfaceRepo) VlansForInfrastructure(ctx context.Context, infraID int64) ([]models.Vlan, error) {
	var out []models.Vlan
	err := selectRows(ctx, r.db, &out, "SELECT "+vlanCols+" FROM vlan v WHERE v.infrastructureid = ? ORDER BY v.number", infraID)
	return out, err
}

// VlansForSwitch lists VLANs (name, tag, private, config_name) reachable
// from a switch via its infrastructure.
func (r *InterfaceRepo) VlansForSwitch(ctx context.Context, switchID int64) ([]map[string]any, error) {
	var rows []struct {
		Name       db.NullString `db:"name"`
		Tag        db.NullInt64  `db:"tag"`
		Private    bool          `db:"private"`
		ConfigName db.NullString `db:"config_name"`
	}
	err := selectRows(ctx, r.db, &rows, `SELECT v.name, v.number as tag, v.private, v.config_name FROM vlan AS v
		LEFT JOIN infrastructure AS i ON v.infrastructureid = i.id
		LEFT JOIN switch AS s ON s.infrastructure = i.id
		WHERE s.id = ? ORDER BY v.config_name`, switchID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		var cn any
		if row.ConfigName.Valid {
			cn = row.ConfigName.String
		}
		var tag any
		if row.Tag.Valid {
			tag = row.Tag.Int64
		}
		var name any
		if row.Name.Valid {
			name = row.Name.String
		}
		out = append(out, map[string]any{
			"name": name, "tag": tag, "private": row.Private, "config_name": cn,
		})
	}
	return out, nil
}

// ---- Virtual interfaces ----

// VirtualInterfaceByID loads a VI.
func (r *InterfaceRepo) VirtualInterfaceByID(ctx context.Context, id int64) (*models.VirtualInterface, error) {
	var vi models.VirtualInterface
	if err := get(ctx, r.db, &vi, "SELECT * FROM virtualinterface WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &vi, nil
}

// VirtualInterfacesForCustomer lists a customer's VIs.
func (r *InterfaceRepo) VirtualInterfacesForCustomer(ctx context.Context, custID int64) ([]models.VirtualInterface, error) {
	var out []models.VirtualInterface
	err := selectRows(ctx, r.db, &out, "SELECT * FROM virtualinterface WHERE custid = ? ORDER BY id", custID)
	return out, err
}

// VlanInterfacesFor loads the VLIs of a VI with VLAN, addresses and L2 addresses.
func (r *InterfaceRepo) VlanInterfacesFor(ctx context.Context, viID int64) ([]VlanInterfaceFull, error) {
	var vlis []models.VlanInterface
	if err := selectRows(ctx, r.db, &vlis, "SELECT * FROM vlaninterface WHERE virtualinterfaceid = ? ORDER BY id", viID); err != nil {
		return nil, err
	}
	out := make([]VlanInterfaceFull, 0, len(vlis))
	for _, vli := range vlis {
		vf := VlanInterfaceFull{VlanInterface: vli}
		var err error
		if vli.VlanID.Valid {
			vf.Vlan, err = r.VlanByID(ctx, vli.VlanID.Int64)
			if err != nil {
				return nil, err
			}
		}
		if vli.IPv4AddressID.Valid {
			var a models.IPv4Address
			if err = get(ctx, r.db, &a, "SELECT * FROM ipv4address WHERE id = ?", vli.IPv4AddressID.Int64); err == nil {
				vf.IPv4Address = &a
			} else if !IsNotFound(err) {
				return nil, err
			}
		}
		if vli.IPv6AddressID.Valid {
			var a models.IPv6Address
			if err = get(ctx, r.db, &a, "SELECT * FROM ipv6address WHERE id = ?", vli.IPv6AddressID.Int64); err == nil {
				vf.IPv6Address = &a
			} else if !IsNotFound(err) {
				return nil, err
			}
		}
		if vf.Layer2Addresses, err = r.Layer2AddressesFor(ctx, vli.ID); err != nil {
			return nil, err
		}
		vf.VirtualInterface = nil
		out = append(out, vf)
	}
	return out, nil
}

// PhysicalInterfacesFor lists the PIs of a VI with switch port + switch hierarchy.
func (r *InterfaceRepo) PhysicalInterfacesFor(ctx context.Context, viID int64) ([]PhysicalInterfaceFull, error) {
	var pis []models.PhysicalInterface
	if err := selectRows(ctx, r.db, &pis, "SELECT * FROM physicalinterface WHERE virtualinterfaceid = ? ORDER BY id", viID); err != nil {
		return nil, err
	}
	out := make([]PhysicalInterfaceFull, 0, len(pis))
	for _, pi := range pis {
		pf := PhysicalInterfaceFull{PhysicalInterface: pi}
		if pi.SwitchPortID.Valid {
			sp, sw, cab, loc, err := r.switchHierarchy(ctx, pi.SwitchPortID.Int64)
			if err != nil {
				return nil, err
			}
			pf.SwitchPort, pf.Switcher, pf.Cabinet, pf.Location = sp, sw, cab, loc
			pf.PhysicalInterface.SwitchPort = sp
		}
		out = append(out, pf)
	}
	return out, nil
}

// switchHierarchy loads a switch port and its switch → cabinet → location.
func (r *InterfaceRepo) switchHierarchy(ctx context.Context, spID int64) (*models.SwitchPort, *models.Switcher, *models.Cabinet, *models.Location, error) {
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

// ---- VlanInterface ----

// VlanInterfaceByID loads a VLI (without relations).
func (r *InterfaceRepo) VlanInterfaceByID(ctx context.Context, id int64) (*models.VlanInterface, error) {
	var v models.VlanInterface
	if err := get(ctx, r.db, &v, "SELECT * FROM vlaninterface WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &v, nil
}

// VlanInterfaceFull loads a VLI with all relations (VI, VLAN, addresses, L2).
func (r *InterfaceRepo) VlanInterfaceFull(ctx context.Context, id int64) (*VlanInterfaceFull, *models.VirtualInterface, error) {
	vli, err := r.VlanInterfaceByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	out := VlanInterfaceFull{VlanInterface: *vli}
	var vi *models.VirtualInterface
	if vli.VirtualInterfaceID.Valid {
		vi, err = r.VirtualInterfaceByID(ctx, vli.VirtualInterfaceID.Int64)
		if err != nil {
			return nil, nil, err
		}
	}
	if vli.VlanID.Valid {
		if out.Vlan, err = r.VlanByID(ctx, vli.VlanID.Int64); err != nil {
			return nil, nil, err
		}
	}
	if vli.IPv4AddressID.Valid {
		var a models.IPv4Address
		if err = get(ctx, r.db, &a, "SELECT * FROM ipv4address WHERE id = ?", vli.IPv4AddressID.Int64); err == nil {
			out.IPv4Address = &a
		} else if !IsNotFound(err) {
			return nil, nil, err
		}
	}
	if vli.IPv6AddressID.Valid {
		var a models.IPv6Address
		if err = get(ctx, r.db, &a, "SELECT * FROM ipv6address WHERE id = ?", vli.IPv6AddressID.Int64); err == nil {
			out.IPv6Address = &a
		} else if !IsNotFound(err) {
			return nil, nil, err
		}
	}
	if out.Layer2Addresses, err = r.Layer2AddressesFor(ctx, vli.ID); err != nil {
		return nil, nil, err
	}
	return &out, vi, nil
}

// Layer2AddressesFor lists L2 addresses of a VLI.
func (r *InterfaceRepo) Layer2AddressesFor(ctx context.Context, vliID int64) ([]models.Layer2Address, error) {
	var out []models.Layer2Address
	err := selectRows(ctx, r.db, &out, "SELECT * FROM l2address WHERE vlan_interface_id = ? ORDER BY id", vliID)
	return out, err
}

// Layer2AddressByID loads an L2 address.
func (r *InterfaceRepo) Layer2AddressByID(ctx context.Context, id int64) (*models.Layer2Address, error) {
	var l models.Layer2Address
	if err := get(ctx, r.db, &l, "SELECT * FROM l2address WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &l, nil
}

// Layer2AddressExistsOnVlan reports whether a MAC already exists on a VLAN.
func (r *InterfaceRepo) Layer2AddressExistsOnVlan(ctx context.Context, mac string, vlanID int64) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM l2address AS l JOIN vlaninterface AS vli ON vli.id = l.vlan_interface_id
		JOIN vlan AS v ON v.id = vli.vlanid WHERE l.mac = ? AND v.id = ?`, mac, vlanID)
	return n > 0, err
}

// CreateLayer2Address inserts an L2 address.
func (r *InterfaceRepo) CreateLayer2Address(ctx context.Context, l *models.Layer2Address) error {
	now := db.Now()
	res, err := r.db.ExecContext(ctx, "INSERT INTO l2address (vlan_interface_id, mac, firstseen, lastseen, created_at, updated_at) VALUES (?,?,?,?,?,?)",
		l.VlanInterfaceID, l.MAC, now, now, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	l.ID = id
	l.CreatedAt = db.Time{Time: now}
	return nil
}

// DeleteLayer2Address removes an L2 address.
func (r *InterfaceRepo) DeleteLayer2Address(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM l2address WHERE id = ?", id)
	return err
}

// MacAddressesForVI lists learned MACs of a VI.
func (r *InterfaceRepo) MacAddressesForVI(ctx context.Context, viID int64) ([]models.MacAddress, error) {
	var out []models.MacAddress
	err := selectRows(ctx, r.db, &out, "SELECT * FROM macaddress WHERE virtualinterfaceid = ? ORDER BY mac", viID)
	return out, err
}

// ---- Addresses ----

// PIWithSwitch is a PI with its switch port, switch, cabinet and location
// (relation fields on the embedded models.PhysicalInterface).
type PIWithSwitch struct {
	models.PhysicalInterface
	Switcher *models.Switcher
	Cabinet  *models.Cabinet
	Location *models.Location
}

// IPAddressRow is a protocol-agnostic address row.
type IPAddressRow struct {
	ID      int64         `db:"id" json:"id"`
	Address db.NullString `db:"address" json:"address"`
	VlanID  db.NullInt64  `db:"vlanid" json:"vlanid"`
	VliID   db.NullInt64  `db:"vliid" json:"vliid"`
}

// VlanAddresses lists all addresses of a VLAN for a protocol, ordered
// numerically (VlanAggregator::ipAddresses).
func (r *InterfaceRepo) VlanAddresses(ctx context.Context, vlanID int64, protocol int) ([]IPAddressRow, error) {
	tbl := models.AddressTable(protocol)
	col := models.AddressColumn(protocol)
	aton := "INET_ATON"
	if protocol == models.ProtoIPv6 {
		aton = "INET6_ATON"
	}
	var out []IPAddressRow
	err := selectRows(ctx, r.db, &out, `SELECT `+tbl+`.id, `+tbl+`.address, `+tbl+`.vlanid, vli.id AS vliid
		FROM `+tbl+` LEFT JOIN vlaninterface vli ON vli.`+col+` = `+tbl+`.id
		WHERE `+tbl+`.vlanid = ? ORDER BY `+aton+`(`+tbl+`.address)`, vlanID)
	return out, err
}

// AddressUsedAcrossVlans lists customers/VLIs using an IP across VLANs.
type AddressUsage struct {
	CID              int64         `db:"cid" json:"cid"`
	CName            db.NullString `db:"cname" json:"cname"`
	CAutsys          db.NullInt64  `db:"cautsys" json:"cautsys"`
	CAbbreviatedName db.NullString `db:"cabbreviatedname" json:"cabbreviatedname"`
	VIID             db.NullInt64  `db:"viid" json:"viid"`
	VliID            db.NullInt64  `db:"vliid" json:"vliid"`
	VlanID           db.NullInt64  `db:"vid" json:"vid"`
	VlanName         db.NullString `db:"vname" json:"vname"`
	VlanNumber       db.NullInt64  `db:"vnumber" json:"vnumber"`
}

// AddressUsedAcrossVlans mirrors VlanAggregator::usedAcrossVlans().
func (r *InterfaceRepo) AddressUsedAcrossVlans(ctx context.Context, ip string) ([]AddressUsage, error) {
	tbl := "ipv4address"
	col := "ipv4addressid"
	if strings.Contains(ip, ":") {
		tbl, col = "ipv6address", "ipv6addressid"
	}
	var out []AddressUsage
	err := selectRows(ctx, r.db, &out, `SELECT c.id AS cid, c.name AS cname, c.autsys AS cautsys, c.abbreviatedName AS cabbreviatedname,
		vi.id AS viid, vli.id AS vliid, v.id AS vid, v.name AS vname, v.number AS vnumber
		FROM `+tbl+` a
		JOIN vlaninterface vli ON vli.`+col+` = a.id
		JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id
		JOIN cust c ON vi.custid = c.id
		JOIN vlan v ON vli.vlanid = v.id
		WHERE a.address = ? ORDER BY c.name`, ip)
	return out, err
}

// ArpaDetail is one row for the DNS arpa endpoint.
type ArpaDetail struct {
	Enabled  bool          `db:"enabled" json:"enabled"`
	Address  db.NullString `db:"address" json:"address"`
	Hostname db.NullString `db:"hostname" json:"hostname"`
	Aton     db.NullString `db:"aton" json:"aton"`
}

// ArpaDetails lists enabled VLIs with hostnames for a VLAN/protocol.
func (r *InterfaceRepo) ArpaDetails(ctx context.Context, vlanID int64, protocol int) ([]ArpaDetail, error) {
	tbl := models.AddressTable(protocol)
	col := models.AddressColumn(protocol)
	atonExpr := "CAST(INET_ATON(addr.address) AS CHAR)"
	if protocol == models.ProtoIPv6 {
		atonExpr = "HEX(INET6_ATON(addr.address))"
	}
	var out []ArpaDetail
	err := selectRows(ctx, r.db, &out, `SELECT vli.ipv`+protocolStr(protocol)+`enabled AS enabled, addr.address, vli.ipv`+protocolStr(protocol)+`hostname AS hostname,
		`+atonExpr+` AS aton FROM vlaninterface vli LEFT JOIN `+tbl+` addr ON addr.id = vli.`+col+`
		WHERE vli.vlanid = ? AND vli.ipv`+protocolStr(protocol)+`hostname IS NOT NULL AND vli.ipv`+protocolStr(protocol)+`hostname != '' ORDER BY aton`, vlanID)
	return out, err
}

// ---- Router config / IXF support ----

// SanitisedVLI is one entry of VlanInterfaceAggregator::sanitiseVlanInterfaces.
type SanitisedVLI struct {
	CID               int64    `json:"cid"`
	CName             string   `json:"cname"`
	AbrevCName        string   `json:"abrevcname"`
	CShortname        string   `json:"cshortname"`
	Autsys            int64    `json:"autsys"`
	GMaxPrefixes      int64    `json:"gmaxprefixes"`
	PeeringMacro      string   `json:"peeringmacro"`
	PeeringMacroV6    string   `json:"peeringmacrov6"`
	Vid               int64    `json:"vid"`
	Vtag              int64    `json:"vtag"`
	Vname             string   `json:"vname"`
	Viid              int64    `json:"viid"`
	Vliid             int64    `json:"vliid"`
	FVliid            string   `json:"fvliid"`
	MonitorRCBGP      bool     `json:"monitorrcbgp"`
	Bgpmd5secret      any      `json:"bgpmd5secret"`
	AS112Client       bool     `json:"as112client"`
	RSClient          bool     `json:"rsclient"`
	BusyHost          bool     `json:"busyhost"`
	IrrdbFilter       bool     `json:"irrdbfilter"`
	RSMoreSpecifics   bool     `json:"rsmorespecifics"`
	CanPing           bool     `json:"canping"`
	Address           string   `json:"address"`
	Sid               int64    `json:"sid"`
	Sname             string   `json:"sname"`
	CabID             int64    `json:"cabid"`
	CabName           string   `json:"cabname"`
	LocationID        int64    `json:"location_id"`
	LocationName      string   `json:"location_name"`
	LocationShortname string   `json:"location_shortname"`
	LocationTag       string   `json:"location_tag"`
	Protocol          int      `json:"protocol"`
	VlanID            int64    `json:"vlanid"`
	IsRouteServer     bool     `json:"is_route_server"`
	MaxPrefixes       int64    `json:"maxprefixes"`
	AllPeeringIPs     []string `json:"allpeeringips"`
}

// ForProto mirrors VlanInterfaceAggregator::forProto(): the flat rows used
// by nagios / smokeping config generation.
type ForProtoRow struct {
	CID               int64         `db:"cid"`
	CName             db.NullString `db:"cname"`
	AbrevCName        db.NullString `db:"abrevcname"`
	CShortname        db.NullString `db:"cshortname"`
	Autsys            db.NullInt64  `db:"autsys"`
	GMaxPrefixes      db.NullInt64  `db:"gmaxprefixes"`
	PeeringMacro      db.NullString `db:"peeringmacro"`
	PeeringMacroV6    db.NullString `db:"peeringmacrov6"`
	Vid               int64         `db:"vid"`
	Vtag              db.NullInt64  `db:"vtag"`
	Vname             db.NullString `db:"vname"`
	Viid              int64         `db:"viid"`
	Vliid             int64         `db:"vliid"`
	Enabled           bool          `db:"enabled"`
	Hostname          db.NullString `db:"hostname"`
	MonitorRCBGP      bool          `db:"monitorrcbgp"`
	Bgpmd5secret      db.NullString `db:"bgpmd5secret"`
	MaxBgpPrefix      db.NullInt64  `db:"maxbgpprefix"`
	AS112Client       bool          `db:"as112client"`
	RSClient          bool          `db:"rsclient"`
	BusyHost          bool          `db:"busyhost"`
	IrrdbFilter       bool          `db:"irrdbfilter"`
	RSMoreSpecifics   bool          `db:"rsmorespecifics"`
	CanPing           bool          `db:"canping"`
	Address           db.NullString `db:"address"`
	Sid               db.NullInt64  `db:"sid"`
	Sname             db.NullString `db:"sname"`
	CabID             db.NullInt64  `db:"cabid"`
	CabName           db.NullString `db:"cabname"`
	LocationID        db.NullInt64  `db:"location_id"`
	LocationName      db.NullString `db:"location_name"`
	LocationShortname db.NullString `db:"location_shortname"`
	LocationTag       db.NullString `db:"location_tag"`
}

const forProtoSelect = `SELECT c.id AS cid, c.name AS cname, c.abbreviatedName AS abrevcname, c.shortname AS cshortname, c.autsys,
	c.%mp% AS gmaxprefixes, c.peeringmacro, c.peeringmacrov6, v.id AS vid, v.number AS vtag, v.name AS vname,
	vi.id AS viid, vli.id AS vliid, vli.ipv%p%enabled AS enabled, vli.ipv%p%hostname AS hostname, vli.ipv%p%monitorrcbgp AS monitorrcbgp,
	vli.ipv%p%bgpmd5secret AS bgpmd5secret, vli.ipv%p%maxbgpprefix AS maxbgpprefix, vli.as112client, vli.rsclient, vli.busyhost,
	vli.irrdbfilter, vli.rsmorespecifics, vli.ipv%p%canping AS canping, addr.address, s.id AS sid, s.name AS sname, cab.id AS cabid,
	cab.name AS cabname, loc.id AS location_id, loc.name AS location_name, loc.shortname AS location_shortname, loc.tag AS location_tag
	FROM vlaninterface vli
	JOIN vlan v ON vli.vlanid = v.id
	LEFT JOIN ipv%p%address addr ON vli.ipv%p%addressid = addr.id
	LEFT JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id
	LEFT JOIN cust c ON vi.custid = c.id
	LEFT JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
	LEFT JOIN switchport sp ON sp.id = pi.switchportid
	LEFT JOIN switch s ON sp.switchid = s.id
	LEFT JOIN cabinet cab ON s.cabinetid = cab.id
	LEFT JOIN location loc ON cab.locationid = loc.id
	WHERE vli.vlanid = ? AND %current% AND %active% AND %trafficking% AND pi.status = %d%
	GROUP BY vli.id, c.id, c.name, c.abbreviatedName, c.shortname, c.autsys, c.maxprefixes, c.maxprefixesv6, c.peeringmacro, c.peeringmacrov6,
		v.id, v.number, v.name, vi.id, vli.ipv%p%enabled, addr.address, vli.ipv%p%bgpmd5secret, vli.ipv%p%maxbgpprefix, vli.ipv%p%hostname,
		vli.ipv%p%monitorrcbgp, vli.busyhost, vli.as112client, vli.rsclient, vli.irrdbfilter, vli.rsmorespecifics, vli.ipv%p%canping,
		s.id, s.name, cab.id, cab.name, loc.id, loc.name, loc.shortname, loc.tag
	ORDER BY c.autsys ASC, vli.id ASC`

// ForProto runs the forProto query for a VLAN and protocol.
func (r *InterfaceRepo) ForProto(ctx context.Context, vlanID int64, protocol int, piStatus int) ([]ForProtoRow, error) {
	p := protocolStr(protocol)
	mp := "maxprefixes"
	if protocol == models.ProtoIPv6 {
		mp = "maxprefixesv6"
	}
	q := strings.NewReplacer("%p%", p, "%mp%", mp, "%current%", models.CustScope(models.SQLCustCurrent, "c"), "%active%", models.CustScope(models.SQLCustActive, "c"), "%trafficking%", models.CustScope(models.SQLCustTrafficking, "c"), "%d%", fmt.Sprint(piStatus)).Replace(forProtoSelect)
	var out []ForProtoRow
	err := selectRows(ctx, r.db, &out, q, vlanID)
	return out, err
}

// IsRouteServer reports whether a route server router exists for the ASN on
// the VLAN/protocol (VlanInterfaceAggregator::isRouteServer).
func (r *InterfaceRepo) IsRouteServer(ctx context.Context, vlanID int64, asn int64, protocol int) (bool, error) {
	var n int
	err := get(ctx, r.db, &n, `SELECT COUNT(*) FROM routers WHERE asn = ? AND vlan_id = ? AND protocol = ? AND type = ?`, asn, vlanID, protocol, models.RouterTypeRouteServer)
	return n > 0, err
}

// VlansBetweenCustomers lists VLAN ids both customers have VLIs on.
func (r *InterfaceRepo) VlansBetweenCustomers(ctx context.Context, a, b int64) ([]int64, error) {
	var out []int64
	err := selectRows(ctx, r.db, &out, `SELECT DISTINCT a_vli.vlanid FROM vlaninterface a_vli JOIN virtualinterface a_vi ON a_vli.virtualinterfaceid = a_vi.id
		JOIN vlaninterface b_vli ON b_vli.vlanid = a_vli.vlanid JOIN virtualinterface b_vi ON b_vli.virtualinterfaceid = b_vi.id
		WHERE a_vi.custid = ? AND b_vi.custid = ?`, a, b)
	return out, err
}

// CustomersByVlanAndProtocol mirrors CustomerAggregator::getByVlanAndProtocol.
func (r *InterfaceRepo) CustomersByVlanAndProtocol(ctx context.Context, vlanID int64, protocol int) ([]models.Customer, error) {
	q := `SELECT DISTINCT ` + customerCols + ` FROM cust c
		LEFT JOIN virtualinterface vi ON vi.custid = c.id
		LEFT JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id
		LEFT JOIN vlan v ON vli.vlanid = v.id
		LEFT JOIN routers r ON r.vlan_id = v.id
		WHERE vli.rsclient = 1`
	args := []any{}
	if protocol != 0 {
		q += " AND r.protocol = ? AND vli.ipv" + protocolStr(protocol) + "enabled = 1"
		args = append(args, protocol)
	}
	if vlanID != 0 {
		q += " AND v.id = ?"
		args = append(args, vlanID)
	}
	q += " ORDER BY c.name"
	return scanCustomers(ctx, r.db, q, args...)
}

// VlisForVlan lists VLIs (with VI, customer) on a VLAN filtered by protocol.
type VliPeer struct {
	VliID  int64  `db:"vliid"`
	ViID   int64  `db:"viid"`
	CustID int64  `db:"custid"`
	Autsys int64  `db:"autsys"`
	Addr   string `db:"address"`
}

// PeersForVlan lists enabled RS-client VLIs on a VLAN for a protocol.
func (r *InterfaceRepo) PeersForVlan(ctx context.Context, vlanID int64, protocol int) ([]VliPeer, error) {
	tbl := models.AddressTable(protocol)
	col := models.AddressColumn(protocol)
	var out []VliPeer
	err := selectRows(ctx, r.db, &out, `SELECT vli.id AS vliid, vi.id AS viid, c.id AS custid, c.autsys AS autsys, addr.address
		FROM vlaninterface vli JOIN `+tbl+` addr ON addr.id = vli.`+col+`
		JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id
		JOIN cust c ON vi.custid = c.id
		WHERE vli.vlanid = ? AND vli.ipv`+protocolStr(protocol)+`enabled = 1 AND vli.rsclient = 1
		ORDER BY c.name`, vlanID)
	return out, err
}

// hydratePI loads the switch port/switch/cabinet/location for a PI.
func (r *InterfaceRepo) hydratePI(ctx context.Context, pf *PhysicalInterfaceFull) error {
	if !pf.SwitchPortID.Valid {
		return nil
	}
	sp, sw, cab, loc, err := r.switchHierarchy(ctx, pf.SwitchPortID.Int64)
	if err != nil {
		return err
	}
	pf.SwitchPort, pf.Switcher, pf.Cabinet, pf.Location = sp, sw, cab, loc
	return nil
}

// SanitiseVlanInterfaces mirrors VlanInterfaceAggregator::sanitiseVlanInterfaces.
// Returns the rows keyed by address (the order is preserved in Keys).
func (r *InterfaceRepo) SanitiseVlanInterfaces(ctx context.Context, vlanID int64, protocol, target int, quarantine bool, defMaxV4, defMaxV6 int64) ([]SanitisedVLI, error) {
	piStatus := models.PIStatusConnected
	if quarantine {
		piStatus = 0
	}
	rows, err := r.ForProto(ctx, vlanID, protocol, piStatus)
	if err != nil {
		return nil, err
	}
	// allpeeringips cache per ASN
	ipCache := map[int64][]string{}
	out := make([]SanitisedVLI, 0, len(rows))
	for _, x := range rows {
		if !x.Enabled {
			continue
		}
		if target == models.RouterTypeRouteServer && !x.RSClient {
			continue
		}
		if target == models.RouterTypeAS112 && !x.AS112Client {
			continue
		}
		v := SanitisedVLI{
			CID: x.CID, CName: x.CName.String, AbrevCName: x.AbrevCName.String, CShortname: x.CShortname.String,
			Autsys: x.Autsys.Int64, GMaxPrefixes: x.GMaxPrefixes.Int64, PeeringMacro: x.PeeringMacro.String, PeeringMacroV6: x.PeeringMacroV6.String,
			Vid: x.Vid, Vtag: x.Vtag.Int64, Vname: x.Vname.String, Viid: x.Viid, Vliid: x.Vliid,
			FVliid: fmt.Sprintf("%04d", x.Vliid), MonitorRCBGP: x.MonitorRCBGP, AS112Client: x.AS112Client, RSClient: x.RSClient,
			BusyHost: x.BusyHost, IrrdbFilter: x.IrrdbFilter, RSMoreSpecifics: x.RSMoreSpecifics, CanPing: x.CanPing,
			Address: x.Address.String, Sid: x.Sid.Int64, Sname: x.Sname.String, CabID: x.CabID.Int64, CabName: x.CabName.String,
			LocationID: x.LocationID.Int64, LocationName: x.LocationName.String, LocationShortname: x.LocationShortname.String, LocationTag: x.LocationTag.String,
			Protocol: protocol, VlanID: x.Vid,
		}
		v.IsRouteServer, _ = r.IsRouteServer(ctx, vlanID, v.Autsys, protocol)
		if x.MaxBgpPrefix.Int64 > 0 {
			v.MaxPrefixes = x.MaxBgpPrefix.Int64
		} else {
			v.MaxPrefixes = v.GMaxPrefixes
		}
		if v.MaxPrefixes <= 0 {
			if protocol == 6 {
				v.MaxPrefixes = defMaxV6
			} else {
				v.MaxPrefixes = defMaxV4
			}
		}
		if protocol == 6 && v.PeeringMacroV6 != "" {
			v.PeeringMacro = v.PeeringMacroV6
		}
		if v.PeeringMacro == "" {
			v.PeeringMacro = fmt.Sprintf("AS%d", v.Autsys)
		}
		if x.Bgpmd5secret.String != "" {
			v.Bgpmd5secret = x.Bgpmd5secret.String
		} else {
			v.Bgpmd5secret = false
		}
		if ips, ok := ipCache[v.Autsys]; ok {
			v.AllPeeringIPs = ips
		} else {
			ips, _ := r.AllIPsForASN(ctx, vlanID, v.Autsys, protocol)
			ipCache[v.Autsys] = ips
			v.AllPeeringIPs = ips
		}
		out = append(out, v)
	}
	return out, nil
}

// AllIPsForASN lists all peering IPs an ASN has enabled on a VLAN/protocol.
func (r *InterfaceRepo) AllIPsForASN(ctx context.Context, vlanID int64, asn int64, protocol int) ([]string, error) {
	tbl := models.AddressTable(protocol)
	col := models.AddressColumn(protocol)
	var out []string
	err := selectRows(ctx, r.db, &out, `SELECT addr.address FROM vlaninterface vli
		JOIN `+tbl+` addr ON vli.`+col+` = addr.id
		JOIN virtualinterface vi ON vli.virtualinterfaceid = vi.id
		JOIN cust c ON vi.custid = c.id
		WHERE vli.vlanid = ? AND c.autsys = ? AND vli.ipv`+protocolStr(protocol)+`enabled = 1
		ORDER BY vli.id`, vlanID, asn)
	return out, err
}

// VlanInterfacesForCustomer lists every VLI (with VLAN) of a customer.
func (r *InterfaceRepo) VlanInterfacesForCustomer(ctx context.Context, custID int64) ([]VlanInterfaceFull, error) {
	vis, err := r.VirtualInterfacesForCustomer(ctx, custID)
	if err != nil {
		return nil, err
	}
	var out []VlanInterfaceFull
	for _, vi := range vis {
		vlis, err := r.VlanInterfacesFor(ctx, vi.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, vlis...)
	}
	return out, nil
}
