// Package routercfg renders route server / collector / AS112 daemon
// configurations from the database (IXP\Tasks\Router\ConfigurationGenerator
// plus the resources/views/api/v4/router templates).
package routercfg

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"

	"ixpm/internal/config"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// IrrdbSource supplies AS-SET / prefix data for templates (the PHP
// templates call IrrdbAggregator per neighbour).
type IrrdbSource struct {
	ASNs     func(ctx context.Context, custID int64, protocol int) ([]string, error)
	Prefixes func(ctx context.Context, custID int64, protocol int) ([]string, error)
}

// FiltersSource supplies UI-configured route server filters for a customer.
type FiltersSource func(ctx context.Context, custID int64, vlanID *int64, protocol *int64) ([]models.RouteServerFilterProd, error)

// Generator renders one router's configuration.
type Generator struct {
	Cfg     *config.Config
	St      *store.Store
	Router  *models.Router
	Vlan    *models.Vlan
	Ints    []store.SanitisedVLI
	Irrdb   IrrdbSource
	Filters FiltersSource
	Env     string // app.env
	// NoTransitASNs maps asn => description.
	NoTransitASNs map[int64]string
	// SkinOverrides lets operators override per-AS snippets (skinning):
	// "f_import_as65000" / "f_export_as65000".
	SkinOverrides map[string]string
	// birdV1 is set while rendering a bird v1 template (per-VLI filters).
	birdV1 bool
	// y2025 selects the bird2-2025 template variants.
	y2025 bool
	// variant is one of server/collector/as112 + "1"/"2".
	variant string
}

// New builds a generator for a router.
func New(cfg *config.Config, st *store.Store, irrdb IrrdbSource, filters FiltersSource) *Generator {
	return &Generator{Cfg: cfg, St: st, Irrdb: irrdb, Filters: filters, NoTransitASNs: map[int64]string{}}
}

// Load populates Vlan and Ints for the router.
func (g *Generator) Load(ctx context.Context, rt *models.Router) error {
	g.Router = rt
	v, err := g.St.Interfaces.VlanByID(ctx, rt.VlanID)
	if err != nil {
		return err
	}
	g.Vlan = v
	proto := int(rt.Protocol)
	target := int(rt.Type)
	ints, err := g.St.Interfaces.SanitiseVlanInterfaces(ctx, rt.VlanID, proto, target, rt.Quarantine, int64(g.Cfg.IXP.IRRDB.DefaultMaxPrefixes), int64(g.Cfg.IXP.IRRDB.DefaultMaxPrefixesV6))
	if err != nil {
		return err
	}
	g.Ints = ints
	return nil
}

// Render returns the configuration for the router's template.
func (g *Generator) Render(ctx context.Context, rt *models.Router) (string, error) {
	g.y2025 = strings.Contains(rt.Template, "2025")
	if g.Router == nil || g.Router.ID != rt.ID {
		if err := g.Load(ctx, rt); err != nil {
			return "", err
		}
	}
	g.NoTransitASNs = g.transitASNs()
	name := g.Router.Template
	g.birdV1 = strings.Contains(name, "/bird/")
	g.variant = "server"
	if strings.Contains(name, "collector/") {
		g.variant = "collector"
	} else if strings.Contains(name, "as112/") {
		g.variant = "as112"
	}
	if strings.Contains(name, "/bird2") {
		g.variant += "2"
	} else {
		g.variant += "1"
	}
	data := g.templateData(ctx)
	data["CommunityDefs"] = communityDefinitions(asnDefFor(name), false, strings.Contains(name, "collector/"))
	switch {
	case strings.Contains(name, "server/bird2"):
		return g.render(ctx, data, serverBird2)
	case strings.Contains(name, "server/bird/"):
		return g.render(ctx, data, serverBird1)
	case strings.Contains(name, "collector/bird2"):
		return g.render(ctx, data, collectorBird2)
	case strings.Contains(name, "collector/bird/"):
		return g.render(ctx, data, collectorBird1)
	case strings.Contains(name, "as112/bird2"):
		return g.render(ctx, data, as112Bird2)
	case strings.Contains(name, "as112/bird/"):
		return g.render(ctx, data, as112Bird1)
	}
	return "", fmt.Errorf("router: unsupported template %q", name)
}

