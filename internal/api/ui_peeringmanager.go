package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/mail"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// Peering Manager (upstream PeeringManagerController + CustomerAggregator::
// getPeeringManagerArrayByType): for a member, list the other members per
// peering-manager VLAN / protocol as peered (bilateral or via route servers),
// potential, potential-bilateral or rejected, with notes / e-mail actions.

type pmPair struct {
	My   store.VlanInterfaceFull `json:"my"`
	Your store.VlanInterfaceFull `json:"your"`
	Vlan models.Vlan             `json:"vlan"`
}

type pmPeer struct {
	CustID         int64                               `json:"custid"`
	ASN            int64                               `json:"autsys"`
	Name           string                              `json:"name"`
	Shortname      string                              `json:"shortname"`
	PeeringPolicy  string                              `json:"peeringpolicy"`
	PeeringEmail   string                              `json:"peeringemail"`
	IsPotential    bool                                `json:"ispotential"`
	VLANs          map[string]map[string]int           `json:"vlans"` // vlan number -> "4"/"6" -> 2 bilat, 1 rs, 0 none
	VLANInterfaces map[int64][]store.VlanInterfaceFull `json:"-"`
}

type pmRecord struct {
	ID            int64        `db:"id" json:"id"`
	CustID        int64        `db:"custid" json:"custid"`
	PeerID        int64        `db:"peerid" json:"peerid"`
	EmailLastSent *db.NullTime `db:"email_last_sent" json:"email_last_sent"`
	EmailsSent    int64        `db:"emails_sent" json:"emails_sent"`
	Peered        bool         `db:"peered" json:"peered"`
	Rejected      bool         `db:"rejected" json:"rejected"`
	Notes         string       `db:"notes" json:"notes"`
	EmailDays     int          `json:"email_days"`
}

// pmPeersByVLAN mirrors BgpSessionDataAggregator::getPeers(): ASN => peers seen
// in the last 7 days of route-server BGP session data.
func (h *Handler) pmPeersByVLAN(r *http.Request, vlanID int64, proto int) map[int64][]int64 {
	type row struct {
		SrcAS, DstAS int64
	}
	var rows []row
	_ = h.App.DB.SelectContext(r.Context(), &rows, fmt.Sprintf(`SELECT DISTINCT COALESCE(cs.autsys,0) AS src_as, COALESCE(cd.autsys,0) AS dst_as
		FROM bgpsessiondata bs
		LEFT JOIN ipv%daddress srcip ON srcip.id = bs.srcipaddressid
		LEFT JOIN ipv%daddress dstip ON dstip.id = bs.dstipaddressid
		LEFT JOIN vlaninterface vlis ON vlis.ipv%daddressid = srcip.id
		LEFT JOIN vlaninterface vlid ON vlid.ipv%daddressid = dstip.id
		LEFT JOIN virtualinterface vis ON vis.id = vlis.virtualinterfaceid
		LEFT JOIN virtualinterface vid ON vid.id = vlid.virtualinterfaceid
		LEFT JOIN cust cs ON cs.id = vis.custid
		LEFT JOIN cust cd ON cd.id = vid.custid
		WHERE bs.timestamp >= NOW() - INTERVAL 7 DAY AND bs.protocol = ? AND bs.packetcount >= 1 AND bs.vlan = (SELECT number FROM vlan WHERE id = ?)`, proto, proto, proto, proto), proto, vlanID)
	out := map[int64][]int64{}
	for _, x := range rows {
		if x.SrcAS == 0 || x.DstAS == 0 {
			continue
		}
		out[x.SrcAS] = append(out[x.SrcAS], x.DstAS)
	}
	return out
}

