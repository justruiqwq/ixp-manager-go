package models

import (
	"ixpm/internal/db"
)

// Location maps table `location`.
type Location struct {
	ID            int64         `db:"id" json:"id"`
	Name          db.NullString `db:"name" json:"name"`
	Shortname     db.NullString `db:"shortname" json:"shortname"`
	Tag           db.NullString `db:"tag" json:"tag"`
	Address       db.NullString `db:"address" json:"address"`
	NocPhone      db.NullString `db:"nocphone" json:"nocphone"`
	NocFax        db.NullString `db:"nocfax" json:"nocfax"`
	NocEmail      db.NullString `db:"nocemail" json:"nocemail"`
	OfficePhone   db.NullString `db:"officephone" json:"officephone"`
	OfficeFax     db.NullString `db:"officefax" json:"officefax"`
	OfficeEmail   db.NullString `db:"officeemail" json:"officeemail"`
	Notes         db.NullString `db:"notes" json:"notes"`
	PdbFacilityID db.NullInt64  `db:"pdb_facility_id" json:"pdb_facility_id"`
	City          db.NullString `db:"city" json:"city"`
	Country       db.NullString `db:"country" json:"country"`
	CreatedAt     db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Location) TableName() string { return "location" }

// Cabinet maps table `cabinet`.
type Cabinet struct {
	ID          int64         `db:"id" json:"id"`
	LocationID  db.NullInt64  `db:"locationid" json:"locationid"`
	Name        db.NullString `db:"name" json:"name"`
	Colocation  db.NullString `db:"colocation" json:"colocation"`
	Height      db.NullInt64  `db:"height" json:"height"`
	Type        db.NullString `db:"type" json:"type"`
	Notes       db.NullString `db:"notes" json:"notes"`
	UCountsFrom db.NullInt64  `db:"u_counts_from" json:"u_counts_from"`
	CreatedAt   db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime   `db:"updated_at" json:"updated_at"`

	Location *Location `db:"-" json:"-"`
}

// TableName returns the table name.
func (Cabinet) TableName() string { return "cabinet" }

// Infrastructure maps table `infrastructure`.
type Infrastructure struct {
	ID                   int64         `db:"id" json:"id"`
	Name                 db.NullString `db:"name" json:"name"`
	Shortname            db.NullString `db:"shortname" json:"shortname"`
	IsPrimary            bool          `db:"isPrimary" json:"isPrimary"`
	PeeringDBIxID        db.NullInt64  `db:"peeringdb_ix_id" json:"peeringdb_ix_id"`
	IXFIxID              db.NullInt64  `db:"ixf_ix_id" json:"ixf_ix_id"`
	ExcludeFromIXFExport bool          `db:"exclude_from_ixf_export" json:"exclude_from_ixf_export"`
	Country              db.NullString `db:"country" json:"country"`
	Notes                db.NullString `db:"notes" json:"notes"`
	CreatedAt            db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt            db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Infrastructure) TableName() string { return "infrastructure" }

// Vendor maps table `vendor`.
type Vendor struct {
	ID         int64         `db:"id" json:"id"`
	Name       db.NullString `db:"name" json:"name"`
	Shortname  db.NullString `db:"shortname" json:"shortname"`
	NagiosName db.NullString `db:"nagios_name" json:"nagios_name"`
	BundleName db.NullString `db:"bundle_name" json:"bundle_name"`
	CreatedAt  db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt  db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Vendor) TableName() string { return "vendor" }

