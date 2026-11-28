package api

import (
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif" // decoders for the logo upload
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ixpm/internal/app"
	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/mail"
	"ixpm/internal/models"
	"ixpm/internal/store"
)

// Customer actions that live beside the overview in upstream: logo upload
// (LogoController), welcome email (CustomerController@welcomeEmail), delete
// recap / delete, plus the IX-F compare utility (Utils\IxfCompareController).

// image decoders registered for logo uploads.
var _ = gif.Decode
var _ = jpeg.Decode

// UICustomerLogo is GET /api/v4/ui/customers/{id}/logo.
func (h *Handler) UICustomerLogo(w http.ResponseWriter, r *http.Request) {
	id := paramInt(r, "id")
	if l, err := h.App.Store.Customers.LogoFor(r.Context(), id); err == nil && l != nil {
		app.JSON(w, http.StatusOK, map[string]any{"logo": map[string]any{"id": l.ID, "original_name": l.OriginalName, "stored_name": l.StoredName, "width": l.Width, "height": l.Height, "uploaded_by": l.UploadedBy, "uploaded_at": l.CreatedAt, "url": "/logos/" + logoShardPath(l.StoredName)}}, false)
		return
	}
	app.JSON(w, http.StatusOK, map[string]any{"logo": nil}, false)
}

func logoShardPath(stored string) string {
	if len(stored) < 2 {
		return stored
	}
	return stored[0:1] + "/" + stored[1:2] + "/" + stored
}

func (h *Handler) logoDir() string { return filepath.Join(h.App.BaseDir, "public", "logos") }

// UICustomerLogoUpload is POST /api/v4/ui/customers/{id}/logo (multipart "logo").
func (h *Handler) UICustomerLogoUpload(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	custID := paramInt(r, "id")
	if !u.IsSuperUser() {
		custID = u.CustID.Int64
	}
	c, err := h.App.Store.Customers.GetByID(r.Context(), custID)
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	if h.App.Config.IXPFe.Frontend.Disabled["logo"] {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		app.JSONError(w, http.StatusBadRequest, "Logo upload is too large or malformed.")
		return
	}
	f, hdr, err := r.FormFile("logo")
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "A logo file is required.")
		return
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, 15<<20))
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		app.JSONError(w, http.StatusUnprocessableEntity, "The logo must be a valid image (PNG, JPEG or GIF).")
		return
	}
	// Resize to 80px height keeping the aspect ratio, encode as PNG.
	b := img.Bounds()
	height := 80
	width := int(float64(b.Dx()) * 80.0 / float64(b.Dy()))
	if width < 1 {
		width = 1
	}
	resized := resizeImage(img, width, height)
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, resized); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sum := fmt.Sprintf("%x", sha1.Sum(pngBuf.Bytes()))
	stored := sum + ".png"
	if err := os.MkdirAll(filepath.Join(h.logoDir(), stored[0:1], stored[1:2]), 0o755); err != nil {
		app.JSONError(w, http.StatusInternalServerError, "Could not create the logo directory: "+err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(h.logoDir(), logoShardPath(stored)), pngBuf.Bytes(), 0o644); err != nil {
		app.JSONError(w, http.StatusInternalServerError, "Could not save the logo: "+err.Error())
		return
	}
	if old, _ := h.App.Store.Customers.LogoFor(r.Context(), c.ID); old != nil {
		_ = os.Remove(filepath.Join(h.logoDir(), logoShardPath(old.StoredName)))
		_ = h.App.Store.Customers.DeleteLogo(r.Context(), old.ID)
		h.auditDelete(r, "Logo", old.ID, map[string]any{"id": old.ID, "customer_id": c.ID, "stored_name": old.StoredName, "original_name": old.OriginalName})
	}
	l := &models.Logo{CustomerID: db.Int64From(c.ID), Type: "image/png", OriginalName: hdr.Filename, StoredName: stored, UploadedBy: u.Username.String, Width: int64(width), Height: int64(height)}
	if err := h.App.Store.Customers.CreateLogo(r.Context(), l); err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditCreate(r, "logos", "Logo", l.ID)
	h.App.Log.Info(fmt.Sprintf("Logo: file [%d|%s] uploaded by %s for the customer [%d|%s]", l.ID, l.StoredName, u.Username.String, c.ID, c.Name.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Logo uploaded.", "logo": map[string]any{"id": l.ID, "original_name": l.OriginalName, "stored_name": l.StoredName, "width": l.Width, "height": l.Height, "url": "/logos/" + logoShardPath(stored)}}, false)
}

// UICustomerLogoDelete is POST /api/v4/ui/customers/{id}/logo/delete.
func (h *Handler) UICustomerLogoDelete(w http.ResponseWriter, r *http.Request) {
	u := app.UserFrom(r.Context())
	custID := paramInt(r, "id")
	if !u.IsSuperUser() {
		custID = u.CustID.Int64
	}
	l, err := h.App.Store.Customers.LogoFor(r.Context(), custID)
	if err != nil || l == nil {
		app.JSONError(w, http.StatusNotFound, "Sorry, we could not find any logo for you.")
		return
	}
	_ = os.Remove(filepath.Join(h.logoDir(), logoShardPath(l.StoredName)))
	_ = h.App.Store.Customers.DeleteLogo(r.Context(), l.ID)
	h.auditDelete(r, "Logo", l.ID, map[string]any{"id": l.ID, "customer_id": l.CustomerID, "stored_name": l.StoredName, "original_name": l.OriginalName})
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Logo deleted."}, false)
}

// resizeImage scales an image to the given size with bilinear interpolation.
func resizeImage(src image.Image, width, height int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	sb := src.Bounds()
	sx := float64(sb.Dx()) / float64(width)
	sy := float64(sb.Dy()) / float64(height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			fx := (float64(x) + 0.5) * sx
			fy := (float64(y) + 0.5) * sy
			x0, y0 := sb.Min.X+int(fx), sb.Min.Y+int(fy)
			x1, y1 := x0+1, y0+1
			if x1 >= sb.Max.X {
				x1 = sb.Max.X - 1
			}
			if y1 >= sb.Max.Y {
				y1 = sb.Max.Y - 1
			}
			if x0 >= sb.Max.X {
				x0 = sb.Max.X - 1
			}
			if y0 >= sb.Max.Y {
				y0 = sb.Max.Y - 1
			}
			dx, dy := fx-float64(int(fx)), fy-float64(int(fy))
			var rr, gg, bb, aa float64
			for _, pt := range []struct {
				px, py int
				w      float64
			}{{x0, y0, (1 - dx) * (1 - dy)}, {x1, y0, dx * (1 - dy)}, {x0, y1, (1 - dx) * dy}, {x1, y1, dx * dy}} {
				pr, pg, pb, pa := src.At(pt.px, pt.py).RGBA()
				rr += float64(pr>>8) * pt.w
				gg += float64(pg>>8) * pt.w
				bb += float64(pb>>8) * pt.w
				aa += float64(pa>>8) * pt.w
			}
			dst.SetRGBA(x, y, colorRGBA(uint8(rr+0.5), uint8(gg+0.5), uint8(bb+0.5), uint8(aa+0.5)))
		}
	}
	return dst
}

// ---------------------------------------------------------------------------
// Welcome email
// ---------------------------------------------------------------------------

var reEmailList = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

func colorRGBA(r, g, b, a uint8) color.RGBA { return color.RGBA{R: r, G: g, B: b, A: a} }

func splitEmails(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		e = strings.TrimSpace(e)
		if reEmailList.MatchString(e) {
			out = append(out, e)
		}
	}
	return out
}

