// Package validation ports IXP Manager's validation suites
// (IXP\Services\Validation\Validators\*) to Go: each validator runs a set of
// checks against a backend that records results with a severity. The admin
// "Validation" screen runs them on demand.
package validation

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Severity levels (Validation\Enums\Severity).
const (
	SevDebug      = "debug"
	SevInfo       = "info"
	SevSuggestion = "suggestion"
	SevWarning    = "warning"
	SevError      = "error"
)

// AdditionalInfo is a text or URL element attached to a result.
type AdditionalInfo struct {
	Type string `json:"type"` // text | url
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// Result is one check outcome.
type Result struct {
	Message        string           `json:"message"`
	Severity       string           `json:"severity"`
	AdditionalInfo []AdditionalInfo `json:"additional_info"`
	DocsURL        string           `json:"docs_url"`
	SettingsURL    string           `json:"settings_url"`
}

// Software records a detected software version.
type Software struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Backend collects the results of one validator run.
type Backend struct {
	Results  []Result
	Software []Software
	cfg      *config.Config
}

func (b *Backend) add(sev, msg string) *Result {
	r := Result{Message: msg, Severity: sev, AdditionalInfo: []AdditionalInfo{}}
	b.Results = append(b.Results, r)
	return &b.Results[len(b.Results)-1]
}

func (b *Backend) Debug(msg string) *Result      { return b.add(SevDebug, msg) }
func (b *Backend) Info(msg string) *Result       { return b.add(SevInfo, msg) }
func (b *Backend) Suggestion(msg string) *Result { return b.add(SevSuggestion, msg) }
func (b *Backend) Warning(msg string) *Result    { return b.add(SevWarning, msg) }
func (b *Backend) Error(msg string) *Result      { return b.add(SevError, msg) }

// WithDocsPath links a documentation page.
func (r *Result) WithDocsPath(path string) *Result {
	p := strings.Trim(path, "/")
	if p == "" {
		r.DocsURL = "https://docs.ixpmanager.org/" + config.DocumentationVersion + "/"
		return r
	}
	base, anchor, hasAnchor := strings.Cut(p, "#")
	if hasAnchor {
		r.DocsURL = "https://docs.ixpmanager.org/" + config.DocumentationVersion + "/" + base + "/#" + anchor
	} else {
		r.DocsURL = "https://docs.ixpmanager.org/" + config.DocumentationVersion + "/" + base + "/"
	}
	return r
}

// WithSettingsLink links a settings panel field.
func (r *Result) WithSettingsLink(panel, field string) *Result {
	r.SettingsURL = "/admin/settings#" + panel + (func() string {
		if field != "" {
			return "/" + field
		}
		return ""
	})()
	return r
}

// AddText appends a text element.
func (r *Result) AddText(text string) *Result {
	r.AdditionalInfo = append(r.AdditionalInfo, AdditionalInfo{Type: "text", Text: text})
	return r
}

// AddURL appends a link element.
func (r *Result) AddURL(url, text string) *Result {
	r.AdditionalInfo = append(r.AdditionalInfo, AdditionalInfo{Type: "url", Text: text, URL: url})
	return r
}

// Validator is one suite.
type Validator struct {
	Name        string
	Description string
	Priority    int
	Run         func(ctx context.Context, b *Backend)
}

// Suite is a validator plus its run output.
type Suite struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Results     []Result   `json:"results"`
	Software    []Software `json:"software"`
}

// Service runs all validators.
type Service struct {
	Cfg     *config.Config
	DB      *sql.DB
	BaseDir string
	EnvPath string
	// HTTPClient is used for outbound checks (own login page, ixpmanager.org, GitHub).
	HTTPClient *http.Client
	Version    string
}

