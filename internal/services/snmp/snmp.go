// Package snmp implements the subset of OSS_SNMP that IXP Manager's switch
// poller uses (OSS_SNMP\MIBS\Iface, MAU, LAG, System, SNMP\Engine): IF-MIB
// interface tables, IEEE 802.3 MAU, LAG membership, system uptime / engine
// time, and platform (vendor/model/OS) detection.
//
// Values are rendered exactly like OSS_SNMP's parseSnmpValue() so the
// database ends up with the same strings the PHP application stores.
package snmp

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// ErrUnsupported is returned when the agent does not expose a MIB or object.
var ErrUnsupported = errors.New("snmp: MIB not supported by device")

// ErrNoSuch is returned for a scalar that the agent does not serve.
var ErrNoSuch = errors.New("snmp: no such object")

// Client talks to one SNMP agent (v2c).
type Client struct {
	g          *gosnmp.GoSNMP
	connectErr error
}

// Options configures a client.
type Options struct {
	Hostname  string
	Port      uint16 // default 161
	Community string
	Timeout   time.Duration
	Retries   int
	// MaxOids bounds the number of OIDs per Get/Bulk request (default 60).
	MaxOids int
}

// New builds a v2c client.
func New(o Options) *Client {
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Second
	}
	if o.Port == 0 {
		o.Port = 161
	}
	if o.MaxOids <= 0 {
		o.MaxOids = 60
	}
	x := &gosnmp.GoSNMP{
		Target: o.Hostname, Port: o.Port, Community: o.Community, Version: gosnmp.Version2c,
		Timeout: o.Timeout, Retries: o.Retries, MaxOids: o.MaxOids,
	}
	if err := x.Connect(); err != nil {
		return &Client{g: x, connectErr: err}
	}
	return &Client{g: x}
}

// Close releases the underlying socket.
func (c *Client) Close() {
	if c.g != nil && c.g.Conn != nil {
		_ = c.g.Conn.Close()
	}
}

// Walk returns a map of instance index → value for a first-degree indexed
// table column (OSS_SNMP walk1d(): the key is the last OID component).
func (c *Client) Walk(oid string) (map[int]string, error) {
	return c.walkKeyed(oid, func(comps []string) (int, bool) {
		if len(comps) == 0 {
			return 0, false
		}
		return toInt(comps[len(comps)-1])
	})
}

// WalkAt returns a map keyed by the OID component at the given 1-based
// position from the root (OSS_SNMP subOidWalk(): e.g. position 12 is the
// ifIndex in the MAU tables, whose rows are indexed by ifIndex.ifMauIndex).
func (c *Client) WalkAt(oid string, position int) (map[int]string, error) {
	return c.walkKeyed(oid, func(comps []string) (int, bool) {
		if position < 1 || position > len(comps) {
			return 0, false
		}
		return toInt(comps[position-1])
	})
}

