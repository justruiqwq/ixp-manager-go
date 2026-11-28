package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Read side of the change log (upstream LogController), login history
// (LoginHistoryController) and the global search (SearchController).

// UILogs is GET /api/v4/ui/logs?model=&model_id=&user=&action=&created_at=&page=.
func (h *Handler) UILogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	model, modelID, user, action, createdAt := strings.TrimSpace(q.Get("model")), strings.TrimSpace(q.Get("model_id")), strings.TrimSpace(q.Get("user")), q.Get("action"), strings.TrimSpace(q.Get("created_at"))
	if action != models.LogActionCreated && action != models.LogActionUpdated && action != models.LogActionDeleted {
		action = ""
	}
	if user != "" {
		var n int
		_ = h.App.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM user WHERE username = ?", user)
		if n == 0 {
			user = ""
		}
	}
	// Distinct models / users for the filter selects.
	var modelList []string
	_ = h.App.DB.SelectContext(ctx, &modelList, "SELECT DISTINCT model FROM log ORDER BY model")
	if modelList == nil {
		modelList = []string{}
	}
	if model != "" {
		found := false
		for _, m := range modelList {
			if m == model {
				found = true
			}
		}
		if !found {
			modelList = append([]string{model}, modelList...)
		}
	}
	type opt struct {
		UserID   int64  `db:"user_id" json:"user_id"`
		Username string `db:"username" json:"username"`
	}
	var users []opt
	_ = h.App.DB.SelectContext(ctx, &users, "SELECT DISTINCT u.id AS user_id, u.username FROM log LEFT JOIN user u ON u.id = log.user_id ORDER BY u.username")
	if users == nil {
		users = []opt{}
	}

	where := " WHERE 1=1"
	args := []any{}
	if model != "" {
		where += " AND log.model LIKE ?"
		args = append(args, model)
	}
	if modelID != "" {
		where += " AND log.model_id = ?"
		args = append(args, app.Atoi64(modelID))
	}
	if user != "" {
		where += " AND EXISTS (SELECT 1 FROM user u WHERE u.id = log.user_id AND u.username = ?)"
		args = append(args, user)
	}
	if action != "" {
		where += " AND log.action = ?"
		args = append(args, action)
	}
	if createdAt != "" {
		where += " AND log.created_at LIKE ?"
		args = append(args, createdAt+"%")
	}
	var total int64
	_ = h.App.DB.GetContext(ctx, &total, "SELECT COUNT(*) FROM log"+where, args...)
	perPage := 20
	page := app.Atoi64(q.Get("page"))
	if page < 1 {
		page = 1
	}
	type row struct {
		models.Log
		Username string `db:"username" json:"username"`
	}
	rows := []row{}
	_ = h.App.DB.SelectContext(ctx, &rows, "SELECT log.*, COALESCE(u.username,'') AS username FROM log LEFT JOIN user u ON u.id = log.user_id"+where+" ORDER BY log.created_at DESC, log.id DESC LIMIT ? OFFSET ?", append(args, perPage, (page-1)*int64(perPage))...)
	lastPage := (total + int64(perPage) - 1) / int64(perPage)
	if lastPage < 1 {
		lastPage = 1
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"logs": rows, "models": modelList, "users": users, "total": total, "per_page": perPage, "current_page": page, "last_page": lastPage,
		"filters": map[string]string{"model": model, "model_id": modelID, "user": user, "action": action, "created_at": createdAt},
	}, false)
}

// UILog is GET /api/v4/ui/logs/{id}.
func (h *Handler) UILog(w http.ResponseWriter, r *http.Request) {
	type row struct {
		models.Log
		Username string `db:"username" json:"username"`
	}
	var l row
	if err := h.App.DB.GetContext(r.Context(), &l, "SELECT log.*, COALESCE(u.username,'') AS username FROM log LEFT JOIN user u ON u.id = log.user_id WHERE log.id = ?", paramInt(r, "id")); err != nil {
		app.JSONNotFound(w, r)
		return
	}
	app.JSON(w, http.StatusOK, l, false)
}

