// Package ixf implements the IX-F member list export (IXP\Utils\Export\JsonSchema).
package ixf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"ixpm/internal/config"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
	"ixpm/internal/store"
)

// Versions supported by the exporter.
const (
	Version06     = "0.6"
	Version07     = "0.7"
	Version10     = "1.0"
	VersionLatest = Version10
)

// SanitiseVersion returns a supported version or the latest.
func SanitiseVersion(v string) string {
	switch v {
	case Version06, Version07, Version10:
		return v
	}
	return VersionLatest
}

// Options controls an export.
type Options struct {
	Version            string
	Detailed           bool            // authenticated callers get contact details
	WithTags           bool            // ?withtags=1
	IXFIDOverrides     map[int64]int64 // ?ixfid_<infra id>
	IgnoreMissingIXFID bool
	IsSuperUser        bool // internal_only tags are included for superusers
}

// Exporter builds the document.
type Exporter struct {
	cfg  *config.Config
	st   *store.Store
	opts Options
	now  time.Time
}

// NewExporter builds an Exporter.
func NewExporter(cfg *config.Config, st *store.Store, opts Options) *Exporter {
	if opts.Version == "" {
		opts.Version = VersionLatest
	}
	return &Exporter{cfg: cfg, st: st, opts: opts, now: time.Now().UTC()}
}

// ErrMissingIXFID mirrors ExportException when an infrastructure lacks an IX-F id.
type ErrMissingIXFID struct{ Infra string }

func (e ErrMissingIXFID) Error() string {
	return fmt.Sprintf("Infrastructure %s has no IX-F ID set and no override provided", e.Infra)
}

// OrderedMap keeps insertion order for deterministic JSON output.
type OrderedMap struct {
	keys   []string
	values map[string]any
}

func newOrderedMap() *OrderedMap { return &OrderedMap{values: map[string]any{}} }

// NewMap exposes an insertion-ordered JSON object for other packages.
func NewMap() *OrderedMap { return newOrderedMap() }

// Keys returns the keys in insertion order.
func (o *OrderedMap) Keys() []string { return append([]string{}, o.keys...) }

// Get returns a value.
func (o *OrderedMap) Get(k string) any { return o.values[k] }

func (o *OrderedMap) Set(k string, v any) *OrderedMap {
	if _, exists := o.values[k]; !exists {
		o.keys = append(o.keys, k)
	}
	o.values[k] = v
	return o
}

