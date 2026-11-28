package api

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// Statistics pages (upstream StatisticsController): member statistics graph
// wall, member drill-down, league table, utilisation and the P2P table. The
// data comes from the traffic_daily / traffic_daily_phys_ints / p2p_daily_stats
// tables filled by the nightly statistics task.

func statMetric(r *http.Request, def string) (label, col string) {
	label = r.URL.Query().Get("metric")
	switch label {
	case "Max":
		return "Max", "max"
	case "Average":
		return "Average", "avg"
	case "Total":
		return "Total", "tot"
	}
	return def, map[string]string{"Max": "max", "Total": "tot", "Average": "avg"}[def]
}

var reDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// UIStatisticsMembers is GET /api/v4/ui/statistics/members?vlan=&infra=&protocol=&category=&period=.
func (h *Handler) UIStatisticsMembers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	type target struct {
		CustID     int64  `db:"custid" json:"cust_id"`
		CustName   string `db:"custname" json:"cust_name"`
		Shortname  string `db:"shortname" json:"shortname"`
		VIID       int64  `db:"viid" json:"vi_id"`
		VIName     string `db:"viname" json:"vi_name"`
		VLIID      *int64 `db:"vliid" json:"vli_id"`
		IPv4       string `db:"ipv4" json:"ipv4"`
		IPv6       string `db:"ipv6" json:"ipv6"`
		Speed      int64  `db:"speed" json:"speed"`
		NumPorts   int64  `db:"numports" json:"num_ports"`
		VlanNumber *int64 `db:"vlannumber" json:"vlan_number"`
	}
	targets := []target{}
	if infra := app.Atoi64(q.Get("infra")); infra > 0 {
		if err := h.App.DB.SelectContext(ctx, &targets, `SELECT vi.custid, c.name AS custname, COALESCE(c.shortname,'') AS shortname, vi.id AS viid, COALESCE(vi.name,'') AS viname,
			NULL AS vliid, '' AS ipv4, '' AS ipv6, COALESCE(SUM(COALESCE(pi.rate_limit, pi.speed)), 0) AS speed, COUNT(pi.id) AS numports, NULL AS vlannumber
			FROM virtualinterface vi JOIN cust c ON c.id = vi.custid LEFT JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id
			JOIN switchport sp ON sp.id = pi.switchportid JOIN switch s ON s.id = sp.switchid
			WHERE s.infrastructure = ? AND vi.custid IN (SELECT id FROM cust WHERE `+models.CustScope(models.SQLCustCurrent, "cust")+`)
			GROUP BY vi.id ORDER BY c.name`, infra); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if vlan := app.Atoi64(q.Get("vlan")); vlan > 0 {
		var proto int64
		if p := q.Get("protocol"); p == "4" || p == "6" {
			proto = app.Atoi64(p)
		}
		cond := ""
		if proto == 4 {
			cond = " AND vli.ipv4enabled = 1"
		} else if proto == 6 {
			cond = " AND vli.ipv6enabled = 1"
		}
		if err := h.App.DB.SelectContext(ctx, &targets, `SELECT vi.custid, c.name AS custname, COALESCE(c.shortname,'') AS shortname, vi.id AS viid, COALESCE(vi.name,'') AS viname,
			vli.id AS vliid, COALESCE(a4.address,'') AS ipv4, COALESCE(a6.address,'') AS ipv6, COALESCE(SUM(COALESCE(pi.rate_limit, pi.speed)), 0) AS speed, COUNT(DISTINCT pi.id) AS numports, v.number AS vlannumber
			FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid JOIN cust c ON c.id = vi.custid
			LEFT JOIN ipv4address a4 ON a4.id = vli.ipv4addressid LEFT JOIN ipv6address a6 ON a6.id = vli.ipv6addressid
			LEFT JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id LEFT JOIN vlan v ON v.id = vli.vlanid
			WHERE vli.vlanid = ?`+cond+` AND vi.custid IN (SELECT id FROM cust WHERE `+models.CustScope(models.SQLCustCurrent, "cust")+`)
			GROUP BY vli.id ORDER BY c.name`, vlan); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	vlans, _ := h.App.Store.Interfaces.VlansAll(ctx)
	infras, _ := h.App.Store.Infra.Infrastructures(ctx)
	if targets == nil {
		targets = []target{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"targets": targets, "vlans": vlans, "infrastructures": infras}, false)
}

// UIStatisticsMember is GET /api/v4/ui/statistics/member/{id}: the customer with
// its virtual / physical interfaces for the drill-down graphs.
func (h *Handler) UIStatisticsMember(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	c, _ := h.App.Store.Customers.GetByID(r.Context(), id)
	if c == nil {
		app.JSONNotFound(w, r)
		return
	}
	v, err := h.App.Store.Customers.InterfacesFor(r.Context(), id)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if v == nil {
		v = []store.VirtualInterfaceFull{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"customer": map[string]any{"id": c.ID, "name": c.Name.String, "shortname": c.Shortname.String, "formatted_name": c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat), "autsys": c.Autsys.Int64}, "interfaces": interfaceViews(r.Context(), h.App.Store, v)}, false)
}