// UIPeeringManager is GET /api/v4/ui/peering-manager.
func (h *Handler) UIPeeringManager(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(r.Context())
	if h.App.Config.IXPFe.Frontend.Disabled["peering-manager"] {
		app.JSON(w, http.StatusOK, map[string]any{"disabled": true, "message": "The peering manager has been disabled."}, false)
		return
	}
	if u == nil || !u.CustID.Valid {
		app.JSONAbort(w, r, http.StatusForbidden, "Unauthorized.")
		return
	}
	me, err := h.App.Store.Customers.GetByID(ctx, u.CustID.Int64)
	if err != nil || me == nil {
		app.JSONNotFound(w, r)
		return
	}
	var vlans []models.Vlan
	_ = h.App.DB.SelectContext(ctx, &vlans, "SELECT * FROM vlan WHERE peering_manager = 1 ORDER BY number")
	if len(vlans) == 0 {
		app.JSON(w, http.StatusOK, map[string]any{"error": "No peers have been found for the peering manager. Please ensure your VLANs have the peering manager enabled and your database is populating with peering information."}, false)
		return
	}
	protos := []int{4, 6}
	bilat := map[int64]map[int]map[int64][]int64{} // vlan number -> proto -> asn -> peers
	vlanNumbers := map[int64]int64{}
	var allVlans []models.Vlan
	_ = h.App.DB.SelectContext(ctx, &allVlans, "SELECT id, number FROM vlan")
	for _, v := range allVlans {
		vlanNumbers[v.ID] = v.Number.Int64
	}
	for _, v := range vlans {
		bilat[v.Number.Int64] = map[int]map[int64][]int64{}
		for _, p := range protos {
			bilat[v.Number.Int64][p] = h.pmPeersByVLAN(r, v.ID, p)
		}
	}
	// current, active, trafficking, connected customers with their VLAN interfaces
	custs, _ := h.App.Store.Customers.ListAll(ctx)
	custVLIs := map[int64]map[int64][]store.VlanInterfaceFull{}
	for _, c := range custs {
		vis, _ := h.App.Store.Customers.InterfacesFor(ctx, c.ID)
		for _, vi := range vis {
			for _, vli := range vi.VlanInterfaces {
				if custVLIs[c.ID] == nil {
					custVLIs[c.ID] = map[int64][]store.VlanInterfaceFull{}
				}
				custVLIs[c.ID][vli.VlanID.Int64] = append(custVLIs[c.ID][vli.VlanID.Int64], vli)
			}
		}
	}
	meASN := me.Autsys.Int64
	byASN := map[int64]*pmPeer{}
	var order []int64
	var meRow *pmPeer
	for _, c := range custs {
		// Customer::currentActive(trafficking: true, externalOnly: true, connected: false)
		if c.HasLeft() || !c.DateJoin.Valid || (c.Status.Int64 != models.CustStatusNormal && c.Status.Int64 != models.CustStatusNotConnected) || c.Type.Int64 == 2 || !c.Autsys.Valid || c.Autsys.Int64 == 0 {
			continue
		}
		p := &pmPeer{CustID: c.ID, ASN: c.Autsys.Int64, Name: c.Name.String, Shortname: c.Shortname.String, PeeringPolicy: c.PeeringPolicy.String, PeeringEmail: c.PeeringEmail.String, VLANs: map[string]map[string]int{}, VLANInterfaces: map[int64][]store.VlanInterfaceFull{}}
		for vid, list := range custVLIs[c.ID] {
			if n, ok := vlanNumbers[vid]; ok {
				p.VLANInterfaces[n] = list
			}
		}
		if p.ASN == meASN {
			meRow = p
			continue
		}
		byASN[p.ASN] = p
		order = append(order, p.ASN)
	}
	if meRow == nil {
		app.JSON(w, http.StatusOK, map[string]any{"error": "No peers have been found for the peering manager. Please see these instructions / ensure your database is populating with peering information."}, false)
		return
	}
	contains := func(list []int64, v int64) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	enabled := func(vli store.VlanInterfaceFull, proto int) bool {
		if proto == 4 {
			return vli.IPv4Enabled.Bool
		}
		return vli.IPv6Enabled.Bool
	}
	for _, asn := range order {
		c := byASN[asn]
		for _, v := range vlans {
			num := fmt.Sprint(v.Number.Int64)
			my, okMe := meRow.VLANInterfaces[v.Number.Int64]
			theirs, okThem := c.VLANInterfaces[v.Number.Int64]
			if !okMe || !okThem {
				continue
			}
			for _, proto := range protos {
				if !enabled(my[0], proto) || !enabled(theirs[0], proto) {
					continue
				}
				c.VLANs[num] = map[string]int{}
				if contains(bilat[v.Number.Int64][4][meASN], c.ASN) {
					c.VLANs[num][fmt.Sprint(proto)] = 2
				} else if my[0].RSClient.Bool && theirs[0].RSClient.Bool {
					c.VLANs[num][fmt.Sprint(proto)] = 1
					c.IsPotential = true
				} else {
					c.VLANs[num][fmt.Sprint(proto)] = 0
					c.IsPotential = true
				}
			}
		}
	}
	potential, potentialBilat, peered, rejected := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, asn := range order {
		c := byASN[asn]
		k := fmt.Sprint(asn)
		for _, vs := range c.VLANs {
			for _, st := range vs {
				switch st {
				case 2:
					peered[k] = true
				case 1:
					peered[k], potentialBilat[k] = true, true
				case 0:
					potential[k], potentialBilat[k] = true, true
				}
			}
		}
	}
	// existing peering manager records
	var recs []pmRecord
	_ = h.App.DB.SelectContext(ctx, &recs, `SELECT pm.id, pm.custid, pm.peerid, pm.email_last_sent, COALESCE(pm.emails_sent,0) AS emails_sent, COALESCE(pm.peered,0) AS peered, COALESCE(pm.rejected,0) AS rejected, COALESCE(pm.notes,'') AS notes
		FROM peering_manager pm WHERE pm.custid = ?`, me.ID)
	peers := map[string]pmRecord{}
	for i := range recs {
		if recs[i].EmailLastSent != nil && recs[i].EmailLastSent.Valid {
			recs[i].EmailDays = int(time.Since(recs[i].EmailLastSent.Time).Hours() / 24)
		} else {
			recs[i].EmailDays = -1
		}
		peers[fmt.Sprint(recs[i].PeerID)] = recs[i]
		p := byASN[asnOf(byASN, recs[i].PeerID)]
		if p == nil {
			continue
		}
		k := fmt.Sprint(p.ASN)
		if recs[i].Peered {
			peered[k], rejected[k], potential[k], potentialBilat[k] = true, false, false, false
		} else if recs[i].Rejected {
			peered[k], rejected[k], potential[k], potentialBilat[k] = false, true, false, false
		}
	}
	custsOut := map[string]any{}
	for _, asn := range order {
		c := byASN[asn]
		custsOut[fmt.Sprint(asn)] = c
	}
	vlansOut := []map[string]any{}
	for _, v := range vlans {
		vlansOut = append(vlansOut, map[string]any{"id": v.ID, "name": v.Name.String, "number": v.Number.Int64})
	}
	meOut := map[string]any{"id": meRow.CustID, "autsys": meRow.ASN, "name": meRow.Name, "shortname": meRow.Shortname, "vlan_interfaces": map[string]any{}}
	for n := range meRow.VLANInterfaces {
		meOut["vlan_interfaces"].(map[string]any)[fmt.Sprint(n)] = true
	}
	app.JSON(w, http.StatusOK, map[string]any{
		"me": meOut, "custs": custsOut, "vlans": vlansOut, "protos": protos, "peers": peers,
		"potential": potential, "potential_bilat": potentialBilat, "peered": peered, "rejected": rejected,
		"testmode": h.App.Config.IXP.PeeringManager.TestMode,
	}, false)
}

