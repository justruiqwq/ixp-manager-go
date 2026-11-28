package api

import (
	"net/http"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/config"
	"ixpm/internal/services/validation"
)

// UIValidation is GET /api/v4/ui/validation[/{suite}] (upstream ValidationController):
// runs the validation suites on demand.
func (h *Handler) UIValidation(w http.ResponseWriter, r *http.Request) {
	svc := &validation.Service{
		Cfg: h.App.Config, DB: h.App.DB.DB.DB, BaseDir: h.App.BaseDir, EnvPath: h.envPath(),
		HTTPClient: &http.Client{Timeout: 8 * time.Second}, Version: config.ApplicationVersion,
	}
	name := strings.ToLower(urlParam(r, "suite"))
	if name == "" {
		app.JSON(w, http.StatusOK, map[string]any{"suites": svc.RunAll(r.Context())}, false)
		return
	}
	for _, v := range svc.Validators() {
		if strings.ToLower(strings.ReplaceAll(v.Name, " ", "-")) == name {
			app.JSON(w, http.StatusOK, map[string]any{"suite": svc.Run(r.Context(), v)}, false)
			return
		}
	}
	app.JSONNotFound(w, r)
}
