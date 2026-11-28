// Package nagios renders Nagios configuration (api/v4/nagios/*), porting
// resources/views/api/v4/nagios/*/default.foil.php byte-for-byte (including
// PHP's "newline after ?> is swallowed" quirk where it affects output).
package nagios

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"text/template"
	"time"

	"ixpm/internal/models"
	"ixpm/internal/store"
)

// Options carries per-request overrides (NagiosController defaults).
type Options struct {
	HostDefinition        string
	ServiceDefinition     string
	PingServiceDefinition string
	PingBusyDefinition    string
	BGPServiceDefinition  string
}

// Generator renders the four Nagios documents.
type Generator struct {
	St *store.Store
}

// New builds a generator.
func New(st *store.Store) *Generator { return &Generator{St: st} }

// Defaults (NagiosController).
const (
	DefMemberHost      = "ixp-manager-member-host"
	DefMemberService   = "ixp-manager-member-service"
	DefPingService     = "ixp-manager-member-ping-service"
	DefPingBusyService = "ixp-manager-member-ping-busy-service"
	DefSwitchHost      = "ixp-manager-production-switch"
	DefBirdHost        = "ixp-manager-host-birdseye-daemon"
	DefBirdService     = "ixp-manager-service-birdseye-daemon"
	DefBGPSessionSvc   = "ixp-manager-member-bgp-session-service"
)

var funcs = template.FuncMap{
	"now": func() string { return time.Now().UTC().Format("2006-01-02 15:04:05") },
	"softwrap1": func(items []string, indent int) string {
		// Foil softwrap with perline=1: "a, \<nl><indent>b, \<nl><indent>c"
		if len(items) == 0 {
			return ""
		}
		var sb strings.Builder
		pad := strings.Repeat(" ", indent)
		for i, it := range items {
			if i == len(items)-1 {
				sb.WriteString(it)
				break
			}
			sb.WriteString(it + ", \\\n" + pad)
		}
		return sb.String()
	},
	"sanitize": func(s string) string {
		// preg_replace('/[^a-zA-Z0-9]/', '-', strtolower($k))
		return strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return '-'
		}, strings.ToLower(s))
	},
	"split": func(s string) []string {
		if s == "" {
			return []string{}
		}
		return strings.Split(s, "\x00")
	},
	"lower": strings.ToLower,
	"sanitizemodel": func(s string) string {
		// preg_replace("/[^0-9a-z\-]/", "", strtolower($model))
		return strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				return r
			}
			return -1
		}, strings.ToLower(s))
	},
}

// Hostname mirrors nagiosHostname().
func Hostname(abrevcname string, asn int64, protocol int, vlanID, vliID int64) string {
	return fmt.Sprintf("%s-as%d-ipv%d-vlanid%d-vliid%d", sanitizeHost(abrevcname), asn, protocol, vlanID, vliID)
}

// sanitizeHost: preg_replace('/[^a-zA-Z0-9]/', '-', strtolower(abrevcname)).
func sanitizeHost(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, strings.ToLower(s))
}