func (o *OrderedMap) Delete(k string) {
	if _, exists := o.values[k]; !exists {
		return
	}
	delete(o.values, k)
	for i, kk := range o.keys {
		if kk == k {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

// MarshalJSON emits keys in insertion order.
func (o *OrderedMap) MarshalJSON() ([]byte, error) {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			sb.WriteByte(',')
		}
		kb, _ := jsonMarshal(k)
		sb.Write(kb)
		sb.WriteByte(':')
		vb, err := jsonMarshal(o.values[k])
		if err != nil {
			return nil, err
		}
		sb.Write(vb)
	}
	sb.WriteByte('}')
	return []byte(sb.String()), nil
}

// Build produces the document as an ordered map (so key order matches the
// PHP output).
func (x *Exporter) Build(ctx context.Context) (*OrderedMap, error) {
	ver := x.opts.Version
	infras, err := x.st.Infra.Infrastructures(ctx)
	if err != nil {
		return nil, err
	}
	ex := x.cfg.IXPAPI.JSONExportSchema.Excludes
	excludeASNums := parsePipeInts(ex.ExcludeASNumList)

	connected, err := x.st.Customers.GetConnected(ctx, false)
	if err != nil {
		return nil, err
	}
	custByID := map[int64]*store.ConnectedCustomer{}
	for i := range connected {
		custByID[connected[i].ID] = &connected[i]
	}

	// Route servers / collectors per VLAN for peering_ip (0.7) and
	// services (1.0).
	rsByVlan := map[int64][]models.Router{}
	rcByVlan := map[int64][]models.Router{}
	if ver == Version07 || ver == Version10 {
		if rs, err := x.st.Routing.RoutersByType(ctx, models.RouterTypeRouteServer); err == nil {
			for _, r := range rs {
				rsByVlan[r.VlanID] = append(rsByVlan[r.VlanID], r)
			}
		}
		if rc, err := x.st.Routing.RoutersByType(ctx, models.RouterTypeRouteCollector); err == nil {
			for _, r := range rc {
				rcByVlan[r.VlanID] = append(rcByVlan[r.VlanID], r)
			}
		}
	}

	// ---- ixp_list ----
	ixpList := []any{}
	infraIncluded := map[int64]bool{}
	for _, infra := range infras {
		if infra.ExcludeFromIXFExport {
			continue
		}
		ix := newOrderedMap()
		ix.Set("shortname", infra.Name.Or(""))
		ix.Set("name", x.cfg.Identity.LegalName)
		country := infra.Country.Or("")
		if country == "" {
			country = x.cfg.Identity.LocationCountry
		}
		ix.Set("country", country)
		ix.Set("url", x.cfg.Identity.CorporateURL)
		if infra.PeeringDBIxID.Valid {
			ix.Set("peeringdb_id", infra.PeeringDBIxID.Int64)
		}
		// ixf_id
		ixfID := int64(0)
		if ver == Version06 {
			if infra.IXFIxID.Valid {
				ixfID = infra.IXFIxID.Int64
			}
			ix.Set("ixf_id", ixfID)
		} else {
			if v, ok := x.opts.IXFIDOverrides[infra.ID]; ok {
				ixfID = v
			} else if infra.IXFIxID.Valid {
				ixfID = infra.IXFIxID.Int64
			} else if x.opts.IgnoreMissingIXFID {
				ixfID = 0
			} else {
				return nil, ErrMissingIXFID{Infra: infra.Name.Or(infra.Shortname.String)}
			}
			ix.Set("ixf_id", ixfID)
		}
		ix.Set("ixp_id", infra.ID)
		infraIncluded[infra.ID] = true
		ix.Set("support_email", x.cfg.Identity.SupportEmail)
		ix.Set("support_phone", x.cfg.Identity.SupportPhone)
		ix.Set("support_contact_hours", x.cfg.Identity.SupportHours)
		ix.Set("emergency_email", x.cfg.Identity.SupportEmail)
		ix.Set("emergency_phone", x.cfg.Identity.SupportPhone)
		ix.Set("emergency_contact_hours", x.cfg.Identity.SupportHours)
		ix.Set("billing_contact_hours", x.cfg.Identity.BillingHours)
		ix.Set("billing_email", x.cfg.Identity.BillingEmail)
		ix.Set("billing_phone", x.cfg.Identity.BillingPhone)
		ix.Set("peering_policy_list", models.PeeringPolicies)

		// vlan list (from networkinfo). Upstream's join() lets vlan.id and
		// vlan.name clobber the networkinfo columns, so entries are keyed by
		// VLAN id and carry the VLAN name, with ipv4/ipv6 merged.
		vlans := []any{}
		ni, err := x.st.Infra.NetworkInfoForInfra(ctx, infra.ID)
		if err != nil {
			return nil, err
		}
		vlanProtos := map[int64]*OrderedMap{}
		var vlanOrder []int64
		for _, n := range ni {
			vm, ok := vlanProtos[n.VlanID]
			if !ok {
				vm = newOrderedMap()
				vm.Set("id", n.VlanID)
				vm.Set("name", n.VlanName.Or(""))
				vlanProtos[n.VlanID] = vm
				vlanOrder = append(vlanOrder, n.VlanID)
			}
			p := newOrderedMap()
			p.Set("prefix", n.Network.Or(""))
			p.Set("mask_length", n.Masklen.Or(0))
			if ver != Version06 && !x.cfg.IXPFe.Frontend.Disabled["lg"] {
				p.Set("looking_glass_urls", []string{x.cfg.App.URL + "/lg"})
			}
			if n.Protocol == 6 {
				vm.Set("ipv6", p)
			} else {
				vm.Set("ipv4", p)
			}
		}
		for _, vid := range vlanOrder {
			vlans = append(vlans, vlanProtos[vid])
		}
		ix.Set("vlan", vlans)

		// switch list
		if ver == Version07 || ver == Version10 {
			switches := []any{}
			sw, err := x.st.Infra.SwitchesForInfraWithHierarchy(ctx, infra.ID)
			if err != nil {
				return nil, err
			}
			for _, s := range sw {
				sm := newOrderedMap()
				sm.Set("id", s.ID)
				sm.Set("name", s.Name.Or(""))
				colo, city, country := "", "", ""
				var pdbFacility any
				if s.Location != nil {
					colo = s.Location.Name.Or("")
					city = s.Location.City.Or("")
					country = s.Location.Country.Or("")
					if s.Location.PdbFacilityID.Valid {
						pdbFacility = s.Location.PdbFacilityID.Int64
					}
				}
				sm.Set("colo", colo)
				if city == "" {
					city = x.cfg.Identity.LocationCity
				}
				sm.Set("city", city)
				if country == "" {
					country = x.cfg.Identity.LocationCountry
				}
				sm.Set("country", country)
				if pdbFacility != nil {
					sm.Set("pdb_facility_id", pdbFacility)
				}
				if ver != Version06 {
					manuf := ""
					if s.Vendor != nil {
						manuf = s.Vendor.Name.Or("")
					}
					sm.Set("manufacturer", manuf)
					sm.Set("model", s.Model.Or(""))
				}
				if ver == Version10 {
					sm.Set("software", strings.TrimSpace(s.OS.Or("")+" "+s.OSVersion.Or("")))
				}
				switches = append(switches, sm)
			}
			ix.Set("switch", switches)
		}

		// excludes at ixp level
		for _, k := range parsePipeList(ex.ExcludeIXPList) {
			ix.Delete(k)
		}
		ixpList = append(ixpList, ix)
	}

	// Route server / collector peering IPs per vlan (0.7) and by (vlan, ip) for 1.0.
	rsIPsByVlan := map[int64][]string{}
	rcIPsByVlan := map[int64][]string{}
	rsByVlanIP := map[int64]map[string]*models.Router{}
	rcByVlanIP := map[int64]map[string]*models.Router{}
	if ver == Version07 || ver == Version10 {
		if rs, err := x.st.Routing.RoutersByType(ctx, models.RouterTypeRouteServer); err == nil {
			for i := range rs {
				rsIPsByVlan[rs[i].VlanID] = append(rsIPsByVlan[rs[i].VlanID], rs[i].PeeringIP)
				if rsByVlanIP[rs[i].VlanID] == nil {
					rsByVlanIP[rs[i].VlanID] = map[string]*models.Router{}
				}
				rsByVlanIP[rs[i].VlanID][rs[i].PeeringIP] = &rs[i]
			}
		}
		if rc, err := x.st.Routing.RoutersByType(ctx, models.RouterTypeRouteCollector); err == nil {
			for i := range rc {
				rcIPsByVlan[rc[i].VlanID] = append(rcIPsByVlan[rc[i].VlanID], rc[i].PeeringIP)
				if rcByVlanIP[rc[i].VlanID] == nil {
					rcByVlanIP[rc[i].VlanID] = map[string]*models.Router{}
				}
				rcByVlanIP[rc[i].VlanID][rc[i].PeeringIP] = &rc[i]
			}
		}
	}

	// ---- member_list ----
	// Mirrors getMemberInfo(): entries are indexed by $cnt which only
	// advances for members with connections, so an unconnected member's
	// base entry is overwritten by the next member (upstream quirk).
	memberList := []any{}
	cnt := 0
	byASN := map[string]*store.ConnectedCustomer{}
	for i := range connected {
		byASN[fmt.Sprint(connected[i].ASN())] = &connected[i]
	}
	for i := range connected {
		cc := &connected[i]
		c := cc.Customer
		if !c.Autsys.Valid {
			continue
		}
		if netutil.FilteredASN(c.Autsys.Int64, ex.RFC5398, ex.RFC6996, excludeASNums) {
			continue
		}
		if ex.Tags && len(cc.Tags) > 0 {
			continue
		}
		connlist := []any{}
		for vi := range cc.VirtualInterfaces {
			viFull := &cc.VirtualInterfaces[vi]
			iflist := []any{}
			atLeastOnePiIsPeering, atLeastOnePiIsConnected := false, false
			for pi := range viFull.PhysicalInterfaces {
				p := &viFull.PhysicalInterfaces[pi]
				if p.SwitchPort == nil || (!p.SwitchPort.IsType(models.SwitchPortTypePeering) && !p.SwitchPort.IsType(models.SwitchPortTypeReseller)) {
					continue
				}
				if p.Switcher == nil || !infraIncluded[p.Switcher.Infrastructure.Int64] {
					continue
				}
				atLeastOnePiIsPeering = true
				if p.IsConnected() {
					e := newOrderedMap()
					e.Set("switch_id", p.SwitchPort.SwitchID.Int64)
					e.Set("if_speed", p.ConfiguredSpeed())
					if p.IsRateLimited() {
						e.Set("if_phys_speed", p.SpeedMbps())
					}
					iflist = append(iflist, e)
					atLeastOnePiIsConnected = true
				}
			}
			if !atLeastOnePiIsPeering || !atLeastOnePiIsConnected {
				continue
			}
			vlanentries := []any{}
			var lastVlanInfra int64
			for li := range viFull.VlanInterfaces {
				vli := &viFull.VlanInterfaces[li]
				if vli.Vlan == nil || vli.Vlan.Private || !vli.Vlan.ExportToIXF {
					continue
				}
				vm := newOrderedMap()
				vm.Set("vlan_id", vli.VlanID.Int64)
				for _, proto := range []int{4, 6} {
					if !vli.IPvXEnabled(proto) {
						continue
					}
					pm := newOrderedMap()
					addr := vli.Address(proto)
					pm.Set("address", addr)
					if macro, err := c.AsMacro(proto, "AS", true); err == nil && macro != "" {
						pm.Set("as_macro", macro)
					}
					pm.Set("routeserver", vli.IsRSClient())
					macs := []string{}
					for _, l2 := range vli.Layer2Addresses {
						macs = append(macs, models.FormatMAC(l2.MAC.String, ":"))
					}
					pm.Set("mac_addresses", macs)
					if mp := cc.MaxPrefixesFor(proto); c.MaxPrefixes.Valid && proto == 4 || c.MaxPrefixesV6.Valid && proto == 6 {
						_ = mp
						if proto == 4 {
							pm.Set("max_prefix", c.MaxPrefixes.Int64)
						} else {
							pm.Set("max_prefix", c.MaxPrefixesV6.Int64)
						}
					}
					if ver == Version07 || ver == Version10 {
						services := []string{}
						if containsString(rsIPsByVlan[vli.VlanID.Int64], addr) {
							services = append(services, "ixrouteserver")
						}
						if containsString(rcIPsByVlan[vli.VlanID.Int64], addr) {
							services = append(services, "ixroutecollector")
						}
						if len(services) > 0 {
							pm.Set("service_type", services)
						}
					}
					if ver == Version10 {
						services := []any{}
						if r, ok := rsByVlanIP[vli.VlanID.Int64][addr]; ok && r != nil {
							services = append(services, routerService(r, "ixrouteserver"))
						}
						if r, ok := rcByVlanIP[vli.VlanID.Int64][addr]; ok && r != nil {
							services = append(services, routerService(r, "ixroutecollector"))
						}
						if len(services) > 0 {
							pm.Set("services", services)
						}
					}
					key := "ipv4"
					if proto == 6 {
						key = "ipv6"
					}
					vm.Set(key, pm)
				}
				vlanentries = append(vlanentries, vm)
				lastVlanInfra = vli.Vlan.InfrastructureID
			}
			if len(vlanentries) == 0 {
				continue
			}
			conn := newOrderedMap()
			conn.Set("ixp_id", lastVlanInfra)
			conn.Set("state", "active")
			conn.Set("if_list", iflist)
			conn.Set("vlan_list", vlanentries)
			connlist = append(connlist, conn)
		}
		m := newOrderedMap()
		m.Set("asnum", c.Autsys.Int64)
		m.Set("member_since", c.DateJoin.Time.Format("2006-01-02")+"T00:00:00Z")
		m.Set("url", c.CorpWWW.Or(""))
		m.Set("name", c.Name.Or(""))
		m.Set("peering_policy", c.PeeringPolicy.Or(""))
		m.Set("member_type", memberType(&c))
		if x.opts.Detailed {
			m.Set("contact_email", []string{c.PeeringEmail.Or("")})
			m.Set("contact_phone", []string{c.NocPhone.Or("")})
			if isURL(c.NocWWW.Or("")) {
				m.Set("peering_policy_url", c.NocWWW.String)
			}
			// PHP truthiness: "0" is falsy.
			if c.NocHours.Valid && c.NocHours.String != "" && c.NocHours.String != "0" {
				m.Set("contact_hours", c.NocHours.String)
			}
		}
		if x.opts.WithTags {
			im := newOrderedMap()
			tags := newOrderedMap()
			for _, t := range cc.Tags {
				if !t.InternalOnly || (x.opts.IsSuperUser) {
					tags.Set(t.Tag, t.DisplayAs)
				}
			}
			im.Set("tags", tags)
			im.Set("in_manrs", c.InManrs)
			im.Set("is_reseller", c.IsReseller)
			im.Set("is_resold", c.Reseller.Valid)
			if c.Reseller.Valid {
				if key := fmt.Sprint(c.Reseller.Int64); false {
					_ = key
				}
				if rc, err := x.st.Customers.GetByID(ctx, c.Reseller.Int64); err == nil && rc.Autsys.Valid {
					im.Set("resold_via_asn", rc.Autsys.Int64)
				}
			}
			m.Set("ixp_manager", im)
		}
		// excludes
		for _, k := range parsePipeList(ex.ExcludeMemberList) {
			m.Delete(k)
		}
		// Grow the slice to index cnt (overwrite semantics).
		for len(memberList) <= cnt {
			memberList = append(memberList, nil)
		}
		memberList[cnt] = m
		if len(connlist) > 0 {
			m.Set("connection_list", connlist)
			cnt++
		}
	}
	// Drop the trailing nil / unconnected placeholder entries the way PHP's
	// array would (an entry only survives if a later member did not overwrite).
	for len(memberList) > 0 && memberList[len(memberList)-1] == nil {
		memberList = memberList[:len(memberList)-1]
	}

	doc := newOrderedMap()
	doc.Set("version", ver)
	doc.Set("generator", "IXP Manager v"+config.ApplicationVersion)
	doc.Set("timestamp", x.now.Format("2006-01-02T15:04:05Z"))
	doc.Set("ixp_list", ixpList)
	doc.Set("member_list", memberList)
	return doc, nil
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func routerService(r *models.Router, typ string) *OrderedMap {
	sm := newOrderedMap()
	sm.Set("type", typ)
	sm.Set("daemon", routerDaemon(r))
	if r.SoftwareVersion.Valid && r.SoftwareVersion.String != "" {
		sm.Set("daemon_version", r.SoftwareVersion.String)
	}
	if r.OperatingSystem.Valid && r.OperatingSystem.String != "" {
		sm.Set("os", r.OperatingSystem.String)
		if r.OperatingSystemVersion.Valid && r.OperatingSystemVersion.String != "" {
			sm.Set("os_version", r.OperatingSystemVersion.String)
		}
	}
	return sm
}

func memberType(c *models.Customer) string {
	switch int(c.Type.Or(0)) {
	case models.CustTypeFull, models.CustTypeProBono:
		return "peering"
	case models.CustTypeInternal:
		return "ixp"
	}
	return "other"
}

func (x *Exporter) buildConnections(ctx context.Context, cc *store.ConnectedCustomer, ver string, rsByVlan, rcByVlan map[int64][]models.Router) []any {
	ex := x.cfg.IXPAPI.JSONExportSchema.Excludes
	connections := []any{}
	// Group VLIs by infrastructure (ixp_id).
	byInfra := map[int64][]*store.VlanInterfaceFull{}
	var infraOrder []int64
	for vi := range cc.VirtualInterfaces {
		viFull := &cc.VirtualInterfaces[vi]
		for li := range viFull.VlanInterfaces {
			vli := &viFull.VlanInterfaces[li]
			if vli.Vlan == nil || vli.Vlan.Private || !vli.Vlan.ExportToIXF {
				continue
			}
			infraID := vli.Vlan.InfrastructureID
			if _, seen := byInfra[infraID]; !seen {
				infraOrder = append(infraOrder, infraID)
			}
			byInfra[infraID] = append(byInfra[infraID], vli)
		}
	}
	sort.Slice(infraOrder, func(i, j int) bool { return infraOrder[i] < infraOrder[j] })
	for _, infraID := range infraOrder {
		conn := newOrderedMap()
		conn.Set("ixp_id", infraID)
		conn.Set("state", "active")
		// if_list: PIs on peering/reseller switch ports in this infra
		ifList := []any{}
		for vi := range cc.VirtualInterfaces {
			viFull := &cc.VirtualInterfaces[vi]
			for pi := range viFull.PhysicalInterfaces {
				p := &viFull.PhysicalInterfaces[pi]
				if !p.IsConnected() || p.SwitchPort == nil || p.Switcher == nil {
					continue
				}
				if !p.SwitchPort.IsType(models.SwitchPortTypePeering) && !p.SwitchPort.IsType(models.SwitchPortTypeReseller) {
					continue
				}
				if p.Switcher.Infrastructure.Int64 != infraID {
					continue
				}
				e := newOrderedMap()
				e.Set("switch_id", p.SwitchPort.SwitchID.Int64)
				e.Set("if_speed", p.ConfiguredSpeed())
				if p.IsRateLimited() {
					e.Set("if_phys_speed", p.SpeedMbps())
				}
				ifList = append(ifList, e)
			}
		}
		conn.Set("if_list", ifList)

		vlanList := []any{}
		vlis := byInfra[infraID]
		sort.SliceStable(vlis, func(i, j int) bool { return vlis[i].ID < vlis[j].ID })
		for _, vli := range vlis {
			vm := newOrderedMap()
			vm.Set("vlan_id", vli.VlanID.Int64)
			for _, proto := range []int{4, 6} {
				if !vli.IPvXEnabled(proto) {
					continue
				}
				pm := newOrderedMap()
				addr := vli.Address(proto)
				pm.Set("address", addr)
				if macro, err := cc.AsMacro(proto, "AS", true); err == nil && macro != "" {
					pm.Set("as_macro", macro)
				}
				pm.Set("routeserver", vli.IsRSClient())
				macs := []string{}
				for _, l2 := range vli.Layer2Addresses {
					macs = append(macs, models.FormatMAC(l2.MAC.String, ":"))
				}
				pm.Set("mac_addresses", macs)
				if mp := vli.MaxBgpPrefix(proto); mp.Valid && mp.Int64 > 0 {
					pm.Set("max_prefix", mp.Int64)
				} else if gp := cc.MaxPrefixesFor(proto); gp > 0 {
					pm.Set("max_prefix", gp)
				}
				if ver != Version06 {
					services := []any{}
					types := []string{}
					if vli.IsRSClient() {
						types = append(types, "ixrouteserver")
						if ver == Version10 {
							for _, r := range rsByVlan[vli.VlanID.Int64] {
								if int(r.Protocol) != proto || r.Quarantine {
									continue
								}
								sm := newOrderedMap()
								sm.Set("type", "ixrouteserver")
								sm.Set("daemon", routerDaemon(&r))
								if r.SoftwareVersion.Valid && r.SoftwareVersion.String != "" {
									sm.Set("daemon_version", r.SoftwareVersion.String)
								}
								if r.OperatingSystem.Valid && r.OperatingSystem.String != "" {
									sm.Set("os", r.OperatingSystem.String)
									if r.OperatingSystemVersion.Valid && r.OperatingSystemVersion.String != "" {
										sm.Set("os_version", r.OperatingSystemVersion.String)
									}
								}
								services = append(services, sm)
							}
						}
					}
					if vli.MonitorRCBGP(proto) {
						types = append(types, "ixroutecollector")
						if ver == Version10 {
							for _, r := range rcByVlan[vli.VlanID.Int64] {
								if int(r.Protocol) != proto || r.Quarantine {
									continue
								}
								sm := newOrderedMap()
								sm.Set("type", "ixroutecollector")
								sm.Set("daemon", routerDaemon(&r))
								if r.SoftwareVersion.Valid && r.SoftwareVersion.String != "" {
									sm.Set("daemon_version", r.SoftwareVersion.String)
								}
								if r.OperatingSystem.Valid && r.OperatingSystem.String != "" {
									sm.Set("os", r.OperatingSystem.String)
									if r.OperatingSystemVersion.Valid && r.OperatingSystemVersion.String != "" {
										sm.Set("os_version", r.OperatingSystemVersion.String)
									}
								}
								services = append(services, sm)
							}
						}
					}
					if len(types) > 0 {
						pm.Set("service_type", types)
					}
					if ver == Version10 && len(services) > 0 {
						pm.Set("services", services)
					}
				}
				if ex.IntInfo {
					// intinfo excludes strip these from the protocol block
				}
				key := "ipv4"
				if proto == 6 {
					key = "ipv6"
				}
				vm.Set(key, pm)
			}
			vlanList = append(vlanList, vm)
		}
		conn.Set("vlan_list", vlanList)
		connections = append(connections, conn)
	}
	if ex.Switch {
		for _, c := range connections {
			if cm, ok := c.(*OrderedMap); ok {
				cm.Delete("if_list")
			}
		}
	}
	if ex.Member {
		// "member" excludes the member_list entirely — handled by caller.
	}
	return connections
}

func routerDaemon(r *models.Router) string {
	switch r.SoftwareID() {
	case models.RouterSoftwareBird:
		return "Bird"
	case models.RouterSoftwareBird2:
		return "Bird v2"
	case models.RouterSoftwareBird3:
		return "Bird v3"
	case models.RouterSoftwareQuagga:
		return "Quagga"
	case models.RouterSoftwareFRRouting:
		return "FRRouting"
	case models.RouterSoftwareOpenBGPD:
		return "OpenBGPd"
	case models.RouterSoftwareCisco:
		return "Cisco IOS"
	}
	return ""
}

// jsonMarshal is encoding/json without HTML escaping (Laravel's default
// for json_encode without JSON_HEX_TAG).
func jsonMarshal(v any) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(strings.TrimRight(buf.String(), "\n")), nil
}

func isURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func parsePipeList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, "|") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parsePipeInts(s string) map[int64]bool {
	out := map[int64]bool{}
	for _, p := range parsePipeList(s) {
		if n, err := strconv.ParseInt(p, 10, 64); err == nil {
			out[n] = true
		}
	}
	return out
}
