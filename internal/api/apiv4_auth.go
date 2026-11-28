package api

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/yuin/goldmark"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
)

// Layer2AddressStore is Layer2AddressController@store: POST /api/v4/ixps/store/{showFeMessage?}
func (h *Handler) Layer2AddressStore(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		textUnauthorized(w, "Unauthorized.")
		return
	}
	// Accept both form-encoded (upstream jQuery) and JSON (SPA) bodies.
	var vliID int64
	var mac string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in struct {
			VlanInterfaceID int64  `json:"vlan_interface_id"`
			MAC             string `json:"mac"`
		}
		if decodeJSON(r, &in) == nil {
			vliID, mac = in.VlanInterfaceID, models.NormalizeMAC(in.MAC)
		}
	} else {
		vliID = app.Atoi64(r.FormValue("vlan_interface_id"))
		mac = models.NormalizeMAC(r.FormValue("mac"))
	}
	if vliID == 0 || mac == "" {
		app.JSON(w, http.StatusOK, map[string]any{"danger": false, "message": "Invalid or missing MAC addresses"}, false)
		return
	}
	vli, vi, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), vliID)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !app.IsSuperUser(r.Context()) {
		if !h.App.Config.IXPFe.Layer2Addresses.CustomerCanEdit {
			http.NotFound(w, r)
			return
		}
		if vi == nil || vi.CustID.Int64 != u.CustID.Int64 {
			app.Text(w, http.StatusForbidden, "VLI / Customer mismatch")
			return
		}
		cfg := h.App.Config.IXPFe.Layer2Addresses
		if (cfg.EmailOnSuperuserChange || cfg.EmailOnCustomerChange) && cfg.EmailOnChangeDest == "" {
			app.Text(w, http.StatusUnauthorized, "Mandatory email on layer2 address change in place, however email is invalid.")
			return
		}
		if int64(len(vli.Layer2Addresses)) >= int64(cfg.MaxAddresses) {
			app.JSON(w, http.StatusOK, map[string]any{"danger": false, "message": "The maximum possible MAC addresses have been configured. Please delete a MAC before adding."}, false)
			return
		}
	}
	exists, _ := h.App.Store.Interfaces.Layer2AddressExistsOnVlan(r.Context(), mac, vli.VlanID.Int64)
	if exists {
		app.JSON(w, http.StatusOK, map[string]any{"danger": false, "message": "The MAC address already exists within this IXP VLAN"}, false)
		return
	}
	l2 := &models.Layer2Address{VlanInterfaceID: vliID, MAC: db.NullStringFrom(mac)}
	if err := h.App.Store.Interfaces.CreateLayer2Address(r.Context(), l2); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "l2address", "Layer2Address", l2.ID)
	if urlParam(r, "showFeMessage") != "" {
		app.PushAlert(r.Context(), "MAC address created.", app.AlertSuccess)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "MAC address created."}, false)
}

// Layer2AddressDelete is Layer2AddressController@delete: DELETE /api/v4/ixps/{l2a}/{showFeMessage?}
func (h *Handler) Layer2AddressDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		textUnauthorized(w, "Unauthorized.")
		return
	}
	id := paramInt(r, "l2a")
	l2, err := h.App.Store.Interfaces.Layer2AddressByID(r.Context(), id)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	vli, vi, err := h.App.Store.Interfaces.VlanInterfaceFull(r.Context(), l2.VlanInterfaceID)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !app.IsSuperUser(r.Context()) {
		if !h.App.Config.IXPFe.Layer2Addresses.CustomerCanEdit {
			http.NotFound(w, r)
			return
		}
		if vi == nil || vi.CustID.Int64 != u.CustID.Int64 {
			app.Text(w, http.StatusForbidden, "VLI / Customer mismatch")
			return
		}
		if int64(len(vli.Layer2Addresses)) <= int64(h.App.Config.IXPFe.Layer2Addresses.MinAddresses) {
			app.JSON(w, http.StatusOK, map[string]any{"danger": false, "message": "The minimum possible MAC addresses have been configured. Please add a MAC before deleting."}, false)
			return
		}
	}
	oldMAC := l2.MACFormatted(":")
	l2Before := h.rowAttrs(r.Context(), "l2address", id)
	if err := h.App.Store.Interfaces.DeleteLayer2Address(r.Context(), id); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "Layer2Address", id, l2Before)
	_ = oldMAC
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "MAC address deleted."}, false)
}

