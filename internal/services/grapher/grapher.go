// Package grapher ports IXP\Services\Grapher: graphs are value objects
// (type + subject + period/category/protocol/format) rendered by the first
// configured backend that supports them.
package grapher

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Periods.
const (
	PeriodDay    = "day"
	PeriodWeek   = "week"
	PeriodMonth  = "month"
	PeriodYear   = "year"
	PeriodCustom = "custom"
	// Latency-only periods.
	Period3Hours  = "3hours"
	Period30Hours = "30hours"
	Period10Days  = "10days"
)

// Periods lists the standard periods in display order.
var Periods = []string{PeriodDay, PeriodWeek, PeriodMonth, PeriodYear}

// LatencyPeriods lists the smokeping periods.
var LatencyPeriods = []string{Period3Hours, Period30Hours, Period10Days, PeriodYear}

// PeriodDescs maps periods to labels.
var PeriodDescs = map[string]string{
	PeriodDay: "Day", PeriodWeek: "Week", PeriodMonth: "Month", PeriodYear: "Year", PeriodCustom: "Custom",
	Period3Hours: "3 hours", Period30Hours: "30 hours", Period10Days: "10 days",
}

// periodSeconds mirrors Mrtg::PERIOD_TIME (from rateup.c) plus latency.
var periodSeconds = map[string]float64{
	PeriodDay:     119988,
	PeriodWeek:    719712,
	PeriodMonth:   2879712,
	PeriodYear:    31622400,
	PeriodCustom:  86400,
	Period3Hours:  3 * 3600,
	Period30Hours: 30 * 3600,
	Period10Days:  10 * 86400,
}

// Categories.
const (
	CategoryBits       = "bits"
	CategoryPackets    = "pkts"
	CategoryErrors     = "errs"
	CategoryDiscards   = "discs"
	CategoryBroadcasts = "bcasts"
)

// Categories lists all categories.
var Categories = []string{CategoryBits, CategoryPackets, CategoryErrors, CategoryDiscards, CategoryBroadcasts}

// CategoriesBitsPkts lists the categories the aggregate backends support.
var CategoriesBitsPkts = []string{CategoryBits, CategoryPackets}

// CategoryDescs maps categories to labels.
var CategoryDescs = map[string]string{
	CategoryBits: "Bits", CategoryPackets: "Packets", CategoryErrors: "Errors", CategoryDiscards: "Discards", CategoryBroadcasts: "Broadcasts",
}

// Protocols.
const (
	ProtocolIPv4 = "ipv4"
	ProtocolIPv6 = "ipv6"
	ProtocolAll  = "all"
)

// Protocols lists all protocol values.
var Protocols = []string{ProtocolIPv4, ProtocolIPv6, ProtocolAll}

// ProtocolsReal excludes "all".
var ProtocolsReal = []string{ProtocolIPv4, ProtocolIPv6}

// ProtocolDescs maps protocols to labels.
var ProtocolDescs = map[string]string{ProtocolIPv4: "IPv4", ProtocolIPv6: "IPv6", ProtocolAll: ""}

// Formats (types).
const (
	FormatPNG  = "png"
	FormatLog  = "log"
	FormatRRD  = "rrd"
	FormatJSON = "json"
)

// Formats lists all output formats.
var Formats = []string{FormatPNG, FormatLog, FormatRRD, FormatJSON}

// ContentTypes maps format to MIME type.
var ContentTypes = map[string]string{
	FormatPNG: "image/png", FormatLog: "application/json", FormatRRD: "application/octet-stream", FormatJSON: "application/json",
}

// Graph types (lcClassType in PHP).
const (
	TypeIXP               = "ixp"
	TypeInfrastructure    = "infrastructure"
	TypeVlan              = "vlan"
	TypeLocation          = "location"
	TypeSwitcher          = "switcher"
	TypeTrunk             = "trunk"
	TypeCoreBundle        = "corebundle"
	TypePhysicalInterface = "physicalinterface"
	TypeVirtualInterface  = "virtualinterface"
	TypeCustomer          = "customer"
	TypeVlanInterface     = "vlaninterface"
	TypeP2p               = "p2p"
	TypeMultiP2p          = "multip2p"
	TypeLatency           = "latency"
)

// DataPoint is one sample: [unix ts, avgIn, avgOut, maxIn, maxOut].
type DataPoint [5]float64

