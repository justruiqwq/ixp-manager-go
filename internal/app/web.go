package app

import "net/http"

// WebHandler is the web UI controller set (implemented by the web package
// to avoid an import cycle).
type WebHandler interface {
	Index(w http.ResponseWriter, r *http.Request)
	LoginForm(w http.ResponseWriter, r *http.Request)
	Login(w http.ResponseWriter, r *http.Request)
	Logout(w http.ResponseWriter, r *http.Request)
	PeeringMatrix(w http.ResponseWriter, r *http.Request)
	StatisticsIXP(w http.ResponseWriter, r *http.Request)
	Content(w http.ResponseWriter, r *http.Request)
	PublicContent(w http.ResponseWriter, r *http.Request)
	CustomerDetails(w http.ResponseWriter, r *http.Request)
	Dashboard(w http.ResponseWriter, r *http.Request)
	ProfileEdit(w http.ResponseWriter, r *http.Request)
	ProfileUpdate(w http.ResponseWriter, r *http.Request)
	ProfileUpdatePassword(w http.ResponseWriter, r *http.Request)
	AdminDashboard(w http.ResponseWriter, r *http.Request)
	CustomerList(w http.ResponseWriter, r *http.Request)
	CustomerOverview(w http.ResponseWriter, r *http.Request)
	CustomerEdit(w http.ResponseWriter, r *http.Request)
	RouterList(w http.ResponseWriter, r *http.Request)
	RouterView(w http.ResponseWriter, r *http.Request)
	RouterGenConfig(w http.ResponseWriter, r *http.Request)
	UserList(w http.ResponseWriter, r *http.Request)
	Search(w http.ResponseWriter, r *http.Request)
	VirtualInterfaceList(w http.ResponseWriter, r *http.Request)
	VlanList(w http.ResponseWriter, r *http.Request)
	SwitchList(w http.ResponseWriter, r *http.Request)
}

// Web returns the web handler (a stub until the web package registers one).
func (a *App) Web() WebHandler {
	if h, ok := a.services["web"].(WebHandler); ok {
		return h
	}
	return stubWeb{}
}

// SetWeb registers the web handler.
func (a *App) SetWeb(h WebHandler) { a.services["web"] = h }

// stubWeb returns 501 for every page until the web UI is mounted.
type stubWeb struct{}

func (stubWeb) unimplemented(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "Web UI not mounted: "+r.URL.Path, http.StatusNotImplemented)
}

func (s stubWeb) Index(w http.ResponseWriter, r *http.Request)                 { s.unimplemented(w, r) }
func (s stubWeb) LoginForm(w http.ResponseWriter, r *http.Request)             { s.unimplemented(w, r) }
func (s stubWeb) Login(w http.ResponseWriter, r *http.Request)                 { s.unimplemented(w, r) }
func (s stubWeb) Logout(w http.ResponseWriter, r *http.Request)                { s.unimplemented(w, r) }
func (s stubWeb) PeeringMatrix(w http.ResponseWriter, r *http.Request)         { s.unimplemented(w, r) }
func (s stubWeb) StatisticsIXP(w http.ResponseWriter, r *http.Request)         { s.unimplemented(w, r) }
func (s stubWeb) Content(w http.ResponseWriter, r *http.Request)               { s.unimplemented(w, r) }
func (s stubWeb) PublicContent(w http.ResponseWriter, r *http.Request)         { s.unimplemented(w, r) }
func (s stubWeb) CustomerDetails(w http.ResponseWriter, r *http.Request)       { s.unimplemented(w, r) }
func (s stubWeb) Dashboard(w http.ResponseWriter, r *http.Request)             { s.unimplemented(w, r) }
func (s stubWeb) ProfileEdit(w http.ResponseWriter, r *http.Request)           { s.unimplemented(w, r) }
func (s stubWeb) ProfileUpdate(w http.ResponseWriter, r *http.Request)         { s.unimplemented(w, r) }
func (s stubWeb) ProfileUpdatePassword(w http.ResponseWriter, r *http.Request) { s.unimplemented(w, r) }
func (s stubWeb) AdminDashboard(w http.ResponseWriter, r *http.Request)        { s.unimplemented(w, r) }
func (s stubWeb) CustomerList(w http.ResponseWriter, r *http.Request)          { s.unimplemented(w, r) }
func (s stubWeb) CustomerOverview(w http.ResponseWriter, r *http.Request)      { s.unimplemented(w, r) }
func (s stubWeb) CustomerEdit(w http.ResponseWriter, r *http.Request)          { s.unimplemented(w, r) }
func (s stubWeb) RouterList(w http.ResponseWriter, r *http.Request)            { s.unimplemented(w, r) }
func (s stubWeb) RouterView(w http.ResponseWriter, r *http.Request)            { s.unimplemented(w, r) }
func (s stubWeb) RouterGenConfig(w http.ResponseWriter, r *http.Request)       { s.unimplemented(w, r) }
func (s stubWeb) UserList(w http.ResponseWriter, r *http.Request)              { s.unimplemented(w, r) }
func (s stubWeb) Search(w http.ResponseWriter, r *http.Request)                { s.unimplemented(w, r) }
func (s stubWeb) VirtualInterfaceList(w http.ResponseWriter, r *http.Request)  { s.unimplemented(w, r) }
func (s stubWeb) VlanList(w http.ResponseWriter, r *http.Request)              { s.unimplemented(w, r) }
func (s stubWeb) SwitchList(w http.ResponseWriter, r *http.Request)            { s.unimplemented(w, r) }

// AssertPrivilegeWeb is assert.privilege for HTML pages: redirects to the
// dashboard with an alert instead of a bare 403.
func (a *App) AssertPrivilegeWeb(priv int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if Privs(r.Context()) != priv {
				PushAlert(r.Context(), "You do not have the required privileges to access this page.", AlertDanger)
				http.Redirect(w, r, "/dashboard", http.StatusFound)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
