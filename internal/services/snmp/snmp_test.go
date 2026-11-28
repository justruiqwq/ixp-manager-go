package snmp

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
)

// ---------------------------------------------------------------------------
// Fixture: a small Catalyst
// ---------------------------------------------------------------------------

// startAgent starts a simulator on a random localhost port for the test.
func startAgent(t *testing.T, table map[string]gosnmp.SnmpPDU) *Simulator {
	t.Helper()
	a, err := NewSimulator("127.0.0.1:0", "public", table)
	if err != nil {
		t.Fatalf("simulator: %v", err)
	}
	t.Cleanup(a.Close)
	return a
}

// ciscoTable models a small Catalyst: 3 interfaces (2 physical, 1 LAG),
// MAU rows only for ifIndex 1, LAG rows for ifIndex 3.
func ciscoTable() map[string]gosnmp.SnmpPDU {
	t := map[string]gosnmp.SnmpPDU{
		oidSysDescr:               str("Cisco IOS Software, IOS-XE Software, Catalyst L3 Switch Software (CAT9K_LITE_16_12_04), Version 16.12.04, RELEASE SOFTWARE (fc3)"),
		oidSysObject:              oidv(".1.3.6.1.4.1.9.1.2356"),
		oidSysUptime:              ticks(123456),
		oidEngTime:                integer(3600),
		oidEngBoots:               integer(2),
		oidEntPhysicalName + ".1": str("cisco C9300L-24P-4X"),
	}
	ifaces := []struct {
		idx, typ, oper, hs, lc int
		descr, name, alias     string
	}{
		{1, 6, 1, 1000, 0, "GigabitEthernet1/0/1", "Gi1/0/1", "uplink to rs1"},
		{2, 6, 2, 1000, 915, "GigabitEthernet1/0/2", "Gi1/0/2", ""},
		{3, 161, 1, 20000, 4300, "Port-channel1", "Po1", "lag"},
	}
	for _, i := range ifaces {
		p := fmt.Sprintf(".%d", i.idx)
		t[oidIfType+p] = integer(i.typ)
		t[oidIfDescr+p] = str(i.descr)
		t[oidIfMtu+p] = integer(1500)
		t[oidIfPhysAddr+p] = gosnmp.SnmpPDU{Type: gosnmp.OctetString, Value: []byte{0x00, 0x1b, 0x21, 0x9a, 0x0c, 0x7f}}
		t[oidIfAdminStatus+p] = integer(1)
		t[oidIfOperStatus+p] = integer(i.oper)
		t[oidIfLastChange+p] = ticks(uint32(i.lc))
		t[oidIfName+p] = str(i.name)
		t[oidIfAlias+p] = str(i.alias)
		t[oidIfHighSpeed+p] = gosnmp.SnmpPDU{Type: gosnmp.Gauge32, Value: uint32(i.hs)}
	}
	// MAU rows: indexed by ifIndex.ifMauIndex
	t[oidMAUType+".1.1"] = oidv(".1.3.6.1.2.1.26.4.30")
	t[oidMAUType+".2.1"] = oidv(".0.0")
	t[oidMAUState+".1.1"] = integer(3)
	t[oidMAUAvailable+".1.1"] = integer(3)
	t[oidMAUJacktype+".1.1"] = integer(2)
	t[oidMAUAutoNeg+".1.1"] = integer(1)
	t[oidMAUAutoNegAdmin+".1.1"] = integer(2)
	t[oidMAUState+".3.1"] = integer(99) // unknown state → *** UNKNOWN ***
	// LAG
	t[oidLAGAggregate+".3"] = integer(1)
	t[oidLAGAggregate+".1"] = integer(2)
	t[oidLAGAttached+".3"] = integer(5)
	return t
}

