// Package diagnostics ports IXP\Services\Diagnostics and its suites.
package diagnostics

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/lookingglass"
	"ixpm/internal/services/snmp"
	"ixpm/internal/store"
	"ixpm/internal/support"
)

// Result types (DiagnosticResult::TYPE_*).
const (
	TypeFatal   = 1000
	TypeError   = 900
	TypeWarn    = 800
	TypeGood    = 600
	TypeInfo    = 500
	TypeUnknown = 400
	TypeDebug   = 200
	TypeTrace   = 100
)

// Result is one diagnostic result.
type Result struct {
	Name          string `json:"name"`
	Result        int    `json:"result"`
	Narrative     string `json:"narrative"`
	Auth          int    `json:"auth"`
	NarrativeHTML string `json:"narrative_html,omitempty"`
	InfoBadge     string `json:"info_badge,omitempty"`
}

const (
	badgeStale = `<span class="tw:inline-flex tw:items-center tw:rounded-full tw:bg-red-50   tw:px-1.5 tw:py-0.5 tw:text-xs tw:font-medium tw:text-red-700   tw:ring-1 tw:ring-inset tw:ring-red-600/10"  >Stale</span>`
	badgeLive  = `<span class="tw:inline-flex tw:items-center tw:rounded-full tw:bg-green-50 tw:px-1.5 tw:py-0.5 tw:text-xs tw:font-medium tw:text-green-700 tw:ring-1 tw:ring-inset tw:ring-green-600/20">Live</span>`
)

func r(name string, result int, narrative string) Result {
	return Result{Name: name, Result: result, Narrative: narrative, Auth: models.AuthSuperuser}
}

// Suite is a set of results.
type Suite struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Link        string   `json:"link"`
	Results     []Result `json:"results"`
}

func newSuite(name, description, typ, link string, results ...Result) Suite {
	if results == nil {
		results = []Result{}
	}
	return Suite{Name: name, Description: description, Type: typ, Link: link, Results: results}
}

// LGClient is the looking glass interface the BGP suite needs.
type LGClient interface {
	CallJSON(ctx context.Context, cmd string, out any) error
}

// LGRouter is a looking-glass capable router.
type LGRouter struct {
	Handle    string
	Collector bool
	Client    LGClient
}

// Service runs the suites.
type Service struct {
	St *store.Store
	// Arping/Ping command templates (config ixp.exec.*).
	Arping4 string
	Ping4   string
	Ping6   string
}

// New builds the service with the upstream default exec templates.
func New(st *store.Store) *Service {
	return &Service{St: st, Arping4: "arping -c 5 -I %s %s", Ping4: "ping -4 -i 0.01 -w 2 -c 5 %s", Ping6: "ping -6 -i 0.01 -w 2 -c 5 %s"}
}

// diffForHumans approximates Carbon::diffForHumans for ages in seconds.
// diffForHumans renders an elapsed duration like Carbon's diffForHumans().
func diffForHumans(d time.Duration) string {
	return support.DiffForHumans(time.Now().Add(-d))
}

func ago(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return diffForHumans(time.Since(*t))
}

// ---------------------------------------------------------------------------
// Customer
// ---------------------------------------------------------------------------

// Customer runs CustomerDiagnosticSuite.
func (s *Service) Customer(ctx context.Context, c *models.Customer) Suite {
	results := []Result{
		customerType(c), customerStatus(c), customerHasLeft(c),
	}
	rs, _ := s.St.Customers.RouteServerClient(ctx, c.ID, 0)
	if rs {
		results = append(results, r("Route Server Client: Yes", TypeDebug, "The member is a route server client"))
	} else {
		results = append(results, r("Route Server Client: No", TypeDebug, "The member is not a route server client"))
	}
	return newSuite("Member Overview", "Diagnostics for the overall member's set-up.", "CUSTOMER", "/admin/customers/"+fmt.Sprint(c.ID), results...)
}

func customerType(c *models.Customer) Result {
	n := "Member Type: " + c.TypeText()
	switch int(c.Type.Or(0)) {
	case models.CustTypeFull:
		return r(n, TypeDebug, "The member is a standard full member")
	case models.CustTypeProBono:
		return r(n, TypeInfo, "The member is a pro bono member")
	case models.CustTypeInternal:
		return r(n, TypeWarn, "The member is an internal member used for IXP infrastructure. Do not assume normal member interfaces and behaviors.")
	case models.CustTypeAssociate:
		return r(n, TypeWarn, "The member is an associate member and should not have any connections or other services.")
	}
	return r("Member Type: UNKNOWN", TypeFatal, fmt.Sprintf("The member type %s is an unknown type to the diagnostic logic.", c.TypeText()))
}

