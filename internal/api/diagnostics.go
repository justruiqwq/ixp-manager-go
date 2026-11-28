package api

import (
	"net/http"

	"ixpm/internal/app"
	"ixpm/internal/models"
	"ixpm/internal/services/diagnostics"
	"ixpm/internal/services/lookingglass"
	"ixpm/internal/store"
)

// diag builds the diagnostics service (cached on the App).
func (h *Handler) diag() *diagnostics.Service {
	if d, ok := h.App.GetService("diagnostics").(*diagnostics.Service); ok {
		return d
	}
	d := diagnostics.New(h.App.Store)
	d.Arping4 = h.App.Config.IXP.Exec.Arping
	if d.Arping4 == "" || d.Arping4 == "/usr/bin/arping" {
		d.Arping4 = "arping -c 5 -I %s %s"
	}
	d.Ping4, d.Ping6 = "ping -4 -i 0.01 -w 2 -c 5 %s", "ping -6 -i 0.01 -w 2 -c 5 %s"
	h.App.Service("diagnostics", d)
	return d
}

// UIDiagnosticsCustomer is GET /admin/api/v4/diagnostics/customer/{id}.
func (h *Handler) UIDiagnosticsCustomer(w http.ResponseWriter, r *http.Request) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"suite": h.diag().Customer(r.Context(), c)}, false)
}

// UIDiagnosticsIrrdb is GET /admin/api/v4/diagnostics/irrdb/{id}.
func (h *Handler) UIDiagnosticsIrrdb(w http.ResponseWriter, r *http.Request) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"suite": h.diag().Irrdb(r.Context(), c)}, false)
}

// UIDiagnosticsVirtualInterface is GET /admin/api/v4/diagnostics/virtual-interface/{id}
// — the VI suite plus the PI suites below it.
func (h *Handler) UIDiagnosticsVirtualInterface(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	vi, _, _, ok := h.App.Store.Customers.VIGraph(r.Context(), id)
	if !ok {
		app.JSONNotFound(w, r)
		return
	}
	graph, _ := h.App.Store.Customers.InterfacesFor(r.Context(), vi.CustomerID)
	var full *store.VirtualInterfaceFull
	for i := range graph {
		if graph[i].ID == id {
			full = &graph[i]
			break
		}
	}
	if full == nil {
		app.JSONNotFound(w, r)
		return
	}
	d := h.diag()
	suites := []diagnostics.Suite{d.VirtualInterface(full)}
	for i := range full.PhysicalInterfaces {
		suites = append(suites, d.PhysicalInterface(r.Context(), full, &full.PhysicalInterfaces[i]))
	}
	app.JSON(w, http.StatusOK, map[string]any{"suites": suites}, false)
}

// UIDiagnosticsVlanInterface is GET /admin/api/v4/diagnostics/vlan-interface/{id}:
// BGP session state (looking glass) plus L2/L3 reachability.
func (h *Handler) UIDiagnosticsVlanInterface(w http.ResponseWriter, r *http.Request) {
	vli, _, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	u := app.UserFrom(r.Context())
	rs, _ := h.App.Store.Routing.RoutersWithAPI(r.Context(), vli.VlanID.Int64)
	lgrs := make([]diagnostics.LGRouter, 0, len(rs))
	for i := range rs {
		rt := &rs[i]
		lgrs = append(lgrs, diagnostics.LGRouter{Handle: rt.Handle, Collector: rt.IsType(models.RouterTypeRouteCollector), Client: lookingglass.New(rt.API.String, u == nil)})
	}
	d := h.diag()
	suites := []diagnostics.Suite{d.RouterBgpSessions(r.Context(), vli, lgrs), d.VlanInterfaceL2(r.Context(), vli), d.VlanInterfaceL3(r.Context(), vli)}
	app.JSON(w, http.StatusOK, map[string]any{"suites": suites}, false)
}
