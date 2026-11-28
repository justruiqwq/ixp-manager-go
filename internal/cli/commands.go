package cli

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/auth"
	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/netutil"
	"ixpm/internal/services/grapher"
	"ixpm/internal/services/irrdb"
	"ixpm/internal/store"
)

// runFn is a command body with the app resolved on demand.
type runFn func(cmd *cobra.Command, args []string, getApp func() (*app.App, error)) error

func newCmd(f AppFactory, use, short string, run runFn, flags func(*cobra.Command)) *cobra.Command {
	c := &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			var cached *app.App
			getApp := func() (*app.App, error) {
				if cached != nil {
					return cached, nil
				}
				a, err := f(cmd)
				if err != nil {
					return nil, err
				}
				cached = a
				cmd.SetContext(context.WithValue(cmd.Context(), appKey{}, a))
				return a, nil
			}
			err := run(cmd, args, getApp)
			if ee, ok := err.(exitError); ok {
				os.Exit(ee.code)
			}
			return err
		},
	}
	if flags != nil {
		flags(c)
	}
	// Artisan-style verbosity flags on every command.
	if c.Flags().Lookup("verbose") == nil {
		c.Flags().CountP("verbose", "v", "Increase output verbosity")
	}
	if c.Flags().Lookup("quiet") == nil {
		c.Flags().BoolP("quiet", "q", false, "Quiet mode: suppress output")
	}
	return c
}

type appKey struct{}

// appFrom returns the app already resolved for this command (or resolves it).
func appFrom(cmd *cobra.Command, getApp func() (*app.App, error)) (*app.App, error) { return getApp() }

// ---------------------------------------------------------------------------
// customer:find
// ---------------------------------------------------------------------------

func customerFind(f AppFactory) *cobra.Command {
	return newCmd(f, "customer:find SEARCH", "Command to find and print customer(s) details via the ASN or Name.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing search term")
		}
		a, err := get()
		if err != nil {
			return err
		}
		custs, err := a.Store.Customers.SearchByNameOrASN(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		rows := [][]string{}
		for _, c := range custs {
			rows = append(rows, []string{fmt.Sprint(c.ID), c.Name.String, fmt.Sprint(c.ASN())})
		}
		table([]string{"ID", "Name", "ASN"}, rows)
		return nil
	}, nil)
}

// ---------------------------------------------------------------------------
// user:find / user:create / user:set-password / lockout resets
// ---------------------------------------------------------------------------

func userFind(f AppFactory) *cobra.Command {
	return newCmd(f, "user:find SEARCH", "Find and print user details.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing search term")
		}
		a, err := get()
		if err != nil {
			return err
		}
		us, err := a.Store.Users.Search(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		rows := [][]string{}
		for _, u := range us {
			rows = append(rows, []string{fmt.Sprint(u.ID), u.Name.String, u.Username.String, u.Email.String, strings.ReplaceAll(u.Customers.String, "\n", ", "), strings.ReplaceAll(u.Privs.String, "\n", ", ")})
		}
		table([]string{"ID", "Name", "Username", "Email", "Customers", "Privs"}, rows)
		return nil
	}, nil)
}

