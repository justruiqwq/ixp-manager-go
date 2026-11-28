// Package rir renders RIR objects (IXP\Tasks\Rir\Generator and the
// resources/views/api/v4/rir templates).
package rir

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"ixpm/internal/store"
)

// Templates shipped upstream.
const (
	TmplASSetConnected = "as-set-ixp-connected"
	TmplASSetRS        = "as-set-ixp-rs"
	TmplASSetRSv4      = "as-set-ixp-rs-v4"
	TmplASSetRSv6      = "as-set-ixp-rs-v6"
	TmplAutnum         = "autnum"
)

// Generator renders one RIR object.
type Generator struct {
	St       *store.Store
	Template string
	// Password is IXP_API_RIR_PASSWORD (emitted on text output).
	Password string
}

// New builds a generator; the template name is sanitised like upstream.
func New(st *store.Store, template, password string) (*Generator, error) {
	t := sanitize(template)
	switch t {
	case TmplASSetConnected, TmplASSetRS, TmplASSetRSv4, TmplASSetRSv6, TmplAutnum:
	default:
		return nil, fmt.Errorf("Unknown RIR object template provided - api/v4/rir/%s", t)
	}
	return &Generator{St: st, Template: t, Password: password}, nil
}

var illegal = regexp.MustCompile(`[^0-9a-z_\-]`)

func sanitize(s string) string { return illegal.ReplaceAllString(strings.ToLower(s), "") }

type asnDetail struct {
	Macro string
	Name  string
}

// Generate renders the object as text (or the IXPM-KEY/IXPM-OBJECT form for
// the RIPE REST API when forJSON is set).
func (g *Generator) Generate(ctx context.Context, forJSON bool) (string, error) {
	connected, err := g.St.Customers.GetConnected(ctx, false)
	if err != nil {
		return "", err
	}
	// asns: autsys => [asmacro => asMacro(4,'AS'), name], ksort numeric.
	asns := map[int64]asnDetail{}
	for i := range connected {
		c := &connected[i].Customer
		if !c.Autsys.Valid {
			continue
		}
		macro, _ := c.AsMacro(4, "AS", false)
		asns[c.Autsys.Int64] = asnDetail{Macro: macro, Name: c.Name.String}
	}
	keys := make([]int64, 0, len(asns))
	for k := range asns {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	var b strings.Builder
	header := func(object, key string) {
		if forJSON {
			fmt.Fprintf(&b, "IXPM-OBJECT:    %s\nIXPM-KEY:       %s", object, key)
		} else {
			fmt.Fprintf(&b, "password:       %s", g.Password)
		}
	}
	// members lists RS clients on a protocol (0 = any); macros are always
	// rendered for the macro protocol the template names.
	members := func(clientProto, macroProto int) {
		for _, c := range connected {
			rs, _ := g.St.Customers.RouteServerClient(ctx, c.ID, clientProto)
			if !rs {
				continue
			}
			m, _ := c.AsMacro(macroProto, "AS", false)
			fmt.Fprintf(&b, "members:        %s\n", m)
		}
	}
	switch g.Template {
	case TmplASSetConnected:
		header("as-set", "AS-SET-IXP-CONNECTED")
		b.WriteString("\nas-set:         AS-SET-IXP-CONNECTED\n")
		b.WriteString("descr:          ASNs connected to the IXP\n")
		b.WriteString("admin-c:        XYZ-RIPE\ntech-c:         XYZ-RIPE\nnotify:         ripe-notify@example.com\n")
		b.WriteString("remarks:        IXP member ASNs connected to the route servers are listed in AS-SET-IXP-CONNECTED\nmnt-by:         IXP-NOC\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "members:        %s\n", asns[k].Macro)
		}
	case TmplASSetRS:
		header("as-set", "AS-SET-IXP-RS")
		b.WriteString("\nas-set:         AS-SET-IXP-RS\n")
		b.WriteString("descr:          ASNs connected to the Route Server system at IXP\nadmin-c:        XYZ-RIPE\ntech-c:         XYZ-RIPE\nnotify:         ripe-notify@example.com\n")
		b.WriteString("remarks:        IXP member ASNs are listed in AS-SET-IXP-CONNECTED\nmnt-by:         IXP-NOC\n")
		members(0, 4)
	case TmplASSetRSv4:
		header("as-set", "AS-SET-IXP-RS-V4")
		b.WriteString("\nas-set:         AS-SET-IXP-RS-V4\n")
		b.WriteString("descr:          ASNs connected to the Route Server system at IXP via IPv4\nadmin-c:        XYZ-RIPE\ntech-c:         XYZ-RIPE\nnotify:         ripe-notify@example.com\n")
		b.WriteString("remarks:        IXP member ASNs are listed in AS-SET-IXP-CONNECTED\nmnt-by:         IXP-NOC\n")
		members(4, 4)
	case TmplASSetRSv6:
		header("as-set", "AS-SET-IXP-RS-V6")
		b.WriteString("\nas-set:         AS-SET-IXP-RS-V6\n")
		b.WriteString("descr:          ASNs connected to the Route Server system at IXP via IPv6\nadmin-c:        XYZ-RIPE\ntech-c:         XYZ-RIPE\nnotify:         ripe-notify@example.com\n")
		b.WriteString("remarks:        IXP member ASNs are listed in AS-SET-IXP-CONNECTED\nmnt-by:         IXP-NOC\n")
		members(6, 6)
	case TmplAutnum:
		header("aut-num", "AS66500")
		b.WriteString("\naut-num:        AS66500\nas-name:        FOOBAR\n")
		b.WriteString("descr:          Some City Internet Exchange Association Limited\n")
		for _, k := range keys {
			if k == 2128 {
				continue
			}
			fmt.Fprintf(&b, "import:         from AS%d accept %s # %s\nexport:         to   AS%d announce AS-MYIXPASSET\n", k, asns[k].Macro, asns[k].Name, k)
		}
		b.WriteString("org:            ORG-BT1-TEST\nadmin-c:        BA1-TEST\ntech-c:         BA1-TEST\nnotify:         ripe-notify@example.com\nmnt-by:         BARRYTEST-MNT\nmnt-by:         RIPE-NCC-END-MNT\n")
	default:
		return "", fmt.Errorf("unknown template %s", g.Template)
	}
	if g.Template == TmplAutnum {
		b.WriteString("source:         TEST-NONAUTH\n")
	} else {
		b.WriteString("source:         RIPE\n")
	}
	if forJSON {
		return strings.TrimRight(b.String(), "\n"), nil
	}
	// Foil quirk: as-set-ixp-rs and as-set-ixp-rs-v6 end without the trailing
	// blank line the other three templates have (the closing endforeach
	// swallows it in those two files).
	if g.Template == TmplASSetRS || g.Template == TmplASSetRSv6 {
		return b.String(), nil
	}
	return b.String() + "\n", nil
}

// RipeObject is the JSON form the RIPE REST API expects.
type RipeObject struct {
	Type string   `json:"type"`
	Key  string   `json:"key"`
	Data RipeData `json:"data"`
}

type RipeData struct {
	Objects []map[string]any `json:"objects"`
}

// GenerateJson parses the IXPM-OBJECT/IXPM-KEY output into the RIPE REST
// request shape.
func (g *Generator) GenerateJson(ctx context.Context) (*RipeObject, error) {
	text, err := g.Generate(ctx, true)
	if err != nil {
		return nil, err
	}
	obj := &RipeObject{}
	attrs := []map[string]any{}
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		kv := strings.SplitN(line, ":", 2)
		if len(kv) != 2 {
			continue
		}
		k, v := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
		switch k {
		case "IXPM-OBJECT":
			obj.Type = v
		case "IXPM-KEY":
			obj.Key = v
		default:
			attrs = append(attrs, map[string]any{"name": k, "value": v})
		}
	}
	obj.Data.Objects = []map[string]any{{
		"source":     map[string]string{"id": "RIPE"},
		"attributes": map[string]any{"attribute": attrs},
	}}
	return obj, nil
}

