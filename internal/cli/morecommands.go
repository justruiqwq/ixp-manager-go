package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"context"
	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/mail"
	"ixpm/internal/models"
	"ixpm/internal/services/grapher"
	"ixpm/internal/services/mailinglist"
	"ixpm/internal/store"
)

// Commands ported in the final parity batch: mailing lists, grapher e-mail
// reports, daily p2p uploads, max-prefix tools, MySQL views, expunged patch
// panel file cleanup and the Vagrant dev tools.

// ---------------------------------------------------------------------------
// mailing-list:*
// ---------------------------------------------------------------------------

func mailingListEnabled(a *app.App) error {
	if !a.Config.MailLists.Enabled {
		return exitError{1}
	}
	return nil
}

func mailingListGetSubscribers(f AppFactory) *cobra.Command {
	return newCmd(f, "mailing-list:get-subscribers LIST", "Get subscribers to the specified mailing list", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		if !a.Config.MailLists.Enabled {
			printf("Mailing list functionality is disabled. See: https://docs.ixpmanager.org/latest/features/mailing-lists/\n")
			return exitError{1}
		}
		if len(args) != 1 {
			return fmt.Errorf("expected the mailing list handle")
		}
		ml, err := mailinglist.New(a.Config, a.DB.DB, args[0])
		if err != nil {
			return err
		}
		unsub, _ := cmd.Flags().GetBool("unsubscribed")
		format, _ := cmd.Flags().GetString("format")
		emails := ml.SubscriberEmails(cmd.Context(), !unsub)
		if format == "json" {
			b, _ := json.Marshal(emails)
			printf("%s\n", b)
		} else {
			printf("%s\n", strings.Join(emails, "\n"))
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("format", "text", "Output format - one of text (default) or json")
		c.Flags().Bool("unsubscribed", false, "Provide a list of user emails that are unsubscribed rather than subscribed")
	})
}

func mailingListInit(f AppFactory) *cobra.Command {
	return newCmd(f, "mailing-list:init LIST", "Initialise a mailing list - see documentation", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		if !a.Config.MailLists.Enabled {
			printf("Mailing list functionality is disabled. See: https://docs.ixpmanager.org/latest/features/mailing-lists/\n")
			return exitError{1}
		}
		if len(args) != 1 {
			return fmt.Errorf("expected the mailing list handle")
		}
		ml, err := mailinglist.New(a.Config, a.DB.DB, args[0])
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		var addresses []string
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			e := strings.ToLower(strings.TrimSpace(sc.Text()))
			if e != "" && !seen[e] {
				seen[e] = true
				addresses = append(addresses, e)
			}
		}
		printf("Setting mailing list subscription for all users without a pre-existing subscription setting...\n\n")
		res := ml.Init(cmd.Context(), addresses)
		format, _ := cmd.Flags().GetString("format")
		if format == "json" {
			b, _ := json.Marshal(res)
			printf("%s\n", b)
		} else if verbose(cmd) {
			for _, k := range []string{"skipped", "subscribed", "unsubscribed", "unknown"} {
				var list []string
				switch k {
				case "skipped":
					list = res.Skipped
				case "subscribed":
					list = res.Subscribed
				case "unsubscribed":
					list = res.Unsubscribed
				default:
					list = res.Unknown
				}
				for _, e := range list {
					printf("%s: %s\n", k, e)
				}
			}
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("format", "text", "Response format - either text (default) or json")
	})
}

func mailingListSyncScript(f AppFactory) *cobra.Command {
	return newCmd(f, "mailing-list:sync-script", "Generate a sample mailing list syncronisation script", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		if !a.Config.MailLists.Enabled {
			printf("Mailing list functionality is disabled. See: https://docs.ixpmanager.org/latest/features/mailing-lists/\n")
			return exitError{1}
		}
		if len(a.Config.MailLists.Lists) == 0 {
			printf("No valid mailing lists defined in config/mailinglist.php\nSee: https://docs.ixpmanager.org/latest/features/mailing-lists/\n")
			return exitError{1}
		}
		names := make([]string, 0, len(a.Config.MailLists.Lists))
		for k := range a.Config.MailLists.Lists {
			names = append(names, k)
		}
		sort.Strings(names)
		mm := a.Config.MailLists.Mailman
		sh, _ := cmd.Flags().GetBool("sh")
		if sh {
			printf("#! /bin/sh\nset -e\n#\n# Script for synchronising subscriptions between mailing lists and IXP Manager.\n#\n# Does not affect any subscriptions with email addresses that do not match a user\n# in IXP Manager.\n#\n# Generated: %s\n#\n# Please set the following as apprporiate for your environment\nIXPROOT=/srv/ixpmanager\n", time.Now().Format("2006-01-02 15:04:05"))
			for _, name := range names {
				printf("#######################################################################################################################################\n##\n## %s - %s\n##\n# Set default subscription settings for any new IXP Manager users\n%s %s | php $IXPROOT/artisan mailing-list:init %s\n# Add new subscriptions to the list\nphp $IXPROOT/artisan mailing-list:get-subscribers %s | %s %s >/dev/null\n# Remove subscriptions from the list\nphp $IXPROOT/artisan mailing-list:get-subscribers %s --unsubscribed | %s %s >/dev/null\n", name, a.Config.MailLists.Lists[name].Name, mm.ListMembers, name, name, name, mm.AddMembers, name, name, mm.RemoveMembers, name)
			}
			return nil
		}
		printf("#! /bin/sh\nset -e\n# Script for synchronising subscriptions between mailing lists and IXP Manager.\n#\n# Does not affect any subscriptions with email addresses that do not match a user\n# in IXP Manager.\n#\n# Generated: %s\n#\n# Please set the following as apprporiate for your environment\nURL=\"https://ixp.example.com/api/v4/mailing-list\"\nKEY=\"MyKey\"\nTMP=/tmp\n", time.Now().Format("2006-01-02 15:04:05"))
		for _, name := range names {
			printf("############################################\n# Set default subscription settings for any new IXP Manager users\n%s %s > $TMP/ml-%s.txt\ncurl -sf -H \"X-IXP-Manager-API-Key: $KEY\" \\\n    -X POST --data-urlencode addresses@$TMP/ml-%s.txt \\\n    $URL/init/%s >/dev/null\nrm $TMP/ml-%s.txt\n# Add new subscriptions to the list\ncurl -sf -H \"X-IXP-Manager-API-Key: $KEY\" \\\n    -X GET $URL/subscribers/%s \\\n    | %s %s >/dev/null\n# Remove subscriptions from the list\ncurl -sf -H \"X-IXP-Manager-API-Key: $KEY\" \\\n    -X GET $URL/unsubscribed/%s \\\n    | %s %s >/dev/null\n", mm.ListMembers, name, name, name, name, name, name, mm.AddMembers, name, name, mm.RemoveMembers, name)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("sh", false, "Generate for shell commands rather than API")
	})
}