func userCreate(f AppFactory) *cobra.Command {
	return newCmd(f, "user:create", "Create a new user.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		email, _ := cmd.Flags().GetString("email")
		name, _ := cmd.Flags().GetString("name")
		username, _ := cmd.Flags().GetString("username")
		mobile, _ := cmd.Flags().GetString("mobile")
		custid, _ := cmd.Flags().GetInt64("custid")
		priv, _ := cmd.Flags().GetInt64("priv")
		password, _ := cmd.Flags().GetString("password")
		sendWelcome, _ := cmd.Flags().GetBool("send-welcome-email")
		rd := func(prompt string, def string) string {
			fmt.Print(prompt)
			if def != "" {
				fmt.Printf(" [%s]", def)
			}
			fmt.Print(": ")
			sc := bufio.NewReader(os.Stdin)
			line, _ := sc.ReadString('\n')
			line = strings.TrimSpace(line)
			if line == "" {
				return def
			}
			return line
		}
		// Validate / prompt for each option.
		check := func(label, val string, ok func(string) []string) (string, error) {
			for {
				msgs := ok(val)
				if len(msgs) == 0 {
					return val, nil
				}
				if !isTerminal() {
					errorf("%s\n", msgs[0])
					return "", Exit(255)
				}
				errorf("%s\n", msgs[0])
				val = rd(label, val)
			}
		}
		var err2 error
		email, err2 = check("User's email", email, func(v string) []string {
			var m []string
			if !strings.Contains(v, "@") {
				m = append(m, "The email must be a valid email address.")
			} else if ok, _ := a.Store.Users.EmailExists(cmd.Context(), v); ok {
				m = append(m, "The email has already been taken.")
			}
			return m
		})
		if err2 != nil {
			return err2
		}
		name, err2 = check("User's name", name, func(v string) []string {
			if len(v) == 0 || len(v) > 255 {
				return []string{"The name must be between 1 and 255 characters."}
			}
			return nil
		})
		if err2 != nil {
			return err2
		}
		username, err2 = check("User's username", username, func(v string) []string {
			v = strings.ToLower(v)
			if !regexp.MustCompile(`^[a-z0-9\-_\.]{3,255}$`).MatchString(v) {
				return []string{`The username must be 3-255 characters of a-z0-9 - _ .`}
			}
			if ok, _ := a.Store.Users.UsernameExists(cmd.Context(), v, 0); ok {
				return []string{"The username has already been taken."}
			}
			return nil
		})
		if err2 != nil {
			return err2
		}
		username = strings.ToLower(username)
		mobile, err2 = check("User's mobile number (optional)", mobile, func(v string) []string {
			if v == "" {
				return nil
			}
			if !regexp.MustCompile(`^\+?[\p{N}\s\-\(\)\.]{7,25}$`).MatchString(v) {
				return []string{"The mobile number is invalid."}
			}
			return nil
		})
		if err2 != nil {
			return err2
		}
		for custid == 0 {
			search := rd("Search Customer by ASN or Name", "")
			custs, _ := a.Store.Customers.SearchByNameOrASN(cmd.Context(), search)
			rows := [][]string{}
			for _, c := range custs {
				rows = append(rows, []string{fmt.Sprint(c.ID), c.Name.String, fmt.Sprint(c.ASN())})
			}
			table([]string{"ID", "Name", "ASN"}, rows)
			if len(custs) == 1 {
				custid = custs[0].ID
				break
			}
			id := rd("Customer ID", "")
			custid, _ = strconv.ParseInt(id, 10, 64)
		}
		if _, err := a.Store.Customers.GetByID(cmd.Context(), custid); err != nil {
			errorf("The selected customer is invalid.\n")
			return Exit(255)
		}
		for priv == 0 {
			p := rd("User's privilege [ 1 => member, read only; 2 => member, read/write; 3 => super admin (careful!!)]", "1")
			priv, _ = strconv.ParseInt(p, 10, 64)
			if priv < 1 || priv > 3 {
				errorf("Privilege must be 1, 2 or 3.\n")
				priv = 0
			}
		}
		for password == "" {
			fmt.Print("Enter password: ")
			b, _ := readPassword()
			password = string(b)
			if password == "" {
				password = auth.GeneratePassword(a.Config.Password, 0)
				printf("Generated password: %s\n", password)
				break
			}
		}
		if err := auth.CheckPasswordPolicy(a.Config.Password, password); err != nil {
			errorf("%v\n", err)
			return Exit(255)
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		u := &models.User{
			CustID: db.Int64From(custid), Name: db.NullStringFrom(name), Username: db.NullStringFrom(username), Email: db.NullStringFrom(strings.ToLower(email)),
			AuthorisedMobile: db.StringOrNull(mobile), Password: db.NullStringFrom(hash), Creator: db.NullStringFrom("artisan"),
			Disabled: db.Int64From(0), ExtraAttributes: models.JSON{}, Prefs: models.JSON{},
		}
		if err := a.Store.Users.Create(cmd.Context(), u); err != nil {
			return err
		}
		if _, err := a.Store.Users.AddMembership(cmd.Context(), u.ID, custid, priv, models.JSON{"created_by": map[string]any{"type": "artisan", "user_id": u.ID}}); err != nil {
			return err
		}
		printf("User created.\n")
		if sendWelcome {
			printf("(welcome email delivery requires the mailer; configured via MAIL_*)\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("email", "", "User's email")
		c.Flags().String("name", "", "User's name")
		c.Flags().String("username", "", "User's username")
		c.Flags().String("mobile", "", "User's mobile number")
		c.Flags().Int64("custid", 0, "User's customer")
		c.Flags().Int64("priv", 0, "User's privilege: 1 member read only; 2 member read/write; 3 super admin")
		c.Flags().String("password", "", "User's password")
		c.Flags().Bool("send-welcome-email", false, "Should we send the welcome email to the user?")
	})
}

func userSetPassword(f AppFactory) *cobra.Command {
	return newCmd(f, "user:set-password", "Set a user's password", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		search, _ := cmd.Flags().GetString("search")
		uid, _ := cmd.Flags().GetInt64("uid")
		password, _ := cmd.Flags().GetString("password")
		if (search == "") == (uid == 0) {
			errorf("Search or UID must be set (and not both).\n")
			return Exit(255)
		}
		a, err := get()
		if err != nil {
			return err
		}
		if search != "" {
			us, _ := a.Store.Users.Search(cmd.Context(), search)
			rows := [][]string{}
			ids := map[string]int64{}
			for _, u := range us {
				rows = append(rows, []string{fmt.Sprint(u.ID), u.Name.String, u.Username.String, u.Email.String, strings.ReplaceAll(u.Customers.String, "\n", ", "), strings.ReplaceAll(u.Privs.String, "\n", ", ")})
				ids[fmt.Sprint(u.ID)] = u.ID
			}
			table([]string{"ID", "Name", "Username", "Email", "Customers", "Privs"}, rows)
			fmt.Print("Enter ID to change password for: ")
			id := readLine()
			v, ok := ids[id]
			if !ok {
				errorf("That UID was not in the list of returned options\n")
				return Exit(255)
			}
			uid = v
		}
		u, err := a.Store.Users.GetByID(cmd.Context(), uid)
		if err != nil {
			errorf("UID does not exist !\n")
			return Exit(255)
		}
		if password == "" {
			fmt.Print("Password or (return to have one generated): ")
			b, _ := readPassword()
			password = string(b)
			if password == "" {
				password = auth.GeneratePassword(a.Config.Password, 0)
				printf("Generated password: %s\n", password)
			} else {
				fmt.Print("Confirm password: ")
				b2, _ := readPassword()
				if string(b2) != password {
					errorf("The passwords does not match!\n")
					return Exit(255)
				}
			}
		}
		if err := auth.CheckPasswordPolicy(a.Config.Password, password); err != nil {
			errorf("%v\n", err)
			return Exit(255)
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		if err := a.Store.Users.SetPassword(cmd.Context(), u.ID, hash); err != nil {
			return err
		}
		printf("Password set.\n")
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("search", "", "Username or email fragment to search for")
		c.Flags().Int64P("uid", "u", 0, "User's ID")
		c.Flags().StringP("password", "p", "", "User's password")
	})
}

func userResetPasswordLockout(f AppFactory) *cobra.Command {
	return lockoutReset(f, "user:reset-password-lockout", "This command will reset the password lockout state (failed attempts and login throttle) for a user.", func(a *app.App, ctx context.Context, id int64) error {
		return a.Store.Users.ResetLockoutState(ctx, id)
	}, "Password lockout state reset for user with ID %d")
}

func userReset2FALockout(f AppFactory) *cobra.Command {
	return lockoutReset(f, "user:reset-2fa-lockout", "This command will reset the 2FA lockout state for a user.", func(a *app.App, ctx context.Context, id int64) error {
		return a.Store.Users.TwoFAResetLockout(ctx, id)
	}, "2FA lockout state reset for user with ID %d")
}

func lockoutReset(f AppFactory, use, short string, reset func(*app.App, context.Context, int64) error, msg string) *cobra.Command {
	return newCmd(f, use+" SEARCH", short, func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			errorf("No search term provided\n")
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		us, _ := a.Store.Users.Search(cmd.Context(), args[0])
		if len(us) == 0 {
			errorf("No matching users found\n")
			return Exit(2)
		}
		rows := [][]string{}
		ids := map[string]int64{}
		for _, u := range us {
			rows = append(rows, []string{fmt.Sprint(u.ID), u.Name.String, u.Username.String, u.Email.String, strings.ReplaceAll(u.Customers.String, "\n", ", "), strings.ReplaceAll(u.Privs.String, "\n", ", ")})
			ids[fmt.Sprint(u.ID)] = u.ID
		}
		table([]string{"ID", "Name", "Username", "Email", "Customers", "Privs"}, rows)
		fmt.Print("Enter ID to reset lockout for: ")
		id, ok := ids[readLine()]
		if !ok {
			errorf("ID is not a valid option\n")
			return Exit(3)
		}
		if _, err := a.Store.Users.GetByID(cmd.Context(), id); err != nil {
			errorf("Could not find user with ID %d\n", id)
			return Exit(4)
		}
		if err := reset(a, cmd.Context(), id); err != nil {
			return err
		}
		printf(msg+"\n", id)
		return nil
	}, nil)
}

// ---------------------------------------------------------------------------
// router:*
// ---------------------------------------------------------------------------

func routerGenerateConfiguration(f AppFactory) *cobra.Command {
	return newCmd(f, "router:generate-configuration HANDLE", "Generate route server/collector/etc. configurations", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing router handle")
		}
		a, err := get()
		if err != nil {
			return err
		}
		installRouterCfg(a)
		rt, err := a.Store.Routing.RouterByHandle(cmd.Context(), args[0])
		if err != nil {
			errorf("Unknown router handle\n")
			return Exit(255)
		}
		cfg, err := a.RouterCfg.Render(cmd.Context(), rt)
		if err != nil {
			errorf("%v\n", err)
			return Exit(255)
		}
		printf("%s", cfg)
		return nil
	}, nil)
}