// Validators returns the validators in priority order.
func (s *Service) Validators() []Validator {
	return []Validator{
		{"Basic validations", "Perform some basic system checks", 0, s.basic},
		{"Cache", "Check cache configuration", 1, s.cache},
		{"UI features", "Check optional UI features", 2, s.uiFeatures},
		{"Contact groups", "Check contact group configuration", 3, s.contactGroups},
		{"Patch Panels", "Check patch panel configuration", 4, s.patchPanel},
		{"Grapher", "Check grapher backend configuration", 5, s.grapher},
		{"Security settings", "Check security settings are properly configured.", 10, s.security},
		{"Scheduler Task validator", "Checks the IXP Manager task scheduler is running.", 13, s.scheduledTasks},
		{"Nagios", "Check Nagios monitoring configuration", 20, s.nagios},
		{"AS112", "Check AS112 configuration", 30, s.as112},
		{"RPKI for Router Configuration", "Check router configuration", 40, s.router},
		{"PeeringDB", "Check PeeringDB configuration", 50, s.peeringDb},
		{"IXP Manager Registration", "Check whether your IXP is registered on ixpmanager.org", 60, s.registered},
		{"IXP Manager Version", "Check for a newer IXP Manager release", 70, s.latestVersion},
	}
}

// RunAll runs every validator and returns the suites.
func (s *Service) RunAll(ctx context.Context) []Suite {
	out := []Suite{}
	for _, v := range s.Validators() {
		out = append(out, s.Run(ctx, v))
	}
	return out
}

// Run runs one validator.
func (s *Service) Run(ctx context.Context, v Validator) Suite {
	b := &Backend{cfg: s.Cfg, Results: []Result{}, Software: []Software{}}
	done := make(chan struct{})
	go func() {
		defer func() {
			if r := recover(); r != nil {
				b.Error(fmt.Sprintf("%s: internal error: %v", v.Name, r))
			}
			close(done)
		}()
		v.Run(ctx, b)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		b.Error(v.Name + ": timed out")
	}
	return Suite{Name: v.Name, Description: v.Description, Results: b.Results, Software: b.Software}
}

// ---------------------------------------------------------------------------
// suites
// ---------------------------------------------------------------------------

var mysqlManifest = struct{ Min, Recommended, Max string }{"8.0.0", "8.0.", ""}

