package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDotEnvParsing(t *testing.T) {
	p := writeEnv(t, `
# comment
APP_URL="https://ixp.example.com"
APP_DEBUG=true
GRAPHER_BACKENDS=mrtg|sflow
DB_PASSWORD='pa#ss with spaces'
DB_PORT=3307
IXP_FE_FRONTEND_CUSTOMER_ONE=member
IXP_RESELLER_ENABLED=false
IDENTITY_LEGALNAME=INEX # trailing comment
EMPTY_VALUE=
export EXPORTED=yes
QUOTED_ESCAPES="line1\nline2 \"quoted\""
`)
	c, err := Load(p, "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	if c.App.URL != "https://ixp.example.com" {
		t.Errorf("APP_URL = %q", c.App.URL)
	}
	if !c.App.Debug {
		t.Errorf("APP_DEBUG should be true")
	}
	if len(c.Grapher.Backends) != 2 || c.Grapher.Backends[0] != "mrtg" || c.Grapher.Backends[1] != "sflow" {
		t.Errorf("pipe separated backends not parsed: %v", c.Grapher.Backends)
	}
	env, _ := LoadDotEnv(p)
	if v, _ := env.Get("DB_PASSWORD"); v != "pa#ss with spaces" {
		t.Errorf("single quoted value = %q", v)
	}
	if v, _ := env.Get("QUOTED_ESCAPES"); v != "line1\nline2 \"quoted\"" {
		t.Errorf("escaped value = %q", v)
	}
	if v, _ := env.Get("IDENTITY_LEGALNAME"); v != "INEX" {
		t.Errorf("trailing comment not stripped: %q", v)
	}
	if v, _ := env.Get("EXPORTED"); v != "yes" {
		t.Errorf("export prefix not handled: %q", v)
	}
	if _, ok := env.Get("EMPTY_VALUE"); !ok {
		t.Errorf("empty value should be set")
	}
	if c.IXPFe.Lang.Customer.One != "member" || c.IXP.Reseller.Enabled {
		t.Errorf("bool/string resolution wrong")
	}
	if c.Grapher.Dummy.LogDir != "/tmp/data/grapher/dummy" {
		t.Errorf("baseDir relative default wrong: %q", c.Grapher.Dummy.LogDir)
	}
}

func TestProcessEnvOverridesFile(t *testing.T) {
	p := writeEnv(t, "IXP_TEST_OVERRIDE=fromfile\n")
	t.Setenv("IXP_TEST_OVERRIDE", "fromprocess")
	env, _ := LoadDotEnv(p)
	if v, _ := env.Get("IXP_TEST_OVERRIDE"); v != "fromprocess" {
		t.Errorf("process env should win, got %q", v)
	}
}

func TestLaravelSpecialValues(t *testing.T) {
	p := writeEnv(t, "A=null\nB=(false)\nC=nonempty\nD=empty\n")
	env, _ := LoadDotEnv(p)
	if v, ok, isNull := env.laravel("A"); !ok || !isNull || v != "" {
		t.Errorf("null literal: %q %v %v", v, ok, isNull)
	}
	if env.Bool("B", true) {
		t.Errorf("(false) should be false")
	}
	if v, _, _ := env.laravel("C"); v != " " {
		t.Errorf("nonempty = %q", v)
	}
	if v, _, _ := env.laravel("D"); v != "" {
		t.Errorf("empty = %q", v)
	}
}

func TestPasswordPolicyDefault(t *testing.T) {
	p := writeEnv(t, "2FA_ENABLED=true\n2FA_ENFORCE_FOR_USERS=1\n")
	c, _ := Load(p, "/tmp")
	if c.Password.MinimumLength != 8 {
		t.Errorf("with 2FA enforced default min length should be 8, got %d", c.Password.MinimumLength)
	}
	p2 := writeEnv(t, "2FA_ENABLED=false\n")
	c2, _ := Load(p2, "/tmp")
	if c2.Password.MinimumLength != 15 {
		t.Errorf("without 2FA default min length should be 15, got %d", c2.Password.MinimumLength)
	}
	p3 := writeEnv(t, "PASSWORD_POLICY_MINIMUM_LENGTH=3\n")
	c3, _ := Load(p3, "/tmp")
	if c3.Password.MinimumLength != 8 {
		t.Errorf("minimum length should be clamped to 8, got %d", c3.Password.MinimumLength)
	}
}

func TestDSN(t *testing.T) {
	d := DBConfig{Host: "127.0.0.1", Port: 3306, Database: "ixp", Username: "u", Password: "p"}
	want := "u:p@tcp(127.0.0.1:3306)/ixp?parseTime=true&charset=utf8mb4&loc=UTC"
	if d.DSN() != want {
		t.Errorf("DSN = %s", d.DSN())
	}
}