// defaultTransitASNs are the known transit networks blocked by default
// (filter-transit-networks.foil.php).
var defaultTransitASNs = []struct {
	ASN  int64
	Desc string
}{
	{174, "Cogent"}, {701, "UUNET"}, {1299, "Telia"}, {2914, "NTT Communications"}, {3257, "GTT Backbone"},
	{3320, "Deutsche Telekom AG (DTAG)"}, {3356, "Level3"}, {3491, "PCCW"}, {4134, "Chinanet"}, {5511, "Orange opentransit"},
	{6453, "Tata Communications"}, {6461, "Zayo Bandwidth"}, {6762, "Seabone / Telecom Italia"}, {6830, "Liberty Global"}, {7018, "AT&T"},
}

// transitASNs builds the ordered ASN → description list applying the
// .env exclusions and override exactly as the PHP template does.
func (g *Generator) transitASNs() map[int64]string {
	out := map[int64]string{}
	order := []int64{}
	for _, t := range defaultTransitASNs {
		out[t.ASN] = t.Desc
		order = append(order, t.ASN)
	}
	for _, ex := range g.Cfg.IXP.NoTransitASNs.Exclude {
		var n int64
		if _, err := fmt.Sscanf(ex, "%d", &n); err == nil {
			if _, ok := out[n]; ok {
				delete(out, n)
			}
		}
	}
	if g.Cfg.IXP.NoTransitASNs.Set {
		out = map[int64]string{}
		for _, o := range g.Cfg.IXP.NoTransitASNs.Override {
			var n int64
			if _, err := fmt.Sscanf(o, "%d", &n); err == nil {
				out[n] = "Override from .env file"
			}
		}
	}
	return out
}

// UI filters for a neighbour's customer (enabled, matching vlan/protocol or null).
func (g *Generator) uiFilters(ctx context.Context, cid int64, vlanID int64, protocol int) []models.RouteServerFilterProd {
	if g.Filters == nil {
		return nil
	}
	v, p := vlanID, int64(protocol)
	f, _ := g.Filters(ctx, cid, &v, &p)
	out := f[:0]
	for _, x := range f {
		if !x.Enabled {
			continue
		}
		out = append(out, x)
	}
	return out
}

func (g *Generator) render(ctx context.Context, data map[string]any, body string) (string, error) {
	t := template.New("cfg").Funcs(template.FuncMap{
		"transitList": func(list []transitASN) string {
			parts := make([]string, len(list))
			for i, x := range list {
				parts[i] = fmt.Sprint(x.ASN)
			}
			return strings.Join(parts, ", ")
		},
	})
	template.Must(t.Parse(body))
	var buf strings.Builder
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	out := buf.String()
	// Collapse runs of blank lines (templates emit whitespace around
	// conditionals) and strip trailing spaces.
	lines := strings.Split(out, "\n")
	cleaned := make([]string, 0, len(lines))
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		cleaned = append(cleaned, l)
	}
	return strings.TrimLeft(strings.Join(cleaned, "\n"), "\n"), nil
}

func (g *Generator) minSubnet(proto int) int {
	if proto == 6 {
		return 48
	}
	return 24
}

type tmplRouter struct {
	ASN         int
	PeeringIP   string
	RouterID    string
	Protocol    int
	IPProto     string // ipv4 | ipv6
	RPKI        bool
	BgpLC       bool
	SkipMD5     bool
	RFC1997Pass bool
	Handle      string
	Quarantine  bool
}

type tmplVlan struct {
	ID     int64
	Number int64
	Name   string
}

type transitASN struct {
	ASN  int64
	Desc string
}

// tmplInt is a neighbour flattened for the templates.
type tmplInt struct {
	Autsys              int64
	CID                 int64
	CName               string
	CShortname          string
	AbrevCName          string
	PeeringMacro        string
	Vid                 int64
	Vtag                int64
	Vname               string
	Viid                int64
	Vliid               int64
	FVliid              string
	Address             string
	Bgpmd5secret        any
	AS112Client         bool
	RSClient            bool
	BusyHost            bool
	IrrdbFilter         bool
	RSMoreSpecifics     bool
	CanPing             bool
	MaxPrefixes         int64
	AllPeeringIPs       []string
	AllPeeringIPsJoined string
	Protocol            int
	VlanID              int64
	IsRouteServer       bool
	FirstForASN         bool
	// Pre-rendered snippets.
	UIImport   string
	UIExport   string
	SkinExport string
	AllASNs    string
	AllNet     string
	AllASNsV1  string
	AllNetV1   string
	// Collector rendering helpers.
	CollectorAllASNs      string // softwrapped AS-SET when RS client + IRRDB filtered, else ""
	CollectorAllASNsShort string // "[ autsys ]" form when the AS-SET is empty
	CollectorAllNet       string
	HasASNs               bool
}

