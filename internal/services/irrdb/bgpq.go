// Package irrdb ports the bgpq3/bgpq4 IRR querier and the IRRDB update
// tasks (IXP\Utils\Bgpq*, IXP\Tasks\Irrdb\UpdateDb).
package irrdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"ixpm/internal/config"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
	"ixpm/internal/store"
)

// Querier runs bgpq3/bgpq4 for AS-SET resolution.
type Querier struct {
	Path    string
	Utility string // bgpq3 | bgpq4
	Whois   string
	Sources string
	Log     *slog.Logger
	// MinV4/MinV6 are the minimum subnet sizes accepted (config ixp.irrdb.min_v*_subnet_size).
	MinV4, MinV6 int
}

// NewQuerier builds the querier from config.
func NewQuerier(cfg *config.Config, log *slog.Logger) (*Querier, error) {
	util := cfg.IXP.IRRDB.Utility
	path := cfg.IXP.IRRDB.BGPQ3Path
	if util == "bgpq4" {
		path = cfg.IXP.IRRDB.BGPQ4Path
	}
	if path == "" {
		return nil, fmt.Errorf("IXP_IRRDB_%s_PATH is not configured", strings.ToUpper(util))
	}
	if _, err := exec.LookPath(path); err != nil {
		return nil, fmt.Errorf("%s is not executable / not in PATH (IXP_IRRDB_%s_PATH)", path, strings.ToUpper(util))
	}
	return &Querier{Path: path, Utility: util, Log: log, MinV4: 24, MinV6: 48}, nil
}

// SetWhois / SetSources apply the IRRDB config's host/source.
func (q *Querier) SetWhois(host, sources string) {
	q.Whois, q.Sources = host, sources
}

// ErrProcess mirrors IXP\Exceptions\ProcessException.
type ErrProcess struct {
	Cmd    string
	Err    error
	Output string
}

func (e ErrProcess) Error() string { return fmt.Sprintf("%s failed: %v: %s", e.Cmd, e.Err, e.Output) }

func (q *Querier) run(ctx context.Context, args []string) ([]byte, error) {
	full := []string{}
	if q.Whois != "" {
		full = append(full, "-h", q.Whois)
	}
	if q.Sources != "" {
		full = append(full, "-S", q.Sources)
	}
	full = append(full, args...)
	cmdCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(cmdCtx, q.Path, full...).CombinedOutput()
	if q.Log != nil {
		q.Log.Debug("[BGPQ] executing: " + q.Path + " " + strings.Join(full, " "))
	}
	if err != nil {
		return nil, ErrProcess{Cmd: q.Path + " " + strings.Join(full, " "), Err: err, Output: string(out)}
	}
	return out, nil
}

// GetPrefixList mirrors BgpqBase::getPrefixList(): bgpq -l pl -j -m <min> [-6] <AS>.
func (q *Querier) GetPrefixList(ctx context.Context, asmacro string, proto int) ([]string, error) {
	min := q.MinV4
	if proto == 6 {
		min = q.MinV6
	}
	args := []string{"-l", "pl", "-j", "-m", fmt.Sprint(min), asmacro}
	if proto == 6 {
		args = append([]string{"-6"}, args...)
	}
	out, err := q.run(ctx, args)
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("Could not decode JSON response from %s", q.Utility)
	}
	pl, ok := doc["pl"]
	if !ok {
		return nil, fmt.Errorf("Named prefix list [pl] expected in decoded JSON but not found!")
	}
	var rows []struct {
		Prefix string `json:"prefix"`
	}
	if err := json.Unmarshal(pl, &rows); err != nil {
		// bgpq3 may emit a bare list of strings.
		var list []string
		if err2 := json.Unmarshal(pl, &list); err2 == nil {
			return list, nil
		}
		return nil, fmt.Errorf("Could not decode JSON response from %s", q.Utility)
	}
	out2 := make([]string, 0, len(rows))
	for _, r := range rows {
		out2 = append(out2, r.Prefix)
	}
	return out2, nil
}

// GetAsnList mirrors BgpqBase::getAsnList(): bgpq -3j -l pl -f 999 <AS>.
func (q *Querier) GetAsnList(ctx context.Context, asmacro string, proto int) ([]int64, error) {
	out, err := q.run(ctx, []string{"-3j", "-l", "pl", "-f", "999", asmacro})
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("Could not decode JSON response from %s", q.Utility)
	}
	pl, ok := doc["pl"]
	if !ok {
		return nil, fmt.Errorf("Named prefix list [pl] expected in decoded JSON but not found!")
	}
	var list []int64
	if err := json.Unmarshal(pl, &list); err != nil {
		return nil, fmt.Errorf("Could not decode JSON response from %s", q.Utility)
	}
	return list, nil
}