func render(tpl string, data any) (string, error) {
	t, err := template.New("n").Funcs(funcs).Parse(tpl)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// sortCopy sorts a copy.
func sortCopy(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// customers
// ---------------------------------------------------------------------------

type custVLI struct {
	store.ForProtoRow
	// NagiosHostname is nagiosHostname(); ForProtoRow.Hostname is the VLI's
	// ipvNhostname column.
	NagiosHostname string
}

// Customers renders nagios/customers/{vlan}/{protocol}[/{template}].
func (g *Generator) Customers(ctx context.Context, vlanID int64, protocol int, opt Options) (string, error) {
	if protocol != 4 && protocol != 6 {
		return "", fmt.Errorf("Unknown protocol")
	}
	vlan, err := g.St.Interfaces.VlanByID(ctx, vlanID)
	if err != nil {
		return "", fmt.Errorf("Unknown VLAN")
	}
	rows, err := g.St.Interfaces.ForProto(ctx, vlanID, protocol, models.PIStatusConnected)
	if err != nil {
		return "", err
	}
	d := optDefs(opt)
	vlis := make([]custVLI, 0, len(rows))
	var all, switchesOrder, cabinetsOrder, locationsOrder []string
	switches, cabinets, locations := map[string][]string{}, map[string][]string{}, map[string][]string{}
	for _, v := range rows {
		if !v.Enabled || v.Address.String == "" {
			vlis = append(vlis, custVLI{ForProtoRow: v, NagiosHostname: ""})
			continue
		}
		hn := Hostname(v.AbrevCName.String, v.Autsys.Int64, protocol, v.Vid, v.Vliid)
		vlis = append(vlis, custVLI{ForProtoRow: v, NagiosHostname: hn})
		all = append(all, hn)
		if _, ok := switches[v.Sname.String]; !ok {
			switchesOrder = append(switchesOrder, v.Sname.String)
		}
		switches[v.Sname.String] = append(switches[v.Sname.String], hn)
		if _, ok := cabinets[v.CabName.String]; !ok {
			cabinetsOrder = append(cabinetsOrder, v.CabName.String)
		}
		cabinets[v.CabName.String] = append(cabinets[v.CabName.String], hn)
		if _, ok := locations[v.LocationName.String]; !ok {
			locationsOrder = append(locationsOrder, v.LocationName.String)
		}
		locations[v.LocationName.String] = append(locations[v.LocationName.String], hn)
	}
	mk := func(order []string, m map[string][]string) []grp {
		out := []grp{}
		for _, k := range order {
			out = append(out, grp{Name: k, Members: sortCopy(m[k])})
		}
		return out
	}
	hdr, err := render(customersHeaderTmpl, map[string]any{
		"Vlan":     map[string]any{"ID": vlan.ID, "Number": vlan.Number.Int64, "Name": vlan.Name.String},
		"Protocol": protocol, "HostDefinition": d.HostDefinition, "ServiceDefinition": d.ServiceDefinition,
		"PingServiceDefinition": d.PingServiceDefinition, "PingBusyServiceDefinition": d.PingBusyDefinition,
	})
	if err != nil {
		return "", err
	}
	body := customersBody(struct {
		Protocol                                         int
		HostDefinition, ServiceDefinition                string
		PingServiceDefinition, PingBusyServiceDefinition string
		VLIs                                             []custVLI
		All                                              []string
		Switches, Cabinets, Locations                    []grp
		Vlan                                             any
	}{protocol, d.HostDefinition, d.ServiceDefinition, d.PingServiceDefinition, d.PingBusyDefinition, vlis, sortCopy(all),
		mk(switchesOrder, switches), mk(cabinetsOrder, cabinets), mk(locationsOrder, locations), nil}, vlan.ID, vlan.Name.String)
	return hdr + body, nil
}

func optDefs(o Options) Options {
	if o.HostDefinition == "" {
		o.HostDefinition = DefMemberHost
	}
	if o.ServiceDefinition == "" {
		o.ServiceDefinition = DefMemberService
	}
	if o.PingServiceDefinition == "" {
		o.PingServiceDefinition = DefPingService
	}
	if o.PingBusyDefinition == "" {
		o.PingBusyDefinition = DefPingBusyService
	}
	return o
}

const bar = "###############################################################################################"

// customersBody renders the non-header part of the customers document in
// the exact line sequence the Foil template produces (blank lines omitted
// — the normalised comparison ignores them, and Nagios does too).
func customersBody(d struct {
	Protocol                                         int
	HostDefinition, ServiceDefinition                string
	PingServiceDefinition, PingBusyServiceDefinition string
	VLIs                                             []custVLI
	All                                              []string
	Switches, Cabinets, Locations                    []grp
	Vlan                                             any
}, vlanID int64, vlanName string) string {
	var b strings.Builder
	for _, v := range d.VLIs {
		b.WriteString(bar + "\n###\n### " + v.CName.String + "\n###\n### " + v.LocationName.String + " / " + v.AbrevCName.String + " / " + v.Sname.String + ".\n###\n")
		if v.NagiosHostname == "" {
			b.WriteString("## ipv" + itoa(d.Protocol) + " not enabled / no address configured, skipping\n")
			continue
		}
		b.WriteString("### Host: " + v.Address.String + " / " + v.Hostname.String + " / " + v.Vname.String + ".\n")
		b.WriteString("define host {\n    use                     " + d.HostDefinition + "\n\n    host_name               " + v.NagiosHostname + "\n\n    alias                   " + v.CName.String + " / " + v.Sname.String + " / " + v.Vname.String + ".\n    address                 " + v.Address.String + "\n")
		if !v.CanPing {
			b.WriteString("\n    ## 'canping' is set to false for this vlan interface, disabling host check:\n    check_command           null\n")
		}
		b.WriteString("}\n\n### Service: " + v.Address.String + " / " + v.Hostname.String + " / " + v.Vname.String + ".\n")
		if !v.CanPing {
			b.WriteString("\n# canping disabled for this, skipping service ping check\n")
			continue
		}
		use := d.PingServiceDefinition
		if v.BusyHost {
			use = d.PingBusyServiceDefinition
		}
		b.WriteString("\ndefine service {\n    use                     " + use + "\n\n    host_name               " + v.NagiosHostname + "\n\n\n}\n")
	}
	hg := func(title, prefix string, groups []grp, aliasFmt string) {
		b.WriteString("\n" + strings.Repeat(bar+"\n", 7) + "###\n### Group: by " + title + "\n###\n###\n###\n")
		for _, g := range groups {
			b.WriteString("define hostgroup {\n    hostgroup_name  " + fmt.Sprintf("%s-ipv%d-vlanid-%d-%s", prefix, d.Protocol, vlanID, sanitizeHost(g.Name)) + "\n\n    alias           " + fmt.Sprintf(aliasFmt, d.Protocol, g.Name, vlanName) + "\n\n    members         " + softwrap1(g.Members, 20) + "\n\n\n}\n")
		}
	}
	hg("switch", "switch", d.Switches, "All IPv%d Members Connected to Switch %s for VLAN %s")
	hg("rack", "rack", d.Cabinets, "All IPv%d Members in Rack %s for VLAN %s")
	hg("facility", "facility", d.Locations, "All IPv%d Members at Facility %s for VLAN %s")
	b.WriteString("\n" + strings.Repeat(bar+"\n", 7) + "###\n### Group: all\n###\n###\n###\n")
	b.WriteString("define hostgroup {\n    hostgroup_name  all-ipv" + itoa(d.Protocol) + "-vlanid-" + itoa64(vlanID) + "\n\n    alias           All IPv" + itoa(d.Protocol) + " Members for VLAN " + vlanName + "\n\n    members         " + softwrap1(d.All, 20) + "\n\n\n}\n")
	b.WriteString("### END ###\n")
	return b.String()
}

type grp struct {
	Name    string
	Alias   string
	Members []string
}

func itoa(n int) string     { return fmt.Sprint(n) }
func itoa64(n int64) string { return fmt.Sprint(n) }

func softwrap1(items []string, indent int) string {
	if len(items) == 0 {
		return ""
	}
	var sb strings.Builder
	pad := strings.Repeat(" ", indent)
	for i, it := range items {
		if i == len(items)-1 {
			sb.WriteString(it)
			break
		}
		sb.WriteString(it + ", \\\n" + pad)
	}
	return sb.String()
}

const customersHeaderTmpl = `#
# This file contains Nagios configuration for customers' VLAN interfaces
#
# WARNING: this file is automatically generated using the
#   api/v4/nagios/customers/{vlan}/{protocol} API call to IXP Manager.
# Any local changes made to this script will be lost.
#
# See: https://docs.ixpmanager.org/latest/features/nagios/
#
# You should not need to edit these files - instead use your own custom skins. If
# you can't effect the changes you need with skinning, consider posting to the mailing
# list to see if it can be achieved / incorporated.
#
# VLAN id: {{.Vlan.ID}}; protocol: ipv{{.Protocol}}; tag: {{.Vlan.Number}}; name: {{.Vlan.Name}}.
#
# Generated: {{now}}
#
#
# The following objects are used by inheritance here and need to be defined by your own configuration:
#
# 1. Host definition:    {{.HostDefinition}};
# 2. Service definition: {{.ServiceDefinition}}; and
# 3. Ping service definition: {{.PingServiceDefinition}}.
#
# You would create these yourself by creating a configuration file containing something like:
#
# define host {
#     name                    {{.HostDefinition}}#     check_command           check-host-alive
#     check_period            24x7
#     max_check_attempts      10
#     notification_interval   120
#     notification_period     24x7
#     notification_options    d,u,r
#     contact_groups          admins
#     register                0
# }
#
#
# define service {
#     name                    {{.ServiceDefinition}}#     check_period            24x7
#     max_check_attempts      10
#     check_interval          5
#     retry_check_interval    1
#     contact_groups          admins
#     notification_interval   120
#     notification_period     24x7
#     notification_options    w,u,c,r
#     register                0
# }
#
# define service {
#     name                    {{.PingServiceDefinition}}#     use                     {{.ServiceDefinition}}#     service_description     PING
#     check_command           check_ping!250.0,20%!500.0,60%
#     register                0
# }
#
# define service {
#     name                    {{.PingBusyServiceDefinition}}#     use                     {{.ServiceDefinition}}#     service_description     PING-Busy
#     check_command           check_ping!1000.0,80%!2000.0,90%
#     register                0
# }

`

// ---------------------------------------------------------------------------
// switches
// ---------------------------------------------------------------------------

// Switches renders nagios/switches/{infra}[/{template}].
func (g *Generator) Switches(ctx context.Context, infraID int64, opt Options) (string, error) {
	infra, err := g.St.Infra.InfraByID(ctx, infraID)
	if err != nil {
		return "", fmt.Errorf("Unknown infrastructure")
	}
	hostDef := opt.HostDefinition
	if hostDef == "" {
		hostDef = DefSwitchHost
	}
	sw, err := g.St.Infra.SwitchesForInfraWithHierarchy(ctx, infraID)
	if err != nil {
		return "", err
	}
	type swRow struct {
		*store.SwitchHierarchy
		Skip     bool
		Colo     string
		LocName  string
		LocShort string
	}
	rows := []swRow{}
	var all []string
	locations := map[string][]string{}
	var locOrder []string
	vendors := map[string]map[string][]string{}
	var vendorOrder []string
	for i := range sw {
		s := &sw[i]
		r := swRow{SwitchHierarchy: s}
		if !s.IsActive() {
			r.Skip = true
			rows = append(rows, r)
			continue
		}
		vshort := ""
		if s.Vendor != nil {
			vshort = s.Vendor.Shortname.String
		}
		if vendors[vshort] == nil {
			vendors[vshort] = map[string][]string{}
			vendorOrder = append(vendorOrder, vshort)
		}
		vendors[vshort]["switches"] = append(vendors[vshort]["switches"], s.Hostname.String)
		vendors[vshort]["model:"+s.Model.String] = append(vendors[vshort]["model:"+s.Model.String], s.Hostname.String)
		if s.Cabinet != nil {
			r.Colo = s.Cabinet.Colocation.String
		}
		if s.Location != nil {
			r.LocName = s.Location.Name.String
			r.LocShort = s.Location.Shortname.String
			if _, ok := locations[r.LocShort]; !ok {
				locOrder = append(locOrder, r.LocShort)
			}
			locations[r.LocShort] = append(locations[r.LocShort], s.Hostname.String)
		} else if _, ok := locations[""]; !ok {
			locOrder = append(locOrder, "")
			locations[""] = []string{}
		}
		all = append(all, s.Hostname.String)
		rows = append(rows, r)
	}
	vgs := []vgroup{}
	for _, v := range vendorOrder {
		vg := vgroup{Shortname: v, Switches: sortCopy(vendors[v]["switches"])}
		var models []string
		for k := range vendors[v] {
			if strings.HasPrefix(k, "model:") {
				models = append(models, k)
			}
		}
		sort.Strings(models)
		for _, mk := range models {
			m := strings.TrimPrefix(mk, "model:")
			vg.Models = append(vg.Models, mgroup{Model: m, Name: sanitizeModel(m), Switches: sortCopy(vendors[v][mk])})
		}
		vgs = append(vgs, vg)
	}
	type lgroup struct{ Name, Members string }
	lgs := []lgroup{}
	for _, name := range locOrder {
		lgs = append(lgs, lgroup{Name: name, Members: strings.Join(sortCopy(locations[name]), "\x00")})
	}
	data := map[string]any{
		"Infra": map[string]any{"ID": infra.ID, "Name": infra.Name.String}, "HostDefinition": hostDef,
		"Switches": rows, "Locations": lgs, "All": sortCopy(all), "Vendors": vgs,
	}
	return render(switchesTmpl, data)
}

type vgroup struct {
	Shortname string
	Switches  []string
	Models    []mgroup
}

type mgroup struct {
	Model, Name string
	Switches    []string
}

func sanitizeModel(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

const switchesTmpl = `#
# This file contains Nagios configuration for production switches
#
# WARNING: this file is automatically generated using the
#   api/v4/nagios/switches/{infra} API call to IXP Manager.
#
# Any local changes made to this script will be lost.
#
# See: https://docs.ixpmanager.org/latest/features/nagios/
#
# You should not need to edit these files - instead use your own custom skins. If
# you can't effect the changes you need with skinning, consider posting to the mailing
# list to see if it can be achieved / incorporated.
#
# Infrastructure id: {{.Infra.ID}}; name: {{.Infra.Name}}.
#
# Generated: {{now}}
#
# The following objects are used by inheritance here and need to be defined by your own configuration:
#
# 1. Host definition:    {{.HostDefinition}};
#
# You would create these yourself by creating a configuration file containing something like:
#
# define host {
#     name                    {{.HostDefinition}}
#     check_command                   check-host-alive
#     max_check_attempts              3               ; number of not 'UP' checks to register as hard
#     check_interval                  5               ; time between checks
#     retry_interval                  1               ; time between checks if host is not 'UP'
#     check_period                    24x7
#     notification_interval           60
#     notification_period             24x7
#     notification_options            u,d,r
#     contact_groups                  admins
#     register                        0
# }
{{range .Switches}}{{if .Skip}}

## Skipping {{.Hostname.String}} as it is disabled

{{- else}}

#
# {{.Name.String}} - {{.Colo}}, {{.LocName}}.
#
{{- if .IPv4Addr.String}}
define host {
    use                     {{$.HostDefinition}}
    host_name               {{.Hostname.String}}
    alias                   {{.Name.String}}
    address                 {{.IPv4Addr.String}}
    _DBID                   {{.ID}}
}
{{- else}}
    # No IPv4 address for {{.Hostname.String}} so excluding from monitoring.
{{- end}}
{{- end}}
{{- end}}

{{range $i, $l := .Locations}}{{if eq $i 0}}

{{end}}
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###
### Group: by facility
###
###
###

{{- end}}
{{range .Locations}}
define hostgroup {
    hostgroup_name          ixp-switches-infraid-{{$.Infra.ID}}-{{.Name | lower}}
    alias                   IXP Switches at {{.Name}} on {{$.Infra.Name}}
    members                 {{softwrap1 (split .Members) 28}}
}

{{- end}}
{{if .Locations}}
{{- end}}
###############################################################################################
###
### Group: by infrastructure (all)
###
###
###

define hostgroup {
    hostgroup_name          ixp-production-switches-infraid-{{.Infra.ID}}
    alias                   IXP Production Switches on {{.Infra.Name}} (all on infraid-{{$.Infra.ID}})
    members                 {{softwrap1 .All 28}}
}

###############################################################################################
###
### Group: by vendor and model
###
###
###

{{range $v := .Vendors}}
###############################################################################################
### {{$v.Shortname}}
define hostgroup {
    hostgroup_name          ixp-switches-infraid-{{$.Infra.ID}}-{{$v.Shortname | lower}}
    alias                   IXP {{$v.Shortname}} Switches
    members                 {{softwrap1 $v.Switches 28}}
}
    {{range $m := $v.Models}}
define hostgroup {
    hostgroup_name          ixp-switches-infraid-{{$.Infra.ID}}-{{$v.Shortname | lower}}-{{$m.Model | sanitizemodel}}
    alias                   IXP {{$v.Shortname}} {{$m.Model}} Switches
    members                 {{softwrap1 $m.Switches 28}}
}
    {{- end}}
{{- end}}
`

// ---------------------------------------------------------------------------
// birdseye daemons
// ---------------------------------------------------------------------------

// ErrNoRouters mirrors "No routers for the provided VLAN ID / Bird's Eye API type."
var ErrNoRouters = fmt.Errorf("No routers for the provided VLAN ID / Bird's Eye API type.")

// ErrNoSuitableRouters mirrors birdseye-bgp-sessions "No suitable router(s) found."
var ErrNoSuitableRouters = fmt.Errorf("No suitable router(s) found.")

// BirdseyeDaemons renders nagios/birdseye-daemons[/{template}[/{vlan}]].
func (g *Generator) BirdseyeDaemons(ctx context.Context, vlanID int64, opt Options) (string, error) {
	hostDef, svcDef := opt.HostDefinition, opt.ServiceDefinition
	if hostDef == "" {
		hostDef = DefBirdHost
	}
	if svcDef == "" {
		svcDef = DefBirdService
	}
	routers, err := g.St.Routing.RoutersWithAPI(ctx, vlanID)
	if err != nil {
		return "", err
	}
	if len(routers) == 0 {
		return "", ErrNoRouters
	}
	hg := "bird-daemons"
	if vlanID != 0 {
		hg = fmt.Sprintf("bird-daemons-vlanid-%d", vlanID)
	}
	var hosts []string
	daemons := []models.Router{}
	for _, d := range routers {
		if !d.HasAPI() {
			continue
		}
		hosts = append(hosts, "bird-"+d.Handle)
		daemons = append(daemons, d)
	}
	data := map[string]any{"HostDefinition": hostDef, "ServiceDefinition": svcDef, "Daemons": daemons, "Hosts": sortCopy(hosts), "HGName": hg}
	return render(daemonsTmpl, data)
}

const daemonsTmpl = `#
# This file contains Nagios configuration for monitoring Birdseye daemons
#
# WARNING: this file is automatically generated using the
#   api/v4/nagios/switches/{infraid} API call to IXP Manager.
#
# Any local changes made to this script will be lost.
#
# See: https://docs.ixpmanager.org/latest/features/nagios/
#
# You should not need to edit these files - instead use your own custom skins. If
# you can't effect the changes you need with skinning, consider posting to the mailing
# list to see if it can be achieved / incorporated.
#
#
# Generated: {{now}}
#
#
# The following objects are used by inheritance here and need to be defined by your own configuration:
#
# 1. Host definition:    {{.HostDefinition}};
# 2. Service definition: {{.ServiceDefinition}}.
#
# You would create these yourself by creating a configuration file containing something like:
#
# define host {
#     name                    {{.HostDefinition}}
#     check_command           check-host-alive
#     check_period            24x7
#     max_check_attempts      10
#     notification_interval   120
#     notification_period     24x7
#     notification_options    d,u,r
#     contact_groups          admins
#     register                0
# }
#
#
# define service {
#     name                    {{.ServiceDefinition}}
#     service_description     Bird BGP Service
#     check_command           check_birdseye_daemon!$_HOSTAPIURL$
#     check_period            24x7
#     max_check_attempts      10
#     check_interval          5
#     retry_check_interval    1
#     contact_groups          admins
#     notification_interval   120
#     notification_period     24x7
#     notification_options    w,u,c,r
#     register                0
# }
#
{{range .Daemons}}
define host     {
        use                     {{$.HostDefinition}}
        host_name               bird-{{.Handle}}
        alias                   {{.Name}}
        address                 {{.MgmtHost}}
        _apiurl                 {{.API.String}}
}

define service     {
    use                     {{$.ServiceDefinition}}
    host_name               bird-{{.Handle}}
}
{{- end}}

{{range $i, $h := .Hosts}}{{if eq $i 0}}
{{- end}}
{{- end}}


###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################

define hostgroup {
    hostgroup_name          {{.HGName}}
    alias                   Individual Bird Daemons
    members                 {{softwrap1 .Hosts 28}}
}

### END ###
`

// ---------------------------------------------------------------------------
// birdseye bgp sessions
// ---------------------------------------------------------------------------

// BGPSessions renders nagios/birdseye-bgp-sessions/{vlan}/{protocol}/{type}[/{template}].
func (g *Generator) BGPSessions(ctx context.Context, vlanID int64, protocol, typ int, opt Options) (string, error) {
	if protocol != 4 && protocol != 6 {
		return "", fmt.Errorf("Unknown protocol")
	}
	typeName, ok := models.RouterTypes[typ]
	if !ok {
		return "", fmt.Errorf("Unknown router type")
	}
	routers, err := g.St.Routing.RoutersForVlan(ctx, vlanID, typ, protocol, false)
	if err != nil {
		return "", err
	}
	if len(routers) == 0 {
		return "", ErrNoSuitableRouters
	}
	svcDef := opt.BGPServiceDefinition
	if svcDef == "" {
		svcDef = DefBGPSessionSvc
	}
	vlan, _ := g.St.Interfaces.VlanByID(ctx, vlanID)
	vlanName := ""
	if vlan != nil {
		vlanName = vlan.Name.String
	}
	rows, err := g.St.Interfaces.ForProto(ctx, vlanID, protocol, models.PIStatusConnected)
	if err != nil {
		return "", err
	}
	type row struct {
		store.ForProtoRow
		Skip     string
		Hostname string
		Protocol string
	}
	out := []row{}
	var all []string
	byrouter := map[string][]string{}
	var routerOrder []string
	for _, v := range rows {
		r := row{ForProtoRow: v}
		switch {
		case !v.Enabled || v.Address.String == "":
			r.Skip = fmt.Sprintf("ipv%d not enabled / no address configured, skipping", protocol)
		case typ == models.RouterTypeRouteServer && !v.RSClient:
			r.Skip = "not enabled as an rsclient, skipping"
		case typ == models.RouterTypeRouteCollector && !v.MonitorRCBGP:
			r.Skip = "not enabled for route collector session monitoring, skipping"
		case typ == models.RouterTypeAS112 && !v.AS112Client:
			r.Skip = "not enabled for as112, skipping"
		case typ == models.RouterTypeOther:
			r.Skip = "unsupported router type, skipping"
		}
		if r.Skip == "" {
			r.Hostname = Hostname(v.AbrevCName.String, v.Autsys.Int64, protocol, v.Vid, v.Vliid)
			if typ == models.RouterTypeRouteServer {
				r.Protocol = fmt.Sprintf("pb_%04d_as%d", v.Vliid, v.Autsys.Int64)
			} else {
				r.Protocol = fmt.Sprintf("pb_as%d_vli%d_ipv%d", v.Autsys.Int64, v.Vliid, protocol)
			}
			all = append(all, r.Hostname)
			for _, rt := range routers {
				if rt.Quarantine {
					continue
				}
				if _, ok := byrouter[rt.Handle]; !ok {
					routerOrder = append(routerOrder, rt.Handle)
				}
				byrouter[rt.Handle] = append(byrouter[rt.Handle], r.Hostname)
			}
		}
		out = append(out, r)
	}
	typeShort := map[int]string{1: "rs", 2: "rc", 3: "as112", 99: "other"}[typ]
	type rg struct{ Handle, Members string }
	rgs := []rg{}
	for _, k := range routerOrder {
		rgs = append(rgs, rg{Handle: k, Members: strings.Join(sortCopy(byrouter[k]), "\x00")})
	}
	data := map[string]any{
		"Vlan": map[string]any{"ID": vlanID, "Name": vlanName}, "Protocol": protocol, "TypeName": typeName, "TypeShort": typeShort,
		"ServiceDefinition": svcDef, "VLIs": out, "Routers": routers, "All": sortCopy(all), "ByRouter": rgs,
	}
	return render(bgpTmpl, data)
}

const bgpTmpl = `#
# This file contains Nagios configuration for monitoring Birdseye BGP sessions
#
# WARNING: this file is automatically generated using the
#   api/v4/nagios/birdseye-bgp-sessions/{vlanid}/{protocol}/{type} API call to IXP Manager.
#
# Any local changes made to this script will be lost.
#
# See: https://docs.ixpmanager.org/latest/features/nagios/
#
# You should not need to edit these files - instead use your own custom skins. If
# you can't effect the changes you need with skinning, consider posting to the mailing
# list to see if it can be achieved / incorporated.
#
# For VLAN id {{.Vlan.ID}} - {{.Vlan.Name}}; ipv{{.Protocol}}; type: {{.TypeName}}
#
# Generated: {{now}}
#
#
# The following objects are used by inheritance here and need to be defined by your own configuration:
#
# 1. Service definition: {{.ServiceDefinition}}.
#
#
# define service {
#     name                    {{.ServiceDefinition}}
#     service_description     Member Bird BGP Sessions
#     check_period            24x7
#     max_check_attempts      10
#     check_interval          5
#     retry_check_interval    1
#     contact_groups          admins
#     notification_interval   120
#     notification_period     24x7
#     notification_options    w,u,c,r
#     register                0
#     check_command           check_birdseye_bgp_session!$_SERVICEAPI_URL!$_SERVICEPROTOCOL
# }
#
# You will also need a check command:
#
# define command{
#     command_name    check_birdseye_bgp_session
#     command_line    /path/to/nagios-check-birdseye-bgp-sessions.php -a $ARG1$ -p $ARG2$ -n
# }
#
{{range $vli := .VLIs}}

###############################################################################################
###
### {{$.TypeName}} Sessions for {{$vli.CName.String}}
###
### {{$vli.LocationName.String}} / {{$vli.AbrevCName.String}} / {{$vli.Sname.String}}.
###
{{- if $vli.Skip}}

 ## {{$vli.Skip}}

{{- else}}
{{- range $r := $.Routers}}{{if not $r.Quarantine}}
### Router: {{$r.Name}} / {{$r.PeeringIP}}.
define service     {
    use                     {{$.ServiceDefinition}}
    host_name               {{$vli.Hostname}}
    service_description     BGP session to {{$r.Handle}}
    _api_url                {{$r.API.String}}
    _protocol               {{$vli.Protocol}}
}
    {{- end}}{{- end}}
{{- end}}
{{- end}}

{{range $i, $r := .ByRouter}}{{if eq $i 0}}

{{- end}}
{{- end}}

###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###############################################################################################
###
### Group: by VLAN
###
###
###

define hostgroup {
    hostgroup_name  birdseye-{{.TypeShort}}-bgp-sessions-vlanid-{{.Vlan.ID}}-ipv{{.Protocol}}-all
    alias           All Birdseye {{.TypeName}} IPv{{.Protocol}} Sessions for VLAN {{.Vlan.Name}}
    members         {{softwrap1 .All 20}}
}

###############################################################################################
###
### Group: by router
###
###
###

{{range .ByRouter}}
define hostgroup {
    hostgroup_name  birdseye-{{$.TypeShort}}-bgp-sessions-vlanid-{{$.Vlan.ID}}-ipv{{$.Protocol}}-{{.Handle}}
    alias           All Birdseye {{$.TypeName}} IPv{{$.Protocol}} Sessions for VLAN {{$.Vlan.Name}} on {{.Handle}}.
    members         {{softwrap1 (split .Members) 20}}
}

{{- end}}
### END ###
`