func routerResetAllUpdateTimestamps(f AppFactory) *cobra.Command {
	return newCmd(f, "router:reset-all-update-timestamps", "Resets all router update timestamps to null", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		return a.Store.Routing.ResetAllUpdateTimestamps(cmd.Context())
	}, nil)
}

func routerFilteredPrefixes(f AppFactory) *cobra.Command {
	return newCmd(f, "router:filtered-prefixes CUSTOMER", "Query Bird's Eye for prefixes filtered by large-community", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			errorf("Could not find a customer matching asn/id/shortname: \n")
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		cust := resolveCustomer(cmd.Context(), a, args[0])
		if cust == nil {
			errorf("Could not find a customer matching asn/id/shortname: %s\n", args[0])
			return Exit(1)
		}
		printf("Checking route server filtering for %s. Please wait...\n", cust.AbbreviatedName.String)
		prefixes, err := a.LookupGate(cmd.Context(), *cust)
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		if len(prefixes) == 0 {
			printf("No filtered prefixes found\n")
		}
		rows := [][]string{}
		for _, p := range prefixes {
			rows = append(rows, []string{p.Prefix, strings.Join(p.Reasons, ", "), strings.Join(p.Routers, ", ")})
		}
		table([]string{"Prefix", "Reason", "Routers Where Filtered"}, rows)
		return nil
	}, nil)
}

// resolveCustomer finds a customer by ASN, ID or shortname (in that order).
func resolveCustomer(ctx context.Context, a *app.App, term string) *models.Customer {
	if n, err := strconv.ParseInt(term, 10, 64); err == nil {
		if c, err := a.Store.Customers.GetByASN(ctx, n); err == nil {
			return c
		}
		if c, err := a.Store.Customers.GetByID(ctx, n); err == nil {
			return c
		}
	}
	if c, err := a.Store.Customers.GetByShortname(ctx, term); err == nil {
		return c
	}
	return nil
}

// installRouterCfg attaches the router config generator (shared with serve).
func installRouterCfg(a *app.App) {
	if a.RouterCfg != nil {
		return
	}
	a.RouterCfg = newRouterGenerator(a)
}

// ---------------------------------------------------------------------------
// ixp-manager:update-in-manrs / update-in-peeringdb
// ---------------------------------------------------------------------------

var httpClient = &http.Client{Timeout: 60 * time.Second}

func updateInManrs(f AppFactory) *cobra.Command {
	return newCmd(f, "ixp-manager:update-in-manrs", "Update customers 'in MANRS' state", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		req, _ := http.NewRequestWithContext(cmd.Context(), http.MethodGet, "https://observatory.manrs.org/api/v2/asns", nil)
		req.Header.Set("User-Agent", "IXP-Manager/"+config.ApplicationVersion)
		req.Header.Set("X-Request-Client", "IXP Manager")
		req.Header.Set("X-Request-Client-Version", config.ApplicationVersion)
		req.Header.Set("Accept", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			errorf("Could not load ASNs via MANRS's API: %v\n", err)
			return Exit(1)
		}
		defer resp.Body.Close()
		var doc struct {
			ASNs []int64 `json:"asns"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil || len(doc.ASNs) == 0 {
			errorf("Empty or no ASNs returned from MANRS's API\n")
			return Exit(2)
		}
		before, after, qualifying, err := a.Store.Customers.UpdateMembershipFlags(cmd.Context(), "in_manrs", doc.ASNs)
		if err != nil {
			return err
		}
		printf("MANRS membership updated - before/after/missing: %d/%d/%d\n", before, after, qualifying-after)
		return nil
	}, nil)
}

func updateInPeeringDB(f AppFactory) *cobra.Command {
	return newCmd(f, "ixp-manager:update-in-peeringdb", "Update customers 'in peeringdb' state", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		if a.Config.IXPAPI.PeeringDB.APIKey == "" {
			printf("WARNING: no PeeringDB API key configured (IXP_API_PEERING_DB_API_KEY); requests may be throttled.\n")
		}
		url := strings.TrimRight(a.Config.IXPAPI.PeeringDB.URL, "/") + "/net.json?fields=asn"
		req, _ := http.NewRequestWithContext(cmd.Context(), http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "IXP-Manager/"+config.ApplicationVersion)
		req.Header.Set("Accept", "application/json")
		if a.Config.IXPAPI.PeeringDB.APIKey != "" {
			req.Header.Set("Authorization", "Api-Key "+a.Config.IXPAPI.PeeringDB.APIKey)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			errorf("%v\n", err)
			return Exit(2)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			errorf("Too many requests - PeeringDB throttling applied.\n")
			return Exit(2)
		}
		var doc struct {
			Data []struct {
				ASN int64 `json:"asn"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			errorf("%v\n", err)
			return Exit(2)
		}
		var asns []int64
		for _, d := range doc.Data {
			asns = append(asns, d.ASN)
		}
		before, after, qualifying, err := a.Store.Customers.UpdateMembershipFlags(cmd.Context(), "in_peeringdb", asns)
		if err != nil {
			return err
		}
		printf("PeeringDB membership updated - before/after/missing: %d/%d/%d\n", before, after, qualifying-after)
		return nil
	}, nil)
}

// ---------------------------------------------------------------------------
// utils:*
// ---------------------------------------------------------------------------

func utilsClearTaskHistory(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:clear-task-history", "This command will empty all records about when tasks were last run.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		n, err := a.Store.Tasks.ClearTaskHistory(cmd.Context())
		if err != nil {
			return err
		}
		printf("Task history has been cleared. %d records deleted.\n", n)
		return nil
	}, nil)
}

