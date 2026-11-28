package config

import (
	"strings"
	"testing"
)

const sample = `# IXP Manager .env
APP_ENV=production
APP_NAME="IXP Manager"
DB_DATABASE=ixp # the database
EMPTY=

IXP_FE_FRONTEND_DISABLED_LOGS=false
MAIL_FROM_NAME='INEX Peering'
`

func TestParseDotEnvRoundTrip(t *testing.T) {
	d, err := ParseDotEnv(sample)
	if err != nil {
		t.Fatal(err)
	}
	// single quotes are normalised to double quotes by the writer, as upstream's DotEnvWriter does
	want := strings.ReplaceAll(sample, "'INEX Peering'", "\"INEX Peering\"")
	if got := d.Generate(); got != want {
		t.Fatalf("round trip changed the file:\n%q\n%q", want, got)
	}
	if d.Index("DB_DATABASE") < 0 || d.Lines[d.Index("DB_DATABASE")].Comment != "the database" {
		t.Fatalf("comment not parsed: %+v", d.Lines)
	}
	d.UpdateValue("IXP_FE_FRONTEND_DISABLED_LOGS", "true")
	d.Set("IXP_AS112_UI_ACTIVE", "true")
	d.Unset("EMPTY")
	out := d.Generate()
	for _, want := range []string{"IXP_FE_FRONTEND_DISABLED_LOGS=true\n", "IXP_AS112_UI_ACTIVE=true\n", "DB_DATABASE=ixp # the database\n", "MAIL_FROM_NAME=\"INEX Peering\"\n"} {
		if !contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if contains(out, "EMPTY=") {
		t.Fatalf("EMPTY should be removed:\n%s", out)
	}
}

func TestParseDotEnvRejects(t *testing.T) {
	for _, bad := range []string{"=x", "KEY = 1", "KEY= ${OTHER}", "A=1\nA=2", "1=2"} {
		if _, err := ParseDotEnv(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestFormatEnvValue(t *testing.T) {
	cases := map[string]string{"true": "true", "24": "24", "bgpq3": "bgpq3", "": "", "hello world": `"hello world"`, "a,b": "a,b", "x y z": `"x y z"`}
	for in, want := range cases {
		if got := FormatEnvValue(in, false); got != want {
			t.Errorf("FormatEnvValue(%q) = %q want %q", in, got, want)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
