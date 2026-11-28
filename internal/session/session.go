// Package session provides server side sessions with a signed cookie,
// flash data (for "with"/old input/alerts) and pluggable storage (file,
// database or memory).
package session

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

// Session is a single visitor's server side state.
//
//   - data     persists for the life of the session
//   - incoming holds values flashed by the previous request; each is
//     consumed the first time it is read (Laravel's flash semantics)
//   - flash    holds values set during this request for the next one
type Session struct {
	ID       string
	data     map[string]any
	incoming map[string]any
	flash    map[string]any
	dirty    bool
}

// New creates an empty session with a fresh random ID.
func New() *Session {
	return &Session{ID: newID(), data: map[string]any{}, incoming: map[string]any{}, flash: map[string]any{}, dirty: true}
}

func newID() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic("session: rand: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Get returns a value and whether it exists. Incoming (flashed) values take
// precedence and are consumed on first read.
func (s *Session) Get(key string) (any, bool) {
	if v, ok := s.incoming[key]; ok {
		delete(s.incoming, key)
		s.dirty = true
		return v, true
	}
	v, ok := s.data[key]
	return v, ok
}

// Peek reads a value without consuming flash data.
func (s *Session) Peek(key string) (any, bool) {
	if v, ok := s.incoming[key]; ok {
		return v, true
	}
	v, ok := s.data[key]
	return v, ok
}

// Has reports whether a key exists without consuming a flash.
func (s *Session) Has(key string) bool {
	if _, ok := s.incoming[key]; ok {
		return true
	}
	_, ok := s.data[key]
	return ok
}

// GetString returns a string value or def.
func (s *Session) GetString(key, def string) string {
	if v, ok := s.Get(key); ok {
		if str, ok := v.(string); ok {
			return str
		}
		return fmt.Sprint(v)
	}
	return def
}

// GetInt returns an int value or def.
func (s *Session) GetInt(key string, def int) int {
	if v, ok := s.Get(key); ok {
		switch n := v.(type) {
		case int:
			return n
		case int64:
			return int(n)
		case float64:
			return int(n)
		case json.Number:
			i, _ := n.Int64()
			return int(i)
		}
	}
	return def
}

// GetBool returns a bool value or def.
func (s *Session) GetBool(key string, def bool) bool {
	if v, ok := s.Get(key); ok {
		switch b := v.(type) {
		case bool:
			return b
		case string:
			return b == "1" || strings.EqualFold(b, "true")
		case float64:
			return b != 0
		}
	}
	return def
}

// Peek2 reads a boolean flag without consuming flash data; accepts the
// bool, int and float64 encodings JSON round trips may produce.
func (s *Session) Peek2(key string) bool {
	v, ok := s.Peek(key)
	if !ok {
		return false
	}
	switch b := v.(type) {
	case bool:
		return b
	case int:
		return b != 0
	case int64:
		return b != 0
	case float64:
		return b != 0
	case string:
		return b == "1" || strings.EqualFold(b, "true")
	}
	return false
}

// Delete2 removes a key from every store.
func (s *Session) Delete2(key string) { s.Forget(key) }

// Old returns a flashed value without consuming it (Laravel's old()).
func (s *Session) Old(key string) (any, bool) {
	v, ok := s.incoming[key]
	return v, ok
}

// OldString is Old for string values.
func (s *Session) OldString(key, def string) string {
	if v, ok := s.Old(key); ok {
		if str, ok := v.(string); ok {
			return str
		}
		return fmt.Sprint(v)
	}
	return def
}

// Set stores a value for the rest of the session.
func (s *Session) Set(key string, value any) {
	s.data[key] = value
	s.dirty = true
}

// Flash stores a value for the next request only.
func (s *Session) Flash(key string, value any) {
	s.flash[key] = value
	s.dirty = true
}

// FlashInput flashes a whole form (map) under "old."+key.
func (s *Session) FlashInput(input map[string]string) {
	for k, v := range input {
		s.Flash("old."+k, v)
	}
}

// OldForm reads a previously flashed form value.
func (s *Session) OldForm(key string) string { return s.OldString("old."+key, "") }

// Forget removes a key.
func (s *Session) Forget(key string) {
	delete(s.data, key)
	delete(s.incoming, key)
	delete(s.flash, key)
	s.dirty = true
}

// Flush clears all data.
func (s *Session) Flush() {
	s.data = map[string]any{}
	s.incoming = map[string]any{}
	s.flash = map[string]any{}
	s.dirty = true
}

// Invalidate regenerates the ID and clears all data (logout).
func (s *Session) Invalidate() {
	s.ID = newID()
	s.Flush()
}

// RegenerateID issues a new ID keeping the data (login) and returns the
// previous id so the caller can delete it from the store.
func (s *Session) RegenerateID() (old string) {
	old = s.ID
	s.ID = newID()
	s.dirty = true
	return
}

// Dirty reports whether the session needs saving.
func (s *Session) Dirty() bool { return s.dirty }

// Keys lists persistent keys.
func (s *Session) Keys() []string {
	out := make([]string, 0, len(s.data))
	for k := range s.data {
		out = append(out, k)
	}
	return out
}

// serialised is the on-disk/DB representation.
type serialised struct {
	Data  map[string]any `json:"data"`
	Flash map[string]any `json:"flash"`
}

func (s *Session) marshal() ([]byte, error) {
	return json.Marshal(serialised{Data: s.data, Flash: s.flash})
}

func (s *Session) unmarshal(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	var d serialised
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	s.data = d.Data
	if s.data == nil {
		s.data = map[string]any{}
	}
	s.flash = d.Flash
	if s.flash == nil {
		s.flash = map[string]any{}
	}
	return nil
}

// Store persists sessions.
type Store interface {
	Load(ctx context.Context, id string) (*Session, error)
	Save(ctx context.Context, s *Session) error
	Destroy(ctx context.Context, id string) error
	GC(ctx context.Context, olderThan time.Duration) error
}

// MemoryStore keeps sessions in process (tests / single-instance dev).
type MemoryStore struct {
	mu       sync.Mutex
	sessions map[string]*entry
}

type entry struct {
	sess *Session
	at   time.Time
}

// NewMemoryStore builds a MemoryStore.
func NewMemoryStore() *MemoryStore { return &MemoryStore{sessions: map[string]*entry{}} }

// Load implements Store.
func (m *MemoryStore) Load(_ context.Context, id string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.sessions[id]
	if !ok {
		return nil, ErrNotFound
	}
	// Promote flash to the next request.
	s := &Session{ID: id, data: e.sess.data, incoming: map[string]any{}, flash: map[string]any{}}
	for k, v := range e.sess.flash {
		s.incoming[k] = v
	}
	e.at = time.Now()
	return s, nil
}

// Save implements Store.
func (m *MemoryStore) Save(_ context.Context, s *Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	data := make(map[string]any, len(s.data))
	for k, v := range s.data {
		data[k] = v
	}
	flash := make(map[string]any, len(s.flash))
	for k, v := range s.flash {
		flash[k] = v
	}
	m.sessions[s.ID] = &entry{sess: &Session{ID: s.ID, data: data, flash: flash}, at: time.Now()}
	s.dirty = false
	return nil
}

// Destroy implements Store.
func (m *MemoryStore) Destroy(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
	return nil
}

// GC implements Store.
func (m *MemoryStore) GC(_ context.Context, olderThan time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cut := time.Now().Add(-olderThan)
	for id, e := range m.sessions {
		if e.at.Before(cut) {
			delete(m.sessions, id)
		}
	}
	return nil
}

// ErrNotFound is returned when a session id does not exist.
var ErrNotFound = errors.New("session: not found")

// FileStore stores sessions as JSON files under a directory. It is the
// default driver and mirrors Laravel's `file` driver layout (one file per
// session named after the id) without the PHP serialization.
type FileStore struct {
	dir string
	mu  sync.Mutex
}

// NewFileStore builds a FileStore rooted at dir (created if missing).
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &FileStore{dir: dir}, nil
}

