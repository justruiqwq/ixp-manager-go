// Package api implements the HTTP API v4 controllers.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/config"
	"ixpm/internal/services/ixf"
)

// Ping is PublicController@ping: ANY /api/v4/ping.
func (h *Handler) Ping(w http.ResponseWriter, r *http.Request) {
	infras, err := h.App.Store.Infra.Infrastructures(r.Context())
	if err != nil {
		app.JSON(w, http.StatusInternalServerError, map[string]string{"message": err.Error()}, false)
		return
	}
	list := make([]map[string]any, 0, len(infras))
	for _, i := range infras {
		list = append(list, map[string]any{
			"name": i.Name.Or(""), "shortname": i.Shortname.String,
			"ixf_ix_id": i.IXFIxID.Int64, "peeringdb_ix_id": i.PeeringDBIxID.Int64,
		})
	}
	c := h.App.Config
	app.JSON(w, http.StatusOK, map[string]any{
		"software":        "IXP Manager",
		"version":         config.ApplicationVersion,
		"verdate":         config.ApplicationVerDate,
		"url":             c.App.URL,
		"ixf-export":      c.IXPAPI.JSONExportSchema.Public,
		"infrastructures": list,
		"identity": map[string]string{
			"sitename": c.Identity.Sitename, "legalname": c.Identity.LegalName, "orgname": c.Identity.OrgName,
			"corp_url": c.Identity.CorporateURL, "city": c.Identity.LocationCity, "country": c.Identity.LocationCountry,
		},
	}, true)
}

// Test is PublicController@test: ANY /api/v4/test and /api/v4/test-auth.
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if r.URL.Query().Get("format") != "json" {
		body := "API Test Function!\n\nAuthenticated: No\n\n"
		if u != nil {
			body = "API Test Function!\n\nAuthenticated: Yes, as: " + u.Username.String + "\n\n"
		}
		app.Text(w, http.StatusOK, body)
		return
	}
	if u == nil {
		app.JSON(w, http.StatusOK, map[string]any{"authenticated": false}, false)
		return
	}
	cust, _ := h.App.Store.Customers.GetByID(r.Context(), u.CustID.Or(0))
	name := ""
	if cust != nil {
		name = cust.Name.String
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"authenticated": true, "user_id": u.ID, "username": u.Username.String, "priv": u.Privs(),
		"current_customer_id": u.CustID.Int64, "current_customer": name,
	}, false)
}

// IXFIDs is GET /api/v4/ixpmanager-users/ixf-ids (cached 120s upstream).
func (h *Handler) IXFIDs(w http.ResponseWriter, r *http.Request) {
	ids, err := h.fetchIXFIDs(r.Context())
	if err != nil {
		app.JSON(w, http.StatusOK, []int64{}, false)
		return
	}
	app.JSON(w, http.StatusOK, ids, false)
}

var ixfIDsCache struct {
	at  time.Time
	ids []int64
}

func (h *Handler) fetchIXFIDs(ctx context.Context) ([]int64, error) {
	if time.Since(ixfIDsCache.at) < 120*time.Second && ixfIDsCache.ids != nil {
		return ixfIDsCache.ids, nil
	}
	url := h.App.Config.IXPManagerWebsiteURL("/js/ixp-manager-users.json")
	body, err := h.httpGet(ctx, url)
	if err != nil {
		return nil, err
	}
	var doc struct {
		IXPList []struct {
			IXFID int64 `json:"ixf_id"`
		} `json:"ixp_list"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	var ids []int64
	for _, ix := range doc.IXPList {
		if ix.IXFID != 0 {
			ids = append(ids, ix.IXFID)
		}
	}
	ixfIDsCache = struct {
		at  time.Time
		ids []int64
	}{time.Now(), ids}
	return ids, nil
}

// MemberExport is MemberExportController@ixf.
func (h *Handler) MemberExport(w http.ResponseWriter, r *http.Request) {
	ver := ixf.SanitiseVersion(urlParam(r, "version"))
	q := r.URL.Query()
	// Access key / public gating.
	if ak := q.Get("access_key"); ak != "" {
		if h.App.Config.IXPAPI.JSONExportSchema.AccessKey == "" || ak != h.App.Config.IXPAPI.JSONExportSchema.AccessKey {
			app.JSON(w, http.StatusUnauthorized, map[string]string{"message": "Invalid access key"}, false)
			return
		}
	} else if app.UserFrom(r.Context()) == nil && !h.App.Config.IXPAPI.JSONExportSchema.Public {
		app.JSON(w, http.StatusUnauthorized, map[string]string{"message": "Public access not permitted"}, false)
		return
	}
	opts := ixf.Options{
		Version:            ver,
		Detailed:           app.UserFrom(r.Context()) != nil,
		WithTags:           q.Get("withtags") == "1",
		IXFIDOverrides:     map[int64]int64{},
		IgnoreMissingIXFID: q.Has("ignore_missing_ixfid"),
		IsSuperUser:        app.IsSuperUser(r.Context()),
	}
	for k, v := range q {
		if len(k) > 6 && k[:6] == "ixfid_" {
			if id, ok := parseInt64(k[6:]); ok {
				if x, ok2 := parseInt64(v[0]); ok2 {
					opts.IXFIDOverrides[id] = x
				}
			}
		}
	}
	doc, err := ixf.NewExporter(h.App.Config, h.App.Store, opts).Build(r.Context())
	if err != nil {
		app.JSON(w, http.StatusInternalServerError, map[string]string{"message": err.Error()}, false)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	b, _ := json.MarshalIndent(doc, "", "    ")
	_, _ = w.Write(append(b, '\n'))
}

// OverallByMonth is StatisticsController@overallByMonth (grapher-backed).
func (h *Handler) OverallByMonth(w http.ResponseWriter, r *http.Request) {
	months, err := h.statsOverallByMonth(r.Context())
	if err != nil {
		app.JSON(w, http.StatusInternalServerError, map[string]string{"message": err.Error()}, false)
		return
	}
	app.JSON(w, http.StatusOK, months, false)
}

// SimpleMembers is ContentController@simpleMembers: GET /api/v4/public/content/members/0/list.json.
// The upstream action renders a skinned content view (content/members/{priv}/{page});
// when no such view exists it 404s — as does the default install.
func (h *Handler) SimpleMembers(w http.ResponseWriter, r *http.Request) {
	priv := urlParam(r, "priv")
	if view, ok := h.App.ContentView("members", priv, "list.json"); ok {
		app.Text(w, http.StatusOK, view)
		return
	}
	app.JSONNotFound(w, r)
}

// requestURL mirrors Laravel url(”): the request's scheme + host.
func requestURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		scheme = p
	}
	return scheme + "://" + r.Host
}

func parseInt64(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n, err == nil
}