// UIStatisticsLeagueTable is GET /api/v4/ui/statistics/league-table?day=&metric=&category=.
func (h *Handler) UIStatisticsLeagueTable(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("day")
	if !reDay.MatchString(day) {
		day = time.Now().Format("2006-01-02")
	}
	metricLabel, metric := statMetric(r, "Total")
	category := r.URL.Query().Get("category")
	if category == "" {
		category = "bits"
	}
	type row struct {
		ID          int64  `db:"id" json:"id"`
		Day         string `db:"day" json:"day"`
		Category    string `db:"category" json:"category"`
		CustID      int64  `db:"cust_id" json:"cust_id"`
		Name        string `db:"name" json:"name"`
		Short       string `db:"shortname" json:"shortname"`
		DayTotIn    *int64 `db:"day_tot_in" json:"day_tot_in"`
		DayTotOut   *int64 `db:"day_tot_out" json:"day_tot_out"`
		DayMaxIn    *int64 `db:"day_max_in" json:"day_max_in"`
		DayMaxOut   *int64 `db:"day_max_out" json:"day_max_out"`
		DayAvgIn    *int64 `db:"day_avg_in" json:"day_avg_in"`
		DayAvgOut   *int64 `db:"day_avg_out" json:"day_avg_out"`
		WeekTotIn   *int64 `db:"week_tot_in" json:"week_tot_in"`
		WeekTotOut  *int64 `db:"week_tot_out" json:"week_tot_out"`
		WeekMaxIn   *int64 `db:"week_max_in" json:"week_max_in"`
		WeekMaxOut  *int64 `db:"week_max_out" json:"week_max_out"`
		WeekAvgIn   *int64 `db:"week_avg_in" json:"week_avg_in"`
		WeekAvgOut  *int64 `db:"week_avg_out" json:"week_avg_out"`
		MonthTotIn  *int64 `db:"month_tot_in" json:"month_tot_in"`
		MonthTotOut *int64 `db:"month_tot_out" json:"month_tot_out"`
		MonthMaxIn  *int64 `db:"month_max_in" json:"month_max_in"`
		MonthMaxOut *int64 `db:"month_max_out" json:"month_max_out"`
		MonthAvgIn  *int64 `db:"month_avg_in" json:"month_avg_in"`
		MonthAvgOut *int64 `db:"month_avg_out" json:"month_avg_out"`
		YearTotIn   *int64 `db:"year_tot_in" json:"year_tot_in"`
		YearTotOut  *int64 `db:"year_tot_out" json:"year_tot_out"`
		YearMaxIn   *int64 `db:"year_max_in" json:"year_max_in"`
		YearMaxOut  *int64 `db:"year_max_out" json:"year_max_out"`
		YearAvgIn   *int64 `db:"year_avg_in" json:"year_avg_in"`
		YearAvgOut  *int64 `db:"year_avg_out" json:"year_avg_out"`
	}
	rows := []row{}
	q := "SELECT td.id, td.cust_id, " + strings.Join(leagueCols(), ", ") + ", c.name, COALESCE(c.shortname,'') AS shortname FROM traffic_daily td LEFT JOIN cust c ON c.id = td.cust_id" +
		" WHERE td.day = ? AND td.category = ?"
	if err := h.App.DB.SelectContext(r.Context(), &rows, q, day, category); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var days []string
	_ = h.App.DB.SelectContext(r.Context(), &days, "SELECT DISTINCT day FROM traffic_daily ORDER BY day DESC LIMIT 60")
	if days == nil {
		days = []string{}
	}
	// Rank by the day metric total (as the view does).
	sort.SliceStable(rows, func(i, j int) bool {
		v := func(x *int64) int64 {
			if x == nil {
				return 0
			}
			return *x
		}
		var ti, tj int64
		switch metric {
		case "max":
			ti, tj = v(rows[i].DayMaxIn)+v(rows[i].DayMaxOut), v(rows[j].DayMaxIn)+v(rows[j].DayMaxOut)
		case "avg":
			ti, tj = v(rows[i].DayAvgIn)+v(rows[i].DayAvgOut), v(rows[j].DayAvgIn)+v(rows[j].DayAvgOut)
		default:
			ti, tj = v(rows[i].DayTotIn)+v(rows[i].DayTotOut), v(rows[j].DayTotIn)+v(rows[j].DayTotOut)
		}
		return ti > tj
	})
	if rows == nil {
		rows = []row{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"rows": rows, "days": days, "day": day, "metric": metricLabel, "metric_col": metric, "category": category}, false)
}