func customerStatus(c *models.Customer) Result {
	n := "Member Status: " + c.StatusText()
	switch int(c.Status.Or(0)) {
	case models.CustStatusNotConnected, models.CustStatusSuspended:
		return r(n, TypeWarn, "The member's status is "+c.StatusText())
	case models.CustStatusNormal:
		return r(n, TypeDebug, "The member's status is "+c.StatusText())
	}
	return r("Member Status: UNKNOWN", TypeFatal, fmt.Sprintf("The member's status %s is an unknown status to the diagnostic logic.", c.StatusText()))
}

func customerHasLeft(c *models.Customer) Result {
	if c.HasLeft() {
		left := c.DateLeave.Time
		return r("This member left the IXP "+diffForHumans(time.Since(left)), TypeError, "The member left the IXP on "+left.Format("2006-01-02"))
	}
	return r("This member has not left the IXP", TypeTrace, "The member has not left the IXP")
}

// ---------------------------------------------------------------------------
// IRRDB
// ---------------------------------------------------------------------------

// Irrdb runs IrrdbDiagnosticSuite.
func (s *Service) Irrdb(ctx context.Context, c *models.Customer) Suite {
	results := []Result{s.customerIrrdbFiltered(ctx, c)}
	rs, _ := s.St.Customers.RouteServerClient(ctx, c.ID, 0)
	filtered, _ := s.St.Customers.IRRDBFiltered(ctx, c.ID)
	if rs && filtered {
		for _, p := range []int{4, 6} {
			results = append(results, s.irrdbAsnsPresent(ctx, c, p), s.irrdbPrefixesPresent(ctx, c, p))
		}
	}
	return newSuite("IRRDB Filtering", "Diagnostics related to IRRDB filtering.", "CUSTOMER", fmt.Sprintf("/admin/irrdb/%d/prefix/4", c.ID), results...)
}

func protoName(p int) string { return fmt.Sprintf("IPv%d", p) }

func (s *Service) customerIrrdbFiltered(ctx context.Context, c *models.Customer) Result {
	rs, _ := s.St.Customers.RouteServerClient(ctx, c.ID, 0)
	if !rs {
		return r("IRRDB Filtering: not a route server client so no IRRDB filtering", TypeDebug, "The member is not a route server client so IRRDB filtering not considered")
	}
	full, _ := s.St.Customers.FullyIRRDBFiltered(ctx, c.ID)
	if full {
		ms, _ := s.St.Customers.IRRDBMoreSpecificsAllowed(ctx, c.ID)
		if ms {
			return r("IRRDB Filtering: yes but more specifics allowed", TypeInfo, "The member is IRRDB filtered but note that more specific prefixes are allowed on at least one VLAN interface")
		}
		return r("IRRDB Filtering: yes", TypeDebug, "The member is IRRDB filtered")
	}
	return r("IRRDB Filtering: no, route server sessions not secured with IRRDB", TypeError, "The member is a route server client but is not IRRDB filtered on at least one VLAN interface")
}

func (s *Service) irrdbEntry(ctx context.Context, c *models.Customer, proto int, kind, col string) Result {
	enabled, _ := s.St.Customers.IsIPvXEnabled(ctx, c.ID, proto)
	if !enabled {
		if kind == "asn" {
			return r("No IRRDB ASNs as "+protoName(proto)+" not enabled for this member", TypeTrace, protoName(proto)+" not enabled for this member")
		}
		return r("No "+protoName(proto)+" IRRDB prefixes, "+protoName(proto)+" not enabled for this member", TypeTrace, protoName(proto)+" not enabled for this member")
	}
	log, err := s.St.Irrdb.UpdateLogFor(ctx, c.ID)
	var last *time.Time
	if err == nil {
		switch col {
		case "asn_v4":
			if log.AsnV4.Valid {
				last = &log.AsnV4.Time
			}
		case "asn_v6":
			if log.AsnV6.Valid {
				last = &log.AsnV6.Time
			}
		case "prefix_v4":
			if log.PrefixV4.Valid {
				last = &log.PrefixV4.Time
			}
		case "prefix_v6":
			if log.PrefixV6.Valid {
				last = &log.PrefixV6.Time
			}
		}
	}
	label := "IRRDB " + map[string]string{"asn": "ASNs", "prefix": "prefixes"}[kind]
	if last == nil {
		return r(fmt.Sprintf("%s have never been updated for %s", label, protoName(proto)), TypeError, fmt.Sprintf("%s have never been updated for %s", label, protoName(proto)))
	}
	var count int
	if kind == "asn" {
		_ = s.St.DB().GetContext(ctx, &count, "SELECT COUNT(*) FROM irrdb_asn WHERE customer_id = ? AND protocol = ?", c.ID, proto)
	} else {
		_ = s.St.DB().GetContext(ctx, &count, "SELECT COUNT(*) FROM irrdb_prefix WHERE customer_id = ? AND protocol = ?", c.ID, proto)
	}
	if count == 0 {
		if kind == "asn" {
			return r(fmt.Sprintf("Zero IRRDB ASNs for %s(last update was %s)", protoName(proto), ago(last)), TypeError, fmt.Sprintf("There are zero IRRDB ASNs for %s (last update was %s)", protoName(proto), ago(last)))
		}
		return r(fmt.Sprintf("There are zero IRRDB prefixes for %s (last update was %s)", protoName(proto), ago(last)), TypeError, fmt.Sprintf("There are zero IRRDB prefixes for %s (last update was %s)", protoName(proto), ago(last)))
	}
	if time.Since(*last) > 24*time.Hour {
		return r(fmt.Sprintf("%s (x%d) for %s have not been updated since %s", label, count, protoName(proto), ago(last)), TypeWarn, fmt.Sprintf("%s (x%d) for %s have not been updated since %s", label, count, protoName(proto), ago(last)))
	}
	return r(fmt.Sprintf("%s (x%d) for %s last updated %s", label, count, protoName(proto), ago(last)), TypeGood, fmt.Sprintf("%s (x%d) for %s last updated %s", label, count, protoName(proto), ago(last)))
}

