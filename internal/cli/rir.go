package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/services/rir"
)

// rirGenerateObject implements rir:generate-object {object}.
func rirGenerateObject(f AppFactory) *cobra.Command {
	return newCmd(f, "rir:generate-object OBJECT", "This command will generate and display a RIR object (and optionally send by email/post to RIPE)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("object template required")
		}
		sendEmail, _ := cmd.Flags().GetBool("send-email")
		updateRipe, _ := cmd.Flags().GetBool("update-ripe-db")
		force, _ := cmd.Flags().GetBool("force")
		to, _ := cmd.Flags().GetString("to")
		from, _ := cmd.Flags().GetString("from")
		if sendEmail && updateRipe {
			errorf("Cannot update RIPE database and send email at the same time.\n")
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		gen, err := rir.New(a.Store, args[0], a.Config.IXPAPI.RIR.Password)
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		obj, err := gen.Generate(ctx, false)
		if err != nil {
			return err
		}
		// Cache comparison (upstream stores the last generated object forever).
		cacheKey := "rir-object-" + gen.Template
		cached, _ := os.ReadFile(filepath.Join(os.TempDir(), cacheKey))
		changed := strings.TrimSpace(string(cached)) != strings.TrimSpace(obj)
		if !changed && !force {
			warn("Generated RIR object is identical to cached version, use --force to update anyway.\n")
		}
		switch {
		case sendEmail && (changed || force):
			if to == "" {
				to = a.Config.IXPAPI.RIR.EmailTo
			}
			if to == "" {
				errorf("Please specify the TO email address\n")
				return Exit(1)
			}
			if from == "" {
				from = a.Config.IXPAPI.RIR.EmailFrom
			}
			if from == "" {
				from = a.Config.Identity.Email
			}
			if err := a.Mailer().Raw(to, from, fmt.Sprintf("Changes to %s via IXP Manager", gen.Template), obj); err != nil {
				errorf("Could not send email: %v\n", err)
				return Exit(1)
			}
			printf("Email sent.\n")
		case updateRipe && (changed || force):
			j, err := gen.GenerateJson(ctx)
			if err != nil {
				return err
			}
			if err := rir.UpdateRipeDb(ctx, j, a.Config.IXPAPI.RIR.RipeAPIKey, "", func(m string, _ ...any) { warn("%s\n", m) }); err != nil {
				errorf("%v\n", err)
				return Exit(1)
			}
			printf("RIPE DB Updated\n")
		case !sendEmail && !updateRipe:
			printf("%s", obj)
		}
		if changed {
			_ = os.WriteFile(filepath.Join(os.TempDir(), cacheKey), []byte(obj), 0o600)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("send-email", false, "Rather than printing to screen, sends an email for updating a RIR automatically")
		c.Flags().Bool("update-ripe-db", false, "Update the RIPE database with the generated object, using the RIPE REST API")
		c.Flags().Bool("force", false, "Send email/update RIPE even if the generated object matches the cached version")
		c.Flags().String("to", "", "The email address to send the object to (if not specified then uses IXP_API_RIR_EMAIL_TO)")
		c.Flags().String("from", "", "The email address from which the email is sent (if not specified, tries IXP_API_RIR_EMAIL_FROM and then defaults to IDENTITY_EMAIL)")
	})
}
