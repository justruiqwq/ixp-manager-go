package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/models"
	"ixpm/internal/services/lookingglass"
	"ixpm/internal/support"
)

// Remaining upstream pages: filtered prefixes (member), weathermaps, the logo
// gallery, ixpmanager.org registration and static content pages.

// ---------------------------------------------------------------------------
// Filtered prefixes
// ---------------------------------------------------------------------------

type filteredPrefixCache struct {
	at    time.Time
	value []lookingglass.FilteredPrefix
	err   string
}

var (
	fpCache   = map[int64]*filteredPrefixCache{}
	fpCacheMu sync.Mutex
)

// UIFilteredPrefixes is GET /api/v4/ui/filtered-prefixes/{cust}[?reset_cache=1].
func (h *Handler) UIFilteredPrefixes(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	custID := paramInt(r, "cust")
	if u == nil || (!u.IsSuperUser() && u.CustID.Int64 != custID) {
		app.JSONAbort(w, r, http.StatusForbidden, "This action is unauthorized.")
		return
	}
	c, err := h.App.Store.Customers.GetByID(r.Context(), custID)
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	fpCacheMu.Lock()
	entry := fpCache[custID]
	if r.URL.Query().Get("reset_cache") == "1" && u.IsSuperUser() {
		entry = nil
	}
	if entry != nil && time.Since(entry.at) > 15*time.Minute {
		entry = nil
	}
	fpCacheMu.Unlock()
	if entry == nil {
		h.App.Log.Info(fmt.Sprintf("%s triggered filtered prefix fetch task for customer with ID %d", u.Username.String, custID))
		prefixes, err := h.App.LookupGate(r.Context(), *c)
		entry = &filteredPrefixCache{at: time.Now(), value: prefixes}
		if err != nil {
			entry.err = err.Error()
		}
		fpCacheMu.Lock()
		fpCache[custID] = entry
		fpCacheMu.Unlock()
	}
	list := entry.value
	if list == nil {
		list = []lookingglass.FilteredPrefix{}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Prefix < list[j].Prefix })
	app.JSON(w, http.StatusOK, map[string]any{"customer": map[string]any{"id": c.ID, "name": c.Name.String, "formatted_name": c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)}, "prefixes": list, "error": entry.err, "cached_at": entry.at}, false)
}

// ---------------------------------------------------------------------------
// Weathermaps
// ---------------------------------------------------------------------------

// UIWeathermaps is GET /api/v4/ui/weathermaps[/{id}].
func (h *Handler) UIWeathermaps(w http.ResponseWriter, r *http.Request) {
	wms := h.App.Config.IXPTools.Weathermap
	id := paramInt(r, "id")
	if id == 0 {
		app.JSON(w, http.StatusOK, wms, false)
		return
	}
	for _, wm := range wms {
		if int64(wm.ID) == id {
			app.JSON(w, http.StatusOK, wm, false)
			return
		}
	}
	app.JSONNotFound(w, r)
}

// ---------------------------------------------------------------------------
// Logo gallery (admin)
// ---------------------------------------------------------------------------