// UILoginHistory is GET /api/v4/ui/login-history (LoginHistoryController@list).
func (h *Handler) UILoginHistory(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID            int64         `db:"id" json:"id"`
		C2UID         int64         `db:"c2u_id" json:"c2u_id"`
		Username      string        `db:"username" json:"username"`
		Email         string        `db:"email" json:"email"`
		CustID        int64         `db:"cust_id" json:"cust_id"`
		CustName      string        `db:"cust_name" json:"cust_name"`
		LastLoginVia  db.NullString `db:"last_login_via" json:"last_login_via"`
		LastLoginDate *db.NullTime  `db:"last_login_date" json:"last_login_date"`
	}
	rows := []row{}
	if err := h.App.DB.SelectContext(r.Context(), &rows, `SELECT customer_to_users.last_login_date AS last_login_date, customer_to_users.last_login_via AS last_login_via,
		customer_to_users.id AS c2u_id, user.id AS id, user.username AS username, user.email AS email, cust.id AS cust_id, cust.name AS cust_name
		FROM customer_to_users JOIN user ON user.id = customer_to_users.user_id JOIN cust ON cust.id = customer_to_users.customer_id
		ORDER BY customer_to_users.last_login_date DESC`); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	app.JSON(w, http.StatusOK, rows, false)
}

// UILoginHistoryUser is GET /api/v4/ui/login-history/{id}?limit= (LoginHistoryController@view).
func (h *Handler) UILoginHistoryUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := paramInt(r, "id")
	u, err := h.App.Store.Users.GetByID(ctx, id)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	type hist struct {
		models.UserLoginHistory
		CustName string `db:"cust_name" json:"cust_name"`
	}
	rows := []hist{}
	q := `SELECT user_logins.*, COALESCE(cust.name,'') AS cust_name FROM user_logins
		LEFT JOIN customer_to_users ON customer_to_users.id = user_logins.customer_to_user_id
		LEFT JOIN cust ON cust.id = customer_to_users.customer_id
		LEFT JOIN user ON user.id = customer_to_users.user_id WHERE user.id = ? ORDER BY user_logins.at DESC`
	args := []any{id}
	if limit := app.Atoi64(r.URL.Query().Get("limit")); limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	if err := h.App.DB.SelectContext(ctx, &rows, q, args...); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ms, _ := h.App.Store.Users.Memberships(ctx, u.ID)
	app.JSON(w, http.StatusOK, map[string]any{"user": u, "histories": rows, "memberships": ms}, false)
}

// ---------------------------------------------------------------------------
// Search
// ---------------------------------------------------------------------------

var (
	reSearchPPP     = regexp.MustCompile(`^PPP\-(\d+)$`)
	reSearchXC      = regexp.MustCompile(`^xc:\s*(.*)\s*$`)
	reSearchIPv4    = regexp.MustCompile(`^(\.\d{1,3}|\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})$`)
	reSearchMAC     = regexp.MustCompile(`(?i)^([a-f0-9]{12}|[a-f0-9]{2}:[a-f0-9]{2}:[a-f0-9]{2}:[a-f0-9]{2}:[a-f0-9]{2}:[a-f0-9]{2})$`)
	reSearchIPv6    = regexp.MustCompile(`(?i)^(:[0-9a-f]{1,4}|[0-9a-f]{1,4}:.*:[0-9a-f]{1,4})$`)
	reSearchASN     = regexp.MustCompile(`(?i)^(?:as)?(\d+)$`)
	reSearchASMacro = regexp.MustCompile(`^AS-(.*)$`)
	reSearchUser    = regexp.MustCompile(`^@([a-zA-Z0-9]+)$`)
)

type searchCustomer struct {
	ID              int64  `db:"id" json:"id"`
	Name            string `db:"name" json:"name"`
	Shortname       string `db:"shortname" json:"shortname"`
	AbbreviatedName string `db:"abbreviatedName" json:"abbreviated_name"`
	Autsys          int64  `db:"autsys" json:"autsys"`
	PeeringMacro    string `db:"peeringmacro" json:"peeringmacro"`
}

type searchInterface struct {
	CustID     int64  `db:"custid" json:"custid"`
	VIID       int64  `db:"viid" json:"vi_id"`
	VIName     string `db:"viname" json:"vi_name"`
	VLIID      *int64 `db:"vliid" json:"vli_id"`
	VlanNumber *int64 `db:"vlannumber" json:"vlan_number"`
	IPv4       string `db:"ipv4" json:"ipv4"`
	IPv6       string `db:"ipv6" json:"ipv6"`
	MAC        string `db:"mac" json:"mac"`
	Source     string `db:"source" json:"source"` // discovered | configured
}

func (h *Handler) searchCustomers(r *http.Request, where string, args ...any) []searchCustomer {
	var out []searchCustomer
	_ = h.App.DB.SelectContext(r.Context(), &out, "SELECT c.id, c.name, COALESCE(c.shortname,'') AS shortname, COALESCE(c.abbreviatedName,'') AS abbreviatedName, COALESCE(c.autsys,0) AS autsys, COALESCE(c.peeringmacro,'') AS peeringmacro FROM cust c WHERE "+where, args...)
	if out == nil {
		out = []searchCustomer{}
	}
	return out
}