// UIStatisticsUtilisation is GET /api/v4/ui/statistics/utilisation?day=&metric=&category=&period=&vlan=.
func (h *Handler) UIStatisticsUtilisation(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	switch period {
	case "day", "week", "month", "year":
	default:
		period = "month"
	}
	var days []string
	_ = h.App.DB.SelectContext(r.Context(), &days, "SELECT DISTINCT day FROM traffic_daily_phys_ints ORDER BY day DESC LIMIT 60")
	if days == nil {
		days = []string{}
	}
	day := r.URL.Query().Get("day")
	if day == "" || !reDay.MatchString(day) {
		if len(days) > 0 {
			day = days[0]
		} else {
			day = ""
		}
	}
	category := r.URL.Query().Get("category")
	if category == "" {
		category = "bits"
	}
	vid := app.Atoi64(r.URL.Query().Get("vlan"))
	type row struct {
		CustID   int64    `db:"cid" json:"cust_id"`
		CustName string   `db:"cname" json:"cust_name"`
		Switch   string   `db:"switch" json:"switch"`
		VIID     int64    `db:"viid" json:"vi_id"`
		MaxIn    *int64   `db:"max_in" json:"max_in"`
		MaxOut   *int64   `db:"max_out" json:"max_out"`
		NumPorts int64    `db:"num_ports_in_lag" json:"num_ports_in_lag"`
		Speed    *int64   `db:"vi_speed" json:"vi_speed"`
		Util     *float64 `db:"util" json:"util"`
	}
	rows := []row{}
	if day != "" {
		q := fmt.Sprintf(`SELECT c.id AS cid, COALESCE(c.abbreviatedName, c.name) AS cname, ANY_VALUE(s.name) AS switch, vi.id AS viid,
			SUM(tdpi.%[1]s_max_in) AS max_in, SUM(tdpi.%[1]s_max_out) AS max_out, COUNT(pi.id) AS num_ports_in_lag,
			SUM(COALESCE(pi.rate_limit, pi.speed)) AS vi_speed,
			ROUND(GREATEST((MAX(tdpi.%[1]s_max_in)/1000000/MAX(COALESCE(pi.rate_limit, pi.speed)))*100, (MAX(tdpi.%[1]s_max_out)/1000000/MAX(COALESCE(pi.rate_limit, pi.speed)))*100), 2) AS util
			FROM traffic_daily_phys_ints tdpi
			LEFT JOIN physicalinterface pi ON pi.id = tdpi.physicalinterface_id
			LEFT JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid
			LEFT JOIN cust c ON c.id = vi.custid
			LEFT JOIN switchport sp ON sp.id = pi.switchportid
			LEFT JOIN switch s ON s.id = sp.switchid`, period)
		args := []any{day, category}
		if vid > 0 {
			q += " LEFT JOIN vlaninterface vli ON vli.virtualinterfaceid = vi.id WHERE vli.vlanid = ? AND tdpi.day = ? AND tdpi.category = ?"
			args = []any{vid, day, category}
		} else {
			q += " WHERE tdpi.day = ? AND tdpi.category = ?"
		}
		q += " GROUP BY vi.id ORDER BY util DESC"
		if err := h.App.DB.SelectContext(r.Context(), &rows, q, args...); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	vlans, _ := h.App.Store.Interfaces.VlansAll(r.Context())
	if rows == nil {
		rows = []row{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"rows": rows, "days": days, "day": day, "period": period, "category": category, "vlan": vid, "vlans": vlans}, false)
}

// UIStatisticsP2pTable is GET /api/v4/ui/statistics/p2p-table?day=&custid=.
func (h *Handler) UIStatisticsP2pTable(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		app.JSONAbort(w, r, http.StatusForbidden, "You are not authorised to view this page.")
		return
	}
	custID := app.Atoi64(r.URL.Query().Get("custid"))
	if !u.IsSuperUser() {
		custID = u.CustID.Int64
	}
	var days []string
	_ = h.App.DB.SelectContext(r.Context(), &days, "SELECT DISTINCT day FROM p2p_daily_stats ORDER BY day DESC LIMIT 60")
	if days == nil {
		days = []string{}
	}
	day := r.URL.Query().Get("day")
	if day == "" || !contains(days, day) {
		if len(days) > 0 {
			day = days[0]
		} else {
			day = ""
		}
	}
	type peer struct {
		PeerID   int64  `db:"peer_id" json:"peer_id"`
		PeerName string `db:"peer_name" json:"peer_name"`
		V4TotIn  *int64 `db:"ipv4_total_in" json:"ipv4_total_in"`
		V4TotOut *int64 `db:"ipv4_total_out" json:"ipv4_total_out"`
		V6TotIn  *int64 `db:"ipv6_total_in" json:"ipv6_total_in"`
		V6TotOut *int64 `db:"ipv6_total_out" json:"ipv6_total_out"`
		V4MaxIn  *int64 `db:"ipv4_max_in" json:"ipv4_max_in"`
		V4MaxOut *int64 `db:"ipv4_max_out" json:"ipv4_max_out"`
		V6MaxIn  *int64 `db:"ipv6_max_in" json:"ipv6_max_in"`
		V6MaxOut *int64 `db:"ipv6_max_out" json:"ipv6_max_out"`
	}
	stats := []peer{}
	if day != "" && custID > 0 {
		if err := h.App.DB.SelectContext(r.Context(), &stats, `SELECT p.*, COALESCE(c.name,'') AS peer_name FROM p2p_daily_stats p LEFT JOIN cust c ON c.id = p.peer_id
			WHERE p.day = ? AND p.cust_id = ? ORDER BY peer_name`, day, custID); err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	custs, _ := h.App.Store.Customers.ListAll(r.Context())
	type co struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	cl := []co{}
	for _, c := range custs {
		if c.Status.Int64 == models.CustStatusNormal && c.DateJoin.Valid && (!c.DateLeave.Valid || c.DateLeave.Time.After(time.Now())) {
			cl = append(cl, co{c.ID, c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)})
		}
	}
	if stats == nil {
		stats = []peer{}
	}
	var cust any
	if c, err := h.App.Store.Customers.GetByID(r.Context(), custID); err == nil {
		cust = map[string]any{"id": c.ID, "name": c.Name.String, "shortname": c.Shortname.String}
	}
	app.JSON(w, http.StatusOK, map[string]any{"days": days, "day": day, "stats": stats, "customers": cl, "cust_id": custID, "customer": cust}, false)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// leagueCols lists the traffic_daily metric columns of the league table.
func leagueCols() []string {
	var cols []string
	for _, p := range []string{"day", "week", "month", "year"} {
		for _, m := range []string{"tot", "max", "avg"} {
			cols = append(cols, "td."+p+"_"+m+"_in", "td."+p+"_"+m+"_out")
		}
	}
	return cols
}
