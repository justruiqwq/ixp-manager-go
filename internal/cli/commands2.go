package cli

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/irrdb"
	"ixpm/internal/services/ixf"
	"ixpm/internal/services/routercfg"
	"ixpm/internal/store"
)

// ---------------------------------------------------------------------------
// helpers shared by commands
// ---------------------------------------------------------------------------

// buildIXF renders the IXF export document.
func buildIXF(ctx context.Context, a *app.App, version string, detailed bool) (*ixf.OrderedMap, error) {
	return ixf.NewExporter(a.Config, a.Store, ixf.Options{Version: version, Detailed: detailed}).Build(ctx)
}

// newRouterGenerator builds the router configuration generator for an App.
func newRouterGenerator(a *app.App) *routercfg.Generator {
	rg := routercfg.New(a.Config, a.Store, routercfg.IrrdbSource{
		ASNs: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			list, err := a.Store.Irrdb.ASNsForCustomer(ctx, custID, protocol)
			out := make([]string, len(list))
			for i, x := range list {
				out[i] = strconv.FormatInt(x, 10)
			}
			return out, err
		},
		Prefixes: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			return a.Store.Irrdb.ForCustomerAndProtocol(ctx, custID, protocol, "prefix")
		},
	}, func(ctx context.Context, custID int64, vlanID *int64, protocol *int64) ([]models.RouteServerFilterProd, error) {
		v, p := int64(0), int64(4)
		if vlanID != nil {
			v = *vlanID
		}
		if protocol != nil {
			p = *protocol
		}
		f, err := a.Store.Routing.RSFiltersForRouter(ctx, custID, v, p)
		out := make([]models.RouteServerFilterProd, len(f))
		for i := range f {
			out[i] = models.RouteServerFilterProd{RouteServerFilter: f[i]}
		}
		return out, err
	})
	rg.Env = a.Config.App.Env
	return rg
}

