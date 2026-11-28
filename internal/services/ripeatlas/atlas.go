// Package ripeatlas ports IXP\Services\RipeAtlas (ApiCall + Interpretor) and
// the Jobs\RipeAtlas\* tasks.
package ripeatlas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// API base.
const BaseURL = "https://atlas.ripe.net/api/v2"

// API performs RIPE Atlas measurement API calls.
type API struct {
	Key string
	HC  *http.Client
}

// NewAPI builds a client (ixp_api.atlas_measurement_key).
func NewAPI(key string) *API { return &API{Key: key, HC: &http.Client{Timeout: 60 * time.Second}} }

func (a *API) do(ctx context.Context, method, url string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.HC.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("RIPE Atlas API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Probe is a RIPE Atlas probe record.
type Probe struct {
	ID       int64  `json:"id"`
	Address  string `json:"address"`
	ASN      int64  `json:"asn"`
	Status   string `json:"status"`
	IsPublic bool   `json:"is_public"`
	Tags     []any  `json:"tags"`
}

// QueryProbes mirrors ApiCall::queryAtlasForProbes.
func (a *API) QueryProbes(ctx context.Context, asn int64, protocol int) ([]Probe, error) {
	var out []Probe
	url := fmt.Sprintf("%s/probes/?asn_v%d=%d&is_public=true&status=1", BaseURL, protocol, asn)
	if err := a.do(ctx, http.MethodGet, url, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// TracerouteRequest is the measurement definition (ApiCall::requestAtlasTraceroute).
type TracerouteRequest struct {
	Definitions []map[string]any `json:"definitions"`
	Probes      []map[string]any `json:"probes"`
}

// RequestTraceroute creates a one-off ICMP traceroute from an ASN; returns the
// measurement id.
func (a *API) RequestTraceroute(ctx context.Context, fromASN int64, target string, protocol int) (int64, error) {
	af := 4
	if protocol == 6 {
		af = 6
	}
	body := TracerouteRequest{
		Definitions: []map[string]any{{
			"target": target, "description": "IXP Asymmentric routing detector", "type": "traceroute",
			"af": af, "protocol": "ICMP", "is_oneoff": true, "is_public": true,
		}},
		Probes: []map[string]any{{"requested": 1, "type": "asn", "value": fromASN}},
	}
	var out struct {
		Measurements []int64 `json:"measurements"`
	}
	url := BaseURL + "/measurements/?key=" + a.Key
	if err := a.do(ctx, http.MethodPost, url, body, &out); err != nil {
		return 0, err
	}
	if len(out.Measurements) == 0 {
		return 0, fmt.Errorf("RIPE Atlas returned no measurement id")
	}
	return out.Measurements[0], nil
}

// Measurement is a RIPE Atlas measurement record.
type Measurement struct {
	ID         int64  `json:"id"`
	Status     Status `json:"status"`
	StopTime   int64  `json:"stop_time"`
	Definition struct {
		Target string `json:"target"`
	} `json:"definition"`
}

// Status of a measurement.
type Status struct {
	Name string `json:"name"`
}

// UpdateMeasurement fetches a measurement.
func (a *API) UpdateMeasurement(ctx context.Context, id int64) (*Measurement, error) {
	var m Measurement
	if err := a.do(ctx, http.MethodGet, fmt.Sprintf("%s/measurements/%d", BaseURL, id), nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// MeasurementResults fetches the results of a stopped measurement.
func (a *API) MeasurementResults(ctx context.Context, id int64) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := a.do(ctx, http.MethodGet, fmt.Sprintf("%s/measurements/%d/results", BaseURL, id), nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Ongoing lists the user's ongoing measurements.
func (a *API) Ongoing(ctx context.Context) ([]int64, error) {
	var out []struct {
		ID int64 `json:"id"`
	}
	if err := a.do(ctx, http.MethodGet, fmt.Sprintf("%s/measurements/my/?key=%s&status=2&page_size=500", BaseURL, a.Key), nil, &out); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(out))
	for _, m := range out {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// Stop cancels a measurement.
func (a *API) Stop(ctx context.Context, id int64) error {
	return a.do(ctx, http.MethodDelete, fmt.Sprintf("%s/measurements/%d/?key=%s", BaseURL, id, a.Key), nil, nil)
}

// ---------------------------------------------------------------------------
// Tasks (Jobs\RipeAtlas\*) and the interpretor.
// ---------------------------------------------------------------------------

// Runner executes the RIPE Atlas jobs against the store.
type Runner struct {
	API *API
	St  *store.Store
}

// UpdateProbes syncs a customer's probes (Jobs\RipeAtlas\UpdateProbes).
func (r *Runner) UpdateProbes(ctx context.Context, c *models.Customer) error {
	existing := map[int64]bool{}
	old, _ := r.St.Atlas.ProbesForCustomer(ctx, c.ID)
	for _, p := range old {
		existing[p.AtlasID] = true
	}
	seen := map[int64]bool{}
	for _, proto := range []int{4, 6} {
		probes, err := r.API.QueryProbes(ctx, c.ASN(), proto)
		if err != nil {
			return err
		}
		for _, p := range probes {
			if seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			row := &models.AtlasProbe{CustID: c.ID, AtlasID: p.ID, ASN: db.Int64From(c.ASN()), IsPublic: p.IsPublic, Status: db.NullStringFrom(p.Status)}
			v4, v6 := proto == 4, proto == 6
			for _, t := range p.Tags {
				if s, ok := t.(string); ok {
					if strings.HasPrefix(s, "system-ipv4-doesnt-work") {
						v4 = false
					}
					if strings.HasPrefix(s, "system-ipv6-doesnt-work") {
						v6 = false
					}
				}
			}
			row.V4Enabled, row.V6Enabled = db.NullBool{Bool: v4, Valid: true}, db.NullBool{Bool: v6, Valid: true}
			addr := p.Address
			if strings.Contains(addr, ":") {
				row.AddressV6 = db.NullStringFrom(addr)
			} else {
				row.AddressV4 = db.NullStringFrom(addr)
			}
			if prev, _ := r.St.Atlas.ProbeByAtlasID(ctx, p.ID); prev != nil {
				// Keep both addresses if the probe reports v4 and v6 separately.
				if prev.AddressV4.Valid && strings.Contains(addr, ":") {
					row.AddressV4 = prev.AddressV4
				}
				if prev.AddressV6.Valid && !strings.Contains(addr, ":") {
					row.AddressV6 = prev.AddressV6
				}
				if prev.V4Enabled.Bool && !v4 {
					row.V4Enabled = prev.V4Enabled
				}
				if prev.V6Enabled.Bool && !v6 {
					row.V6Enabled = prev.V6Enabled
				}
			}
			if err := r.St.Atlas.UpsertProbe(ctx, row); err != nil {
				return err
			}
		}
	}
	// Remove probes that went away or are disabled for both protocols.
	for _, p := range old {
		if !seen[p.AtlasID] || (!p.V4Enabled.Bool && !p.V6Enabled.Bool) {
			_ = r.St.Atlas.DeleteProbe(ctx, p.ID)
		}
	}
	return nil
}

// CreateMeasurements creates the ordered (src, dst) measurements for a run.
func (r *Runner) CreateMeasurements(ctx context.Context, run *models.AtlasRun) error {
	proto := 4
	if run.Protocol.Valid {
		proto = int(run.Protocol.Int64)
	}
	custs, _ := r.St.Customers.CurrentActive(ctx, store.CurrentActiveOptions{})
	// Only customers with probes for this protocol on the run's VLAN.
	var eligible []*models.Customer
	for i := range custs {
		c := &custs[i]
		probes, _ := r.St.Atlas.ProbesForCustomer(ctx, c.ID)
		ok := false
		for _, p := range probes {
			if (proto == 4 && p.V4Enabled.Bool) || (proto == 6 && p.V6Enabled.Bool) {
				ok = true
			}
		}
		if ok {
			eligible = append(eligible, c)
		}
	}
	for _, src := range eligible {
		for _, dst := range eligible {
			if src.ID == dst.ID {
				continue
			}
			m := &models.AtlasMeasurement{RunID: run.ID, CustSource: db.Int64From(src.ID), CustDest: db.Int64From(dst.ID)}
			if err := r.St.Atlas.CreateMeasurement(ctx, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// RunMeasurements submits queued measurements for a run.
func (r *Runner) RunMeasurements(ctx context.Context, run *models.AtlasRun) error {
	ms, _ := r.St.Atlas.RunMeasurements(ctx, run.ID)
	proto := 4
	if run.Protocol.Valid {
		proto = int(run.Protocol.Int64)
	}
	now := db.Now()
	for i := range ms {
		m := &ms[i]
		if m.AtlasID.Valid {
			continue
		}
		src, err := r.St.Customers.GetByID(ctx, m.CustSource.Int64)
		if err != nil {
			continue
		}
		probes, _ := r.St.Atlas.ProbesForCustomer(ctx, m.CustDest.Int64)
		var target string
		for _, p := range probes {
			if proto == 4 && p.V4Enabled.Bool && p.AddressV4.String != "" {
				target = p.AddressV4.String
				break
			}
			if proto == 6 && p.V6Enabled.Bool && p.AddressV6.String != "" {
				target = p.AddressV6.String
				break
			}
		}
		if target == "" {
			continue
		}
		id, err := r.API.RequestTraceroute(ctx, src.ASN(), target, proto)
		if err != nil {
			return err
		}
		m.AtlasID, m.AtlasCreate = db.Int64From(id), db.NullTime{Time: now, Valid: true}
		_ = r.St.Atlas.UpdateMeasurement(ctx, m)
	}
	_ = r.St.Atlas.MarkRunStarted(ctx, run.ID)
	return nil
}

// UpdateMeasurements polls pending measurements (Jobs\RipeAtlas\UpdateMeasurements).
func (r *Runner) UpdateMeasurements(ctx context.Context) error {
	ms, _ := r.St.Atlas.PendingMeasurements(ctx)
	for i := range ms {
		m := &ms[i]
		if !m.AtlasID.Valid {
			continue
		}
		res, err := r.API.UpdateMeasurement(ctx, m.AtlasID.Int64)
		if err != nil {
			continue
		}
		m.AtlasState = db.StringOrNull(res.Status.Name)
		switch res.Status.Name {
		case "Stopped", "Failed", "No suitable probes":
			if !m.AtlasStart.Valid {
				m.AtlasStart = db.NullTime{Time: db.Now(), Valid: true}
			}
			m.AtlasStop = db.NullTime{Time: db.Now(), Valid: true}
			if res.Status.Name == "Stopped" {
				if data, err := r.API.MeasurementResults(ctx, m.AtlasID.Int64); err == nil {
					m.AtlasData = models.JSON{"results": json.RawMessage(data)}
				}
			}
		case "Ongoing", "Scheduled":
			if m.AtlasStart.Valid && time.Since(m.AtlasStart.Time) > 120*time.Minute {
				m.AtlasState = db.NullStringFrom("ABANDONNED")
				m.AtlasStop = db.NullTime{Time: db.Now(), Valid: true}
				_ = r.API.Stop(ctx, m.AtlasID.Int64)
			}
		}
		_ = r.St.Atlas.UpdateMeasurement(ctx, m)
		if m.AtlasStop.Valid && m.AtlasData != nil {
			if _, err := r.Interpret(ctx, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// CompleteRequests marks runs complete once all measurements stopped.
func (r *Runner) CompleteRequests(ctx context.Context) error {
	runs, _ := r.St.Atlas.OpenRuns(ctx, false)
	for i := range runs {
		run := &runs[i]
		ms, _ := r.St.Atlas.RunMeasurements(ctx, run.ID)
		all := len(ms) > 0
		for _, m := range ms {
			if !m.AtlasStop.Valid {
				all = false
			}
		}
		if all {
			_ = r.St.Atlas.MarkRunComplete(ctx, run.ID)
		}
	}
	return nil
}

// StopAll cancels every ongoing measurement for the API key.
func (r *Runner) StopAll(ctx context.Context) (int, error) {
	ids, err := r.API.Ongoing(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if err := r.API.Stop(ctx, id); err == nil {
			n++
		}
	}
	return n, nil
}

// Interpret ports Interpretor::interpret(): derive the path (unique hop
// addresses) and whether it crossed the IXP LAN (IXP_LAN_SYM).
func (r *Runner) Interpret(ctx context.Context, m *models.AtlasMeasurement) (*models.AtlasResult, error) {
	run, err := r.St.Atlas.RunByID(ctx, m.RunID)
	if err != nil {
		return nil, err
	}
	src, _ := r.St.Customers.GetByID(ctx, m.CustSource.Int64)
	dst, _ := r.St.Customers.GetByID(ctx, m.CustDest.Int64)
	proto := 4
	if run != nil && run.Protocol.Valid {
		proto = int(run.Protocol.Int64)
	}
	lan := map[string]bool{}
	if run != nil && run.VlanID.Valid {
		if src != nil {
			for _, a := range addressesOf(r, ctx, src, run.VlanID.Int64, proto) {
				lan[a] = true
			}
		}
		if dst != nil {
			for _, a := range addressesOf(r, ctx, dst, run.VlanID.Int64, proto) {
				lan[a] = true
			}
		}
	}
	// Parse result[].result[].from per hop.
	var doc []struct {
		Result [][]struct {
			From string `json:"from"`
		} `json:"result"`
	}
	raw, _ := json.Marshal(m.AtlasData)
	_ = json.Unmarshal(raw, &doc)
	path := map[string][]string{}
	ixpx := []string{}
	for _, hw := range doc {
		for _, hop := range hw.Result {
			for _, h := range hop {
				if h.From == "" {
					continue
				}
				if lan[h.From] {
					ixpx = append(ixpx, h.From)
				}
				path[h.From] = append(path[h.From], h.From)
			}
		}
	}
	uniq := make([]string, 0, len(path))
	for k := range path {
		uniq = append(uniq, k)
	}
	if len(ixpx) > 0 {
		path["ixpx"] = ixpx
	}
	b, _ := json.Marshal(path)
	routing := ""
	if len(ixpx) > 0 {
		routing = "IXP_LAN_SYM"
	}
	res := &models.AtlasResult{MeasurementID: db.Int64From(m.ID), Routing: db.NullStringFrom(routing), Path: db.NullStringFrom(string(b))}
	_ = uniq
	return res, r.St.Atlas.UpsertResult(ctx, res)
}

func addressesOf(r *Runner, ctx context.Context, c *models.Customer, vlanID int64, proto int) []string {
	a, _ := r.St.Customers.AddressesForVlan(ctx, vlanID, c.ID, proto)
	return a
}