func (s *Service) irrdbAsnsPresent(ctx context.Context, c *models.Customer, proto int) Result {
	col := "asn_v4"
	if proto == 6 {
		col = "asn_v6"
	}
	return s.irrdbEntry(ctx, c, proto, "asn", col)
}

func (s *Service) irrdbPrefixesPresent(ctx context.Context, c *models.Customer, proto int) Result {
	col := "prefix_v4"
	if proto == 6 {
		col = "prefix_v6"
	}
	return s.irrdbEntry(ctx, c, proto, "prefix", col)
}

// ---------------------------------------------------------------------------
// Interfaces
// ---------------------------------------------------------------------------

// VirtualInterface runs VirtualInterfaceDiagnosticSuite.
func (s *Service) VirtualInterface(vi *store.VirtualInterfaceFull) Suite {
	name := ""
	if len(vi.PhysicalInterfaces) > 0 && vi.PhysicalInterfaces[0].Switcher != nil {
		infra := ""
		if infraObj, _ := s.St.Infra.InfraByID(context.Background(), vi.PhysicalInterfaces[0].Switcher.Infrastructure.Int64); infraObj != nil {
			infra = infraObj.Name.String
		}
		name = fmt.Sprintf("Connection to %s via %s   /    ", infra, vi.PhysicalInterfaces[0].Switcher.Name.String)
	}
	results := []Result{s.portType(vi), s.sameSwitch(vi), s.lag(vi), s.lagSpeeds(vi), s.lagName(vi), s.trunk(vi), s.mtu(vi)}
	return newSuite(fmt.Sprintf("%sVirtual Interface #%d", name, vi.ID), "Virtual interfaces general diagnostics.", "INTERFACE", fmt.Sprintf("/admin/interfaces/virtual/%d", vi.ID), results...)
}

func (s *Service) portType(vi *store.VirtualInterfaceFull) Result {
	n := "Switch Port Type(s): "
	if len(vi.PhysicalInterfaces) == 0 {
		return r(n+"can not determine type as there are no physical interfaces", TypeError, "Can not determine type as there are no physical interfaces for this virtual interface.")
	}
	types := map[int]bool{}
	for _, pi := range vi.PhysicalInterfaces {
		if pi.SwitchPort != nil {
			types[pi.SwitchPort.TypeID()] = true
		}
	}
	if len(types) > 1 {
		var descs []string
		for t := range types {
			descs = append(descs, models.SwitchPortTypes[t])
		}
		sort.Strings(descs)
		return r(n+"physical interfaces have mixed types: "+strings.Join(descs, ", "), TypeError, "There are multiple physical interfaces but they have mixed types: "+strings.Join(descs, ", "))
	}
	only := 0
	for t := range types {
		only = t
	}
	if only == models.SwitchPortTypePeering {
		return r(n+" peering", TypeDebug, "The physical interface(s) type is: peering")
	}
	return r(n+models.SwitchPortTypes[only], TypeWarn, "The physical interface(s) type is: "+models.SwitchPortTypes[only])
}

func (s *Service) sameSwitch(vi *store.VirtualInterfaceFull) Result {
	n := "Physical Interfaces on the Same Switch"
	if len(vi.PhysicalInterfaces) <= 1 {
		return r(n+" - n/a as <=1 port", TypeTrace, "N/A as this virtual interface does not have multiple physical interfaces.")
	}
	same := true
	first := ""
	for _, pi := range vi.PhysicalInterfaces {
		if pi.SwitchPort == nil {
			continue
		}
		id := fmt.Sprint(pi.SwitchPort.SwitchID.Int64)
		if first == "" {
			first = id
		} else if first != id {
			same = false
		}
	}
	if same {
		return r(n+" - yes", TypeDebug, "The physical interfaces of this virtual interface are connected to the same switch")
	}
	return r(n+" - no, this is not support!", TypeError, "The physical interfaces are on different switches")
}