// ---------------------------------------------------------------------------
// grapher:email-* / grapher:upload-daily-p2p
// ---------------------------------------------------------------------------

func splitEmailsCLI(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		e = strings.TrimSpace(e)
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

func grapherEmailPortUtilisations(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:email-port-utilisations EMAIL", "Email a port utilisation report (separate multiple emails with commas)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		threshold, _ := cmd.Flags().GetFloat64("threshold")
		for _, e := range splitEmailsCLI(strings.Join(args, " ")) {
			if !strings.Contains(e, "@") {
				printf("Invalid email address: %s\n", e)
				return exitError{254}
			}
		}
		if threshold < 0 || threshold > 100 {
			printf("Invalid value for threshold. Must be between 0 and 100.\n")
			return exitError{253}
		}
		g := installGrapher(a)
		ctx := cmd.Context()
		connected, err := a.Store.Customers.GetConnected(ctx, true)
		if err != nil {
			return err
		}
		var body strings.Builder
		attachments := []mail.Attachment{}
		n := 0
		for _, c := range connected {
			for _, vi := range c.VirtualInterfaces {
				speedMbps := int64(0)
				for _, pi := range vi.PhysicalInterfaces {
					speedMbps += pi.RateLimit.Or(pi.Speed.Or(0))
				}
				speed := float64(speedMbps) * 1000 * 1000
				if speed == 0 {
					continue
				}
				gi := grapher.New(grapher.TypeVirtualInterface)
				gi.VirtualIntID = vi.ID
				gi.CustomerID, gi.OwnerCustID, gi.Name = c.ID, c.ID, c.Name.String
				if len(vi.PhysicalInterfaces) == 1 {
					gi = grapher.New(grapher.TypePhysicalInterface)
					gi.PhysicalIntID = vi.PhysicalInterfaces[0].ID
					gi.VirtualIntID = vi.ID
					gi.CustomerID, gi.OwnerCustID, gi.Name = c.ID, c.ID, c.Name.String
				}
				_ = gi.SetCategory(grapher.CategoryBits)
				_ = gi.SetPeriod(grapher.PeriodWeek, nil, nil)
				data, err := g.Data(ctx, gi)
				if err != nil {
					continue
				}
				st := grapher.ComputeStatistics(data)
				utilIn, utilOut := st.MaxIn*100.0/speed, st.MaxOut*100.0/speed
				if utilIn > threshold || utilOut > threshold {
					n++
					sw := ""
					if len(vi.PhysicalInterfaces) > 0 && vi.PhysicalInterfaces[0].Switcher != nil {
						sw = vi.PhysicalInterfaces[0].Switcher.Name.String
					}
					fmt.Fprintf(&body, "%s / %s (%s)\n\tIN %.2f%%\tOUT %.2f%%\n\n", c.Name.String, vi.Name.String, sw, utilIn, utilOut)
					if png, err := g.PNG(ctx, gi); err == nil {
						attachments = append(attachments, mail.Attachment{Name: fmt.Sprintf("%s-vi%d.png", c.Shortname.String, vi.ID), Data: png, MIME: "image/png"})
					}
					if verbose(cmd) {
						printf("%s\n\tIN %0.2f%%\tOUT: %0.2f%%\n", c.Name.String, utilIn, utilOut)
					}
				}
			}
		}
		if n > 0 {
			if err := a.Mailer().Send(mail.Message{To: splitEmailsCLI(strings.Join(args, " ")), Subject: a.Config.Identity.Name + " :: Ports Utilisation Report", Body: body.String(), Attachments: attachments}); err != nil {
				return err
			}
			a.Log.Info(fmt.Sprintf("Sent email as %d ports with utilization exceeding reporting threshold", n))
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Float64P("threshold", "T", 80, "Min percentage usage to include in report (default 80)")
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
	})
}