func asnOf(byASN map[int64]*pmPeer, custID int64) int64 {
	for _, p := range byASN {
		if p.CustID == custID {
			return p.ASN
		}
	}
	return 0
}

// UIPeeringManagerForm is GET /api/v4/ui/peering-manager/form?peerid=&form=email|notes.
func (h *Handler) UIPeeringManagerForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(ctx)
	me, ok := h.pmCustomer(w, r, u.CustID.Int64)
	if !ok {
		return
	}
	peer, err := h.App.Store.Customers.GetByID(ctx, app.Atoi64(r.URL.Query().Get("peerid")))
	if err != nil || peer == nil {
		app.JSON(w, http.StatusOK, map[string]any{"success": false}, false)
		return
	}
	form := r.URL.Query().Get("form")
	if form == "notes" {
		rec := h.pmLoad(r, me, peer)
		app.JSON(w, http.StatusOK, map[string]any{"success": true, "notes": rec.Notes}, false)
		return
	}
	pp := []pmPair{}
	myVis, _ := h.App.Store.Customers.InterfacesFor(ctx, me.ID)
	peerVis, _ := h.App.Store.Customers.InterfacesFor(ctx, peer.ID)
	for _, mvi := range myVis {
		for _, mvli := range mvi.VlanInterfaces {
			for _, pvi := range peerVis {
				for _, pvli := range pvi.VlanInterfaces {
					if mvli.VlanID.Int64 == pvli.VlanID.Int64 && mvli.Vlan != nil {
						pp = append(pp, pmPair{My: mvli, Your: pvli, Vlan: *mvli.Vlan})
					}
				}
			}
		}
	}
	if pp == nil {
		pp = []pmPair{}
	}
	user := u
	app.JSON(w, http.StatusOK, map[string]any{
		"success": true, "pp": pp,
		"to": peer.PeeringEmail.String, "cc": me.PeeringEmail.String, "bcc": user.Email.String,
		"subject":  fmt.Sprintf("[%s] Peering Request from %s (ASN%d)", h.App.Config.Identity.OrgName, me.Name.String, me.Autsys.Int64),
		"message":  h.pmEmailBody(r, me, peer, pp),
		"testmode": h.App.Config.IXP.PeeringManager.TestMode, "testemail": h.App.Config.IXP.PeeringManager.TestEmail,
	}, false)
}