// CustomerNotesPing is GET /api/v4/customer-note/ping/{c?}
func (h *Handler) CustomerNotesPing(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		textUnauthorized(w, "Unauthorized.")
		return
	}
	custID := u.CustID.Int64
	if app.IsSuperUser(r.Context()) {
		if c := paramInt(r, "c"); c != 0 {
			custID = c
		}
	}
	u.SetPref(fmt.Sprintf("notes.last_read.%d", custID), time.Now().UTC().Format("2006-01-02 15:04:05"))
	_ = h.App.Store.Users.SavePrefs(r.Context(), u)
	app.JSON(w, http.StatusOK, true, false)
}

// CustomerNotesGet is GET /api/v4/customer-note/get/{cn}
func (h *Handler) CustomerNotesGet(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	if u == nil {
		textUnauthorized(w, "Unauthorized.")
		return
	}
	cn, err := h.getCustomerNote(r)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !app.IsSuperUser(r.Context()) && (cn.Private || cn.CustomerID != u.CustID.Int64) {
		app.Text(w, http.StatusForbidden, "Insufficient Permissions.")
		return
	}
	html := h.markdownToHTML(cn.Note)
	app.JSON(w, http.StatusOK, map[string]any{
		"note":            cn,
		"note_parseddown": html,
		"created_at":      cn.CreatedAt.Time.Format("2006-01-02 15:04:05"),
	}, false)
}