func grapherEmailPortsWithCounts(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:email-ports-with-counts EMAIL", "Email ports with an error / discards count > 0", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		for _, e := range splitEmailsCLI(strings.Join(args, " ")) {
			if !strings.Contains(e, "@") {
				printf("Invalid email address: %s\n", e)
				return exitError{254}
			}
		}
		category := grapher.CategoryErrors
		discards, _ := cmd.Flags().GetBool("discards")
		if discards {
			category = grapher.CategoryDiscards
		}
		g := installGrapher(a)
		ctx := cmd.Context()
		rows, err := a.Store.Traffic.TrafficDailyForDay(ctx, time.Now().AddDate(0, 0, -1), category)
		if err != nil {
			return err
		}
		var body strings.Builder
		attachments := []mail.Attachment{}
		for _, d := range rows {
			if d.Traffic.DayTotIn.Or(0) == 0 && d.Traffic.DayTotOut.Or(0) == 0 {
				continue
			}
			fmt.Fprintf(&body, "%s\n\t\tIN / OUT: %d / %d\n", d.Customer.Name.String, d.Traffic.DayTotIn.Or(0), d.Traffic.DayTotOut.Or(0))
			gi := grapher.New(grapher.TypeCustomer)
			gi.CustomerID, gi.OwnerCustID, gi.Name = d.Customer.ID, d.Customer.ID, d.Customer.Name.String
			_ = gi.SetCategory(category)
			_ = gi.SetPeriod(grapher.PeriodDay, nil, nil)
			if png, err := g.PNG(ctx, gi); err == nil {
				attachments = append(attachments, mail.Attachment{Name: fmt.Sprintf("%s.png", d.Customer.Shortname.String), Data: png, MIME: "image/png"})
			}
		}
		if len(attachments) > 0 || strings.TrimSpace(body.String()) != "" {
			if err := a.Mailer().Send(mail.Message{To: splitEmailsCLI(strings.Join(args, " ")), Subject: a.Config.Identity.Name + " :: Ports with " + grapher.CategoryDescs[category], Body: body.String(), Attachments: attachments}); err != nil {
				return err
			}
			a.Log.Info(fmt.Sprintf("Sent email as %d ports found with %s", len(attachments), grapher.CategoryDescs[category]))
		} else if verbose(cmd) {
			printf("No ports with packet counts > 0\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("errors", false, "Ports with an error count (default)")
		c.Flags().Bool("discards", false, "Ports with a discard count")
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
	})
}

func grapherEmailTrafficDeltas(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:email-traffic-deltas EMAIL", "Email ports with a swing in the standard deviation", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		for _, e := range splitEmailsCLI(strings.Join(args, " ")) {
			if !strings.Contains(e, "@") {
				printf("Invalid email address: %s\n", e)
				return exitError{254}
			}
		}
		stddev, _ := cmd.Flags().GetFloat64("stddev")
		g := installGrapher(a)
		ctx := cmd.Context()
		day := time.Now().AddDate(0, 0, -1)
		connected, err := a.Store.Customers.GetConnected(ctx, true)
		if err != nil {
			return err
		}
		var body strings.Builder
		attachments := []mail.Attachment{}
		n := 0
		for _, c := range connected {
			tds, err := a.Store.Traffic.TrafficDailySameWeekday(ctx, c.ID, day, a.Config.Grapher.CLI.TrafficDifferentials.StddevCalcLength+1)
			if err != nil || len(tds) <= 3 {
				continue
			}
			today := tds[0]
			rest := tds[1:]
			var meanIn, meanOut float64
			for _, t := range rest {
				meanIn += float64(t.DayAvgIn.Or(0))
				meanOut += float64(t.DayAvgOut.Or(0))
			}
			meanIn /= float64(len(rest))
			meanOut /= float64(len(rest))
			var sdIn, sdOut float64
			for _, t := range rest {
				sdIn += (float64(t.DayAvgIn.Or(0)) - meanIn) * (float64(t.DayAvgIn.Or(0)) - meanIn)
				sdOut += (float64(t.DayAvgOut.Or(0)) - meanOut) * (float64(t.DayAvgOut.Or(0)) - meanOut)
			}
			sdIn = math.Sqrt(sdIn / float64(len(rest)-1))
			sdOut = math.Sqrt(sdOut / float64(len(rest)-1))
			avgIn, avgOut := float64(today.DayAvgIn.Or(0)), float64(today.DayAvgOut.Or(0))
			dIn, dOut := math.Abs(avgIn-meanIn), math.Abs(avgOut-meanOut)
			if dIn > stddev*sdIn || dOut > stddev*sdOut {
				n++
				dir := func(d float64) string {
					if d > 0 {
						return "increase"
					}
					return "decrease"
				}
				pct := func(d, m float64) float64 {
					if m != 0 {
						return float64(int(d / m * 100))
					}
					return d
				}
				fmt.Fprintf(&body, "%s\n\tIN:  %s of %.0f%% (today %.0f vs mean %.0f, stddev %.0f)\n\tOUT: %s of %.0f%% (today %.0f vs mean %.0f, stddev %.0f)\n\n", c.Name.String, dir(avgIn-meanIn), pct(dIn, meanIn), avgIn, meanIn, sdIn, dir(avgOut-meanOut), pct(dOut, meanOut), avgOut, meanOut, sdOut)
				gi := grapher.New(grapher.TypeCustomer)
				gi.CustomerID, gi.OwnerCustID, gi.Name = c.ID, c.ID, c.Name.String
				_ = gi.SetCategory(grapher.CategoryBits)
				_ = gi.SetPeriod(grapher.PeriodDay, nil, nil)
				if png, err := g.PNG(ctx, gi); err == nil {
					attachments = append(attachments, mail.Attachment{Name: fmt.Sprintf("%s.png", c.Shortname.String), Data: png, MIME: "image/png"})
				}
			}
		}
		if n > 0 {
			if err := a.Mailer().Send(mail.Message{To: splitEmailsCLI(strings.Join(args, " ")), Subject: a.Config.Identity.Name + " :: Traffic Deltas Report", Body: body.String(), Attachments: attachments}); err != nil {
				return err
			}
			a.Log.Info(fmt.Sprintf("Sent email as %d ports found traffic outside standard deviation", n))
		} else if verbose(cmd) {
			printf("No ports have a traffic delta within the requested deviation\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Float64("stddev", 1.5, "Multiple of the stddev to report on (default 1.5)")
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
	})
}

