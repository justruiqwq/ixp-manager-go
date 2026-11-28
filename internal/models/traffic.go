package models

import (
	"ixpm/internal/db"
)

// TrafficDaily maps table `traffic_daily`: one row per customer, day and
// category with aggregated day/week/month/year figures.
type TrafficDaily struct {
	ID       int64         `db:"id" json:"id"`
	CustID   int64         `db:"cust_id" json:"cust_id"`
	Day      db.Date       `db:"day" json:"day"`
	Category db.NullString `db:"category" json:"category"`

	DayAvgIn    db.NullInt64 `db:"day_avg_in" json:"day_avg_in"`
	DayAvgOut   db.NullInt64 `db:"day_avg_out" json:"day_avg_out"`
	DayMaxIn    db.NullInt64 `db:"day_max_in" json:"day_max_in"`
	DayMaxOut   db.NullInt64 `db:"day_max_out" json:"day_max_out"`
	DayTotIn    db.NullInt64 `db:"day_tot_in" json:"day_tot_in"`
	DayTotOut   db.NullInt64 `db:"day_tot_out" json:"day_tot_out"`
	WeekAvgIn   db.NullInt64 `db:"week_avg_in" json:"week_avg_in"`
	WeekAvgOut  db.NullInt64 `db:"week_avg_out" json:"week_avg_out"`
	WeekMaxIn   db.NullInt64 `db:"week_max_in" json:"week_max_in"`
	WeekMaxOut  db.NullInt64 `db:"week_max_out" json:"week_max_out"`
	WeekTotIn   db.NullInt64 `db:"week_tot_in" json:"week_tot_in"`
	WeekTotOut  db.NullInt64 `db:"week_tot_out" json:"week_tot_out"`
	MonthAvgIn  db.NullInt64 `db:"month_avg_in" json:"month_avg_in"`
	MonthAvgOut db.NullInt64 `db:"month_avg_out" json:"month_avg_out"`
	MonthMaxIn  db.NullInt64 `db:"month_max_in" json:"month_max_in"`
	MonthMaxOut db.NullInt64 `db:"month_max_out" json:"month_max_out"`
	MonthTotIn  db.NullInt64 `db:"month_tot_in" json:"month_tot_in"`
	MonthTotOut db.NullInt64 `db:"month_tot_out" json:"month_tot_out"`
	YearAvgIn   db.NullInt64 `db:"year_avg_in" json:"year_avg_in"`
	YearAvgOut  db.NullInt64 `db:"year_avg_out" json:"year_avg_out"`
	YearMaxIn   db.NullInt64 `db:"year_max_in" json:"year_max_in"`
	YearMaxOut  db.NullInt64 `db:"year_max_out" json:"year_max_out"`
	YearTotIn   db.NullInt64 `db:"year_tot_in" json:"year_tot_in"`
	YearTotOut  db.NullInt64 `db:"year_tot_out" json:"year_tot_out"`

	CreatedAt db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime `db:"updated_at" json:"updated_at"`

	Customer *Customer `db:"-" json:"-"`
}

// TableName returns the table name.
func (TrafficDaily) TableName() string { return "traffic_daily" }

