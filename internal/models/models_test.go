package models

import (
	"os"
	"reflect"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"ixpm/internal/db"
)

// testDB returns a connection to the IXP Manager test database when
// IXPM_TEST_DSN is set; otherwise the test is skipped. The expected
// database is one produced by the upstream Laravel migrations (see
// tools/php-ixpm/build-schema.sh) populated with the CI fixtures.
func testDB(t *testing.T) *sqlx.DB {
	t.Helper()
	dsn := os.Getenv("IXPM_TEST_DSN")
	if dsn == "" {
		t.Skip("IXPM_TEST_DSN not set; skipping database mapping test")
	}
	if !strings.Contains(dsn, "/") { // a flag rather than a DSN: use the default test database
		dsn = "ixp:password@tcp(127.0.0.1:3306)/ixp?parseTime=true&loc=UTC"
	}
	db, err := sqlx.Connect("mysql", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// TestStructMappingScansEveryTable verifies that every model struct can be
// populated via `SELECT *` from the real schema: this catches any column
// name or type drift between the Go structs and the database.
func TestStructMappingScansEveryTable(t *testing.T) {
	db := testDB(t)

	cases := []struct {
		table string
		dest  any
	}{
		{"api_keys", &ApiKey{}},
		{"app_passwords", &AppPassword{}},
		{"asns", &Asn{}},
		{"atlas_measurements", &AtlasMeasurement{}},
		{"atlas_probes", &AtlasProbe{}},
		{"atlas_results", &AtlasResult{}},
		{"atlas_runs", &AtlasRun{}},
		{"bgp_sessions", &BgpSession{}},
		{"bgpsessiondata", &BgpSessionData{}},
		{"cabinet", &Cabinet{}},
		{"company_billing_detail", &CompanyBillingDetail{}},
		{"company_registration_detail", &CompanyRegisteredDetail{}},
		{"console_server", &ConsoleServer{}},
		{"consoleserverconnection", &ConsoleServerConnection{}},
		{"contact", &Contact{}},
		{"contact_group", &ContactGroup{}},
		{"contact_to_group", &ContactToGroup{}},
		{"corebundles", &CoreBundle{}},
		{"coreinterfaces", &CoreInterface{}},
		{"corelinks", &CoreLink{}},
		{"cust", &Customer{}},
		{"cust_notes", &CustomerNote{}},
		{"cust_tag", &CustomerTag{}},
		{"cust_to_cust_tag", &CustomerToCustomerTag{}},
		{"custkit", &CustomerEquipment{}},
		{"customer_to_users", &CustomerToUser{}},
		{"docstore_customer_directories", &DocstoreCustomerDirectory{}},
		{"docstore_customer_files", &DocstoreCustomerFile{}},
		{"docstore_directories", &DocstoreDirectory{}},
		{"docstore_files", &DocstoreFile{}},
		{"docstore_logs", &DocstoreLog{}},
		{"infrastructure", &Infrastructure{}},
		{"ipv4address", &IPv4Address{}},
		{"ipv6address", &IPv6Address{}},
		{"irrdb_asn", &IrrdbAsn{}},
		{"irrdb_prefix", &IrrdbPrefix{}},
		{"irrdb_update_logs", &IrrdbUpdateLog{}},
		{"irrdbconfig", &IrrdbConfig{}},
		{"l2address", &Layer2Address{}},
		{"location", &Location{}},
		{"log", &Log{}},
		{"logos", &Logo{}},
		{"macaddress", &MacAddress{}},
		{"networkinfo", &NetworkInfo{}},
		{"oui", &Oui{}},
		{"p2p_daily_stats", &P2pDailyStats{}},
		{"patch_panel", &PatchPanel{}},
		{"patch_panel_port", &PatchPanelPort{}},
		{"patch_panel_port_file", &PatchPanelPortFile{}},
		{"patch_panel_port_history", &PatchPanelPortHistory{}},
		{"patch_panel_port_history_file", &PatchPanelPortHistoryFile{}},
		{"peering_manager", &PeeringManager{}},
		{"physicalinterface", &PhysicalInterface{}},
		{"route_server_filters", &RouteServerFilter{}},
		{"route_server_filters_prod", &RouteServerFilterProd{}},
		{"routers", &Router{}},
		{"sflow_receiver", &SflowReceiver{}},
		{"switch", &Switcher{}},
		{"switchport", &SwitchPort{}},
		{"task_last_run", &TaskLastRun{}},
		{"traffic_daily", &TrafficDaily{}},
		{"traffic_daily_phys_ints", &TrafficDailyPhysInt{}},
		{"unknown_user_login_attempts", &UnknownUserLoginAttempt{}},
		{"user", &User{}},
		{"user_2fa", &User2FA{}},
		{"user_logins", &UserLoginHistory{}},
		{"user_remember_tokens", &UserRememberToken{}},
		{"vendor", &Vendor{}},
		{"virtualinterface", &VirtualInterface{}},
		{"vlan", &Vlan{}},
		{"vlaninterface", &VlanInterface{}},
	}

	for _, c := range cases {
		c := c
		t.Run(c.table, func(t *testing.T) {
			rows, err := db.Queryx("SELECT * FROM `" + c.table + "` LIMIT 1")
			if err != nil {
				t.Fatalf("query %s: %v", c.table, err)
			}
			defer rows.Close()
			if !rows.Next() {
				t.Skipf("table %s is empty", c.table)
			}
			if err := rows.StructScan(c.dest); err != nil {
				t.Fatalf("scan %s into %T: %v", c.table, c.dest, err)
			}
		})
	}
}

// TestTableNameMethods ensures every model reports the right table.
func TestTableNameMethods(t *testing.T) {
	if (Customer{}).TableName() != "cust" {
		t.Errorf("customer table")
	}
	if (User{}).TableName() != "user" {
		t.Errorf("user table")
	}
	if (Switcher{}).TableName() != "switch" {
		t.Errorf("switch table")
	}
	if (CustomerNote{}).TableName() != "cust_notes" {
		t.Errorf("cust_notes table")
	}
	if (UserLoginHistory{}).TableName() != "user_logins" {
		t.Errorf("user_logins table")
	}
	if (TrafficDailyPhysInt{}).TableName() != "traffic_daily_phys_ints" {
		t.Errorf("traffic_daily_phys_ints table")
	}
	if (RouteServerFilterProd{}).TableName() != "route_server_filters_prod" {
		t.Errorf("route_server_filters_prod table")
	}
}

func TestCustomerHelpers(t *testing.T) {
	c := &Customer{Name: db.NullStringFrom("Imagine Communications"), AbbreviatedName: db.NullStringFrom("IMAGINE"), Shortname: db.NullStringFrom("imagine"), Autsys: db.Int64From(25441), Type: db.Int64From(CustTypeFull)}
	if got := c.FormattedName("%a (AS%i)"); got != "IMAGINE (AS25441)" {
		t.Errorf("FormattedName = %q", got)
	}
	if got := c.FormattedName(""); got != "IMAGINE [AS25441]" {
		t.Errorf("default FormattedName = %q", got)
	}
	c.Type = db.Int64From(CustTypeAssociate)
	if got := c.FormattedName("%n"); got != "IMAGINE" {
		t.Errorf("associate FormattedName = %q", got)
	}
	c.Type = db.Int64From(CustTypeFull)
	c.PeeringMacro = db.NullStringFrom("AS-IMAGINE")
	m, err := c.AsMacro(4, "AS", false)
	if err != nil || m != "AS-IMAGINE" {
		t.Errorf("AsMacro v4 = %q err=%v", m, err)
	}
	c.PeeringMacroV6 = db.NullStringFrom("AS-IMAGINE6")
	m, _ = c.AsMacro(6, "AS", false)
	if m != "AS-IMAGINE6" {
		t.Errorf("AsMacro v6 = %q", m)
	}
	c.PeeringMacro = db.NullString{}
	c.PeeringMacroV6 = db.NullString{}
	m, _ = c.AsMacro(4, "AS", false)
	if m != "AS25441" {
		t.Errorf("AsMacro fallback = %q", m)
	}
	if _, err := c.AsMacro(5, "AS", false); err == nil {
		t.Errorf("invalid protocol should error")
	}
}

func TestMACFormatting(t *testing.T) {
	if got := FormatMAC("001b21aabbcc", ":"); got != "00:1b:21:aa:bb:cc" {
		t.Errorf("FormatMAC = %q", got)
	}
	if got := FormatMAC("00:1B:21-AA-BB-CC", "."); got != "00.1b.21.aa.bb.cc" {
		t.Errorf("FormatMAC dotted = %q", got)
	}
	if got := NormalizeMAC("00:1b:21:aa:bb:cc"); got != "001b21aabbcc" {
		t.Errorf("NormalizeMAC = %q", got)
	}
	if got := NormalizeMAC("short"); got != "" {
		t.Errorf("NormalizeMAC short should be empty")
	}
}

// TestStructTagsMatchSchema compares every struct's `db:"..."` tags against
// information_schema.columns so that even empty tables are verified.
func TestStructTagsMatchSchema(t *testing.T) {
	dbx := testDB(t)
	cases := map[string][]any{
		"api_keys": {ApiKey{}}, "app_passwords": {AppPassword{}}, "asns": {Asn{}},
		"atlas_measurements": {AtlasMeasurement{}}, "atlas_probes": {AtlasProbe{}}, "atlas_results": {AtlasResult{}}, "atlas_runs": {AtlasRun{}},
		"bgp_sessions": {BgpSession{}}, "bgpsessiondata": {BgpSessionData{}}, "cabinet": {Cabinet{}},
		"company_billing_detail": {CompanyBillingDetail{}}, "company_registration_detail": {CompanyRegisteredDetail{}},
		"console_server": {ConsoleServer{}}, "consoleserverconnection": {ConsoleServerConnection{}}, "contact": {Contact{}},
		"contact_group": {ContactGroup{}}, "contact_to_group": {ContactToGroup{}}, "corebundles": {CoreBundle{}},
		"coreinterfaces": {CoreInterface{}}, "corelinks": {CoreLink{}}, "cust": {Customer{}}, "cust_notes": {CustomerNote{}},
		"cust_tag": {CustomerTag{}}, "cust_to_cust_tag": {CustomerToCustomerTag{}}, "custkit": {CustomerEquipment{}},
		"customer_to_users": {CustomerToUser{}}, "docstore_customer_directories": {DocstoreCustomerDirectory{}},
		"docstore_customer_files": {DocstoreCustomerFile{}}, "docstore_directories": {DocstoreDirectory{}},
		"docstore_files": {DocstoreFile{}}, "docstore_logs": {DocstoreLog{}}, "infrastructure": {Infrastructure{}},
		"ipv4address": {IPv4Address{}}, "ipv6address": {IPv6Address{}}, "irrdb_asn": {IrrdbAsn{}}, "irrdb_prefix": {IrrdbPrefix{}},
		"irrdb_update_logs": {IrrdbUpdateLog{}}, "irrdbconfig": {IrrdbConfig{}}, "l2address": {Layer2Address{}}, "location": {Location{}},
		"log": {Log{}}, "logos": {Logo{}}, "macaddress": {MacAddress{}}, "networkinfo": {NetworkInfo{}}, "oui": {Oui{}},
		"p2p_daily_stats": {P2pDailyStats{}}, "patch_panel": {PatchPanel{}}, "patch_panel_port": {PatchPanelPort{}},
		"patch_panel_port_file": {PatchPanelPortFile{}}, "patch_panel_port_history": {PatchPanelPortHistory{}},
		"patch_panel_port_history_file": {PatchPanelPortHistoryFile{}}, "peering_manager": {PeeringManager{}},
		"physicalinterface": {PhysicalInterface{}}, "route_server_filters": {RouteServerFilter{}},
		"route_server_filters_prod": {RouteServerFilterProd{}}, "routers": {Router{}}, "sflow_receiver": {SflowReceiver{}},
		"switch": {Switcher{}}, "switchport": {SwitchPort{}}, "task_last_run": {TaskLastRun{}}, "traffic_daily": {TrafficDaily{}},
		"traffic_daily_phys_ints": {TrafficDailyPhysInt{}}, "unknown_user_login_attempts": {UnknownUserLoginAttempt{}},
		"user": {User{}}, "user_2fa": {User2FA{}}, "user_logins": {UserLoginHistory{}}, "user_remember_tokens": {UserRememberToken{}},
		"vendor": {Vendor{}}, "virtualinterface": {VirtualInterface{}}, "vlan": {Vlan{}}, "vlaninterface": {VlanInterface{}},
	}
	for table, dests := range cases {
		table, dests := table, dests
		t.Run(table, func(t *testing.T) {
			var dbCols []string
			if err := dbx.Select(&dbCols, "SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION", table); err != nil {
				t.Fatalf("columns: %v", err)
			}
			if len(dbCols) == 0 {
				t.Fatalf("table %s not found", table)
			}
			m := dbx.Mapper
			structCols := m.TraversalsByName(reflect.TypeOf(dests[0]), dbCols)
			for i, col := range dbCols {
				if len(structCols[i]) == 0 {
					t.Errorf("%s: struct has no field for column %q", table, col)
				}
			}
		})
	}
}
