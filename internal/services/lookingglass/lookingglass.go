// Package lookingglass proxies to Bird's Eye (IXP\Services\LookingGlass).
package lookingglass

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to a Bird's Eye instance.
type Client struct {
	BaseURL      string
	HTTP         *http.Client
	CacheEnabled bool // append ?use_cache=0 when false
}

// New builds a client for a router's API URL.
func New(baseURL string, cacheEnabled bool) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 60 * time.Second}, CacheEnabled: cacheEnabled}
}

// ErrNotConfigured mirrors ConfigurationException.
var ErrNotConfigured = fmt.Errorf("looking glass: router has no looking glass API")

// Call performs a GET against the Bird's Eye API.
func (c *Client) Call(ctx context.Context, cmd string) ([]byte, error) {
	u := c.BaseURL + "/" + strings.TrimLeft(cmd, "/")
	if !c.CacheEnabled {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + "use_cache=0"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("looking glass: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return b, fmt.Errorf("looking glass: HTTP %d", resp.StatusCode)
	}
	return b, nil
}

// CallJSON decodes a JSON response.
func (c *Client) CallJSON(ctx context.Context, cmd string, v any) error {
	b, err := c.Call(ctx, cmd)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// BGPSummary → protocols/bgp
func (c *Client) BGPSummary(ctx context.Context) (json.RawMessage, error) {
	b, err := c.Call(ctx, "protocols/bgp")
	return json.RawMessage(b), err
}

// NeighbourSummary → protocol/{p}
func (c *Client) NeighbourSummary(ctx context.Context, protocol string) (json.RawMessage, error) {
	b, err := c.Call(ctx, "protocol/"+url.PathEscape(protocol))
	return json.RawMessage(b), err
}

// Status → status
func (c *Client) Status(ctx context.Context) (json.RawMessage, error) {
	b, err := c.Call(ctx, "status")
	return json.RawMessage(b), err
}

// Symbols → symbols
func (c *Client) Symbols(ctx context.Context) (json.RawMessage, error) {
	b, err := c.Call(ctx, "symbols")
	return json.RawMessage(b), err
}

// RoutesForTable → routes/table/{t}
func (c *Client) RoutesForTable(ctx context.Context, table string) (json.RawMessage, error) {
	b, err := c.Call(ctx, "routes/table/"+url.PathEscape(table))
	return json.RawMessage(b), err
}

// RoutesForProtocol → routes/protocol/{p}
func (c *Client) RoutesForProtocol(ctx context.Context, protocol string) (json.RawMessage, error) {
	b, err := c.Call(ctx, "routes/protocol/"+url.PathEscape(protocol))
	return json.RawMessage(b), err
}

// RoutesForExport → routes/export/{p}
func (c *Client) RoutesForExport(ctx context.Context, protocol string) (json.RawMessage, error) {
	b, err := c.Call(ctx, "routes/export/"+url.PathEscape(protocol))
	return json.RawMessage(b), err
}

// ProtocolRoute → route/{net/mask}/protocol/{p}
func (c *Client) ProtocolRoute(ctx context.Context, protocol, network string, mask int) (json.RawMessage, error) {
	b, err := c.Call(ctx, fmt.Sprintf("route/%s/%d/protocol/%s", url.PathEscape(network), mask, url.PathEscape(protocol)))
	return json.RawMessage(b), err
}

// ProtocolTable → route/{net/mask}/table/{t}
func (c *Client) ProtocolTable(ctx context.Context, table, network string, mask int) (json.RawMessage, error) {
	b, err := c.Call(ctx, fmt.Sprintf("route/%s/%d/table/%s", url.PathEscape(network), mask, url.PathEscape(table)))
	return json.RawMessage(b), err
}

// ExportRoute → route/{net/mask}/export/{p}
func (c *Client) ExportRoute(ctx context.Context, protocol, network string, mask int) (json.RawMessage, error) {
	b, err := c.Call(ctx, fmt.Sprintf("route/%s/%d/export/%s", url.PathEscape(network), mask, url.PathEscape(protocol)))
	return json.RawMessage(b), err
}

// RoutesProtocolLargeCommunityWildXY → routes/lc-zwild/protocol/{p}/{x}/{y}
func (c *Client) RoutesProtocolLargeCommunityWildXY(ctx context.Context, protocol string, x, y int) (json.RawMessage, error) {
	b, err := c.Call(ctx, fmt.Sprintf("routes/lc-zwild/protocol/%s/%d/%d", url.PathEscape(protocol), x, y))
	return json.RawMessage(b), err
}

// ProtocolNameRS is the Bird protocol name for a route server client:
// pb_%04d_as<ASN>.
func ProtocolNameRS(vliID, asn int64) string { return fmt.Sprintf("pb_%04d_as%d", vliID, asn) }

// ProtocolNameRC is the Bird protocol name for a route collector client:
// pb_as<ASN>_vli<id>_ipv<p>.
func ProtocolNameRC(asn, vliID int64, protocol int) string {
	return fmt.Sprintf("pb_as%d_vli%d_ipv%d", asn, vliID, protocol)
}

// WellKnownCommunities maps BGP well-known communities to names.
var WellKnownCommunities = map[string]string{
	"65535:0": "GRACEFUL_SHUTDOWN", "65535:1": "ACCEPT_OWN", "65535:9": "STANDBY_PE", "65535:666": "BLACKHOLE",
	"65535:65281": "NO_EXPORT", "65535:65282": "NO_ADVERTISE", "65535:65283": "NO_EXPORT_SUBCONFED", "65535:65284": "NOPEER",
}

// FilterReasons maps the IXP large-community filter reasons (asn,1101,z).
var FilterReasons = map[int]string{
	1: "PREFIX_LEN_TOO_LONG", 2: "PREFIX_LEN_TOO_SHORT", 3: "BOGON", 4: "BOGON_ASN", 5: "AS_PATH_TOO_LONG", 6: "AS_PATH_TOO_SHORT",
	7: "FIRST_AS_NOT_PEER_AS", 8: "NEXT_HOP_NOT_PEER_IP", 9: "IRRDB_PREFIX_FILTERED", 10: "IRRDB_ORIGIN_AS_FILTERED",
	11: "PREFIX_NOT_IN_ORIGIN_AS", 12: "RPKI_UNKNOWN", 13: "RPKI_INVALID", 14: "TRANSIT_FREE_ASN", 15: "TOO_MANY_COMMUNITIES",
}

// TranslateFilteringLargeCommunity renders "asn:1101:z" / "asn:1001:x" reasons.
func TranslateFilteringLargeCommunity(lc string) string {
	parts := strings.Split(lc, ":")
	if len(parts) != 3 {
		return "UNKNOWN"
	}
	x, z := parts[1], parts[2]
	var n int
	if _, err := fmt.Sscanf(z, "%d", &n); err != nil {
		return "UNKNOWN"
	}
	switch x {
	case "1101":
		if r, ok := FilterReasons[n]; ok {
			return r
		}
	case "1000":
		return []string{"", "RPKI_VALID", "RPKI_UNKNOWN", "RPKI_NOT_CHECKED"}[clamp(n, 0, 3)]
	case "1001":
		switch n {
		case 0:
			return "IRRDB_INVALID"
		case 1:
			return "IRRDB_VALID"
		case 2:
			return "IRRDB_NOT_CHECKED"
		case 3:
			return "IRRDB_MORE_SPECIFIC"
		case 1000:
			return "IRRDB_FILTERED_LOOSE"
		case 1001:
			return "IRRDB_FILTERED_STRICT"
		case 1002:
			return "IRRDB_PREFIX_EMPTY"
		case 1100:
			return "FROM_IXROUTESERVER"
		case 1200:
			return "SAME_AS_NEXT_HOP"
		}
	case "101", "102", "103":
		return "PREPEND"
	}
	return "UNKNOWN"
}

func clamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

// TranslateCommunity renders a standard community string.
func TranslateCommunity(c string) string {
	if n, ok := WellKnownCommunities[c]; ok {
		return n
	}
	parts := strings.SplitN(c, ":", 2)
	if len(parts) == 2 {
		if n, ok := WellKnownCommunities["65535:"+parts[1]]; ok {
			return n
		}
	}
	return c
}

// FilteredPrefix is one filtered prefix with reasons and routers.
type FilteredPrefix struct {
	Prefix  string               `json:"prefix"`
	Reasons []string             `json:"reasons"`
	Routers []string             `json:"routers"`
	FoundAt map[string]time.Time `json:"found_at"`
}

// lcResponse models Bird's Eye routes/lc-zwild output.
type lcResponse struct {
	Routes []struct {
		Network          string   `json:"network"`
		LargeCommunities []string `json:"large_communities"`
		BGP              struct {
			AsPath      []any    `json:"as_path"`
			Communities []string `json:"communities"`
			Gateway     string   `json:"gateway"`
			LearnedFrom []string `json:"learned_from"`
		} `json:"bgp"`
		Age int `json:"age"`
	} `json:"routes"`
}

// FetchFilteredPrefixes queries each route server for prefixes filtered for a
// protocol (Jobs\FetchFilteredPrefixesForCustomer).
func FetchFilteredPrefixes(ctx context.Context, clients map[string]*Client, protocol string, rsASN int) (map[string]*FilteredPrefix, error) {
	out := map[string]*FilteredPrefix{}
	for handle, c := range clients {
		b, err := c.Call(ctx, fmt.Sprintf("routes/lc-zwild/protocol/%s/%d/1101", url.PathEscape(protocol), rsASN))
		if err != nil {
			continue
		}
		var resp lcResponse
		if err := json.Unmarshal(b, &resp); err != nil {
			continue
		}
		for _, r := range resp.Routes {
			fp, ok := out[r.Network]
			if !ok {
				fp = &FilteredPrefix{Prefix: r.Network, FoundAt: map[string]time.Time{}}
				out[r.Network] = fp
			}
			for _, lc := range r.LargeCommunities {
				fp.Reasons = appendUnique(fp.Reasons, lc)
			}
			fp.Routers = appendUnique(fp.Routers, handle)
			fp.FoundAt[handle] = time.Now().UTC()
		}
	}
	return out, nil
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