// UILogos is GET /api/v4/ui/logos: every customer logo.
func (h *Handler) UILogos(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.Logo
		CustomerName string `db:"customer_name" json:"customer_name"`
		Shortname    string `db:"shortname" json:"shortname"`
		URL          string `db:"-" json:"url"`
	}
	rows := []row{}
	if err := h.App.DB.SelectContext(r.Context(), &rows, `SELECT l.*, COALESCE(c.name,'') AS customer_name, COALESCE(c.shortname,'') AS shortname FROM logos l LEFT JOIN cust c ON c.id = l.customer_id ORDER BY c.name`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range rows {
		rows[i].URL = "/logos/" + logoShardPath(rows[i].StoredName)
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UILogoDelete is POST /api/v4/ui/logos/{id}/delete (any customer; admin gallery).
func (h *Handler) UILogoDelete(w http.ResponseWriter, r *http.Request) {
	var l models.Logo
	if err := h.App.DB.GetContext(r.Context(), &l, "SELECT * FROM logos WHERE id = ?", paramInt(r, "id")); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	_ = os.Remove(filepath.Join(h.logoDir(), logoShardPath(l.StoredName)))
	_ = h.App.Store.Customers.DeleteLogo(r.Context(), l.ID)
	h.auditDelete(r, "Logo", l.ID, map[string]any{"id": l.ID, "customer_id": l.CustomerID, "stored_name": l.StoredName, "original_name": l.OriginalName})
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Logo deleted."}, false)
}

// ---------------------------------------------------------------------------
// ixpmanager.org registration
// ---------------------------------------------------------------------------

// UIIxpRegistration is GET /api/v4/ui/ixp-registration: the infrastructures that
// should be registered (RegistrationChecker) with the form defaults.
func (h *Handler) UIIxpRegistration(w http.ResponseWriter, r *http.Request) {
	type infra struct {
		ID        int64  `db:"id" json:"id"`
		Name      string `db:"name" json:"name"`
		Shortname string `db:"shortname" json:"shortname"`
		Country   string `db:"country" json:"country"`
		PDBID     int64  `db:"peeringdb_ix_id" json:"peeringdbid"`
		IXFID     int64  `db:"ixf_ix_id" json:"ixfid"`
	}
	var infras []infra
	_ = h.App.DB.SelectContext(r.Context(), &infras, "SELECT id, name, COALESCE(shortname,'') AS shortname, COALESCE(country,'') AS country, COALESCE(peeringdb_ix_id,0) AS peeringdb_ix_id, COALESCE(ixf_ix_id,0) AS ixf_ix_id FROM infrastructure WHERE exclude_from_ixf_export = 0 ORDER BY name")
	var registered struct {
		IXPList []struct {
			PeeringDBID int64 `json:"peeringdb_id"`
			IXFID       int64 `json:"ixf_id"`
		} `json:"ixp_list"`
	}
	pdbIDs, ixfIDs := map[int64]bool{}, map[int64]bool{}
	checkErr := ""
	if len(infras) > 0 {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", h.App.Config.IXPManagerWebsiteURL("/js/ixp-manager-users.json"), nil)
		if resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req); err == nil {
			defer resp.Body.Close()
			if err := json.NewDecoder(resp.Body).Decode(&registered); err != nil {
				checkErr = err.Error()
			}
		} else {
			checkErr = err.Error()
		}
	}
	for _, x := range registered.IXPList {
		pdbIDs[x.PeeringDBID] = true
		ixfIDs[x.IXFID] = true
	}
	toRegister := []infra{}
	for _, i := range infras {
		if (i.PDBID != 0 && pdbIDs[i.PDBID]) || (i.IXFID != 0 && ixfIDs[i.IXFID]) {
			continue
		}
		toRegister = append(toRegister, i)
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"infrastructures": toRegister, "check_error": checkErr,
		"website": h.App.Config.Identity.CorporateURL, "ixpmurl": h.App.Config.App.URL,
		"countries": support.CountryCodes, "identity": map[string]string{"orgname": h.App.Config.Identity.OrgName, "email": h.App.Config.Identity.Email, "name": h.App.Config.Identity.Name},
	}, false)
}