// ConsoleServer maps table `console_server`.
type ConsoleServer struct {
	ID           int64         `db:"id" json:"id"`
	VendorID     db.NullInt64  `db:"vendor_id" json:"vendor_id"`
	CabinetID    db.NullInt64  `db:"cabinet_id" json:"cabinet_id"`
	Name         db.NullString `db:"name" json:"name"`
	Hostname     db.NullString `db:"hostname" json:"hostname"`
	Model        db.NullString `db:"model" json:"model"`
	SerialNumber db.NullString `db:"serialNumber" json:"serialNumber"`
	Active       db.NullBool   `db:"active" json:"active"`
	Notes        db.NullString `db:"notes" json:"notes"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime   `db:"updated_at" json:"updated_at"`

	Vendor  *Vendor  `db:"-" json:"-"`
	Cabinet *Cabinet `db:"-" json:"-"`
}

// TableName returns the table name.
func (ConsoleServer) TableName() string { return "console_server" }

// Console server connection enums.
const (
	ConsoleSpeedMin = 300
	ConsoleSpeedMax = 230400

	ConsoleParityEven = 1
	ConsoleParityOdd  = 2
	ConsoleParityNone = 3

	FlowControlNone    = 1
	FlowControlRTSCTS  = 2
	FlowControlXonXoff = 3
)

// ConsoleSpeeds lists the supported console speeds.
var ConsoleSpeeds = []int{300, 600, 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400}

// ConsoleParities maps parity to label.
var ConsoleParities = map[int]string{ConsoleParityEven: "Even", ConsoleParityOdd: "Odd", ConsoleParityNone: "None"}

// FlowControls maps flow control to label.
var FlowControls = map[int]string{FlowControlNone: "None", FlowControlRTSCTS: "RTS/CTS", FlowControlXonXoff: "XON/XOFF"}

// StopBits lists the stop bit options.
var StopBits = []int{1, 2}

// ConsoleServerConnection maps table `consoleserverconnection`.
type ConsoleServerConnection struct {
	ID              int64         `db:"id" json:"id"`
	CustID          db.NullInt64  `db:"custid" json:"custid"`
	Description     db.NullString `db:"description" json:"description"`
	Port            db.NullString `db:"port" json:"port"`
	Speed           db.NullInt64  `db:"speed" json:"speed"`
	Parity          db.NullInt64  `db:"parity" json:"parity"`
	StopBits        db.NullInt64  `db:"stopbits" json:"stopbits"`
	FlowControl     db.NullInt64  `db:"flowcontrol" json:"flowcontrol"`
	Autobaud        db.NullBool   `db:"autobaud" json:"autobaud"`
	Notes           db.NullString `db:"notes" json:"notes"`
	ConsoleServerID db.NullInt64  `db:"console_server_id" json:"console_server_id"`
	CreatedAt       db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt       db.NullTime   `db:"updated_at" json:"updated_at"`

	ConsoleServer *ConsoleServer `db:"-" json:"-"`
}

// TableName returns the table name.
func (ConsoleServerConnection) TableName() string { return "consoleserverconnection" }

// NetworkInfo maps table `networkinfo`.
type NetworkInfo struct {
	ID         int64         `db:"id" json:"id"`
	VlanID     db.NullInt64  `db:"vlanid" json:"vlanid"`
	Protocol   db.NullInt64  `db:"protocol" json:"protocol"`
	Network    db.NullString `db:"network" json:"network"`
	Masklen    db.NullInt64  `db:"masklen" json:"masklen"`
	RS1Address db.NullString `db:"rs1address" json:"rs1address"`
	RS2Address db.NullString `db:"rs2address" json:"rs2address"`
	DNSFile    db.NullString `db:"dnsfile" json:"dnsfile"`
	CreatedAt  db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt  db.NullTime   `db:"updated_at" json:"updated_at"`

	Vlan *Vlan `db:"-" json:"-"`
}

// TableName returns the table name.
func (NetworkInfo) TableName() string { return "networkinfo" }

// Oui maps table `oui`.
type Oui struct {
	ID           int64       `db:"id" json:"id"`
	OUI          string      `db:"oui" json:"oui"`
	Organisation string      `db:"organisation" json:"organisation"`
	CreatedAt    db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (Oui) TableName() string { return "oui" }

// NetInfo maps the legacy table `netinfo` (read only, kept for completeness).
type NetInfo struct {
	ID       int64  `db:"id" json:"id"`
	VlanID   int64  `db:"vlan_id" json:"vlan_id"`
	Protocol int64  `db:"protocol" json:"protocol"`
	Property string `db:"property" json:"property"`
	IX       int64  `db:"ix" json:"ix"`
	Value    string `db:"value" json:"value"`
}

// TableName returns the table name.
func (NetInfo) TableName() string { return "netinfo" }
