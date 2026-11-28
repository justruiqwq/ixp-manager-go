package api

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
	"ixpm/internal/services/ixf"
	"ixpm/internal/store"
)

// Provisioner YamlController: all GET /admin/api/v4/provisioner/... in
// yaml or json format.

// ProvLayer2ForSwitch is GET .../provisioner/layer2interfaces/switch/{switch}.{outformat}
func (h *Handler) ProvLayer2ForSwitch(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "switch"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.provisioner(w, r, map[string]any{"layer2interfaces": h.switchLayer2Interfaces(r, s)})
}

// ProvLayer2ForSwitchByName is GET .../layer2interfaces/switch-name/{switchname}.{outformat}
func (h *Handler) ProvLayer2ForSwitchByName(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByName(r.Context(), urlParam(r, "switchname"))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "Unknown switch")
		return
	}
	h.provisioner(w, r, map[string]any{"layer2interfaces": h.switchLayer2Interfaces(r, s)})
}

// ProvVlansForSwitch is GET .../vlans/switch-id/{switch}.{outformat}
func (h *Handler) ProvVlansForSwitch(w http.ResponseWriter, r *http.Request) {
	vlans, err := h.App.Store.Interfaces.VlansForSwitch(r.Context(), paramInt(r, "switch"))
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.provisioner(w, r, map[string]any{"vlans": vlans})
}

// ProvVlansForSwitchByName is GET .../vlans/switch-name/{switchname}.{outformat}
func (h *Handler) ProvVlansForSwitchByName(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByName(r.Context(), urlParam(r, "switchname"))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "Unknown switch")
		return
	}
	vlans, err := h.App.Store.Interfaces.VlansForSwitch(r.Context(), s.ID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.provisioner(w, r, map[string]any{"vlans": vlans})
}

// ProvLayer3ForSwitch is GET .../layer3interfaces/switch-id/{switch}.{outformat}
func (h *Handler) ProvLayer3ForSwitch(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "switch"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.provisioner(w, r, map[string]any{"layer3interfaces": h.layer3Interfaces(r, s)})
}

// ProvLayer3ForSwitchByName is GET .../layer3interfaces/switch-name/{switchname}.{outformat}
func (h *Handler) ProvLayer3ForSwitchByName(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByName(r.Context(), urlParam(r, "switchname"))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "Unknown switch")
		return
	}
	h.provisioner(w, r, map[string]any{"layer3interfaces": h.layer3Interfaces(r, s)})
}

// ProvSwitchList is GET .../switch/list.{outformat}
func (h *Handler) ProvSwitchList(w http.ResponseWriter, r *http.Request) {
	list, err := h.App.Store.Switches.SwitchList(r.Context())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.provisioner(w, r, map[string]any{"switches": list})
}

// ProvSwitchShow is GET .../switch/switch-id/{switch}.{outformat}
func (h *Handler) ProvSwitchShow(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "switch"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.provisioner(w, r, map[string]any{"switch": switchMap(s)})
}

// ProvSwitchShowByName is GET .../switch/switch-name/{switchname}.{outformat}
func (h *Handler) ProvSwitchShowByName(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByName(r.Context(), urlParam(r, "switchname"))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "Unknown switch")
		return
	}
	h.provisioner(w, r, map[string]any{"switch": switchMap(s)})
}

