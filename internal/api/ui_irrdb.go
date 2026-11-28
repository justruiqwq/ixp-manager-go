package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/irrdb"
)

// IRRDB screens (upstream IrrdbController): summary of route-server clients
// with IRRDB filtering and their last update times, per customer / type /
// protocol entry lists, and an (asynchronous) update action.

type irrdbEntry struct {
	ID        int64    `db:"id" json:"id"`
	Value     string   `db:"value" json:"value"`
	FirstSeen *db.Time `db:"first_seen" json:"first_seen"`
	LastSeen  *db.Time `db:"last_seen" json:"last_seen"`
	CreatedAt *db.Time `db:"created_at" json:"created_at"`
	UpdatedAt *db.Time `db:"updated_at" json:"updated_at"`
}

// irrdbRun tracks one asynchronous update (upstream keeps these flags in the cache).
type irrdbRun struct {
	Updating bool
	Done     bool
	At       time.Time
	Result   *irrdb.UpdateResult
	Err      string
}

var (
	irrdbRuns   = map[string]*irrdbRun{}
	irrdbRunsMu sync.Mutex
)

func irrdbRunKey(cust int64, typ string, proto int) string {
	return strconv.FormatInt(cust, 10) + "|" + typ + "|" + strconv.Itoa(proto)
}

// UIIrrdbSummary is GET /api/v4/ui/irrdb/summary.
func (h *Handler) UIIrrdbSummary(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID              int64  `db:"id" json:"id"`
		Name            string `db:"name" json:"name"`
		AbbreviatedName string `db:"abbreviatedName" json:"abbreviated_name"`
		Autsys          int64  `db:"autsys" json:"autsys"`
	}
	var custs []row
	if err := h.App.DB.SelectContext(r.Context(), &custs, `SELECT DISTINCT c.id, c.name, COALESCE(c.abbreviatedName,'') AS abbreviatedName, COALESCE(c.autsys,0) AS autsys
		FROM cust c WHERE c.id IN (SELECT vi.custid FROM virtualinterface vi JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id WHERE vli.rsclient = 1 AND vli.irrdbfilter = 1) ORDER BY c.id`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type out struct {
		row
		Log     *models.IrrdbUpdateLog `json:"irrdb_update_log"`
		Running bool                   `json:"running"`
	}
	res := []out{}
	for _, c := range custs {
		l, _ := h.App.Store.Irrdb.UpdateLogFor(r.Context(), c.ID)
		if l != nil && l.ID == 0 {
			l = nil
		}
		running := false
		irrdbRunsMu.Lock()
		for _, typ := range []string{"asn", "prefix"} {
			for _, p := range []int{4, 6} {
				if run := irrdbRuns[irrdbRunKey(c.ID, typ, p)]; run != nil && run.Updating {
					running = true
				}
			}
		}
		irrdbRunsMu.Unlock()
		res = append(res, out{row: c, Log: l, Running: running})
	}
	if res == nil {
		res = []out{}
	}
	app.JSON(w, http.StatusOK, res, false)
}

// UIIrrdbList is GET /api/v4/ui/irrdb/{cust}/{type}/{protocol}[?reset_cache=1].
func (h *Handler) UIIrrdbList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	custID, proto := paramInt(r, "cust"), int(paramInt(r, "protocol"))
	typ := strings.ToLower(urlParam(r, "type"))
	if typ != "asn" && typ != "prefix" {
		app.JSONNotFound(w, r)
		return
	}
	c, err := h.App.Store.Customers.GetByID(ctx, custID)
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	macro, _ := c.AsMacro(proto, "AS", false)
	field, order := "asn", "asn ASC, id ASC"
	if typ == "prefix" {
		field, order = "prefix", "INET_ATON(prefix) ASC, id ASC"
		if proto == 6 {
			order = "INET6_ATON(prefix) ASC, id ASC"
		}
	}
	entries := []irrdbEntry{}
	q := "SELECT id, `" + field + "` AS value, first_seen, last_seen, created_at, updated_at FROM `" + irrdbTable(typ) + "` WHERE customer_id = ? AND protocol = ? ORDER BY " + order
	if err := h.App.DB.SelectContext(ctx, &entries, q, custID, proto); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	l, _ := h.App.Store.Irrdb.UpdateLogFor(ctx, custID)
	key := irrdbRunKey(custID, typ, proto)
	if app.IsSuperUser(ctx) && r.URL.Query().Get("reset_cache") == "1" {
		irrdbRunsMu.Lock()
		delete(irrdbRuns, key)
		irrdbRunsMu.Unlock()
	}
	irrdbRunsMu.Lock()
	run := irrdbRuns[key]
	irrdbRunsMu.Unlock()
	out := map[string]any{"customer": map[string]any{"id": c.ID, "name": c.Name.String, "shortname": c.Shortname.String, "abbreviated_name": c.AbbreviatedName.String, "autsys": c.Autsys.Int64, "as_macro": macro}, "type": typ, "protocol": proto, "entries": entries, "log": l, "updating": false, "updated": nil}
	if run != nil {
		out["updating"] = run.Updating
		if run.Done {
			out["updated"] = map[string]any{"at": run.At, "result": run.Result, "error": run.Err}
		}
	}
	app.JSON(w, http.StatusOK, out, false)
}

func irrdbTable(typ string) string {
	if typ == "asn" {
		return "irrdb_asn"
	}
	return "irrdb_prefix"
}

// UIIrrdbUpdate is POST /api/v4/ui/irrdb/{cust}/{type}/{protocol}/update.
func (h *Handler) UIIrrdbUpdate(w http.ResponseWriter, r *http.Request) {
	custID, proto := paramInt(r, "cust"), int(paramInt(r, "protocol"))
	typ := strings.ToLower(urlParam(r, "type"))
	if typ != "asn" && typ != "prefix" || proto != 4 && proto != 6 {
		app.JSONNotFound(w, r)
		return
	}
	c, err := h.App.Store.Customers.GetByID(r.Context(), custID)
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	key := irrdbRunKey(custID, typ, proto)
	irrdbRunsMu.Lock()
	if run := irrdbRuns[key]; run != nil && run.Updating {
		irrdbRunsMu.Unlock()
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Update already in progress."}, false)
		return
	}
	irrdbRuns[key] = &irrdbRun{Updating: true, At: time.Now()}
	irrdbRunsMu.Unlock()

	// The update needs bgpq3/bgpq4 and network access; run it in the background
	// like upstream's queued job.
	cfg := h.App.Config
	log := h.App.Log
	go func(cc *models.Customer) {
		bg := context.Background()
		q, qerr := irrdb.NewQuerier(cfg, log)
		res, uerr := (*irrdb.UpdateResult)(nil), error(nil)
		if qerr != nil {
			uerr = qerr
		} else {
			up := &irrdb.Updater{Q: q, St: h.App.Store, Log: log, Type: typ}
			res, uerr = up.Update(bg, cc)
		}
		irrdbRunsMu.Lock()
		run := irrdbRuns[key]
		if run == nil {
			run = &irrdbRun{}
			irrdbRuns[key] = run
		}
		run.Updating, run.Done, run.At = false, true, time.Now()
		run.Result, run.Err = res, ""
		if uerr != nil {
			run.Err = uerr.Error()
			if log != nil {
				log.Warn("IRRDB update failed", "cust", cc.Name.String, "type", typ, "proto", proto, "err", uerr.Error())
			}
		}
		irrdbRunsMu.Unlock()
	}(c)
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "IRRDB update started."}, false)
}