func grapherUploadDailyP2p(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:upload-daily-p2p DAY", "Calculate and save daily p2p traffic stats between members", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		if len(args) != 1 || !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(args[0]) {
			printf("Invalid day parameter - expected format is %s\n", time.Now().AddDate(0, 0, -1).Format("2006-01-02"))
			return exitError{1}
		}
		g := installGrapher(a)
		ctx := cmd.Context()
		start, _ := time.ParseInLocation("2006-01-02", args[0], time.UTC)
		end := start.Add(24*time.Hour - time.Second)
		custID, _ := cmd.Flags().GetInt64("customer-id")
		connected, err := a.Store.Customers.GetConnected(ctx, true)
		if err != nil {
			return err
		}
		started := time.Now()
		for _, c := range connected {
			if custID != 0 && c.ID != custID {
				continue
			}
			if verbose(cmd) {
				printf("Processing %s for %s\n", c.Name.String, start.Format("2006-01-02"))
			}
			iter := time.Now()
			type agg struct {
				v4in, v4out, v6in, v6out, v4maxin, v4maxout, v6maxin, v6maxout int64
			}
			stats := map[int64]*agg{}
			for _, svi := range c.VirtualInterfaces {
				for _, svli := range svi.VlanInterfaces {
					if svli.Vlan == nil || !svli.Vlan.ExportToIXF {
						continue
					}
					for _, proto := range []int{4, 6} {
						if !(proto == 4 && svli.IPv4Enabled.Bool || proto == 6 && svli.IPv6Enabled.Bool) {
							continue
						}
						dvlis, err := hVlanInterfaces(ctx, a, svli.VlanID.Int64, proto)
						if err != nil {
							continue
						}
						for _, dvli := range dvlis {
							if svli.ID == dvli.ID || c.ID == dvli.CustID {
								continue
							}
							if stats[dvli.CustID] == nil {
								stats[dvli.CustID] = &agg{}
							}
							gi := grapher.New(grapher.TypeP2p)
							gi.SrcVlanIntID, gi.DstVlanIntID = svli.ID, dvli.ID
							gi.SrcCustomerID, gi.DstCustomerID = c.ID, dvli.CustID
							_ = gi.SetProtocol(fmt.Sprintf("ipv%d", proto))
							_ = gi.SetPeriod(grapher.PeriodCustom, &start, &end)
							data, err := g.Data(ctx, gi)
							if err != nil {
								continue
							}
							st := grapher.ComputeStatistics(data)
							s := stats[dvli.CustID]
							if proto == 4 {
								s.v4in += int64(st.TotalIn)
								s.v4out += int64(st.TotalOut)
								s.v4maxin += int64(st.MaxIn)
								s.v4maxout += int64(st.MaxOut)
							} else {
								s.v6in += int64(st.TotalIn)
								s.v6out += int64(st.TotalOut)
								s.v6maxin += int64(st.MaxIn)
								s.v6maxout += int64(st.MaxOut)
							}
						}
					}
				}
			}
			for peer, s := range stats {
				_ = a.Store.Traffic.UpsertP2pDaily(ctx, &models.P2pDailyStats{Day: db.Date{Time: start, Valid: true}, CustID: c.ID, PeerID: peer,
					IPv4TotalIn: db.Int64From(s.v4in), IPv4TotalOut: db.Int64From(s.v4out), IPv6TotalIn: db.Int64From(s.v6in), IPv6TotalOut: db.Int64From(s.v6out),
					IPv4MaxIn: db.Int64From(s.v4maxin), IPv4MaxOut: db.Int64From(s.v4maxout), IPv6MaxIn: db.Int64From(s.v6maxin), IPv6MaxOut: db.Int64From(s.v6maxout)})
			}
			if verbose(cmd) {
				printf("Completed %s in %f seconds\n", c.Name.String, time.Since(iter).Seconds())
			}
		}
		if verbose(cmd) {
			printf("All Completed in %f seconds\n", time.Since(started).Seconds())
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Int64("customer-id", 0, "Customer ID")
	})
}

// hVlanInterfaces mirrors VlanInterfaceAggregator::forVlan().
func hVlanInterfaces(ctx context.Context, a *app.App, vlanID int64, proto int) ([]struct {
	ID     int64
	CustID int64
}, error) {
	type row struct {
		ID     int64 `db:"id"`
		CustID int64 `db:"custid"`
	}
	var rows []row
	err := a.DB.SelectContext(ctx, &rows, fmt.Sprintf(`SELECT vli.id, vi.custid FROM vlaninterface vli JOIN virtualinterface vi ON vi.id = vli.virtualinterfaceid
		JOIN cust c ON c.id = vi.custid WHERE vli.vlanid = ? AND vli.ipv%denabled = 1 AND c.datejoin <= CURRENT_DATE() AND (c.dateleave IS NULL OR c.dateleave >= CURRENT_DATE()) AND c.status IN (1,2)`, proto), vlanID)
	out := make([]struct {
		ID     int64
		CustID int64
	}, 0, len(rows))
	for _, r := range rows {
		out = append(out, struct {
			ID     int64
			CustID int64
		}{r.ID, r.CustID})
	}
	return out, err
}

// ---------------------------------------------------------------------------
// customer:update-global-max-prefixes / update:max-prefixes-7.1.0
// ---------------------------------------------------------------------------

type maxPrefixFix func(cmd *cobra.Command, c *models.Customer, vli *store.VlanInterfaceFull, proto int, custMax, vliMax *db.NullInt64)

