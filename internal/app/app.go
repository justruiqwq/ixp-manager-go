// the application container: configuration, database, session manager,
// session manager, services and routes.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/mail"
	"ixpm/internal/models"
	"ixpm/internal/services/lookingglass"
	"ixpm/internal/session"
	"ixpm/internal/store"
)

// ApplicationVersion mirrors config.ApplicationVersion for templates.
const ApplicationVersion = config.ApplicationVersion

// App is the application container.
type App struct {
	Config   *config.Config
	Env      *config.Env
	DB       *db.DB
	Store    *store.Store
	Sessions *session.Manager
	Log      *slog.Logger
	// CSRFSecret signs CSRF tokens (derived from APP_KEY).
	CSRFSecret []byte
	// StartTime is set at boot (diagnostics).
	StartTime time.Time
	// BaseDir is the application root (Laravel's base_path()); storage lives under it.
	BaseDir string
	// EnvPath is the .env file the configuration was loaded from (edited by the Settings screen).
	EnvPath string
	// RouterCfg renders router configurations (wired by the server
	// package with the routercfg generator).
	RouterCfg RouterConfigRenderer
	// Grapher is the grapher service (may be nil when disabled).
	Grapher any
	// services are attached by the caller (grapher, looking glass, ...)
	services map[string]any
}

// RouterConfigRenderer renders a daemon configuration for a router.
type RouterConfigRenderer interface {
	Render(ctx context.Context, rt *models.Router) (string, error)
}

// Option customises an App at construction.
type Option func(*App) error

// WithLogger sets a logger.
func WithLogger(l *slog.Logger) Option { return func(a *App) error { a.Log = l; return nil } }

// WithEnvPath records the .env file the configuration came from.
func WithEnvPath(p string) Option { return func(a *App) error { a.EnvPath = p; return nil } }

// New builds an App from configuration, opening the database and the
// session store.
func New(cfg *config.Config, env *config.Env, baseDir string, opts ...Option) (*App, error) {
	d, err := db.Open(cfg.DB(env))
	if err != nil {
		return nil, err
	}
	a := &App{Config: cfg, Env: env, DB: d, Store: store.New(d), StartTime: time.Now(), BaseDir: baseDir, services: map[string]any{}}
	a.Log = newLogger(cfg)
	for _, o := range opts {
		if err := o(a); err != nil {
			return nil, err
		}
	}
	a.CSRFSecret = deriveKey(cfg.App.Key, "csrf")
	a.Store.PasswordResets = store.NewPasswordResetRepo(d.DB, deriveKey(cfg.App.Key, "password-resets"))
	sessStore, err := newSessionStore(cfg, baseDir)
	if err != nil {
		return nil, err
	}
	a.Sessions = session.NewManager(sessStore, session.CookieConfig{
		Name:       cfg.Auth.SessionCookie,
		Path:       cfg.Session.Path,
		Domain:     cfg.Session.Domain,
		Secure:     cfg.Session.Secure,
		HttpOnly:   cfg.Session.HttpOnly,
		SameSite:   cfg.Session.SameSite,
		Lifetime:   cfg.Session.Lifetime,
		SigningKey: deriveKey(cfg.App.Key, "cookie"),
	})
	return a, nil
}

// Close releases resources.
func (a *App) Close() error { return a.DB.Close() }

// Service registers a named service.
func (a *App) Service(name string, s any) { a.services[name] = s }

// GetService returns a registered service.
func (a *App) GetService(name string) any { return a.services[name] }

func newLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(cfg.Logging.Level) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "notice", "warning":
		level = slog.LevelWarn
	case "error", "critical", "alert", "emergency":
		level = slog.LevelError
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

func newSessionStore(cfg *config.Config, baseDir string) (session.Store, error) {
	switch cfg.Session.Driver {
	case "database":
		return nil, fmt.Errorf("database session driver requires NewWithDB; use file or array")
	case "array", "memory":
		return session.NewMemoryStore(), nil
	default: // file
		return session.NewFileStore(filepath.Join(baseDir, "storage", "framework", "sessions"))
	}
}

// UseDatabaseSessions switches to the `sessions` table store.
func (a *App) UseDatabaseSessions() { a.Sessions.Store = session.NewDBStore(a.DB.DB) }

// UseMemorySessions switches to in-process sessions (tests).
func (a *App) UseMemorySessions() { a.Sessions.Store = session.NewMemoryStore() }

// deriveKey derives a 32 byte key from the Laravel APP_KEY (base64:...)
// and a purpose label.
func deriveKey(appKey, purpose string) []byte {
	raw := strings.TrimPrefix(appKey, "base64:")
	var seed []byte
	if strings.HasPrefix(appKey, "base64:") {
		if b, err := jsonSafeDecode(raw); err == nil {
			seed = b
		}
	}
	if seed == nil {
		seed = []byte(appKey)
	}
	if len(seed) == 0 {
		seed = []byte("ixp-manager-insecure-default-key")
	}
	h := sha256.New()
	h.Write(seed)
	h.Write([]byte{0})
	h.Write([]byte(purpose))
	return h.Sum(nil)
}

