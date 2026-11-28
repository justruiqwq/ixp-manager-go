package support

import (
	"net/http"
	"testing"
)

// Reference values generated with the PHP implementation in
// app/Support/helpers.php (see base62_encode / base62_decode).
func TestBase62MatchesPHP(t *testing.T) {
	cases := []struct {
		n   int64
		enc string
	}{
		{0, "000000"},
		{1, "000001"},
		{61, "00000Z"},
		{62, "000010"},
		{12345, "0003d7"},
		{4294967295, "4GFfc3"},
		{2147483647, "2lkCB1"},
		{999999999, "15FTGf"},
		{2334712411, "2y0dlN"}, // crc32("ixpm_abc_def")
		{1828273370, "1ZJfqa"}, // crc32("ixpm_iqLw1OF50aPU_secret")
	}
	for _, c := range cases {
		if got := Base62Encode(c.n); got != c.enc {
			t.Errorf("Base62Encode(%d) = %q, want %q", c.n, got, c.enc)
		}
		if got := Base62Decode(c.enc); got != c.n {
			t.Errorf("Base62Decode(%q) = %d, want %d", c.enc, got, c.n)
		}
	}
	if Base62Decode("0000é0") != -1 {
		t.Errorf("Base62Decode with invalid char should return -1")
	}
}

func TestFormatCustomerName(t *testing.T) {
	got := FormatCustomerName("%a (AS%i)", "IMAGINARY", "imc", "Imaginary Computers Ltd", 65500)
	if got != "IMAGINARY (AS65500)" {
		t.Errorf("got %q", got)
	}
	got = FormatCustomerName("%s / %n %%", "x", "imc", "Imaginary Computers Ltd", 1)
	if got != "imc / Imaginary Computers Ltd %" {
		t.Errorf("got %q", got)
	}
	if FormatCustomerName("", "A", "s", "N", 1) != "A (AS1)" {
		t.Errorf("default format should apply")
	}
}

func TestClientIP(t *testing.T) {
	r, _ := http.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.5:1234"
	r.Header.Set("X-Forwarded-For", "193.242.111.75, 10.0.0.1")
	if got := ClientIP(r); got != "193.242.111.75" {
		t.Errorf("expected first public IP, got %q", got)
	}
	r2, _ := http.NewRequest("GET", "/", nil)
	r2.RemoteAddr = "192.0.2.10:1"
	if got := ClientIP(r2); got != "192.0.2.10" {
		t.Errorf("expected remote addr fallback, got %q", got)
	}
	if !IsPublicIP("8.8.8.8") || IsPublicIP("10.0.0.1") || IsPublicIP("127.0.0.1") || IsPublicIP("100.64.0.1") || IsPublicIP("not-an-ip") {
		t.Errorf("IsPublicIP misbehaved")
	}
}

func TestCaseConversions(t *testing.T) {
	if KebabCase("PatchPanelPort") != "patch-panel-port" {
		t.Errorf("KebabCase: %q", KebabCase("PatchPanelPort"))
	}
	if PascalCase("patch_panel_port") != "PatchPanelPort" {
		t.Errorf("PascalCase: %q", PascalCase("patch_panel_port"))
	}
	if SnakeCase("PatchPanelPort") != "patch_panel_port" {
		t.Errorf("SnakeCase: %q", SnakeCase("PatchPanelPort"))
	}
}

func TestIllegalChars(t *testing.T) {
	if HasIllegalChars("Normal Name Ltd.") {
		t.Errorf("normal name flagged")
	}
	if !HasIllegalChars("bad\x00name<script>") {
		t.Errorf("illegal name not flagged")
	}
}