func (g *Generator) templateData(ctx context.Context) map[string]any {
	rt := tmplRouter{
		ASN: int(g.Router.ASN.Or(0)), PeeringIP: g.Router.PeeringIP, RouterID: g.Router.RouterID, Protocol: int(g.Router.Protocol),
		IPProto: "ipv4", RPKI: g.Router.RPKI, BgpLC: g.Router.BgpLC, SkipMD5: g.Router.SkipMD5, RFC1997Pass: g.Router.RFC1997Passthru,
		Handle: g.Router.Handle, Quarantine: g.Router.Quarantine,
	}
	if g.Router.Protocol == 6 {
		rt.IPProto = "ipv6"
	}
	vlan := tmplVlan{}
	if g.Vlan != nil {
		vlan = tmplVlan{ID: g.Vlan.ID, Number: g.Vlan.Number.Int64, Name: g.Vlan.Name.String}
	}
	transit := []transitASN{}
	for a := range g.NoTransitASNs {
		transit = append(transit, transitASN{ASN: a, Desc: g.NoTransitASNs[a]})
	}
	sort.Slice(transit, func(i, j int) bool { return transit[i].ASN < transit[j].ASN })

	proto := int(g.Router.Protocol)
	seenASN := map[int64]bool{}
	ints := make([]tmplInt, 0, len(g.Ints))
	for _, x := range g.Ints {
		if x.Autsys == int64(rt.ASN) {
			continue
		}
		first := !seenASN[x.Autsys]
		seenASN[x.Autsys] = true
		ti := tmplInt{
			Autsys: x.Autsys, CID: x.CID, CName: x.CName, CShortname: x.CShortname, AbrevCName: x.AbrevCName, PeeringMacro: x.PeeringMacro,
			Vid: x.Vid, Vtag: x.Vtag, Vname: x.Vname, Viid: x.Viid, Vliid: x.Vliid, FVliid: x.FVliid, Address: x.Address,
			Bgpmd5secret: x.Bgpmd5secret, AS112Client: x.AS112Client, RSClient: x.RSClient, BusyHost: x.BusyHost, IrrdbFilter: x.IrrdbFilter,
			RSMoreSpecifics: x.RSMoreSpecifics, CanPing: x.CanPing, MaxPrefixes: x.MaxPrefixes, AllPeeringIPs: x.AllPeeringIPs,
			AllPeeringIPsJoined: strings.Join(x.AllPeeringIPs, ", "), Protocol: proto, VlanID: x.VlanID, IsRouteServer: x.IsRouteServer,
			FirstForASN: first,
		}
		if first {
			ti.UIImport = g.renderUIImport(ctx, x.CID, x.VlanID)
			ti.UIExport = g.renderUIExport(ctx, x.CID, x.VlanID)
			if g.SkinOverrides != nil {
				ti.SkinExport = g.SkinOverrides[fmt.Sprintf("f_export_as%d", x.Autsys)]
			}
		}
		if first || g.birdV1 {
			// IRRDB AS-SET: bird2 uses the 14/7 softwrap, bird v1 uses 16/0.
			ti.AllASNs = fmt.Sprint(x.Autsys)
			ti.AllASNsV1 = fmt.Sprint(x.Autsys)
			ti.HasASNs = false
			if x.IrrdbFilter && g.Irrdb.ASNs != nil {
				asns, _ := g.Irrdb.ASNs(ctx, x.CID, proto)
				ti.HasASNs = len(asns) > 0
				if len(asns) > 0 {
					ti.AllASNs = softwrap(asns, 10, ", ", ",", 14, 7, "")
					ti.AllASNsV1 = softwrap(asns, 10, ", ", ",", 16, 0, "")
					if g.y2025 {
						// bird2-2025 collector closes the list on the last line.
						ti.CollectorAllASNs = softwrap(asns, 10, ", ", ",", 14, 7, "    ];")
					}
				}
			}
			// IRRDB prefix set (empty → "deny all" branch).
			ti.AllNet = ""
			ti.AllNetV1 = ""
			if x.IrrdbFilter && g.Irrdb.Prefixes != nil {
				prefixes, _ := g.Irrdb.Prefixes(ctx, x.CID, proto)
				if len(prefixes) > 0 {
					if x.RSMoreSpecifics {
						prefixes = prefixExactToLessSpecific(prefixes, proto, g.minSubnet(proto))
					}
					pad := 26
					if proto == 6 {
						pad = 36
					}
					ti.AllNet = softwrap(prefixes, 4, ", ", ",", 15, pad, "")
					ti.AllNetV1 = strings.Join(prefixes, ", ")
					if g.y2025 {
						ti.CollectorAllNet = softwrap(prefixes, 4, ", ", ",", 15, pad, "    ];")
					}
				}
			}
		}
		if x.RSClient && x.IrrdbFilter {
			if ti.CollectorAllASNs == "" {
				if ti.HasASNs {
					ti.CollectorAllASNs = ti.AllASNs
				} else {
					ti.CollectorAllASNsShort = fmt.Sprint(x.Autsys)
				}
			}
			if ti.CollectorAllNet == "" {
				ti.CollectorAllNet = ti.AllNet
			}
		}
		ints = append(ints, ti)
	}

	rpkiTrusted := g.Router.RPKI && g.Cfg.IXP.RPKI.RTR1.Host != ""
	rpkiMissing := "# RPKI is enabled but not RPKI routers configured in your .env file."
	if g.variant == "collector2" {
		// The collector's rpki.foil.php nests this comment two levels deep.
		rpkiMissing = "        # RPKI is enabled but no RPKI routers configured in your .env file."
	}
	minLen := 24
	if proto == 6 {
		minLen = 48
	}
	return map[string]any{
		"Router": rt, "Vlan": vlan, "Ints": ints, "Handle": g.Router.Handle, "Ipproto": rt.IPProto,
		"Transit": transit, "Generated": time.Now().UTC().Format("2006-01-02 15:04:05"), "Env": g.Env,
		"RPKITrusted": rpkiTrusted, "RPKIHost1": g.Cfg.IXP.RPKI.RTR1.Host, "RPKIPort1": g.Cfg.IXP.RPKI.RTR1.Port,
		"RPKIHost2": g.Cfg.IXP.RPKI.RTR2.Host, "RPKIPort2": g.Cfg.IXP.RPKI.RTR2.Port,
		"AvoidMartians": g.martians(proto == 6, minLen),
		"Y2025":         g.y2025,
		"RPKIMin1":      g.Cfg.IXP.RPKI.RTR1.MinVersion, "RPKIMax1": g.Cfg.IXP.RPKI.RTR1.MaxVersion,
		"RPKIMin2": g.Cfg.IXP.RPKI.RTR2.MinVersion, "RPKIMax2": g.Cfg.IXP.RPKI.RTR2.MaxVersion,
		"MinLenPlus1":        minLenPlus1(minLen, proto),
		"MartiansAS112":      martiansAS112(proto == 6, minLen),
		"MartiansCollector":  martiansCollectorFunctions(proto == 6, minLen),
		"ImportPreExtra":     importPreExtra,
		"RPKIMissingComment": rpkiMissing,
	}
}