// mrtgMonolithicConfig renders the MRTG configuration (monolithic template).
func mrtgMonolithicConfig(ctx context.Context, a *app.App) (string, error) {
	connected, err := a.Store.Customers.GetConnected(ctx, false)
	if err != nil {
		return "", err
	}
	type target struct {
		Label, Title, Directory, Target, Options, YLegend string
		MaxBytes                                          int64
	}
	var targets []target
	snmppasswd := a.Config.Grapher.MRTG.SNMPPasswd
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "@", `\@`)
		s = strings.ReplaceAll(s, " ", `\ `)
		return s
	}
	// IXP aggregate.
	maxBytes := int64(0)
	var ixpPorts []string
	for _, cc := range connected {
		for _, vi := range cc.VirtualInterfaces {
			for _, pi := range vi.PhysicalInterfaces {
				if !pi.IsConnectedOrQuarantine() || pi.SwitchPort == nil || !pi.SwitchPort.IfIndex.Valid || pi.Switcher == nil || !pi.Switcher.IsActive() || !pi.Switcher.Poll {
					continue
				}
				maxBytes += pi.DetectedSpeed() * 1000000 / 8
				ixpPorts = append(ixpPorts, fmt.Sprintf("%s#%s&%s#%s:%s@%s:::::2", "1.3.6.1.2.1.31.1.1.1.6", pi.SwitchPort.SNMPIdentifier(), "1.3.6.1.2.1.31.1.1.1.10", pi.SwitchPort.SNMPIdentifier(), esc(snmppasswd), pi.Switcher.Hostname.String))
			}
		}
	}
	if len(ixpPorts) > 0 {
		for _, cat := range []string{"bits", "pkts"} {
			opts := "growright,bits"
			yl := "Bits"
			mb := maxBytes
			if cat == "pkts" {
				opts = "growright"
				yl = "Packets"
				mb = maxBytes / 64
			}
			targets = append(targets, target{Label: fmt.Sprintf("ixp%03d-%s", 1, cat), Title: a.Config.Identity.OrgName + " :: IXP", Directory: "ixp", Target: strings.Join(ixpPorts, " + "), Options: opts + " , pngdate", YLegend: yl + " / Second", MaxBytes: mb})
		}
	}
	// Member ports (ints) + customer aggregates.
	for _, cc := range connected {
		shard := fmt.Sprintf("%x/%05d", cc.ID%16, cc.ID)
		var aggPorts []string
		var aggMax int64
		for _, vi := range cc.VirtualInterfaces {
			var lagPorts []string
			var lagMax int64
			for _, pi := range vi.PhysicalInterfaces {
				if !pi.IsConnectedOrQuarantine() || pi.SwitchPort == nil || !pi.SwitchPort.IfIndex.Valid || pi.Switcher == nil || !pi.Switcher.IsActive() || !pi.Switcher.Poll {
					continue
				}
				t := fmt.Sprintf("%s#%s&%s#%s:%s@%s:::::2", "1.3.6.1.2.1.31.1.1.1.6", pi.SwitchPort.SNMPIdentifier(), "1.3.6.1.2.1.31.1.1.1.10", pi.SwitchPort.SNMPIdentifier(), esc(snmppasswd), pi.Switcher.Hostname.String)
				mb := pi.DetectedSpeed() * 1000000 / 8
				lagPorts = append(lagPorts, t)
				lagMax += mb
				aggPorts = append(aggPorts, t)
				aggMax += mb
				for _, cat := range []string{"bits", "pkts", "errs", "discs", "bcasts"} {
					oidIn, oidOut := mrtgOIDs(cat, pi.Switcher.OS.String)
					if oidIn == "" {
						continue
					}
					opts, yl, mbc := mrtgCat(cat, mb)
					targets = append(targets, target{
						Label: fmt.Sprintf("%s-%s-%s", fmt.Sprintf("pi%05d", pi.ID), cat, shard), Title: cc.Name.String + " :: " + pi.SwitchPort.Name.String,
						Directory: "members/" + shard + "/ints", Target: fmt.Sprintf("%s#%s&%s#%s:%s@%s:::::2", oidIn, pi.SwitchPort.SNMPIdentifier(), oidOut, pi.SwitchPort.SNMPIdentifier(), esc(snmppasswd), pi.Switcher.Hostname.String),
						Options: opts + " , pngdate", YLegend: yl, MaxBytes: mbc,
					})
				}
			}
			if len(lagPorts) > 1 {
				for _, cat := range []string{"bits", "pkts", "errs", "discs", "bcasts"} {
					oidIn, oidOut := mrtgOIDs(cat, "")
					if oidIn == "" {
						continue
					}
					opts, yl, mbc := mrtgCat(cat, lagMax)
					// LAG targets reference the member port indexes.
					var parts []string
					for _, pi := range vi.PhysicalInterfaces {
						if pi.SwitchPort != nil && pi.SwitchPort.IfIndex.Valid {
							parts = append(parts, fmt.Sprintf("%s#%s&%s#%s:%s@%s:::::2", oidIn, pi.SwitchPort.SNMPIdentifier(), oidOut, pi.SwitchPort.SNMPIdentifier(), esc(snmppasswd), pi.Switcher.Hostname.String))
						}
					}
					targets = append(targets, target{Label: fmt.Sprintf("%s-%s-%s", fmt.Sprintf("vi%05d", vi.ID), cat, shard), Title: cc.Name.String + " :: LAG " + vi.BundleName(), Directory: "members/" + shard + "/lags", Target: strings.Join(parts, " + "), Options: opts + " , pngdate", YLegend: yl, MaxBytes: mbc})
				}
			}
		}
		if len(aggPorts) > 0 {
			for _, cat := range []string{"bits", "pkts", "errs", "discs", "bcasts"} {
				oidIn, _ := mrtgOIDs(cat, "")
				if oidIn == "" {
					continue
				}
				opts, yl, mbc := mrtgCat(cat, aggMax)
				var parts []string
				for _, pi := range aggPorts {
					parts = append(parts, pi)
				}
				targets = append(targets, target{Label: fmt.Sprintf("%s-%s-%s", fmt.Sprintf("aggregate-%05d", cc.ID), cat, shard), Title: cc.Name.String, Directory: "members/" + shard, Target: strings.Join(parts, " + "), Options: opts + " , pngdate", YLegend: yl, MaxBytes: mbc})
			}
		}
	}
	var sb strings.Builder
	sb.WriteString(`#
# MRTG configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: ` + time.Now().UTC().Format("2006-01-02 15:04:05") + `
#
WorkDir: ` + a.Config.Grapher.MRTG.WorkDir + `
`)
	for _, t := range targets {
		fmt.Fprintf(&sb, "\nTitle[%s]:     %s\nOptions[%s]:   %s\nYLegend[%s]:   %s\nMaxBytes[%s]:  %d\nDirectory[%s]: %s\nTarget[%s]:    %s\n",
			t.Label, t.Title, t.Label, t.Options, t.Label, t.YLegend, t.Label, t.MaxBytes, t.Label, t.Directory, t.Label, t.Target)
	}
	return sb.String(), nil
}

