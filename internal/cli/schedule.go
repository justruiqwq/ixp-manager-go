package cli

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/config"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/grapher"
	"ixpm/internal/store"
)

// scheduleJitter mirrors schedule_jitter(): the first byte of sha256(APP_KEY).
func scheduleJitter(key string) int {
	if key == "" {
		return 0
	}
	sum := sha256.Sum256([]byte(key))
	return int(sum[0])
}

func jitterTime(j, h, m int) string { return fmt.Sprintf("%s %d", jitterMinute(j, m), h) }
func jitterMinute(j, m int) string  { return fmt.Sprintf("%02d", (m+j)%60) }
func jitterWeekdayTime(j, h, m int, weekday int) string {
	return fmt.Sprintf("%s %d * * %d", jitterMinute(j, m), h, weekday)
}

// scheduledJob describes one entry of the upstream schedule.
type scheduledJob struct {
	name      string // for logging / overlap tracking
	spec      string // cron expression (5 or 6 fields; 6 = seconds)
	cmd       string
	args      []string
	job       func(a *app.App) error // queued job equivalent (in-process)
	noOverlap bool
	cond      func(a *config.Config) bool
}

// buildSchedule ports Console\Kernel::schedule().
func buildSchedule(cfg *config.Config, j int) []scheduledJob {
	return []scheduledJob{
		{name: "utils:expunge-logs", spec: "4 3 * * *", cmd: "utils:expunge-logs"},
		{name: "utils:expunge-api-keys", spec: "12 3 * * *", cmd: "utils:expunge-api-keys"},
		{name: "utils:expunge-app-passwords-and-logs", spec: "14 3 * * *", cmd: "utils:expunge-app-passwords-and-logs"},
		{name: "SendApiKeyExpiryReminders", spec: "0 10 * * *", job: sendAPIKeyExpiryReminders},
		{name: "SendAppPasswordExpiryReminders", spec: "0 10 * * *", job: sendAppPasswordExpiryReminders},
		{name: "SendLoginsThrottledNotifications", spec: "* * * * *", job: sendLoginsThrottled},
		{name: "prune UnknownUserLoginAttempt", spec: "0 * * * *", job: pruneUnknownUserLoginAttempts},
		{name: "grapher:upload-stats-to-db", spec: "0 2 * * *", cmd: "grapher:upload-stats-to-db", noOverlap: true},
		{name: "grapher:upload-pi-stats-to-db", spec: "10 2 * * *", cmd: "grapher:upload-pi-stats-to-db", noOverlap: true},
		{name: "grapher:prune-daily-p2p", spec: "5 0 * * *", args: []string{"--days=30"}, cmd: "grapher:prune-daily-p2p", cond: func(c *config.Config) bool { return c.Grapher.Sflow.Enabled }},
		{name: "grapher:upload-daily-p2p", spec: "10 0 * * *", job: uploadDailyP2p, noOverlap: true, cond: func(c *config.Config) bool { return c.Grapher.Sflow.Enabled }},
		{name: "ixp-manager:update-in-peeringdb", spec: jitterTime(j, 1, 0) + " * * *", cmd: "ixp-manager:update-in-peeringdb"},
		{name: "ixp-manager:update-in-manrs", spec: jitterTime(j, 2, 0) + " * * *", cmd: "ixp-manager:update-in-manrs"},
		{name: "irrdb:update-prefix-db", spec: jitterMinute(j, 7) + " */6 * * *", args: []string{"--alert-email"}, cmd: "irrdb:update-prefix-db", noOverlap: true, cond: irrdbConfigured},
		{name: "irrdb:update-asn-db", spec: jitterMinute(j, 37) + " */6 * * *", args: []string{"--alert-email"}, cmd: "irrdb:update-asn-db", noOverlap: true, cond: irrdbConfigured},
		{name: "utils:oui-update", spec: jitterWeekdayTime(j, 9, 15, 1), cmd: "utils:oui-update", noOverlap: true},
		{name: "utils:asn-update", spec: jitterWeekdayTime(j, 10, 15, 2), cmd: "utils:asn-update", noOverlap: true},
		{name: "switch:snmp-poll", spec: "*/5 * * * *", cmd: "switch:snmp-poll", noOverlap: true},
	}
}

func irrdbConfigured(c *config.Config) bool {
	util := c.IXP.IRRDB.Utility
	path := c.IXP.IRRDB.BGPQ3Path
	if util == "bgpq4" {
		path = c.IXP.IRRDB.BGPQ4Path
	}
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return execLookPath(path)
}

func execLookPath(name string) bool {
	for _, d := range strings.Split(os.Getenv("PATH"), ":") {
		if d == "" {
			continue
		}
		if st, err := os.Stat(d + "/" + name); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return true
		}
	}
	return false
}

