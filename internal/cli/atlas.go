package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/ripeatlas"
	"ixpm/internal/store"
)

func atlasRunner(a *app.App) *ripeatlas.Runner {
	return &ripeatlas.Runner{API: ripeatlas.NewAPI(a.Config.IXPAPI.AtlasMeasurementKey), St: a.Store}
}

func resolveCustomerArg(ctx context.Context, a *app.App, term string) []models.Customer {
	if term == "" {
		c, _ := a.Store.Customers.CurrentActive(ctx, store.CurrentActiveOptions{})
		return c
	}
	if c := resolveCustomer(ctx, a, term); c != nil {
		return []models.Customer{*c}
	}
	return nil
}

func atlasUpdateProbes(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:update-probes [CUSTOMER]", "Update the Ripe Atlas probes for all customers (or a given customer by ASN/ID/shortname)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		term := ""
		if len(args) > 0 {
			term = args[0]
		}
		a, err := get()
		if err != nil {
			return err
		}
		if a.Config.IXPAPI.AtlasMeasurementKey == "" {
			errorf("ATLAS_MEASUREMENT_KEY is not configured\n")
			return Exit(1)
		}
		custs := resolveCustomerArg(cmd.Context(), a, term)
		if term != "" && len(custs) == 0 {
			errorf("Could not find a customer matching asn/id/shortname: %s\n", term)
			return Exit(1)
		}
		r := atlasRunner(a)
		banner(cmd, "PROBES UPDATE")
		for i := range custs {
			if err := r.UpdateProbes(cmd.Context(), &custs[i]); err != nil {
				errorf("%v\n", err)
			}
		}
		banner(cmd, "PROBES UPDATE STOP")
		return nil
	}, nil)
}

func atlasCreateMeasurements(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:create-measurements", "Process new end user requests and queue measurements", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		runs, _ := a.Store.Atlas.OpenRuns(cmd.Context(), false)
		banner(cmd, "CREATE MEASUREMENTS")
		for i := range runs {
			if err := atlasRunner(a).CreateMeasurements(cmd.Context(), &runs[i]); err != nil {
				errorf("%v\n", err)
			}
		}
		banner(cmd, "CREATE MEASUREMENTS STOP")
		return nil
	}, nil)
}

func atlasRunMeasurements(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:run-measurements", "Run queued measurements", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		banner(cmd, "RUN MEASUREMENTS")
		runs, _ := a.Store.Atlas.OpenRuns(cmd.Context(), true)
		for i := range runs {
			_ = atlasRunner(a).RunMeasurements(cmd.Context(), &runs[i])
		}
		banner(cmd, "RUN MEASUREMENTS STOP")
		return nil
	}, nil)
}

func atlasUpdateMeasurements(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:update-measurements", "Update any pending atlas measurements", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		banner(cmd, "UPDATE MEASUREMENTS")
		if err := atlasRunner(a).UpdateMeasurements(cmd.Context()); err != nil {
			return err
		}
		banner(cmd, "UPDATE MEASUREMENTS STOP")
		return nil
	}, nil)
}

func atlasCompleteRequests(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:complete-requests", "Mark requests complete if all measurements are complete", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		banner(cmd, "COMPLETE REQUESTS")
		if err := atlasRunner(a).CompleteRequests(cmd.Context()); err != nil {
			return err
		}
		banner(cmd, "COMPLETE REQUESTS STOP")
		return nil
	}, nil)
}

func atlasStopAll(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:stop-all-measurements", "Stops all outstanding measurements for the API key in use", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		banner(cmd, "STOP MEASUREMENTS")
		n, err := atlasRunner(a).StopAll(cmd.Context())
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		printf("%d measurements stopped\n", n)
		banner(cmd, "STOP MEASUREMENTS STOP")
		return nil
	}, nil)
}

func atlasScheduleRun(f AppFactory) *cobra.Command {
	return newCmd(f, "ripe-atlas:schedule", "Schedule a new RIPE Atlas run for a VLAN/protocol (creates an atlas_runs row)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		vlan, _ := cmd.Flags().GetInt64("vlan")
		proto, _ := cmd.Flags().GetInt("protocol")
		if vlan == 0 || (proto != 4 && proto != 6) {
			errorf("--vlan and --protocol (4|6) are required\n")
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		run := &models.AtlasRun{VlanID: db.Int64From(vlan), Protocol: db.Int64From(int64(proto)), ScheduledAt: db.NullTime{Time: db.Now(), Valid: true}}
		if err := a.Store.Atlas.CreateRun(cmd.Context(), run); err != nil {
			return err
		}
		printf("Scheduled run #%d for VLAN %d IPv%d\n", run.ID, vlan, proto)
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Int64("vlan", 0, "VLAN id")
		c.Flags().Int("protocol", 4, "Protocol (4 or 6)")
	})
}

func banner(cmd *cobra.Command, text string) {
	if v, _ := cmd.Flags().GetCount("verbose"); v > 0 {
		printf("---- %s ----\n", strings.ReplaceAll(text, " ", "  "))
	}
}

var _ = fmt.Sprintf