func maxPrefixesTool(f AppFactory, use, desc string, fix maxPrefixFix) *cobra.Command {
	return newCmd(f, use, desc, func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		connected, err := a.Store.Customers.GetConnected(ctx, false)
		if err != nil {
			return err
		}
		for _, c := range connected {
			for _, vi := range c.VirtualInterfaces {
				for i := range vi.VlanInterfaces {
					vli := &vi.VlanInterfaces[i]
					for _, proto := range []int{4, 6} {
						vliMax := vli.IPv4MaxBgpPrefix
						custMax := c.MaxPrefixes
						if proto == 6 {
							vliMax, custMax = vli.IPv6MaxBgpPrefix, c.MaxPrefixesV6
						}
						if !vliMax.Valid || vliMax.Int64 == 0 {
							continue
						}
						printf("\n\n=========================================\n\n")
						printf("%s  --  ipv%d\n", c.Name.String, proto)
						printf("Customer Max:       %d\n", custMax.Or(0))
						printf("VLAN Interface Max: %d\n\n", vliMax.Int64)
						printf("\tVLAN:    %s\n", vli.Vlan.Name.String)
						printf("\tIPv4:    %s\n", addrOrDash(vli.IPv4Address))
						printf("\tIPv6:    %s\n", addr6OrDash(vli.IPv6Address))
						fix(cmd, &c.Customer, vli, proto, &custMax, &vliMax)
					}
				}
			}
		}
		return nil
	}, nil)
}

var reHex64 = regexp.MustCompile(`^[a-f0-9]{64}$`)

func customerUpdateGlobalMaxPrefixes(f AppFactory) *cobra.Command {
	return maxPrefixesTool(f, "customer:update-global-max-prefixes", "This tool guides an operator through updating a customers global max prefixes setting to reflect any per VLAN max prefixes overrides, and then clears the per VLAN max prefixes override.", func(cmd *cobra.Command, c *models.Customer, vli *store.VlanInterfaceFull, proto int, custMax, vliMax *db.NullInt64) {
		ctx := cmd.Context()
		if custMax.Int64 == 0 || custMax.Int64 < vliMax.Int64 {
			printf("Updating customer max prefixes from %d to %d and clearing VLAN interface setting\n", custMax.Int64, vliMax.Int64)
			*custMax = db.Int64From(vliMax.Int64)
		} else if custMax.Int64 == vliMax.Int64 {
			printf("Equivalent max set on VLAN interface and customer, clearing VLAN interface\n")
		} else {
			printf("VLAN interface has a LOWER value than the customer, clearing VLAN interface\n")
		}
		*vliMax = db.NullInt64{}
		saveMaxPrefixes(ctx, appFromCmd(cmd), c, vli, proto, custMax)
	})
}

func updateMaxPrefixes710(f AppFactory) *cobra.Command {
	c := maxPrefixesTool(f, "update:max-prefixes-7.1.0", "Check max prefixes for potential issues when upgrading to IXP Manager v7.1", func(cmd *cobra.Command, c *models.Customer, vli *store.VlanInterfaceFull, proto int, custMax, vliMax *db.NullInt64) {
		a := appFromCmd(cmd)
		reader := bufio.NewReader(os.Stdin)
		confirm := func(q string) bool {
			printf("%s [y/N] ", q)
			ans, _ := reader.ReadString('\n')
			ans = strings.ToLower(strings.TrimSpace(ans))
			return ans == "y" || ans == "yes"
		}
		switch {
		case custMax.Int64 == 0:
			if confirm("Max set on VLAN interface but not customer, move to customer and clear VLAN interface?") {
				*custMax = db.Int64From(vliMax.Int64)
				*vliMax = db.NullInt64{}
				saveMaxPrefixes(cmd.Context(), a, c, vli, proto, custMax)
				printf("DONE\n")
			} else {
				printf("No confirmation received, moving on...\n")
			}
		case custMax.Int64 == vliMax.Int64:
			if confirm("Equivalent max set on VLAN interface and customer, clear VLAN interface?") {
				*vliMax = db.NullInt64{}
				saveMaxPrefixes(cmd.Context(), a, c, vli, proto, custMax)
				printf("DONE\n")
			} else {
				printf("No confirmation received, moving on...\n")
			}
		case custMax.Int64 < vliMax.Int64:
			if confirm("VLAN interface has a value greater than the customer, copy to customer clear VLAN interface?") {
				*custMax = db.Int64From(vliMax.Int64)
				*vliMax = db.NullInt64{}
				saveMaxPrefixes(cmd.Context(), a, c, vli, proto, custMax)
				printf("DONE\n")
			} else {
				printf("No confirmation received, moving on...\n")
			}
		default:
			if confirm("VLAN interface has a LOWER value than the customer, clear VLAN interface?") {
				*vliMax = db.NullInt64{}
				saveMaxPrefixes(cmd.Context(), a, c, vli, proto, custMax)
				printf("DONE\n")
			} else {
				printf("No confirmation received, moving on...\n")
			}
		}
	})
	// the 7.1.0 tool prints the explanatory banner first
	c.PreRun = func(cmd *cobra.Command, args []string) {
		printf("In IXP Manager v7.1, we made some changes to how max prefixes is handled. In previous\nversions, a max prefixes setting on a VLAN interface only took effect if it was greater than\nthe global (as set on the customer) value.\nThis is not intuitive as we should allow the more specific setting on the VLAN interface, whether\nlower or higher than the global, take precedence.\nThis script will identify any settings on VLAN interfaces that are lower than the global setting,\nas these will start to take effect, and give you the option to clear the setting.\n")
	}
	return c
}

func appFromCmd(cmd *cobra.Command) *app.App {
	if a, ok := cmd.Context().Value(appKey{}).(*app.App); ok {
		return a
	}
	return nil
}