func utilsExpungeAPIKeys(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:expunge-api-keys [DAYS]", "Expunge old (expired) API keys", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		n, err := a.Store.ApiKeys.ExpungeOlderThan(cmd.Context(), time.Now().Add(-28*24*time.Hour))
		if err != nil {
			return err
		}
		if verbose(cmd) {
			printf("Deleted %d API keys that have expired more than 28 days ago.\n", n)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().BoolP("quiet", "q", false, "Suppress output")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

func utilsExpungeLogs(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:expunge-logs", "This command will delete old data from database tables > 6 months old (or all if --all set)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		all, _ := cmd.Flags().GetBool("all")
		a, err := get()
		if err != nil {
			return err
		}
		cutoff := time.Now().AddDate(0, -6, 0)
		if all {
			cutoff = time.Now().AddDate(0, 0, 1)
		}
		ctx := cmd.Context()
		// 1. user login history
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM user_logins WHERE at < ?", cutoff); err != nil {
			return err
		}
		// 2. expired remember tokens
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM user_remember_tokens WHERE expires < ?", time.Now()); err != nil {
			return err
		}
		// 3. model logs
		if _, err := a.Store.Logs.ExpungeOlderThan(ctx, cutoff); err != nil {
			return err
		}
		// 4. unused macaddress entries (no vlaninterface)
		if _, err := a.DB.ExecContext(ctx, `DELETE FROM macaddress WHERE id NOT IN (SELECT id FROM (SELECT m.id FROM macaddress AS m INNER JOIN virtualinterface vi ON m.virtualinterfaceid = vi.id INNER JOIN vlaninterface vli ON (vli.virtualinterfaceid = vi.id)) sq_hoodwink_sql)`); err != nil {
			return err
		}
		// 5. macaddress entries for unreferenced vlans
		if _, err := a.DB.ExecContext(ctx, `DELETE FROM macaddress WHERE id NOT IN (SELECT id FROM (SELECT m.id FROM macaddress AS m INNER JOIN virtualinterface vi ON m.virtualinterfaceid = vi.id INNER JOIN vlaninterface vli ON (vli.virtualinterfaceid = vi.id) INNER JOIN vlan v ON vli.vlanid = v.id) sq_hoodwink_sql)`); err != nil {
			return err
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("all", false, "Delete everything")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

func utilsExpungeAppPasswordsAndLogs(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:expunge-app-passwords-and-logs [DAYS]", "Expunge old app password login history, and expired passwords", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		days := int64(a.Config.IXPFe.AppPasswords.HistoryRetentionDays)
		if len(args) > 0 {
			if n, err := strconv.ParseInt(args[0], 10, 64); err == nil {
				days = n
			}
		}
		ctx := cmd.Context()
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM app_passwords_last_logins WHERE last_seen_at < ?", time.Now().AddDate(0, 0, -int(days))); err != nil {
			return err
		}
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM app_passwords WHERE expires < ?", time.Now().AddDate(0, 0, -28)); err != nil {
			return err
		}
		return nil
	}, func(c *cobra.Command) { c.Flags().CountP("verbose", "v", "Verbose output") })
}

func utilsOUIUpdate(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:oui-update [FILE]", "Update/populate the OUI database table.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		refresh, _ := cmd.Flags().GetBool("refresh")
		file := "https://standards-oui.ieee.org/oui/oui.txt"
		if len(args) > 0 {
			file = args[0]
		}
		data, err := fetchFile(cmd.Context(), file)
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		if refresh {
			n, _ := a.Store.Infra.CountOUI(cmd.Context())
			printf("Deleted %d OUI entries during refresh\n", n)
			_ = a.Store.Infra.TruncateOUI(cmd.Context())
		}
		re := regexp.MustCompile(`^\s*([0-9A-F]{6})\s+\(base 16\)\s+(.*)$`)
		count := 0
		for _, line := range strings.Split(string(data), "\n") {
			m := re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if err := a.Store.Infra.UpsertOUI(cmd.Context(), &models.Oui{OUI: strings.ToLower(m[1]), Organisation: strings.TrimSpace(m[2])}); err != nil {
				return err
			}
			count++
			if verbose(cmd) && count%1000 == 0 {
				fmt.Print(".")
			}
		}
		if verbose(cmd) {
			fmt.Println()
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("refresh", false, "Truncate the table before loading")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

func utilsASNUpdate(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:asn-update [FILE]", "Refresh the ASN database table.", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		file := "https://bgp.tools/asns.csv"
		if len(args) > 0 {
			file = args[0]
		}
		if !strings.HasPrefix(file, "http") {
			st, err := os.Stat(file)
			if err != nil || st.IsDir() {
				errorf("File does not exist, or is not a file\n")
				return Exit(1)
			}
		}
		data, err := fetchFile(cmd.Context(), file)
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		rd := csv.NewReader(strings.NewReader(string(data)))
		rd.FieldsPerRecord = -1
		records, err := rd.ReadAll()
		if err != nil {
			errorf("%v\n", err)
			return Exit(1)
		}
		if len(records) < 1 {
			errorf("empty CSV\n")
			return Exit(1)
		}
		headers := records[0]
		want := []string{"asn", "name", "class", "cc"}
		for i, h := range want {
			if i >= len(headers) || !strings.EqualFold(strings.TrimSpace(headers[i]), h) {
				errorf("CSV header mismatch: expected %v got %v\n", want, headers)
				return Exit(1)
			}
		}
		var asns []models.Asn
		for _, r := range records[1:] {
			if len(r) < 4 {
				continue
			}
			asn, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(r[0])), "AS"), 10, 64)
			if err != nil {
				continue
			}
			asns = append(asns, models.Asn{ASN: asn, Name: r[1], Class: r[2], CountryCode: r[3]})
		}
		a, err := get()
		if err != nil {
			return err
		}
		if err := a.Store.Traffic.ReplaceASNs(cmd.Context(), asns); err != nil {
			return err
		}
		return nil
	}, func(c *cobra.Command) { c.Flags().CountP("verbose", "v", "Verbose output") })
}

func utilsSMTPMailTest(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:smtp-mail-test EMAIL", "Send a test email to check SMTP mail settings", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing email")
		}
		a, err := get()
		if err != nil {
			return err
		}
		printf("This utility allows you to test your SMTP settings to verify that IXP Manager can send email.\n")
		if a.Config.Mail.Mailer != "smtp" {
			errorf("The mail driver ('MAIL_MAILER' in your .env file) is not set to \"smtp\". \n")
			errorf("SMTP is the only officially supported driver in IXP Manager. \n")
			return Exit(255)
		}
		if !strings.Contains(args[0], "@") {
			errorf("Invalid email address provided - %s\n", args[0])
			return Exit(254)
		}
		c := a.Config
		table([]string{"Setting", "Value"}, [][]string{
			{"Driver", c.Mail.Mailer}, {"Host", c.Mail.Host}, {"Port", fmt.Sprint(c.Mail.Port)}, {"Encryption", c.Mail.Encryption},
			{"Username", c.Mail.Username}, {"Password", "********"}, {"From Name", c.Identity.Name}, {"From Email", c.Identity.Email},
		})
		if err := a.Mailer().SendSMTPTest(args[0]); err != nil {
			errorf("FAILED TO SEND EMAIL!\n%v\n", err)
			return nil
		}
		printf("SUCCESS - email has been sent.\n")
		return nil
	}, nil)
}