// UpdateResult reports one customer's update.
type UpdateResult struct {
	Wiped    bool
	V4, V6   ProtoResult
	NetTime  time.Duration
	DBTime   time.Duration
	ProcTime time.Duration
	Msg      string
}

// ProtoResult per protocol counts.
type ProtoResult struct {
	Count     int
	Stale     []string
	New       []string
	DBUpdated bool
}

// Updater runs the ASN / prefix update for customers.
type Updater struct {
	Q   *Querier
	St  *store.Store
	Log *slog.Logger
	// Type is "asn" or "prefix".
	Type string
	// Alert sends operator alerts on failure (optional).
	Alert func(customer string, err error)
}

// Validate checks a value (ASN or CIDR).
func (u *Updater) Validate(v string, proto int) bool {
	if u.Type == "asn" {
		var n int64
		if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n <= 0 || n > 4294967294 {
			return false
		}
		return true
	}
	if proto == 6 {
		return netutil.IsIPv6CIDR(v)
	}
	return netutil.IsIPv4CIDR(v)
}

// Update runs the update for a customer (both protocols).
func (u *Updater) Update(ctx context.Context, c *models.Customer) (*UpdateResult, error) {
	res := &UpdateResult{}
	protoStart := 4
	protoEnd := 6
	irrCfg, _ := u.St.Irrdb.IrrdbConfigByID(ctx, c.IrrdbID.Int64)
	for proto := protoStart; proto <= protoEnd; proto++ {
		rsClient, _ := u.St.Customers.RouteServerClient(ctx, c.ID, proto)
		filtered, _ := u.St.Customers.IRRDBFiltered(ctx, c.ID)
		if irrCfg == nil || !rsClient || !filtered {
			// Not an RS client / not filtered: wipe entries and forget cache.
			_ = u.St.Irrdb.DeleteForCustomer(ctx, c.ID, proto, u.Type)
			continue
		}
		u.Q.SetWhois(irrCfg.Host.String, irrCfg.Source.String)
		macro, _ := c.AsMacro(proto, "AS", false)
		netStart := time.Now()
		var fromIRRDB []string
		var err error
		if u.Type == "asn" {
			asns, e := u.Q.GetAsnList(ctx, macro, proto)
			err = e
			for _, a := range asns {
				fromIRRDB = append(fromIRRDB, fmt.Sprint(a))
			}
		} else {
			fromIRRDB, err = u.Q.GetPrefixList(ctx, macro, proto)
		}
		res.NetTime += time.Since(netStart)
		if err != nil {
			return res, err
		}
		// Validate.
		valid := fromIRRDB[:0]
		for _, v := range fromIRRDB {
			if u.Validate(v, proto) {
				valid = append(valid, v)
			}
		}
		// Refuse to wipe a non-empty DB set on an empty IRRDB response.
		existing, _ := u.St.Irrdb.ForCustomerAndProtocol(ctx, c.ID, proto, u.Type)
		if len(valid) == 0 && len(existing) > 0 {
			if u.Log != nil {
				u.Log.Warn("IRRDB returned empty set for a customer with existing entries; refusing to wipe", "cust", c.Name.String, "proto", proto, "type", u.Type)
			}
			if proto == 4 {
				res.V4 = ProtoResult{Count: len(existing)}
			} else {
				res.V6 = ProtoResult{Count: len(existing)}
			}
			continue
		}
		dbStart := time.Now()
		diff, updated, err := u.St.Irrdb.ApplySet(ctx, c.ID, proto, u.Type, valid)
		if err != nil {
			return res, err
		}
		_ = u.St.Irrdb.UpdateLog(ctx, c.ID, u.Type, proto)
		res.DBTime += time.Since(dbStart)
		pr := ProtoResult{Count: len(valid), Stale: diff.Stale, New: diff.New, DBUpdated: updated}
		if proto == 4 {
			res.V4 = pr
		} else {
			res.V6 = pr
		}
	}
	res.ProcTime = res.NetTime + res.DBTime
	return res, nil
}

// FormatResult renders "abbrev: [IPv4: N total; S stale; N new; DB updated|not updated] [IPv6: ...]".
func FormatResult(c *models.Customer, r *UpdateResult) string {
	f := func(n int, p ProtoResult) string {
		db := "not updated"
		if p.DBUpdated {
			db = "updated"
		}
		return fmt.Sprintf("IPv%d: %d total; %d stale; %d new; DB %s", n, p.Count, len(p.Stale), len(p.New), db)
	}
	return fmt.Sprintf("%s: [%s] [%s]", c.AbbreviatedName.String, f(4, r.V4), f(6, r.V6))
}
