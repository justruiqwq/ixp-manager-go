package api

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/config"
	"ixpm/internal/support"
)

// Settings screen (upstream SettingsController): edit the .env file through
// the panel / field definitions of config/ixp_fe_settings.php.

//go:embed settings_panels.json
var settingsFS embed.FS

type settingsField struct {
	ConfigKey string `json:"config_key"`
	DotenvKey string `json:"dotenv_key"`
	Type      string `json:"type"` // text | integer | textarea | radio | select
	Invert    bool   `json:"invert"`
	Rules     any    `json:"rules"`
	Name      string `json:"name"`
	DocsURL   string `json:"docs_url"`
	Help      string `json:"help"`
	Options   *struct {
		Type string            `json:"type"`
		List map[string]string `json:"list"`
	} `json:"options"`
}

type settingsPanel struct {
	Name   string                   `json:"name"`
	Title  string                   `json:"title"`
	Fields map[string]settingsField `json:"fields"`
	Order  []string                 `json:"-"`
}

type settingsDefs struct {
	Panels map[string]struct {
		Name   string          `json:"name"`
		Title  string          `json:"title"`
		Fields json.RawMessage `json:"fields"`
	} `json:"panels"`
	Order []string `json:"-"`
}

var (
	settingsOnce     bool
	settingsPanelIds []string
	settingsPanels   map[string]settingsPanel
)