func (h *Handler) getCustomerNote(r *http.Request) (*models.CustomerNote, error) {
	id := paramInt(r, "cn")
	var cn models.CustomerNote
	if err := h.App.DB.GetContext(r.Context(), &cn, "SELECT * FROM cust_notes WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &cn, nil
}

// CustomerNotesCreate is POST /admin/api/v4/customer-note/create/customer/{cust}
func (h *Handler) CustomerNotesCreate(w http.ResponseWriter, r *http.Request) {
	custID := paramInt(r, "cust")
	if custID == 0 {
		app.JSONNotFound(w, r)
		return
	}
	cn := &models.CustomerNote{
		CustomerID: custID,
		Title:      r.FormValue("title"),
		Note:       r.FormValue("note"),
		Private:    r.FormValue("public") == "",
	}
	res, err := h.App.DB.ExecContext(r.Context(), "INSERT INTO cust_notes (customer_id, private, title, note, created_at, updated_at) VALUES (?,?,?,?,NOW(),NOW())", cn.CustomerID, cn.Private, cn.Title, cn.Note)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if nid, _ := res.LastInsertId(); nid != 0 {
		h.auditCreate(r, "cust_notes", "CustomerNote", nid)
	}
	var id int64
	_ = h.App.DB.GetContext(r.Context(), &id, "SELECT LAST_INSERT_ID()")
	cn.ID = id
	u := app.UserFrom(r.Context())
	if u != nil {
		u.SetPref(fmt.Sprintf("notes.last_read.%d", custID), time.Now().UTC().Format("2006-01-02 15:04:05"))
		_ = h.App.Store.Users.SavePrefs(r.Context(), u)
	}
	app.JSON(w, http.StatusOK, map[string]int64{"noteid": cn.ID}, false)
}

// CustomerNotesUpdate is PUT /admin/api/v4/customer-note/update/{cn}
func (h *Handler) CustomerNotesUpdate(w http.ResponseWriter, r *http.Request) {
	cn, err := h.getCustomerNote(r)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	title := htmlEscape(r.FormValue("title"))
	note := htmlEscape(r.FormValue("note"))
	private := r.FormValue("public") == ""
	noteBefore := h.rowAttrs(r.Context(), "cust_notes", cn.ID)
	if _, err := h.App.DB.ExecContext(r.Context(), "UPDATE cust_notes SET title=?, note=?, private=?, updated_at=NOW() WHERE id=?", title, note, private, cn.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditUpdate(r, "cust_notes", "CustomerNote", cn.ID, noteBefore)
	u := app.UserFrom(r.Context())
	if u != nil {
		u.SetPref(fmt.Sprintf("notes.last_read.%d", cn.CustomerID), time.Now().UTC().Format("2006-01-02 15:04:05"))
		_ = h.App.Store.Users.SavePrefs(r.Context(), u)
	}
	app.JSON(w, http.StatusOK, map[string]int64{"noteid": cn.ID}, false)
}

// CustomerNotesDelete is DELETE /admin/api/v4/customer-note/delete/{cn}
func (h *Handler) CustomerNotesDelete(w http.ResponseWriter, r *http.Request) {
	cn, err := h.getCustomerNote(r)
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	noteBefore := h.rowAttrs(r.Context(), "cust_notes", cn.ID)
	if _, err := h.App.DB.ExecContext(r.Context(), "DELETE FROM cust_notes WHERE id = ?", cn.ID); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditDelete(r, "CustomerNote", cn.ID, noteBefore)
	app.JSON(w, http.StatusOK, map[string]int64{"noteid": cn.ID}, false)
}

// CustomerNotesNotifyToggleCustomer is GET /admin/api/v4/customer-note/notify-toggle/customer/{cust}
func (h *Handler) CustomerNotesNotifyToggleCustomer(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	custID := paramInt(r, "cust")
	key := fmt.Sprintf("notes.customer_watching.%d", custID)
	nowWatching := !h.togglePref(u, key)
	if nowWatching {
		app.Text(w, http.StatusOK, "Unwatch All")
	} else {
		app.Text(w, http.StatusOK, "Watch All")
	}
}

// CustomerNotesNotifyToggleNote is GET /admin/api/v4/customer-note/notify-toggle/note/{cn}
func (h *Handler) CustomerNotesNotifyToggleNote(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	cnID := paramInt(r, "cn")
	key := fmt.Sprintf("notes.note_watching.%d", cnID)
	nowWatching := !h.togglePref(u, key)
	if nowWatching {
		app.Text(w, http.StatusOK, "Unwatch")
	} else {
		app.Text(w, http.StatusOK, "Watch")
	}
}

// togglePref flips a preference key and reports whether it was set before.
func (h *Handler) togglePref(u *models.User, key string) bool {
	v := u.Pref(key)
	if v != nil {
		u.SetPref(key, nil)
		_ = h.App.Store.Users.SavePrefs(context.Background(), u)
		return true
	}
	u.SetPref(key, time.Now().UTC().Format("2006-01-02 15:04:05"))
	_ = h.App.Store.Users.SavePrefs(context.Background(), u)
	return false
}

// UtilsMarkdown is POST /api/v4/utils/markdown
func (h *Handler) UtilsMarkdown(w http.ResponseWriter, r *http.Request) {
	text := r.FormValue("text")
	// Laravel's $r->text also reads JSON bodies (upstream SPA posts JSON).
	if text == "" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in struct{ Text string }
		if decodeJSON(r, &in) == nil {
			text = in.Text
		}
	}
	app.JSON(w, http.StatusOK, map[string]string{"html": h.markdownToHTML(text)}, false)
}

var mdHTMLRe = regexp.MustCompile(`<(/?[a-zA-Z0-9]+)([^>]*)(\s*/?)>`)

// markdownToHTML renders markdown (Parsedown) and sanitises the result
// (HTMLPurifier clean()). The sanitiser is a conservative allow-list.
func (h *Handler) markdownToHTML(src string) string {
	var sb strings.Builder
	if err := goldmark.Convert([]byte(src), &sb); err != nil {
		return ""
	}
	return sanitizeHTML(sb.String())
}

var allowedTags = map[string]bool{
	"a": true, "abbr": true, "b": true, "blockquote": true, "br": true, "caption": true, "code": true,
	"dd": true, "del": true, "details": true, "div": true, "dl": true, "dt": true, "em": true, "h1": true,
	"h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true, "i": true, "img": true,
	"ins": true, "kbd": true, "li": true, "mark": true, "ol": true, "p": true, "pre": true, "q": true,
	"s": true, "samp": true, "small": true, "span": true, "strike": true, "strong": true, "sub": true,
	"summary": true, "sup": true, "table": true, "tbody": true, "td": true, "tfoot": true, "th": true,
	"thead": true, "tr": true, "u": true, "ul": true,
}

var allowedAttrs = map[string]map[string]bool{
	"a":   {"href": true, "title": true},
	"img": {"src": true, "alt": true, "title": true, "width": true, "height": true},
	"td":  {"align": true, "colspan": true, "rowspan": true},
	"th":  {"align": true, "colspan": true, "rowspan": true},
}

func sanitizeHTML(in string) string {
	out := mdHTMLRe.ReplaceAllStringFunc(in, func(m string) string {
		sub := mdHTMLRe.FindStringSubmatch(m)
		tag := strings.ToLower(sub[1])
		closing := strings.HasPrefix(tag, "/")
		tag = strings.TrimPrefix(tag, "/")
		if !allowedTags[tag] {
			return ""
		}
		if closing {
			return "</" + tag + ">"
		}
		attrs := sanitizeAttrs(tag, sub[2])
		if sub[3] != "" && (tag == "br" || tag == "hr" || tag == "img") {
			return "<" + tag + attrs + " />"
		}
		return "<" + tag + attrs + ">"
	})
	return out
}

var attrRe = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*("([^"]*)"|'([^']*)'|([^\s"'>]+))`)