func utilsJSONSchemaPost(f AppFactory) *cobra.Command {
	return newCmd(f, "utils:json-schema-post URL", "POST the JSON Schema export to IXF / Euro-IX", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing url")
		}
		ver, _ := cmd.Flags().GetString("ver")
		if ver == "" {
			ver = "1.0"
		}
		a, err := get()
		if err != nil {
			return err
		}
		if verbose(cmd) {
			printf(" :: Generating schema...\n")
		}
		doc, err := buildIXF(cmd.Context(), a, ver, false)
		if err != nil {
			return err
		}
		body, _ := json.MarshalIndent(doc, "", "    ")
		if verbose(cmd) {
			printf(" :: Posting schema...\n")
		}
		req, _ := http.NewRequestWithContext(cmd.Context(), http.MethodPost, args[0], strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			errorf("Could not post data: %v\n", err)
			return Exit(255)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			errorf("Could not post data: HTTP %d\n", resp.StatusCode)
			return Exit(255)
		}
		if verbose(cmd) {
			printf(" :: Schema posted.\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("ver", "", "Schema version to export (default: v1.0)")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

// ---------------------------------------------------------------------------
// grapher:*
// ---------------------------------------------------------------------------

func grapherUploadStatsToDB(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:upload-stats-to-db", "Upload port stats to the database (daily task)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		g := installGrapher(a)
		ctx := cmd.Context()
		today := time.Now().UTC()
		if err := a.Store.Traffic.DeleteTrafficDailyForDay(ctx, today); err != nil {
			return err
		}
		connected, err := a.Store.Customers.GetConnected(ctx, true)
		if err != nil {
			return err
		}
		for _, cc := range connected {
			if verbose(cmd) {
				printf("\t- processing customer %s\n", cc.Name.String)
			}
			for _, cat := range grapher.Categories {
				row := &models.TrafficDaily{CustID: cc.ID, Day: db.Date{Time: today, Valid: true}, Category: db.NullStringFrom(cat)}
				for _, p := range grapher.Periods {
					gi := grapher.New(grapher.TypeCustomer)
					gi.CustomerID = cc.ID
					gi.Name = cc.Name.String
					_ = gi.SetCategory(cat)
					_ = gi.SetPeriod(p, nil, nil)
					data, err := g.Data(ctx, gi)
					if err != nil {
						continue
					}
					st := grapher.ComputeStatistics(data)
					setTrafficPeriod(row, p, st)
				}
				if err := a.Store.Traffic.ReplaceTrafficDaily(ctx, row); err != nil {
					return err
				}
			}
		}
		if a.Config.Grapher.CLI.TrafficDaily.DeleteOld {
			if verbose(cmd) {
				printf("Deleting old daily traffic records that are no longer required\n")
			}
			_ = a.Store.Traffic.DeleteOldTraffic(ctx, a.Config.Grapher.CLI.TrafficDaily.DeleteOldDays)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

func grapherUploadPIStatsToDB(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:upload-pi-stats-to-db", "Upload individual physical interface stats to the database (daily task)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		g := installGrapher(a)
		ctx := cmd.Context()
		today := time.Now().UTC()
		if err := a.Store.Traffic.DeleteTrafficDailyPhysIntForDay(ctx, today); err != nil {
			return err
		}
		connected, err := a.Store.Customers.GetConnected(ctx, true)
		if err != nil {
			return err
		}
		for _, cc := range connected {
			if verbose(cmd) {
				printf("\t- processing customer %s\n", cc.Name.String)
			}
			for _, vi := range cc.VirtualInterfaces {
				for _, pi := range vi.PhysicalInterfaces {
					for _, cat := range grapher.Categories {
						row := &models.TrafficDailyPhysInt{PhysicalInterfaceID: pi.ID, Day: db.Date{Time: today, Valid: true}, Category: db.NullStringFrom(cat)}
						for _, p := range grapher.Periods {
							gp := grapher.New(grapher.TypePhysicalInterface)
							gp.PhysicalIntID = pi.ID
							gp.CustomerID = cc.ID
							gp.Name = pi.SwitchPort.IfName.String
							_ = gp.SetCategory(cat)
							_ = gp.SetPeriod(p, nil, nil)
							data, err := g.Data(ctx, gp)
							if err != nil {
								continue
							}
							st := grapher.ComputeStatistics(data)
							setTrafficPeriodPI(row, p, st)
						}
						if err := a.Store.Traffic.ReplaceTrafficDailyPhysInt(ctx, row); err != nil {
							return err
						}
					}
				}
			}
		}
		if a.Config.Grapher.CLI.TrafficDaily.DeleteOld {
			_ = a.Store.Traffic.DeleteOldTraffic(ctx, a.Config.Grapher.CLI.TrafficDaily.DeleteOldDays)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
		c.Flags().CountP("verbose", "v", "Verbose output")
	})
}

func grapherPruneDailyP2p(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:prune-daily-p2p", "Delete --all or records older than --days from p2p_daily_stats", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		all, _ := cmd.Flags().GetBool("all")
		days, _ := cmd.Flags().GetInt("days")
		if !all && days <= 0 {
			errorf("Please specify if you want to delete --all records or those from more than --days=x ago\n")
			return Exit(1)
		}
		a, err := get()
		if err != nil {
			return err
		}
		before := time.Now().UTC().AddDate(0, 0, -days)
		n, err := a.Store.Traffic.PruneP2pDaily(cmd.Context(), before)
		if err != nil {
			return err
		}
		if verbose(cmd) {
			printf("Deleted %d records older than %s\n", n, before.Format("2006-01-02"))
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("all", false, "Delete all records")
		c.Flags().Int("days", 0, "Delete records older than DAYS")
	})
}

func grapherGenerateConfiguration(f AppFactory) *cobra.Command {
	return newCmd(f, "grapher:generate-configuration", "Generate configuration for a graphing backend", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		backend, _ := cmd.Flags().GetString("backend")
		output, _ := cmd.Flags().GetString("output")
		a, err := get()
		if err != nil {
			return err
		}
		if backend == "" {
			if len(a.Config.Grapher.Backends) == 0 {
				errorf("No graphing backend configured\n")
				return Exit(251)
			}
			backend = a.Config.Grapher.Backends[0]
		}
		found := false
		for _, b := range a.Config.Grapher.Backends {
			if b == backend {
				found = true
			}
		}
		if !found {
			errorf("Invalid backend %s\n", backend)
			return Exit(251)
		}
		if backend != "mrtg" {
			printf("The %s backend does not require configuration generation.\n", backend)
			return Exit(100)
		}
		conf, err := mrtgMonolithicConfig(cmd.Context(), a)
		if err != nil {
			return err
		}
		if output == "-" {
			printf("%s", conf)
			return nil
		}
		if err := os.WriteFile(output, []byte(conf), 0o644); err != nil {
			errorf("Could not save configuration to the specified file [%s]\n", err)
			return Exit(254)
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().StringP("backend", "B", "", "Which graphing backend to use")
		c.Flags().StringP("output", "O", "-", "Save configuration to specified file (default: stdout)")
	})
}

// installGrapher builds a grapher service for CLI use (no cache for array).
func installGrapher(a *app.App) *grapher.Service {
	if g, ok := a.Grapher.(*grapher.Service); ok && g != nil {
		return g
	}
	gcfg := a.Config.Grapher
	backends, err := grapher.BuildBackends(gcfg.Backends, grapher.Config{
		DummyLogDir: gcfg.Dummy.LogDir, MRTGDBType: gcfg.MRTG.DBType, MRTGWorkDir: gcfg.MRTG.WorkDir, MRTGLogDir: gcfg.MRTG.LogDir,
		SflowRoot: gcfg.Sflow.Root, SmokepingURL: gcfg.Smokeping.URL, CacheDir: os.TempDir(),
	}, nil)
	if err != nil {
		backends = []grapher.Backend{&grapher.DummyBackend{LogDir: gcfg.Dummy.LogDir}}
	}
	g := grapher.NewService(backends, a.Config.Identity.OrgName, a.Config.Identity.Watermark)
	a.Grapher = g
	return g
}

func setTrafficPeriod(t *models.TrafficDaily, period string, st grapher.Statistics) {
	avgIn, avgOut := db.Int64From(int64(st.AverageIn)), db.Int64From(int64(st.AverageOut))
	maxIn, maxOut := db.Int64From(int64(st.MaxIn)), db.Int64From(int64(st.MaxOut))
	totIn, totOut := db.Int64From(int64(st.TotalIn)), db.Int64From(int64(st.TotalOut))
	switch period {
	case grapher.PeriodDay:
		t.DayAvgIn, t.DayAvgOut, t.DayMaxIn, t.DayMaxOut, t.DayTotIn, t.DayTotOut = avgIn, avgOut, maxIn, maxOut, totIn, totOut
	case grapher.PeriodWeek:
		t.WeekAvgIn, t.WeekAvgOut, t.WeekMaxIn, t.WeekMaxOut, t.WeekTotIn, t.WeekTotOut = avgIn, avgOut, maxIn, maxOut, totIn, totOut
	case grapher.PeriodMonth:
		t.MonthAvgIn, t.MonthAvgOut, t.MonthMaxIn, t.MonthMaxOut, t.MonthTotIn, t.MonthTotOut = avgIn, avgOut, maxIn, maxOut, totIn, totOut
	case grapher.PeriodYear:
		t.YearAvgIn, t.YearAvgOut, t.YearMaxIn, t.YearMaxOut, t.YearTotIn, t.YearTotOut = avgIn, avgOut, maxIn, maxOut, totIn, totOut
	}
}

func setTrafficPeriodPI(t *models.TrafficDailyPhysInt, period string, st grapher.Statistics) {
	setTrafficPeriod(&models.TrafficDaily{DayAvgIn: t.DayAvgIn, DayAvgOut: t.DayAvgOut, DayMaxIn: t.DayMaxIn, DayMaxOut: t.DayMaxOut, DayTotIn: t.DayTotIn, DayTotOut: t.DayTotOut,
		WeekAvgIn: t.WeekAvgIn, WeekAvgOut: t.WeekAvgOut, WeekMaxIn: t.WeekMaxIn, WeekMaxOut: t.WeekMaxOut, WeekTotIn: t.WeekTotIn, WeekTotOut: t.WeekTotOut,
		MonthAvgIn: t.MonthAvgIn, MonthAvgOut: t.MonthAvgOut, MonthMaxIn: t.MonthMaxIn, MonthMaxOut: t.MonthMaxOut, MonthTotIn: t.MonthTotIn, MonthTotOut: t.MonthTotOut,
		YearAvgIn: t.YearAvgIn, YearAvgOut: t.YearAvgOut, YearMaxIn: t.YearMaxIn, YearMaxOut: t.YearMaxOut, YearTotIn: t.YearTotIn, YearTotOut: t.YearTotOut}, period, st)
	// Copy back (the helper above writes into a copy).
	// Simpler: assign directly.
	avgIn, avgOut := db.Int64From(int64(st.AverageIn)), db.Int64From(int64(st.AverageOut))
	maxIn, maxOut := db.Int64From(int64(st.MaxIn)), db.Int64From(int64(st.MaxOut))
	totIn, totOut := db.Int64From(int64(st.TotalIn)), db.Int64From(int64(st.TotalOut))
	var maxInAt, maxOutAt db.NullTime
	if st.MaxInAt != nil {
		maxInAt = db.NullTime{Time: *st.MaxInAt, Valid: true}
	}
	if st.MaxOutAt != nil {
		maxOutAt = db.NullTime{Time: *st.MaxOutAt, Valid: true}
	}
	switch period {
	case grapher.PeriodDay:
		t.DayAvgIn, t.DayAvgOut, t.DayMaxIn, t.DayMaxOut, t.DayMaxInAt, t.DayMaxOutAt, t.DayTotIn, t.DayTotOut = avgIn, avgOut, maxIn, maxOut, maxInAt, maxOutAt, totIn, totOut
	case grapher.PeriodWeek:
		t.WeekAvgIn, t.WeekAvgOut, t.WeekMaxIn, t.WeekMaxOut, t.WeekMaxInAt, t.WeekMaxOutAt, t.WeekTotIn, t.WeekTotOut = avgIn, avgOut, maxIn, maxOut, maxInAt, maxOutAt, totIn, totOut
	case grapher.PeriodMonth:
		t.MonthAvgIn, t.MonthAvgOut, t.MonthMaxIn, t.MonthMaxOut, t.MonthMaxInAt, t.MonthMaxOutAt, t.MonthTotIn, t.MonthTotOut = avgIn, avgOut, maxIn, maxOut, maxInAt, maxOutAt, totIn, totOut
	case grapher.PeriodYear:
		t.YearAvgIn, t.YearAvgOut, t.YearMaxIn, t.YearMaxOut, t.YearMaxInAt, t.YearMaxOutAt, t.YearTotIn, t.YearTotOut = avgIn, avgOut, maxIn, maxOut, maxInAt, maxOutAt, totIn, totOut
	}
}

// ---------------------------------------------------------------------------
// contact:export-group
// ---------------------------------------------------------------------------

func contactExportGroup(f AppFactory) *cobra.Command {
	return newCmd(f, "contact:export-group", "Export contacts based on group information", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		typ, _ := cmd.Flags().GetString("type")
		name, _ := cmd.Flags().GetString("name")
		format, _ := cmd.Flags().GetString("format")
		cid, _ := cmd.Flags().GetInt64("cid")
		if (typ == "") == (name == "") {
			errorf("Group name or type must be set (and not both).\n")
			return Exit(255)
		}
		if format != "json" && format != "csv" {
			errorf("Format must be either 'json' or 'csv'.\n")
			return Exit(254)
		}
		a, err := get()
		if err != nil {
			return err
		}
		contacts, err := a.Store.Contacts.ExportGroup(cmd.Context(), typ, name, cid)
		if err != nil {
			return err
		}
		if format == "csv" {
			w := csv.NewWriter(out)
			_ = w.Write([]string{"name", "position", "email", "phone", "mobile", "notes", "cust_status"})
			for _, c := range contacts {
				status := ""
				if c.CustStatus.Valid {
					status = models.CustStatusText[int(c.CustStatus.Int64)]
				}
				_ = w.Write([]string{c.Name.String, c.Position.String, c.Email.String, c.Phone.String, c.Mobile.String, c.Notes.String, status})
			}
			w.Flush()
			printf("\n")
			return nil
		}
		out := make([]map[string]any, 0, len(contacts))
		for _, c := range contacts {
			var status any
			if c.CustStatus.Valid {
				status = models.CustStatusText[int(c.CustStatus.Int64)]
			}
			out = append(out, map[string]any{"name": c.Name.String, "position": c.Position.String, "email": c.Email.String, "phone": c.Phone.String, "mobile": c.Mobile.String, "notes": c.Notes.String, "cust_status": status})
		}
		b, _ := json.Marshal(out)
		printf("%s\n", b)
		return nil
	}, func(c *cobra.Command) {
		c.Flags().String("type", "", "Contact group type (e.g. ROLE)")
		c.Flags().String("name", "", "Contact group name (e.g. beer)")
		c.Flags().String("format", "json", "Output format - one of json (default) or csv")
		c.Flags().Int64("cid", 0, "Optionally limit results to given customer id")
	})
}

// ---------------------------------------------------------------------------
// audit:port-speeds
// ---------------------------------------------------------------------------

func auditPortSpeeds(f AppFactory) *cobra.Command {
	return newCmd(f, "audit:port-speeds", "Audit configured port speeds against actual switch speeds (as discovered by last SNMP run)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		cron, _ := cmd.Flags().GetBool("cron")
		ignore, _ := cmd.Flags().GetString("ignore-pids")
		a, err := get()
		if err != nil {
			return err
		}
		var pis []models.PhysicalInterface
		q := "SELECT pi.* FROM physicalinterface pi JOIN switchport sp ON sp.id = pi.switchportid WHERE pi.status IN (1,5) AND sp.ifOperStatus = 1 AND sp.ifHighSpeed > 0"
		args2 := []any{}
		if ignore != "" {
			ids := []string{}
			for _, id := range strings.Split(ignore, ",") {
				if id = strings.TrimSpace(id); id != "" {
					ids = append(ids, "?")
					args2 = append(args2, id)
				}
			}
			if len(ids) > 0 {
				q += " AND pi.id NOT IN (" + strings.Join(ids, ",") + ")"
			}
		}
		if err := a.DB.SelectContext(cmd.Context(), &pis, q, args2...); err != nil {
			return err
		}
		rows := [][]string{}
		for i := range pis {
			pi := pis[i]
			sp, _, _, _, _ := a.Store.Switches.PortWithHierarchy(cmd.Context(), pi.SwitchPortID.Int64)
			if sp == nil || pi.Speed.Int64 == sp.IfHighSpeed.Int64 {
				continue
			}
			vi, _ := a.Store.Interfaces.VirtualInterfaceByID(cmd.Context(), pi.VirtualInterfaceID.Int64)
			cname := ""
			if vi != nil {
				if c, _ := a.Store.Customers.GetByID(cmd.Context(), vi.CustID.Int64); c != nil {
					cname = c.FormattedName(a.Config.IXPFe.CustomerNameFormat)
				}
			}
			sname := ""
			if sp.Switcher != nil {
				sname = sp.Switcher.Name.String
			}
			rows = append(rows, []string{cname, fmt.Sprint(pi.ID), sname, sp.Name.String, fmt.Sprint(sp.IfHighSpeed.Int64), fmt.Sprint(pi.Speed.Int64)})
		}
		if cron && len(rows) == 0 {
			return nil
		}
		printf("Audit of Configured Physical Interface Port Speeds Against SNMP Discovered Speeds\n")
		if len(rows) == 0 {
			printf("No mismatched ports found.\n")
			return nil
		}
		table([]string{"Customer", "PI DB ID", "Switch", "Switchport", "PI Speed", "SNMP Speed"}, rows)
		return Exit(1)
	}, func(c *cobra.Command) {
		c.Flags().Bool("cron", false, "Running as a cronjob, only output if mismatched ports found")
		c.Flags().String("ignore-pids", "", "Comma separated physical interface database IDs to ignore")
	})
}

// ---------------------------------------------------------------------------
// peeringdb:asn-lookup
// ---------------------------------------------------------------------------

func peeringDBAsnLookup(f AppFactory) *cobra.Command {
	return newCmd(f, "peeringdb:asn-lookup ASN", "Lookup an ASN in PeeringDB", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("missing ASN")
		}
		asn, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid ASN")
		}
		a, err := get()
		if err != nil {
			return err
		}
		if a.Config.IXPAPI.PeeringDB.APIKey == "" {
			printf("WARNING: no PeeringDB API key configured (IXP_API_PEERING_DB_API_KEY); requests may be throttled.\n")
		}
		url := fmt.Sprintf("%s/net.json?asn=%d&depth=2", strings.TrimRight(a.Config.IXPAPI.PeeringDB.URL, "/"), asn)
		req, _ := http.NewRequestWithContext(cmd.Context(), http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "IXP-Manager/"+config.ApplicationVersion)
		req.Header.Set("Accept", "application/json")
		if a.Config.IXPAPI.PeeringDB.APIKey != "" {
			req.Header.Set("Authorization", "Api-Key "+a.Config.IXPAPI.PeeringDB.APIKey)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			errorf("%v\n", err)
			return Exit(255)
		}
		defer resp.Body.Close()
		var doc map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&doc)
		if resp.StatusCode == http.StatusNotFound {
			printf("No network with AS%d found in PeeringDB\n", asn)
			return nil
		}
		data, _ := doc["data"].([]any)
		if len(data) == 0 {
			printf("No network with AS%d found in PeeringDB\n", asn)
			return nil
		}
		net0, _ := data[0].(map[string]any)
		rows := [][]string{}
		for _, k := range []string{"name", "asn", "aka", "website", "irr_as_set", "info_type", "info_scope", "info_prefixes4", "info_prefixes6", "info_unicast", "info_multicast", "info_ipv6", "policy_url", "policy_general"} {
			if v, ok := net0[k]; ok {
				rows = append(rows, []string{k, fmt.Sprint(v)})
			}
		}
		table([]string{"Field", "Value"}, rows)
		return nil
	}, nil)
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func verbose(cmd *cobra.Command) bool {
	v, _ := cmd.Flags().GetCount("verbose")
	q, _ := cmd.Flags().GetBool("quiet")
	return v > 0 && !q
}

func isTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func readLine() string {
	sc := bufio.NewReader(os.Stdin)
	line, _ := sc.ReadString('\n')
	return strings.TrimSpace(line)
}

func readPassword() ([]byte, error) {
	if !isTerminal() {
		return []byte(readLine()), nil
	}
	// Fallback: read without echo is terminal-specific; read via stty when available.
	_ = exec.Command("stty", "-echo").Run()
	defer func() { _ = exec.Command("stty", "echo").Run() }()
	sc := bufio.NewReader(os.Stdin)
	line, err := sc.ReadString('\n')
	fmt.Println()
	return []byte(strings.TrimRight(line, "\r\n")), err
}

// fetchFile fetches a URL or reads a file.
func fetchFile(ctx context.Context, path string) ([]byte, error) {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.Header.Set("User-Agent", "IXP-Manager")
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("HTTP error while fetching file: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP error [%d] while fetching file: %s", resp.StatusCode, path)
		}
		return io.ReadAll(resp.Body)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("Could not fetch file: %w", err)
	}
	return b, nil
}

var _ = netutil.IsIP

// utilsOUIUpdateRun / utilsASNUpdateRun are the scheduler-callable bodies of
// utils:oui-update and utils:asn-update.
func utilsOUIUpdateRun(a *app.App) error {
	data, err := fetchFile(context.Background(), "https://standards-oui.ieee.org/oui/oui.txt")
	if err != nil {
		return err
	}
	re := regexp.MustCompile(`^\s*([0-9A-F]{6})\s+\(base 16\)\s+(.*)$`)
	for _, line := range strings.Split(string(data), "\n") {
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if err := a.Store.Infra.UpsertOUI(context.Background(), &models.Oui{OUI: strings.ToLower(m[1]), Organisation: strings.TrimSpace(m[2])}); err != nil {
			return err
		}
	}
	return nil
}