func versionLess(a, b string) bool {
	var ai, bi []int
	for _, p := range strings.Split(a, ".") {
		var n int
		fmt.Sscanf(strings.TrimSpace(p), "%d", &n)
		ai = append(ai, n)
	}
	for _, p := range strings.Split(b, ".") {
		var n int
		fmt.Sscanf(strings.TrimSpace(p), "%d", &n)
		bi = append(bi, n)
	}
	for i := 0; i < len(ai) || i < len(bi); i++ {
		var x, y int
		if i < len(ai) {
			x = ai[i]
		}
		if i < len(bi) {
			y = bi[i]
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func (s *Service) basic(ctx context.Context, b *Backend) {
	b.Software = append(b.Software, Software{"Go", strings.TrimPrefix(runtime.Version(), "go")})
	// .env
	raw, err := os.ReadFile(s.EnvPath)
	if err != nil {
		b.Error(".env file does not exist")
	} else {
		b.Info(".env file exists")
		if strings.TrimSpace(string(raw)) == "" {
			b.Error(".env file is empty")
		}
	}
	if s.Cfg.App.Key == "" {
		b.Error("APP_KEY is not set in .env")
	} else {
		b.Info("APP_KEY is set in .env")
	}
	if s.Cfg.App.Debug {
		b.Warning("APP_DEBUG is enabled")
	} else {
		b.Info("APP_DEBUG is disabled")
	}
	if s.Cfg.App.Env != "production" {
		b.Warning("APP_ENV is not set to production")
	} else {
		b.Info("APP_ENV is set to production")
	}
	// MySQL version + schema
	var version string
	if err := s.DB.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
		b.Error("Failed to query for MySQL server version: " + err.Error())
	} else {
		b.Software = append(b.Software, Software{"MySQL", version})
		switch {
		case versionLess(version, mysqlManifest.Min):
			b.Error("MySQL version " + mysqlManifest.Min + " or higher required (" + version + " found)")
		case mysqlManifest.Max != "" && versionLess(mysqlManifest.Max, version):
			b.Error("MySQL version exceeds max supported version " + mysqlManifest.Max + " (" + version + " found)")
		case !strings.HasPrefix(version, mysqlManifest.Recommended):
			b.Warning("Not running a recommended MySQL version. (" + version + " found)")
		default:
			b.Info("Running a supported MySQL version (" + version + "). Version is a recommended version")
		}
	}
	var migration string
	if err := s.DB.QueryRowContext(ctx, "SELECT migration FROM migrations ORDER BY id DESC LIMIT 1").Scan(&migration); err != nil {
		b.Error("failed to determine schema version: " + err.Error())
	} else {
		b.Software = append(b.Software, Software{"DB Schema", migration})
	}
	// writable storage directories (the Go equivalents of Laravel's storage/ tree)
	dirs := []string{"storage", "storage/docstore", "storage/docstore_customers", "storage/files", "storage/files/ppp", "storage/grapher", "storage/tmp"}
	var ok, fail []string
	for _, d := range dirs {
		p := filepath.Join(s.BaseDir, d)
		if err := os.MkdirAll(p, 0o750); err != nil {
			fail = append(fail, d)
			continue
		}
		if f, err := os.CreateTemp(p, ".ixpm-write-test-*"); err == nil {
			f.Close()
			os.Remove(f.Name())
			ok = append(ok, d)
		} else {
			fail = append(fail, d)
		}
	}
	if len(fail) > 0 {
		b.Error("Missing directory write permission for some storage directories:").AddText(strings.Join(fail, ", "))
	}
	if len(ok) > 0 {
		b.Info("All directory write permission tests passed").AddText(strings.Join(ok, ", "))
	}
}

func (s *Service) cache(ctx context.Context, b *Backend) {
	b.Info("Default cache driver is in-process memory (Go)").WithDocsPath("features/cache/")
}

func (s *Service) uiFeatures(ctx context.Context, b *Backend) {
	if s.Cfg.IXP.AS112UIActive {
		b.Info("AS112 UI is enabled.")
	} else {
		b.Suggestion("Did you know IXP Manager can help you run an AS112 service?").WithDocsPath("features/as112/").WithSettingsLink("frontend_controllers", "as112")
	}
	if !s.Cfg.IXPFe.Frontend.Disabled["filtered-prefixes"] {
		b.Info("Filtered Prefixes UI is enabled.")
	} else {
		b.Suggestion("Did you know IXP Manager has a UI to find filtered prefixes for your route server hosts?").WithDocsPath("features/filtered-prefixes/").WithSettingsLink("frontend_controllers", "filtered-prefixes")
	}
	if !s.Cfg.IXPFe.Frontend.Disabled["settings"] {
		b.Info("Settings UI is enabled.")
	} else {
		b.Suggestion("Did you know there is a UI for editing the IXP Manager .env file?").WithSettingsLink("frontend_controllers", "settings")
	}
	if !s.Cfg.IXPFe.Frontend.Disabled["lg"] {
		b.Info("Looking Glass UI is enabled.")
	} else {
		b.Suggestion("Did you know IXP Manager has a built in Looking Glass UI?").WithDocsPath("features/looking-glass/").WithSettingsLink("frontend_controllers", "lg")
	}
}

func (s *Service) contactGroups(ctx context.Context, b *Backend) {
	if len(s.Cfg.ContactGroup.Types) > 0 {
		b.Info("Contact groups file was found")
		for k, v := range s.Cfg.ContactGroup.Types {
			if k == "" || v == "" {
				b.Error("The key/value pairs in contact groups configuration must be strings")
				return
			}
		}
		return
	}
	b.Debug("Contact groups file not found")
}

func (s *Service) patchPanel(ctx context.Context, b *Backend) {
	var n int
	_ = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM patch_panel").Scan(&n)
	if n == 0 {
		b.Suggestion("Did you know IXP Manager can help you manage your patch panels?").WithDocsPath("features/patch-panels/")
		return
	}
	b.Info(fmt.Sprintf("Found %d patch panels", n))
}

func (s *Service) grapher(ctx context.Context, b *Backend) {
	g := s.Cfg.Grapher
	if len(g.Backends) == 0 {
		b.Warning("No backends configured")
	} else if len(g.Backends) == 1 && g.Backends[0] == "dummy" {
		b.Warning("Only the dummy backend is active.")
	} else {
		b.Info("Backends enabled: " + strings.Join(g.Backends, ", "))
	}
	for _, be := range g.Backends {
		switch be {
		case "dummy":
			if g.Dummy.LogDir == "" {
				b.Error("dummy backend logdir must point to a directory.")
			} else if st, err := os.Stat(g.Dummy.LogDir); err != nil || !st.IsDir() {
				b.Error("dummy backend logdir does not exist.")
			} else if !readable(g.Dummy.LogDir) {
				b.Error("No permissions to read dummy backends logdir.")
			}
		case "mrtg":
			if g.MRTG.DBType != "log" && g.MRTG.DBType != "rrd" {
				b.Error("MRTG dbtype is not 'log' or 'rrd'.")
			}
			if g.MRTG.LogDir == "" {
				b.Error("MRTG logdir is not set to a directory.")
			} else if st, err := os.Stat(g.MRTG.LogDir); err != nil || !st.IsDir() {
				b.Error("MRTG logdir does not exist.")
			} else if !readable(g.MRTG.LogDir) {
				b.Error("No permissions to read mrtg logdir.")
			}
		case "sflow":
			if g.Sflow.Root == "" {
				b.Error("Sflow root is not set to a directory.")
			} else if st, err := os.Stat(g.Sflow.Root); err != nil || !st.IsDir() {
				b.Error("Sflow root does not exist.")
			} else if !readable(g.Sflow.Root) {
				b.Error("No read permissions for sflow root.")
			}
		case "smokeping":
			if g.Smokeping.URL == "" {
				b.Warning("Smokeping backend active but no URL configured")
			}
		}
	}
}

func readable(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	_, err = f.Readdirnames(1)
	f.Close()
	return err == nil || os.IsNotExist(err)
}

func (s *Service) security(ctx context.Context, b *Backend) {
	siteWide2FA := s.Cfg.Google2FA.Enabled && s.Cfg.Google2FA.EnforceForUsers == models.AuthCustUser
	if s.Cfg.Password.MinimumLength < 15 && !siteWide2FA {
		r := b.Warning("The password policy minimum length should be at least 15 characters unless 2FA is enforced for all users.")
		switch {
		case !s.Cfg.Google2FA.Enabled:
			r.AddText("To safely use a lower password length, 2FA needs to be turned on")
		case s.Cfg.Google2FA.EnforceForUsers != models.AuthCustUser:
			r.AddText("To safely use a lower password length, 2FA needs to be enforced for all user levels")
		}
	}
	if s.Cfg.IXPAPI.UnsecuredAPIAccess {
		b.Error("Unsecured API Access is enabled - this is strongly discouraged, and support will be removed in a future release. Update any dependent software and disable this ASAP.").WithDocsPath("install/security/#securing-administrative-functions").WithSettingsLink("auth", "unsecured_api_access")
	} else {
		b.Info("Unsecured API Access is disabled.")
	}
	if s.Cfg.IXPAPI.AllowAPIKeysGetParameter {
		b.Error("Passing API Keys as a GET parameter is enabled - this is strongly discouraged, and support for this will be removed in a future release. Update any dependent software and disable this ASAP.").WithDocsPath("install/security/#api-key-as-get-parameter").WithSettingsLink("auth", "api_key_via_get")
	} else {
		b.Info("Passing API Keys as a GET parameter is disabled.")
	}
	// HTTP header checks against our own login page.
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(s.Cfg.App.URL, "/")+"/login", nil)
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		b.Warning("Failed to load IXP Manager login page for HTTP check. This is to be expected in some configurations.")
		return
	}
	defer resp.Body.Close()
	if hsts := resp.Header.Get("Strict-Transport-Security"); hsts == "" {
		b.Error("Your server is missing the Strict-Transport-Security header.").WithDocsPath("install/security/#strict-transport-security")
	} else {
		b.Info("Strict-Transport-Security header is set").AddText(hsts)
	}
	if fo := resp.Header.Get("X-Frame-Options"); fo == "" {
		b.Error("Your server is missing the X-Frame-Options header.").WithDocsPath("install/security/#x-frame-options-and-content-security-policy-frame-ancestors")
	} else {
		b.Info("X-Frame-Options header is set").AddText(fo)
	}
}

