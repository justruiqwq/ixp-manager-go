package api

import (
	"context"
	"encoding/json"

	"ixpm/internal/models"
	"ixpm/internal/store"
)

// flattenJSON marshals v and merges its fields into m.
func flattenJSON(m map[string]any, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	var mm map[string]any
	if json.Unmarshal(b, &mm) == nil {
		for k, val := range mm {
			m[k] = val
		}
	}
}

// interfaceViews renders virtual interfaces (with their PIs and VLIs) as JSON
// for the SPA, adding the relation objects the models hide (json:"-"):
// Vlan, IPv4Address, IPv6Address, Layer2Addresses, SwitchPort, Switcher,
// Cabinet, Location — plus snake_case aliases used by the interface editor.
func interfaceViews(ctx context.Context, st *store.Store, vis []store.VirtualInterfaceFull) []map[string]any {
	out := make([]map[string]any, 0, len(vis))
	for i := range vis {
		vi := vis[i]
		pis := make([]map[string]any, 0, len(vi.PhysicalInterfaces))
		for _, pi := range vi.PhysicalInterfaces {
			p := map[string]any{}
			flattenJSON(p, pi.PhysicalInterface)
			if pi.SwitchPort != nil {
				p["SwitchPort"] = pi.SwitchPort
				p["switch_port"] = map[string]any{"id": pi.SwitchPort.ID, "name": pi.SwitchPort.Name.String, "type": pi.SwitchPort.Type.Int64}
			} else {
				p["SwitchPort"] = nil
				p["switch_port"] = nil
			}
			if pi.Switcher != nil {
				p["Switcher"] = pi.Switcher
				p["switcher"] = map[string]any{"id": pi.Switcher.ID, "name": pi.Switcher.Name.String}
			} else {
				p["Switcher"] = nil
				p["switcher"] = nil
			}
			p["Cabinet"], p["Location"] = pi.Cabinet, pi.Location
			pis = append(pis, p)
		}
		vlis := make([]map[string]any, 0, len(vi.VlanInterfaces))
		for _, vli := range vi.VlanInterfaces {
			v := map[string]any{"Layer2Addresses": vli.Layer2Addresses, "layer2_addresses": vli.Layer2Addresses}
			flattenJSON(v, vli.VlanInterface)
			v["Vlan"], v["vlan"] = vli.Vlan, vli.Vlan
			v["IPv4Address"], v["ipv4_address"] = vli.IPv4Address, vli.IPv4Address
			v["IPv6Address"], v["ipv6_address"] = vli.IPv6Address, vli.IPv6Address
			if vli.Layer2Addresses == nil {
				v["Layer2Addresses"], v["layer2_addresses"] = []models.Layer2Address{}, []models.Layer2Address{}
			}
			vlis = append(vlis, v)
		}
		m := map[string]any{"PhysicalInterfaces": pis, "VlanInterfaces": vlis}
		flattenJSON(m, vi.VirtualInterface)
		out = append(out, m)
	}
	return out
}

// vlanInterfaceView renders a single VLI (by id) the same way.
func vlanInterfaceView(ctx context.Context, st *store.Store, vli *store.VlanInterfaceFull) map[string]any {
	views := interfaceViews(ctx, st, []store.VirtualInterfaceFull{{VlanInterfaces: []store.VlanInterfaceFull{*vli}}})
	if len(views) == 0 || len(views[0]["VlanInterfaces"].([]map[string]any)) == 0 {
		m := map[string]any{}
		flattenJSON(m, vli.VlanInterface)
		return m
	}
	return views[0]["VlanInterfaces"].([]map[string]any)[0]
}