// saveMaxPrefixes persists the customer's global max prefixes and clears the
// VLAN interface override for the protocol being fixed.
func saveMaxPrefixes(ctx context.Context, a *app.App, c *models.Customer, vli *store.VlanInterfaceFull, proto int, custMax *db.NullInt64) {
	if a == nil {
		return
	}
	col, vcol := "maxprefixes", "ipv4maxbgpprefix"
	if proto == 6 {
		col, vcol = "maxprefixesv6", "ipv6maxbgpprefix"
	}
	_, _ = a.DB.ExecContext(ctx, "UPDATE cust SET "+col+" = ?, updated_at = NOW() WHERE id = ?", custMax, c.ID)
	_, _ = a.DB.ExecContext(ctx, "UPDATE vlaninterface SET "+vcol+" = NULL, updated_at = NOW() WHERE id = ?", vli.ID)
}

// ---------------------------------------------------------------------------
// update:reset-mysql-views / upgrade:cleanup-expunged-patch-panel-files
// ---------------------------------------------------------------------------

const mysqlViewsSQL = `-- Views and triggers used on the IXP Manager database
DROP VIEW IF EXISTS view_cust_current_active;
CREATE VIEW view_cust_current_active AS
	SELECT * FROM cust cu
	WHERE
		cu.datejoin  <= CURDATE()
	AND	(
			( cu.dateleave IS NULL )
		OR	( cu.dateleave < '1970-01-01' )
		OR	( cu.dateleave >= CURDATE() )
		)
	AND	(cu.status = 1 OR cu.status = 2);
DROP VIEW IF EXISTS view_vlaninterface_details_by_custid;
CREATE VIEW view_vlaninterface_details_by_custid AS
	SELECT
        	` + "`pi`.`id`" + ` AS ` + "`id`" + `,
		vi.custid,
		pi.virtualinterfaceid,
		pi.status,
		CONCAT(vi.name,vi.channelgroup) AS virtualinterfacename,
		vlan.number AS vlan,
		vlan.name AS vlanname,
		vlan.id AS vlanid,
		vli.id AS vlaninterfaceid,
		vli.ipv4enabled,
		vli.ipv4hostname,
		vli.ipv4canping,
		vli.ipv4monitorrcbgp,
		vli.ipv6enabled,
		vli.ipv6hostname,
		vli.ipv6canping,
		vli.ipv6monitorrcbgp,
		vli.as112client,
		vli.mcastenabled,
		vli.ipv4bgpmd5secret,
		vli.ipv6bgpmd5secret,
		vli.rsclient,
		vli.irrdbfilter,
		vli.busyhost,
		vli.notes,
		v4.address AS ipv4address,
		v6.address AS ipv6address
	FROM
		physicalinterface pi,
		virtualinterface vi,
		vlaninterface vli
	LEFT JOIN (ipv4address v4) ON vli.ipv4addressid = v4.id
	LEFT JOIN (ipv6address v6) ON vli.ipv6addressid = v6.id
	LEFT JOIN vlan ON vli.vlanid = vlan.id
	WHERE
		pi.virtualinterfaceid = vi.id
	AND	vli.virtualinterfaceid = vi.id;
DROP VIEW IF EXISTS view_switch_details_by_custid;
CREATE VIEW view_switch_details_by_custid AS
	SELECT
		vi.id AS id,
		vi.custid,
		CONCAT(vi.name,vi.channelgroup) AS virtualinterfacename,
		pi.virtualinterfaceid,
		pi.status,
		pi.speed,
		pi.duplex,
		pi.notes,
		sp.name AS switchport,
		sp.id AS switchportid,
		sp.ifName AS spifname,
		sw.name AS switch,
		sw.hostname AS switchhostname,
		sw.id AS switchid,
		sw.vendorid,
		sw.snmppasswd,
		sw.infrastructure,
		ca.name AS cabinet,
		ca.colocation AS colocabinet,
		lo.name AS locationname,
		lo.shortname AS locationshortname
	FROM
		virtualinterface vi,
		physicalinterface pi,
		switchport sp,
		switch sw,
		cabinet ca,
		location lo
	WHERE
		pi.virtualinterfaceid = vi.id
	AND	pi.switchportid = sp.id
	AND	sp.switchid = sw.id
	AND	sw.cabinetid = ca.id
	AND	ca.locationid = lo.id;
`

const bgpSessionsTriggerSQL = "DROP TRIGGER IF EXISTS `bgp_sessions_update`;\n" +
	"CREATE TRIGGER bgp_sessions_update AFTER INSERT ON `bgpsessiondata` FOR EACH ROW\n" +
	"BEGIN\n" +
	"    IF NOT EXISTS ( SELECT 1 FROM bgp_sessions WHERE srcipaddressid = NEW.srcipaddressid AND protocol = NEW.protocol AND dstipaddressid = NEW.dstipaddressid ) THEN\n" +
	"\t\t\tINSERT INTO bgp_sessions\n" +
	"                ( srcipaddressid, protocol, dstipaddressid, packetcount, last_seen, source )\n" +
	"\t\t\tVALUES\n" +
	"                ( NEW.srcipaddressid, NEW.protocol, NEW.dstipaddressid, NEW.packetcount, NOW(), NEW.source );\n" +
	"    ELSE\n" +
	"\t\t\tUPDATE bgp_sessions SET\n" +
	"\t\t\t\tlast_seen   = NOW(),\n" +
	"\t\t\t\tpacketcount = packetcount + NEW.packetcount\n" +
	"\t\t\tWHERE\n" +
	"\t\t\t\tsrcipaddressid = NEW.srcipaddressid AND protocol = NEW.protocol AND dstipaddressid = NEW.dstipaddressid;\n" +
	"    END IF;\n" +
	"    IF NOT EXISTS ( SELECT 1 FROM bgp_sessions WHERE dstipaddressid = NEW.srcipaddressid AND protocol = NEW.protocol AND srcipaddressid = NEW.dstipaddressid ) THEN\n" +
	"\t\t\tINSERT INTO bgp_sessions\n" +
	"                ( srcipaddressid, protocol, dstipaddressid, packetcount, last_seen, source )\n" +
	"\t\t\tVALUES\n" +
	"                ( NEW.dstipaddressid, NEW.protocol, NEW.srcipaddressid, NEW.packetcount, NOW(), NEW.source );\n" +
	"    ELSE\n" +
	"\t\t\tUPDATE bgp_sessions SET\n" +
	"\t\t\t\tlast_seen   = NOW(),\n" +
	"\t\t\t\tpacketcount = packetcount + NEW.packetcount\n" +
	"\t\t\tWHERE\n" +
	"\t\t\t\tdstipaddressid = NEW.srcipaddressid AND protocol = NEW.protocol AND srcipaddressid = NEW.dstipaddressid;\n" +
	"    END IF;\n" +
	"END\n"