// UISearch is GET /api/v4/ui/search?q= (SearchController@do).
func (h *Handler) UISearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	search := strings.Trim(strings.TrimSpace(r.URL.Query().Get("q")), "%")
	out := map[string]any{"search": search, "type": "", "customers": []any{}, "interfaces": []any{}, "users": []any{}, "contacts": []any{}, "patch_panel_ports": []any{}, "redirect": ""}
	if search == "" {
		app.JSON(w, http.StatusOK, out, false)
		return
	}
	ipRows := func(table, col string) []searchInterface {
		var rows []searchInterface
		_ = h.App.DB.SelectContext(ctx, &rows, `SELECT vi.custid, vi.id AS viid, COALESCE(vi.name,'') AS viname, vli.id AS vliid, v.number AS vlannumber,
			COALESCE(a4.address,'') AS ipv4, COALESCE(a6.address,'') AS ipv6, '' AS mac, '' AS source
			FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid
			LEFT JOIN ipv4address a4 ON a4.id = vli.ipv4addressid LEFT JOIN ipv6address a6 ON a6.id = vli.ipv6addressid
			LEFT JOIN vlan v ON v.id = vli.vlanid
			WHERE `+col+`.address LIKE ? ORDER BY vi.id, vli.id`, "%"+strings.ToLower(search))
		return rows
	}
	groupIP := func(rows []searchInterface) ([]searchCustomer, []searchInterface) {
		ids := map[int64]bool{}
		for _, x := range rows {
			ids[x.CustID] = true
		}
		custs := []searchCustomer{}
		for id := range ids {
			custs = append(custs, h.searchCustomers(r, "c.id = ?", id)...)
		}
		if rows == nil {
			rows = []searchInterface{}
		}
		return custs, rows
	}
	switch {
	case reSearchPPP.MatchString(search):
		m := reSearchPPP.FindStringSubmatch(search)
		var pppID int64
		_ = h.App.DB.GetContext(ctx, &pppID, "SELECT id FROM patch_panel_port WHERE id = ?", app.Atoi64(m[1]))
		if pppID != 0 {
			out["redirect"] = fmt.Sprintf("/patch-panel-port/%d", pppID)
		}
	case reSearchXC.MatchString(search):
		m := reSearchXC.FindStringSubmatch(search)
		out["type"] = "ppp-xc"
		type ppp struct {
			ID          int64  `db:"id" json:"id"`
			Name        string `db:"name" json:"name"`
			Description string `db:"description" json:"description"`
			CustID      *int64 `db:"custid" json:"cust_id"`
			Customer    string `db:"customer" json:"customer"`
			Panel       string `db:"panel" json:"panel"`
			ColoRef     string `db:"colo_circuit_ref" json:"colo_circuit_ref"`
		}
		var rows []ppp
		_ = h.App.DB.SelectContext(ctx, &rows, `SELECT ppp.id, ppp.name, COALESCE(ppp.description,'') AS description, ppp.custid, COALESCE(c.name,'') AS customer, COALESCE(pp.name,'') AS panel, COALESCE(ppp.colo_circuit_ref,'') AS colo_circuit_ref
			FROM patch_panel_port ppp LEFT JOIN cust c ON c.id = ppp.custid LEFT JOIN patch_panel pp ON pp.id = ppp.patch_panel_id
			WHERE ppp.colo_circuit_ref LIKE ? OR ppp.colo_billing_ref LIKE ? ORDER BY ppp.id ASC`, "%"+m[1]+"%", "%"+m[1]+"%")
		if rows == nil {
			rows = []ppp{}
		}
		if len(rows) == 1 {
			out["redirect"] = fmt.Sprintf("/patch-panel-port/%d", rows[0].ID)
		}
		out["patch_panel_ports"] = rows
	case reSearchIPv4.MatchString(search):
		out["type"] = "ipv4"
		c, i := groupIP(ipRows("ipv4address", "a4"))
		out["customers"], out["interfaces"] = c, i
	case reSearchMAC.MatchString(search):
		out["type"] = "mac"
		mac := strings.ToLower(reNonMAC.ReplaceAllString(search, ""))
		var discovered []searchInterface
		_ = h.App.DB.SelectContext(ctx, &discovered, `SELECT vi.custid, vi.id AS viid, COALESCE(vi.name,'') AS viname, NULL AS vliid, NULL AS vlannumber, '' AS ipv4, '' AS ipv6, m.mac AS mac, 'discovered' AS source
			FROM virtualinterface vi JOIN macaddress m ON m.virtualinterfaceid = vi.id WHERE m.mac = ? ORDER BY vi.id`, mac)
		var configured []searchInterface
		_ = h.App.DB.SelectContext(ctx, &configured, `SELECT vi.custid, vi.id AS viid, COALESCE(vi.name,'') AS viname, vli.id AS vliid, v.number AS vlannumber, COALESCE(a4.address,'') AS ipv4, COALESCE(a6.address,'') AS ipv6, l.mac AS mac, 'configured' AS source
			FROM vlaninterface vli JOIN l2address l ON l.vlan_interface_id = vli.id JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid
			LEFT JOIN ipv4address a4 ON a4.id = vli.ipv4addressid LEFT JOIN ipv6address a6 ON a6.id = vli.ipv6addressid LEFT JOIN vlan v ON v.id = vli.vlanid
			WHERE l.mac = ? ORDER BY vi.id, vli.id`, mac)
		c, _ := groupIP(append(discovered, configured...))
		ifaces := map[int64]searchInterface{}
		for _, x := range append(discovered, configured...) {
			if _, ok := ifaces[x.VIID]; !ok {
				ifaces[x.VIID] = x
			}
		}
		list := []searchInterface{}
		for _, x := range ifaces {
			list = append(list, x)
		}
		out["customers"], out["interfaces"] = c, list
	case reSearchIPv6.MatchString(search):
		out["type"] = "ipv6"
		c, i := groupIP(ipRows("ipv6address", "a6"))
		out["customers"], out["interfaces"] = c, i
	case reSearchASN.MatchString(search):
		m := reSearchASN.FindStringSubmatch(search)
		out["type"] = "asn"
		out["customers"] = h.searchCustomers(r, "c.autsys = ?", app.Atoi64(m[1]))
	case reSearchASMacro.MatchString(strings.ToUpper(search)):
		out["type"] = "asmacro"
		out["customers"] = h.searchCustomers(r, "(c.peeringmacro = ? OR c.peeringmacrov6 = ?)", search, search)
	case reSearchUser.MatchString(search):
		m := reSearchUser.FindStringSubmatch(search)
		out["type"] = "username"
		out["users"] = h.searchUsers(r, "u.username LIKE ?", "%"+m[1]+"%")
	case emailRe.MatchString(search):
		out["type"] = "email"
		out["users"] = h.searchUsers(r, "u.email = ?", search)
		out["contacts"] = h.queryMaps(r, "SELECT con.*, COALESCE(c.name,'') AS customer FROM contact con LEFT JOIN cust c ON c.id = con.custid WHERE con.email = ? ORDER BY con.name", search)
	default:
		out["type"] = "cust_wild"
		wild := "%" + search + "%"
		out["customers"] = h.searchCustomers(r, `c.id IN (SELECT c2.id FROM cust c2 LEFT JOIN company_registration_detail r ON r.id = c2.company_registered_detail_id
			WHERE c2.name LIKE ? OR c2.shortname LIKE ? OR c2.abbreviatedName LIKE ? OR r.registeredName LIKE ?)`, wild, wild, wild, wild)
	}
	app.JSON(w, http.StatusOK, out, false)
}

var reNonMAC = regexp.MustCompile(`[^a-f0-9]`)

// queryMaps runs a query and returns every row as a map (strings / ints / times).
func (h *Handler) queryMaps(r *http.Request, q string, args ...any) []map[string]any {
	rows, err := h.App.DB.QueryxContext(r.Context(), q, args...)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		m := map[string]any{}
		if err := rows.MapScan(m); err != nil {
			continue
		}
		for k, v := range m {
			switch x := v.(type) {
			case []byte:
				m[k] = string(x)
			case time.Time:
				m[k] = x.Format("2006-01-02 15:04:05")
			}
		}
		out = append(out, m)
	}
	return out
}

// searchUsers returns users with their customer names.
func (h *Handler) searchUsers(r *http.Request, where string, args ...any) []map[string]any {
	return h.queryMaps(r, `SELECT u.id, u.username, u.email, COALESCE(u.name,'') AS name,
		(SELECT GROUP_CONCAT(c.name ORDER BY c.name SEPARATOR ', ') FROM customer_to_users c2u JOIN cust c ON c.id = c2u.customer_id WHERE c2u.user_id = u.id) AS customers
		FROM user u WHERE `+where+" ORDER BY u.username", args...)
}
