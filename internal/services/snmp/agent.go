package snmp

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
)

// ---------------------------------------------------------------------------
// Simulator is a minimal SNMPv2c agent: it serves a sorted OID table over
// UDP and answers GET / GETNEXT / GETBULK like a real agent would, so the
// client (and switch:snmp-poll) can be exercised end-to-end without a
// switch. It is used by the package tests and by tools/snmpsim.
// ---------------------------------------------------------------------------

type Simulator struct {
	t         testing.TB // optional, for logging bad requests
	conn      *net.UDPConn
	community string
	table     map[string]gosnmp.SnmpPDU
	keys      []string
	closed    chan struct{}
}

// NewSimulator builds a simulator for the given OID → value table and
// starts serving on addr (e.g. "127.0.0.1:0"). Close() stops it.
func NewSimulator(addr, community string, table map[string]gosnmp.SnmpPDU) (*Simulator, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", ua)
	if err != nil {
		return nil, err
	}
	a := &Simulator{conn: conn, community: community, table: table, closed: make(chan struct{})}
	for k := range table {
		a.keys = append(a.keys, norm(k))
	}
	sort.Slice(a.keys, func(i, j int) bool { return oidLess(a.keys[i], a.keys[j]) })
	go a.serve()
	return a, nil
}

// Addr returns the address the simulator listens on.
func (a *Simulator) Addr() string { return a.conn.LocalAddr().String() }

// Port returns the UDP port.
func (a *Simulator) Port() uint16 { return uint16(a.conn.LocalAddr().(*net.UDPAddr).Port) }

// Client returns a v2c client for this simulator.
func (a *Simulator) Client() *Client {
	return New(Options{Hostname: "127.0.0.1", Port: a.Port(), Community: a.community, Timeout: 2 * time.Second})
}

// Close stops the simulator.
func (a *Simulator) Close() {
	close(a.closed)
	_ = a.conn.Close()
}

func norm(oid string) string {
	if !strings.HasPrefix(oid, ".") {
		return "." + oid
	}
	return oid
}

func oidLess(x, y string) bool {
	xs := strings.Split(strings.TrimPrefix(x, "."), ".")
	ys := strings.Split(strings.TrimPrefix(y, "."), ".")
	for i := 0; i < len(xs) && i < len(ys); i++ {
		a, _ := strconv.Atoi(xs[i])
		b, _ := strconv.Atoi(ys[i])
		if a != b {
			return a < b
		}
	}
	return len(xs) < len(ys)
}

func (a *Simulator) serve() {
	buf := make([]byte, 65535)
	for {
		n, addr, err := a.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-a.closed:
				return
			default:
			}
			continue
		}
		resp, err := a.handle(buf[:n])
		if err != nil {
			if a.t != nil {
				a.t.Logf("simulator: %v", err)
			}
			continue
		}
		_, _ = a.conn.WriteToUDP(resp, addr)
	}
}

// Handle answers one raw SNMP message (exported for the fuzz-free tests).
func (a *Simulator) handle(req []byte) ([]byte, error) {
	p, err := (&gosnmp.GoSNMP{}).UnmarshalTrap(req, false)
	if err != nil {
		return nil, fmt.Errorf("unmarshal request: %w", err)
	}
	if p.Community != a.community {
		return nil, fmt.Errorf("bad community %q", p.Community)
	}
	out := gosnmp.SnmpPacket{Version: gosnmp.Version2c, Community: p.Community, RequestID: p.RequestID, PDUType: gosnmp.GetResponse, Error: gosnmp.NoError}
	switch p.PDUType {
	case gosnmp.GetRequest:
		for _, v := range p.Variables {
			out.Variables = append(out.Variables, a.get(v.Name))
		}
	case gosnmp.GetNextRequest:
		for _, v := range p.Variables {
			out.Variables = append(out.Variables, a.next(v.Name))
		}
	case gosnmp.GetBulkRequest:
		nr, reps := int(p.NonRepeaters), int(p.MaxRepetitions)
		for i := 0; i < nr && i < len(p.Variables); i++ {
			out.Variables = append(out.Variables, a.next(p.Variables[i].Name))
		}
		cur := make([]string, 0, len(p.Variables))
		for i := nr; i < len(p.Variables); i++ {
			cur = append(cur, p.Variables[i].Name)
		}
		for r := 0; r < reps; r++ {
			for i := range cur {
				pdu := a.next(cur[i])
				out.Variables = append(out.Variables, pdu)
				cur[i] = pdu.Name
			}
		}
	default:
		return nil, fmt.Errorf("unsupported pdu type 0x%x", p.PDUType)
	}
	b, err := out.MarshalMsg()
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (a *Simulator) get(oid string) gosnmp.SnmpPDU {
	oid = norm(oid)
	if v, ok := a.table[oid]; ok {
		v.Name = oid
		return v
	}
	return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.NoSuchObject}
}

// next returns the lexicographic successor (strictly greater than oid).
func (a *Simulator) next(oid string) gosnmp.SnmpPDU {
	oid = norm(oid)
	i := sort.Search(len(a.keys), func(i int) bool { return oidLess(oid, a.keys[i]) })
	if i >= len(a.keys) {
		return gosnmp.SnmpPDU{Name: oid, Type: gosnmp.EndOfMibView}
	}
	v := a.table[a.keys[i]]
	v.Name = a.keys[i]
	return v
}