// TrafficDailyPhysInt maps table `traffic_daily_phys_ints`.
type TrafficDailyPhysInt struct {
	ID                  int64         `db:"id" json:"id"`
	PhysicalInterfaceID int64         `db:"physicalinterface_id" json:"physicalinterface_id"`
	Day                 db.Date       `db:"day" json:"day"`
	Category            db.NullString `db:"category" json:"category"`

	DayAvgIn      db.NullInt64 `db:"day_avg_in" json:"day_avg_in"`
	DayAvgOut     db.NullInt64 `db:"day_avg_out" json:"day_avg_out"`
	DayMaxIn      db.NullInt64 `db:"day_max_in" json:"day_max_in"`
	DayMaxOut     db.NullInt64 `db:"day_max_out" json:"day_max_out"`
	DayMaxInAt    db.NullTime  `db:"day_max_in_at" json:"day_max_in_at"`
	DayMaxOutAt   db.NullTime  `db:"day_max_out_at" json:"day_max_out_at"`
	DayTotIn      db.NullInt64 `db:"day_tot_in" json:"day_tot_in"`
	DayTotOut     db.NullInt64 `db:"day_tot_out" json:"day_tot_out"`
	WeekAvgIn     db.NullInt64 `db:"week_avg_in" json:"week_avg_in"`
	WeekAvgOut    db.NullInt64 `db:"week_avg_out" json:"week_avg_out"`
	WeekMaxIn     db.NullInt64 `db:"week_max_in" json:"week_max_in"`
	WeekMaxOut    db.NullInt64 `db:"week_max_out" json:"week_max_out"`
	WeekMaxInAt   db.NullTime  `db:"week_max_in_at" json:"week_max_in_at"`
	WeekMaxOutAt  db.NullTime  `db:"week_max_out_at" json:"week_max_out_at"`
	WeekTotIn     db.NullInt64 `db:"week_tot_in" json:"week_tot_in"`
	WeekTotOut    db.NullInt64 `db:"week_tot_out" json:"week_tot_out"`
	MonthAvgIn    db.NullInt64 `db:"month_avg_in" json:"month_avg_in"`
	MonthAvgOut   db.NullInt64 `db:"month_avg_out" json:"month_avg_out"`
	MonthMaxIn    db.NullInt64 `db:"month_max_in" json:"month_max_in"`
	MonthMaxOut   db.NullInt64 `db:"month_max_out" json:"month_max_out"`
	MonthMaxInAt  db.NullTime  `db:"month_max_in_at" json:"month_max_in_at"`
	MonthMaxOutAt db.NullTime  `db:"month_max_out_at" json:"month_max_out_at"`
	MonthTotIn    db.NullInt64 `db:"month_tot_in" json:"month_tot_in"`
	MonthTotOut   db.NullInt64 `db:"month_tot_out" json:"month_tot_out"`
	YearAvgIn     db.NullInt64 `db:"year_avg_in" json:"year_avg_in"`
	YearAvgOut    db.NullInt64 `db:"year_avg_out" json:"year_avg_out"`
	YearMaxIn     db.NullInt64 `db:"year_max_in" json:"year_max_in"`
	YearMaxOut    db.NullInt64 `db:"year_max_out" json:"year_max_out"`
	YearMaxInAt   db.NullTime  `db:"year_max_in_at" json:"year_max_in_at"`
	YearMaxOutAt  db.NullTime  `db:"year_max_out_at" json:"year_max_out_at"`
	YearTotIn     db.NullInt64 `db:"year_tot_in" json:"year_tot_in"`
	YearTotOut    db.NullInt64 `db:"year_tot_out" json:"year_tot_out"`

	CreatedAt db.NullTime `db:"created_at" json:"created_at"`
	UpdatedAt db.NullTime `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (TrafficDailyPhysInt) TableName() string { return "traffic_daily_phys_ints" }

// P2pDailyStats maps table `p2p_daily_stats`.
type P2pDailyStats struct {
	ID           int64        `db:"id" json:"id"`
	Day          db.Date      `db:"day" json:"day"`
	CustID       int64        `db:"cust_id" json:"cust_id"`
	PeerID       int64        `db:"peer_id" json:"peer_id"`
	IPv4TotalIn  db.NullInt64 `db:"ipv4_total_in" json:"ipv4_total_in"`
	IPv4TotalOut db.NullInt64 `db:"ipv4_total_out" json:"ipv4_total_out"`
	IPv6TotalIn  db.NullInt64 `db:"ipv6_total_in" json:"ipv6_total_in"`
	IPv6TotalOut db.NullInt64 `db:"ipv6_total_out" json:"ipv6_total_out"`
	IPv4MaxIn    db.NullInt64 `db:"ipv4_max_in" json:"ipv4_max_in"`
	IPv4MaxOut   db.NullInt64 `db:"ipv4_max_out" json:"ipv4_max_out"`
	IPv6MaxIn    db.NullInt64 `db:"ipv6_max_in" json:"ipv6_max_in"`
	IPv6MaxOut   db.NullInt64 `db:"ipv6_max_out" json:"ipv6_max_out"`
	CreatedAt    db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime  `db:"updated_at" json:"updated_at"`

	Peer *Customer `db:"-" json:"-"`
}

// TableName returns the table name.
func (P2pDailyStats) TableName() string { return "p2p_daily_stats" }

// TotalTraffic sums the four totals.
func (p *P2pDailyStats) TotalTraffic() int64 {
	return p.IPv4TotalIn.Or(0) + p.IPv4TotalOut.Or(0) + p.IPv6TotalIn.Or(0) + p.IPv6TotalOut.Or(0)
}

// Traffic95th maps the legacy table `traffic_95th`.
type Traffic95th struct {
	ID       int64        `db:"id" json:"id"`
	CustID   int64        `db:"cust_id" json:"cust_id"`
	Datetime db.Time      `db:"datetime" json:"datetime"`
	Average  db.NullInt64 `db:"average" json:"average"`
	Max      db.NullInt64 `db:"max" json:"max"`
}

// TableName returns the table name.
func (Traffic95th) TableName() string { return "traffic_95th" }

// Traffic95thMonthly maps the legacy table `traffic_95th_monthly`.
type Traffic95thMonthly struct {
	ID      int64        `db:"id" json:"id"`
	CustID  int64        `db:"cust_id" json:"cust_id"`
	Month   db.Date      `db:"month" json:"month"`
	Max95th db.NullInt64 `db:"max_95th" json:"max_95th"`
}

// TableName returns the table name.
func (Traffic95thMonthly) TableName() string { return "traffic_95th_monthly" }

// Asn maps table `asns` (ASN database from bgp.tools).
type Asn struct {
	ASN         int64  `db:"asn" json:"asn"`
	Name        string `db:"name" json:"name"`
	Class       string `db:"class" json:"class"`
	CountryCode string `db:"country_code" json:"country_code"`
}

// TableName returns the table name.
func (Asn) TableName() string { return "asns" }

// AtlasProbe maps table `atlas_probes`.
type AtlasProbe struct {
	ID            int64         `db:"id" json:"id"`
	CustID        int64         `db:"cust_id" json:"cust_id"`
	AddressV4     db.NullString `db:"address_v4" json:"address_v4"`
	AddressV6     db.NullString `db:"address_v6" json:"address_v6"`
	V4Enabled     db.NullBool   `db:"v4_enabled" json:"v4_enabled"`
	V6Enabled     db.NullBool   `db:"v6_enabled" json:"v6_enabled"`
	ASN           db.NullInt64  `db:"asn" json:"asn"`
	AtlasID       int64         `db:"atlas_id" json:"atlas_id"`
	IsAnchor      bool          `db:"is_anchor" json:"is_anchor"`
	IsPublic      bool          `db:"is_public" json:"is_public"`
	LastConnected db.NullTime   `db:"last_connected" json:"last_connected"`
	Status        db.NullString `db:"status" json:"status"`
	APIData       JSON          `db:"api_data" json:"api_data"`
	CreatedAt     db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime   `db:"updated_at" json:"updated_at"`

	Customer *Customer `db:"-" json:"-"`
}

// TableName returns the table name.
func (AtlasProbe) TableName() string { return "atlas_probes" }

// AtlasRun maps table `atlas_runs`.
type AtlasRun struct {
	ID          int64        `db:"id" json:"id"`
	VlanID      db.NullInt64 `db:"vlan_id" json:"vlan_id"`
	Protocol    db.NullInt64 `db:"protocol" json:"protocol"`
	ScheduledAt db.NullTime  `db:"scheduled_at" json:"scheduled_at"`
	StartedAt   db.NullTime  `db:"started_at" json:"started_at"`
	CompletedAt db.NullTime  `db:"completed_at" json:"completed_at"`
	CreatedAt   db.NullTime  `db:"created_at" json:"created_at"`
	UpdatedAt   db.NullTime  `db:"updated_at" json:"updated_at"`

	Vlan *Vlan `db:"-" json:"-"`
}

// TableName returns the table name.
func (AtlasRun) TableName() string { return "atlas_runs" }

// AtlasRun schedule modes.
const (
	AtlasScheduledAtNow      = 1
	AtlasScheduledAtDatetime = 2
)

// AtlasMeasurement maps table `atlas_measurements`.
type AtlasMeasurement struct {
	ID           int64         `db:"id" json:"id"`
	RunID        int64         `db:"run_id" json:"run_id"`
	CustSource   db.NullInt64  `db:"cust_source" json:"cust_source"`
	CustDest     db.NullInt64  `db:"cust_dest" json:"cust_dest"`
	AtlasID      db.NullInt64  `db:"atlas_id" json:"atlas_id"`
	AtlasCreate  db.NullTime   `db:"atlas_create" json:"atlas_create"`
	AtlasStart   db.NullTime   `db:"atlas_start" json:"atlas_start"`
	AtlasStop    db.NullTime   `db:"atlas_stop" json:"atlas_stop"`
	AtlasData    JSON          `db:"atlas_data" json:"atlas_data"`
	AtlasRequest JSON          `db:"atlas_request" json:"atlas_request"`
	AtlasState   db.NullString `db:"atlas_state" json:"atlas_state"`
	CreatedAt    db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt    db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (AtlasMeasurement) TableName() string { return "atlas_measurements" }

// AtlasResult maps table `atlas_results`.
type AtlasResult struct {
	ID            int64         `db:"id" json:"id"`
	MeasurementID db.NullInt64  `db:"measurement_id" json:"measurement_id"`
	Routing       db.NullString `db:"routing" json:"routing"`
	Path          db.NullString `db:"path" json:"path"`
	CreatedAt     db.NullTime   `db:"created_at" json:"created_at"`
	UpdatedAt     db.NullTime   `db:"updated_at" json:"updated_at"`
}

// TableName returns the table name.
func (AtlasResult) TableName() string { return "atlas_results" }