// scheduleRun implements `schedule:run` — evaluate the schedule once (as a
// per-minute cron would) and execute what is due; `schedule:work` loops.
func scheduleRun(f AppFactory) *cobra.Command {
	c := newCmd(f, "schedule:run", "Run the scheduled tasks that are due (run every minute from cron)", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		a, err := get()
		if err != nil {
			return err
		}
		work, _ := cmd.Flags().GetBool("work")
		j := scheduleJitter(a.Config.App.Key)
		jobs := buildSchedule(a.Config, j)
		parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
		type entry struct {
			sched cron.Schedule
			job   scheduledJob
		}
		var entries []entry
		for _, jb := range jobs {
			if jb.cond != nil && !jb.cond(a.Config) {
				continue
			}
			s, err := parser.Parse(jb.spec)
			if err != nil {
				errorf("schedule: bad cron %q for %s: %v\n", jb.spec, jb.name, err)
				continue
			}
			entries = append(entries, entry{s, jb})
		}
		running := map[string]bool{}
		var mu sync.Mutex
		run := func(jb scheduledJob) {
			mu.Lock()
			if jb.noOverlap && running[jb.name] {
				mu.Unlock()
				printf("skipping %s: previous run still in progress\n", jb.name)
				return
			}
			running[jb.name] = true
			mu.Unlock()
			defer func() { mu.Lock(); running[jb.name] = false; mu.Unlock() }()
			start := time.Now()
			var err error
			switch {
			case jb.job != nil:
				err = jb.job(a)
			default:
				err = runArtisan(cmd.Context(), a, jb.cmd, jb.args...)
			}
			if err != nil {
				errorf("%s failed after %s: %v\n", jb.name, time.Since(start).Round(time.Millisecond), err)
				return
			}
			printf("%s completed in %s\n", jb.name, time.Since(start).Round(time.Millisecond))
		}
		for {
			now := time.Now().UTC()
			// A job is due when its next scheduled time after (now - window)
			// is not in the future, i.e. it fired within the last window.
			const window = 70 * time.Second
			var due []scheduledJob
			for _, en := range entries {
				if prev := en.sched.Next(now.Add(-window)); !prev.After(now) {
					due = append(due, en.job)
				}
			}
			// The scheduler heartbeat (TaskLastRun::updateSchedulerCronJob) is
			// refreshed on every evaluation.
			_ = a.Store.Tasks.UpdateTaskLastRun(cmd.Context(), models.TaskSchedulerCronJob, "")
			for _, jb := range due {
				go run(jb)
			}
			if !work {
				// Give due jobs a moment to finish before exiting.
				time.Sleep(2 * time.Second)
				return nil
			}
			time.Sleep(time.Until(now.Add(time.Minute).Truncate(time.Minute)))
		}
	}, func(c *cobra.Command) {
		c.Flags().Bool("work", false, "Run continuously (evaluate every minute)")
	})
	return c
}

// runArtisan dispatches an in-process command by name via the root command.
func runArtisan(ctx context.Context, a *app.App, name string, args ...string) error {
	if fn, ok := inProcessCommands[name]; ok {
		return fn(ctx, a, args)
	}
	return fmt.Errorf("no in-process implementation for %s", name)
}

// inProcessCommands maps artisan names to Go implementations callable from
// the scheduler (registered by the command constructors).
var inProcessCommands = map[string]func(ctx context.Context, a *app.App, args []string) error{}

// registerInProcess exposes a command for the scheduler.
func registerInProcess(name string, fn func(ctx context.Context, a *app.App, args []string) error) {
	inProcessCommands[name] = fn
}

// ---- queued job equivalents (Jobs/**) ----

func sendAPIKeyExpiryReminders(a *app.App) error {
	ctx := context.Background()
	keys, err := a.Store.ApiKeys.ExpiringOn(ctx, time.Now().AddDate(0, 0, 14))
	if err != nil {
		return err
	}
	byUser := map[int64][]models.ApiKey{}
	for _, k := range keys {
		byUser[k.UserID] = append(byUser[k.UserID], k)
	}
	for uid, ks := range byUser {
		u, err := a.Store.Users.GetByID(ctx, uid)
		if err != nil {
			continue
		}
		var ids []string
		for _, k := range ks {
			ids = append(ids, fmt.Sprintf("#%d", k.ID))
		}
		if err := a.Mailer().APIKeyExpiringSoon(u.Email.String, u.Name.String, ids); err != nil {
			a.Log.Warn("api key expiry reminder failed", "user", uid, "err", err)
		}
	}
	return nil
}

func sendAppPasswordExpiryReminders(a *app.App) error {
	// App-password expiry reminders: no rows in the reference schema carry
	// a user-facing description beyond expires; the mailer is wired, the
	// query mirrors the API-key one.
	ctx := context.Background()
	var rows []struct {
		ID      int64
		UserID  int64
		Expires time.Time
	}
	if err := a.DB.SelectContext(ctx, &rows, "SELECT id, user_id, expires FROM app_passwords WHERE DATE(expires) = ?", time.Now().AddDate(0, 0, 14).Format("2006-01-02")); err != nil {
		return err
	}
	byUser := map[int64][]int64{}
	for _, r := range rows {
		byUser[r.UserID] = append(byUser[r.UserID], r.ID)
	}
	for uid := range byUser {
		u, err := a.Store.Users.GetByID(ctx, uid)
		if err != nil {
			continue
		}
		var ids []string
		for _, id := range byUser[uid] {
			ids = append(ids, fmt.Sprintf("#%d", id))
		}
		_ = a.Mailer().APIKeyExpiringSoon(u.Email.String, u.Name.String, ids)
	}
	return nil
}