func jsonSafeDecode(s string) ([]byte, error) {
	var out []byte
	err := json.Unmarshal([]byte(`"`+s+`"`), &out)
	return out, err
}

// Mailer returns the mailer.
// ResetMailer drops the cached mailer so the next Mailer() picks up the
// current (possibly reloaded) configuration.
func (a *App) ResetMailer() { delete(a.services, "mailer") }

func (a *App) Mailer() *mail.Mailer {
	if m, ok := a.services["mailer"].(*mail.Mailer); ok {
		return m
	}
	m := mail.New(a.Config)
	a.services["mailer"] = m
	return m
}

// LookupGate queries the route servers' looking glass for filtered prefixes
// for a customer (Jobs\FetchFilteredPrefixesForCustomer).
func (a *App) LookupGate(ctx context.Context, c models.Customer) ([]lookingglass.FilteredPrefix, error) {
	vlis, err := a.Store.Interfaces.VlanInterfacesForCustomer(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	clients := map[string]*lookingglass.Client{}
	vlanSeen := map[int64]bool{}
	for _, vli := range vlis {
		if !vli.IsRSClient() || vli.Vlan == nil || vli.Vlan.Private || vlanSeen[vli.VlanID.Int64] {
			continue
		}
		vlanSeen[vli.VlanID.Int64] = true
		routers, err := a.Store.Routing.LargeCommunityRouters(ctx, vli.VlanID.Int64)
		if err != nil {
			continue
		}
		for _, r := range routers {
			if r.HasAPI() {
				clients[r.Handle] = lookingglass.New(r.API.String, false)
			}
		}
	}
	out := []lookingglass.FilteredPrefix{}
	if len(clients) == 0 {
		return out, nil
	}
	found, _ := lookingglass.FetchFilteredPrefixes(ctx, clients, "ipv4", int(c.ASN()))
	for _, p := range found {
		p.Reasons = translateReasons(p.Reasons)
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Prefix < out[j].Prefix })
	return out, nil
}

func translateReasons(in []string) []string {
	out := make([]string, len(in))
	for i, r := range in {
		out[i] = lookingglass.TranslateFilteringLargeCommunity(r)
	}
	return out
}

// ContentView returns a skinned content page (resources/content/{type}/{priv}/{page})
// when present. The web package registers a loader; absent → false.
func (a *App) ContentView(kind, priv, page string) (string, bool) {
	if f, ok := a.services["contentView"].(func(kind, priv, page string) (string, bool)); ok {
		return f(kind, priv, page)
	}
	return "", false
}

// Ping verifies database connectivity.
func (a *App) Ping(ctx context.Context) error { return a.DB.PingContext(ctx) }

// URL returns APP_URL + path (Laravel url()).
func (a *App) URL(path string) string {
	return strings.TrimRight(a.Config.App.URL, "/") + "/" + strings.TrimLeft(path, "/")
}

// Route mirrors Laravel route(name, params) for templates and redirects.
func (a *App) Route(name string, params ...any) string {
	pattern, ok := routeNames[name]
	if !ok {
		return "/"
	}
	for _, p := range params {
		// Replace the first placeholder with the next parameter.
		i := strings.Index(pattern, "{")
		if i < 0 {
			break
		}
		j := strings.Index(pattern[i:], "}")
		if j < 0 {
			break
		}
		end := strings.IndexAny(pattern[i+j:], "/")
		seg := pattern[i : i+j]
		// Strip regex constraint after ":" e.g. {id:\d+}
		if c := strings.Index(seg, ":"); c >= 0 {
			seg = seg[:c]
		}
		pattern = pattern[:i] + fmt.Sprint(p) + pattern[i+j:]
		_ = end
	}
	if !strings.HasPrefix(pattern, "/") {
		pattern = "/" + pattern
	}
	return pattern
}

// routeNames maps route names to URL patterns.
var routeNames = map[string]string{}

func init() {
	// Named routes used by redirects/middleware before the web package mounts.
	registerName("login@showForm", "/login")
	registerName("login@logout", "/logout")
	registerName("dashboard@index", "/dashboard")
	registerName("admin@dashboard", "/admin/dashboard")
	registerName("2fa@showForm", "/2fa/authenticate")
	registerName("ixf-member-export", "/api/v4/member-export/ixf")
}

// registerName records a route name → pattern.
func registerName(name, pattern string) {
	if name != "" {
		routeNames[name] = pattern
	}
}