func (f *FileStore) path(id string) string {
	// Shard by first char like Laravel does.
	return filepath.Join(f.dir, string(id[0]), id[1:2], id)
}

// Load implements Store.
func (f *FileStore) Load(_ context.Context, id string) (*Session, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	b, err := os.ReadFile(f.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s := &Session{ID: id}
	if err := s.unmarshal(b); err != nil {
		return nil, err
	}
	// Flash data was written by the previous request: promote it to the
	// incoming slot so Get() can consume it once.
	s.incoming, s.flash = s.flash, map[string]any{}
	s.dirty = false
	return s, nil
}

// Save implements Store.
func (f *FileStore) Save(_ context.Context, s *Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.path(s.ID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := s.marshal()
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// Destroy implements Store.
func (f *FileStore) Destroy(_ context.Context, id string) error {
	if !validID(id) {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	err := os.Remove(f.path(id))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// GC implements Store.
func (f *FileStore) GC(_ context.Context, olderThan time.Duration) error {
	cut := time.Now().Add(-olderThan)
	return filepath.Walk(f.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Mode().IsRegular() && info.ModTime().Before(cut) {
			_ = os.Remove(path)
		}
		return nil
	})
}

func validID(id string) bool {
	if len(id) != 40 {
		return false
	}
	for _, c := range id {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// DBStore stores sessions in the Laravel `sessions` table.
type DBStore struct {
	db *sqlx.DB
}

// NewDBStore builds a DBStore.
func NewDBStore(db *sqlx.DB) *DBStore { return &DBStore{db: db} }

// Load implements Store.
func (d *DBStore) Load(ctx context.Context, id string) (*Session, error) {
	var payload string
	err := d.db.GetContext(ctx, &payload, "SELECT payload FROM sessions WHERE id = ?", id)
	if err != nil {
		return nil, ErrNotFound
	}
	s := &Session{ID: id}
	if err := s.unmarshal([]byte(payload)); err != nil {
		return nil, err
	}
	s.incoming, s.flash = s.flash, map[string]any{}
	s.dirty = false
	return s, nil
}

// Save implements Store.
func (d *DBStore) Save(ctx context.Context, s *Session) error {
	b, err := s.marshal()
	if err != nil {
		return err
	}
	_, err = d.db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, ip_address, user_agent, payload, last_activity) VALUES (?, NULL, '', '', ?, ?)
		ON DUPLICATE KEY UPDATE payload = VALUES(payload), last_activity = VALUES(last_activity)`, s.ID, string(b), time.Now().Unix())
	s.dirty = false
	return err
}

// Destroy implements Store.
func (d *DBStore) Destroy(ctx context.Context, id string) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id)
	return err
}

// GC implements Store.
func (d *DBStore) GC(ctx context.Context, olderThan time.Duration) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM sessions WHERE last_activity < ?", time.Now().Add(-olderThan).Unix())
	return err
}

// ---------------------------------------------------------------------------
// Cookie handling
// ---------------------------------------------------------------------------

// CookieConfig controls the session cookie attributes.
type CookieConfig struct {
	Name     string
	Path     string
	Domain   string
	Secure   bool
	HttpOnly bool
	SameSite string
	// Lifetime minutes (0 = session/browser-close).
	Lifetime int
	// SigningKey signs the cookie value (id|mac) to prevent tampering.
	SigningKey []byte
}

// Manager binds a Store and cookie settings and handles the HTTP side.
type Manager struct {
	Store  Store
	Cookie CookieConfig
}

// NewManager builds a Manager.
func NewManager(store Store, cfg CookieConfig) *Manager {
	if cfg.Path == "" {
		cfg.Path = "/"
	}
	if cfg.SameSite == "" {
		cfg.SameSite = "lax"
	}
	// HttpOnly is the Laravel default; callers must opt out explicitly.
	cfg.HttpOnly = true
	return &Manager{Store: store, Cookie: cfg}
}

func (m *Manager) sign(id string) string {
	mac := hmac.New(sha256.New, m.Cookie.SigningKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

func (m *Manager) verify(value string) (string, bool) {
	i := strings.LastIndexByte(value, '|')
	if i <= 0 {
		return "", false
	}
	id, sig := value[:i], value[i+1:]
	if !hmac.Equal([]byte(sig), []byte(m.sign(id))) {
		return "", false
	}
	return id, true
}

// Load reads the request's session (or creates a new one).
func (m *Manager) Load(r *http.Request) (*Session, error) {
	if c, err := r.Cookie(m.Cookie.Name); err == nil && c.Value != "" {
		if id, ok := m.verify(c.Value); ok {
			if s, err := m.Store.Load(r.Context(), id); err == nil {
				return s, nil
			}
		}
	}
	return New(), nil
}

// Save persists the session and sets the cookie on the response.
func (m *Manager) Save(r *http.Request, w http.ResponseWriter, s *Session) error {
	if s.dirty || len(s.flash) > 0 {
		if err := m.Store.Save(r.Context(), s); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     m.Cookie.Name,
		Value:    s.ID + "|" + m.sign(s.ID),
		Path:     m.Cookie.Path,
		Domain:   m.Cookie.Domain,
		Secure:   m.Cookie.Secure,
		HttpOnly: m.Cookie.HttpOnly,
		SameSite: sameSite(m.Cookie.SameSite),
		MaxAge:   m.Cookie.Lifetime * 60,
	})
	return nil
}

// Destroy removes the session and expires the cookie.
func (m *Manager) Destroy(r *http.Request, w http.ResponseWriter, s *Session) {
	_ = m.Store.Destroy(r.Context(), s.ID)
	http.SetCookie(w, &http.Cookie{Name: m.Cookie.Name, Value: "", Path: m.Cookie.Path, Domain: m.Cookie.Domain, MaxAge: -1, HttpOnly: true})
}

func sameSite(v string) http.SameSite {
	switch strings.ToLower(v) {
	case "strict":
		return http.SameSiteStrictMode
	case "none":
		return http.SameSiteNoneMode
	case "lax":
		return http.SameSiteLaxMode
	}
	return http.SameSiteDefaultMode
}