func sanitizeAttrs(tag, s string) string {
	var sb strings.Builder
	allowed := allowedAttrs[tag]
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		name := strings.ToLower(m[1])
		if !allowed[name] {
			continue
		}
		val := m[3]
		if val == "" {
			val = m[4]
		}
		if val == "" {
			val = m[5]
		}
		if name == "href" || name == "src" {
			lv := strings.ToLower(val)
			if strings.HasPrefix(lv, "javascript:") || strings.HasPrefix(lv, "vbscript:") || strings.HasPrefix(lv, "data:") {
				continue
			}
		}
		sb.WriteString(" " + name + `="` + strings.ReplaceAll(val, `"`, "&quot;") + `"`)
	}
	return sb.String()
}

func htmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "'", "&#039;")
	return s
}

// CustomerByVlanAndProtocol is POST /api/v4/customer/by-vlan-and-protocol
func (h *Handler) CustomerByVlanAndProtocol(w http.ResponseWriter, r *http.Request) {
	vlanID := app.Atoi64(r.FormValue("vlanid"))
	pStr := r.FormValue("protocol")
	if pStr != "" && pStr != "4" && pStr != "6" {
		app.JSONNotFound(w, r)
		return
	}
	proto := 0
	if pStr != "" {
		proto = int(app.Atoi64(pStr))
	}
	custs, err := h.App.Store.Interfaces.CustomersByVlanAndProtocol(r.Context(), vlanID, proto)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := make([]map[string]any, 0, len(custs))
	for _, c := range custs {
		list = append(list, map[string]any{"id": c.ID, "name": c.Name.String})
	}
	app.JSON(w, http.StatusOK, map[string]any{"listCustomers": list}, false)
}