func (s *Service) lag(vi *store.VirtualInterfaceFull) Result {
	n := "LAG/LACP Configuration"
	lacp := "slow"
	if vi.FastLacp {
		lacp = "fast"
	}
	num := len(vi.PhysicalInterfaces)
	switch {
	case num > 1 && vi.LagFraming:
		return r(fmt.Sprintf("%s - yes with %s timeout", n, lacp), TypeInfo, fmt.Sprintf("Configured as a LAG with %s timeout", lacp))
	case num > 1:
		return r(n+" - no BUT there are multiple physical interfaces!", TypeError, "Multiple physical interfaces but not configured as a LAG")
	case num == 1 && vi.LagFraming:
		return r(fmt.Sprintf("%s - configured as single member LAG with %s timeout", n, lacp), TypeInfo, fmt.Sprintf("Configured as a single member LAG with %s timeout", lacp))
	case num == 1:
		return r(n+" - no", TypeTrace, "Single physical interface and not configured as a LAG")
	}
	return r(n+" - n/a, no physical interfaces", TypeTrace, "No physical interfaces configured for this connection")
}

func (s *Service) lagSpeeds(vi *store.VirtualInterfaceFull) Result {
	n := "LAG - Port Speeds Match?"
	if len(vi.PhysicalInterfaces) <= 1 {
		return r(n+" - n/a, applies only if multiple physical interfaces", TypeTrace, "The connection does not have multiple physical interfaces and so we cannot compare speeds.")
	}
	speeds := map[string]bool{}
	for _, pi := range vi.PhysicalInterfaces {
		speeds[pi.SpeedText()] = true
	}
	if len(speeds) > 1 {
		var l []string
		for sp := range speeds {
			l = append(l, sp)
		}
		sort.Strings(l)
		return r(n+" - no, multiple speeds found: "+strings.Join(l, ", "), TypeError, "Physical interfaces in a LAG port must all have the same speed but we found different speeds configured.")
	}
	only := ""
	for sp := range speeds {
		only = sp
	}
	return r(n+" - yes, all speeds configured as "+only, TypeInfo, "Physical interfaces in a LAG port must all have the same speed, which is what we found.")
}

func (s *Service) lagName(vi *store.VirtualInterfaceFull) Result {
	n := "LAG Interface Naming"
	if !vi.LagFraming && len(vi.PhysicalInterfaces) <= 1 {
		return r(n+" - n/a, no LACP configuration", TypeTrace, "N/A - LAG framing not set and <= 1 physical interface")
	}
	var nar []string
	if !vi.Name.Valid || vi.Name.String == "" {
		nar = append(nar, "no name")
	} else if !vi.ChannelGroup.Valid {
		nar = append(nar, "no channel group number")
	}
	if len(nar) > 0 {
		d := strings.Join(nar, ", ")
		return r(fmt.Sprintf("%s - LAG framing but %s defined", n, d), TypeError, "LAG framing required but "+d+" defined on the virtual interface")
	}
	// Uniqueness of bundle name on the switch.
	var cnt int
	_ = s.St.DB().GetContext(context.Background(), &cnt, `SELECT COUNT(DISTINCT vi2.id) FROM virtualinterface vi2
		JOIN physicalinterface pi2 ON pi2.virtualinterfaceid = vi2.id JOIN switchport sp2 ON sp2.id = pi2.switchportid
		WHERE vi2.name = ? AND vi2.channelgroup = ? AND sp2.switchid IN (SELECT sp.switchid FROM switchport sp JOIN physicalinterface pi ON pi.switchportid = sp.id WHERE pi.virtualinterfaceid = ?)`, vi.Name.String, vi.ChannelGroup.Int64, vi.ID)
	if cnt > 1 {
		return r(n+" - LAG bundle name not unique!", TypeError, fmt.Sprintf("LAG interface bundle name (%s) is not unique for the switch", vi.BundleName()))
	}
	return r(fmt.Sprintf("%s - unique bundle name (%s)", n, vi.BundleName()), TypeDebug, fmt.Sprintf("LAG interface bundle name (%s) is unique for the switch", vi.BundleName()))
}

func (s *Service) trunk(vi *store.VirtualInterfaceFull) Result {
	n := "Trunk / 802.1q Configuration"
	num := len(vi.VlanInterfaces)
	switch {
	case num > 1 && vi.Trunk.Bool:
		return r(n+" - yes and >1 vlan interfaces", TypeDebug, "More than one vlan interface and so correctly configured as a trunk port")
	case num > 1:
		return r(n+" - no but >1 vlan interfaces", TypeError, "Multiple vlan interfaces exist but virtual interface is not configured as a trunk port")
	case num == 1 && vi.Trunk.Bool:
		return r(n+" - yes but only one vlan interface", TypeInfo, "Configured as a trunk port while there is only one vlan interface")
	case num == 1:
		return r(n+" - no and single vlan interface", TypeDebug, "Single vlan interface and not configured as a trunk port")
	}
	return r(n+" - n/a, no vlan interfaces", TypeWarn, "No VLAN interfaces configured for this virtual interface")
}