func updateResetMysqlViews(f AppFactory) *cobra.Command {
	return newCmd(f, "update:reset-mysql-views", "Reset MySQL views (idempotent and should be run after each upgrade)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		// statement-by-statement (the DSN does not enable multi-statements)
		for _, part := range strings.Split(mysqlViewsSQL, ";") {
			if sqlBody(part) == "" {
				continue
			}
			if _, err := a.DB.ExecContext(cmd.Context(), part); err != nil {
				return fmt.Errorf("%v:\n%s", err, sqlBody(part))
			}
		}
		if _, err := a.DB.ExecContext(cmd.Context(), "DROP TRIGGER IF EXISTS `bgp_sessions_update`"); err != nil {
			return err
		}
		if _, err := a.DB.ExecContext(cmd.Context(), strings.TrimPrefix(bgpSessionsTriggerSQL, "DROP TRIGGER IF EXISTS `bgp_sessions_update`;\n")); err != nil {
			return err
		}
		printf("Views and triggers reset.\n")
		return nil
	}, nil)
}

func upgradeCleanupExpungedPatchPanelFiles(f AppFactory) *cobra.Command {
	return newCmd(f, "upgrade:cleanup-expunged-patch-panel-files", "This command attempts to cleanup patch panel files where expunging has failed. A dry run mode is available which will identify and", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		dry, _ := cmd.Flags().GetBool("dry-run")
		base := filepath.Join(a.BaseDir, "storage", "files", "ppp")
		if st, err := os.Stat(base); err != nil || !st.IsDir() {
			printf("Directory does not yet exist - %s\n", base)
			return nil
		}
		reShard := regexp.MustCompile(`^[a-f0-9]$`)
		shards1, _ := os.ReadDir(base)
		for _, s1 := range shards1 {
			if !s1.IsDir() || !reShard.MatchString(s1.Name()) {
				if verbose(cmd) {
					printf("SKIP %s - doesn't match shard format\n", s1.Name())
				}
				continue
			}
			shards2, _ := os.ReadDir(filepath.Join(base, s1.Name()))
			for _, s2 := range shards2 {
				if !s2.IsDir() || !reShard.MatchString(s2.Name()) {
					continue
				}
				files, _ := os.ReadDir(filepath.Join(base, s1.Name(), s2.Name()))
				for _, fl := range files {
					name := fl.Name()
					path := filepath.Join(base, s1.Name(), s2.Name(), name)
					if !reHex64.MatchString(name) {
						if verbose(cmd) {
							printf("SKIP %s - patch panel filenames are strictly 64 hex digits\n", path)
						}
						continue
					}
					if s1.Name() != name[:1] || s2.Name() != name[1:2] {
						if verbose(cmd) {
							printf("SKIP %s - patch panel files directory sharding doesn't match filename\n", path)
						}
						continue
					}
					var n int
					_ = a.DB.GetContext(cmd.Context(), &n, "SELECT (SELECT COUNT(*) FROM patch_panel_port_file WHERE storage_location = ?) + (SELECT COUNT(*) FROM patch_panel_port_history_file WHERE storage_location = ?)", name, name)
					if n > 0 {
						if verbose(cmd) {
							printf("SKIP %s - is a patch panel port file\n", path)
						}
						continue
					}
					if dry {
						printf("remove file: %s\n", path)
						continue
					}
					if err := os.Remove(path); err != nil {
						printf("Failed to remove %s\n", path)
					} else {
						printf("Removed %s\n", path)
					}
				}
			}
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("dry-run", false, "Run without deleting files, just show actions that will be taken.")
	})
}

// ---------------------------------------------------------------------------
// vagrant:* (development tools)
// ---------------------------------------------------------------------------

func vagrantGenerateBirdseyeConfigurations(f AppFactory) *cobra.Command {
	return newCmd(f, "vagrant:generate-birdseye-configurations", "Vagrant development tool - generate birdseye configurations for all routers", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		dir, _ := cmd.Flags().GetString("directory")
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			printf("Directory path %s is not writable\n", dir)
			return exitError{1}
		}
		routers, err := a.Store.Routing.RoutersAll(cmd.Context())
		if err != nil {
			return err
		}
		for _, rt := range routers {
			content := fmt.Sprintf("#\n# Bird's Eye - Vagrant generated configuration\nBIRDC=\"/usr/bin/sudo /srv/birdseye/bin/birdc -2 -s /var/run/bird/bird-%s.ctl\"\nCACHE_DRIVER=array\nMAX_ROUTES=100000\n", rt.Handle)
			if err := os.WriteFile(filepath.Join(dir, "birdseye-"+rt.Handle+".env"), []byte(content), 0o644); err != nil {
				return err
			}
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("directory", "/srv/birdseye", "Output directory")
	})
}

