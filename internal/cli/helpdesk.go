package cli

import (
	"github.com/spf13/cobra"

	"ixpm/internal/app"
)

// helpdeskUpdateOrganisations implements helpdesk:update-organisations.
func helpdeskUpdateOrganisations(f AppFactory) *cobra.Command {
	return newCmd(f, "helpdesk:update-organisations", "Update the organisation/contacts records on the helpdesk", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		h := a.Helpdesk()
		if h.Name() == "none" {
			errorf("No helpdesk provider defined (HELPDESK_BACKEND). Configure the Zendesk backend in .env: HELPDESK_ZENDESK_SUBDOMAIN / HELPDESK_ZENDESK_TOKEN / HELPDESK_ZENDESK_EMAIL.\n")
			return Exit(255)
		}
		custs, err := a.Store.Customers.TraffickingCurrent(cmd.Context())
		if err != nil {
			return err
		}
		totals := app.HelpdeskSyncResult{}
		for i := range custs {
			res, err := a.SyncHelpdesk(cmd.Context(), h, &custs[i])
			totals.OrganisationsCreated += res.OrganisationsCreated
			totals.OrganisationsUpdated += res.OrganisationsUpdated
			totals.UsersCreated += res.UsersCreated
			totals.UsersUpdated += res.UsersUpdated
			totals.Errors += res.Errors
			for _, m := range res.Messages {
				warn("%s\n", m)
			}
			if err != nil {
				warn("continuing to next customer...\n")
			}
		}
		printf("Helpdesk (%s) sync complete: %d organisations created, %d updated; %d users created, %d updated; %d errors\n",
			h.Name(), totals.OrganisationsCreated, totals.OrganisationsUpdated, totals.UsersCreated, totals.UsersUpdated, totals.Errors)
		return nil
	}, nil)
}