// UICustomerWelcomeEmail is GET /api/v4/ui/customers/{id}/welcome-email: the
// prefilled recipients / subject and the rendered welcome email body.
func (h *Handler) UICustomerWelcomeEmail(w http.ResponseWriter, r *http.Request) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	body, data, err := h.welcomeEmailData(r, c)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var to []string
	for _, em := range data.Emails {
		to = append(to, em)
	}
	if to == nil {
		to = []string{}
	}
	app.JSON(w, http.StatusOK, map[string]any{"customer": map[string]any{"id": c.ID, "name": c.Name.String, "formatted_name": c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)}, "to": c.NocEmail.String, "cc": strings.Join(to, ","), "bcc": h.App.Config.Identity.Email, "subject": h.App.Config.Identity.Name + " :: Welcome Mail", "body": body}, false)
}

type welcomeEmailView struct {
	Emails         []string
	OrgName        string
	Name           string
	Email          string
	SupportEmail   string
	C              *models.Customer
	VIs            []store.VirtualInterfaceFull
	Netinfo        map[int64]map[int]int
	Admins         []map[string]any
	ForgotPassword string
	DetailsURL     string
	PeeringDBAuth  bool
}

func (h *Handler) welcomeEmailData(r *http.Request, c *models.Customer) (string, *welcomeEmailView, error) {
	ctx := r.Context()
	vis, err := h.App.Store.Customers.InterfacesFor(ctx, c.ID)
	if err != nil {
		return "", nil, err
	}
	netinfo := map[int64]map[int]int{}
	var nis []models.NetworkInfo
	_ = h.App.DB.SelectContext(ctx, &nis, "SELECT * FROM networkinfo")
	for _, ni := range nis {
		if netinfo[ni.VlanID.Int64] == nil {
			netinfo[ni.VlanID.Int64] = map[int]int{}
		}
		netinfo[ni.VlanID.Int64][int(ni.Protocol.Int64)] = int(ni.Masklen.Int64)
	}
	var admins []map[string]any
	_ = h.App.DB.SelectContext(ctx, &admins, `SELECT u.id, u.username, u.email FROM customer_to_users c2u JOIN user u ON u.id = c2u.user_id WHERE c2u.customer_id = ? AND c2u.privs = 2 ORDER BY u.username`, c.ID)
	v := &welcomeEmailView{
		OrgName: h.App.Config.Identity.OrgName, Name: h.App.Config.Identity.Name, Email: h.App.Config.Identity.Email, SupportEmail: h.App.Config.Identity.SupportEmail,
		C: c, VIs: vis, Netinfo: netinfo, Admins: admins, ForgotPassword: strings.TrimRight(h.App.Config.App.URL, "/") + "/password/forgot",
		DetailsURL: strings.TrimRight(h.App.Config.App.URL, "/") + "/api/v4/customer-details", PeeringDBAuth: h.App.Config.Auth.PeeringDBEnabled,
	}
	var emails []string
	for _, a := range admins {
		if em, _ := a["email"].(string); reEmailList.MatchString(em) {
			emails = append(emails, em)
		}
	}
	// all users of the customer (not just admins) are offered as CC, as upstream does
	var all []map[string]any
	_ = h.App.DB.SelectContext(ctx, &all, `SELECT u.email FROM customer_to_users c2u JOIN user u ON u.id = c2u.user_id WHERE c2u.customer_id = ?`, c.ID)
	for _, a := range all {
		if em, _ := a["email"].(string); reEmailList.MatchString(em) && !containsString(emails, em) {
			emails = append(emails, em)
		}
	}
	v.Emails = emails
	return renderWelcomeEmail(v), v, nil
}

