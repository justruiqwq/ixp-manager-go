package grapher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// httpFetcher fetches remote RRD files (injected so backends stay testable).
type httpFetcher func(ctx context.Context, url string) ([]byte, error)

// Config carries the grapher.backends.* settings.
type Config struct {
	DummyLogDir        string
	MRTGDBType         string // log | rrd
	MRTGWorkDir        string
	MRTGLogDir         string
	MRTGTrunks         map[string]TrunkDefinition
	MRTGSNMPPasswd     string
	SflowRoot          string
	SmokepingURL       string
	SmokepingOverrides map[string]string
	// CacheDir for remote RRD copies.
	CacheDir string
}

// TrunkDefinition mirrors config/grapher_trunks.php.
type TrunkDefinition struct {
	Title   string
	Ports   []string
	BitRate int64
	Stddev  int
}

// BuildBackends instantiates the configured backends in order.
func BuildBackends(names []string, cfg Config, fetch httpFetcher) ([]Backend, error) {
	var out []Backend
	for _, n := range names {
		switch n {
		case "dummy":
			out = append(out, &DummyBackend{LogDir: cfg.DummyLogDir})
		case "mrtg":
			out = append(out, &MRTGBackend{DBType: cfg.MRTGDBType, WorkDir: cfg.MRTGWorkDir, LogDir: cfg.MRTGLogDir, Trunks: cfg.MRTGTrunks, Fetch: fetch, CacheDir: cfg.CacheDir})
		case "sflow":
			out = append(out, &SflowBackend{Root: cfg.SflowRoot, Fetch: fetch, CacheDir: cfg.CacheDir})
		case "smokeping":
			out = append(out, &SmokepingBackend{URL: cfg.SmokepingURL, Overrides: cfg.SmokepingOverrides, Fetch: fetch})
		default:
			return nil, fmt.Errorf("grapher: unknown backend %q", n)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Dummy
// ---------------------------------------------------------------------------

// DummyBackend serves static dummy.{log,png} files.
type DummyBackend struct{ LogDir string }

// Name implements Backend.
func (d *DummyBackend) Name() string { return "dummy" }

// Supports implements Backend.
func (d *DummyBackend) Supports() map[string]Support {
	all := Support{Categories: Categories, Periods: Periods, Protocols: Protocols, Formats: Formats}
	s := map[string]Support{}
	for _, t := range []string{TypeIXP, TypeInfrastructure, TypeVlan, TypeTrunk, TypeSwitcher, TypePhysicalInterface, TypeVirtualInterface, TypeCustomer, TypeVlanInterface, TypeP2p, TypeMultiP2p} {
		s[t] = all
	}
	s[TypeLatency] = Support{Categories: Categories, Periods: LatencyPeriods, Protocols: ProtocolsReal, Formats: []string{FormatPNG}}
	return s
}

func (d *DummyBackend) path(g *Graph, kind string) string {
	suffix := ""
	if kind != FormatLog {
		suffix = "-" + g.Period
	}
	return fmt.Sprintf("%s/dummy%s.%s", d.LogDir, suffix, kind)
}

// Data implements Backend.
func (d *DummyBackend) Data(_ context.Context, g *Graph) ([]DataPoint, error) {
	rows, err := ParseMRTGLog(d.path(g, FormatLog))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	// Anchor the window to the last row (Dummy extends Mrtg).
	last := int64(rows[0][0])
	start := last - int64(g.PeriodSeconds())
	return WindowData(rows, start, last, g.Category == CategoryBits), nil
}

// PNG implements Backend.
func (d *DummyBackend) PNG(_ context.Context, g *Graph) ([]byte, error) {
	b, err := os.ReadFile(d.path(g, FormatPNG))
	if err != nil {
		return nil, fmt.Errorf("%w: could not open: %s", ErrFile, d.path(g, FormatPNG))
	}
	return b, nil
}

// ---------------------------------------------------------------------------
// MRTG
// ---------------------------------------------------------------------------

// MRTGBackend serves MRTG .log or .rrd files.
type MRTGBackend struct {
	DBType   string
	WorkDir  string
	LogDir   string
	Trunks   map[string]TrunkDefinition
	Fetch    httpFetcher
	CacheDir string
}

// Name implements Backend.
func (m *MRTGBackend) Name() string { return "mrtg" }

// Supports implements Backend.
func (m *MRTGBackend) Supports() map[string]Support {
	agg := Support{Categories: CategoriesBitsPkts, Periods: Periods, Protocols: []string{ProtocolAll}, Formats: m.formats()}
	aggCat := Support{Categories: Categories, Periods: Periods, Protocols: []string{ProtocolAll}, Formats: m.formats()}
	return map[string]Support{
		TypeIXP: agg, TypeInfrastructure: agg, TypeLocation: agg, TypeSwitcher: agg,
		TypeTrunk:      {Categories: []string{CategoryBits}, Periods: Periods, Protocols: []string{ProtocolAll}, Formats: m.formats()},
		TypeCoreBundle: aggCat, TypePhysicalInterface: aggCat, TypeVirtualInterface: aggCat, TypeCustomer: aggCat,
	}
}

func (m *MRTGBackend) formats() []string {
	if m.DBType == "rrd" {
		return Formats
	}
	return []string{FormatPNG, FormatLog, FormatJSON}
}

// ShardMemberDir mirrors Mrtg::shardMemberDir(): "%x/%05d".
func ShardMemberDir(id int64) string {
	return fmt.Sprintf("%x/%05d", id%16, id)
}

// DataPath mirrors Mrtg::resolveFilePath().
func (m *MRTGBackend) DataPath(g *Graph, kind string) (string, error) {
	periodSuffix := ""
	if kind != "rrd" && kind != "log" {
		periodSuffix = "-" + g.Period
	}
	dir := m.LogDir
	switch g.Type {
	case TypeIXP:
		return fmt.Sprintf("%s/ixp/ixp%03d-%s%s.%s", dir, 1, g.Category, periodSuffix, kind), nil
	case TypeInfrastructure:
		return fmt.Sprintf("%s/infras/%03d/ixp%03d-infra%03d-%s%s.%s", dir, g.InfrastructureID, 1, g.InfrastructureID, g.Category, periodSuffix, kind), nil
	case TypeLocation:
		return fmt.Sprintf("%s/locations/%03d/location-aggregate-%05d-%s%s.%s", dir, g.LocationID, g.LocationID, g.Category, periodSuffix, kind), nil
	case TypeSwitcher:
		return fmt.Sprintf("%s/switches/%03d/switch-aggregate-%05d-%s%s.%s", dir, g.SwitcherID, g.SwitcherID, g.Category, periodSuffix, kind), nil
	case TypeTrunk:
		return fmt.Sprintf("%s/trunks/%s%s.%s", dir, g.TrunkName, periodSuffix, kind), nil
	case TypeCoreBundle:
		return fmt.Sprintf("%s/corebundles/%05d/%s-%s%s.%s", dir, g.CoreBundleID, g.Identifier(), g.Category, periodSuffix, kind), nil
	case TypePhysicalInterface:
		return fmt.Sprintf("%s/members/%s/ints/%s-%s%s.%s", dir, ShardMemberDir(g.CustomerID), g.Identifier(), g.Category, periodSuffix, kind), nil
	case TypeVirtualInterface:
		return fmt.Sprintf("%s/members/%s/lags/%s-%s%s.%s", dir, ShardMemberDir(g.CustomerID), g.Identifier(), g.Category, periodSuffix, kind), nil
	case TypeCustomer:
		return fmt.Sprintf("%s/members/%s/%s-%s%s.%s", dir, ShardMemberDir(g.CustomerID), g.Identifier(), g.Category, periodSuffix, kind), nil
	}
	return "", ErrCannotBeProcessed
}

// Data implements Backend.
func (m *MRTGBackend) Data(ctx context.Context, g *Graph) ([]DataPoint, error) {
	if m.DBType == "rrd" {
		p, err := m.DataPath(g, "rrd")
		if err != nil {
			return nil, err
		}
		local, err := RRDFile(ctx, p, m.CacheDir, g.CacheKey("rrd"), m.fetch())
		if err != nil {
			return nil, err
		}
		start, end := PeriodWindow(g, time.Now())
		return RRDData(ctx, local, start, end, "ds0", "ds1", g.Category == CategoryBits)
	}
	p, err := m.DataPath(g, "log")
	if err != nil {
		return nil, err
	}
	rows, err := ParseMRTGLog(p)
	if err != nil {
		return nil, err
	}
	start, end := PeriodWindow(g, time.Now())
	return WindowData(rows, start, end, g.Category == CategoryBits), nil
}

func (m *MRTGBackend) fetch() httpFetcher {
	if m.Fetch != nil {
		return m.Fetch
	}
	return func(ctx context.Context, url string) ([]byte, error) {
		return os.ReadFile(url) // placeholder; real fetching is injected by the server
	}
}

// PNG implements Backend.
func (m *MRTGBackend) PNG(ctx context.Context, g *Graph) ([]byte, error) {
	if m.DBType == "rrd" {
		p, err := m.DataPath(g, "rrd")
		if err != nil {
			return nil, err
		}
		local, err := RRDFile(ctx, p, m.CacheDir, g.CacheKey("rrd"), m.fetch())
		if err != nil {
			return nil, err
		}
		start, end := PeriodWindow(g, time.Now())
		return RRDGraph(ctx, local, "ds0", "ds1", start, end, g.ResolveTitle(""), g.CategoryDesc(), g.Watermark, g.Category == CategoryBits, g.PeriodSeconds() > 2*86400)
	}
	p, err := m.DataPath(g, FormatPNG)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		// Placeholder image like the PHP backend.
		return nil, fmt.Errorf("%w: could not open: %s", ErrFile, p)
	}
	return b, nil
}

func (g *Graph) CategoryDesc() string { return CategoryDescs[g.Category] + " / second" }

// ---------------------------------------------------------------------------
// Sflow
// ---------------------------------------------------------------------------

// SflowBackend serves sFlow RRDs via rrdtool.
type SflowBackend struct {
	Root     string
	Fetch    httpFetcher
	CacheDir string
}

// Name implements Backend.
func (s *SflowBackend) Name() string { return "sflow" }

// Supports implements Backend.
func (s *SflowBackend) Supports() map[string]Support {
	base := Support{Categories: CategoriesBitsPkts, Periods: Periods, Protocols: ProtocolsReal, Formats: Formats}
	return map[string]Support{
		TypeVlan: base, TypeVlanInterface: base,
		TypeP2p:      {Categories: CategoriesBitsPkts, Periods: append(append([]string{}, Periods...), PeriodCustom), Protocols: ProtocolsReal, Formats: Formats},
		TypeMultiP2p: {Categories: CategoriesBitsPkts, Periods: append(append([]string{}, Periods...), PeriodCustom), Protocols: Protocols, Formats: []string{FormatPNG, FormatLog, FormatJSON}},
	}
}

// translateCategory maps bits → bytes for sFlow RRDs.
func translateCategory(c string) string {
	if c == CategoryBits {
		return "bytes"
	}
	return c
}

// FileName mirrors Sflow::resolveFileName().
func (s *SflowBackend) FileName(g *Graph) string {
	switch g.Type {
	case TypeVlan:
		return fmt.Sprintf("aggregate.%s.%s.vlan%05d.%s", g.Protocol, translateCategory(g.Category), g.VlanNumber, "rrd")
	case TypeVlanInterface:
		return fmt.Sprintf("individual.%s.%s.src-%05d.%s", g.Protocol, translateCategory(g.Category), g.VlanIntID, "rrd")
	case TypeP2p:
		return fmt.Sprintf("p2p.%s.%s.src-%05d.dst-%05d.%s", g.Protocol, translateCategory(g.Category), g.SrcVlanIntID, g.DstVlanIntID, "rrd")
	}
	return ""
}

// FilePath mirrors Sflow::resolveFilePath().
func (s *SflowBackend) FilePath(g *Graph) string {
	switch g.Type {
	case TypeVlan:
		return fmt.Sprintf("%s/%s/%s/aggregate/%s", s.Root, g.Protocol, translateCategory(g.Category), s.FileName(g))
	case TypeVlanInterface:
		return fmt.Sprintf("%s/%s/%s/individual/%s", s.Root, g.Protocol, translateCategory(g.Category), s.FileName(g))
	case TypeP2p:
		return fmt.Sprintf("%s/%s/%s/p2p/src-%05d/%s", s.Root, g.Protocol, translateCategory(g.Category), g.SrcVlanIntID, s.FileName(g))
	}
	return ""
}

// Data implements Backend.
func (s *SflowBackend) Data(ctx context.Context, g *Graph) ([]DataPoint, error) {
	p := s.FilePath(g)
	if p == "" {
		return nil, ErrCannotBeProcessed
	}
	local, err := RRDFile(ctx, p, s.CacheDir, g.CacheKey("rrd"), s.fetch())
	if err != nil {
		return nil, err
	}
	start, end := PeriodWindow(g, time.Now())
	return RRDData(ctx, local, start, end, "traffic_in", "traffic_out", g.Category == CategoryBits)
}

func (s *SflowBackend) fetch() httpFetcher {
	if s.Fetch != nil {
		return s.Fetch
	}
	return func(ctx context.Context, url string) ([]byte, error) { return os.ReadFile(url) }
}

// PNG implements Backend.
func (s *SflowBackend) PNG(ctx context.Context, g *Graph) ([]byte, error) {
	p := s.FilePath(g)
	if p == "" {
		return nil, ErrCannotBeProcessed
	}
	local, err := RRDFile(ctx, p, s.CacheDir, g.CacheKey("rrd"), s.fetch())
	if err != nil {
		return nil, err
	}
	start, end := PeriodWindow(g, time.Now())
	return RRDGraph(ctx, local, "traffic_in", "traffic_out", start, end, g.ResolveTitle(""), g.CategoryDesc(), g.Watermark, g.Category == CategoryBits, g.PeriodSeconds() > 2*86400)
}

// ---------------------------------------------------------------------------
// Smokeping (latency)
// ---------------------------------------------------------------------------

// SmokepingBackend proxies Smokeping PNGs by URL.
type SmokepingBackend struct {
	URL       string
	Overrides map[string]string // vlan id → url
	Fetch     httpFetcher
}

// Name implements Backend.
func (s *SmokepingBackend) Name() string { return "smokeping" }

// Supports implements Backend.
func (s *SmokepingBackend) Supports() map[string]Support {
	return map[string]Support{
		TypeLatency: {Categories: Categories, Periods: LatencyPeriods, Protocols: ProtocolsReal, Formats: []string{FormatPNG}},
	}
}

// URLFor mirrors Smokeping::resolveGraphURL().
func (s *SmokepingBackend) URLFor(g *Graph, infraID int64) string {
	base := s.URL
	if v, ok := s.Overrides[strconv.FormatInt(g.VlanID, 10)]; ok {
		base = v
	}
	return fmt.Sprintf("%s/?displaymode=a;start=now-%s;end=now;target=infra_%d.vlan_%d.vlanint_%d_%s", base, g.Period, infraID, g.VlanID, g.VlanIntID, g.Protocol)
}

// Data implements Backend.
func (s *SmokepingBackend) Data(_ context.Context, _ *Graph) ([]DataPoint, error) { return nil, nil }

// PNG implements Backend.
func (s *SmokepingBackend) PNG(ctx context.Context, g *Graph) ([]byte, error) {
	// InfraID is carried in the graph via InfrastructureID by the caller.
	u := s.URLFor(g, g.InfrastructureID)
	f := s.Fetch
	if f == nil {
		return nil, ErrFile
	}
	return f(ctx, u)
}

// Ensure WorkDir is referenced (used by MRTG config generation).
var _ = filepath.Join
var _ = strings.TrimSpace
