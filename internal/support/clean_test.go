package support

import (
	"testing"
	"time"
)

func TestClean(t *testing.T) {
	cases := map[string]string{
		"hello <b>world</b>":                  "hello <b>world</b>",
		`<script>alert(1)</script>ok`:         "ok",
		`<a href="/x" onclick="evil()">y</a>`: `<a href="/x">y</a>`,
		`<a href="javascript:evil()">y</a>`:   `<a href="#">y</a>`,
		`<p onmouseover=evil()>t</p>`:         `<p>t</p>`,
		`<style>body{}</style>text`:           "text",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsCountryCode(t *testing.T) {
	if !IsCountryCode("IE") || !IsCountryCode("DE") {
		t.Fatal("IE should be valid")
	}
	if IsCountryCode("XX") {
		t.Fatal("XX should be invalid")
	}
}

func TestDiffForHumans(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0 seconds ago"}, {2 * time.Second, "2 seconds ago"}, {30 * time.Second, "30 seconds ago"},
		{time.Minute, "1 minute ago"}, {59 * time.Minute, "59 minutes ago"}, {time.Hour, "1 hour ago"},
		{23 * time.Hour, "23 hours ago"}, {24 * time.Hour, "1 day ago"}, {6 * 24 * time.Hour, "6 days ago"},
		{7 * 24 * time.Hour, "1 week ago"}, {8 * 24 * time.Hour, "1 week ago"}, {14 * 24 * time.Hour, "2 weeks ago"},
		{28 * 24 * time.Hour, "4 weeks ago"}, {31 * 24 * time.Hour, "1 month ago"}, {60 * 24 * time.Hour, "1 month ago"},
		{364 * 24 * time.Hour, "11 months ago"}, {365 * 24 * time.Hour, "1 year ago"}, {400 * 24 * time.Hour, "1 year ago"},
	}
	for _, c := range cases {
		if got := diffForHumansAt(now.Add(-c.d), now); got != c.want {
			t.Errorf("diffForHumansAt(-%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
