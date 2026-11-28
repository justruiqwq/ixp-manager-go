package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/db"
	"ixpm/internal/models"
	"ixpm/internal/services/snmp"
)

// switchSNMPPoll implements switch:snmp-poll (Switcher::snmpPoll +
// snmpPollSwitchPorts / SwitchPort::snmpUpdate).
func switchSNMPPoll(f AppFactory) *cobra.Command {
	c := newCmd(f, "switch:snmp-poll [SWITCH]", "Poll and update switches and switch ports via SNMP", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		nosave, _ := cmd.Flags().GetBool("nosave")
		logFlag, _ := cmd.Flags().GetBool("log")
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		var switches []models.Switcher
		if len(args) > 0 {
			switches, _ = a.Store.Switches.SwitchesAll(ctx)
			var sel []models.Switcher
			for _, s := range switches {
				if s.Name.String == args[0] {
					sel = append(sel, s)
				}
			}
			if len(sel) == 0 {
				errorf("ERR: No switch found with name: %s\n", args[0])
				return Exit(255)
			}
			switches = sel
		} else {
			switches, err = a.Store.Switches.SwitchesToPoll(ctx)
			if err != nil {
				return err
			}
		}
		for i := range switches {
			s := &switches[i]
			if s.SNMPPasswd.String == "" {
				printf("Skipping %s as no SNMP password set\n", s.Name.String)
				continue
			}
			if !isQuiet(cmd) {
				if s.LastPolled.Valid {
					printf("Polling %s with SNMP request to %s\n", s.Name.String, s.Hostname.String)
				} else {
					printf("First time polling %s with SNMP request to %s\n", s.Name.String, s.Hostname.String)
				}
			}
			if err := pollSwitch(ctx, a, s, nosave, logFlag); err != nil {
				errorf("ERROR: SNMP exception polling switch %s by SNMP: %v\n", s.Name.String, err)
				continue
			}
			if err := pollSwitchPorts(ctx, a, s, nosave, logFlag); err != nil {
				errorf("ERROR: SNMP exception polling switch ports for %s by SNMP: %v\n", s.Name.String, err)
				continue
			}
		}
		if nosave {
			warn("    *** --nosave parameter set - NO CHANGES MADE TO DATABASE\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("nosave", false, "If specified no modification will be made to the database")
		c.Flags().Bool("log", false, "Output detailed polling information to the log")
		c.Flags().BoolP("quiet", "q", false, "Suppress output")
	})
	return c
}

// switchSNMPPollRun is the scheduler-callable body of switch:snmp-poll.
func switchSNMPPollRun(ctx context.Context, a *app.App, args []string) error {
	switches, err := a.Store.Switches.SwitchesToPoll(ctx)
	if err != nil {
		return err
	}
	for i := range switches {
		s := &switches[i]
		if s.SNMPPasswd.String == "" {
			continue
		}
		if err := pollSwitch(ctx, a, s, false, false); err != nil {
			a.Log.Warn("snmp: platform poll failed", "switch", s.Name.String, "err", err)
			continue
		}
		if err := pollSwitchPorts(ctx, a, s, false, false); err != nil {
			a.Log.Warn("snmp: port poll failed", "switch", s.Name.String, "err", err)
		}
	}
	return nil
}

// pollSwitch ports Switcher::snmpPoll.
func pollSwitch(ctx context.Context, a *app.App, s *models.Switcher, nosave, logFlag bool) error {
	c := snmp.New(snmp.Options{Hostname: s.Hostname.String, Community: s.SNMPPasswd.String})
	// Platform elements: Model / Os / OsDate / OsVersion / SerialNumber.
	p, err := c.Platform()
	if err != nil {
		return err
	}
	updates := map[string]string{}
	// Platform elements the parser could not determine are NULL, as upstream
	// stores PHP null for them.
	set := func(label string, dst *db.NullString, v string) {
		if dst.String != v || dst.Valid == (v == "") {
			updates[label] = v
		}
		*dst = db.StringOrNull(v)
	}
	set("Model", &s.Model, p.Model)
	set("Os", &s.OS, p.OS)
	set("OsVersion", &s.OSVersion, p.OSVersion)
	set("SerialNumber", &s.SerialNumber, p.SerialNumber)
	if p.OSDate != nil {
		s.OSDate = db.NullTime{Time: *p.OSDate, Valid: true}
	} else {
		s.OSDate = db.NullTime{}
	}
	if logFlag && len(updates) > 0 && a.Log != nil {
		a.Log.Info("snmp platform", "switch", s.Name.String, "updates", fmt.Sprint(updates))
	}
	defer c.Close()
	// MAU support probe.
	if _, err := c.MAU(); err != nil {
		s.MauSupported = db.NullBool{Bool: false, Valid: true}
	} else {
		s.MauSupported = db.NullBool{Bool: true, Valid: true}
	}
	// Uptime data: values the agent does not serve leave the previous ones
	// in place (upstream catches the OSS_SNMP exception and moves on).
	up, hasUp, engTime, hasTime, engBoots, hasBoots := c.System()
	if hasUp {
		s.SNMPSystemUptime = db.Int64From(up)
	}
	if hasTime {
		s.SNMPEngineTime = db.Int64From(engTime)
	}
	if hasBoots {
		s.SNMPEngineBoots = db.Int64From(engBoots)
	}
	s.LastPolled = db.NullTime{Time: db.Now(), Valid: true}
	if !nosave {
		return a.Store.Switches.UpdateSwitch(ctx, s)
	}
	return nil
}

// pollSwitchPorts ports Switcher::snmpPollSwitchPorts.
func pollSwitchPorts(ctx context.Context, a *app.App, s *models.Switcher, nosave, logFlag bool) error {
	c := snmp.New(snmp.Options{Hostname: s.Hostname.String, Community: s.SNMPPasswd.String})
	defer c.Close()
	ifaces, err := c.Interfaces()
	if err != nil {
		return err
	}
	allowed := map[int]bool{}
	for _, t := range a.Config.IXP.SNMP.AllowedInterfaceTypes {
		allowed[t] = true
	}
	if len(allowed) == 0 {
		allowed = map[int]bool{6: true, 135: true, 136: true}
	}
	var mau *snmp.MAU
	if s.MauSupported.Valid && s.MauSupported.Bool {
		mau, _ = c.MAU()
	}
	agg, attached, _ := c.LAG()

	existing, _ := a.Store.Switches.SwitchPorts(ctx, s.ID)
	byIndex := map[int]*models.SwitchPort{}
	for i := range existing {
		if existing[i].IfIndex.Valid {
			byIndex[int(existing[i].IfIndex.Int64)] = &existing[i]
		}
	}
	seen := map[int]bool{}
	// Deterministic order (PHP iterates useIface()->indexes()).
	indexes := make([]int, 0, len(ifaces))
	for idx := range ifaces {
		indexes = append(indexes, idx)
	}
	sortInts(indexes)
	for _, idx := range indexes {
		iface := ifaces[idx]
		// https://docs.ixpmanager.org/latest/usage/switches/#snmp-and-port-types-iftype
		if !allowed[iface.Type] || seen[idx] {
			continue
		}
		seen[idx] = true
		sp, ok := byIndex[idx]
		if !ok {
			sp = &models.SwitchPort{SwitchID: db.Int64From(s.ID), IfIndex: db.Int64From(int64(idx)), Active: true, Type: db.Int64From(models.SwitchPortTypeUnset)}
			if logFlag && a.Log != nil {
				a.Log.Info("snmp: found new port", "switch", s.Name.String, "ifIndex", idx)
			}
			if !nosave {
				if err := a.Store.Switches.CreatePort(ctx, sp); err != nil {
					return err
				}
			}
		}
		applyIface(sp, iface, mau, agg, attached)
		if !nosave {
			if err := a.Store.Switches.UpdatePort(ctx, sp); err != nil {
				return err
			}
		}
	}
	if logFlag && a.Log != nil {
		for idx, ep := range byIndex {
			if !seen[idx] {
				a.Log.Warn("snmp: port found in database with no matching port on the switch", "switch", s.Name.String, "id", ep.ID, "name", ep.Name.String)
			}
		}
	}
	return nil
}

// applyIface ports SwitchPort::snmpUpdate (IF-MIB + MAU + LAG): empty values
// become NULL as OSS_SNMP's "empty() ? value : null" does upstream.
func applyIface(sp *models.SwitchPort, iface *snmp.Interface, mau *snmp.MAU, agg map[int]bool, attached map[int]string) {
	sp.Name = db.StringOrNull(iface.Descr)
	sp.IfName = db.StringOrNull(iface.Name)
	sp.IfAlias = db.StringOrNull(iface.Alias)
	sp.IfHighSpeed = db.Int64OrNull(iface.HighSpeed)
	sp.IfMtu = db.Int64OrNull(iface.Mtu)
	sp.IfPhysAddress = db.StringOrNull(iface.PhysAddr)
	sp.IfAdminStatus = db.Int64OrNull(iface.AdminStatus)
	sp.IfOperStatus = db.Int64OrNull(iface.OperStatus)
	// lastChanges is read raw (no empty() check), so 0 is stored as 0 when present.
	if iface.HasLastChange {
		sp.IfLastChange = db.Int64From(iface.LastChange)
	} else {
		sp.IfLastChange = db.NullInt64{}
	}
	if mau != nil {
		mt := mau.Types[iface.Index]
		if _, ok := mau.Types[iface.Index]; !ok {
			mt = "(empty)"
		}
		sp.MauType = db.NullStringFrom(mt)
		sp.MauState = db.StringOrNull(mau.States[iface.Index])
		sp.MauAvailability = db.StringOrNull(mau.MediaAvailable[iface.Index])
		sp.MauJacktype = db.StringOrNull(mau.JackTypes[iface.Index])
		if v, ok := mau.AutoNegSupported[iface.Index]; ok {
			sp.MauAutoNegSupported = db.NullBool{Bool: v, Valid: true}
		} else {
			sp.MauAutoNegSupported = db.NullBool{}
		}
		if v, ok := mau.AutoNegAdminState[iface.Index]; ok {
			sp.MauAutoNegAdminState = db.NullBool{Bool: v, Valid: true}
		} else {
			sp.MauAutoNegAdminState = db.NullBool{}
		}
	}
	if agg[iface.Index] {
		if id, ok := attached[iface.Index]; ok {
			sp.LagIfIndex = db.Int64From(atoi(id))
		} else {
			sp.LagIfIndex = db.NullInt64{}
		}
	} else {
		sp.LagIfIndex = db.NullInt64{}
	}
	sp.LastSnmpPoll = db.NullTime{Time: db.Now(), Valid: true}
}

func atoi(s string) int64 {
	n := int64(0)
	_, _ = fmt.Sscanf(strings.TrimSpace(s), "%d", &n)
	return n
}

// switchReindexIfIndex implements switch:reindex-ifindex (fixes the upstream
// bug where only the last port was persisted).
func switchReindexIfIndex(f AppFactory) *cobra.Command {
	return newCmd(f, "switch:reindex-ifindex SWITCH", "Reindex switch ports' ifIndex based on ifName", func(cmd *cobra.Command, args []string, get func() (*app.App, error)) error {
		if len(args) != 1 {
			return fmt.Errorf("switch name required")
		}
		noflush, _ := cmd.Flags().GetBool("noflush")
		a, err := get()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		s, err := a.Store.Switches.SwitchByName(ctx, args[0])
		if err != nil {
			errorf("ERR: No switch found with name: %s\n", args[0])
			return Exit(255)
		}
		if s.SNMPPasswd.String == "" {
			errorf("ERR: No SNMP password set for %s\n", s.Name.String)
			return Exit(254)
		}
		c := snmp.New(snmp.Options{Hostname: s.Hostname.String, Community: s.SNMPPasswd.String})
		ifaces, err := c.Interfaces()
		if err != nil {
			errorf("ERROR: SNMP exception polling switch ports for %s by SNMP: %v\n", s.Name.String, err)
			return Exit(254)
		}
		byName := map[string]int{}
		for idx, iface := range ifaces {
			byName[iface.Name] = idx
		}
		ports, _ := a.Store.Switches.SwitchPorts(ctx, s.ID)
		changed := 0
		for i := range ports {
			sp := &ports[i]
			idx, ok := byName[sp.IfName.String]
			if !ok {
				continue
			}
			if sp.IfIndex.Valid && sp.IfIndex.Int64 == int64(idx) {
				printf(" - %s unchanged, ifIndex remains the same\n", sp.Name.String)
				continue
			}
			printf(" - %s ifIndex changed from %d to %d\n", sp.Name.String, sp.IfIndex.Int64, idx)
			sp.IfIndex = db.Int64From(int64(idx))
			changed++
			if !noflush {
				if err := a.Store.Switches.UpdatePort(ctx, sp); err != nil {
					return err
				}
			}
		}
		printf("%d port(s) updated\n", changed)
		if noflush {
			errorf("\n*** --noflush parameter set - NO CHANGES MADE TO DATABASE\n")
		}
		return nil
	}, func(c *cobra.Command) {
		c.Flags().Bool("noflush", false, "If specified no modification will be made to the database")
	})
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j-1] > a[j]; j-- {
			a[j-1], a[j] = a[j], a[j-1]
		}
	}
}

func isQuiet(cmd *cobra.Command) bool {
	q, _ := cmd.Flags().GetBool("quiet")
	return q
}

func warn(format string, a ...any) { errorf(format+"\n", a...) }