func (c *Client) walkKeyed(oid string, key func([]string) (int, bool)) (map[int]string, error) {
	if c.connectErr != nil {
		return nil, c.connectErr
	}
	out := map[int]string{}
	err := c.g.BulkWalk(oid, func(v gosnmp.SnmpPDU) error {
		idx, ok := key(strings.Split(strings.TrimPrefix(v.Name, "."), "."))
		if !ok {
			return nil
		}
		out[idx] = value(v)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snmp walk %s: %w", oid, err)
	}
	return out, nil
}

// Get returns the value of a scalar OID; ErrNoSuch when the agent has no
// such object (OSS_SNMP throws in that case).
func (c *Client) Get(oid string) (string, error) {
	if c.connectErr != nil {
		return "", c.connectErr
	}
	res, err := c.g.Get([]string{oid})
	if err != nil {
		return "", err
	}
	if len(res.Variables) == 0 || res.Variables[0].Type == gosnmp.NoSuchInstance || res.Variables[0].Type == gosnmp.NoSuchObject || res.Variables[0].Type == gosnmp.EndOfMibView {
		return "", ErrNoSuch
	}
	return value(res.Variables[0]), nil
}

func toInt(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

// value renders a varbind like OSS_SNMP::parseSnmpValue():
//   - printable octet strings → the text; anything else → uppercase hex
//     without separators (PHP sees "Hex-STRING: AA BB" and strips spaces)
//   - INTEGER / Counter32 / Counter64 / Gauge32 / Timeticks → the integer
//   - OID → the dotted OID with a leading dot; IpAddress → dotted quad
func value(v gosnmp.SnmpPDU) string {
	switch v.Type {
	case gosnmp.OctetString:
		b, _ := v.Value.([]byte)
		printable := true
		for _, x := range b {
			if (x < 0x20 || x > 0x7e) && x != 0x09 && x != 0x0a && x != 0x0d {
				printable = false
				break
			}
		}
		if printable {
			return strings.TrimRight(string(b), "\x00")
		}
		var sb strings.Builder
		for _, x := range b {
			fmt.Fprintf(&sb, "%02X", x)
		}
		return sb.String()
	case gosnmp.Counter32, gosnmp.Counter64, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Uinteger32, gosnmp.Integer:
		return fmt.Sprint(v.Value)
	case gosnmp.ObjectIdentifier:
		s := fmt.Sprint(v.Value)
		if !strings.HasPrefix(s, ".") {
			s = "." + s
		}
		return s
	case gosnmp.IPAddress:
		return fmt.Sprint(v.Value)
	}
	return fmt.Sprint(v.Value)
}

// ---------------------------------------------------------------------------
// MIBs
// ---------------------------------------------------------------------------

// IF-MIB columns (OSS_SNMP\MIBS\Iface).
const (
	oidIfDescr       = ".1.3.6.1.2.1.2.2.1.2"
	oidIfType        = ".1.3.6.1.2.1.2.2.1.3"
	oidIfMtu         = ".1.3.6.1.2.1.2.2.1.4"
	oidIfPhysAddr    = ".1.3.6.1.2.1.2.2.1.6"
	oidIfAdminStatus = ".1.3.6.1.2.1.2.2.1.7"
	oidIfOperStatus  = ".1.3.6.1.2.1.2.2.1.8"
	oidIfLastChange  = ".1.3.6.1.2.1.2.2.1.9"
	oidIfName        = ".1.3.6.1.2.1.31.1.1.1.1"
	oidIfAlias       = ".1.3.6.1.2.1.31.1.1.1.18"
	oidIfHighSpeed   = ".1.3.6.1.2.1.31.1.1.1.15"

	// IEEE 802.3 MAU (OSS_SNMP\MIBS\MAU) — all keyed by ifIndex (subOidWalk
	// position 12; rows are ifIndex.ifMauIndex).
	oidMAUType         = ".1.3.6.1.2.1.26.2.1.1.3"  // ifMauType
	oidMAUState        = ".1.3.6.1.2.1.26.2.1.1.4"  // ifMauStatus
	oidMAUAvailable    = ".1.3.6.1.2.1.26.2.1.1.5"  // ifMauMediaAvailable
	oidMAUAutoNeg      = ".1.3.6.1.2.1.26.2.1.1.12" // ifMauAutoNegSupported
	oidMAUJacktype     = ".1.3.6.1.2.1.26.2.2.1.2"  // ifMauJackType
	oidMAUAutoNegAdmin = ".1.3.6.1.2.1.26.5.1.1.1"  // ifMauAutoNegAdminState

	// IEEE 802.3ad LAG (OSS_SNMP\MIBS\LAG), keyed by ifIndex.
	oidLAGAttached  = ".1.2.840.10006.300.43.1.2.1.1.13" // dot3adAggPortAttachedAggID
	oidLAGAggregate = ".1.2.840.10006.300.43.1.2.1.1.24" // dot3adAggPortAggregateOrIndividual

	// System / engine.
	oidSysDescr  = ".1.3.6.1.2.1.1.1.0"
	oidSysObject = ".1.3.6.1.2.1.1.2.0"
	oidSysUptime = ".1.3.6.1.2.1.1.3.0"
	oidEngTime   = ".1.3.6.1.6.3.10.2.1.3.0"
	oidEngBoots  = ".1.3.6.1.6.3.10.2.1.2.0"

	// ENTITY-MIB (OSS_SNMP\MIBS\Entity).
	oidEntPhysicalDescr  = ".1.3.6.1.2.1.47.1.1.1.1.2"
	oidEntPhysicalName   = ".1.3.6.1.2.1.47.1.1.1.1.7"
	oidEntPhysicalSerial = ".1.3.6.1.2.1.47.1.1.1.1.11"
	oidEntPhysicalModel  = ".1.3.6.1.2.1.47.1.1.1.1.13"
)

// Interface is one IF-MIB row.
type Interface struct {
	Index       int
	Type        int
	Descr       string
	Name        string
	Alias       string
	HighSpeed   int64 // Mbps
	Mtu         int64
	PhysAddr    string
	AdminStatus int64
	OperStatus  int64
	LastChange  int64
	// HasLastChange reports whether ifLastChange had a row for this interface.
	HasLastChange bool
}

// Interfaces walks the interface table (OSS_SNMP useIface()).
func (c *Client) Interfaces() (map[int]*Interface, error) {
	types, err := c.Walk(oidIfType)
	if err != nil {
		return nil, err
	}
	descr, _ := c.Walk(oidIfDescr)
	names, _ := c.Walk(oidIfName)
	aliases, _ := c.Walk(oidIfAlias)
	hs, _ := c.Walk(oidIfHighSpeed)
	mtus, _ := c.Walk(oidIfMtu)
	phys, _ := c.Walk(oidIfPhysAddr)
	admin, _ := c.Walk(oidIfAdminStatus)
	oper, _ := c.Walk(oidIfOperStatus)
	last, _ := c.Walk(oidIfLastChange)
	out := make(map[int]*Interface, len(types))
	for idx := range types {
		lc, hasLC := last[idx]
		out[idx] = &Interface{Index: idx, Type: atoi(types[idx]), Descr: descr[idx], Name: names[idx], Alias: aliases[idx],
			HighSpeed: atoi64(hs[idx]), Mtu: atoi64(mtus[idx]), PhysAddr: phys[idx], AdminStatus: atoi64(admin[idx]), OperStatus: atoi64(oper[idx]),
			LastChange: atoi64(lc), HasLastChange: hasLC}
	}
	return out, nil
}

// MAU holds the translated MAU MIB rows keyed by ifIndex (as stored by
// SwitchPort::snmpUpdate()). A missing row means "no entry" (NULL).
type MAU struct {
	Types             map[int]string
	States            map[int]string
	MediaAvailable    map[int]string
	JackTypes         map[int]string
	AutoNegSupported  map[int]bool
	AutoNegAdminState map[int]bool
}

// MAU walks the MAU tables; ErrUnsupported if the device lacks the MIB.
func (c *Client) MAU() (*MAU, error) {
	rawTypes, err := c.WalkAt(oidMAUType, 12)
	if err != nil {
		return nil, err
	}
	if len(rawTypes) == 0 {
		return nil, ErrUnsupported
	}
	m := &MAU{Types: map[int]string{}}
	for idx, v := range rawTypes {
		m.Types[idx] = mauTypeName(v)
	}
	states, _ := c.WalkAt(oidMAUState, 12)
	m.States = translateAll(states, mauStates)
	avail, _ := c.WalkAt(oidMAUAvailable, 12)
	m.MediaAvailable = translateAll(avail, mauAvailability)
	jacks, _ := c.WalkAt(oidMAUJacktype, 12)
	m.JackTypes = translateAll(jacks, mauJackTypes)
	ans, _ := c.WalkAt(oidMAUAutoNeg, 12)
	m.AutoNegSupported = truthiness(ans)
	ana, _ := c.WalkAt(oidMAUAutoNegAdmin, 12)
	m.AutoNegAdminState = truthiness(ana)
	return m, nil
}

// translateAll maps raw values through an OSS_SNMP translation table;
// unknown values become "*** UNKNOWN ***" as OSS_SNMP::translate() does.
func translateAll(in map[int]string, table map[string]string) map[int]string {
	out := make(map[int]string, len(in))
	for k, v := range in {
		if t, ok := table[v]; ok {
			out[k] = t
		} else {
			out[k] = "*** UNKNOWN ***"
		}
	}
	return out
}

// truthiness mirrors OSS_SNMP ppTruthValue(): 1 is true, anything else false.
func truthiness(in map[int]string) map[int]bool {
	out := make(map[int]bool, len(in))
	for k, v := range in {
		out[k] = v == "1"
	}
	return out
}

// mauTypeName mirrors SwitchPort::snmpUpdate(): known OIDs → the MAU type
// name, ".0.0" (or empty) → "(empty)", else "(unknown type - oid: X)".
func mauTypeName(v string) string {
	if t, ok := mauTypes[v]; ok {
		return t
	}
	if v == "" || v == ".0.0" {
		return "(empty)"
	}
	return "(unknown type - oid: " + v + ")"
}

// LAG returns isAggregatePorts and portAttachedIds maps (keyed by ifIndex).
func (c *Client) LAG() (agg map[int]bool, attached map[int]string, err error) {
	agg = map[int]bool{}
	if raw, werr := c.Walk(oidLAGAggregate); werr == nil {
		agg = truthiness(raw)
	}
	attached, err = c.Walk(oidLAGAttached)
	if err != nil {
		attached = map[int]string{}
	}
	return agg, attached, nil
}

// System returns uptime (TimeTicks, 1/100 s) and SNMP engine time/boots.
// Values the agent does not serve are reported as false.
func (c *Client) System() (uptime int64, hasUptime bool, engTime int64, hasEngTime bool, engBoots int64, hasEngBoots bool) {
	if v, err := c.Get(oidSysUptime); err == nil {
		uptime, hasUptime = atoi64(v), true
	}
	if v, err := c.Get(oidEngTime); err == nil {
		engTime, hasEngTime = atoi64(v), true
	}
	if v, err := c.Get(oidEngBoots); err == nil {
		engBoots, hasEngBoots = atoi64(v), true
	}
	return
}

// sysDescrAndObjectID returns sysDescr.0 and sysObjectID.0 ("" when absent).
func (c *Client) sysDescrAndObjectID() (descr, objectID string) {
	descr, _ = c.Get(oidSysDescr)
	objectID, _ = c.Get(oidSysObject)
	return descr, objectID
}

// entityNames walks entPhysicalName keyed by physical entity index.
func (c *Client) entityNames() (map[int]string, error) { return c.Walk(oidEntPhysicalName) }

func atoi(s string) int     { n, _ := strconv.Atoi(s); return n }
func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
