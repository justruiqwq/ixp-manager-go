package models

import (
	"fmt"
	"strconv"
	"strings"

	"ixpm/internal/db"
)

// CoreBundle maps table `corebundles`.
type CoreBundle struct {
	ID          int64         `db:"id" json:"id"`
	Description string        `db:"description" json:"description"`
	Type        int64         `db:"type" json:"type"`
	GraphTitle  string        `db:"graph_title" json:"graph_title"`
	BFD         bool          `db:"bfd" json:"bfd"`
	IPv4Subnet  db.NullString `db:"ipv4_subnet" json:"ipv4_subnet"`
	IPv6Subnet  db.NullString `db:"ipv6_subnet" json:"ipv6_subnet"`
	STP         bool          `db:"stp" json:"stp"`
	Cost        db.NullInt64  `db:"cost" json:"cost"`
	Preference  db.NullInt64  `db:"preference" json:"preference"`
	Enabled     bool          `db:"enabled" json:"enabled"`
	CreatedAt   db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (CoreBundle) TableName() string { return "corebundles" }

// TypeText returns the bundle type label.
func (c *CoreBundle) TypeText() string { return CoreBundleTypes[int(c.Type)] }

// IsType reports whether the bundle is of the given type.
func (c *CoreBundle) IsType(t int) bool { return c.Type == int64(t) }

// CoreLink maps table `corelinks`.
type CoreLink struct {
	ID                   int64         `db:"id" json:"id"`
	CoreInterfaceSideAID int64         `db:"core_interface_sidea_id" json:"core_interface_sidea_id"`
	CoreInterfaceSideBID int64         `db:"core_interface_sideb_id" json:"core_interface_sideb_id"`
	CoreBundleID         int64         `db:"core_bundle_id" json:"core_bundle_id"`
	BFD                  bool          `db:"bfd" json:"bfd"`
	IPv4Subnet           db.NullString `db:"ipv4_subnet" json:"ipv4_subnet"`
	IPv6Subnet           db.NullString `db:"ipv6_subnet" json:"ipv6_subnet"`
	Enabled              bool          `db:"enabled" json:"enabled"`
	CreatedAt            db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt            db.NullTime   `db:"updated_at" json:"updated_at"`

	CoreInterfaceSideA *CoreInterface `db:"-" json:"-"`
	CoreInterfaceSideB *CoreInterface `db:"-" json:"-"`
	CoreBundle         *CoreBundle    `db:"-" json:"-"`
}

// TableName returns the table name.
func (CoreLink) TableName() string { return "corelinks" }

// CoreInterface maps table `coreinterfaces`.
type CoreInterface struct {
	ID                  int64        `db:"id" json:"id"`
	PhysicalInterfaceID db.NullInt64 `db:"physical_interface_id" json:"physical_interface_id"`
	CreatedAt           db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt           db.NullTime  `db:"updated_at" json:"updated_at"`

	PhysicalInterface *PhysicalInterface `db:"-" json:"-"`
}

// TableName returns the table name.
func (CoreInterface) TableName() string { return "coreinterfaces" }

// Router maps table `routers`.
type Router struct {
	ID                     int64         `db:"id" json:"id"`
	PairID                 db.NullInt64  `db:"pair_id" json:"pair_id"`
	VlanID                 int64         `db:"vlan_id" json:"vlan_id"`
	Handle                 string        `db:"handle" json:"handle"`
	Protocol               int64         `db:"protocol" json:"protocol"`
	Type                   int64         `db:"type" json:"type"`
	Name                   string        `db:"name" json:"name"`
	Shortname              string        `db:"shortname" json:"shortname"`
	RouterID               string        `db:"router_id" json:"router_id"`
	PeeringIP              string        `db:"peering_ip" json:"peering_ip"`
	ASN                    db.NullInt64  `db:"asn" json:"asn"`
	Software               db.NullString `db:"software" json:"software"`
	MgmtHost               string        `db:"mgmt_host" json:"mgmt_host"`
	API                    db.NullString `db:"api" json:"api"`
	APIType                int64         `db:"api_type" json:"api_type"`
	LGAccess               db.NullInt64  `db:"lg_access" json:"lg_access"`
	Quarantine             bool          `db:"quarantine" json:"quarantine"`
	BgpLC                  bool          `db:"bgp_lc" json:"bgp_lc"`
	Template               string        `db:"template" json:"template"`
	SkipMD5                bool          `db:"skip_md5" json:"skip_md5"`
	LastUpdateStarted      db.NullTime   `db:"last_update_started" json:"last_update_started"`
	LastUpdated            db.NullTime   `db:"last_updated" json:"last_updated"`
	PauseUpdates           bool          `db:"pause_updates" json:"pause_updates"`
	RPKI                   bool          `db:"rpki" json:"rpki"`
	SoftwareVersion        db.NullString `db:"software_version" json:"software_version"`
	OperatingSystem        db.NullString `db:"operating_system" json:"operating_system"`
	OperatingSystemVersion db.NullString `db:"operating_system_version" json:"operating_system_version"`
	RFC1997Passthru        bool          `db:"rfc1997_passthru" json:"rfc1997_passthru"`
	CreatedAt              db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt              db.NullTime   `db:"updated_at" json:"updated_at"`

	Vlan *Vlan `db:"-" json:"-"`
}

// TableName returns the table name.
func (Router) TableName() string { return "routers" }

// ProtocolString returns "4" or "6".
func (r *Router) ProtocolString() string {
	if r.Protocol == ProtoIPv6 {
		return RouterProtocolIPv6
	}
	return RouterProtocolIPv4
}

// IsType reports whether the router is of the given type.
func (r *Router) IsType(t int) bool { return r.Type == int64(t) }

// SoftwareID parses the varchar software column into its numeric constant
// (0 when unset/unparseable).
func (r *Router) SoftwareID() int {
	if !r.Software.Valid {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(r.Software.String))
	return n
}

// SoftwareText returns the router software label.
func (r *Router) SoftwareText() string { return RouterSoftwares[r.SoftwareID()] }

// TypeText returns the router type label.
func (r *Router) TypeText() string { return RouterTypes[int(r.Type)] }

// TypeShortName returns the short router type label.
func (r *Router) TypeShortName() string { return RouterTypesShort[int(r.Type)] }

// HasAPI reports whether the router exposes a looking glass API.
func (r *Router) HasAPI() bool { return r.API.Valid && r.API.String != "" && r.APIType > 0 }

// IsRouteServer reports whether this is a route server.
func (r *Router) IsRouteServer() bool { return r.IsType(RouterTypeRouteServer) }

// Authorise reports whether the given privilege may use the looking glass.
func (r *Router) Authorise(privs int) bool { return int64(privs) >= r.LGAccess.Or(0) }

// BgpSession maps table `bgp_sessions`.
type BgpSession struct {
	ID             int64         `db:"id" json:"id"`
	SrcIPAddressID int64         `db:"srcipaddressid" json:"srcipaddressid"`
	Protocol       int64         `db:"protocol" json:"protocol"`
	DstIPAddressID int64         `db:"dstipaddressid" json:"dstipaddressid"`
	PacketCount    int64         `db:"packetcount" json:"packetcount"`
	LastSeen       db.Time       `db:"last_seen" json:"last_seen"`
	Source         db.NullString `db:"source" json:"source"`
	CreatedAt      db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt      db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (BgpSession) TableName() string { return "bgp_sessions" }

// BgpSessionData maps table `bgpsessiondata`.
type BgpSessionData struct {
	ID             int64         `db:"id" json:"id"`
	SrcIPAddressID db.NullInt64  `db:"srcipaddressid" json:"srcipaddressid"`
	DstIPAddressID db.NullInt64  `db:"dstipaddressid" json:"dstipaddressid"`
	Protocol       db.NullInt64  `db:"protocol" json:"protocol"`
	Vlan           db.NullInt64  `db:"vlan" json:"vlan"`
	PacketCount    db.NullInt64  `db:"packetcount" json:"packetcount"`
	Timestamp      db.NullTime   `db:"timestamp" json:"timestamp"`
	Source         db.NullString `db:"source" json:"source"`
}

// TableName returns the table name.
func (BgpSessionData) TableName() string { return "bgpsessiondata" }

// IrrdbConfig maps table `irrdbconfig`.
type IrrdbConfig struct {
	ID        int64         `db:"id" json:"id"`
	Host      db.NullString `db:"host" json:"host"`
	Source    db.NullString `db:"source" json:"source"`
	Notes     db.NullString `db:"notes" json:"notes"`
	CreatedAt db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IrrdbConfig) TableName() string { return "irrdbconfig" }

// IrrdbPrefix maps table `irrdb_prefix`.
type IrrdbPrefix struct {
	ID         int64       `db:"id" json:"id"`
	CustomerID int64       `db:"customer_id" json:"customer_id"`
	Prefix     string      `db:"prefix" json:"prefix"`
	Protocol   int64       `db:"protocol" json:"protocol"`
	FirstSeen  db.NullTime `db:"first_seen" json:"first_seen"`
	LastSeen   db.NullTime `db:"last_seen" json:"last_seen"`
	CreatedAt  db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt  db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IrrdbPrefix) TableName() string { return "irrdb_prefix" }

// IrrdbAsn maps table `irrdb_asn`.
type IrrdbAsn struct {
	ID         int64       `db:"id" json:"id"`
	CustomerID int64       `db:"customer_id" json:"customer_id"`
	ASN        int64       `db:"asn" json:"asn"`
	Protocol   int64       `db:"protocol" json:"protocol"`
	FirstSeen  db.NullTime `db:"first_seen" json:"first_seen"`
	LastSeen   db.NullTime `db:"last_seen" json:"last_seen"`
	CreatedAt  db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt  db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IrrdbAsn) TableName() string { return "irrdb_asn" }

// IrrdbUpdateLog maps table `irrdb_update_logs`.
type IrrdbUpdateLog struct {
	ID        int64       `db:"id" json:"id"`
	CustID    int64       `db:"cust_id" json:"cust_id"`
	PrefixV4  db.NullTime `db:"prefix_v4" json:"prefix_v4"`
	PrefixV6  db.NullTime `db:"prefix_v6" json:"prefix_v6"`
	AsnV4     db.NullTime `db:"asn_v4" json:"asn_v4"`
	AsnV6     db.NullTime `db:"asn_v6" json:"asn_v6"`
	CreatedAt db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IrrdbUpdateLog) TableName() string { return "irrdb_update_logs" }

// RouteServerFilter maps table `route_server_filters` (user staging table).
type RouteServerFilter struct {
	ID               int64         `db:"id" json:"id"`
	CustomerID       db.NullInt64  `db:"customer_id" json:"customer_id"`
	PeerID           db.NullInt64  `db:"peer_id" json:"peer_id"`
	VlanID           db.NullInt64  `db:"vlan_id" json:"vlan_id"`
	ReceivedPrefix   db.NullString `db:"received_prefix" json:"received_prefix"`
	AdvertisedPrefix db.NullString `db:"advertised_prefix" json:"advertised_prefix"`
	Protocol         db.NullInt64  `db:"protocol" json:"protocol"`
	ActionAdvertise  db.NullString `db:"action_advertise" json:"action_advertise"`
	ActionReceive    db.NullString `db:"action_receive" json:"action_receive"`
	Enabled          bool          `db:"enabled" json:"enabled"`
	OrderBy          int64         `db:"order_by" json:"order_by"`
	Live             string        `db:"live" json:"live"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`

	Customer *Customer `db:"-" json:"-"`
	Peer     *Customer `db:"-" json:"-"`
	Vlan     *Vlan     `db:"-" json:"-"`
}

// TableName returns the table name.
func (RouteServerFilter) TableName() string { return "route_server_filters" }

// ProtocolText returns "IPv4"/"IPv6" or "Both".
func (f *RouteServerFilter) ProtocolText() string {
	if !f.Protocol.Valid {
		return "Both"
	}
	return RouterProtocols[fmt.Sprintf("%d", f.Protocol.Int64)]
}

// RouteServerFilterProd maps table `route_server_filters_prod`. The
// embedded struct's fields are flattened by sqlx's reflect mapper.
type RouteServerFilterProd struct {
	RouteServerFilter
}

// TableName overrides the embedded table name.
func (RouteServerFilterProd) TableName() string { return "route_server_filters_prod" }