// Graph is a resolved graph request.
type Graph struct {
	Type     string
	Category string
	Period   string
	Protocol string
	Format   string

	// Subject identifiers.
	IXPID            int64
	InfrastructureID int64
	VlanID           int64
	VlanNumber       int64
	LocationID       int64
	SwitcherID       int64
	TrunkName        string
	CoreBundleID     int64
	Side             string
	PhysicalIntID    int64
	VirtualIntID     int64
	CustomerID       int64
	VlanIntID        int64
	SrcVlanIntID     int64
	DstVlanIntID     int64
	SrcCustomerID    int64
	DstCustomerID    int64
	MultiP2pVlanID   int64

	// Custom period window.
	PeriodStart time.Time
	PeriodEnd   time.Time

	// Display.
	Name      string
	Title     string
	Watermark string

	// Access control: required privilege or own-graphs-only.
	Access      string // "public", int as string, or "own_graphs_only"
	OwnerCustID int64
}

// New builds a graph with defaults applied.
func New(typ string) *Graph {
	return &Graph{Type: typ, Category: CategoryBits, Period: PeriodDay, Protocol: ProtocolAll, Format: FormatPNG, Side: "a"}
}

// ErrParameter is returned for invalid parameters (ParameterException).
type ErrParameter struct{ Msg string }

func (e ErrParameter) Error() string { return e.Msg }

// ErrCannotBeProcessed mirrors GraphCannotBeProcessedException.
var ErrCannotBeProcessed = errors.New("no graphing backend configured to support the requested graph type")

// ErrUnauthorised mirrors AuthorizationException.
var ErrUnauthorised = errors.New("This action is unauthorized.")

// ErrNotFound is returned when the subject does not exist.
var ErrNotFound = errors.New("not found")

// SetPeriod validates and sets the period.
func (g *Graph) SetPeriod(p string, start, end *time.Time) error {
	if !validPeriod(p, g.Type) {
		return ErrParameter{fmt.Sprintf("invalid period: %s", p)}
	}
	if p == PeriodCustom {
		if g.Type == TypeLatency {
			return ErrParameter{"custom period not supported for latency graphs"}
		}
		if start == nil || end == nil {
			return ErrParameter{"custom period requires start and end"}
		}
		g.PeriodStart, g.PeriodEnd = *start, *end
	}
	g.Period = p
	return nil
}

func validPeriod(p, typ string) bool {
	if typ == TypeLatency {
		for _, x := range LatencyPeriods {
			if x == p {
				return true
			}
		}
		return false
	}
	if p == PeriodCustom {
		return true
	}
	for _, x := range Periods {
		if x == p {
			return true
		}
	}
	return false
}

// SetCategory validates and sets the category.
func (g *Graph) SetCategory(c string) error {
	for _, x := range Categories {
		if x == c {
			g.Category = c
			return nil
		}
	}
	return ErrParameter{fmt.Sprintf("invalid category: %s", c)}
}

// SetProtocol validates and sets the protocol.
func (g *Graph) SetProtocol(p string) error {
	for _, x := range Protocols {
		if x == p {
			g.Protocol = p
			return nil
		}
	}
	return ErrParameter{fmt.Sprintf("invalid protocol: %s", p)}
}

// SetFormat validates and sets the output format.
func (g *Graph) SetFormat(f string) error {
	for _, x := range Formats {
		if x == f {
			g.Format = f
			return nil
		}
	}
	return ErrParameter{fmt.Sprintf("invalid type: %s", f)}
}

// Identifier mirrors Graph::identifier().
func (g *Graph) Identifier() string {
	switch g.Type {
	case TypeIXP:
		return fmt.Sprintf("ixp%03d", 1)
	case TypeInfrastructure:
		return fmt.Sprintf("infrastructure%03d", g.InfrastructureID)
	case TypeVlan:
		return fmt.Sprintf("vlan%05d", g.VlanNumber)
	case TypeLocation:
		return fmt.Sprintf("location%05d", g.LocationID)
	case TypeSwitcher:
		return fmt.Sprintf("switch%05d", g.SwitcherID)
	case TypeTrunk:
		return g.TrunkName
	case TypeCoreBundle:
		return fmt.Sprintf("cb-aggregate-%05d-side%s", g.CoreBundleID, g.Side)
	case TypeCustomer:
		return fmt.Sprintf("aggregate-%05d", g.CustomerID)
	case TypePhysicalInterface:
		return fmt.Sprintf("pi%05d", g.PhysicalIntID)
	case TypeVirtualInterface:
		return fmt.Sprintf("vi%05d", g.VirtualIntID)
	case TypeVlanInterface:
		return fmt.Sprintf("vli%05d", g.VlanIntID)
	case TypeP2p:
		return fmt.Sprintf("p2p-svli%05d-dvli%05d", g.SrcVlanIntID, g.DstVlanIntID)
	case TypeMultiP2p:
		return fmt.Sprintf("multip2p-scid%05d-dcid%05d", g.SrcCustomerID, g.DstCustomerID)
	case TypeLatency:
		return fmt.Sprintf("latency-vli%d-%s", g.VlanIntID, g.Protocol)
	}
	return g.Type
}