func vagrantGenerateClientRouterConfigurations(f AppFactory) *cobra.Command {
	return newCmd(f, "vagrant:generate-client-router-configurations", "Vagrant development tool - generate client router configurations", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		dir, _ := cmd.Flags().GetString("directory")
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			printf("Directory path %s is not writable\n", dir)
			return exitError{1}
		}
		ctx := cmd.Context()
		routers, err := a.Store.Routing.RoutersAll(ctx)
		if err != nil {
			return err
		}
		connected, err := a.Store.Customers.GetConnected(ctx, false)
		if err != nil {
			return err
		}
		var confNames []string
		for _, cc := range connected {
			c := &cc.Customer
			if c.Autsys.Int64 == 112 || c.Autsys.Int64 == 65500 || c.Autsys.Int64 == 65501 {
				continue
			}
			for _, vi := range cc.VirtualInterfaces {
				for i := range vi.VlanInterfaces {
					vli := &vi.VlanInterfaces[i]
					if !vli.RSClient.Bool || vli.VlanID.Int64 < 1 || vli.VlanID.Int64 > 2 || vli.Vlan == nil {
						continue
					}
					printf("Generating route server client for %s / %s\n", c.Name.String, vli.Vlan.Name.String)
					short := ""
					if vli.Vlan.Infrastructure != nil {
						short = strings.ToLower(vli.Vlan.Infrastructure.Shortname.String)
					}
					confName := fmt.Sprintf("as%d-%s%d", c.Autsys.Int64, short, vli.ID)
					confNames = append(confNames, confName)
					if err := os.WriteFile(filepath.Join(dir, confName+".conf"), []byte(vagrantClientConfig(ctx, a, vli, c, routers)), 0o644); err != nil {
						return err
					}
				}
			}
		}
		var script strings.Builder
		script.WriteString("#! /usr/bin/env bash\n#\nmkdir -p " + dir + "\nchown -R vagrant: " + dir + "\nmkdir -p /var/log/bird\nmkdir -p /var/run/bird\nphp /vagrant/artisan vagrant:generate-client-router-configurations\n")
		for _, cn := range confNames {
			fmt.Fprintf(&script, "# are we running or do we need to be started?\n/usr/sbin/birdc -s /var/run/bird/%s.ctl show memory &>/dev/null\nif [[ $? -ne 0 ]]; then\n    /usr/sbin/bird -c %s/%s.conf -s /var/run/bird/%s.ctl  &>/dev/null\nelse\n    /usr/sbin/birdc -s /var/run/bird/%s.ctl configure  &>/dev/null\nfi\n", cn, dir, cn, cn, cn)
		}
		return os.WriteFile(filepath.Join(dir, "start-reload-clients.sh"), []byte(script.String()), 0o755)
	}, func(c *cobra.Command) {
		c.Flags().String("directory", "/srv/clients", "Output directory")
	})
}

// vagrantClientConfig renders resources/views/vagrant/router-client.foil.php.
func vagrantClientConfig(ctx context.Context, a *app.App, vli *store.VlanInterfaceFull, c *models.Customer, routers []models.Router) string {
	var b strings.Builder
	confName := fmt.Sprintf("as%d-vli%d", c.Autsys.Int64, vli.ID)
	w := func(format string, x ...any) { fmt.Fprintf(&b, format+"\n", x...) }
	w("# standardise time formats:")
	w("timeformat base         iso long;")
	w("timeformat log          iso long;")
	w("timeformat protocol     iso long;")
	w("timeformat route        iso long;")
	w("log \"/var/log/bird/%s.log\" all;", confName)
	w("log syslog all;")
	w("router id %s;", vli.IPv4Address.Address)
	w("ipv4 table master4;")
	w("ipv6 table master6;")
	w("protocol device { }")
	for _, proto := range []int{4, 6} {
		if proto == 6 && !vli.IPv6Enabled.Bool {
			break
		}
		w("protocol static static_bgp%d {", proto)
		w("    ipv%d;", proto)
		var prefixes []string
		_ = a.DB.SelectContext(ctx, &prefixes, "SELECT prefix FROM irrdb_prefix WHERE customer_id = ? AND protocol = ? ORDER BY prefix", c.ID, proto)
		for _, p := range prefixes {
			w("    route %s reject;", p)
		}
		w("}")
		for _, rt := range routers {
			if rt.Protocol != int64(proto) || rt.VlanID != vli.VlanID.Int64 {
				continue
			}
			if rt.Type == models.RouterTypeRouteServer && !vli.RSClient.Bool {
				continue
			}
			if rt.Type == models.RouterTypeAS112 && !vli.AS112Client.Bool {
				continue
			}
			local := vli.IPv4Address.Address
			if proto == 6 {
				local = vli.IPv6Address.Address
			}
			w("# %s", rt.Name)
			w("protocol bgp %s {", strings.ReplaceAll(rt.Handle, "-", "_"))
			w("    local %s as %d;", local, c.Autsys.Int64)
			w("    neighbor %s as %d;", rt.PeeringIP, rt.ASN.Int64)
			w("    source address %s;", local)
			w("    strict bind yes;")
			w("    multihop;")
			if !rt.SkipMD5 && vli.IPv4Bgpmd5secret.String != "" {
				w("    password \"%s\";", vli.IPv4Bgpmd5secret.String)
			}
			w("    ipv%d {", proto)
			w("        import all;")
			w("        export where proto = \"static_bgp%d\";", proto)
			w("    };")
			w("}")
		}
	}
	return b.String()
}

// sqlBody strips comment lines from a SQL statement (for the emptiness check).
func sqlBody(stmt string) string {
	var b strings.Builder
	for _, l := range strings.Split(stmt, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "--") {
			b.WriteString(l)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func addrOrDash(a *models.IPv4Address) string {
	if a == nil {
		return "-"
	}
	return a.Address.String
}

func addr6OrDash(a *models.IPv6Address) string {
	if a == nil {
		return "-"
	}
	return a.Address.String
}
