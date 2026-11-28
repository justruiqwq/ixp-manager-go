package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/mail"
	"ixpm/internal/models"
	"ixpm/internal/support"
)

// Patch panel port emails (upstream PatchPanel\Port\EmailController): LoA,
// cease, connect and info mails rendered from the upstream templates, with
// the LoA PDF / public port files attached.

const (
	pppEmailCease   = 2
	pppEmailConnect = 1
	pppEmailInfo    = 3
	pppEmailLoa     = 4
)

var pppEmailNames = map[int64]string{pppEmailConnect: "Connect", pppEmailCease: "Cease", pppEmailInfo: "Info", pppEmailLoa: "LoA"}

func pppEmailType(typ int64) bool {
	_, ok := pppEmailNames[typ]
	return ok
}

// UIPatchPanelPortEmail is GET /api/v4/ui/patch-panel-ports/{id}/email/{type}:
// the prefilled subject / recipients and the rendered template body.
func (h *Handler) UIPatchPanelPortEmail(w http.ResponseWriter, r *http.Request) {
	v, ok := h.loadPPPForEmail(w, r)
	if !ok {
		return
	}
	typ := paramInt(r, "type")
	if !pppEmailType(typ) {
		app.JSONNotFound(w, r)
		return
	}
	to, bcc, subject := h.pppRecipients(v, int(typ))
	app.JSON(w, http.StatusOK, map[string]any{"type": typ, "subject": subject, "to": strings.Join(to, ","), "bcc": strings.Join(bcc, ","), "body": h.pppEmailBody(v, int(typ))}, false)
}