// martians returns the avoid_martians block for the template variant.
func (g *Generator) martians(v6 bool, minLen int) string {
	if g.y2025 {
		switch g.variant {
		case "server2":
			return avoidMartians2025(v6, false)
		case "collector2":
			return avoidMartians2025(v6, true)
		}
	}
	switch g.variant {
	case "server1":
		return avoidMartiansV1(v6, minLen)
	case "collector1":
		return martiansCollectorV1(v6, minLen)
	case "as1122":
		return "" // rendered inline via MartiansAS112
	case "as1121":
		return "" // rendered inline via MartiansCollector
	default:
		if g.variant == "collector2" {
			// collector/bird2/header.foil.php indents the list one level less
			// than the route server template.
			return collectorIndent(avoidMartians(v6, false, minLen))
		}
		return avoidMartians(v6, false, minLen)
	}
}

// collectorIndent re-indents the route server's avoid_martians() block to the
// 4-space steps used by collector/bird2/header.foil.php (lines indented 16+
// lose 8 spaces, other indented lines lose 4).
func collectorIndent(block string) string {
	lines := strings.Split(block, "\n")
	for i, l := range lines {
		n := len(l) - len(strings.TrimLeft(l, " "))
		switch {
		case n >= 16:
			lines[i] = l[n-8:]
		case n >= 4:
			lines[i] = l[n-4:]
		}
	}
	return strings.Join(lines, "\n")
}