// renderWelcomeEmail ports resources/views/customer/emails/welcome-email.blade.php.
func renderWelcomeEmail(v *welcomeEmailView) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	c := v.C
	w("# %s Operations Welcome E-mail", v.OrgName)
	w("")
	w("**NB: this is a sample IXP Manager welcome email. You should copy this file and skin it as")
	w("per the instructions at: https://docs.ixpmanager.org/latest/features/skinning/ **")
	w("")
	w("Dear New %s Member,", v.OrgName)
	w("")
	w("Firstly, welcome to %s! This is your %s Operations welcome e-mail.", v.OrgName, v.OrgName)
	w("")
	w("If you are unfamiliar with how IXPs work, take some time to read this email -- it contains important information concerning your %s membership.", v.OrgName)
	w("")
	w("## Connection Details")
	w("")
	w("You have opted to connect to %s using %d port(s). We have assigned the following IP address(es) and switch port(s) for your connection(s):", v.OrgName, len(v.VIs))
	for i, vi := range v.VIs {
		w("")
		w("### Connection %d", i+1)
		w("")
		w("```")
		if len(v.VIs) > 0 && vi.PhysicalInterfaces[0].Location != nil && vi.PhysicalInterfaces[0].Cabinet != nil {
			w("Location:        %s", vi.PhysicalInterfaces[0].Location.Name.String)
			w("Colo Cabinet ID: %s", vi.PhysicalInterfaces[0].Cabinet.Name.String)
		}
		lag := "No"
		if vi.LagFraming || len(vi.PhysicalInterfaces) > 1 {
			lag = "Yes"
			if len(vi.PhysicalInterfaces) == 1 {
				lag = "Yes, (single member) comprising of:"
			} else {
				lag = "Yes, comprising of:"
			}
		}
		w("LAG Port:       %s", lag)
		for _, pi := range vi.PhysicalInterfaces {
			sw := ""
			if pi.Switcher != nil {
				sw = pi.Switcher.Name.String + ".inex.ie"
			}
			port := ""
			if pi.SwitchPort != nil {
				port = pi.SwitchPort.Name.String
			}
			w("Switch Port:     %s, %s", sw, port)
			w("Speed:           %s (%s duplex)", pi.SpeedText(), pi.Duplex.String)
		}
		w("802.1q Tagged:  %s", yesNo(vi.Trunk.Bool))
		w("```")
		for _, vli := range vi.VlanInterfaces {
			vlanid := vli.VlanID.Int64
			w("")
			w("**%s**", vli.Vlan.Name.String)
			w("")
			w("```")
			if vi.Trunk.Bool {
				w("802.1q Tag:    %d", vli.Vlan.Number.Int64)
			}
			if vli.IPv6Enabled.Bool {
				w("IPv6 Address:  %s/%d", vli.IPv6Address.Address, mask(v.Netinfo, vlanid, 6))
				w("IPv6 Hostname: %s", vli.IPv6Hostname.String)
			} else {
				w("IPv6:          Please contact us to enable IPv6")
			}
			if vli.IPv4Enabled.Bool {
				w("IPv4 Address:  %s/%d", vli.IPv4Address.Address, mask(v.Netinfo, vlanid, 4))
				w("IPv4 Hostname: %s", vli.IPv4Hostname.String)
			} else {
				w("IPv4:          Please contact us to enable IPv4")
			}
			w("```")
		}
	}
	w("")
	w("## Member Portal :: IXP Manager")
	w("")
	w("%s provides a portal for members which provides traffic graphs for your ports, peer", v.OrgName)
	w("to peer graphs (how much traffic you are sending and receiving from each member), the contact and peering details")
	w("of all other members, a Peering Manager tool, documentation, support information, mailing list subscription")
	w("management and much more.")
	w("")
	if len(v.Admins) > 0 {
		w("Customer users with *admin* privileges can create and manage other user accounts.")
		w("")
		w("We have created your administration account(s) with the following username(s) and email address(es):")
		w("")
		for _, a := range v.Admins {
			w("* %s <%s>", a["username"], a["email"])
		}
		w("")
		w("Please browse to the following page and use the 'Lost Password' facility to set a new password for this account.")
		w("")
		w("%s", v.ForgotPassword)
	} else {
		w("Please contact us for your account details at %s.", v.Email)
	}
	w("")
	if v.PeeringDBAuth {
		w("If your network is registered with PeeringDB, then members of your organisation with affiliated accounts on PeeringDB can log into IXP Manager using the *Login via PeeringDB* option.")
		w("")
	}
	w("## Route Servers")
	w("")
	w("%s operates a route server cluster; this facility allows all members who connect to the", v.OrgName)
	w("cluster to see all routing prefixes sent to the cluster by any other member.  I.e. it provides a quick, safe and easy")
	w("way to peer with any other route server user.")
	w("")
	w("See https://xxx/ for full details.")
	w("")
	w("## External Connections to %s", v.OrgName)
	w("")
	w("Cross-connect termination points are provided under separate cover including LoAs (letters of authority - normally")
	w("required by data centres before they will install a cross connect to %s).", v.OrgName)
	w("")
	w("Getting cross connects installed is normally the most common delay in bringing your new service live. Please order")
	w("it/them as soon as possible and from your co-location / metro ethernet provider.")
	w("")
	w("## %s Operations", v.OrgName)
	w("")
	w("Technical support contact details for %s can be found at:", v.OrgName)
	w("")
	w("https://www.example.com/support")
	w("")
	w("## Peering")
	w("")
	w("You will find a full list of members on the IXP Manager, along with the correct email addresses to use for peering requests.")
	w("")
	w("When emailing other %s members about peering requests, please include all technical details", v.OrgName)
	w("relevant to the peering session, including your IP address, your AS number, and an estimate of the number of prefixes you")
	w("intend to announce to that candidate peer.")
	w("")
	w("The *My Peering Manager* tool in **IXP Manager** will compose mails with the above details for you automatically.")
	w("")
	w("NOC Details")
	w("==========")
	w("")
	w("For the convenience of its members, %s maintains a list of NOC and peering", v.OrgName)
	w("contact details for its members.  These details are held on a private %s", v.OrgName)
	w("database, and are available only from the IXP Manager on the following URL:")
	w("")
	w("* %s", v.DetailsURL)
	w("")
	w("The sensitive areas of the %s website are password protected and SSL secured.", v.OrgName)
	w("Passwords are only provided to current %s members.  This information is", v.OrgName)
	w("considered private and will not be passed on to other third parties by %s.", v.OrgName)
	w("")
	w("We would appreciate if you could take the time to ensure that the following details we hold on file are correct:")
	w("")
	w("```")
	w("Member name:                    %s", c.Name.String)
	w("Primary corporate web page:     %s", c.CorpWWW.String)
	w("Peering Email Address:          %s", c.PeeringEmail.String)
	w("NOC Phone number:               %s", c.NocPhone.String)
	w("General NOC email address:      %s", c.NocEmail.String)
	w("NOC Hours:                      %s", c.NocHours.String)
	w("Dedicated NOC web page:         %s", c.NocWWW.String)
	w("AS Number:                      %d", c.Autsys.Int64)
	w("```")
	w("")
	w("AS112 Service")
	w("=============")
	w("")
	w("For the benefit of its members, %s hosts an AS112 nameserver which answers bogus requests", v.OrgName)
	w("to private IP address space.  This service is available as a regular peering host on all %s", v.OrgName)
	w("peering LANs.")
	w("")
	w("Full details are at: https://www.example.com/")
	w("")
	w("PeeringDB")
	w("=========")
	w("")
	w("PeeringDB ( https://www.peeringdb.com/ ) facilitates the exchange of information related to peering. Specifically,")
	w("what networks are peering, where they are peering, and if they are likely to peer with you.")
	w("")
	w("More and more organisations are using PeeringDB to make decisions on where they should open POPs, provision new links, etc.")
	w("")
	w("We would very much appreciate it if you could mark your new peering under the *Public Peering Locations*")
	w("section of your PeeringDB page. If you do not yet have a PeeringDB account, we would suggest that you register")
	w("for one on their site.")
	w("")
	w("Our PeeringDB entries are:")
	w("")
	w("- IXP LAN1: https://www.peeringdb.com/ix/nnn")
	w("- ...")
	w("- ...")
	w("")
	w("Note that a number of members now require any network they peer with to have a PeeringDB entry.")
	w("")
	w("Welcome to %s", v.OrgName)
	return b.String()
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