// CacheKey mirrors Graph::cacheKey().
func (g *Graph) CacheKey(kind string) string {
	return fmt.Sprintf("grapher::%s-proto%s-%s-%s-%s.%s", g.Identifier(), g.Protocol, g.Category, g.Period, g.Format, kind)
}

// PeriodSeconds returns the period's duration in seconds (custom uses the window).
func (g *Graph) PeriodSeconds() float64 {
	if g.Period == PeriodCustom {
		return g.PeriodEnd.Sub(g.PeriodStart).Seconds()
	}
	return periodSeconds[g.Period]
}

// SanitisePeriod returns a valid period or def.
func SanitisePeriod(p, def string, latency bool) string {
	if p == "" {
		if def == "" {
			if latency {
				return Period3Hours
			}
			return PeriodDay
		}
		return def
	}
	if validPeriod(p, TypeLatency) == latency && validPeriod(p, map[bool]string{true: TypeLatency, false: TypeIXP}[latency]) {
		return p
	}
	if validPeriod(p, TypeIXP) && !latency {
		return p
	}
	if latency {
		return Period3Hours
	}
	return def
}

// SanitiseProtocol returns a valid protocol or def.
func SanitiseProtocol(p, def string, real bool) string {
	list := Protocols
	if real {
		list = ProtocolsReal
	}
	for _, x := range list {
		if x == p {
			return p
		}
	}
	if def == "" {
		return ProtocolAll
	}
	return def
}

// SanitiseCategory returns a valid category or def.
func SanitiseCategory(c, def string, bitsPktsOnly bool) string {
	list := Categories
	if bitsPktsOnly {
		list = CategoriesBitsPkts
	}
	for _, x := range list {
		if x == c {
			return c
		}
	}
	if def == "" {
		return CategoryBits
	}
	return def
}

// SanitiseFormat returns a valid format or def.
func SanitiseFormat(f, def string) string {
	for _, x := range Formats {
		if x == f {
			return f
		}
	}
	if def == "" {
		return FormatPNG
	}
	return def
}

// FullTitle mirrors Graph::title().
func (g *Graph) FullTitle(orgName string) string {
	t := orgName + " :: " + g.Name
	if g.Protocol != ProtocolAll {
		t += " :: " + ProtocolDescs[g.Protocol]
	}
	return t
}

// ---------------------------------------------------------------------------
// Backend
// ---------------------------------------------------------------------------

// Support declares what a backend can render for a graph type.
type Support struct {
	Categories []string
	Periods    []string
	Protocols  []string
	Formats    []string
}

// Backend renders graphs.
type Backend interface {
	Name() string
	Supports() map[string]Support
	Data(ctx context.Context, g *Graph) ([]DataPoint, error)
	PNG(ctx context.Context, g *Graph) ([]byte, error)
}