// asnDefFor returns the define name used in community definitions.
func asnDefFor(template string) string {
	if strings.Contains(template, "server/") {
		return "routeserverasn"
	}
	return "routerasn"
}

// martiansCollectorFunctions renders avoid_martians_v4()/v6() (the bird v1
// AS112 header calls avoid_martians_<proto>() from its own f_import_policy).
func martiansCollectorFunctions(v6 bool, minLen int) string {
	n := minLen + 1
	if v6 {
		if minLen >= 128 {
			n = 128
		}
		return `function avoid_martians_v6()
prefix set martiansv6;
{
        # This list of martians is obtained from the IANA IPv6
        # Special-Purpose Address Registry:
        # http://www.iana.org/assignments/iana-ipv6-special-registry
` + strings.Replace(martiansCollector6, "{n,128}", "{"+itoa(n)+",128}", 1) + `
        # Avoid RFC1918 and similar networks
        if net ~ martiansv6 then
                return false;
        return true;
}
`
	}
	if minLen >= 32 {
		n = 32
	}
	return `function avoid_martians_v4()
prefix set martiansv4;
{
        # This list of martians is obtained from the IANA IPv4
        # Special-Purpose Address Registry:
        # http://www.iana.org/assignments/iana-ipv4-special-registry
` + strings.Replace(martiansCollector4, "__MINLEN__", itoa(n), 1) + `
        # Avoid RFC1918 and similar networks
        if net ~ martiansv4 then
                return false;
        return true;
}
`
}

func minLenPlus1(minLen, proto int) int {
	max := 32
	if proto == 6 {
		max = 128
	}
	if minLen >= max {
		return max
	}
	return minLen + 1
}

// renderUIImport mirrors f_ui_import.foil.php.
func (g *Generator) renderUIImport(ctx context.Context, cid, vlanID int64) string {
	filters := g.uiFilters(ctx, cid, vlanID, int(g.Router.Protocol))
	if len(filters) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n    ########################################################################################\n    ########################################################################################\n    #\n    # UI Based Filtering (import rules) - **WHAT THE RS IS LEARNING FROM THE MEMBER**\n    #\n    ########################################################################################\n    ########################################################################################\n")
	for _, f := range filters {
		if !f.Enabled {
			continue
		}
		var peer *models.Customer
		if f.PeerID.Valid {
			peer, _ = g.St.Customers.GetByID(ctx, f.PeerID.Int64)
		}
		indent := "    "
		sb.WriteString("\n\n")
		if f.AdvertisedPrefix.String != "" {
			sb.WriteString(indent + "if ( net = " + f.AdvertisedPrefix.String + " ) then {\n")
			indent += "    "
		}
		peerASN := "0"
		peerName := "all"
		if peer != nil {
			peerASN = fmt.Sprint(peer.ASN())
			peerName = peer.AbbreviatedName.String
		}
		switch f.ActionAdvertise.String {
		case models.RSFilterNoAdvertise:
			sb.WriteString(indent + "# NO_ADVERTISE to " + peerName + "\n")
			sb.WriteString(indent + "bgp_large_community.add( (routeserverasn,0," + peerASN + ") );\n")
		case models.RSFilterPrependOnce:
			sb.WriteString(indent + "# PREPEND_ONCE to " + peerName + "\n")
			sb.WriteString(indent + "bgp_large_community.add( (routeserverasn,101," + peerASN + ") );\n")
		case models.RSFilterPrependTwice:
			sb.WriteString(indent + "# PREPEND_TWICE to " + peerName + "\n")
			sb.WriteString(indent + "bgp_large_community.add( (routeserverasn,102," + peerASN + ") );\n")
		case models.RSFilterPrependThrice:
			sb.WriteString(indent + "# PREPEND_THRICE to " + peerName + "\n")
			sb.WriteString(indent + "bgp_large_community.add( (routeserverasn,103," + peerASN + ") );\n")
		}
		if f.AdvertisedPrefix.String != "" {
			indent = strings.TrimSuffix(indent, "    ")
			sb.WriteString(indent + "}\n")
		}
	}
	sb.WriteString("\n    ########################################################################################\n    # End UI Based Filtering - import rules\n    ########################################################################################\n")
	return sb.String()
}