// str builds an OctetString varbind.
func str(s string) gosnmp.SnmpPDU { return gosnmp.SnmpPDU{Type: gosnmp.OctetString, Value: []byte(s)} }
func integer(n int) gosnmp.SnmpPDU {
	return gosnmp.SnmpPDU{Type: gosnmp.Integer, Value: n}
}
func counter(n uint32) gosnmp.SnmpPDU { return gosnmp.SnmpPDU{Type: gosnmp.Counter32, Value: n} }
func ticks(n uint32) gosnmp.SnmpPDU   { return gosnmp.SnmpPDU{Type: gosnmp.TimeTicks, Value: n} }
func oidv(s string) gosnmp.SnmpPDU    { return gosnmp.SnmpPDU{Type: gosnmp.ObjectIdentifier, Value: s} }

// Varbind constructors for simulator tables.

// DemoTable builds an IF-MIB / MAU / LAG / system table for a fictitious
// switch of the given platform ("cisco-xe", "cisco-ios", "cisco-nxos",
// "junos", "arista", "extreme", "linux") with n ports. Port 1 and 2 carry
// MAU rows, port 3 is a two-member LAG (IEEE8023ADLAG, ifType 161). It is
// used by the package tests and by tools/snmpsim.
func DemoTable(platform string, n int) map[string]gosnmp.SnmpPDU {
	descr := map[string]string{
		"cisco-xe":   "Cisco IOS Software, IOS-XE Software, Catalyst L3 Switch Software (CAT9K_LITE_16_12_04), Version 16.12.04, RELEASE SOFTWARE (fc3)",
		"cisco-ios":  "Cisco IOS Software, C2960S Software (C2960S-UNIVERSALK9-M), Version 15.2(2)E9, RELEASE SOFTWARE (fc3)",
		"cisco-nxos": "Cisco NX-OS(tm) n9k, Software (9.3(1)), Version 9.3(1), RELEASE SOFTWARE Copyright (c) 2002-2019 by Cisco Systems, Inc. Compiled 3/6/2019 13:00:00",
		"junos":      "Juniper Networks, Inc. qfx5100-48s-6q Ethernet Switch, kernel JUNOS 20.4R3-S2.1, Build date: 2021-06-24 10:12:55 UTC Copyright (c) 1996-2021 by Juniper Networks, Inc.",
		"arista":     "Arista Networks EOS version 4.25.4M running on an Arista Networks DCS-7050QX-32S-F",
		"extreme":    "ExtremeXOS (X460G2-24t-10G4, 76xx-7612x) version 31.7.2.4 31.7.2.4 by release-manager on 2021-06-24 10:12:55 +0000",
		"linux":      "Linux cumulus 4.1.0.cl-1-amd64 #1 SMP Debian 4.1.0.cl-1-amd64 2019-06-24 x86_64",
	}[platform]
	t := map[string]gosnmp.SnmpPDU{
		oidSysDescr:  str(descr),
		oidSysObject: oidv(".1.3.6.1.4.1.9.1.2356"),
		oidSysUptime: ticks(123456),
		oidEngTime:   integer(3600),
		oidEngBoots:  integer(2),
	}
	if platform == "cisco-ios" || platform == "cisco-nxos" {
		t[oidEntPhysicalName+".1"] = str("cisco WS-C2960S-24TS-L")
		t[oidEntPhysicalSerial+".1"] = str("FOC1234ABCD")
	}
	for i := 1; i <= n; i++ {
		p := fmt.Sprintf(".%d", i)
		typ, name, lag := 6, fmt.Sprintf("Gi1/0/%d", i), false
		if platform == "junos" || platform == "arista" || platform == "extreme" || platform == "linux" {
			name = fmt.Sprintf("xe-0/0/%d", i)
			if platform == "arista" {
				name = fmt.Sprintf("Ethernet%d", i)
			} else if platform == "extreme" {
				name = fmt.Sprintf("%d", i)
			} else if platform == "linux" {
				name = fmt.Sprintf("swp%d", i)
			}
		}
		if i == 3 {
			typ, name, lag = 161, "Port-channel1", true
			if platform == "junos" {
				name = "ae0.0"
			} else if platform == "arista" || platform == "linux" {
				name = "Po1"
				if platform == "linux" {
					name = "bond0"
				}
			}
		}
		t[oidIfType+p] = integer(typ)
		t[oidIfDescr+p] = str(name)
		t[oidIfMtu+p] = integer(1500)
		t[oidIfPhysAddr+p] = gosnmp.SnmpPDU{Type: gosnmp.OctetString, Value: []byte{0x00, 0x1b, 0x21, 0x9a, byte(i >> 8), byte(i)}}
		t[oidIfAdminStatus+p] = integer(1)
		t[oidIfOperStatus+p] = integer(i%2 + 1)
		t[oidIfLastChange+p] = ticks(uint32(i * 915))
		t[oidIfName+p] = str(name)
		t[oidIfAlias+p] = str(fmt.Sprintf("peer %d", i))
		t[oidIfHighSpeed+p] = gosnmp.SnmpPDU{Type: gosnmp.Gauge32, Value: uint32(1000 + i)}
		if i <= 2 {
			t[oidMAUType+p+".1"] = oidv(".1.3.6.1.2.1.26.4.30")
			t[oidMAUState+p+".1"] = integer(3)
			t[oidMAUAvailable+p+".1"] = integer(3)
			t[oidMAUJacktype+p+".1"] = integer(2)
			t[oidMAUAutoNeg+p+".1"] = integer(1)
			t[oidMAUAutoNegAdmin+p+".1"] = integer(2)
		}
		if lag {
			t[oidLAGAggregate+p] = integer(1)
			t[oidLAGAttached+p] = integer(3)
		}
	}
	return t
}