// UIPatchPanelPortEmailSend is POST /api/v4/ui/patch-panel-ports/{id}/email/{type}/send.
func (h *Handler) UIPatchPanelPortEmailSend(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	v, ok := h.loadPPPForEmail(w, r)
	if !ok {
		return
	}
	typ := paramInt(r, "type")
	if !pppEmailType(typ) {
		app.JSONNotFound(w, r)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	to, cc, bcc := splitEmails(formValue(in, "email_to")), splitEmails(formValue(in, "email_cc")), splitEmails(formValue(in, "email_bcc"))
	body := formValue(in, "email_text")
	subject := strings.TrimSpace(formValue(in, "email_subject"))
	if len(to) == 0 {
		app.JSONError(w, http.StatusUnprocessableEntity, "No valid recipients")
		return
	}
	if strings.TrimSpace(body) == "" {
		app.JSONError(w, http.StatusUnprocessableEntity, "Missing markdown email body")
		return
	}
	if subject == "" {
		_, _, subject = h.pppRecipients(v, int(typ))
	}
	msg := mail.Message{To: to, CC: cc, BCC: bcc, Subject: subject, Body: body}
	if typ == pppEmailLoa || formBool(in, "loa") {
		msg.Attachments = append(msg.Attachments, mail.Attachment{Name: fmt.Sprintf("LoA-%s.pdf", v.Name), Data: h.pppLoaPDF(v), MIME: "application/pdf"})
	}
	if typ == pppEmailCease || typ == pppEmailInfo {
		for _, f := range v.Files {
			if f.IsPrivate {
				continue
			}
			data, err := os.ReadFile(filepath.Join(h.storageDir("ppp"), f.Path()))
			if err != nil {
				continue
			}
			msg.Attachments = append(msg.Attachments, mail.Attachment{Name: f.Name, Data: data, MIME: f.Type})
		}
	}
	if err := h.App.Mailer().Send(msg); err != nil {
		app.JSONError(w, http.StatusBadGateway, "Could not send the email: "+err.Error())
		return
	}
	h.App.Log.Info(fmt.Sprintf("%s sent a/an %s email for patch panel port %s", u.Username.String, pppEmailNames[typ], v.Name))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Email sent."}, false)
}

func (h *Handler) loadPPPForEmail(w http.ResponseWriter, r *http.Request) (*patchPanelPortView, bool) {
	u := app.UserFrom(r.Context())
	v, err := h.loadPatchPanelPort(r, paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return nil, false
	}
	if !u.IsSuperUser() && (v.Customer == nil || v.CustomerID.Or(0) != u.CustID.Or(0)) {
		app.JSONNotFound(w, r)
		return nil, false
	}
	return v, true
}

// pppRecipients returns the default To / BCC and the subject for an email type.
func (h *Handler) pppRecipients(v *patchPanelPortView, typ int) ([]string, []string, string) {
	cfg := h.App.Config
	to, bcc := []string{}, []string{}
	if v.Customer != nil && v.Customer.NocEmail.Valid && v.Customer.NocEmail.String != "" {
		to = append(to, v.Customer.NocEmail.String)
	}
	bcc = append(bcc, cfg.Identity.SupportEmail)
	org := cfg.Identity.OrgName
	ref := ""
	if v.PatchPanel != nil {
		ref = v.PatchPanel.ColoReference
	}
	switch typ {
	case pppEmailLoa:
		return to, bcc, fmt.Sprintf("Cross connect LoA details for %s [%s / %s]", org, ref, v.Name)
	case pppEmailCease:
		return to, bcc, fmt.Sprintf("Cease cross connect to %s [%s / %s]", org, ref, v.Name)
	case pppEmailConnect:
		return to, bcc, fmt.Sprintf("Cross connect to %s [%s / %s]", org, ref, v.Name)
	default:
		return to, bcc, fmt.Sprintf("Cross connect details for  %s [%s / %s]", org, ref, v.Name)
	}
}

func (h *Handler) pppEmailBody(v *patchPanelPortView, typ int) string {
	org := h.App.Config.Identity.OrgName
	facility, rack, panel, cable, connector := "", "", "", "", ""
	if v.Location != nil {
		facility = v.Location.Name.String
	}
	if v.Cabinet != nil {
		rack = v.Cabinet.Colocation.String
	}
	if v.PatchPanel != nil {
		panel = v.PatchPanel.Name
		cable, connector = v.PatchPanel.CableTypeText(), v.PatchPanel.ConnectorTypeText()
	}
	port := v.Name
	if len(v.DuplexSlaves) > 0 {
		port += " *(duplex port)*"
	}
	coloref := v.ColoCircuitRef.String
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("Hi,")
	w("")
	switch typ {
	case pppEmailLoa:
		w("You or someone in your organisation requested a LoA on the")
		w("following cross connect to %s.", org)
		w("")
		w("```")
		w("Facility:       %s", facility)
		w("Rack:           %s", rack)
		w("Patch panel:    %s", panel)
		w("Port:           %s", port)
		w("Colo Reference: %s", coloref)
		w("Type:           %s", cable)
		w("Connector:      %s", connector)
		w("State:          %s", v.StateText)
		w("```")
		w("")
		w("Please find the LoA attached as a PDF.")
	case pppEmailCease:
		w("** ACTION REQUIRED - PLEASE SEE BELOW **")
		w("")
		w("You have a cross connect to %s which our records indicate is no longer required.", org)
		w("")
		w("Please contact the co-location facility and request that they cease the following cross connect:")
		w("")
		w("```")
		w("Facility:        %s", facility)
		w("Rack:            %s", rack)
		w("Colo Reference:  %s", coloref)
		w("Patch panel:     %s", panel)
		w("Type:            %s", cable)
		w("Port:            %s", port)
		if v.ConnectedAt.Valid {
			w("Connected on:    %s", v.ConnectedAt.Time.Format("2006-01-02"))
		}
		w("```")
		w("")
		if n := len(publicFiles(v.Files)); n > 0 {
			w("We have attached documentation which we have on file regarding this connection which may help process this request.")
			w("")
		}
	case pppEmailConnect:
		w("** ACTION REQUIRED - PLEASE SEE BELOW **")
		w("")
		w("We have allocated the following cross connect demarcation point")
		w("for your connection to %s.", org)
		w("")
		w("Please order a %s cross connect where our demarcation point is:", cable)
		w("")
		w("```")
		w("Facility:       %s", facility)
		w("Rack:           %s", rack)
		w("Colo Reference: %s", coloref)
		w("Type:           %s", cable)
		w("Patch panel:    %s", panel)
		w("Port:           %s", port)
		w("```")
		w("")
		if v.SwitchPort != nil {
			sw := ""
			if v.Switcher != nil {
				sw = v.Switcher.Name.String + "::"
			}
			w("This request is in relation the following connection:")
			w("")
			w("```")
			w("Switch Port:   %s%s", sw, v.SwitchPort.Name.String)
			w("```")
			w("")
		}
	default:
		w("You or someone in your organisation requested a details on the")
		w("following cross connect to %s.", org)
		w("")
		if strings.TrimSpace(v.Description.String) != "" {
			w("**Description**: %s", v.Description.String)
			w("")
		}
		w("```")
		w("Facility:        %s", facility)
		w("Rack:            %s", rack)
		w("Patch panel:     %s", panel)
		w("Colo Reference:  %s", coloref)
		w("Type:            %s", cable)
		w("Port:            %s", port)
		w("State:           %s", v.StateText)
		if v.CeaseRequestedAt.Valid {
			w("Cease requested: %s", v.CeaseRequestedAt.Time.Format("2006-01-02"))
		}
		if v.ConnectedAt.Valid {
			w("Connected on:    %s", v.ConnectedAt.Time.Format("2006-01-02"))
		}
		w("```")
		w("")
		if n := len(publicFiles(v.Files)); n > 0 {
			w("We have attached all the documentation which we have on file regarding this connection.")
			w("")
		}
	}
	if (typ == pppEmailCease || typ == pppEmailInfo) && strings.TrimSpace(v.Notes.String) != "" {
		w("We have also recorded the following notes:")
		w("")
		for _, l := range strings.Split(v.Notes.String, "\n") {
			w("> %s", l)
		}
		w("")
	}
	w("If you have any queries about this, please reply to this email.")
	if typ == pppEmailCease {
		w("")
		w("** Please email us and confirm when this has been completed. **")
	}
	w("")
	h.pppSignature(&b, v)
	return b.String()
}

func publicFiles(files []models.PatchPanelPortFile) []models.PatchPanelPortFile {
	var out []models.PatchPanelPortFile
	for _, f := range files {
		if !f.IsPrivate {
			out = append(out, f)
		}
	}
	return out
}

// pppSignature renders patch-panel-port/emails/signature.blade.php.
func (h *Handler) pppSignature(b *strings.Builder, v *patchPanelPortView) {
	org := h.App.Config.Identity.OrgName
	loc, notes := "", ""
	if v.PatchPanel != nil {
		loc = v.PatchPanel.LocationDescription()
		notes = strings.TrimSpace(v.PatchPanel.LocationNotes)
	}
	if loc != "" || notes != "" {
		fmt.Fprintf(b, "#### Notes for the Colocation Provider\n\n")
		fmt.Fprintf(b, "%s's records include the following notes to help identify the above patch panel:\n\n", org)
		if loc != "" {
			fmt.Fprintf(b, "%s\n\n", loc)
		}
		if notes != "" {
			fmt.Fprintf(b, "%s\n\n", notes)
		}
	}
	fmt.Fprintf(b, "Kind regards,\n\n%s\n\n%s / %s\n", h.App.Config.Identity.Name, h.App.Config.Identity.SupportEmail, h.App.Config.Identity.SupportPhone)
}

// UIPatchPanelLoaPDF is GET /api/v4/ui/patch-panel-ports/{id}/loa.pdf (LoaController@download).
func (h *Handler) UIPatchPanelLoaPDF(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	v, err := h.loadPatchPanelPort(r, paramInt(r, "id"))
	if err != nil {
		app.JSONNotFound(w, r)
		return
	}
	if !u.IsSuperUser() && (v.Customer == nil || v.CustomerID.Or(0) != u.CustID.Or(0)) {
		app.JSONNotFound(w, r)
		return
	}
	pdf := h.pppLoaPDF(v)
	w.Header().Set("Content-Type", "application/pdf")
	ref := v.ColoCircuitRef.String
	if ref == "" {
		ref = v.Name
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=LoA-%s.pdf", ref))
	_, _ = w.Write(pdf)
}

// pppLoaPDF renders the Letter of Authority (patch-panel-port/loa.foil.php) as a PDF.
func (h *Handler) pppLoaPDF(v *patchPanelPortView) []byte {
	cfg := h.App.Config
	p := support.NewPDF()
	p.Text("[Logo]")
	p.Text(cfg.Identity.Name)
	p.Text("")
	p.Text(db.Now().Format("January 02, 2006"))
	p.Blank()
	ref := v.ColoCircuitRef.String
	if ref == "" {
		ref = v.Name
	}
	p.Heading("Letter of Authority (LoA) - Our Reference: " + ref)
	p.Rule()
	p.Text("Prior to connecting to our demarcation as described below, the co-location provider must ensure that")
	p.Text("this link does not terminate on any active ports. If it does, please contact our NOC immediately.")
	p.Text("The co-location provider must also advise us by email when this new connection has been completed")
	p.Text("and at that time provide the co-location reference for the cross connect as well as any test results")
	p.Text("of the new circuit.")
	p.Blank()
	p.Text("To whom it may concern,")
	p.Blank()
	cust := ""
	if v.Customer != nil {
		cust = v.Customer.Name.String
	}
	p.Text("With this letter, " + cfg.Identity.LegalName + " hereby authorises " + cust)
	p.Text("and / or its agents to order a connection to the following demarcation point:")
	p.Blank()
	facility, rack, panel, cable, connector := "", "", "", "", ""
	if v.Location != nil {
		facility = v.Location.Name.String
	}
	if v.Cabinet != nil {
		rack = v.Cabinet.Colocation.String
	}
	if v.PatchPanel != nil {
		panel = v.PatchPanel.ColoReference
		cable, connector = v.PatchPanel.CableTypeText(), v.PatchPanel.ConnectorTypeText()
	}
	port := v.Name
	if len(v.DuplexSlaves) > 0 {
		port += " *(duplex port)*"
	}
	p.KV("Facility:", facility)
	p.KV("Rack:", rack)
	p.KV("Patch Panel:", panel)
	p.KV("Type:", cable)
	p.KV("Connector:", connector)
	p.KV("Port:", port)
	p.KV("Circuit Reference:", v.ColoCircuitRef.String)
	p.Blank()
	p.Text("If you have any queries about this, please contact our NOC at " + cfg.Identity.SupportEmail + " / " + cfg.Identity.SupportPhone + ".")
	p.Blank()
	p.Text("Kind regards,")
	p.Blank()
	p.Text(cfg.Identity.Name)
	return p.Bytes()
}
