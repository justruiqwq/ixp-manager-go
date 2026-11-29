// Package cli implements the artisan-equivalent commands (IXP\Console\Commands).
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/config"
)

// AppFactory builds an App (lazily, only when a command needs the DB).
type AppFactory func(cmd *cobra.Command) (*app.App, error)

// Register adds every command to root.
func Register(root *cobra.Command, factory AppFactory) {
	add(root, factory, customerFind, userFind, userCreate, userSetPassword, userResetPasswordLockout, userReset2FALockout)
	add(root, factory, routerGenerateConfiguration, routerResetAllUpdateTimestamps, routerFilteredPrefixes)
	add(root, factory, updateInManrs, updateInPeeringDB)
	add(root, factory, utilsClearTaskHistory, utilsExpungeAPIKeys, utilsExpungeLogs, utilsExpungeAppPasswordsAndLogs, utilsOUIUpdate, utilsASNUpdate, utilsSMTPMailTest, utilsJSONSchemaPost)
	add(root, factory, grapherUploadStatsToDB, grapherUploadPIStatsToDB, grapherPruneDailyP2p, grapherGenerateConfiguration)
	add(root, factory, contactExportGroup, auditPortSpeeds, peeringDBAsnLookup, setupWizard)
	add(root, factory, irrdbUpdateASNDB, irrdbUpdatePrefixDB)
	add(root, factory, l2addressesPopulate)
	add(root, factory, validatorRun)
	add(root, factory, scheduleRun, switchSNMPPoll, switchReindexIfIndex, rirGenerateObject)
	add(root, factory, helpdeskUpdateOrganisations)
	add(root, factory, mailingListGetSubscribers, mailingListInit, mailingListSyncScript, grapherEmailPortUtilisations, grapherEmailPortsWithCounts, grapherEmailTrafficDeltas, grapherUploadDailyP2p, customerUpdateGlobalMaxPrefixes, updateMaxPrefixes710, updateResetMysqlViews, upgradeCleanupExpungedPatchPanelFiles, vagrantGenerateBirdseyeConfigurations, vagrantGenerateClientRouterConfigurations)
	add(root, factory, atlasUpdateProbes, atlasCreateMeasurements, atlasRunMeasurements, atlasUpdateMeasurements, atlasCompleteRequests, atlasStopAll, atlasScheduleRun)
	registerInProcessImplementations()
}

// add attaches commands with the app factory.
func add(root *cobra.Command, f AppFactory, cmds ...func(f AppFactory) *cobra.Command) {
	for _, c := range cmds {
		root.AddCommand(c(f))
	}
}

// out / errOut are swappable for tests.
var (
	out    io.Writer = os.Stdout
	errOut io.Writer = os.Stderr
)

// printf writes to stdout.
func printf(format string, a ...any) { fmt.Fprintf(out, format, a...) }

// errorf writes "error" style output to stderr.
func errorf(format string, a ...any) { fmt.Fprintf(errOut, format, a...) }

