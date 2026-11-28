package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFlashSemantics(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	s := New()
	s.Set("user", int64(5))
	s.Flash("alert", "Saved")
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	// Next request: flash is visible once, persistent data stays.
	s2, err := st.Load(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.GetInt("user", 0); got != 5 {
		t.Errorf("persistent value lost: %d", got)
	}
	if got, ok := s2.Get("alert"); !ok || got != "Saved" {
		t.Errorf("flash not visible on next request: %v %v", got, ok)
	}
	if _, ok := s2.Get("alert"); ok {
		t.Errorf("flash should be consumed after one read")
	}
	if err := st.Save(ctx, s2); err != nil {
		t.Fatal(err)
	}
	s3, _ := st.Load(ctx, s.ID)
	if _, ok := s3.Get("alert"); ok {
		t.Errorf("flash must not survive a second request")
	}
	if got := s2.OldForm("name"); got != "" {
		t.Errorf("unexpected old form")
	}
}

func TestFileStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	s.Set("k", "v")
	s.Flash("f", 1)
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	s2, err := st.Load(ctx, s.ID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if s2.GetString("k", "") != "v" {
		t.Errorf("persistent value")
	}
	if s2.GetInt("f", 0) != 1 {
		t.Errorf("flash value")
	}
	if _, err := st.Load(ctx, "not-a-valid-id"); err != ErrNotFound {
		t.Errorf("invalid id should be not found, got %v", err)
	}
	if err := st.Destroy(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(ctx, s.ID); err != ErrNotFound {
		t.Errorf("destroyed session should be gone")
	}
}

func TestManagerCookieRoundTrip(t *testing.T) {
	m := NewManager(NewMemoryStore(), CookieConfig{Name: "ixp_session", SigningKey: []byte("secret")})
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	s, _ := m.Load(r)
	s.Set("a", "b")
	if err := m.Save(r, w, s); err != nil {
		t.Fatal(err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "ixp_session" {
		t.Fatalf("cookie not set: %v", cookies)
	}
	if !cookies[0].HttpOnly {
		t.Errorf("cookie must be HttpOnly")
	}
	// Tampered cookie → fresh session.
	r2 := httptest.NewRequest("GET", "/", nil)
	r2.AddCookie(&http.Cookie{Name: "ixp_session", Value: "deadbeef|00"})
	s2, _ := m.Load(r2)
	if s2.Has("a") {
		t.Errorf("tampered cookie must not load a session")
	}
	// Valid cookie → same session.
	r3 := httptest.NewRequest("GET", "/", nil)
	r3.AddCookie(cookies[0])
	s3, _ := m.Load(r3)
	if !s3.Has("a") {
		t.Errorf("valid cookie should restore session")
	}
}