// UpdateRipeDb PUTs the object to the RIPE REST API (RipeRestApi::updateObject).
// Warnings in the response are logged and swallowed; errors are returned with
// the RIPE message text.
func UpdateRipeDb(ctx context.Context, obj *RipeObject, apiKey, baseURL string, log func(string, ...any)) error {
	if apiKey == "" {
		return fmt.Errorf("IXP_RIPE_API_KEY is not configured")
	}
	if baseURL == "" {
		baseURL = "https://rest.db.ripe.net"
	}
	url := fmt.Sprintf("%s/%s/%s/%s", strings.TrimRight(baseURL, "/"), "RIPE", obj.Type, obj.Key)
	body, _ := json.Marshal(obj.Data)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(apiKey, "")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var doc struct {
		ErrorMessages *struct {
			ErrorMessage []struct {
				Severity string `json:"severity"`
				Text     string `json:"text"`
				Args     []any  `json:"args"`
			} `json:"errormessages"`
		} `json:"errormessages"`
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &doc)
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(raw))
		if doc.ErrorMessages != nil {
			var parts []string
			for _, e := range doc.ErrorMessages.ErrorMessage {
				parts = append(parts, fmt.Sprintf("[%s] %s", e.Severity, e.Text))
			}
			msg = strings.Join(parts, "; ")
		}
		return fmt.Errorf("RIPE DB returned %d: %s", resp.StatusCode, msg)
	}
	if doc.ErrorMessages != nil && log != nil {
		for _, e := range doc.ErrorMessages.ErrorMessage {
			log("ripe: " + e.Severity + " " + e.Text)
		}
	}
	return nil
}