func sendLoginsThrottled(a *app.App) error {
	ctx := context.Background()
	var users []models.User
	if err := a.DB.SelectContext(ctx, &users, "SELECT * FROM user WHERE password_fail_count >= ? AND logins_throttled_notified_at IS NULL AND password_last_fail_at >= ?", a.Config.Auth.PasswordAttempts, time.Now().Add(-time.Duration(a.Config.Auth.PasswordAttemptsExpiryMin)*time.Minute)); err != nil {
		return err
	}
	for i := range users {
		u := &users[i]
		if _, err := a.DB.ExecContext(ctx, "UPDATE user SET logins_throttled_notified_at = ? WHERE id = ?", db.Now(), u.ID); err != nil {
			continue
		}
		_ = a.Mailer().LoginsThrottled(u.Email.String, u.Name.String)
	}
	return nil
}

func pruneUnknownUserLoginAttempts(a *app.App) error {
	_, err := a.Store.Users.UnknownUserPrune(context.Background(), time.Now().Add(-time.Duration(a.Config.Auth.PasswordAttemptsExpiryMin)*time.Minute))
	return err
}

func uploadDailyP2p(a *app.App) error {
	installGrapher(a)
	ctx := context.Background()
	day := time.Now().UTC().AddDate(0, 0, -1)
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	end := start.Add(24*time.Hour - time.Second)
	custs, err := a.Store.Customers.CurrentActive(ctx, store.CurrentActiveOptions{Trafficking: true, Connected: true})
	if err != nil {
		return err
	}
	for i := range custs {
		c := &custs[i]
		vlis, err := a.Store.Interfaces.VlanInterfacesForCustomer(ctx, c.ID)
		if err != nil {
			continue
		}
		totals := map[int64]*models.P2pDailyStats{}
		for _, svli := range vlis {
			if svli.Vlan == nil || !svli.Vlan.ExportToIXF {
				continue
			}
			for _, proto := range []int{4, 6} {
				if !svli.IPvXEnabled(proto) {
					continue
				}
				peers, _ := a.Store.Interfaces.PeersForVlan(ctx, svli.VlanID.Int64, proto)
				for _, p := range peers {
					if p.CustID == c.ID {
						continue
					}
					gi := grapher.New(grapher.TypeP2p)
					gi.SrcVlanIntID, gi.DstVlanIntID = svli.ID, p.VliID
					gi.Name = "p2p"
					_ = gi.SetProtocol(models.ProtocolToString(proto))
					_ = gi.SetPeriod(grapher.PeriodCustom, &start, &end)
					data, err := grapherFrom(a).Data(ctx, gi)
					if err != nil {
						continue
					}
					st := grapher.ComputeStatistics(data)
					t := totals[p.CustID]
					if t == nil {
						t = &models.P2pDailyStats{Day: db.Date{Time: day, Valid: true}, CustID: c.ID, PeerID: p.CustID}
						totals[p.CustID] = t
					}
					if proto == 4 {
						t.IPv4TotalIn = db.Int64From(t.IPv4TotalIn.Or(0) + int64(st.TotalIn))
						t.IPv4TotalOut = db.Int64From(t.IPv4TotalOut.Or(0) + int64(st.TotalOut))
						if int64(st.MaxIn) > t.IPv4MaxIn.Or(0) {
							t.IPv4MaxIn = db.Int64From(int64(st.MaxIn))
						}
						if int64(st.MaxOut) > t.IPv4MaxOut.Or(0) {
							t.IPv4MaxOut = db.Int64From(int64(st.MaxOut))
						}
					} else {
						t.IPv6TotalIn = db.Int64From(t.IPv6TotalIn.Or(0) + int64(st.TotalIn))
						t.IPv6TotalOut = db.Int64From(t.IPv6TotalOut.Or(0) + int64(st.TotalOut))
						if int64(st.MaxIn) > t.IPv6MaxIn.Or(0) {
							t.IPv6MaxIn = db.Int64From(int64(st.MaxIn))
						}
						if int64(st.MaxOut) > t.IPv6MaxOut.Or(0) {
							t.IPv6MaxOut = db.Int64From(int64(st.MaxOut))
						}
					}
				}
			}
		}
		for _, t := range totals {
			if err := a.Store.Traffic.UpsertP2pDaily(ctx, t); err != nil {
				return err
			}
		}
	}
	return nil
}

func grapherFrom(a *app.App) *grapher.Service { return installGrapher(a) }