// CanProcess reports whether the backend supports the graph.
func CanProcess(b Backend, g *Graph) bool {
	s, ok := b.Supports()[g.Type]
	if !ok {
		return false
	}
	return contains(s.Categories, g.Category) && contains(s.Periods, g.Period) &&
		contains(s.Protocols, g.Protocol) && contains(s.Formats, g.Format)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Service is the grapher facade: ordered backends + cache.
type Service struct {
	Backends []Backend
	// OrgName / Watermark for titles.
	OrgName, Watermark string
	// CacheEnabled toggles data caching (5 min).
	CacheEnabled bool

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	at   time.Time
	data any
}

// NewService builds a Service.
func NewService(backends []Backend, orgName, watermark string) *Service {
	return &Service{Backends: backends, OrgName: orgName, Watermark: watermark, CacheEnabled: true, cache: map[string]cacheEntry{}}
}

// DisableCache turns caching off (CLI with array cache).
func (s *Service) DisableCache() { s.CacheEnabled = false }

// BackendFor returns the first backend that can process the graph.
func (s *Service) BackendFor(g *Graph) (Backend, error) {
	for _, b := range s.Backends {
		if CanProcess(b, g) {
			return b, nil
		}
	}
	return nil, ErrCannotBeProcessed
}

// Data returns graph data (cached).
func (s *Service) Data(ctx context.Context, g *Graph) ([]DataPoint, error) {
	b, err := s.BackendFor(g)
	if err != nil {
		return nil, err
	}
	key := g.CacheKey("data")
	if v, ok := s.get(key); ok {
		if d, ok := v.([]DataPoint); ok {
			return d, nil
		}
	}
	d, err := b.Data(ctx, g)
	if err != nil {
		return nil, err
	}
	s.put(key, d)
	return d, nil
}

// PNG returns the rendered PNG (cached).
func (s *Service) PNG(ctx context.Context, g *Graph) ([]byte, error) {
	b, err := s.BackendFor(g)
	if err != nil {
		return nil, err
	}
	key := g.CacheKey("png")
	if v, ok := s.get(key); ok {
		if d, ok := v.([]byte); ok {
			return d, nil
		}
	}
	d, err := b.PNG(ctx, g)
	if err != nil {
		return nil, err
	}
	s.put(key, d)
	return d, nil
}

func (s *Service) get(key string) (any, bool) {
	if !s.CacheEnabled {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[key]
	if !ok || time.Since(e.at) > 5*time.Minute {
		return nil, false
	}
	return e.data, true
}

func (s *Service) put(key string, v any) {
	if !s.CacheEnabled {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) > 2000 {
		s.cache = map[string]cacheEntry{}
	}
	s.cache[key] = cacheEntry{at: time.Now(), data: v}
}

// Supports merges every backend's support table (array_replace_recursive).
func (s *Service) Supports() map[string]Support {
	out := map[string]Support{}
	for _, b := range s.Backends {
		for t, sup := range b.Supports() {
			ex, ok := out[t]
			if !ok {
				out[t] = sup
				continue
			}
			ex.Categories = union(ex.Categories, sup.Categories)
			ex.Periods = union(ex.Periods, sup.Periods)
			ex.Protocols = union(ex.Protocols, sup.Protocols)
			ex.Formats = union(ex.Formats, sup.Formats)
			out[t] = ex
		}
	}
	return out
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range [][]string{a, b} {
		for _, x := range l {
			if !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
	}
	return out
}

// IXPData returns the IXP aggregate for a period (used by statistics).
func (s *Service) IXPData(ctx context.Context, period string) ([]DataPoint, error) {
	g := New(TypeIXP)
	if err := g.SetPeriod(period, nil, nil); err != nil {
		return nil, err
	}
	g.Name = s.OrgName
	return s.Data(ctx, g)
}

// ---------------------------------------------------------------------------
// Context plumbing
// ---------------------------------------------------------------------------

type ctxKey int

const serviceKey ctxKey = 0

// WithService stores the service in the context.
func WithService(ctx context.Context, s *Service) context.Context {
	return context.WithValue(ctx, serviceKey, s)
}

// FromContext returns the service or nil.
func FromContext(ctx context.Context) *Service {
	if s, ok := ctx.Value(serviceKey).(*Service); ok {
		return s
	}
	return nil
}

// ResolveTitle ensures name/title are populated from the owning object when
// callers built the graph from a URL.
func (g *Graph) ResolveTitle(orgName string) string {
	if g.Title == "" {
		g.Title = g.FullTitle(orgName)
	}
	return g.Title
}

// Scale formats a value with a unit suffix (Grapher foil extension).
func Scale(value float64, format string, decimals int) string {
	units := []string{"", "K", "M", "G", "T", "P"}
	var base string
	switch format {
	case "bytes":
		base = "Bytes"
	case CategoryPackets, CategoryErrors, CategoryDiscards, CategoryBroadcasts:
		base = "pps"
	default:
		base = "bits"
	}
	i := 0
	for value >= 1000 && i < len(units)-1 {
		value /= 1000
		i++
	}
	if decimals < 0 {
		decimals = 3
	}
	if i == 0 && value == 0 {
		return fmt.Sprintf("0 %s", base)
	}
	return fmt.Sprintf("%.*f %s%s", decimals, value, units[i], base)
}

// TrimSpace is a tiny helper to keep strings import used in templates.
func TrimSpace(s string) string { return strings.TrimSpace(s) }