// UIIxpRegistrationSubmit is POST /api/v4/ui/ixp-registration: forwards the
// payload to ixpmanager.org (/api/community/submit-ixp).
func (h *Handler) UIIxpRegistrationSubmit(w http.ResponseWriter, r *http.Request) {
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	e := formErrors{}
	website := formValue(in, "website")
	if website == "" || !strings.HasPrefix(website, "http") || len(website) > 255 {
		e.add("website", "The website must be a valid URL.")
	}
	for k, max := range map[string]int{"ixpmurl": 255, "submitted_by_name": 100, "submitted_by_email": 100} {
		if v := formValue(in, k); len(v) > max {
			e.add(k, "The "+strings.ReplaceAll(k, "_", " ")+" may not be greater than "+fmt.Sprint(max)+" characters.")
		}
	}
	if v := formValue(in, "submitted_by_email"); v != "" && !reEmailRule.MatchString(v) {
		e.add("submitted_by_email", "The submitted by email must be a valid email address.")
	}
	payload := map[string]any{"website": website, "ixpmurl": formValue(in, "ixpmurl"), "since": formValue(in, "since"), "submitted_by_name": formValue(in, "submitted_by_name"), "submitted_by_email": formValue(in, "submitted_by_email"), "submitted_by_ml": formBool(in, "submitted_by_ml"), "infrastructure": []map[string]any{}}
	infras, _ := in["infrastructure"].(map[string]any)
	list := []map[string]any{}
	if infras != nil {
		for _, raw := range infras {
			m, ok := raw.(map[string]any)
			if !ok || !asBool(m["register"]) {
				continue
			}
			full, _ := m["fullname"].(string)
			short, _ := m["shortname"].(string)
			country, _ := m["country"].(string)
			if strings.TrimSpace(full) == "" {
				e.add("fullname", "Please provide a name for the infrastructure")
			}
			if strings.TrimSpace(short) == "" {
				e.add("shortname", "Please provide a short name for the infrastructure")
			}
			if len(short) > 30 {
				e.add("shortname", "The short name may not be greater than 30 characters.")
			}
			if strings.TrimSpace(country) == "" {
				e.add("country", "Please provide the country")
			}
			list = append(list, map[string]any{"fullname": full, "shortname": short, "city": m["city"], "country": country, "peeringdbid": m["peeringdbid"], "ixfid": m["ixfid"], "gpsx": m["gpsx"], "gpsy": m["gpsy"]})
		}
	}
	if len(list) == 0 {
		e.add("infrastructure", "You must register at least one infrastructure")
	}
	if !e.ok() {
		h.respondErrors(w, e)
		return
	}
	payload["infrastructure"] = list
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(r.Context(), "POST", h.App.Config.IXPManagerWebsiteURL("/api/community/submit-ixp"), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		app.JSONError(w, http.StatusBadGateway, "Could not connect to the IXP Manager website to submit your registration.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		h.App.Log.Info(userLabel(r) + " sending registration request to ixpmanager.org")
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Registration received!"}, false)
		return
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		app.JSONError(w, http.StatusBadGateway, "Failed to register infrastructures via API. Please register via "+h.App.Config.IXPManagerWebsiteURL("/community/users/submit"))
		return
	}
	app.JSONError(w, http.StatusBadGateway, "Unexpected error while registering IXP Manager. Please register via "+h.App.Config.IXPManagerWebsiteURL("/community/users/submit"))
}

func asBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "1" || x == "true" || x == "on"
	case float64:
		return x == 1
	}
	return false
}

// ---------------------------------------------------------------------------
// Static content pages (resources/views/content/{priv}/{page})
// ---------------------------------------------------------------------------