func mrtgOIDs(cat, os string) (in, out string) {
	out = ""
	switch cat {
	case "bits":
		return ".1.3.6.1.2.1.31.1.1.1.6", ".1.3.6.1.2.1.31.1.1.1.10"
	case "pkts":
		return ".1.3.6.1.2.1.31.1.1.1.7", ".1.3.6.1.2.1.31.1.1.1.11"
	case "errs":
		return ".1.3.6.1.2.1.2.2.1.14", ".1.3.6.1.2.1.2.2.1.20"
	case "discs":
		if strings.EqualFold(os, "ExtremeXOS") || strings.EqualFold(os, "XOS") {
			return ".1.3.6.1.2.1.2.2.1.13", ".1.3.6.1.4.1.1916.1.4.14.1.1"
		}
		return ".1.3.6.1.2.1.2.2.1.13", ".1.3.6.1.2.1.2.2.1.19"
	case "bcasts":
		return ".1.3.6.1.2.1.31.1.1.1.9", ".1.3.6.1.2.1.31.1.1.1.13"
	}
	return "", ""
}

func mrtgCat(cat string, maxBytes int64) (opts, ylegend string, mb int64) {
	switch cat {
	case "bits":
		return "growright,bits", "Bits / Second", maxBytes
	case "pkts":
		return "growright", "Packets / Second", maxBytes / 64
	case "errs":
		return "growright", "Errors / Second", maxBytes / 64
	case "discs":
		return "growright", "Discards / Second", maxBytes / 64
	case "bcasts":
		return "growright", "Broadcasts / Second", maxBytes / 64
	}
	return "growright", "", maxBytes
}

// ---------------------------------------------------------------------------
// ixp-manager:setup-wizard
// ---------------------------------------------------------------------------