// pmEmailBody renders peering-manager/peering-message.foil.php.
func (h *Handler) pmEmailBody(r *http.Request, me, peer *models.Customer, pp []pmPair) string {
	cfg := h.App.Config
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("Dear %s Peering Team,", peer.Name.String)
	w("")
	w("We are %s (%s) and we are fellow members of %s (%s, %s).", me.Name.String, me.CorpWWW.String, cfg.Identity.OrgName, cfg.Identity.LocationCity, cfg.Identity.LocationCountry)
	w("")
	w("We would like to arrange peering session(s) with you on the following interface(s):")
	w("")
	for _, p := range pp {
		my, yours := p.My, p.Your
		v4 := my.IPv4Enabled.Bool && yours.IPv4Enabled.Bool
		v6 := my.IPv6Enabled.Bool && yours.IPv6Enabled.Bool
		w("### %s", p.Vlan.Name.String)
		w("```")
		w("Our AS Number:     %d", me.Autsys.Int64)
		if v4 {
			w("Our IPv4 Address:  %s", my.IPv4Address.Address)
			if me.PeeringMacro.String != "" {
				w("Our IPv4 AS Macro: %s", me.PeeringMacro.String)
			}
		}
		if v6 {
			w("Our IPv6 Address:  %s", my.IPv6Address.Address)
			m6, _ := me.AsMacro(6, "AS", false)
			w("Our IPv6 AS Macro: %s", m6)
		}
		if me.InPeeringDB {
			w("")
			w("We're on PeeringDB: https://www.peeringdb.com/asn/%d", me.Autsys.Int64)
		}
		w("```")
		w("")
		w("```")
		if v4 {
			w("Your IPv4 Address: %s", yours.IPv4Address.Address)
		}
		if v6 {
			w("Your IPv6 Address: %s", yours.IPv6Address.Address)
		}
		w("Your AS Number:    %d", peer.Autsys.Int64)
		w("```")
		w("")
	}
	w("### NOC Details for %s", me.Name.String)
	w("")
	w("The following are our NOC details for your reference:")
	w("")
	w("* NOC Hours: %s", me.NocHours.String)
	w("* NOC Phone: %s", me.NocPhone.String)
	if me.Noc24hPhone.String != "" {
		w("* NOC 24h Phone: %s", me.Noc24hPhone.String)
	}
	if me.NocFax.String != "" {
		w("* NOC Fax:       %s", me.NocFax.String)
	}
	w("* NOC Email:     %s", me.NocEmail.String)
	if me.NocWWW.String != "" {
		w("* NOC WWW:       %s", me.NocWWW.String)
	}
	w("")
	w("Kind regards,")
	w("")
	w("The %s Peering Team", me.Name.String)
	w("")
	w("--")
	w("")
	w("**NB:** the *From:* address of this email is a %s blackhole address to avoid SPAM tagging. The *Reply-To:* header is correctly set to [%s](mailto:%s). If your ticketing / email system does not pick this up automatically, please be sure to set it.", cfg.Identity.OrgName, me.PeeringEmail.String, me.PeeringEmail.String)
	w("")
	w("This email was composed with the assistance of the %s Peering Manager which is part of your members area at: %s.", cfg.Identity.OrgName, cfg.App.URL)
	return b.String()
}