// loadSettings parses the embedded definitions once.
func loadSettings() (map[string]settingsPanel, []string) {
	if settingsOnce {
		return settingsPanels, settingsPanelIds
	}
	raw, err := settingsFS.ReadFile("settings_panels.json")
	if err != nil {
		panic("settings_panels.json: " + err.Error())
	}
	var root struct {
		Panels json.RawMessage `json:"panels"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		panic("settings_panels.json: " + err.Error())
	}
	var ids []string
	var defs map[string]struct {
		Name   string          `json:"name"`
		Title  string          `json:"title"`
		Fields json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(root.Panels, &defs); err != nil {
		panic("settings_panels.json: " + err.Error())
	}
	// Preserve the file's panel / field order (PHP arrays are ordered).
	ids = orderedKeys(root.Panels)
	settingsPanels = map[string]settingsPanel{}
	for _, id := range ids {
		d := defs[id]
		p := settingsPanel{Name: d.Name, Title: d.Title, Fields: map[string]settingsField{}, Order: orderedKeys(d.Fields)}
		var fields map[string]settingsField
		if err := json.Unmarshal(d.Fields, &fields); err != nil {
			panic("settings_panels.json fields: " + err.Error())
		}
		p.Fields = fields
		settingsPanels[id] = p
	}
	settingsPanelIds = ids
	settingsOnce = true
	return settingsPanels, settingsPanelIds
}

// orderedKeys returns the top-level keys of a JSON object in document order.
func orderedKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil
	}
	var keys []string
	depth := 0
	for dec.More() || depth > 0 {
		t, err := dec.Token()
		if err != nil {
			break
		}
		switch x := t.(type) {
		case json.Delim:
			switch x {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth < 0 {
					return keys
				}
			}
		case string:
			if depth == 0 {
				keys = append(keys, x)
				// skip the field value
				var v json.RawMessage
				_ = dec.Decode(&v)
			}
		}
		if depth < 0 {
			break
		}
	}
	return keys
}

// ruleList flattens the rules definition (string "a|b" or array) into tokens.
func ruleList(r any) []string {
	switch x := r.(type) {
	case string:
		return strings.Split(x, "|")
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, strings.Split(s, "|")...)
			}
		}
		return out
	}
	return nil
}

// UISettings is GET /api/v4/ui/settings.
func (h *Handler) UISettings(w http.ResponseWriter, r *http.Request) {
	panels, ids := loadSettings()
	envPath := h.envPath()
	type fieldOut struct {
		settingsField
		ID    string `json:"id"`
		Value any    `json:"value"`
	}
	type panelOut struct {
		ID     string     `json:"id"`
		Name   string     `json:"name"`
		Title  string     `json:"title"`
		Fields []fieldOut `json:"fields"`
	}
	out := []panelOut{}
	for _, id := range ids {
		p := panels[id]
		po := panelOut{ID: id, Name: p.Name, Title: p.Title, Fields: []fieldOut{}}
		for _, fid := range p.Order {
			f := p.Fields[fid]
			v, ok := h.App.Config.SettingValue(f.ConfigKey)
			if !ok {
				v = nil
			}
			// Radios show "enabled" semantics: for inverted (DISABLED=) keys the
			// current state is "on" when the config value is false.
			if f.Type == "radio" {
				b := config.EnvValueIsTrue(fmt.Sprint(v))
				if f.Invert {
					b = !b
				}
				if v == nil {
					b = !f.Invert && false
				}
				v = b
			}
			f.Help = stripTags(f.Help)
			po.Fields = append(po.Fields, fieldOut{settingsField: f, ID: fid, Value: v})
		}
		out = append(out, po)
	}
	writable := false
	lastModified := ""
	if st, err := os.Stat(envPath); err == nil {
		writable = st.Mode().Perm()&0200 != 0
		lastModified = st.ModTime().Format("2006-01-02 15:04:05 MST")
		// try opening for append as the real writability test
		if f, err := os.OpenFile(envPath, os.O_WRONLY|os.O_APPEND, 0); err == nil {
			writable = true
			f.Close()
		} else {
			writable = false
		}
	}
	compatible, problem := "", ""
	if _, err := os.ReadFile(envPath); err != nil {
		problem, compatible = "The .env file is missing. Please create it and try again.", "missing"
	} else if content, _ := os.ReadFile(envPath); len(strings.TrimSpace(string(content))) == 0 {
		problem, compatible = "The .env file is empty. Please add some settings and try again.", "empty"
	} else if _, err := config.ParseDotEnv(string(mustRead(envPath))); err != nil {
		problem, compatible = err.Error(), "parse"
	}
	app.JSON(w, http.StatusOK, map[string]any{"panels": out, "writable": writable, "last_modified": lastModified, "problem": problem, "compatibility": compatible, "country_codes": support.CountryCodes}, false)
}

var reHTMLTag = regexp.MustCompile(`<[^>]+>`)

// stripTags removes the inline HTML the PHP config uses in help texts.
func stripTags(s string) string {
	return strings.Join(strings.Fields(reHTMLTag.ReplaceAllString(s, "")), " ")
}

func mustRead(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}

func (h *Handler) envPath() string {
	if h.App.EnvPath != "" {
		return h.App.EnvPath
	}
	return h.App.BaseDir + "/.env"
}

var (
	reEmailRule = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	reURLRule   = regexp.MustCompile(`^(https?|ftp)://[^\s]+$`)
)

// validateSettings applies the Laravel rule subset used by ixp_fe_settings.php.
func (h *Handler) validateSettings(in map[string]any, panels map[string]settingsPanel, ids []string) formErrors {
	e := formErrors{}
	for _, pid := range ids {
		p := panels[pid]
		for _, fid := range p.Order {
			f := p.Fields[fid]
			v := strings.TrimSpace(formValue(in, fid))
			rules := ruleList(f.Rules)
			required := false
			for _, rule := range rules {
				if strings.HasPrefix(rule, "required_if_accepted:") {
					other := strings.TrimPrefix(rule, "required_if_accepted:")
					// required when the referenced radio is accepted ("1")
					if formValue(in, other) == "1" {
						required = true
					}
				}
			}
			if v == "" {
				if required {
					e.add(fid, "The "+strings.ToLower(f.Name)+" field is required.")
				}
				continue
			}
			if f.Type == "radio" || hasRule(rules, "boolean") {
				switch strings.ToLower(v) {
				case "1", "0", "true", "false":
				default:
					e.add(fid, "The "+strings.ToLower(f.Name)+" field must be true or false.")
				}
				continue
			}
			for _, rule := range rules {
				name, arg := rule, ""
				if i := strings.Index(rule, ":"); i > 0 {
					name, arg = rule[:i], rule[i+1:]
				}
				label := strings.ToLower(f.Name)
				switch name {
				case "integer":
					if !isIntStr(v) {
						e.add(fid, "The "+label+" must be an integer.")
					}
				case "email":
					if !reEmailRule.MatchString(v) {
						e.add(fid, "The "+label+" must be a valid email address.")
					}
				case "url":
					if !reURLRule.MatchString(v) {
						e.add(fid, "The "+label+" format is invalid.")
					}
				case "min":
					if n, err := strconv.Atoi(arg); err == nil {
						if isIntStr(v) && app.Atoi64(v) < int64(n) {
							e.add(fid, "The "+label+" must be at least "+arg+".")
						} else if !isIntStr(v) && len(v) < n {
							e.add(fid, "The "+label+" must be at least "+arg+" characters.")
						}
					}
				case "max":
					if n, err := strconv.Atoi(arg); err == nil {
						if isIntStr(v) && app.Atoi64(v) > int64(n) {
							e.add(fid, "The "+label+" may not be greater than "+arg+".")
						} else if !isIntStr(v) && len(v) > n {
							e.add(fid, "The "+label+" may not be greater than "+arg+" characters.")
						}
					}
				case "size":
					if n, err := strconv.Atoi(arg); err == nil && len(v) != n {
						e.add(fid, "The "+label+" must be "+arg+" characters.")
					}
				case "between":
					parts := strings.Split(arg, ",")
					if len(parts) == 2 && isIntStr(v) {
						if app.Atoi64(v) < app.Atoi64(parts[0]) || app.Atoi64(v) > app.Atoi64(parts[1]) {
							e.add(fid, "The "+label+" must be between "+parts[0]+" and "+parts[1]+".")
						}
					}
				case "in":
					ok := false
					for _, x := range strings.Split(arg, ",") {
						if v == x {
							ok = true
						}
					}
					if !ok {
						e.add(fid, "The selected "+label+" is invalid.")
					}
				case "gt":
					if isIntStr(v) && isIntStr(formValue(in, arg)) && app.Atoi64(v) <= app.Atoi64(formValue(in, arg)) {
						e.add(fid, "The "+label+" must be greater than "+strings.ToLower(fieldName(panels, ids, arg))+".")
					}
				case "regex":
					re, err := regexp.Compile(strings.Trim(arg, "/"))
					if err == nil && !re.MatchString(v) {
						e.add(fid, "The "+label+" format is invalid.")
					}
				}
			}
			if f.Options != nil && f.Options.List != nil && f.Type == "select" {
				if _, ok := f.Options.List[v]; !ok {
					e.add(fid, "The selected "+strings.ToLower(f.Name)+" is invalid.")
				}
			}
		}
	}
	return e
}

func hasRule(rules []string, name string) bool {
	for _, x := range rules {
		if x == name {
			return true
		}
	}
	return false
}

func isIntStr(v string) bool {
	if v == "" {
		return false
	}
	for i, c := range v {
		if c == '-' && i == 0 && len(v) > 1 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func fieldName(panels map[string]settingsPanel, ids []string, fid string) string {
	for _, pid := range ids {
		if f, ok := panels[pid].Fields[fid]; ok {
			return f.Name
		}
	}
	return fid
}

// UISettingsUpdate is POST /api/v4/ui/settings.
func (h *Handler) UISettingsUpdate(w http.ResponseWriter, r *http.Request) {
	panels, ids := loadSettings()
	envPath := h.envPath()
	raw, err := os.ReadFile(envPath)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, "The .env file is missing. Please create it and try again.")
		return
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		app.JSONError(w, http.StatusInternalServerError, "The .env file is empty. Please add some settings and try again.")
		return
	}
	dotenv, err := config.ParseDotEnv(string(raw))
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if e := h.validateSettings(in, panels, ids); !e.ok() {
		h.respondErrors(w, e)
		return
	}
	// Compare against a configuration freshly loaded from the .env file: the file is
	// the source of truth, so a value that merely matches the in-memory state (e.g.
	// after the file was edited externally) is still written out.
	fileCfg, err := config.Load(envPath, h.App.BaseDir)
	if err != nil {
		fileCfg = h.App.Config
	}
	changes := map[string][]string{"new": {}, "changed": {}, "cleared": {}}
	for _, pid := range ids {
		p := panels[pid]
		for _, fid := range p.Order {
			f := p.Fields[fid]
			orig, _ := fileCfg.SettingValue(f.ConfigKey)
			present := hasKey(in, fid)
			v := strings.TrimSpace(formValue(in, fid))
			store := ""
			write := false
			switch {
			case f.Type == "radio" && !present:
				// not submitted: nothing enabled-specific to store
				if dotenv.Index(f.DotenvKey) >= 0 {
					dotenv.Unset(f.DotenvKey)
					changes["cleared"] = append(changes["cleared"], f.DotenvKey)
				}
				continue
			case f.Type == "radio":
				enabled := config.EnvValueIsTrue(v)
				origEnabled := config.EnvValueIsTrue(fmt.Sprint(orig))
				if f.Invert {
					origEnabled = !origEnabled
				}
				if enabled == origEnabled {
					continue
				}
				disabled := !enabled
				if f.Invert {
					store = config.EnvValueString(disabled)
				} else {
					store = config.EnvValueString(enabled)
				}
				write = true
			case !present:
				// not submitted: upstream unsets the variable
				if dotenv.Index(f.DotenvKey) >= 0 {
					dotenv.Unset(f.DotenvKey)
					changes["cleared"] = append(changes["cleared"], f.DotenvKey)
				}
				continue
			case v == "" && dotenv.Index(f.DotenvKey) < 0:
				// empty and no variable to clear: nothing to do
				continue
			default:
				if sameSettingValue(orig, v) {
					continue
				}
				store = v
				write = true
			}
			if !write {
				continue
			}
			if dotenv.Index(f.DotenvKey) >= 0 {
				changes["changed"] = append(changes["changed"], f.DotenvKey)
				dotenv.UpdateValue(f.DotenvKey, store)
			} else {
				dotenv.Set(f.DotenvKey, store)
				changes["new"] = append(changes["new"], f.DotenvKey)
			}
		}
	}
	if err := os.WriteFile(envPath, []byte(dotenv.Generate()), 0640); err != nil {
		app.JSONError(w, http.StatusInternalServerError, "Could not write to the .env file. Please check the file permissions and try again.")
		return
	}
	h.App.Log.Info(fmt.Sprintf("%s updated .env file", strings.TrimSpace(userLabel(r))), "new", changes["new"], "changed", changes["changed"], "cleared", changes["cleared"])
	// Reload the configuration so the change takes effect (PHP re-reads .env per request).
	if cfg, err := config.Load(envPath, h.App.BaseDir); err == nil {
		h.App.Config = cfg
		h.App.ResetMailer()
		if env, err := config.LoadDotEnv(envPath); err == nil {
			h.App.Env = env
		}
	} else {
		h.App.Log.Warn("settings: reloading configuration failed", "err", err.Error())
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Settings have been successfully updated", "changes": changes}, false)
}

func userLabel(r *http.Request) string {
	if u := app.UserFrom(r.Context()); u != nil {
		return u.Username.String
	}
	return ""
}

// sameSettingValue mirrors PHP's loose == between a submitted string and the config value.
func sameSettingValue(orig any, v string) bool {
	switch x := orig.(type) {
	case nil:
		return v == ""
	case bool:
		return (v == "" && !x) || config.EnvValueIsTrue(v) == x
	case int:
		return app.Atoi64(v) == int64(x)
	case int64:
		return app.Atoi64(v) == x
	}
	return fmt.Sprint(orig) == v
}