func mask(netinfo map[int64]map[int]int, vlanid int64, proto int) int {
	if m, ok := netinfo[vlanid]; ok {
		return m[proto]
	}
	return 0
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// UICustomerWelcomeEmailSend is POST /api/v4/ui/customers/{id}/welcome-email {to,cc,bcc,subject,message}.
func (h *Handler) UICustomerWelcomeEmailSend(w http.ResponseWriter, r *http.Request) {
	c, err := h.App.Store.Customers.GetByID(r.Context(), paramInt(r, "id"))
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	to, cc, bcc := splitEmails(formValue(in, "to")), splitEmails(formValue(in, "cc")), splitEmails(formValue(in, "bcc"))
	body := strings.TrimSpace(formValue(in, "message"))
	subject := strings.TrimSpace(formValue(in, "subject"))
	if len(to) == 0 {
		app.JSONError(w, http.StatusUnprocessableEntity, "No valid recipients")
		return
	}
	if body == "" {
		app.JSONError(w, http.StatusUnprocessableEntity, "Missing markdown email body")
		return
	}
	if subject == "" {
		subject = h.App.Config.Identity.Name + " :: Welcome Mail"
	}
	if err := h.App.Mailer().Send(mail.Message{To: to, CC: cc, BCC: bcc, Subject: subject, Body: body}); err != nil {
		app.JSONError(w, http.StatusBadGateway, "Could not send the email: "+err.Error())
		return
	}
	h.App.Log.Info(fmt.Sprintf("Welcome email sent for %d|%s", c.ID, c.Name.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": "Welcome email sent."}, false)
}

// ---------------------------------------------------------------------------
// Delete recap / delete
// ---------------------------------------------------------------------------

// UICustomerDeleteRecap is GET /api/v4/ui/customers/{id}/delete-recap.
func (h *Handler) UICustomerDeleteRecap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := h.App.Store.Customers.GetByID(ctx, paramInt(r, "id"))
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	id := c.ID
	count := func(q string, args ...any) int64 {
		var n int64
		_ = h.App.DB.GetContext(ctx, &n, q, args...)
		return n
	}
	recap := map[string]any{
		"customer": map[string]any{"id": c.ID, "name": c.Name.String, "formatted_name": c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)},
	}
	// Blocking conditions (upstream redirectIfCustomerHas...).
	if reason := h.customerDeleteBlocked(ctx, c); reason != "" {
		recap["can_delete"] = false
		recap["reason"] = reason
		app.JSON(w, http.StatusOK, recap, false)
		return
	}
	recap["can_delete"] = true
	recap["counts"] = map[string]int64{
		"virtual_interfaces":         count("SELECT COUNT(*) FROM virtualinterface WHERE custid = ?", id),
		"physical_interfaces":        count("SELECT COUNT(*) FROM physicalinterface pi JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid WHERE vi.custid = ?", id),
		"vlan_interfaces":            count("SELECT COUNT(*) FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid WHERE vi.custid = ?", id),
		"contacts":                   count("SELECT COUNT(*) FROM contact WHERE custid = ?", id),
		"users":                      count("SELECT COUNT(*) FROM customer_to_users WHERE customer_id = ?", id),
		"patch_panel_ports":          count("SELECT COUNT(*) FROM patch_panel_port WHERE custid = ?", id),
		"console_server_connections": count("SELECT COUNT(*) FROM consoleserverconnection WHERE custid = ?", id),
		"customer_equipment":         count("SELECT COUNT(*) FROM custkit WHERE custid = ?", id),
		"core_bundles":               count("SELECT COUNT(DISTINCT cb.id) FROM corebundles cb JOIN corelinks cl ON cl.core_bundle_id = cb.id JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id) JOIN physicalinterface pi ON pi.id = ci.physical_interface_id JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid WHERE vi.custid = ?", id),
		"route_server_filters":       count("SELECT COUNT(*) FROM route_server_filters WHERE customer_id = ?", id),
		"notes":                      count("SELECT COUNT(*) FROM cust_notes WHERE customer_id = ?", id),
		"docstore_directories":       count("SELECT COUNT(*) FROM docstore_customer_directories WHERE cust_id = ?", id),
		"docstore_files":             count("SELECT COUNT(*) FROM docstore_customer_files WHERE cust_id = ?", id),
		"tags":                       count("SELECT COUNT(*) FROM cust_to_cust_tag WHERE customer_id = ?", id),
		"irrdb_prefixes":             count("SELECT COUNT(*) FROM irrdb_prefix WHERE customer_id = ?", id),
		"irrdb_asns":                 count("SELECT COUNT(*) FROM irrdb_asn WHERE customer_id = ?", id),
	}
	app.JSON(w, http.StatusOK, recap, false)
}

func (h *Handler) customerDeleteBlocked(ctx context.Context, c *models.Customer) string {
	var n int
	if c.IsReseller {
		_ = h.App.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM cust WHERE reseller = ? AND (dateleave IS NULL OR dateleave >= CURRENT_DATE())", c.ID)
		if n > 0 {
			return "This customer is a reseller still associated with active resold customers. Please disassociate their customers before proceeding with deleting the reselling customer."
		}
	}
	_ = h.App.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM patch_panel_port WHERE custid = ?", c.ID)
	if n > 0 {
		return "This customer has active patch panel ports. Please cease these (or set them to awaiting cease and unset the customer link in the patch panel port) to proceed with deleting this customer."
	}
	if c.Reseller.Valid && c.Reseller.Int64 != 0 {
		_ = h.App.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM virtualinterface vi JOIN physicalinterface pi ON pi.virtualinterfaceid = vi.id WHERE vi.custid = ? AND pi.fanout_physical_interface_id IS NOT NULL", c.ID)
		if n > 0 {
			return "This customer has is a resold customer with fan out physical interfaces. Please delete these manually before proceeding with deleting the customer."
		}
	}
	return ""
}

// UICustomerDelete is POST /api/v4/ui/customers/{id}/delete (CustomerAggregator::deleteObject).
func (h *Handler) UICustomerDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := h.App.Store.Customers.GetByID(ctx, paramInt(r, "id"))
	if err != nil || c == nil {
		app.JSONNotFound(w, r)
		return
	}
	if reason := h.customerDeleteBlocked(ctx, c); reason != "" {
		app.JSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": reason}, false)
		return
	}
	id := c.ID
	name := c.FormattedName(h.App.Config.IXPFe.CustomerNameFormat)
	tx, err := h.App.DB.BeginTxx(ctx, nil)
	if err != nil {
		app.JSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rollback := func(err error) {
		_ = tx.Rollback()
		app.JSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": "Customer could not be deleted: " + err.Error()}, false)
	}
	// Logo
	if l, _ := h.App.Store.Customers.LogoFor(ctx, id); l != nil {
		_ = os.Remove(filepath.Join(h.logoDir(), logoShardPath(l.StoredName)))
		if _, err := tx.ExecContext(ctx, "DELETE FROM logos WHERE id = ?", l.ID); err != nil {
			rollback(err)
			return
		}
	}
	// Contacts + contact group links
	if _, err := tx.ExecContext(ctx, "DELETE ctg FROM contact_to_group ctg JOIN contact c ON c.id = ctg.contact_id WHERE c.custid = ?", id); err != nil {
		rollback(err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM contact WHERE custid = ?", id); err != nil {
		rollback(err)
		return
	}
	// Memberships: delete user logins, the membership, and users that only belong to this customer
	rows, err := tx.QueryxContext(ctx, "SELECT c2u.id, c2u.user_id, (SELECT COUNT(*) FROM customer_to_users x WHERE x.user_id = c2u.user_id) AS n FROM customer_to_users c2u WHERE c2u.customer_id = ?", id)
	if err != nil {
		rollback(err)
		return
	}
	type memb struct {
		ID, UserID, N int64
	}
	var members []memb
	for rows.Next() {
		var m memb
		if rows.Scan(&m.ID, &m.UserID, &m.N) == nil {
			members = append(members, m)
		}
	}
	rows.Close()
	for _, m := range members {
		if _, err := tx.ExecContext(ctx, "DELETE FROM user_logins WHERE customer_to_user_id = ?", m.ID); err != nil {
			rollback(err)
			return
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM customer_to_users WHERE id = ?", m.ID); err != nil {
			rollback(err)
			return
		}
		if m.N == 1 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM user_2fa WHERE user_id = ?", m.UserID); err != nil {
				rollback(err)
				return
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM api_keys WHERE user_id = ?", m.UserID); err != nil {
				rollback(err)
				return
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM app_passwords WHERE user_id = ?", m.UserID); err != nil {
				rollback(err)
				return
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM user_remember_tokens WHERE user_id = ?", m.UserID); err != nil {
				rollback(err)
				return
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM user WHERE id = ?", m.UserID); err != nil {
				rollback(err)
				return
			}
		} else {
			var newCust sql.NullInt64
			_ = tx.GetContext(ctx, &newCust, "SELECT customer_id FROM customer_to_users WHERE user_id = ? AND customer_id != ? ORDER BY id LIMIT 1", m.UserID, id)
			if _, err := tx.ExecContext(ctx, "UPDATE user SET custid = ? WHERE id = ? AND custid = ?", newCust, m.UserID, id); err != nil {
				rollback(err)
				return
			}
		}
	}
	// Core bundles on this customer's interfaces: delete links, PIs and VIs (deleteObject equivalents)
	var viIDs []int64
	_ = tx.SelectContext(ctx, &viIDs, "SELECT DISTINCT pi.virtualinterfaceid FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id) JOIN physicalinterface pi ON pi.id = ci.physical_interface_id JOIN virtualinterface vi ON vi.id = pi.virtualinterfaceid WHERE vi.custid = ?", id)
	for _, vi := range viIDs {
		var cbIDs []int64
		_ = tx.SelectContext(ctx, &cbIDs, "SELECT DISTINCT cl.core_bundle_id FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id) JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE pi.virtualinterfaceid = ?", vi)
		for _, cb := range cbIDs {
			if _, err := tx.ExecContext(ctx, "DELETE cl.* FROM corelinks cl JOIN coreinterfaces ci ON ci.id IN (cl.core_interface_sidea_id, cl.core_interface_sideb_id) JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE pi.virtualinterfaceid = ? AND cl.core_bundle_id = ?", vi, cb); err != nil {
				rollback(err)
				return
			}
			if _, err := tx.ExecContext(ctx, "DELETE ci.* FROM coreinterfaces ci JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE pi.virtualinterfaceid = ?", vi); err != nil {
				rollback(err)
				return
			}
			var left int
			_ = tx.GetContext(ctx, &left, "SELECT COUNT(*) FROM corelinks WHERE core_bundle_id = ?", cb)
			if left == 0 {
				if _, err := tx.ExecContext(ctx, "DELETE FROM corebundles WHERE id = ?", cb); err != nil {
					rollback(err)
					return
				}
			}
		}
		// remaining core interfaces of this VI's PIs
		if _, err := tx.ExecContext(ctx, "DELETE ci.* FROM coreinterfaces ci JOIN physicalinterface pi ON pi.id = ci.physical_interface_id WHERE pi.virtualinterfaceid = ?", vi); err != nil {
			rollback(err)
			return
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM physicalinterface WHERE virtualinterfaceid = ?", vi); err != nil {
			rollback(err)
			return
		}
	}
	// Tags, route server filters, docstore customer files/directories, IRRDB log
	for _, q := range []string{
		"DELETE FROM cust_to_cust_tag WHERE customer_id = ?",
		"DELETE FROM route_server_filters_prod WHERE customer_id = ?",
		"DELETE FROM route_server_filters WHERE customer_id = ?",
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			rollback(err)
			return
		}
	}
	docstoreFiles, _ := h.App.Store.Docstore.CustomerFilesAll(ctx, id)
	for _, f := range docstoreFiles {
		_ = os.Remove(filepath.Join(h.storageDir("docstorec"), f.Path))
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM docstore_customer_files WHERE cust_id = ?", id); err != nil {
		rollback(err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM docstore_customer_directories WHERE cust_id = ?", id); err != nil {
		rollback(err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM irrdb_update_logs WHERE cust_id = ?", id); err != nil {
		rollback(err)
		return
	}
	custBefore := h.rowAttrs(ctx, "cust", id)
	if _, err := tx.ExecContext(ctx, "DELETE FROM cust WHERE id = ?", id); err != nil {
		rollback(err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM company_billing_detail WHERE id = ?", c.CompanyBillingDetailsID.Int64); err != nil {
		rollback(err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM company_registration_detail WHERE id = ?", c.CompanyRegisteredDetailID.Int64); err != nil {
		rollback(err)
		return
	}
	if err := tx.Commit(); err != nil {
		rollback(err)
		return
	}
	h.auditDelete(r, "Customer", id, custBefore)
	h.App.Log.Info(fmt.Sprintf("%s deleted customer [%d|%s]", userLabel(r), id, c.Name.String))
	app.JSON(w, http.StatusOK, map[string]any{"success": true, "message": fmt.Sprintf("Customer %s deleted.", name)}, false)
}

// ---------------------------------------------------------------------------
// IX-F compare
// ---------------------------------------------------------------------------

// UIIxfCompare is GET/POST /api/v4/ui/ixf-compare {sourcea, sourceb}.
func (h *Handler) UIIxfCompare(w http.ResponseWriter, r *http.Request) {
	sources := h.App.Config.IXPFe.IXFSources
	names := []string{}
	for _, s := range sources {
		names = append(names, s.Name)
	}
	if r.Method == http.MethodGet {
		app.JSON(w, http.StatusOK, map[string]any{"sources": names}, false)
		return
	}
	in, err := parseForm(r)
	if err != nil {
		app.JSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	a, b := formValue(in, "sourcea"), formValue(in, "sourceb")
	var sa, sb *config.IXFSource
	for i := range sources {
		if sources[i].Name == a {
			sa = &sources[i]
		}
		if sources[i].Name == b {
			sb = &sources[i]
		}
	}
	if sa == nil || sb == nil || a == b {
		app.JSONError(w, http.StatusUnprocessableEntity, "Bad sources for IX-F data.")
		return
	}
	netsA, err := fetchIXFNetworks(r, sa)
	if err != nil {
		app.JSONError(w, http.StatusBadGateway, "Could not load IX-F data from "+sa.Name+": "+err.Error())
		return
	}
	netsB, err := fetchIXFNetworks(r, sb)
	if err != nil {
		app.JSONError(w, http.StatusBadGateway, "Could not load IX-F data from "+sb.Name+": "+err.Error())
		return
	}
	type cmp struct {
		Name   string `json:"name"`
		ASpeed int64  `json:"aspeed"`
		BSpeed int64  `json:"bspeed"`
	}
	type only struct {
		Name  string `json:"name"`
		Speed int64  `json:"speed"`
	}
	shared, aonly, bonly := map[string]cmp{}, map[string]only{}, map[string]only{}
	for as, d := range netsA {
		if e, ok := netsB[as]; ok {
			shared[as] = cmp{Name: d.Name, ASpeed: d.Speed, BSpeed: e.Speed}
			delete(netsA, as)
			delete(netsB, as)
		}
	}
	for as, d := range netsA {
		aonly[as] = only{Name: d.Name, Speed: d.Speed}
	}
	for as, d := range netsB {
		bonly[as] = only{Name: d.Name, Speed: d.Speed}
	}
	app.JSON(w, http.StatusOK, map[string]any{"sources": names, "sourcea": a, "sourceb": b, "shared": shared, "aonly": aonly, "bonly": bonly}, false)
}

// ixpFetchTimeout bounds the IX-F downloads.
const ixpFetchTimeout = 30 * time.Second

// fetchIXFNetworks downloads an IX-F export and returns AS => {name, speed} for
// the connections on the given ixp_id (IxfCompareController::getNetworks).
func fetchIXFNetworks(r *http.Request, src *config.IXFSource) (map[string]struct {
	Name  string
	Speed int64
}, error) {
	req, _ := http.NewRequestWithContext(r.Context(), "GET", src.URL, nil)
	req.Header.Set("User-Agent", "IXP-Manager-Go/"+config.ApplicationVersion)
	resp, err := (&http.Client{Timeout: ixpFetchTimeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var doc struct {
		MemberList []struct {
			Name           string `json:"name"`
			ASNum          any    `json:"asnum"`
			ConnectionList []struct {
				IXPID  any `json:"ixp_id"`
				IfList []struct {
					IfSpeed any `json:"if_speed"`
				} `json:"if_list"`
			} `json:"connection_list"`
		} `json:"member_list"`
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	toI64 := func(v any) int64 {
		switch x := v.(type) {
		case float64:
			return int64(x)
		case string:
			return app.Atoi64(x)
		}
		return 0
	}
	nets := map[string]struct {
		Name  string
		Speed int64
	}{}
	for _, m := range doc.MemberList {
		as := fmt.Sprint(toI64(m.ASNum))
		for _, cl := range m.ConnectionList {
			if toI64(cl.IXPID) != int64(src.IXID) {
				continue
			}
			e := nets[as]
			if e.Name == "" {
				e.Name = m.Name
			}
			for _, ifl := range cl.IfList {
				e.Speed += toI64(ifl.IfSpeed)
			}
			nets[as] = e
		}
	}
	return nets, nil
}
