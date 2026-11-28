package models

import (
	"fmt"
	"strings"

	"ixpm/internal/db"
)

// VirtualInterface maps table `virtualinterface`.
type VirtualInterface struct {
	ID           int64         `db:"id" json:"id"`
	CustID       db.NullInt64  `db:"custid" json:"custid"`
	Name         db.NullString `db:"name" json:"name"`
	Description  db.NullString `db:"description" json:"description"`
	MTU          db.NullInt64  `db:"mtu" json:"mtu"`
	Trunk        db.NullBool   `db:"trunk" json:"trunk"`
	ChannelGroup db.NullInt64  `db:"channelgroup" json:"channelgroup"`
	LagFraming   bool          `db:"lag_framing" json:"lag_framing"`
	FastLacp     bool          `db:"fastlacp" json:"fastlacp"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (VirtualInterface) TableName() string { return "virtualinterface" }

// BundleName returns name followed by channelgroup when both are set
// (VI::bundleName(): $this->name . $this->channelgroup).
func (v *VirtualInterface) BundleName() string {
	if v.Name.Valid && v.Name.String != "" && v.ChannelGroup.Valid {
		return fmt.Sprintf("%s%d", v.Name.String, v.ChannelGroup.Int64)
	}
	return ""
}

// PhysicalInterface maps table `physicalinterface`.
type PhysicalInterface struct {
	ID                        int64         `db:"id" json:"id"`
	SwitchPortID              db.NullInt64  `db:"switchportid" json:"switchportid"`
	VirtualInterfaceID        db.NullInt64  `db:"virtualinterfaceid" json:"virtualinterfaceid"`
	Status                    db.NullInt64  `db:"status" json:"status"`
	Speed                     db.NullInt64  `db:"speed" json:"speed"`
	Duplex                    db.NullString `db:"duplex" json:"duplex"`
	RateLimit                 db.NullInt64  `db:"rate_limit" json:"rate_limit"`
	Notes                     db.NullString `db:"notes" json:"notes"`
	FanoutPhysicalInterfaceID db.NullInt64  `db:"fanout_physical_interface_id" json:"fanout_physical_interface_id"`
	Autoneg                   bool          `db:"autoneg" json:"autoneg"`
	CreatedAt                 db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt                 db.NullTime   `db:"updated_at" json:"updated_at"`

	// SwitchPort is loaded on demand by the repository.
	SwitchPort *SwitchPort `db:"-" json:"-"`
}

// TableName returns the table name.
func (PhysicalInterface) TableName() string { return "physicalinterface" }

// StatusID returns the status as an int (0 when null).
func (p *PhysicalInterface) StatusID() int { return int(p.Status.Or(0)) }

// IsConnected reports whether the PI is in the connected state.
func (p *PhysicalInterface) IsConnected() bool { return p.StatusID() == PIStatusConnected }

// IsConnectedOrQuarantine reports whether the PI is connected or quarantined.
func (p *PhysicalInterface) IsConnectedOrQuarantine() bool {
	s := p.StatusID()
	return s == PIStatusConnected || s == PIStatusQuarantine
}

// IsAwaitingXConnect reports whether the PI awaits a cross connect.
func (p *PhysicalInterface) IsAwaitingXConnect() bool { return p.StatusID() == PIStatusXConnect }

// StatusText returns the human readable status.
func (p *PhysicalInterface) StatusText() string { return PIStatesText[p.StatusID()] }

// APIStatus returns the lowercase API status.
func (p *PhysicalInterface) APIStatus() string { return APIStatesText[p.StatusID()] }

// SpeedMbps returns the configured speed in Mbps.
func (p *PhysicalInterface) SpeedMbps() int64 { return p.Speed.Or(0) }

// DetectedSpeed mirrors PI::detectedSpeed(): SNMP discovered speed if
// available, otherwise the configured speed.
func (p *PhysicalInterface) DetectedSpeed() int64 {
	if p.SwitchPort != nil && p.SwitchPort.IfHighSpeed.Valid && p.SwitchPort.IfHighSpeed.Int64 > 0 {
		return p.SwitchPort.IfHighSpeed.Int64
	}
	return p.SpeedMbps()
}

// ConfiguredSpeed mirrors PI::configuredSpeed(): rate limit when set, else
// the port speed.
func (p *PhysicalInterface) ConfiguredSpeed() int64 {
	if p.RateLimit.Valid && p.RateLimit.Int64 > 0 {
		return p.RateLimit.Int64
	}
	return p.SpeedMbps()
}

// IsRateLimited reports whether a rate limit is configured.
func (p *PhysicalInterface) IsRateLimited() bool { return p.RateLimit.Valid && p.RateLimit.Int64 > 0 }

// SpeedText returns the speed label.
func (p *PhysicalInterface) SpeedText() string {
	if s, ok := PISpeeds[int(p.SpeedMbps())]; ok {
		return s
	}
	return "Unknown"
}

// VlanInterface maps table `vlaninterface`.
type VlanInterface struct {
	ID                 int64         `db:"id" json:"id"`
	IPv4AddressID      db.NullInt64  `db:"ipv4addressid" json:"ipv4addressid"`
	IPv6AddressID      db.NullInt64  `db:"ipv6addressid" json:"ipv6addressid"`
	VirtualInterfaceID db.NullInt64  `db:"virtualinterfaceid" json:"virtualinterfaceid"`
	VlanID             db.NullInt64  `db:"vlanid" json:"vlanid"`
	IPv4Enabled        db.NullBool   `db:"ipv4enabled" json:"ipv4enabled"`
	IPv4Hostname       db.NullString `db:"ipv4hostname" json:"ipv4hostname"`
	IPv6Enabled        db.NullBool   `db:"ipv6enabled" json:"ipv6enabled"`
	IPv6Hostname       db.NullString `db:"ipv6hostname" json:"ipv6hostname"`
	McastEnabled       db.NullBool   `db:"mcastenabled" json:"mcastenabled"`
	IrrdbFilter        db.NullBool   `db:"irrdbfilter" json:"irrdbfilter"`
	Bgpmd5secret       db.NullString `db:"bgpmd5secret" json:"bgpmd5secret"`
	IPv4Bgpmd5secret   db.NullString `db:"ipv4bgpmd5secret" json:"ipv4bgpmd5secret"`
	IPv6Bgpmd5secret   db.NullString `db:"ipv6bgpmd5secret" json:"ipv6bgpmd5secret"`
	IPv4MaxBgpPrefix   db.NullInt64  `db:"ipv4maxbgpprefix" json:"ipv4maxbgpprefix"`
	IPv6MaxBgpPrefix   db.NullInt64  `db:"ipv6maxbgpprefix" json:"ipv6maxbgpprefix"`
	RSClient           db.NullBool   `db:"rsclient" json:"rsclient"`
	IPv4CanPing        db.NullBool   `db:"ipv4canping" json:"ipv4canping"`
	IPv6CanPing        db.NullBool   `db:"ipv6canping" json:"ipv6canping"`
	IPv4MonitorRCBGP   db.NullBool   `db:"ipv4monitorrcbgp" json:"ipv4monitorrcbgp"`
	IPv6MonitorRCBGP   db.NullBool   `db:"ipv6monitorrcbgp" json:"ipv6monitorrcbgp"`
	AS112Client        db.NullBool   `db:"as112client" json:"as112client"`
	BusyHost           db.NullBool   `db:"busyhost" json:"busyhost"`
	Notes              db.NullString `db:"notes" json:"notes"`
	RSMoreSpecifics    bool          `db:"rsmorespecifics" json:"rsmorespecifics"`
	CreatedAt          db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt          db.NullTime   `db:"updated_at" json:"updated_at"`

	// Related objects loaded on demand by the repository.
	VirtualInterface *VirtualInterface `db:"-" json:"-"`
	Vlan             *Vlan             `db:"-" json:"-"`
	IPv4Address      *IPv4Address      `db:"-" json:"-"`
	IPv6Address      *IPv6Address      `db:"-" json:"-"`
}

// TableName returns the table name.
func (VlanInterface) TableName() string { return "vlaninterface" }

// IPvXEnabled mirrors VLI::ipvxEnabled(). Accepts 4, 6, "ipv4" or "ipv6".
func (v *VlanInterface) IPvXEnabled(protocol any) bool {
	p := normalizeProtocol(protocol)
	if p == ProtoIPv6 {
		return v.IPv6Enabled.Valid && v.IPv6Enabled.Bool
	}
	return v.IPv4Enabled.Valid && v.IPv4Enabled.Bool
}

// MaxBgpPrefix returns the per-VLAN max prefix override for a protocol.
func (v *VlanInterface) MaxBgpPrefix(protocol int) db.NullInt64 {
	if protocol == ProtoIPv6 {
		return v.IPv6MaxBgpPrefix
	}
	return v.IPv4MaxBgpPrefix
}

// MD5Secret returns the protocol specific secret, falling back to the
// legacy shared secret column.
func (v *VlanInterface) MD5Secret(protocol int) string {
	var s db.NullString
	if protocol == ProtoIPv6 {
		s = v.IPv6Bgpmd5secret
	} else {
		s = v.IPv4Bgpmd5secret
	}
	if s.Valid && s.String != "" {
		return s.String
	}
	return v.Bgpmd5secret.Or("")
}

// CanPing reports whether the protocol is pingable.
func (v *VlanInterface) CanPing(protocol int) bool {
	if protocol == ProtoIPv6 {
		return v.IPv6CanPing.Valid && v.IPv6CanPing.Bool
	}
	return v.IPv4CanPing.Valid && v.IPv4CanPing.Bool
}

// MonitorRCBGP reports whether route collector BGP monitoring is enabled.
func (v *VlanInterface) MonitorRCBGP(protocol int) bool {
	if protocol == ProtoIPv6 {
		return v.IPv6MonitorRCBGP.Valid && v.IPv6MonitorRCBGP.Bool
	}
	return v.IPv4MonitorRCBGP.Valid && v.IPv4MonitorRCBGP.Bool
}

// Hostname returns the hostname for the protocol.
func (v *VlanInterface) Hostname(protocol int) string {
	if protocol == ProtoIPv6 {
		return v.IPv6Hostname.String
	}
	return v.IPv4Hostname.String
}

// Address returns the address string for the protocol ("" when unset).
func (v *VlanInterface) Address(protocol int) string {
	if protocol == ProtoIPv6 && v.IPv6Address != nil {
		return v.IPv6Address.Address.String
	}
	if protocol == ProtoIPv4 && v.IPv4Address != nil {
		return v.IPv4Address.Address.String
	}
	return ""
}

// IsRSClient reports whether the VLI is a route server client.
func (v *VlanInterface) IsRSClient() bool { return v.RSClient.Valid && v.RSClient.Bool }

// IsIrrdbFiltered reports whether IRRDB filtering applies.
func (v *VlanInterface) IsIrrdbFiltered() bool { return v.IrrdbFilter.Valid && v.IrrdbFilter.Bool }

func normalizeProtocol(p any) int {
	switch t := p.(type) {
	case int:
		return t
	case string:
		return ProtocolFromString(t)
	}
	return 0
}

// Layer2Address maps table `l2address`.
type Layer2Address struct {
	ID              int64         `db:"id" json:"id"`
	VlanInterfaceID int64         `db:"vlan_interface_id" json:"vlan_interface_id"`
	MAC             db.NullString `db:"mac" json:"mac"`
	FirstSeen       db.NullTime   `db:"firstseen" json:"firstseen"`
	LastSeen        db.NullTime   `db:"lastseen" json:"lastseen"`
	CreatedAt       db.Time       `db:"created_at" json:"created_at"`
	UpdatedAt       db.NullTime   `db:"updated_at" json:"updated_at"`

	VlanInterface *VlanInterface `db:"-" json:"-"`
}

// TableName returns the table name.
func (Layer2Address) TableName() string { return "l2address" }

// MACFormatted returns the MAC with the given separator every 2 chars.
func (l *Layer2Address) MACFormatted(sep string) string {
	return FormatMAC(l.MAC.String, sep)
}

// FormatMAC formats a 12 hex digit MAC with sep between each pair.
func FormatMAC(mac, sep string) string {
	mac = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(mac, ":", ""), "-", ""))
	mac = strings.ReplaceAll(mac, ".", "")
	if len(mac) != 12 {
		return mac
	}
	var sb strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			sb.WriteString(sep)
		}
		sb.WriteString(mac[i : i+2])
	}
	return sb.String()
}

// NormalizeMAC lowercases and strips non hex chars; returns "" if the
// result is not exactly 12 chars.
func NormalizeMAC(mac string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(mac) {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			sb.WriteRune(r)
		}
	}
	if sb.Len() != 12 {
		return ""
	}
	return sb.String()
}

// MacAddress maps table `macaddress` (learned MACs from sFlow).
type MacAddress struct {
	ID                 int64         `db:"id" json:"id"`
	VirtualInterfaceID db.NullInt64  `db:"virtualinterfaceid" json:"virtualinterfaceid"`
	FirstSeen          db.NullTime   `db:"firstseen" json:"firstseen"`
	LastSeen           db.NullTime   `db:"lastseen" json:"lastseen"`
	MAC                db.NullString `db:"mac" json:"mac"`
	CreatedAt          db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt          db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (MacAddress) TableName() string { return "macaddress" }

// MACColonsFormatted returns the MAC as aa:bb:cc:dd:ee:ff.
func (m *MacAddress) MACColonsFormatted() string { return FormatMAC(m.MAC.String, ":") }

// IPv4Address maps table `ipv4address`.
type IPv4Address struct {
	ID        int64         `db:"id" json:"id"`
	VlanID    db.NullInt64  `db:"vlanid" json:"vlanid"`
	Address   db.NullString `db:"address" json:"address"`
	CreatedAt db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IPv4Address) TableName() string { return "ipv4address" }

// IPv6Address maps table `ipv6address`.
type IPv6Address struct {
	ID        int64         `db:"id" json:"id"`
	VlanID    db.NullInt64  `db:"vlanid" json:"vlanid"`
	Address   db.NullString `db:"address" json:"address"`
	CreatedAt db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (IPv6Address) TableName() string { return "ipv6address" }

// Vlan maps table `vlan`.
type Vlan struct {
	ID               int64         `db:"id" json:"id"`
	Name             db.NullString `db:"name" json:"name"`
	Number           db.NullInt64  `db:"number" json:"number"`
	Notes            db.NullString `db:"notes" json:"notes"`
	Private          bool          `db:"private" json:"private"`
	InfrastructureID int64         `db:"infrastructureid" json:"infrastructureid"`
	PeeringMatrix    bool          `db:"peering_matrix" json:"peering_matrix"`
	PeeringManager   bool          `db:"peering_manager" json:"peering_manager"`
	ExportToIXF      bool          `db:"export_to_ixf" json:"export_to_ixf"`
	ConfigName       db.NullString `db:"config_name" json:"config_name"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`

	Infrastructure *Infrastructure `db:"-" json:"-"`
}

// TableName returns the table name.
func (Vlan) TableName() string { return "vlan" }

// Tag returns the VLAN tag number (0 when unset).
func (v *Vlan) Tag() int64 { return v.Number.Or(0) }

// Switcher maps table `switch`.
type Switcher struct {
	ID               int64         `db:"id" json:"id"`
	CabinetID        db.NullInt64  `db:"cabinetid" json:"cabinetid"`
	VendorID         db.NullInt64  `db:"vendorid" json:"vendorid"`
	Name             db.NullString `db:"name" json:"name"`
	IPv4Addr         db.NullString `db:"ipv4addr" json:"ipv4addr"`
	IPv6Addr         db.NullString `db:"ipv6addr" json:"ipv6addr"`
	SNMPPasswd       db.NullString `db:"snmppasswd" json:"snmppasswd"`
	Infrastructure   db.NullInt64  `db:"infrastructure" json:"infrastructure"`
	Model            db.NullString `db:"model" json:"model"`
	Active           db.NullBool   `db:"active" json:"active"`
	Notes            db.NullString `db:"notes" json:"notes"`
	Hostname         db.NullString `db:"hostname" json:"hostname"`
	OS               db.NullString `db:"os" json:"os"`
	OSDate           db.NullTime   `db:"osDate" json:"osDate"`
	OSVersion        db.NullString `db:"osVersion" json:"osVersion"`
	SerialNumber     db.NullString `db:"serialNumber" json:"serialNumber"`
	LastPolled       db.NullTime   `db:"lastPolled" json:"lastPolled"`
	MauSupported     db.NullBool   `db:"mauSupported" json:"mauSupported"`
	ASN              db.NullInt64  `db:"asn" json:"asn"`
	LoopbackIP       db.NullString `db:"loopback_ip" json:"loopback_ip"`
	LoopbackName     db.NullString `db:"loopback_name" json:"loopback_name"`
	MgmtMACAddress   db.NullString `db:"mgmt_mac_address" json:"mgmt_mac_address"`
	SNMPEngineTime   db.NullInt64  `db:"snmp_engine_time" json:"snmp_engine_time"`
	SNMPSystemUptime db.NullInt64  `db:"snmp_system_uptime" json:"snmp_system_uptime"`
	SNMPEngineBoots  db.NullInt64  `db:"snmp_engine_boots" json:"snmp_engine_boots"`
	Poll             bool          `db:"poll" json:"poll"`
	CreatedAt        db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt        db.NullTime   `db:"updated_at" json:"updated_at"`

	Cabinet           *Cabinet        `db:"-" json:"-"`
	Vendor            *Vendor         `db:"-" json:"-"`
	InfrastructureObj *Infrastructure `db:"-" json:"-"`
}

// TableName returns the table name.
func (Switcher) TableName() string { return "switch" }

// IsActive reports whether the switch is active.
func (s *Switcher) IsActive() bool { return s.Active.Valid && s.Active.Bool }

// SwitchPort maps table `switchport`.
type SwitchPort struct {
	ID                   int64         `db:"id" json:"id"`
	SwitchID             db.NullInt64  `db:"switchid" json:"switchid"`
	Type                 db.NullInt64  `db:"type" json:"type"`
	Name                 db.NullString `db:"name" json:"name"`
	IfName               db.NullString `db:"ifName" json:"ifName"`
	IfAlias              db.NullString `db:"ifAlias" json:"ifAlias"`
	IfHighSpeed          db.NullInt64  `db:"ifHighSpeed" json:"ifHighSpeed"`
	IfMtu                db.NullInt64  `db:"ifMtu" json:"ifMtu"`
	IfPhysAddress        db.NullString `db:"ifPhysAddress" json:"ifPhysAddress"`
	IfAdminStatus        db.NullInt64  `db:"ifAdminStatus" json:"ifAdminStatus"`
	IfOperStatus         db.NullInt64  `db:"ifOperStatus" json:"ifOperStatus"`
	IfLastChange         db.NullInt64  `db:"ifLastChange" json:"ifLastChange"`
	LastSnmpPoll         db.NullTime   `db:"lastSnmpPoll" json:"lastSnmpPoll"`
	IfIndex              db.NullInt64  `db:"ifIndex" json:"ifIndex"`
	Active               bool          `db:"active" json:"active"`
	LagIfIndex           db.NullInt64  `db:"lagIfIndex" json:"lagIfIndex"`
	MauType              db.NullString `db:"mauType" json:"mauType"`
	MauState             db.NullString `db:"mauState" json:"mauState"`
	MauAvailability      db.NullString `db:"mauAvailability" json:"mauAvailability"`
	MauJacktype          db.NullString `db:"mauJacktype" json:"mauJacktype"`
	MauAutoNegSupported  db.NullBool   `db:"mauAutoNegSupported" json:"mauAutoNegSupported"`
	MauAutoNegAdminState db.NullBool   `db:"mauAutoNegAdminState" json:"mauAutoNegAdminState"`
	CreatedAt            db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt            db.NullTime   `db:"updated_at" json:"updated_at"`

	Switcher          *Switcher          `db:"-" json:"-"`
	PhysicalInterface *PhysicalInterface `db:"-" json:"-"`
}

// TableName returns the table name.
func (SwitchPort) TableName() string { return "switchport" }

// TypeID returns the port type as an int (0 when null).
func (s *SwitchPort) TypeID() int { return int(s.Type.Or(0)) }

// TypeText returns the port type label.
func (s *SwitchPort) TypeText() string { return SwitchPortTypes[s.TypeID()] }

// IsType reports whether the port is of the given type.
func (s *SwitchPort) IsType(t int) bool { return s.TypeID() == t }

// IsOperUp reports whether the SNMP oper status is up (1).
func (s *SwitchPort) IsOperUp() bool { return s.IfOperStatus.Valid && s.IfOperStatus.Int64 == 1 }

// SNMP identifier escapes : & @ and space in ifName (SwitchPort::ifnameToSNMPIdentifier).
func (s *SwitchPort) SNMPIdentifier() string {
	n := s.IfName.String
	n = strings.ReplaceAll(n, ":", "\\:")
	n = strings.ReplaceAll(n, "&", "\\&")
	n = strings.ReplaceAll(n, "@", "\\@")
	n = strings.ReplaceAll(n, " ", "\\ ")
	return n
}

// SflowReceiver maps table `sflow_receiver`.
type SflowReceiver struct {
	ID                 int64        `db:"id" json:"id"`
	VirtualInterfaceID db.NullInt64 `db:"virtual_interface_id" json:"virtual_interface_id"`
	DstIP              string       `db:"dst_ip" json:"dst_ip"`
	DstPort            int64        `db:"dst_port" json:"dst_port"`
	CreatedAt          db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt          db.NullTime  `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (SflowReceiver) TableName() string { return "sflow_receiver" }

// IPv4AddressTable / IPv6AddressTable helpers for protocol-generic SQL.
func AddressTable(protocol int) string {
	if protocol == ProtoIPv6 {
		return "ipv6address"
	}
	return "ipv4address"
}

// AddressColumn returns "ipv6addressid" or "ipv4addressid" for VLI joins.
func AddressColumn(protocol int) string {
	if protocol == ProtoIPv6 {
		return "ipv6addressid"
	}
	return "ipv4addressid"
}
