package store

import (
	"context"
	"os"
	"testing"

	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("IXPM_TEST_DSN")
	if dsn == "" {
		t.Skip("IXPM_TEST_DSN not set; skipping store integration test")
	}
	d, err := db.Open(config.DBConfig{Host: "127.0.0.1", Port: 3306, Database: "ixp", Username: "ixp", Password: "password"})
	if err != nil {
		// Fall back to DSN-provided credentials if the defaults fail.
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return New(d)
}

func TestCustomerQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	c, err := s.Customers.GetByID(ctx, 5)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if c.Shortname.String != "imagine" || c.ASN() != 25441 {
		t.Errorf("unexpected customer: %s / %d", c.Shortname.String, c.ASN())
	}
	if c.FormattedName("%a (AS%i)") != "Imagine (AS25441)" {
		t.Errorf("FormattedName: %q", c.FormattedName("%a (AS%i)"))
	}

	rs, err := s.Customers.RouteServerClient(ctx, 5, 4)
	if err != nil {
		t.Fatalf("RouteServerClient: %v", err)
	}
	t.Logf("imagine rsclient v4: %v", rs)

	connected, err := s.Customers.GetConnected(ctx, false)
	if err != nil {
		t.Fatalf("GetConnected: %v", err)
	}
	if len(connected) == 0 {
		t.Fatalf("expected connected customers")
	}
	for _, cc := range connected {
		t.Logf("%s (AS%d) VIs=%d", cc.Name.String, cc.ASN(), len(cc.VirtualInterfaces))
		for _, vi := range cc.VirtualInterfaces {
			for _, vli := range vi.VlanInterfaces {
				t.Logf("  VLI %d vlan=%s ipv4=%s rsclient=%v l2=%d", vli.ID, vli.Vlan.Name.String, vli.Address(4), vli.IsRSClient(), len(vli.Layer2Addresses))
			}
		}
	}

	ca, err := s.Customers.CurrentActive(ctx, CurrentActiveOptions{Trafficking: true, Connected: true})
	if err != nil || len(ca) == 0 {
		t.Fatalf("CurrentActive: %v (%d)", err, len(ca))
	}
}

func TestUserQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	us, err := s.Users.Search(ctx, "imagine")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(us) == 0 {
		t.Fatalf("expected users")
	}
	for _, u := range us {
		t.Logf("user %d %s %s customers=%q privs=%q", u.ID, u.Username.String, u.Email.String, u.Customers.String, u.Privs.String)
	}

	full, err := s.Users.GetByUsername(ctx, us[0].Username.String)
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if err := s.Users.LoadPrivs(ctx, full); err != nil {
		t.Fatalf("LoadPrivs: %v", err)
	}
	t.Logf("privs for %s: %d (cust %d)", full.Username.String, full.Privs(), full.CustID.Int64)

	// API keys
	keys, err := s.Users.ListByPrivs(ctx, models.AuthSuperuser, true)
	if err != nil {
		t.Fatalf("ListByPrivs: %v", err)
	}
	t.Logf("superusers: %d", len(keys))
}

func TestApiKeyQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	var n int
	if err := s.db.GetContext(ctx, &n, "SELECT COUNT(*) FROM api_keys"); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Skip("no api keys in fixtures")
	}
	var legacy string
	if err := s.db.GetContext(ctx, &legacy, "SELECT api_key FROM api_keys WHERE api_key IS NOT NULL AND api_key != '' LIMIT 1"); err != nil {
		t.Skipf("no legacy keys: %v", err)
	}
	k, err := s.ApiKeys.GetByLegacyKey(ctx, legacy)
	if err != nil {
		t.Fatalf("GetByLegacyKey: %v", err)
	}
	t.Logf("legacy key id=%d user=%d expires=%s", k.ID, k.UserID, k.Expires.Format("2006-01-02"))
}

func TestInterfaceQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	vlans, err := s.Interfaces.VlansAll(ctx)
	if err != nil || len(vlans) == 0 {
		t.Fatalf("VlansAll: %v", err)
	}
	for _, v := range vlans {
		t.Logf("vlan %d %s tag=%d private=%v ixf=%v", v.ID, v.Name.String, v.Tag(), v.Private, v.ExportToIXF)
	}

	rows, err := s.Interfaces.ForProto(ctx, 2, 4, models.PIStatusConnected)
	if err != nil {
		t.Fatalf("ForProto: %v", err)
	}
	t.Logf("forProto vlan2 ipv4: %d rows", len(rows))
	for _, r := range rows[:min(3, len(rows))] {
		t.Logf("  %s AS%d addr=%s rs=%v vli=%d", r.AbrevCName.String, r.Autsys.Int64, r.Address.String, r.RSClient, r.Vliid)
	}

	addrs, err := s.Interfaces.VlanAddresses(ctx, 2, 4)
	if err != nil {
		t.Fatalf("VlanAddresses: %v", err)
	}
	t.Logf("vlan2 ipv4 addresses: %d (first: %s)", len(addrs), addrs[0].Address.String)

	peers, err := s.Interfaces.PeersForVlan(ctx, 2, 4)
	if err != nil {
		t.Fatalf("PeersForVlan: %v", err)
	}
	t.Logf("vlan2 ipv4 rs peers: %d", len(peers))

	arpa, err := s.Interfaces.ArpaDetails(ctx, 2, 4)
	if err != nil {
		t.Fatalf("ArpaDetails: %v", err)
	}
	t.Logf("arpa rows: %d", len(arpa))
}

func TestRoutingQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	routers, err := s.Routing.RoutersAll(ctx)
	if err != nil || len(routers) == 0 {
		t.Fatalf("RoutersAll: %v", err)
	}
	for _, r := range routers[:min(3, len(routers))] {
		t.Logf("router %s type=%s proto=%s vlan=%s api=%q", r.Handle, r.TypeText(), r.ProtocolString(), r.Vlan.Name.String, r.API.String)
	}
	h, err := s.Routing.RouterByHandle(ctx, routers[0].Handle)
	if err != nil || h == nil {
		t.Fatalf("RouterByHandle: %v", err)
	}

	lc, err := s.Routing.LargeCommunityRouters(ctx, 2)
	if err != nil {
		t.Fatalf("LargeCommunityRouters: %v", err)
	}
	t.Logf("vlan2 LC routers: %d", len(lc))

	inSync, err := s.Routing.RSFiltersInSync(ctx, 5)
	if err != nil {
		t.Fatalf("RSFiltersInSync: %v", err)
	}
	t.Logf("imagine rs filters in sync: %v", inSync)
}

func TestIrrdbQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	prefixes, err := s.Irrdb.PrefixesForCustomer(ctx, 5, 4)
	if err != nil {
		t.Fatalf("PrefixesForCustomer: %v", err)
	}
	t.Logf("imagine ipv4 irrdb prefixes: %d", len(prefixes))
	vals, err := s.Irrdb.ForCustomerAndProtocol(ctx, 5, 6, "prefix")
	if err != nil {
		t.Fatalf("ForCustomerAndProtocol: %v", err)
	}
	t.Logf("imagine ipv6 irrdb prefixes: %d", len(vals))
}

func TestSwitchQueries(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	sw, err := s.Switches.SwitchesAll(ctx)
	if err != nil || len(sw) == 0 {
		t.Fatalf("SwitchesAll: %v", err)
	}
	for _, x := range sw {
		t.Logf("switch %d %s hostname=%s infra=%d active=%v", x.ID, x.Name.String, x.Hostname.String, x.Infrastructure.Int64, x.IsActive())
	}
	ports, err := s.Switches.PortsWithPI(ctx, sw[0].ID, nil, nil, true, false)
	if err != nil {
		t.Fatalf("PortsWithPI: %v", err)
	}
	t.Logf("switch %s ports: %d", sw[0].Name.String, len(ports))
	vl, err := s.Interfaces.VlansForSwitch(ctx, sw[0].ID)
	if err != nil {
		t.Fatalf("VlansForSwitch: %v", err)
	}
	t.Logf("switch %s vlans: %d", sw[0].Name.String, len(vl))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