// table prints aligned columns like Laravel's $this->table().
func table(headers []string, rows [][]string) {
	w := tabwriter.NewWriter(out, 4, 8, 2, ' ', 0)
	// Laravel prints headers, a separator line, then rows.
	fmt.Fprintln(w, strings.Join(headers, "\t"))
	fmt.Fprintln(w, strings.Repeat("-", 20)+"\t"+strings.Repeat("-", 20))
	for _, r := range rows {
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	w.Flush()
}

// exitErrorf prints and returns a cobra exit error with the given code.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// Exit returns an error that causes the given process exit code.
func Exit(code int) error { return exitError{code: code} }

// registerInProcessImplementations exposes the artisan commands the
// scheduler invokes directly (no subprocess).
func registerInProcessImplementations() {
	ctx := context.Background()
	registerInProcess("utils:expunge-logs", func(_ context.Context, a *app.App, _ []string) error {
		_, err := a.DB.ExecContext(ctx, "DELETE FROM user_logins WHERE at < ?", time.Now().AddDate(0, -6, 0))
		return err
	})
	registerInProcess("utils:expunge-api-keys", func(_ context.Context, a *app.App, _ []string) error {
		_, err := a.Store.ApiKeys.ExpungeOlderThan(ctx, time.Now().AddDate(0, 0, -28))
		return err
	})
	registerInProcess("utils:expunge-app-passwords-and-logs", func(_ context.Context, a *app.App, _ []string) error {
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM app_passwords_last_logins WHERE last_seen_at < ?", time.Now().AddDate(0, 0, -a.Config.IXPFe.AppPasswords.HistoryRetentionDays)); err != nil {
			return err
		}
		_, err := a.DB.ExecContext(ctx, "DELETE FROM app_passwords WHERE expires < ?", time.Now().AddDate(0, 0, -28))
		return err
	})
	registerInProcess("grapher:prune-daily-p2p", func(_ context.Context, a *app.App, args []string) error {
		days := 0
		for _, x := range args {
			if strings.HasPrefix(x, "--days=") {
				days, _ = strconv.Atoi(strings.TrimPrefix(x, "--days="))
			}
		}
		if days <= 0 {
			return fmt.Errorf("Please specify if you want to delete --all records or those from more than --days=x ago")
		}
		_, err := a.Store.Traffic.PruneP2pDaily(ctx, time.Now().AddDate(0, 0, -days))
		return err
	})
	registerInProcess("switch:snmp-poll", func(c context.Context, a *app.App, args []string) error {
		return switchSNMPPollRun(c, a, args)
	})
	registerInProcess("utils:oui-update", func(_ context.Context, a *app.App, _ []string) error {
		return utilsOUIUpdateRun(a)
	})
	registerInProcess("utils:asn-update", func(_ context.Context, a *app.App, _ []string) error {
		return utilsASNUpdateRun(a)
	})
	registerInProcess("grapher:upload-stats-to-db", func(c context.Context, a *app.App, _ []string) error {
		return uploadStats(c, a, false)
	})
	registerInProcess("grapher:upload-pi-stats-to-db", func(c context.Context, a *app.App, _ []string) error {
		return uploadStats(c, a, true)
	})
	registerInProcess("irrdb:update-asn-db", func(c context.Context, a *app.App, _ []string) error {
		return irrdbUpdateAll(c, a, "asn")
	})
	registerInProcess("irrdb:update-prefix-db", func(c context.Context, a *app.App, _ []string) error {
		return irrdbUpdateAll(c, a, "prefix")
	})
	registerInProcess("ixp-manager:update-in-manrs", func(c context.Context, a *app.App, _ []string) error {
		return updateMembershipFromURL(c, a, "in_manrs", "https://observatory.manrs.org/api/v2/asns", func(doc map[string]any) []int64 {
			out, _ := doc["asns"].([]any)
			var asns []int64
			for _, v := range out {
				if f, ok := v.(float64); ok {
					asns = append(asns, int64(f))
				}
			}
			return asns
		})
	})
	registerInProcess("ixp-manager:update-in-peeringdb", func(c context.Context, a *app.App, _ []string) error {
		return updateMembershipFromURL(c, a, "in_peeringdb", strings.TrimRight(a.Config.IXPAPI.PeeringDB.URL, "/")+"/net.json?fields=asn", func(doc map[string]any) []int64 {
			data, _ := doc["data"].([]any)
			var asns []int64
			for _, v := range data {
				if m, ok := v.(map[string]any); ok {
					if f, ok := m["asn"].(float64); ok {
						asns = append(asns, int64(f))
					}
				}
			}
			return asns
		})
	})
}

// updateMembershipFromURL fetches a JSON document and applies the customer
// flag update (ixp-manager:update-in-* commands).
func updateMembershipFromURL(ctx context.Context, a *app.App, col, url string, extract func(map[string]any) []int64) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("User-Agent", "IXP-Manager/"+config.ApplicationVersion)
	req.Header.Set("Accept", "application/json")
	if col == "in_peeringdb" && a.Config.IXPAPI.PeeringDB.APIKey != "" {
		req.Header.Set("Authorization", "Api-Key "+a.Config.IXPAPI.PeeringDB.APIKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return err
	}
	_, _, _, err = a.Store.Customers.UpdateMembershipFlags(ctx, col, extract(doc))
	return err
}

// Silence the cobra "Error:" prefix for exit-only errors.
func init() {
	cobra.EnableCommandSorting = true
}