func utilsASNUpdateRun(a *app.App) error {
	data, err := fetchFile(context.Background(), "https://bgp.tools/asns.csv")
	if err != nil {
		return err
	}
	rd := csv.NewReader(strings.NewReader(string(data)))
	records, err := rd.ReadAll()
	if err != nil || len(records) < 1 {
		return fmt.Errorf("invalid ASN CSV")
	}
	var asns []models.Asn
	for _, r := range records[1:] {
		if len(r) < 4 {
			continue
		}
		asn, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(r[0])), "AS"), 10, 64)
		if err != nil {
			continue
		}
		asns = append(asns, models.Asn{ASN: asn, Name: r[1], Class: r[2], CountryCode: r[3]})
	}
	return a.Store.Traffic.ReplaceASNs(context.Background(), asns)
}

// uploadStats is the scheduler-callable body of grapher:upload-*-stats-to-db.
func uploadStats(ctx context.Context, a *app.App, perPI bool) error {
	g := installGrapher(a)
	today := time.Now().UTC()
	if perPI {
		_ = a.Store.Traffic.DeleteTrafficDailyPhysIntForDay(ctx, today)
	} else {
		_ = a.Store.Traffic.DeleteTrafficDailyForDay(ctx, today)
	}
	connected, err := a.Store.Customers.GetConnected(ctx, true)
	if err != nil {
		return err
	}
	for _, cc := range connected {
		for _, cat := range grapher.Categories {
			if perPI {
				for _, vi := range cc.VirtualInterfaces {
					for _, pi := range vi.PhysicalInterfaces {
						row := &models.TrafficDailyPhysInt{PhysicalInterfaceID: pi.ID, Day: db.Date{Time: today, Valid: true}, Category: db.NullStringFrom(cat)}
						for _, p := range grapher.Periods {
							gp := grapher.New(grapher.TypePhysicalInterface)
							gp.PhysicalIntID, gp.CustomerID, gp.Name = pi.ID, cc.ID, pi.SwitchPort.IfName.String
							_ = gp.SetCategory(cat)
							_ = gp.SetPeriod(p, nil, nil)
							data, err := g.Data(ctx, gp)
							if err != nil {
								continue
							}
							setTrafficPeriodPI(row, p, grapher.ComputeStatistics(data))
						}
						if err := a.Store.Traffic.ReplaceTrafficDailyPhysInt(ctx, row); err != nil {
							return err
						}
					}
				}
			} else {
				row := &models.TrafficDaily{CustID: cc.ID, Day: db.Date{Time: today, Valid: true}, Category: db.NullStringFrom(cat)}
				for _, p := range grapher.Periods {
					gi := grapher.New(grapher.TypeCustomer)
					gi.CustomerID, gi.Name = cc.ID, cc.Name.String
					_ = gi.SetCategory(cat)
					_ = gi.SetPeriod(p, nil, nil)
					data, err := g.Data(ctx, gi)
					if err != nil {
						continue
					}
					setTrafficPeriod(row, p, grapher.ComputeStatistics(data))
				}
				if err := a.Store.Traffic.ReplaceTrafficDaily(ctx, row); err != nil {
					return err
				}
			}
		}
	}
	if a.Config.Grapher.CLI.TrafficDaily.DeleteOld {
		return a.Store.Traffic.DeleteOldTraffic(ctx, a.Config.Grapher.CLI.TrafficDaily.DeleteOldDays)
	}
	return nil
}

// irrdbUpdateAll runs the IRRDB update for every trafficking member.
func irrdbUpdateAll(ctx context.Context, a *app.App, typ string) error {
	q, err := irrdb.NewQuerier(a.Config, a.Log)
	if err != nil {
		return err
	}
	custs, err := a.Store.Customers.CurrentActive(ctx, store.CurrentActiveOptions{Trafficking: true})
	if err != nil {
		return err
	}
	up := &irrdb.Updater{Q: q, St: a.Store, Log: a.Log, Type: typ}
	var firstErr error
	for i := range custs {
		if _, err := up.Update(ctx, &custs[i]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