func TestInterfacesWalk(t *testing.T) {
	a := startAgent(t, ciscoTable())
	c := a.Client()
	defer c.Close()
	ifaces, err := c.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) != 3 {
		t.Fatalf("expected 3 interfaces, got %d", len(ifaces))
	}
	i1 := ifaces[1]
	if i1.Descr != "GigabitEthernet1/0/1" || i1.Name != "Gi1/0/1" || i1.Alias != "uplink to rs1" || i1.Type != 6 || i1.HighSpeed != 1000 || i1.Mtu != 1500 || i1.OperStatus != 1 || !i1.HasLastChange || i1.LastChange != 0 {
		t.Errorf("ifIndex 1 mismatch: %+v", i1)
	}
	// OSS_SNMP stores MACs as upper-case hex without separators.
	if i1.PhysAddr != "001B219A0C7F" {
		t.Errorf("PhysAddr = %q, want 001B219A0C7F", i1.PhysAddr)
	}
	i2 := ifaces[2]
	if i2.Alias != "" || i2.OperStatus != 2 || i2.LastChange != 915 {
		t.Errorf("ifIndex 2 mismatch: %+v", i2)
	}
	if ifaces[3].HighSpeed != 20000 || ifaces[3].Type != 161 {
		t.Errorf("ifIndex 3 mismatch: %+v", ifaces[3])
	}
}

func TestMAU(t *testing.T) {
	a := startAgent(t, ciscoTable())
	c := a.Client()
	defer c.Close()
	m, err := c.MAU()
	if err != nil {
		t.Fatal(err)
	}
	// Rows are keyed by ifIndex (position 12), not by the trailing ifMauIndex.
	if m.Types[1] != "1000BaseTFD" {
		t.Errorf("Types[1] = %q", m.Types[1])
	}
	if m.Types[2] != "(empty)" {
		t.Errorf("Types[2] = %q, want (empty)", m.Types[2])
	}
	if _, ok := m.Types[3]; ok {
		t.Errorf("unexpected MAU type for ifIndex 3")
	}
	if m.States[1] != "operational" || m.MediaAvailable[1] != "available" || m.JackTypes[1] != "rj45" {
		t.Errorf("translations: %q %q %q", m.States[1], m.MediaAvailable[1], m.JackTypes[1])
	}
	if m.States[3] != "*** UNKNOWN ***" {
		t.Errorf("unknown state = %q", m.States[3])
	}
	if !m.AutoNegSupported[1] || m.AutoNegAdminState[1] {
		t.Errorf("truthiness: supported=%v adminState=%v", m.AutoNegSupported[1], m.AutoNegAdminState[1])
	}
	if _, ok := m.AutoNegSupported[3]; ok {
		t.Errorf("unexpected autoneg row for ifIndex 3")
	}
}

func TestLAGAndSystem(t *testing.T) {
	a := startAgent(t, ciscoTable())
	c := a.Client()
	defer c.Close()
	agg, attached, err := c.LAG()
	if err != nil {
		t.Fatal(err)
	}
	if !agg[3] || agg[1] || attached[3] != "5" {
		t.Errorf("LAG: agg=%v attached=%v", agg, attached)
	}
	up, hasUp, et, hasTime, boots, hasBoots := c.System()
	if !hasUp || up != 123456 || !hasTime || et != 3600 || !hasBoots || boots != 2 {
		t.Errorf("System: %d(%v) %d(%v) %d(%v)", up, hasUp, et, hasTime, boots, hasBoots)
	}
}

func TestPlatformFromAgent(t *testing.T) {
	a := startAgent(t, ciscoTable())
	c := a.Client()
	defer c.Close()
	p, err := c.Platform()
	if err != nil {
		t.Fatal(err)
	}
	if p.Vendor != "Cisco Systems" || p.OS != "IOS-XE" || p.OSVersion != "16.12.04" || p.Model != "Catalyst L3 Switch" {
		t.Errorf("platform = %+v", p)
	}
	if p.SerialNumber != "" {
		t.Errorf("IOS-XE has no serial source upstream, got %q", p.SerialNumber)
	}
}