func (h *Handler) pmCustomer(w http.ResponseWriter, r *http.Request, id int64) (*models.Customer, bool) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), id)
	if err != nil || c == nil {
		app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "Customer not found"}, false)
		return nil, false
	}
	return c, true
}

// pmLoad finds or creates the peering_manager record for me / peer.
func (h *Handler) pmLoad(r *http.Request, me, peer *models.Customer) *models.PeeringManager {
	var pm models.PeeringManager
	err := h.App.DB.GetContext(r.Context(), &pm, "SELECT * FROM peering_manager WHERE custid = ? AND peerid = ? ORDER BY id LIMIT 1", me.ID, peer.ID)
	if err == nil {
		return &pm
	}
	pm = models.PeeringManager{CustID: db.Int64From(me.ID), PeerID: db.Int64From(peer.ID), Notes: db.NullStringFrom(""), Peered: db.NullBool{}, Rejected: db.NullBool{}, EmailsSent: db.NullInt64{}}
	res, _ := h.App.DB.ExecContext(r.Context(), "INSERT INTO peering_manager (custid, peerid, notes, peered, rejected, created_at, updated_at) VALUES (?,?, '', 0, 0, NOW(), NOW())", me.ID, peer.ID)
	pm.ID, _ = res.LastInsertId()
	return &pm
}

// UIPeeringManagerSend is POST /api/v4/ui/peering-manager/send.
func (h *Handler) UIPeeringManagerSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(ctx)
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	me, ok := h.pmCustomer(w, r, u.CustID.Int64)
	if !ok {
		return
	}
	peer, err := h.App.Store.Customers.GetByID(ctx, app.Atoi64(formValue(in, "peerid")))
	if err != nil || peer == nil {
		app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "Peer not found"}, false)
		return
	}
	marksent, sendtome := formBool(in, "marksent"), formBool(in, "sendtome")
	cfg := h.App.Config.IXP.PeeringManager
	if !marksent {
		// validation (PeeringManagerRequest)
		to, cc, bcc := splitEmails(formValue(in, "to")), splitEmails(formValue(in, "cc")), splitEmails(formValue(in, "bcc"))
		for _, f := range []string{"to", "cc", "bcc"} {
			raw := formValue(in, f)
			if raw == "" {
				continue
			}
			var parts []string
			for _, e := range strings.Split(raw, ",") {
				if strings.TrimSpace(e) != "" {
					parts = append(parts, strings.TrimSpace(e))
				}
			}
			if f == "to" && len(parts) == 0 {
				app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "The to field is required."}, false)
				return
			}
			if len(splitEmails(raw)) != len(parts) {
				app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "One or more of the email addresses are invalid"}, false)
				return
			}
		}
		subject := strings.TrimSpace(formValue(in, "subject"))
		body := formValue(in, "message")
		if subject == "" || strings.TrimSpace(body) == "" {
			app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "The subject and message fields are required."}, false)
			return
		}
		msg := mail.Message{Subject: subject, Body: body}
		if cfg.TestMode {
			if cfg.TestEmail == "" || !reEmailList.MatchString(cfg.TestEmail) {
				app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "Peering Manager test mode enabled but testemail not defined (or not valid) in config file."}, false)
				return
			}
			msg.To = []string{cfg.TestEmail}
		} else if sendtome {
			msg.To = []string{u.Email.String}
		} else {
			msg.To, msg.CC = to, cc
			msg.BCC = bcc
			msg.To = []string{peer.PeeringEmail.String}
			msg.CC = []string{me.PeeringEmail.String}
			if len(msg.To) == 0 || msg.To[0] == "" {
				app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "No valid recipients"}, false)
				return
			}
		}
		if len(msg.To) == 0 {
			app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "No valid recipients"}, false)
			return
		}
		if err := h.App.Mailer().Send(msg); err != nil {
			app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "Could not send the email: " + err.Error()}, false)
			return
		}
		h.App.Log.Info(fmt.Sprintf("%s sent peering request email from customer [%d|%s] to peer [%d|%s]", u.Username.String, me.ID, me.Name.String, peer.ID, peer.Name.String))
	}
	var message string
	switch {
	case sendtome:
		message = fmt.Sprintf("Peering request sample sent to your own email address (%s).", u.Email.String)
	default:
		pm := h.pmLoad(r, me, peer)
		if !cfg.TestMode || cfg.TestDate != "" {
			pm.EmailLastSent = db.NullTime{Time: db.Now(), Valid: true}
			pm.EmailsSent = db.NullInt64{Int64: pm.EmailsSent.Int64 + 1, Valid: true}
		}
		if !cfg.TestMode || cfg.TestNote != "" {
			pm.Notes = db.NullStringFrom(fmt.Sprintf("### %s - %s\n\nPeering request %ssent\n\n%s", db.Now().Format("2006-01-02"), u.Username.String, map[bool]string{true: "marked ", false: ""}[marksent], pm.Notes.String))
		}
		_, _ = h.App.DB.ExecContext(ctx, "UPDATE peering_manager SET email_last_sent = ?, emails_sent = ?, notes = ?, updated_at = NOW() WHERE id = ?", pm.EmailLastSent, pm.EmailsSent, pm.Notes, pm.ID)
		if marksent {
			message = "Peering request marked as sent in your Peering Manager."
		} else {
			message = fmt.Sprintf("Peering request sent to %s Peering Team.", peer.Name.String)
		}
	}
	app.JSON(w, http.StatusOK, map[string]any{"error": false, "message": message}, false)
}