// IrrdbPrefixByCustomer is POST /api/v4/irrdb-prefix/by-customer-and-protocol
func (h *Handler) IrrdbPrefixByCustomer(w http.ResponseWriter, r *http.Request) {
	custID := app.Atoi64(r.FormValue("custid"))
	pStr := r.FormValue("protocol")
	if pStr != "4" && pStr != "6" {
		app.JSONNotFound(w, r)
		return
	}
	cust, err := h.App.Store.Customers.GetByID(r.Context(), custID)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, "Customer not found")
		return
	}
	if cust.MaxPrefixes.Or(0) < 2000 {
		prefixes, err := h.App.Store.Irrdb.PrefixesForCustomer(r.Context(), custID, int(app.Atoi64(pStr)))
		if err != nil {
			app.JSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if prefixes == nil {
			prefixes = []models.IrrdbPrefix{}
		}
		app.JSON(w, http.StatusOK, map[string]any{"prefixes": prefixes}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"prefixes": false}, false)
}

// WhoisASN is GET /api/v4/aut-num/{asn}
func (h *Handler) WhoisASN(w http.ResponseWriter, r *http.Request) {
	asn := app.Atoi64(urlParam(r, "asn"))
	a, err := h.App.Store.Traffic.ASNLookup(r.Context(), asn)
	if err != nil {
		app.Text(w, http.StatusNotFound, "ASN not found in store")
		return
	}
	app.Text(w, http.StatusOK, fmt.Sprintf("Number  : %d\nName    : %s\nClass:  : %s\nCountry : %s\n", a.ASN, a.Name, a.Class, a.CountryCode))
}

// WhoisPrefix is GET /api/v4/prefix-whois/{prefix}/{mask?}
func (h *Handler) WhoisPrefix(w http.ResponseWriter, r *http.Request) {
	lookup := urlParam(r, "prefix")
	if mask := urlParam(r, "mask"); mask != "" {
		lookup = lookup + "/" + mask
	}
	wc := h.App.Config.IXPAPI.Whois
	text := whoisQuery(wc.Prefix.Host, wc.Prefix.Port, lookup, h.whoisCache())
	app.Text(w, http.StatusOK, sanitizeHTML(text))
}

// whoisCache caches whois responses in process (cache_ttl).
var whoisCacheMap = map[string]whoisEntry{}

type whoisEntry struct {
	at   time.Time
	text string
}

func (h *Handler) whoisCache() time.Duration {
	return time.Duration(h.App.Config.IXPAPI.Whois.CacheTTL) * time.Second
}

// whoisQuery performs a raw TCP whois lookup with a simple TTL cache.
func whoisQuery(host string, port int, lookup string, ttl time.Duration) string {
	key := host + ":" + lookup
	if e, ok := whoisCacheMap[key]; ok && time.Since(e.at) < ttl {
		return e.text
	}
	text := rawWhois(host, port, lookup)
	whoisCacheMap[key] = whoisEntry{at: time.Now(), text: text}
	return text
}

// rawWhois implements Utils\Whois::whois(): connect, send lookup + "\n",
// read to EOF.
func rawWhois(host string, port int, lookup string) string {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), 10*time.Second)
	if err != nil {
		return fmt.Sprintf("Error: could not connect to %s:%d\n\nCheck internet connectivity and %s status.", host, port, host)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := conn.Write([]byte(lookup + "\n")); err != nil {
		return fmt.Sprintf("Error: could not connect to %s:%d\n\nCheck internet connectivity and %s status.", host, port, host)
	}
	b, err := io.ReadAll(conn)
	if err != nil && len(b) == 0 {
		return fmt.Sprintf("Error: could not connect to %s:%d\n\nCheck internet connectivity and %s status.", host, port, host)
	}
	return string(b)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// textUnauthorized writes the plain text 401 used by the API middleware.
func textUnauthorized(w http.ResponseWriter, msg string) { app.Text(w, http.StatusUnauthorized, msg) }