// UIContent is GET /api/v4/ui/content/{priv}/{page}: operator-provided HTML
// from <base>/public/content/{priv}/{page}.html, or the default support page.
func (h *Handler) UIContent(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	priv := int(paramInt(r, "priv"))
	if priv > 0 && (u == nil || u.Privs() < priv) {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	page := strings.ToLower(urlParam(r, "page"))
	re := rePageName
	if !re.MatchString(page) {
		app.JSONNotFound(w, r)
		return
	}
	path := filepath.Join(h.App.BaseDir, "public", "content", fmt.Sprint(priv), page+".html")
	if b, err := os.ReadFile(path); err == nil {
		app.JSON(w, http.StatusOK, map[string]any{"html": string(b), "title": page}, false)
		return
	}
	if priv == 0 && page == "support" {
		app.JSON(w, http.StatusOK, map[string]any{"html": defaultSupportHTML(), "title": "Support / Contact Details"}, false)
		return
	}
	app.JSONNotFound(w, r)
}

var rePageName = regexp.MustCompile(`^[a-z0-9\-_]+$`)

func defaultSupportHTML() string {
	html := `<div class="alert alert-danger">Please see the official IXP Manager documentation on <a target="_blank" rel="noreferrer" href="https://docs.ixpmanager.org/latest/features/static-content/">static content here</a> for information and instructions on how to customise this page.</div>
<div class="alert alert-info" style="text-align:center"><h4>Technical Support: <a href="mailto:email@example.com">email@example.com</a> &nbsp;|&nbsp; Billing / Accounts: <a href="mailto:email@example.com">email@example.com</a> &nbsp;|&nbsp; Sales / Marketing: <a href="mailto:email@example.com">email@example.com</a></h4></div>
<p>Lorem ipsum dolor sit amet, consectetur adipiscing elit. Integer tristique diam pretium ipsum fermentum ut sollicitudin mauris blandit. Mauris luctus, ipsum id feugiat bibendum, felis nulla dignissim sem, vehicula sollicitudin tortor turpis ut eros.</p>
<h3>Emergency 24x7x365 Support</h3>
<p>Lorem ipsum dolor sit amet, consectetur adipiscing elit. Integer tristique diam pretium ipsum fermentum ut sollicitudin mauris blandit.</p>`
	return html
}

// ---------------------------------------------------------------------------
// Standalone list pages: physical interfaces, VLAN interfaces
// ---------------------------------------------------------------------------

// UIPhysicalInterfaces is GET /api/v4/ui/physical-interfaces (all ports).
func (h *Handler) UIPhysicalInterfaces(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.PhysicalInterface
		SwitchPortName string `db:"switch_port" json:"switch_port"`
		SwitchName     string `db:"switch_name" json:"switch_name"`
		SwitchID       int64  `db:"switch_id" json:"switch_id"`
		VIName         string `db:"vi_name" json:"vi_name"`
		VICustID       int64  `db:"custid" json:"custid"`
		Customer       string `db:"customer" json:"customer"`
		Shortname      string `db:"shortname" json:"shortname"`
		Autsys         int64  `db:"autsys" json:"autsys"`
	}
	rows := []row{}
	if err := h.App.DB.SelectContext(r.Context(), &rows, `SELECT pi.*, COALESCE(sp.name,'') AS switch_port, COALESCE(sw.name,'') AS switch_name, COALESCE(sw.id,0) AS switch_id,
		COALESCE(vi.name,'') AS vi_name, COALESCE(vi.custid,0) AS custid, COALESCE(c.name,'') AS customer, COALESCE(c.shortname,'') AS shortname, COALESCE(c.autsys,0) AS autsys
		FROM physicalinterface pi LEFT JOIN switchport sp ON sp.id = pi.switchportid LEFT JOIN switch sw ON sw.id = sp.switchid
		LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid LEFT JOIN cust c ON c.id = vi.custid ORDER BY sw.name, sp.name`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UIVlanInterfaces is GET /api/v4/ui/vlan-interfaces (all VLAN interfaces).
func (h *Handler) UIVlanInterfaces(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.VlanInterface
		VIName     string `db:"vi_name" json:"vi_name"`
		CustID     int64  `db:"custid" json:"custid"`
		Customer   string `db:"customer" json:"customer"`
		Shortname  string `db:"shortname" json:"shortname"`
		Autsys     int64  `db:"autsys" json:"autsys"`
		VlanName   string `db:"vlan_name" json:"vlan_name"`
		VlanNumber int64  `db:"vlan_number" json:"vlan_number"`
		IPv4       string `db:"ipv4" json:"ipv4"`
		IPv6       string `db:"ipv6" json:"ipv6"`
		MACs       int64  `db:"macs" json:"macs"`
	}
	rows := []row{}
	if err := h.App.DB.SelectContext(r.Context(), &rows, `SELECT vli.*, COALESCE(vi.name,'') AS vi_name, COALESCE(vi.custid,0) AS custid, COALESCE(c.name,'') AS customer, COALESCE(c.shortname,'') AS shortname, COALESCE(c.autsys,0) AS autsys,
		COALESCE(v.name,'') AS vlan_name, COALESCE(v.number,0) AS vlan_number, COALESCE(a4.address,'') AS ipv4, COALESCE(a6.address,'') AS ipv6,
		(SELECT COUNT(*) FROM l2address l2 WHERE l2.vlan_interface_id = vli.id) AS macs
		FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid LEFT JOIN cust c ON c.id = vi.custid
		LEFT JOIN vlan v ON v.id = vli.vlanid LEFT JOIN ipv4address a4 ON a4.id = vli.ipv4addressid LEFT JOIN ipv6address a6 ON a6.id = vli.ipv6addressid
		ORDER BY c.name, v.number, vli.id`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, rows, false)
}