func setupWizard(f AppFactory) *cobra.Command {
	c := newCmd(f, "ixp-manager:setup-wizard", "Create initial database objects for IXP Manager", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		n, err := a.Store.Customers.Count(cmd.Context())
		if err != nil {
			return err
		}
		if n > 0 {
			errorf("IXP Manager has already been setup. Exiting.\n")
			return Exit(1)
		}
		printf("%s\n", setupBanner)
		printf("Welcome to the IXP Manager setup wizard!\n\n")
		skipConfirm, _ := cmd.Flags().GetBool("skip-confirm")
		force, _ := cmd.Flags().GetBool("force")
		echo, _ := cmd.Flags().GetBool("echo-password")
		gets := func(k, def string) string {
			v, _ := cmd.Flags().GetString(k)
			if v != "" {
				return v
			}
			if !isTerminal() {
				return def
			}
			fmt.Printf("%s [%s]: ", k, def)
			line := readLine()
			if line == "" {
				return def
			}
			return line
		}
		ixpShort := gets("ixp-shortname", "IXP")
		adminName := gets("admin-name", "Joe Bloggs")
		adminUser := gets("admin-username", "jbloggs")
		adminEmail := gets("admin-email", "joebloggs@example.com")
		asnS := gets("asn", "65535")
		asn, _ := strconv.ParseInt(asnS, 10, 64)
		adminPass, _ := cmd.Flags().GetString("admin-password")
		if adminPass == "" {
			adminPass = os.Getenv("IXP_SETUP_ADMIN_PASSWORD")
			os.Unsetenv("IXP_SETUP_ADMIN_PASSWORD")
		}
		if adminPass == "" {
			adminPass = auth.GeneratePassword(a.Config.Password, int(float64(a.Config.Password.MinimumLength)*1.5))
		}
		// Validate.
		var errs []string
		if asn < 1 || asn > 4294967295 {
			errs = append(errs, "asn must be between 1 and 4294967295")
		}
		if !regexpMatch(`^[a-z0-9\-_\.]{3,255}$`, adminUser) {
			errs = append(errs, "admin-username must be 3-255 chars of a-z0-9 - _ .")
		}
		if !strings.Contains(adminEmail, "@") {
			errs = append(errs, "admin-email must be a valid email address")
		}
		if err := auth.CheckPasswordPolicy(a.Config.Password, adminPass); err != nil {
			errs = append(errs, err.Error())
		}
		if len(errs) > 0 && !force {
			errorf("The following errors occurred:\n")
			for _, e := range errs {
				errorf(" - %s\n", e)
			}
			return Exit(2)
		}
		ci := a.Config.Identity
		table([]string{"Setting", "Value"}, [][]string{
			{"IXP shortname", ixpShort}, {"IXP name", ci.Name}, {"Admin name", adminName}, {"Admin username", adminUser}, {"Admin email", adminEmail},
			{"ASN", asnS}, {"Admin password", map[bool]string{true: adminPass, false: "********"}[echo]},
			{"Support email", ci.SupportEmail}, {"Billing email", ci.BillingEmail}, {"Corporate URL", ci.CorporateURL},
		})
		if !skipConfirm && !force {
			fmt.Print("Is this information correct, and do you want to continue to create the database objects? [y/N]: ")
			if !strings.EqualFold(readLine(), "y") {
				errorf("No confirmation was given. Exiting.\n")
				return Exit(3)
			}
		}
		ctx := cmd.Context()
		infra := &models.Infrastructure{Name: db.NullStringFrom(ci.Name), Shortname: db.NullStringFrom(ixpShort), IsPrimary: true}
		if err := a.Store.Infra.CreateInfra(ctx, infra); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		bill := &models.CompanyBillingDetail{BillingContactName: db.NullStringFrom(ixpShort + " Billing Team"), BillingEmail: db.StringOrNull(ci.BillingEmail), BillingTelephone: db.StringOrNull(ci.BillingPhone), PurchaseOrderRequired: false, InvoiceMethod: db.NullStringFrom(models.InvoiceMethodEmail), BillingFrequency: db.NullStringFrom(models.BillingFrequencyNoBilling)}
		if err := a.Store.Customers.CreateBillingDetail(ctx, bill); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		reg := &models.CompanyRegisteredDetail{RegisteredName: db.NullStringFrom(ci.LegalName)}
		if err := a.Store.Customers.CreateRegisteredDetail(ctx, reg); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		cust := &models.Customer{
			Name: db.NullStringFrom(ci.Name), Type: db.Int64From(models.CustTypeInternal), Shortname: db.NullStringFrom(ixpShort), Autsys: db.Int64From(asn),
			MaxPrefixes: db.Int64From(int64(a.Config.IXP.IRRDB.DefaultMaxPrefixes)), MaxPrefixesV6: db.Int64From(int64(a.Config.IXP.IRRDB.DefaultMaxPrefixesV6)),
			PeeringEmail: db.StringOrNull(ci.Email), PeeringPolicy: db.NullStringFrom(models.PeeringPolicyMandatory), NocPhone: db.StringOrNull(ci.SupportPhone),
			Noc24hPhone: db.StringOrNull(ci.SupportPhone), NocEmail: db.StringOrNull(ci.SupportEmail), NocHours: db.NullStringFrom(models.NocHours24x7),
			NocWWW: db.StringOrNull(ci.CorporateURL), CorpWWW: db.StringOrNull(ci.CorporateURL), DateJoin: db.Date{Time: time.Now().UTC(), Valid: true},
			Status: db.Int64From(models.CustStatusNormal), ActivePeeringMatrix: db.NullBool{Bool: true, Valid: true}, AbbreviatedName: db.NullStringFrom(ixpShort),
			IsReseller: false, InManrs: false, InPeeringDB: false, PeeringDBOAuth: true, CompanyRegisteredDetailID: db.Int64From(reg.ID), CompanyBillingDetailsID: db.Int64From(bill.ID),
		}
		if err := a.Store.Customers.Create(ctx, cust); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		if err := a.Store.Contacts.CreateContact(ctx, &models.Contact{CustID: db.Int64From(cust.ID), Name: adminName, Email: db.NullStringFrom(adminEmail)}); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		hash, _ := auth.HashPassword(adminPass)
		u := &models.User{CustID: db.Int64From(cust.ID), Name: db.NullStringFrom(adminName), Username: db.NullStringFrom(strings.ToLower(adminUser)), Email: db.NullStringFrom(strings.ToLower(adminEmail)), Password: db.NullStringFrom(hash), Creator: db.NullStringFrom("artisan"), Disabled: db.Int64From(0), ExtraAttributes: models.JSON{}, Prefs: models.JSON{}}
		if err := a.Store.Users.Create(ctx, u); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		if _, err := a.Store.Users.AddMembership(ctx, u.ID, cust.ID, models.AuthSuperuser, models.JSON{"created_by": map[string]any{"type": "artisan", "user_id": u.ID}}); err != nil {
			errorf("A database error occurred while setting up IXP Manager: %v\n", err)
			return Exit(4)
		}
		printf("IXP Manager has been setup successfully!\n")
		if !echo && adminPass != "" {
			printf("Admin password: %s\n", adminPass)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("ixp-shortname", "", "The short name of the IXP (e.g. DIX)")
		c.Flags().String("admin-name", "", "The name of the admin user")
		c.Flags().String("admin-username", "", "The username of the admin user")
		c.Flags().String("admin-password", "", "The password for the admin user (if unset, taken from the IXP_SETUP_ADMIN_PASSWORD environment variable or random value assigned)")
		c.Flags().String("admin-email", "", "The email of the admin user")
		c.Flags().String("asn", "", "The ASN of your IXP")
		c.Flags().Bool("echo-password", false, "Echo the password to the console")
		c.Flags().Bool("skip-confirm", false, "Skip the confirmation prompt")
		c.Flags().Bool("force", false, "Force the installation without validation")
	})
	return c
}

