package api

import (
	"encoding/json"
	"testing"
)

func TestOrderedKeys(t *testing.T) {
	panels, ids := loadSettings()
	if len(ids) != 8 || ids[0] != "frontend_controllers" || ids[7] != "utilities" {
		t.Fatalf("panel order: %v", ids)
	}
	fe := panels["frontend_controllers"]
	if len(fe.Order) != 17 || fe.Order[0] != "as112" {
		t.Fatalf("field order: %v", fe.Order)
	}
	if panels["auth"].Fields["2fa_enabled"].DotenvKey != "2FA_ENABLED" {
		t.Fatal("field mapping")
	}
	var raw json.RawMessage = []byte(`{"b":{"x":1,"y":{"z":2}},"a":[1,2,{"q":"}"}],"c":"}"}`)
	if got := orderedKeys(raw); len(got) != 3 || got[0] != "b" || got[1] != "a" || got[2] != "c" {
		t.Fatalf("orderedKeys nested = %v", got)
	}
}

func TestValidateSettings(t *testing.T) {
	panels, ids := loadSettings()
	h := &Handler{}
	mk := func(m map[string]any) map[string]any { return m }
	// utilities panel: irrdb_utility must be bgpq3|bgpq4, bgpq3_path regex
	e := h.validateSettings(mk(map[string]any{"irrdb_utility": "bgpq5", "bgpq3_path": "bad path!", "rs_min_v4_subnet_size": "40"}), panels, ids)
	for _, k := range []string{"irrdb_utility", "bgpq3_path", "rs_min_v4_subnet_size"} {
		if len(e[k]) == 0 {
			t.Errorf("expected error on %s: %v", k, e)
		}
	}
	e = h.validateSettings(mk(map[string]any{"irrdb_utility": "bgpq4", "bgpq3_path": "/usr/bin/bgpq3", "rs_min_v4_subnet_size": "24", "2fa_enabled": "1", "ixpm_2fa_enforce_for_users": "2", "peeringdb_oauth_enabled": "1", "peeringdb_oauth_client_id": ""}), panels, ids)
	if len(e) != 3 || len(e["peeringdb_oauth_client_id"]) == 0 || len(e["peeringdb_oauth_client_secret"]) == 0 || len(e["peeringdb_oauth_redirect"]) == 0 {
		t.Errorf("expected only required_if_accepted error, got %v", e)
	}
}