// renderUIExport mirrors f_ui_export.foil.php.
func (g *Generator) renderUIExport(ctx context.Context, cid, vlanID int64) string {
	filters := g.uiFilters(ctx, cid, vlanID, int(g.Router.Protocol))
	if len(filters) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n    ############################################################################################\n    ############################################################################################\n    #\n    # UI Based Filtering (export rules) - **THIRD PARTY ROUTES THE RS IS SENDING TO THE MEMBER**\n    #\n    ############################################################################################\n    ############################################################################################\n")
	for _, f := range filters {
		if !f.Enabled {
			continue
		}
		indent := "    "
		sb.WriteString("\n\n")
		if f.PeerID.Valid {
			indent += "    "
			peer, _ := g.St.Customers.GetByID(ctx, f.PeerID.Int64)
			asn := int64(0)
			if peer != nil {
				asn = peer.ASN()
			}
			sb.WriteString("    if ( bgp_path.first = " + fmt.Sprint(asn) + " ) then {\n")
		}
		if f.ReceivedPrefix.String != "" {
			sb.WriteString(indent + "if ( net = " + f.ReceivedPrefix.String + " ) then {\n")
			indent += "    "
		}
		switch f.ActionReceive.String {
		case models.RSFilterAsIs:
			sb.WriteString(indent + "# AS_IS - a no-op but we accept here as 'first rule matches'\n")
			sb.WriteString(indent + "accept;\n")
		case models.RSFilterNoAdvertise:
			sb.WriteString(indent + "# NO_ADVERTISE - do not advertise this to the route server client\n")
			sb.WriteString(indent + "reject;\n")
		case models.RSFilterPrependThrice:
			sb.WriteString(indent + "# PREPEND_THRICE\n")
			for i := 0; i < 3; i++ {
				sb.WriteString(indent + "bgp_path.prepend( bgp_path.first );\n")
			}
		case models.RSFilterPrependTwice:
			sb.WriteString(indent + "# PREPEND_TWICE\n")
			for i := 0; i < 2; i++ {
				sb.WriteString(indent + "bgp_path.prepend( bgp_path.first );\n")
			}
		case models.RSFilterPrependOnce:
			sb.WriteString(indent + "# PREPEND_ONCE\n")
			sb.WriteString(indent + "bgp_path.prepend( bgp_path.first );\n")
		}
		if f.ReceivedPrefix.String != "" {
			indent = strings.TrimSuffix(indent, "    ")
			sb.WriteString(indent + "}\n")
		}
		if f.PeerID.Valid {
			indent = strings.TrimSuffix(indent, "    ")
			sb.WriteString(indent + "}\n")
		}
	}
	sb.WriteString("\n    ########################################################################################\n    # End UI Based Filtering - export rules\n    ########################################################################################\n")
	return sb.String()
}

// softwrap mirrors IXP\Foil\Extensions\IXP::softwrap(): items are joined
// with elementSeparator (right padded to pad chars); every perline-th item
// (except the last) is followed by lineEnding, a newline and indent spaces.
func softwrap(items []string, perline int, elementSeparator, lineEnding string, indent, pad int, terminator string) string {
	cnt := len(items)
	if cnt == 0 {
		return terminator
	}
	var sb strings.Builder
	for i, d := range items {
		switch {
		case i == 0 && cnt > 1 && perline == 1:
			sb.WriteString(d + lineEnding + "\n" + strings.Repeat(" ", indent))
		case (i+1) != cnt && (i+1)%perline != 0:
			tok := d + elementSeparator
			if pad > len(tok) {
				tok += strings.Repeat(" ", pad-len(tok))
			}
			sb.WriteString(tok)
		case i > 0 && (i+1) != cnt && (i+1)%perline == 0:
			sb.WriteString(d + lineEnding + "\n" + strings.Repeat(" ", indent))
		default:
			sb.WriteString(d)
		}
	}
	if strings.Contains(sb.String(), "\n") && terminator != "" {
		sb.WriteString("\n")
	}
	sb.WriteString(terminator)
	return sb.String()
}

// prefixExactToLessSpecific mirrors Bird::prefixExactToLessSpecific():
// prefixes longer than max are dropped; shorter ones become net/mask{mask,max};
// equal ones are unchanged.
func prefixExactToLessSpecific(prefixes []string, proto, max int) []string {
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		slash := strings.LastIndex(p, "/")
		if slash < 0 {
			continue
		}
		mask, err := strconv.Atoi(p[slash+1:])
		if err != nil {
			continue
		}
		if mask > max {
			continue
		}
		if mask != max {
			out = append(out, fmt.Sprintf("%s/%d{%d,%d}", p[:slash], mask, mask, max))
		} else {
			out = append(out, p)
		}
	}
	return out
}