func (s *Service) scheduledTasks(ctx context.Context, b *Backend) {
	var lastRun db.NullTime
	err := s.DB.QueryRowContext(ctx, "SELECT last_run_at FROM task_last_run WHERE task_key = ?", models.TaskSchedulerCronJob).Scan(&lastRun)
	if err == sql.ErrNoRows || (err == nil && !lastRun.Valid) {
		b.Error("No record of task scheduler running - your automated tasks are not running!").WithDocsPath("features/cronjobs/")
	} else if err != nil {
		b.Error("Failed to read task scheduler status: " + err.Error())
	} else if time.Since(lastRun.Time) > 10*time.Minute {
		b.Error("Task scheduler hasn't run for 10 minutes - your automated tasks are not running!").WithDocsPath("features/cronjobs/")
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT task_key, parameters, last_run_at FROM task_last_run ORDER BY task_key")
	if err != nil {
		b.Error("Failed to read task history: " + err.Error())
		return
	}
	defer rows.Close()
	n := 0
	r := b.Info("Task history is being tracked")
	for rows.Next() {
		var key, params string
		var at db.NullTime
		if err := rows.Scan(&key, &params, &at); err != nil {
			continue
		}
		n++
		if params != "" {
			r.AddText(fmt.Sprintf("%s with parameters %s last ran at %s", key, params, at.Time.Format(time.RFC3339)))
		} else {
			r.AddText(fmt.Sprintf("%s last ran at %s", key, at.Time.Format(time.RFC3339)))
		}
	}
	if n == 0 {
		b.Results = b.Results[:len(b.Results)-1]
		b.Warning("Task history table is empty")
	}
}

func (s *Service) nagios(ctx context.Context, b *Backend) {
	keys := []string{models.TaskNagiosCustomers, models.TaskNagiosSwitches, models.TaskNagiosBirdseyeDaemons, models.TaskNagiosBirdseyeBGPSessions}
	any := false
	for _, key := range keys {
		rows, err := s.DB.QueryContext(ctx, "SELECT parameters, last_run_at FROM task_last_run WHERE task_key = ?", key)
		if err != nil {
			continue
		}
		found, stale := 0, 0
		for rows.Next() {
			var params string
			var at db.NullTime
			if rows.Scan(&params, &at) != nil {
				continue
			}
			found++
			if !at.Valid || time.Since(at.Time) > 26*time.Hour {
				stale++
			}
		}
		rows.Close()
		if found == 0 {
			continue
		}
		any = true
		if stale > 0 {
			b.Warning("Nagios configuration task " + key + " has not run for over a day - is the task scheduler running?").WithDocsPath("features/nagios/")
		} else {
			b.Info("Nagios configuration is being generated (" + key + ")")
		}
	}
	if !any {
		b.Suggestion("Did you know IXP Manager can generate nagios configuration to monitor your customers VLAN interfaces, switches and Bird's eye daemons?").WithDocsPath("features/nagios/")
	}
}

func (s *Service) as112(ctx context.Context, b *Backend) {
	var n int
	_ = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM routers WHERE type = ?", models.RouterTypeAS112).Scan(&n)
	if !s.Cfg.IXP.AS112UIActive {
		if n > 0 {
			b.Suggestion("Did you know that IXP Manager has an AS112 UI?").WithDocsPath("features/as112/").WithSettingsLink("frontend_controllers", "as112")
		}
		return
	}
	if n == 0 {
		b.Error("AS112 enabled but no AS112 routers setup").WithDocsPath("features/as112/")
		return
	}
	b.Info(fmt.Sprintf("Found %d AS112 router(s)", n))
}

func (s *Service) router(ctx context.Context, b *Backend) {
	var rsCount int
	_ = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM routers WHERE type = ?", models.RouterTypeRouteServer).Scan(&rsCount)
	rpki1, rpki2 := s.Cfg.IXP.RPKI.RTR1.Host, s.Cfg.IXP.RPKI.RTR2.Host
	if rsCount == 0 {
		b.Suggestion("Did you know that IXP Manager can generate configuration for route servers?").WithDocsPath("features/route-servers/")
	} else {
		b.Info("Found route servers configured")
		var noRpki int
		_ = s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM routers WHERE type = ? AND rpki = 0", models.RouterTypeRouteServer).Scan(&noRpki)
		switch {
		case rpki1 == "" && rpki2 == "":
			b.Suggestion("Did you know IXP Manager supports RPKI for route server configuration?").WithDocsPath("features/rpki/").WithSettingsLink("route_servers", "rs_rpki_rtr1_host")
		case rpki1 == "":
			b.Error("RPKI RTR1 is the primary RPKI server, RTR2 is secondary/fallback. Without RTR1 your configuration won't use RPKI!").WithSettingsLink("route_servers", "rs_rpki_rtr1_host")
		case rpki2 == "":
			b.Suggestion("A second RPKI instance is recommended for redundancy.").WithDocsPath("features/rpki/").WithSettingsLink("route_servers", "rs_rpki_rtr1_host")
		default:
			b.Info("Found RPKI hosts configured")
		}
		if (rpki1 != "" || rpki2 != "") && noRpki > 0 {
			b.Warning("RPKI enabled but found Route Servers without RPKI enabled").WithDocsPath("features/rpki/")
		}
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id, handle, name, api_type, api, quarantine, updated_at FROM routers ORDER BY id")
	if err != nil {
		b.Error("Failed to load routers: " + err.Error())
		return
	}
	defer rows.Close()
	var noLG []string
	for rows.Next() {
		var id int64
		var handle, name string
		var apiType int
		var api db.NullString
		var quarantine db.NullBool
		var updated db.NullTime
		if err := rows.Scan(&id, &handle, &name, &apiType, &api, &quarantine, &updated); err != nil {
			continue
		}
		if quarantine.Bool {
			continue
		}
		if apiType == 0 {
			noLG = append(noLG, name)
		} else if !api.Valid || api.String == "" {
			b.Error("Router " + handle + " has Looking Glass API type configured, but API endpoint is empty").WithDocsPath("features/looking-glass/")
		}
		if !updated.Valid {
			b.Warning("Router " + handle + " has not been updated - are you using the router configuration API?")
		} else if time.Since(updated.Time) > 24*time.Hour {
			b.Error("Router " + handle + " has not updated for over 24 hours! Is this out of date?")
		}
	}
	if len(noLG) > 0 {
		r := b.Warning("We recommend configuring Looking Glass on all routers - some found without").WithDocsPath("features/looking-glass/")
		for _, n := range noLG {
			r.AddText(n)
		}
	}
	vlis, err := s.DB.QueryContext(ctx, `SELECT vli.id, c.name FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid JOIN cust c ON c.id = vi.custid
		WHERE vli.rsclient = 1 AND vli.irrdbfilter = 0 AND c.id IN (SELECT id FROM cust WHERE `+models.CustScope(models.SQLCustCurrent, "cust")+` AND `+models.CustScope(models.SQLCustActive, "cust")+`) LIMIT 5`)
	if err == nil {
		type vf struct {
			id   int64
			name string
		}
		var list []vf
		for vlis.Next() {
			var x vf
			if vlis.Scan(&x.id, &x.name) == nil {
				list = append(list, x)
			}
		}
		vlis.Close()
		if len(list) > 0 {
			r := b.Error("Found customer VLAN's that are route server clients without IRRDB filtering enabled!").WithDocsPath("usage/interfaces/#general-vlan-settings")
			r.AddText("VLAN Interfaces (max 5 returned):")
			for _, x := range list {
				r.AddURL(fmt.Sprintf("/admin/interfaces/%d", x.id), fmt.Sprintf("Vlan Interface %d (%s)", x.id, x.name))
			}
		}
	}
}

func (s *Service) peeringDb(ctx context.Context, b *Backend) {
	if !s.Cfg.Auth.PeeringDBEnabled {
		b.Suggestion("Did you know that IXP Manager supports Login with PeeringDb?").WithDocsPath("features/peeringdb-oauth/")
	} else {
		b.Info("Login with PeeringDB is enabled")
		if s.Cfg.Services.PeeringDB.ClientID == "" || s.Cfg.Services.PeeringDB.ClientSecret == "" || s.Cfg.Services.PeeringDB.Redirect == "" {
			b.Error("PeeringDB OAUTH settings are not complete. Please check your service settings.")
		}
	}
	if s.Cfg.IXPAPI.PeeringDB.APIKey == "" {
		b.Suggestion("We recommend configuring a PeeringDB API key for reduced rate limits.")
		return
	}
	b.Info("PeeringDB API key is correctly set.")
	base := strings.TrimRight(s.Cfg.IXPAPI.PeeringDB.URL, "/")
	if base == "" {
		base = "https://www.peeringdb.com"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/net?limit=1", nil)
	req.Header.Set("Authorization", "Api-Key "+s.Cfg.IXPAPI.PeeringDB.APIKey)
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		b.Error("Error while performing PeeringDB API request: " + err.Error())
		return
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401:
		b.Error("Received 401 Not Authorized from PeeringDB. Please ensure your API key is correct.")
	case resp.StatusCode >= 500:
		b.Error(fmt.Sprintf("Error performing PeeringDB test API call! (HTTP status %d)", resp.StatusCode))
	case resp.StatusCode >= 400:
		b.Error(fmt.Sprintf("Error while performing PeeringDB API request (HTTP status %d)", resp.StatusCode))
	default:
		b.Info("PeeringDB API integration is successful")
	}
}

func (s *Service) registered(ctx context.Context, b *Backend) {
	type infra struct {
		ID      int64
		Name    string
		PDBID   int64
		IXFID   int64
		Exclude bool
	}
	var infras []infra
	rows, err := s.DB.QueryContext(ctx, "SELECT id, name, COALESCE(peeringdb_ix_id,0), COALESCE(ixf_ix_id,0), exclude_from_ixf_export FROM infrastructure ORDER BY name")
	if err != nil {
		b.Error("Failed to load infrastructures: " + err.Error())
		return
	}
	for rows.Next() {
		var i infra
		if rows.Scan(&i.ID, &i.Name, &i.PDBID, &i.IXFID, &i.Exclude) == nil {
			infras = append(infras, i)
		}
	}
	rows.Close()
	var eligible []infra
	for _, i := range infras {
		if !i.Exclude {
			eligible = append(eligible, i)
		}
	}
	if len(infras) > 0 && len(eligible) == 0 {
		b.Info("All infrastructures are excluded from ixf-export").WithDocsPath("features/ixf-export/")
		return
	}
	if len(eligible) == 0 {
		return
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", s.Cfg.IXPManagerWebsiteURL("/js/ixp-manager-users.json"), nil)
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		b.Warning("Could not fetch registered networks from ixpmanager.org: " + err.Error())
		return
	}
	defer resp.Body.Close()
	var list struct {
		IXPList []struct {
			PeeringDBID int64 `json:"peeringdb_id"`
			IXFID       int64 `json:"ixf_id"`
		} `json:"ixp_list"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		b.Warning("Could not fetch registered networks from ixpmanager.org: " + err.Error())
		return
	}
	pdbIDs, ixfIDs := map[int64]bool{}, map[int64]bool{}
	for _, x := range list.IXPList {
		pdbIDs[x.PeeringDBID] = true
		ixfIDs[x.IXFID] = true
	}
	var toRegister, registered []infra
	for _, i := range eligible {
		if i.PDBID == 0 && i.IXFID == 0 {
			b.Info("Infrastructure " + i.Name + " has no PeeringDB ID or IXF-ID configured").WithDocsPath("features/ixf-export/")
			continue
		}
		if (i.PDBID != 0 && pdbIDs[i.PDBID]) || (i.IXFID != 0 && ixfIDs[i.IXFID]) {
			registered = append(registered, i)
		} else {
			toRegister = append(toRegister, i)
		}
	}
	if len(toRegister) > 0 {
		b.Warning("Found infrastructures not registered on ixpmanager.org!").AddURL("/admin/registration", "Register")
	}
	if len(registered) == len(eligible) {
		b.Info("All eligible infrastructures are registered on ixpmanager.org")
	}
}

func (s *Service) latestVersion(ctx context.Context, b *Backend) {
	b.Software = append(b.Software, Software{"IXP Manager", "v" + s.Version})
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/ixpmanager/ixpmanager/releases?per_page=5", nil)
	resp, err := s.HTTPClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		b.Warning("Could not fetch the latest IXP Manager release from GitHub.")
		return
	}
	defer resp.Body.Close()
	var rel []struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || len(rel) == 0 {
		b.Warning("Could not fetch the latest IXP Manager release from GitHub.")
		return
	}
	latest := strings.TrimPrefix(rel[0].TagName, "v")
	if versionLess(s.Version, latest) {
		b.Warning("A newer version of IXP Manager is available: v" + latest)
	} else if versionLess(latest, s.Version) {
		b.Info("Local IXP Manager is ahead of GitHub releases: v" + s.Version)
	} else {
		b.Info("Running latest version of IXP Manager: v" + s.Version)
	}
}