func (s *Service) mtu(vi *store.VirtualInterfaceFull) Result {
	n := "L2 MTU - "
	mtu := ""
	if vi.MTU.Valid {
		mtu = fmt.Sprint(vi.MTU.Int64)
	}
	switch {
	case !vi.MTU.Valid || vi.MTU.Int64 == 1500 || vi.MTU.Int64 >= 9000:
		return r(n+"set to "+mtu, TypeDebug, "L2 MTU is set to "+mtu)
	case vi.MTU.Int64 < 1500:
		return r(n+"<1500 ("+mtu+")", TypeError, "L2 MTU on virtual interface is <1500 ("+mtu+")")
	}
	return r(n+"non-standard L2 MTU "+mtu, TypeWarn, "Non-standard L2 MTU on the virtual interface: "+mtu)
}

// PhysicalInterface runs PhysicalInterfaceDiagnosticSuite (including a live
// SNMP poll of the port when credentials are configured).
func (s *Service) PhysicalInterface(ctx context.Context, vi *store.VirtualInterfaceFull, pi *store.PhysicalInterfaceFull) Suite {
	name := fmt.Sprintf("Physical Interface #%d", pi.ID)
	stale := true
	if pi.SwitchPort != nil && pi.Switcher != nil {
		name = fmt.Sprintf("%s :: %s / Physical Interface #%d", pi.Switcher.Name.String, pi.SwitchPort.Name.String, pi.ID)
	}
	results := []Result{}
	// Last poll.
	n := "Switch port information current?"
	if pi.SwitchPort != nil && pi.SwitchPort.LastSnmpPoll.Valid && time.Since(pi.SwitchPort.LastSnmpPoll.Time) < time.Hour {
		results = append(results, r(fmt.Sprintf("%s Yes, last polled: %s", n, ago(&pi.SwitchPort.LastSnmpPoll.Time)), TypeDebug, "SNMP information has been recently retrieved for this port."))
	} else {
		var t *time.Time
		if pi.SwitchPort != nil && pi.SwitchPort.LastSnmpPoll.Valid && !pi.SwitchPort.LastSnmpPoll.Time.IsZero() {
			t = &pi.SwitchPort.LastSnmpPoll.Time
		}
		results = append(results, r(fmt.Sprintf("%s No, last polled: %s", n, ago(t)), TypeWarn, "No, last polled: "+ago(t)))
	}
	// Live poll.
	if pi.Switcher != nil && pi.SwitchPort != nil && pi.Switcher.SNMPPasswd.String != "" {
		c := snmp.New(snmp.Options{Hostname: pi.Switcher.Hostname.String, Community: pi.Switcher.SNMPPasswd.String})
		if ifaces, err := c.Interfaces(); err == nil {
			if iface, ok := ifaces[int(pi.SwitchPort.IfIndex.Or(0))]; ok {
				pi.SwitchPort.IfName = db.StringOrNull(iface.Name)
				pi.SwitchPort.IfAlias = db.StringOrNull(iface.Alias)
				pi.SwitchPort.IfHighSpeed = db.Int64OrNull(iface.HighSpeed)
				pi.SwitchPort.IfMtu = db.Int64OrNull(iface.Mtu)
				pi.SwitchPort.IfAdminStatus = db.Int64OrNull(iface.AdminStatus)
				pi.SwitchPort.IfOperStatus = db.Int64OrNull(iface.OperStatus)
				pi.SwitchPort.IfLastChange = db.Int64OrNull(iface.LastChange)
				pi.SwitchPort.LastSnmpPoll = db.NullTime{Time: db.Now(), Valid: true}
				_ = s.St.Switches.UpdatePort(ctx, pi.SwitchPort)
				stale = false
				results = append(results, r("Can poll switch port via snmp? Yes, refreshed successfully now", TypeDebug, "SNMP information has been retrieved for this port."))
			} else {
				results = append(results, r("Can poll switch port via snmp? No, could not poll the switch port", TypeFatal, "As we could not poll the switch port via SNMP, all other diagnostics tests relying on this information may not be accurate."))
			}
		} else {
			results = append(results, Result{Name: "Can poll switch port via snmp? - diagnostic failed to run", Result: TypeUnknown, Auth: models.AuthSuperuser, NarrativeHTML: err.Error()})
		}
	} else {
		results = append(results, r("Can poll switch port via snmp? No, no SNMP credentials", TypeUnknown, "No SNMP credentials configured for this switch."))
	}
	badge := badgeStale
	if !stale {
		badge = badgeLive
	}
	lc := "never"
	if pi.SwitchPort != nil && pi.SwitchPort.IfLastChange.Valid && pi.SwitchPort.IfLastChange.Int64 > 0 {
		lc = time.Unix(pi.SwitchPort.IfLastChange.Int64, 0).Format("2006-01-02 15:04:05")
	}
	results = append(results, Result{Name: "Switch port last change registered " + agoOrNil(pi.SwitchPort), Result: TypeDebug, Narrative: "Switch port last change counter: " + lc, Auth: models.AuthSuperuser, InfoBadge: badge})
	results = append(results, s.piMtu(vi, pi, badge), s.piAdminStatus(pi, badge), s.piOperatingStatus(pi, badge), s.piSwitchPortActive(pi, badge), s.piSpeed(pi, badge))
	results = append(results, s.piMau(pi, badge)...)
	return newSuite(name, "Physical Interfaces general diagnostics.", "INTERFACE", fmt.Sprintf("/admin/interfaces/virtual/%d", vi.ID), results...)
}