// ProvBGPForSwitch is GET .../routing/switch-id/{switch}.{outformat}
func (h *Handler) ProvBGPForSwitch(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByID(r.Context(), paramInt(r, "switch"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	h.provisioner(w, r, map[string]any{"bgp": h.bgpForSwitch(r, s)})
}

// ProvBGPForSwitchByName is GET .../routing/switch-name/{switchname}.{outformat}
func (h *Handler) ProvBGPForSwitchByName(w http.ResponseWriter, r *http.Request) {
	s, err := h.App.Store.Switches.SwitchByName(r.Context(), urlParam(r, "switchname"))
	if err != nil {
		app.JSONAbort(w, r, http.StatusNotFound, "Unknown switch")
		return
	}
	h.provisioner(w, r, map[string]any{"bgp": h.bgpForSwitch(r, s)})
}

// ProvCoreBundleList is GET .../corebundle/list.{outformat}
func (h *Handler) ProvCoreBundleList(w http.ResponseWriter, r *http.Request) {
	cbs, err := h.App.Store.Routing.CoreBundlesAll(r.Context())
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := []map[string]any{}
	for _, cb := range cbs {
		links, _ := h.App.Store.Routing.CoreLinksForBundle(r.Context(), cb.ID, h.App.Store.Interfaces)
		var sideA, sideB string
		var linkIDs []int64
		var bandwidth int64
		for _, l := range links {
			linkIDs = append(linkIDs, l.ID)
			if l.SideA != nil && l.SideA.Switcher != nil {
				if sideA == "" {
					sideA = l.SideA.Switcher.Name.String
				}
				bandwidth += l.SideA.SpeedMbps() * 1000000
			}
			if l.SideB != nil && l.SideB.Switcher != nil && sideB == "" {
				sideB = l.SideB.Switcher.Name.String
			}
		}
		infra := int64(0)
		if len(links) > 0 && links[0].SideA != nil && links[0].SideA.Switcher != nil {
			infra = links[0].SideA.Switcher.Infrastructure.Int64
		}
		list = append(list, map[string]any{
			"id": cb.ID, "description": cb.Description, "graphtitle": cb.GraphTitle, "cost": cb.Cost.Int64, "preference": cb.Preference.Int64,
			"enabled": cb.Enabled, "type": cb.Type, "switchsidea": sideA, "switchsideb": sideB,
			"bandwidth": bandwidth, "prettybandwidth": prettyBandwidth(bandwidth), "infrastructure": infra, "corelinks": linkIDs,
		})
	}
	h.provisioner(w, r, map[string]any{"corebundles": list})
}

func (h *Handler) provisioner(w http.ResponseWriter, r *http.Request, v any) {
	app.Structured(w, urlParam(r, "outformat"), v)
}

// switchMap mirrors YamlController@showSwitch (keys omitted when empty).
func switchMap(s *models.Switcher) map[string]any {
	m := map[string]any{}
	put := func(k string, v any, empty bool) {
		if !empty {
			m[k] = v
		}
	}
	put("name", s.Name.String, s.Name.String == "")
	put("asn", s.ASN.Int64, !s.ASN.Valid)
	put("hostname", s.Hostname.String, s.Hostname.String == "")
	put("loopback_ip", s.LoopbackIP.String, s.LoopbackIP.String == "")
	put("loopback_name", s.LoopbackName.String, s.LoopbackName.String == "")
	put("ipv4addr", s.IPv4Addr.String, s.IPv4Addr.String == "")
	put("ipv6addr", s.IPv6Addr.String, s.IPv6Addr.String == "")
	put("model", s.Model.String, s.Model.String == "")
	put("active", s.Active.Bool, !s.Active.Valid)
	put("os", s.OS.String, s.OS.String == "")
	put("id", s.ID, false)
	if s.MgmtMACAddress.String != "" {
		put("macaddress", models.FormatMAC(s.MgmtMACAddress.String, ":"), false)
	}
	put("serial", s.SerialNumber.String, s.SerialNumber.String == "")
	if s.LastPolled.Valid {
		// Carbon serialises as ISO 8601 with an explicit offset (+00:00).
		m["lastpolled"] = s.LastPolled.Time.Format("2006-01-02T15:04:05-07:00")
	}
	put("osversion", s.OSVersion.String, s.OSVersion.String == "")
	put("snmpcommunity", s.SNMPPasswd.String, s.SNMPPasswd.String == "")
	return m
}

// layer3Interfaces mirrors YamlController@coreLinkForSwitch.
func (h *Handler) layer3Interfaces(r *http.Request, s *models.Switcher) []any {
	out := []any{}
	for _, side := range []string{"a", "b"} {
		links, _ := h.App.Store.Routing.Layer3LinksForSwitch(r.Context(), s.ID, side)
		for _, l := range links {
			subnet := l.Subnet
			if l.Type == models.CoreBundleTypeECMP {
				subnet = l.ClSubnet
			}
			addr := ""
			if subnet.Valid && subnet.String != "" {
				if a, err := netutil.LinkAddr(subnet.String, side, true); err == nil {
					addr = a
				}
			}
			e := ixf.NewMap()
			e.Set("ipv4", addr)
			e.Set("description", l.Description)
			e.Set("bfd", l.BFD)
			e.Set("speed", l.Speed.Int64)
			e.Set("name", l.SPName.String)
			e.Set("autoneg", l.Autoneg)
			e.Set("shutdown", !(l.CbEnabled && l.ClEnabled))
			out = append(out, e)
		}
	}
	if s.LoopbackIP.String != "" && s.LoopbackName.String != "" {
		e := ixf.NewMap()
		e.Set("description", "Loopback interface")
		e.Set("loopback", true)
		e.Set("ipv4", s.LoopbackIP.String+"/32")
		e.Set("name", s.LoopbackName.String)
		e.Set("shutdown", false)
		out = append(out, e)
	}
	return out
}

// bgpForSwitch mirrors YamlController@bgpForSwitch.
func (h *Handler) bgpForSwitch(r *http.Request, s *models.Switcher) map[string]any {
	flood, _ := h.App.Store.Routing.SwitchesWithLoopback(r.Context(), s.ID)
	if flood == nil {
		flood = []string{}
	}
	neighbours, _ := h.App.Store.Routing.CoreBundleNeighbors(r.Context(), s.ID)
	adjacent := map[string]any{}
	neighbors := map[string]any{}
	for _, bgp := range neighbours {
		side := "A"
		if bgp.SAid.Int64 == s.ID {
			side = "B"
		}
		subnet := bgp.CbSubnet.String
		if bgp.Type == models.CoreBundleTypeECMP {
			subnet = bgp.ClSubnet.String
		}
		ip, _ := netutil.LinkAddr(subnet, side, false)
		name, asn := bgp.SAname.String, bgp.SAasn
		if side == "B" {
			name, asn = bgp.SBname.String, bgp.SBasn
		}
		var asnVal any
		key := ""
		if asn.Valid {
			asnVal = asn.Int64
			key = fmt.Sprint(asn.Int64)
		}
		neighbors[ip] = map[string]any{"description": name, "remote_as": asnVal, "cost": bgp.Cost.Int64, "preference": bgp.Preference.Int64}
		adjacent[key] = map[string]any{"description": name, "asn": asnVal, "cost": bgp.Cost.Int64, "preference": bgp.Preference.Int64}
	}
	var routerid, localAs any
	if s.LoopbackIP.Valid {
		routerid = s.LoopbackIP.String
	}
	if s.ASN.Valid {
		localAs = s.ASN.Int64
	}
	return map[string]any{
		"floodlist": flood, "adjacentasns": adjacent, "routerid": routerid, "local_as": localAs,
		"out": map[string]any{"pg-ebgp-ipv4-ixp": map[string]any{"neighbors": neighbors}},
	}
}

// switchLayer2Interfaces mirrors SwitchConfigurationGenerator::generate().
func (h *Handler) switchLayer2Interfaces(r *http.Request, s *models.Switcher) []any {
	ports, err := h.App.Store.Switches.SwitchPorts(r.Context(), s.ID)
	if err != nil {
		return []any{}
	}
	out := []any{}
	visProcessed := map[int64]bool{}
	cbsProcessed := map[int64]bool{}
	for _, sp := range ports {
		pi, err := h.App.Store.Switches.PortPhysicalInterface(r.Context(), sp.ID)
		if err != nil || pi.IsAwaitingXConnect() {
			continue
		}
		if (sp.IsType(models.SwitchPortTypeUnset) || sp.IsType(models.SwitchPortTypePeering)) && !visProcessed[pi.VirtualInterfaceID.Int64] {
			out = append(out, h.processVirtualInterface(r, pi.VirtualInterfaceID.Int64)...)
			visProcessed[pi.VirtualInterfaceID.Int64] = true
		} else if sp.IsType(models.SwitchPortTypeCore) && !cbsProcessed[pi.VirtualInterfaceID.Int64] && pi.VirtualInterfaceID.Valid {
			out = append(out, h.processCoreBundleInterface(r, pi.ID)...)
			cbsProcessed[pi.VirtualInterfaceID.Int64] = true
		}
	}
	return out
}

// nullableInt renders a nullable int the way Eloquent does (null or int).
func nullableInt(v db.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// processVirtualInterface mirrors the PHP method of the same name.
func (h *Handler) processVirtualInterface(r *http.Request, viID int64) []any {
	vi, pis, vlis, ok := h.viGraph(r, viID)
	if !ok {
		return []any{}
	}
	p := ixf.NewMap()
	p.Set("type", "edge")
	p.Set("description", vi.AbbreviatedName)
	p.Set("dot1q", vi.Trunk.Bool)
	p.Set("virtualinterfaceid", vi.ID)
	p.Set("lagframing", vi.LagFraming)
	if vi.ChannelGroup.Valid {
		p.Set("lagindex", vi.ChannelGroup.Int64)
	}
	vlans := []any{}
	for i := range vlis {
		vli := &vlis[i]
		v := ixf.NewMap()
		v.Set("number", vli.Vlan.Number.Int64)
		v.Set("vlaninterfaceid", vli.ID)
		macs := []string{}
		for _, l2 := range vli.Layer2Addresses {
			macs = append(macs, models.FormatMAC(l2.MAC.String, ":"))
		}
		v.Set("macaddresses", macs)
		ipaddrs := ixf.NewMap()
		if vli.IPvXEnabled(4) && vli.IPv4Address != nil {
			ipaddrs.Set("ipv4", vli.IPv4Address.Address.String)
		}
		if vli.IPvXEnabled(6) && vli.IPv6Address != nil {
			ipaddrs.Set("ipv6", vli.IPv6Address.Address.String)
		}
		v.Set("ipaddresses", ipaddrs)
		vlans = append(vlans, v)
	}
	p.Set("vlans", vlans)
	if len(vlans) == 0 {
		return []any{}
	}
	if !vi.LagFraming {
		pi := &pis[0]
		p.Set("shutdown", !pi.IsConnectedOrQuarantine())
		p.Set("status", pi.APIStatus())
		if pi.SwitchPort != nil {
			p.Set("name", pi.SwitchPort.IfName.String)
		} else {
			p.Set("name", nil)
		}
		p.Set("speed", pi.Speed.Int64)
		p.Set("rate_limit", nullableInt(pi.RateLimit))
		p.Set("autoneg", pi.Autoneg)
		return []any{p}
	}
	ports := []any{}
	p.Set("name", vi.BundleName())
	p.Set("lagmaster", true)
	p.Set("fastlacp", vi.FastLacp)
	members := []string{}
	p.Set("shutdown", true)
	p.Set("status", models.APIStatesText[models.PIStatusNotConnected])
	lagQuarantine := true
	for i := range pis {
		pi := &pis[i]
		if pi.SwitchPort == nil {
			continue
		}
		members = append(members, pi.SwitchPort.IfName.String)
		if pi.IsConnectedOrQuarantine() {
			p.Set("shutdown", false)
		}
		if pi.IsConnected() {
			p.Set("status", pi.APIStatus())
		}
		if pi.StatusID() != models.PIStatusQuarantine {
			lagQuarantine = false
		}
	}
	p.Set("lagmembers", members)
	if lagQuarantine {
		p.Set("status", models.APIStatesText[models.PIStatusQuarantine])
	}
	ports = append(ports, p)
	// member interfaces (copy of p without lagmembers/fastlacp)
	for i := range pis {
		pi := &pis[i]
		if pi.SwitchPort == nil {
			continue
		}
		m := ixf.NewMap()
		for _, k := range p.Keys() {
			if k == "lagmembers" {
				continue
			}
			m.Set(k, p.Get(k))
		}
		m.Set("shutdown", !pi.IsConnectedOrQuarantine())
		m.Set("status", pi.APIStatus())
		m.Set("name", pi.SwitchPort.IfName.String)
		m.Set("lagmaster", false)
		m.Set("autoneg", pi.Autoneg)
		m.Set("speed", pi.Speed.Int64)
		m.Set("rate_limit", nullableInt(pi.RateLimit))
		ports = append(ports, m)
	}
	return ports
}

// processCoreBundleInterface mirrors the PHP method of the same name.
func (h *Handler) processCoreBundleInterface(r *http.Request, piID int64) []any {
	pi, err := h.App.Store.Switches.PortPhysicalInterfaceByID(r.Context(), piID)
	if err != nil || pi == nil || pi.SwitchPort == nil || !pi.VirtualInterfaceID.Valid {
		return []any{}
	}
	var ci models.CoreInterface
	if err := h.App.DB.GetContext(r.Context(), &ci, "SELECT * FROM coreinterfaces WHERE physical_interface_id = ? LIMIT 1", piID); err != nil {
		return []any{}
	}
	var cl models.CoreLink
	if err := h.App.DB.GetContext(r.Context(), &cl, "SELECT * FROM corelinks WHERE core_interface_sidea_id = ? OR core_interface_sideb_id = ? LIMIT 1", ci.ID, ci.ID); err != nil {
		return []any{}
	}
	cb, err := h.App.Store.Routing.CoreBundleByID(r.Context(), cl.CoreBundleID)
	if err != nil || !cb.IsType(models.CoreBundleTypeL2LAG) {
		return []any{}
	}
	side := "B"
	if cl.CoreInterfaceSideAID == ci.ID {
		side = "A"
	}
	vi, _, _, ok := h.viGraph(r, pi.VirtualInterfaceID.Int64)
	if !ok {
		return []any{}
	}
	p := ixf.NewMap()
	p.Set("type", "core")
	p.Set("description", cb.Description)
	p.Set("dot1q", vi.Trunk.Bool)
	p.Set("stp", cb.STP)
	p.Set("cost", nullableInt(cb.Cost))
	p.Set("preference", nullableInt(cb.Preference))
	p.Set("virtualinterfaceid", vi.ID)
	p.Set("corebundleid", cb.ID)
	p.Set("lagframing", vi.LagFraming)
	if vi.ChannelGroup.Valid {
		p.Set("lagindex", vi.ChannelGroup.Int64)
	}
	vlans := []any{}
	infraVlans, _ := h.App.Store.Interfaces.VlansForInfrastructure(r.Context(), pi.SwitchPort.Switcher.Infrastructure.Int64)
	for _, v := range infraVlans {
		vv := ixf.NewMap()
		vv.Set("number", v.Number.Int64)
		vv.Set("macaddresses", []string{})
		vlans = append(vlans, vv)
	}
	p.Set("vlans", vlans)
	if !vi.LagFraming {
		p.Set("shutdown", !pi.IsConnectedOrQuarantine())
		p.Set("name", pi.SwitchPort.IfName.String)
		p.Set("speed", pi.Speed.Int64)
		p.Set("autoneg", pi.Autoneg)
		return []any{p}
	}
	ports := []any{}
	p.Set("name", vi.BundleName())
	p.Set("lagmaster", true)
	p.Set("fastlacp", vi.FastLacp)
	members := []string{}
	p.Set("shutdown", true)
	// all core links of the bundle, same side
	links, _ := h.App.Store.Routing.CoreLinksForBundle(r.Context(), cb.ID, h.App.Store.Interfaces)
	for _, l := range links {
		var lp *store.PhysicalInterfaceFull
		if side == "A" {
			lp = l.SideA
		} else {
			lp = l.SideB
		}
		if lp == nil || lp.SwitchPort == nil {
			continue
		}
		members = append(members, lp.SwitchPort.IfName.String)
		if lp.IsConnectedOrQuarantine() {
			p.Set("shutdown", false)
		}
	}
	p.Set("lagmembers", members)
	if !cb.Enabled {
		p.Set("shutdown", true)
	}
	ports = append(ports, p)
	for _, l := range links {
		var lp *store.PhysicalInterfaceFull
		if side == "A" {
			lp = l.SideA
		} else {
			lp = l.SideB
		}
		if lp == nil || lp.SwitchPort == nil {
			continue
		}
		m := ixf.NewMap()
		for _, k := range p.Keys() {
			if k == "lagmembers" {
				continue
			}
			m.Set(k, p.Get(k))
		}
		m.Set("shutdown", !pi.IsConnectedOrQuarantine())
		m.Set("name", lp.SwitchPort.IfName.String)
		m.Set("lagmaster", false)
		m.Set("autoneg", lp.Autoneg)
		m.Set("speed", lp.Speed.Int64)
		ports = append(ports, m)
	}
	return ports
}

// viGraph loads a VI with its PIs (switch hierarchy) and VLIs.
func (h *Handler) viGraph(r *http.Request, viID int64) (*graphVI, []store.PhysicalInterfaceFull, []store.VlanInterfaceFull, bool) {
	return h.App.Store.Customers.VIGraph(r.Context(), viID)
}

// graphVI is the VI summary the provisioner templates need.
type graphVI = store.VIGraph

// prettyBandwidth mirrors YamlController: formats ["bits","K","M","G","T"].
func prettyBandwidth(bits int64) string {
	formats := []string{"bits", "K", "M", "G", "T"}
	speed := float64(bits)
	for i := 0; i < len(formats); i++ {
		if speed/1000.0 < 1.0 || i == len(formats)-1 {
			off := i
			if off > 4 {
				off = 4
			}
			return fmt.Sprintf("%d%s", int64(speed+0.5), formats[off])
		}
		speed /= 1000.0
	}
	return fmt.Sprintf("%d%s", int64(speed+0.5), formats[4])
}

var (
	_ = regexp.MustCompile
	_ = sort.Strings
	_ = strings.TrimSpace
)