const setupBanner = `
  _____ _  __ ____  _____ _____  ____    _____ ____      _    ____  _____ ____
 |_   _| |/ // ___|| ____|  ___|/ ___|  |_   _|  _ \    / \  / ___|| ____|  _ \
   | | | ' / \___ \|  _| | |_  \___ \    | | | |_) |  / _ \| |    |  _| | |_) |
   | | | . \  ___) | |___|  _|  ___) |   | | |  _ <  / ___ \ |___| |___|  _ <
   |_| |_|\_\|____/|_____|_|   |____/    |_| |_| \_\/_/   \_\____|_____|_| \_\
                                             (setup wizard)
`

func regexpMatch(pattern, s string) bool {
	return regexp.MustCompile(pattern).MatchString(s)
}

// ---------------------------------------------------------------------------
// irrdb:update-asn-db / irrdb:update-prefix-db
// ---------------------------------------------------------------------------

func irrdbUpdateASNDB(f AppFactory) *cobra.Command    { return irrdbUpdate(f, "asn") }
func irrdbUpdatePrefixDB(f AppFactory) *cobra.Command { return irrdbUpdate(f, "prefix") }

func irrdbUpdate(f AppFactory, typ string) *cobra.Command {
	use := "irrdb:update-asn-db"
	short := "Update the IRRDB ASN database for all customers (or a given customer by ASN/ID/shortname)"
	if typ == "prefix" {
		use = "irrdb:update-prefix-db"
		short = "Update the IRRDB prefix database for all customers (or a given customer by ID/shortname)"
	}
	return newCmd(f, use, short, func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		asn, _ := cmd.Flags().GetString("asn")
		id, _ := cmd.Flags().GetString("id")
		alert, _ := cmd.Flags().GetBool("alert-email")
		a, err := get()
		if err != nil {
			return err
		}
		q, err := irrdb.NewQuerier(a.Config, a.Log)
		if err != nil {
			errorf("%v\n", err)
			return Exit(255)
		}
		ctx := cmd.Context()
		var custs []models.Customer
		switch {
		case asn != "":
			n, _ := strconv.ParseInt(asn, 10, 64)
			c, err := a.Store.Customers.GetByASN(ctx, n)
			if err != nil {
				errorf("No customer found with ASN %s\n", asn)
				return Exit(255)
			}
			custs = []models.Customer{*c}
		case id != "":
			n, _ := strconv.ParseInt(id, 10, 64)
			c, err := a.Store.Customers.GetByID(ctx, n)
			if err != nil {
				errorf("No customer found with ID %s\n", id)
				return Exit(255)
			}
			custs = []models.Customer{*c}
		default:
			custs, err = a.Store.Customers.CurrentActive(ctx, store.CurrentActiveOptions{Trafficking: true})
			if err != nil {
				return err
			}
		}
		up := &irrdb.Updater{Q: q, St: a.Store, Log: a.Log, Type: typ}
		for i := range custs {
			c := &custs[i]
			res, err := up.Update(ctx, c)
			if err != nil {
				errorf("IRRDB %s update failed for %s/AS%d\n", strings.ToUpper(typ), c.Name.String, c.ASN())
				errorf("%v\n", err)
				if alert {
					if to := a.Config.Identity.SupportEmail; to != "" {
						_ = a.Mailer().Alert(to, fmt.Sprintf("IRRDB %s update failed for %s/AS%d", strings.ToUpper(typ), c.Name.String, c.ASN()), err)
						printf("Alert email sent to %s\n", to)
					} else {
						printf("Alert email not sent as IDENTITY_ALERTS_EMAIL .env option not set.\n")
					}
				}
				printf("Continuing to next customer...\n")
				continue
			}
			printf("%s\n", irrdb.FormatResult(c, res))
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("asn", "", "Only update the member with this ASN")
		c.Flags().String("id", "", "Only update the member with this customer ID")
		c.Flags().Bool("alert-email", false, "If set, send an alert email to IDENTITY_ALERTS_EMAIL on error")
		c.Flags().BoolP("quiet", "q", false, "Suppress output")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

// ---------------------------------------------------------------------------
// l2addresses:populate
// ---------------------------------------------------------------------------

func l2addressesPopulate(f AppFactory) *cobra.Command {
	return newCmd(f, "l2addresses:populate", "This command will clear the layer2address table and then copy addresses from the read-only macaddress table.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		printf("Are you sure you wish to proceed? This command will CLEAR the layer2address table and then copy addresses from the read-only macaddress table. (y/N): ")
		if !strings.EqualFold(readLine(), "y") {
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM l2address"); err != nil {
			return err
		}
		printf("The layer2address table has been truncated\nMigration in progress, please wait...\n")
		var macs []models.MacAddress
		if err := a.DB.SelectContext(ctx, &macs, "SELECT * FROM macaddress ORDER BY virtualinterfaceid"); err != nil {
			return err
		}
		count := 0
		for _, m := range macs {
			if !m.VirtualInterfaceID.Valid {
				continue
			}
			vlis, _ := a.Store.Interfaces.VlanInterfacesFor(ctx, m.VirtualInterfaceID.Int64)
			for _, vli := range vlis {
				exists, _ := a.Store.Interfaces.Layer2AddressExistsOnVlan(ctx, m.MAC.String, vli.VlanID.Int64)
				if exists {
					printf("Could not add additional instance of %s for virtual interface %d as it already exists in this Vlan\n", m.MAC.String, vli.VirtualInterfaceID.Int64)
					continue
				}
				if err := a.Store.Interfaces.CreateLayer2Address(ctx, &models.Layer2Address{VlanInterfaceID: vli.ID, MAC: m.MAC, FirstSeen: db.NullTime{Time: time.Now().UTC(), Valid: true}, LastSeen: m.LastSeen}); err != nil {
					return err
				}
				count++
			}
		}
		printf("Also consider checking your database with: select mac, count(mac) as c from l2address group by mac having count(mac) > 1;\n")
		printf("Migration completed successfully (%d addresses)\n", count)
		return nil
	}, nil)
}

// ---------------------------------------------------------------------------
// validator:run
// ---------------------------------------------------------------------------

func validatorRun(f AppFactory) *cobra.Command {
	return newCmd(f, "validator:run", "Run system validation routines", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		severity, _ := cmd.Flags().GetString("severity")
		switch severity {
		case "debug", "info", "suggestion", "warning", "error":
		default:
			errorf("Unknown severity '%s'\n", severity)
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		type result struct{ name, msg, sev string }
		var results []result
		// Basic checks.
		add := func(name, sev, msg string) { results = append(results, result{name, msg, sev}) }
		if a.Config.App.Debug && a.Config.App.Env == "production" {
			add("Basic", "error", "APP_DEBUG is true in production")
		}
		if a.Config.App.Key == "" {
			add("Basic", "error", "APP_KEY is not set")
		}
		if a.Config.Password.MinimumLength < 15 && !(a.Config.Google2FA.Enabled && a.Config.Google2FA.EnforceForUsers == 1) {
			add("Security", "warning", "Password policy minimum length < 15 without enforced 2FA")
		}
		if a.Config.IXPAPI.UnsecuredAPIAccess {
			add("Security", "warning", "UNSECURED_API_ACCESS is enabled")
		}
		if a.Config.IXPAPI.AllowAPIKeysGetParameter {
			add("Security", "warning", "API keys via GET parameter are allowed")
		}
		if t, err := a.Store.Tasks.TaskLastRun(ctx, models.TaskSchedulerCronJob); err == nil && time.Since(t.LastRunAt.Time) > 10*time.Minute {
			add("ScheduledTasks", "error", "Scheduler cron job has not run in the last 10 minutes")
		}
		for _, k := range []string{models.TaskNagiosCustomers, models.TaskNagiosSwitches, models.TaskNagiosBirdseyeDaemons, models.TaskNagiosBirdseyeBGPSessions} {
			if t, err := a.Store.Tasks.TaskLastRun(ctx, k); err == nil && time.Since(t.LastRunAt.Time) > 24*time.Hour {
				add("NagiosMonitoring", "warning", k+" has not run in the last 24 hours")
			}
		}
		// Router checks.
		routers, _ := a.Store.Routing.RoutersAll(ctx)
		rsCount := 0
		for _, r := range routers {
			if r.IsRouteServer() {
				rsCount++
			}
			if r.APIType == 0 || r.API.String == "" {
				add("Router", "info", fmt.Sprintf("router %s has no looking glass API", r.Handle))
			}
			if r.LastUpdated.Valid && time.Since(r.LastUpdated.Time) > 24*time.Hour {
				add("Router", "warning", fmt.Sprintf("router %s config not updated in 24h", r.Handle))
			}
		}
		if rsCount == 0 {
			add("Router", "warning", "no route servers defined")
		}
		if a.Config.IXP.RPKI.RTR1.Host == "" {
			add("Router", "info", "no RPKI RTR configured (IXP_RPKI_RTR1_HOST)")
		}
		// Grapher checks.
		for _, b := range a.Config.Grapher.Backends {
			switch b {
			case "dummy", "mrtg", "sflow", "smokeping":
			default:
				add("Grapher", "error", "unknown grapher backend "+b)
			}
		}
		if a.Config.Grapher.MRTG.DBType != "log" && a.Config.Grapher.MRTG.DBType != "rrd" {
			add("Grapher", "error", "GRAPHER_BACKEND_MRTG_DBTYPE must be log or rrd")
		}
		// Filter by severity.
		rank := map[string]int{"debug": 10, "info": 20, "suggestion": 30, "warning": 40, "error": 50}
		rows := [][]string{}
		bySev := map[string]int{}
		for _, r := range results {
			bySev[r.sev]++
			if rank[r.sev] >= rank[severity] {
				rows = append(rows, []string{r.name, r.sev, r.msg})
			}
		}
		table([]string{"Validator", "Result", "Message"}, rows)
		keys := []string{"debug", "info", "suggestion", "warning", "error"}
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %d", k, bySev[k]))
		}
		printf("Severity level: %s\n", severity)
		printf("Validations summary: %s.\n", strings.Join(parts, ", "))
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("severity", "suggestion", "Select the minimum severity to print. In ascending order: debug, info, suggest, warning, error")
		c.Flags().Int("timeout", 20, "Set a task timeout in seconds")
	})
}

// ---------------------------------------------------------------------------
// misc
// ---------------------------------------------------------------------------