func agoOrNil(sp *models.SwitchPort) string {
	if sp == nil || !sp.IfLastChange.Valid || sp.IfLastChange.Int64 <= 0 {
		return "never"
	}
	t := time.Unix(sp.IfLastChange.Int64, 0)
	return diffForHumans(time.Since(t))
}

func (s *Service) piMtu(vi *store.VirtualInterfaceFull, pi *store.PhysicalInterfaceFull, badge string) Result {
	n := " MTU - "
	if pi.SwitchPort == nil {
		return Result{Name: n + "no switch port", Result: TypeWarn, Narrative: "No switch port", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	if pi.SwitchPort.IfMtu.Valid && pi.SwitchPort.IfMtu.Int64 < 1500 {
		return Result{Name: fmt.Sprintf("%sswitch port is reporting a MTU of %d which is <1500", n, pi.SwitchPort.IfMtu.Int64), Result: TypeFatal, Narrative: "Switch port is reporting a MTU of <1500", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	if vi.MTU.Valid && pi.SwitchPort.IfMtu.Valid && vi.MTU.Int64 == pi.SwitchPort.IfMtu.Int64 {
		return Result{Name: fmt.Sprintf("%sboth set to %d", n, vi.MTU.Int64), Result: TypeDebug, Narrative: fmt.Sprintf("Switch port matches configured MTU of %d", vi.MTU.Int64), Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	if !vi.MTU.Valid || vi.MTU.Int64 == 0 {
		return Result{Name: fmt.Sprintf("%sconfigured as null/0 but switch port reports %d", n, pi.SwitchPort.IfMtu.Or(0)), Result: TypeInfo, Narrative: fmt.Sprintf("Configured MTU is null/0 but switch port reports %d", pi.SwitchPort.IfMtu.Or(0)), Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	return Result{Name: fmt.Sprintf("%s%d configured but switch port reports (%d)", n, vi.MTU.Int64, pi.SwitchPort.IfMtu.Or(0)), Result: TypeError, Narrative: fmt.Sprintf("Configured MTU of %d does not match the switch port MTU of %d", vi.MTU.Int64, pi.SwitchPort.IfMtu.Or(0)), Auth: models.AuthSuperuser, InfoBadge: badge}
}

var adminStates = map[int64]string{1: "up", 2: "down", 3: "testing", 4: "unknown", 5: "dormant", 6: "notPresent", 7: "lowerLayerDown"}
var operStates = map[int64]string{1: "up", 2: "down", 3: "testing", 4: "unknown", 5: "dormant", 6: "notPresent", 7: "lowerLayerDown", 8: "lowerLayerDown"}

func (s *Service) piAdminStatus(pi *store.PhysicalInterfaceFull, badge string) Result {
	enabled := pi.Status.Valid && pi.Status.Int64 == models.PIStatusConnected
	n := fmt.Sprintf("Admin status: %s in IXP Manager; Switch port configured as %s", enabledOrDisabled(enabled), adminStates[pi.SwitchPort.IfAdminStatus.Or(0)])
	switch {
	case enabled && pi.SwitchPort.IfAdminStatus.Int64 != 1:
		return Result{Name: n, Result: TypeError, Narrative: "The switch configuration state of the switch port is not up - perhaps it is shutdown/disabled in switch configuration? However, the configuration of the physical interface on IXP Manager is enabled.", Auth: models.AuthSuperuser, InfoBadge: badge}
	case !enabled && pi.SwitchPort.IfAdminStatus.Int64 == 1:
		return Result{Name: n, Result: TypeError, Narrative: "The switch configuration state of the switch port is up. However, the configuration of the physical interface on IXP Manager is disabled.", Auth: models.AuthSuperuser, InfoBadge: badge}
	case enabled && pi.SwitchPort.IfAdminStatus.Int64 == 1:
		return Result{Name: n, Result: TypeDebug, Narrative: "The physical interface admin status is up.", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	return Result{Name: n, Result: TypeWarn, Narrative: "Unknown administrative (configuration) state on switch.", Auth: models.AuthSuperuser, InfoBadge: badge}
}

func (s *Service) piOperatingStatus(pi *store.PhysicalInterfaceFull, badge string) Result {
	enabled := pi.Status.Valid && pi.Status.Int64 == models.PIStatusConnected
	n := fmt.Sprintf("Operating status: %s in IXP Manager; Switch port reports as %s", enabledOrDisabled(enabled), operStates[pi.SwitchPort.IfOperStatus.Or(0)])
	switch {
	case enabled && pi.SwitchPort.IfOperStatus.Int64 != 1:
		return Result{Name: n, Result: TypeError, Narrative: "The switch port is not up - perhaps it is shutdown/disabled in switch configuration or disconnected or no light rx? The configuration of the physical interface on IXP Manager is enabled.", Auth: models.AuthSuperuser, InfoBadge: badge}
	case !enabled && pi.SwitchPort.IfOperStatus.Int64 == 1:
		return Result{Name: n, Result: TypeError, Narrative: "The switch port is up. However, the configuration of the physical interface on IXP Manager is disabled.", Auth: models.AuthSuperuser, InfoBadge: badge}
	case enabled && pi.SwitchPort.IfOperStatus.Int64 == 1:
		return Result{Name: n, Result: TypeGood, Narrative: "The switch port is up/up.", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	return Result{Name: n, Result: TypeWarn, Narrative: "Unknown port operating state on switch.", Auth: models.AuthSuperuser, InfoBadge: badge}
}

func (s *Service) piSwitchPortActive(pi *store.PhysicalInterfaceFull, badge string) Result {
	enabled := pi.Status.Valid && pi.Status.Int64 == models.PIStatusConnected
	n := fmt.Sprintf("Within IXP Manager, the physical interface is %s and the switchport is %s", enabledOrDisabled(enabled), activeOrInactive(pi.SwitchPort.Active))
	if enabled != pi.SwitchPort.Active {
		return Result{Name: n, Result: TypeError, Narrative: "IXP Manager is configured with conflicted state for physical interface and switch port.", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	return Result{Name: n, Result: TypeDebug, Narrative: "IXP Manager is configured with a consistent state for physical interface and switch port.", Auth: models.AuthSuperuser, InfoBadge: badge}
}

func (s *Service) piSpeed(pi *store.PhysicalInterfaceFull, badge string) Result {
	actual := ""
	if pi.SwitchPort.IfHighSpeed.Valid {
		if txt, ok := models.PISpeeds[int(pi.SwitchPort.IfHighSpeed.Int64)]; ok {
			actual = txt
		} else {
			actual = fmt.Sprint(pi.SwitchPort.IfHighSpeed.Int64)
		}
	}
	n := fmt.Sprintf("Switch port speed configured as %s; actual switch port speed: %s", pi.SpeedText(), actual)
	if pi.Speed.Valid && pi.SwitchPort.IfHighSpeed.Valid && pi.Speed.Int64 == pi.SwitchPort.IfHighSpeed.Int64 {
		return Result{Name: n, Result: TypeDebug, Narrative: "The configured and actual switch port speeds match", Auth: models.AuthSuperuser, InfoBadge: badge}
	}
	return Result{Name: n, Result: TypeError, Narrative: "The configured and actual switch port speeds DO NOT match", Auth: models.AuthSuperuser, InfoBadge: badge}
}

func (s *Service) piMau(pi *store.PhysicalInterfaceFull, badge string) []Result {
	if pi.Switcher == nil || !pi.Switcher.MauSupported.Valid || !pi.Switcher.MauSupported.Bool {
		return []Result{{Name: "Switch does not support MAU (optic) information via SNMP", Result: TypeInfo, Narrative: "Switch does not support MAU (optic) information via SNMP", Auth: models.AuthSuperuser, InfoBadge: badge}}
	}
	out := []Result{{Name: "Switch supports MAU (optic) information via SNMP", Result: TypeTrace, Narrative: "Switch supports MAU (optic) information via SNMP", Auth: models.AuthSuperuser, InfoBadge: badge}}
	mt := pi.SwitchPort.MauType.String
	if pi.SwitchPort.MauJacktype.String != "" {
		mt += "(jack type: " + pi.SwitchPort.MauJacktype.String + ")"
	}
	out = append(out,
		Result{Name: "MAU type:  " + mt, Result: TypeInfo, Narrative: "MAU type:  " + mt, Auth: models.AuthSuperuser, InfoBadge: badge},
		Result{Name: "MAU state:  " + pi.SwitchPort.MauState.String, Result: TypeDebug, Narrative: "MAU state:  " + pi.SwitchPort.MauState.String, Auth: models.AuthSuperuser, InfoBadge: badge},
	)
	return out
}

func enabledOrDisabled(b bool) string {
	if b {
		return "Enabled"
	}
	return "Disabled"
}

func activeOrInactive(b bool) string {
	if b {
		return "active"
	}
	return "inactive"
}

// ---------------------------------------------------------------------------
// BGP sessions (looking glass) and L2/L3 reachability
// ---------------------------------------------------------------------------

// RouterBgpSessions runs RouterBgpSessionsDiagnosticSuite for a VLI: the BGP
// session state on each route server / collector on the VLAN.
func (s *Service) RouterBgpSessions(ctx context.Context, vli *store.VlanInterfaceFull, routers []LGRouter) Suite {
	name := fmt.Sprintf("VLAN Interface #%d :: BGP Sessions", vli.ID)
	results := []Result{}
	for _, rt := range routers {
		if rt.Client == nil {
			results = append(results, r(fmt.Sprintf("%s: looking glass not available", rt.Handle), TypeUnknown, "The looking glass is disabled or the router has no API"))
			continue
		}
		var status map[string]any
		if err := rt.Client.CallJSON(ctx, "status", &status); err != nil {
			results = append(results, r(fmt.Sprintf("%s: looking glass status failed", rt.Handle), TypeFatal, "The looking glass status endpoint returned an error: "+err.Error()))
			continue
		}
		protoName := lookingglass.ProtocolNameRS(vli.ID, vli.VirtualInterface.CustID.Int64)
		if rt.Collector {
			protoName = lookingglass.ProtocolNameRC(vli.VirtualInterface.CustID.Int64, vli.ID, int(vli.Vlan.Number.Int64))
		}
		var summary map[string]any
		if err := rt.Client.CallJSON(ctx, "protocol/"+protoName, &summary); err != nil {
			results = append(results, r(fmt.Sprintf("%s: protocol %s not found", rt.Handle, protoName), TypeError, "The protocol is not configured on the router"))
			continue
		}
		state, _ := summary["state"].(string)
		if state != "up" {
			results = append(results, r(fmt.Sprintf("%s: BGP session %s", rt.Handle, state), TypeError, fmt.Sprintf("The BGP session with %s on %s is %s", protoName, rt.Handle, state)))
			continue
		}
		results = append(results, r(fmt.Sprintf("%s: BGP session up", rt.Handle), TypeGood, fmt.Sprintf("The BGP session with %s on %s is up", protoName, rt.Handle)))
	}
	return newSuite(name, "BGP session diagnostics.", "INTERFACE", fmt.Sprintf("/admin/interfaces/virtual/%d", vli.VirtualInterfaceID.Int64), results...)
}

// VlanInterfaceL2 runs the arping reachability test for each L2 address.
func (s *Service) VlanInterfaceL2(ctx context.Context, vli *store.VlanInterfaceFull) Suite {
	results := []Result{}
	for i := range vli.Layer2Addresses {
		mac := vli.Layer2Addresses[i].MACFormatted(":")
		if s.Arping4 == "" {
			results = append(results, r(fmt.Sprintf("arping %s: not configured", mac), TypeInfo, "The arping command is not configured (ixp.exec.arping)."))
			continue
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", fmt.Sprintf(s.Arping4, mac))
		if err := cmd.Run(); err != nil {
			results = append(results, r(fmt.Sprintf("arping %s: no response", mac), TypeWarn, "The MAC address did not respond to ARP. It may be powered off or not yet configured."))
			continue
		}
		results = append(results, r(fmt.Sprintf("arping %s: responded", mac), TypeGood, "The MAC address responded to ARP."))
	}
	return newSuite(fmt.Sprintf("VLAN Interface #%d :: L2 reachability", vli.ID), "Layer 2 (ARP) reachability diagnostics.", "INTERFACE", fmt.Sprintf("/admin/interfaces/vlan/%d", vli.ID), results...)
}

// VlanInterfaceL3 runs the ping reachability test for each enabled protocol.
func (s *Service) VlanInterfaceL3(ctx context.Context, vli *store.VlanInterfaceFull) Suite {
	results := []Result{}
	for _, proto := range []int{4, 6} {
		if !vli.IPvXEnabled(proto) || !vli.CanPing(proto) {
			continue
		}
		addr := vli.Address(proto)
		tpl := s.Ping4
		if proto == 6 {
			tpl = s.Ping6
		}
		if addr == "" || tpl == "" {
			continue
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", fmt.Sprintf(tpl, addr))
		if err := cmd.Run(); err != nil {
			results = append(results, r(fmt.Sprintf("ping %s: no response", addr), TypeWarn, "The address did not respond to ping."))
			continue
		}
		results = append(results, r(fmt.Sprintf("ping %s: responded", addr), TypeGood, "The address responded to ping."))
	}
	return newSuite(fmt.Sprintf("VLAN Interface #%d :: L3 reachability", vli.ID), "Layer 3 (ping) reachability diagnostics.", "INTERFACE", fmt.Sprintf("/admin/interfaces/vlan/%d", vli.ID), results...)
}