// UIPeeringManagerNotes is POST /api/v4/ui/peering-manager/notes.
func (h *Handler) UIPeeringManagerNotes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(ctx)
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	me, ok := h.pmCustomer(w, r, u.CustID.Int64)
	if !ok {
		return
	}
	peer, err := h.App.Store.Customers.GetByID(ctx, app.Atoi64(formValue(in, "peerid")))
	if err != nil || peer == nil {
		app.JSON(w, http.StatusOK, map[string]any{"error": true, "message": "Peer not found"}, false)
		return
	}
	pm := h.pmLoad(r, me, peer)
	if notes := strings.TrimSpace(formValue(in, "notes")); notes != "" {
		pm.Notes = db.NullStringFrom(notes)
		_, _ = h.App.DB.ExecContext(ctx, "UPDATE peering_manager SET notes = ?, updated_at = NOW() WHERE id = ?", pm.Notes, pm.ID)
	}
	app.JSON(w, http.StatusOK, map[string]any{"error": false, "message": "Peering notes updated for " + peer.Name.String}, false)
}

// UIPeeringManagerMark is POST /api/v4/ui/peering-manager/{id}/mark-peering/{status}.
func (h *Handler) UIPeeringManagerMark(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := app.UserFrom(ctx)
	me, ok := h.pmCustomer(w, r, u.CustID.Int64)
	if !ok {
		return
	}
	peer, err := h.App.Store.Customers.GetByID(ctx, paramInt(r, "id"))
	if err != nil || peer == nil {
		app.JSONNotFound(w, r)
		return
	}
	status := urlParam(r, "status")
	pm := h.pmLoad(r, me, peer)
	if status == "peered" {
		pm.Peered = db.NullBool{Bool: !pm.Peered.Bool, Valid: true}
		if pm.Peered.Bool && pm.Rejected.Bool {
			pm.Rejected = db.NullBool{Valid: true}
		}
	} else {
		pm.Rejected = db.NullBool{Bool: !pm.Rejected.Bool, Valid: true}
		if pm.Peered.Bool && pm.Rejected.Bool {
			pm.Peered = db.NullBool{Valid: true}
		}
	}
	_, _ = h.App.DB.ExecContext(ctx, "UPDATE peering_manager SET peered = ?, rejected = ?, updated_at = NOW() WHERE id = ?", pm.Peered, pm.Rejected, pm.ID)
	var message string
	if status == "peered" {
		message = fmt.Sprintf("Peered flag %s for %s.", map[bool]string{true: "set", false: "cleared"}[pm.Peered.Bool], peer.Name.String)
	} else {
		message = fmt.Sprintf("Ignored / rejected flag %s for %s.", map[bool]string{true: "set", false: "cleared"}[pm.Rejected.Bool], peer.Name.String)
	}
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": message, "peered": pm.Peered.Bool, "rejected": pm.Rejected.Bool}, false)
}