func TestGetMissing(t *testing.T) {
	a := startAgent(t, map[string]gosnmp.SnmpPDU{oidSysDescr: str("x")})
	c := a.Client()
	defer c.Close()
	if _, err := c.Get(oidSysUptime); err != ErrNoSuch {
		t.Errorf("Get(missing) = %v, want ErrNoSuch", err)
	}
	if v, err := c.Get(oidSysDescr); err != nil || v != "x" {
		t.Errorf("Get(sysDescr) = %q, %v", v, err)
	}
}

func TestUnreachable(t *testing.T) {
	// Nothing listens on this port: the error must surface, not panic.
	conn, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	_, port, _ := net.SplitHostPort(conn.LocalAddr().String())
	conn.Close()
	p, _ := strconv.Atoi(port)
	c := New(Options{Hostname: "127.0.0.1", Port: uint16(p), Community: "public", Timeout: 200 * time.Millisecond, Retries: 0})
	defer c.Close()
	if _, err := c.Platform(); err == nil {
		t.Fatal("expected an error from an unreachable agent")
	}
	if _, err := c.Interfaces(); err == nil {
		t.Fatal("expected an error from an unreachable agent")
	}
}

func TestValueRendering(t *testing.T) {
	cases := []struct {
		pdu  gosnmp.SnmpPDU
		want string
	}{
		{str("hello"), "hello"},
		// NUL bytes are not printable: net-snmp would print a Hex-STRING too.
		{str("trailing\x00\x00"), "747261696C696E670000"},
		{gosnmp.SnmpPDU{Type: gosnmp.OctetString, Value: []byte{0xde, 0xad, 0xbe, 0xef}}, "DEADBEEF"},
		{gosnmp.SnmpPDU{Type: gosnmp.Counter64, Value: uint64(1 << 40)}, "1099511627776"},
		{ticks(42), "42"},
		{oidv("1.3.6.1.2.1.26.4.5"), ".1.3.6.1.2.1.26.4.5"},
	}
	for _, c := range cases {
		if got := value(c.pdu); got != c.want {
			t.Errorf("value(%v) = %q, want %q", c.pdu, got, c.want)
		}
	}
}

func TestWalkAtPosition(t *testing.T) {
	// Two-level index (ifIndex.ifMauIndex): position 12 is the ifIndex.
	a := startAgent(t, map[string]gosnmp.SnmpPDU{
		".1.3.6.1.2.1.26.2.1.1.3.7.1":  integer(1),
		".1.3.6.1.2.1.26.2.1.1.3.42.1": integer(2),
	})
	c := a.Client()
	defer c.Close()
	got, err := c.WalkAt(oidMAUType, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[7] != "1" || got[42] != "2" {
		t.Errorf("WalkAt = %v", got)
	}
}

// TestLiveAgent runs against a real agent when IXPM_SNMP_TEST is set to
// "host:port:community" (e.g. a local snmpd: IXPM_SNMP_TEST=127.0.0.1:161:public).
func TestLiveAgent(t *testing.T) {
	spec := os.Getenv("IXPM_SNMP_TEST")
	if spec == "" {
		t.Skip("IXPM_SNMP_TEST not set")
	}
	parts := strings.Split(spec, ":")
	if len(parts) != 3 {
		t.Fatalf("IXPM_SNMP_TEST must be host:port:community")
	}
	port, _ := strconv.Atoi(parts[1])
	c := New(Options{Hostname: parts[0], Port: uint16(port), Community: parts[2], Timeout: 2 * time.Second})
	defer c.Close()
	p, err := c.Platform()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("live platform: %+v", p)
	up, hasUp, _, _, _, _ := c.System()
	if !hasUp {
		t.Fatal("agent did not answer sysUpTime")
	}
	t.Logf("sysUpTime = %d", up)
	if _, err := c.Interfaces(); err != nil {
		t.Logf("interfaces: %v (agent may not serve IF-MIB)", err)
	}
}
