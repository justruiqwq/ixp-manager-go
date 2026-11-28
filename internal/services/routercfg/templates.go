package routercfg

import "strings"

// Templates ported from resources/views/api/v4/router/**. Each composite
// template mirrors standard.foil.php's insert() order. Per-neighbour data
// comes from tmplInt (see routercfg.go); FirstForASN marks the first VLI of
// an ASN so filters are defined once per ASN.

const headerCommon = `# standardise time formats:
timeformat base         iso long;
timeformat log          iso long;
timeformat protocol     iso long;
timeformat route        iso long;


log "/var/log/bird/{{.Handle}}.log" all;
log syslog name "bird-{{.Handle}}" all;
`

const martians6 = `        martians = [
                ::/0,                   # Default (can be advertised as a route in BGP to peers if desired)
                ::/96,                  # IPv4-compatible IPv6 address - deprecated by RFC4291
                ::/128,                 # Unspecified address
                ::1/128,                # Local host loopback address
                ::ffff:0.0.0.0/96+,     # IPv4-mapped addresses
                ::224.0.0.0/100+,       # Compatible address (IPv4 format)
                ::127.0.0.0/104+,       # Compatible address (IPv4 format)
                ::0.0.0.0/104+,         # Compatible address (IPv4 format)
                ::255.0.0.0/104+,       # Compatible address (IPv4 format)
                0000::/8+,              # Pool used for unspecified, loopback and embedded IPv4 addresses
                0200::/7+,              # OSI NSAP-mapped prefix set (RFC4548) - deprecated by RFC4048
                3ffe::/16+,             # Former 6bone, now decommissioned
                2001:db8::/32+,         # Reserved by IANA for special purposes and documentation
                2002:e000::/20+,        # Invalid 6to4 packets (IPv4 multicast)
                2002:7f00::/24+,        # Invalid 6to4 packets (IPv4 loopback)
                2002:0000::/24+,        # Invalid 6to4 packets (IPv4 default)
                2002:ff00::/24+,        # Invalid 6to4 packets
                2002:0a00::/24+,        # Invalid 6to4 packets (IPv4 private 10.0.0.0/8 network)
                2002:ac10::/28+,        # Invalid 6to4 packets (IPv4 private 172.16.0.0/12 network)
                2002:c0a8::/32+,        # Invalid 6to4 packets (IPv4 private 192.168.0.0/16 network)
                fc00::/7+,              # Unicast Unique Local Addresses (ULA) - RFC 4193
                fe80::/10+,             # Link-local Unicast
                fec0::/10+,             # Site-local Unicast - deprecated by RFC 3879 (replaced by ULA)
                ff00::/8+               # Multicast
        ];`

const martians4 = `        martians = [
                0.0.0.0/32-,            # rfc5735 Special Use IPv4 Addresses
                0.0.0.0/0{0,7},         # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
                10.0.0.0/8+,            # rfc1918 Address Allocation for Private Internets
                100.64.0.0/10+,         # rfc6598 IANA-Reserved IPv4 Prefix for Shared Address Space
                127.0.0.0/8+,           # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
                169.254.0.0/16+,        # rfc3927 Dynamic Configuration of IPv4 Link-Local Addresses
                172.16.0.0/12+,         # rfc1918 Address Allocation for Private Internets
                192.0.0.0/24+,          # rfc6890 Special-Purpose Address Registries
                192.0.2.0/24+,          # rfc5737 IPv4 Address Blocks Reserved for Documentation
                192.168.0.0/16+,        # rfc1918 Address Allocation for Private Internets
                198.18.0.0/15+,         # rfc2544 Benchmarking Methodology for Network Interconnect Devices
                198.51.100.0/24+,       # rfc5737 IPv4 Address Blocks Reserved for Documentation
                203.0.113.0/24+,        # rfc5737 IPv4 Address Blocks Reserved for Documentation
                224.0.0.0/4+,           # rfc1112 Host Extensions for IP Multicasting
                240.0.0.0/4+            # rfc6890 Special-Purpose Address Registries
        ];`

// avoidMartians returns the avoid_martians function for the protocol.
func avoidMartians(v6 bool, withFilterLen bool, minLen int) string {
	list := martians4
	if v6 {
		list = martians6
	}
	return `
# This function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
function avoid_martians()
prefix set martians;
{
` + list + `

        # Avoid RFC1918 and similar networks
        if net ~ martians then
                return false;

        return true;
}
`
}

// martiansCollectorV1 renders avoid_martians_v4()/v6() with the IANA lists
// used by the bird v1 collector and AS112 templates.
func martiansCollectorV1(v6 bool, minLen int) string {
	n := minLen + 1
	if v6 {
		if minLen >= 128 {
			n = 128
		}
		return `function avoid_martians_v6()
prefix set martiansv6;
{
        # This list of martians is obtained from the IANA IPv6
        # Special-Purpose Address Registry:
        # http://www.iana.org/assignments/iana-ipv6-special-registry
` + strings.Replace(martiansCollector6, "{n,128}", "{"+itoa(n)+",128}", 1) + `
        # Avoid RFC1918 and similar networks
        if net ~ martiansv6 then
                return false;
        return true;
}
filter f_import_policy_v6
{
        if !(avoid_martians_v6()) then
                reject;
        accept;
}
`
	}
	if minLen >= 32 {
		n = 32
	}
	return `function avoid_martians_v4()
prefix set martiansv4;
{
        # This list of martians is obtained from the IANA IPv4
        # Special-Purpose Address Registry:
        # http://www.iana.org/assignments/iana-ipv4-special-registry
` + strings.Replace(martiansCollector4, "__MINLEN__", itoa(n), 1) + `
        # Avoid RFC1918 and similar networks
        if net ~ martiansv4 then
                return false;
        return true;
}
filter f_import_policy_v4
{
        if !(avoid_martians_v4()) then
                reject;
        accept;
}
`
}

// importPreExtra is the collector/bird2/import-pre-extra stub output.
const importPreExtra = `    # From: api/v4/router/collector/bird2/import-pre-extra)
    # This file can be skinned to add custom config to
    # the fn_import function here. For example, INEX uses
    # it to tag routes learnt from our own route servers
    # with an information community and accept them as is.
`

// communityDefinitions uses asnDef ("routeserverasn" or "routerasn").
// collector=true selects the route collector variant (IXP_LC_INFO_IRRDB_INVALID
// + IXP_LC_INFO_FROM_IXROUTESERVER, no export-to-master filter).
func communityDefinitions(asnDef string, withIRRDBInvalid, collector bool) string {
	s := strings.ReplaceAll(communityDefinitionsTmpl, "{{asnDef}}", asnDef)
	if collector {
		s = strings.Replace(s, "define IXP_LC_INFO_IRRDB_VALID         = ( "+asnDef+", 1001, 1  );\n", "define IXP_LC_INFO_IRRDB_INVALID       = ( "+asnDef+", 1001, 0  );\ndefine IXP_LC_INFO_IRRDB_VALID         = ( "+asnDef+", 1001, 1  );\n", 1)
		s = strings.Replace(s, "define IXP_LC_INFO_SAME_AS_NEXT_HOP = ( "+asnDef+", 1001, 1200 );\n",
			"define IXP_LC_INFO_FROM_IXROUTESERVER = ( "+asnDef+", 1001, 1100 );\ndefine IXP_LC_INFO_SAME_AS_NEXT_HOP = ( "+asnDef+", 1001, 1200 );\n", 1)
		if i := strings.Index(s, "# ( "+asnDef+", 1010, peerasn )"); i >= 0 {
			s = strings.TrimRight(s[:i], "\n") + "\n"
		}
	} else if withIRRDBInvalid {
		s = strings.Replace(s, "# Informational prefixes\n", "# Informational prefixes\ndefine IXP_LC_INFO_IRRDB_INVALID       = ( "+asnDef+", 1001, 0  );\n", 1)
	}
	return s
}

const communityDefinitionsTmpl = `########################################################################################
########################################################################################
#
# Community filtering definitions for use with looking glasses
#
# Current implementation based on:
#
# https://github.com/euro-ix/rs-workshop-july-2017/wiki/Route-Server-BGP-Community-usage
#
########################################################################################
########################################################################################
# These will all be filtered and not piped to the master table:
define IXP_LC_FILTERED_PREFIX_LEN_TOO_LONG      = ( {{asnDef}}, 1101, 1  );
define IXP_LC_FILTERED_PREFIX_LEN_TOO_SHORT     = ( {{asnDef}}, 1101, 2  );
define IXP_LC_FILTERED_BOGON                    = ( {{asnDef}}, 1101, 3  );
define IXP_LC_FILTERED_BOGON_ASN                = ( {{asnDef}}, 1101, 4  );
define IXP_LC_FILTERED_AS_PATH_TOO_LONG         = ( {{asnDef}}, 1101, 5  );
define IXP_LC_FILTERED_AS_PATH_TOO_SHORT        = ( {{asnDef}}, 1101, 6  );
define IXP_LC_FILTERED_FIRST_AS_NOT_PEER_AS     = ( {{asnDef}}, 1101, 7  );
define IXP_LC_FILTERED_NEXT_HOP_NOT_PEER_IP     = ( {{asnDef}}, 1101, 8  );
define IXP_LC_FILTERED_IRRDB_PREFIX_FILTERED    = ( {{asnDef}}, 1101, 9  );
define IXP_LC_FILTERED_IRRDB_ORIGIN_AS_FILTERED = ( {{asnDef}}, 1101, 10 );
define IXP_LC_FILTERED_PREFIX_NOT_IN_ORIGIN_AS  = ( {{asnDef}}, 1101, 11 );
define IXP_LC_FILTERED_RPKI_UNKNOWN             = ( {{asnDef}}, 1101, 12 );
define IXP_LC_FILTERED_RPKI_INVALID             = ( {{asnDef}}, 1101, 13 );
define IXP_LC_FILTERED_TRANSIT_FREE_ASN         = ( {{asnDef}}, 1101, 14 );
define IXP_LC_FILTERED_TOO_MANY_COMMUNITIES     = ( {{asnDef}}, 1101, 15 );
# Informational prefixes
define IXP_LC_INFO_RPKI_VALID       = ( {{asnDef}}, 1000, 1  );
define IXP_LC_INFO_RPKI_UNKNOWN     = ( {{asnDef}}, 1000, 2  );
define IXP_LC_INFO_RPKI_NOT_CHECKED = ( {{asnDef}}, 1000, 3  );
define IXP_LC_INFO_IRRDB_VALID         = ( {{asnDef}}, 1001, 1  );
define IXP_LC_INFO_IRRDB_NOT_CHECKED   = ( {{asnDef}}, 1001, 2  );
define IXP_LC_INFO_IRRDB_MORE_SPECIFIC = ( {{asnDef}}, 1001, 3  );
define IXP_LC_INFO_IRRDB_FILTERED_LOOSE  = ( {{asnDef}}, 1001, 1000 );
define IXP_LC_INFO_IRRDB_FILTERED_STRICT = ( {{asnDef}}, 1001, 1001 );
define IXP_LC_INFO_IRRDB_PREFIX_EMPTY    = ( {{asnDef}}, 1001, 1002 );
define IXP_LC_INFO_SAME_AS_NEXT_HOP = ( {{asnDef}}, 1001, 1200 );
# ( {{asnDef}}, 1010, peerasn ) -> route learnt from peerasn via {{asnDef}}
# ( {{asnDef}}, 1011, originasn ) -> route origin asn via {{asnDef}}
# And the filter for examining routes in the peers import table being exported
# to the master table
filter f_export_to_master
{
    if bgp_large_community ~ [( {{asnDef}}, 1101, * )] then reject;
    accept;
}
`

// communityFilter is the standard IXP community filter (route server).
const communityFilter = `
########################################################################################
########################################################################################
#
# Standard IXP community filter
#
########################################################################################
########################################################################################
function ixp_community_filter(int peerasn){{if .Y2025}} -> bool{{end}}
{
    if !(source = RTS_BGP) then
            return false;
{{- if .Router.BgpLC}}
    # AS path prepending
    if (routeserverasn, 103, peerasn) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
    } else if (routeserverasn, 102, peerasn) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
    } else if (routeserverasn, 101, peerasn) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
    } else if (routeserverasn, 103, 0) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
    } else if (routeserverasn, 102, 0) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
        bgp_path.prepend( bgp_path.first );
    } else if (routeserverasn, 101, 0) ~ bgp_large_community then {
        bgp_path.prepend( bgp_path.first );
    }
    # support for BGP Large Communities
    if (routeserverasn, 0, peerasn) ~ bgp_large_community then
            return false;
    if (routeserverasn, 1, peerasn) ~ bgp_large_community then
            return true;
    if (routeserverasn, 0, 0) ~ bgp_large_community then
            return false;
    if (routeserverasn, 1, 0) ~ bgp_large_community then
            return true;
{{- end}}
    # it's unwise to conduct a 32-bit check on a 16-bit value
    if routeserverasn > 65535 || peerasn > 65535 then
            return true;
{{- if le .Router.ASN 65535}}
    # Implement widely used community filtering schema.
    if (0, peerasn) ~ bgp_community then
            return false;
    if (routeserverasn, peerasn) ~ bgp_community then
            return true;
    if (0, routeserverasn) ~ bgp_community then
            return false;
{{- end}}
    return true;
}
`

// rpkiTmpl is the RPKI protocol block + filter_rpki().
const rpkiTmpl = `
########################################################################################
########################################################################################
#
# RPKI protocol configuration
#
########################################################################################
########################################################################################

{{- if and .Router.RPKI .RPKITrusted}}

roa{{.Router.Protocol}} table t_roa;

protocol rpki rpki1 {

    roa{{.Router.Protocol}} { table t_roa; };

    remote "{{.RPKIHost1}}" port {{.RPKIPort1}};
{{- if and .Y2025 .RPKIMin1}}
    min version {{.RPKIMin1}};
{{- end}}
{{- if and .Y2025 .RPKIMax1}}
    max version {{.RPKIMax1}};
{{- end}}

}

{{- if .RPKIHost2}}

protocol rpki rpki2 {

    roa{{.Router.Protocol}} { table t_roa; };

    remote "{{.RPKIHost2}}" port {{.RPKIPort2}};
{{- if and .Y2025 .RPKIMin2}}
    min version {{.RPKIMin2}};
{{- end}}
{{- if and .Y2025 .RPKIMax2}}
    max version {{.RPKIMax2}};
{{- end}}

}

{{- end}}
/*
 * RPKI check for the path
 *
 * return: true means the filter should stop processing, false means keep processing
 */
function filter_rpki(){{if .Y2025}} -> bool{{end}}
{
    # RPKI check
    if( roa_check( t_roa ) = ROA_INVALID ) then {
        print "Tagging invalid ROA ", net, " for ASN ", bgp_path.last;
        bgp_large_community.add( IXP_LC_FILTERED_RPKI_INVALID );
        return true;
    }

    if( roa_check( t_roa ) = ROA_VALID ) then {
        bgp_large_community.add( IXP_LC_INFO_RPKI_VALID );
        return true;
    }

    # RPKI unknown, keep checking and mark as unknown
    bgp_large_community.add( IXP_LC_INFO_RPKI_UNKNOWN );

    return false;
}

{{- else if .Router.RPKI}}

{{.RPKIMissingComment}}

{{- else}}

# RPKI not enabled for this router

{{- end}}
`

// transitTmpl renders the transit ASN filter.
const transitTmpl = `
########################################################################################
########################################################################################
#
# Filter known transit networks
#
# Inspired by: http://bgpfilterguide.nlnog.net/guides/no_transit_leaks/
#
########################################################################################
########################################################################################

# Filtering the following ASNs:
#
{{- range .Transit}}
# {{.ASN}} - {{.Desc}}
{{- end}}
{{- if .Transit}}
define TRANSIT_ASNS = [ {{ transitList .Transit }} ];
function filter_has_transit_path(){{if .Y2025}} -> bool{{end}}
{{- if .Y2025}}
{
    int set transit_asns = TRANSIT_ASNS;
{{- else}}
int set transit_asns;
{
    transit_asns = TRANSIT_ASNS;
{{- end}}
    if (bgp_path ~ transit_asns) then {
        bgp_large_community.add( IXP_LC_FILTERED_TRANSIT_FREE_ASN );
        return true;
    }
    return false;
}
{{- else}}
# .env file has disabled transit ASN filtering with an empty IXP_NO_TRANSIT_ASNS_OVERRIDE setting:
function filter_has_transit_path(){{if .Y2025}} -> bool{{end}}
{
    return false;
}
{{- end}}
`

const serverHeader = `
#
# Bird v2 {{if .Y2025}}(2025) {{end}}Route Server configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten. Please see:
#
# https://docs.ixpmanager.org/latest/features/route-servers/
#
# Generated: {{.Generated}}
#

# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommon + `
define routeserverasn     = {{.Router.ASN}};
define routeserveraddress = {{.Router.PeeringIP}};


router id {{.Router.RouterID}};

# ignore interface up/down events
protocol device { }
{{.AvoidMartians}}
`

const serverNeighborTemplate = `
########################################################################################
########################################################################################
#
# Route Server client configuration
#
########################################################################################
########################################################################################


template bgp tb_rsclient {
    local as routeserverasn;
    source address routeserveraddress;
    strict bind yes;

    # give RPKI-RTR a chance to start and populate
    # (RPKI is /really/ quick)
    connect delay time 30;

{{- if .Router.RFC1997Pass}}
    interpret communities off;  # enable rfc1997 well-known community pass through
{{- end}}

    {{.Ipproto}} {
        export all;
    };

    rs client;
}
`

const collectorHeader = `
#
# Bird v2 {{if .Y2025}}(2025) {{end}}Route Collector configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#

# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommon + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

protocol device { }
{{.AvoidMartians}}
`

const as112Header = `
#
# Bird AS112 configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#
# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}}) - IPv{{.Router.Protocol}}
` + headerCommon + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

protocol kernel {
    ipv{{.Router.Protocol}} {
        export all;
    };
    scan time 120;
    netlink rx buffer 1703936;
}
protocol device {
    scan time 10;
}
{{.AvoidMartians}}
protocol static static_as112 {
{{- if eq .Router.Protocol 4}}
    ipv4;
    route 192.175.48.0/24 blackhole;
    route 192.31.196.0/24 blackhole;
{{- else}}
    ipv6;
    route 2620:4f:8000::/48 blackhole;
    route 2001:4:112::/48 blackhole;
{{- end}}
}
`

// serverNeighbors is the per-neighbour block for the route server.
const serverNeighbors = `
########################################################################################
########################################################################################
#
# Route server clients
#
########################################################################################
########################################################################################
{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}
{{- if .FirstForASN}}
########################################################################################
########################################################################################
###
### AS{{.Autsys}} - {{.CName}} - VLAN Interface #{{.Vliid}}
{{$.Ipproto}} table t_{{.FVliid}}_as{{.Autsys}};
filter f_import_as{{.Autsys}}
{{- if $.Y2025}}
{
    prefix set allnet;
    ip set allips;
    int set allas;
{{- else}}
prefix set allnet;
ip set allips;
int set allas;
{
{{- end}}
{{.UIImport}}
    # RFC 8326 - facilitate Graceful BGP Session Shutdown
    if (65535, 0) ~ bgp_community then bgp_local_pref = 0;
    # Filter small prefixes
{{- if eq $.Router.Protocol 6}}
    if ( net ~ [ ::/0{{"{"}}{{$.MinLenPlus1}},128} ] ) then {
{{- else}}
    if ( net ~ [ 0.0.0.0/0{{"{"}}{{$.MinLenPlus1}},32} ] ) then {
{{- end}}
        bgp_large_community.add( IXP_LC_FILTERED_PREFIX_LEN_TOO_LONG );
        accept;
    }
    if !(avoid_martians()) then {
        bgp_large_community.add( IXP_LC_FILTERED_BOGON );
        accept;
    }
    # Belt and braces: must have at least one ASN in the path
    if( bgp_path.len < 1 ) then {
        bgp_large_community.add( IXP_LC_FILTERED_AS_PATH_TOO_SHORT );
        accept;
    }
    # Peer ASN == route's first ASN?
    if (bgp_path.first != {{.Autsys}} ) then {
        bgp_large_community.add( IXP_LC_FILTERED_FIRST_AS_NOT_PEER_AS );
        accept;
    }
    # set of all IPs this ASN uses to peer with on this VLAN
    allips = [ {{.AllPeeringIPsJoined}} ];
    # Prevent BGP NEXT_HOP Hijacking
    if !( from = bgp_next_hop ) then {
        # need to differentiate between same ASN next hop or actual next hop hijacking
        if( bgp_next_hop ~ allips ) then {
            bgp_large_community.add( IXP_LC_INFO_SAME_AS_NEXT_HOP );
        } else {
            # looks like hijacking (intentional or not)
            bgp_large_community.add( IXP_LC_FILTERED_NEXT_HOP_NOT_PEER_IP );
            accept;
        }
    }
    # Filter Known Transit Networks
    if filter_has_transit_path() then accept;
    # Belt and braces: no one needs an ASN path with > 64 hops, that's just broken
    if( bgp_path.len > 64 ) then {
        bgp_large_community.add( IXP_LC_FILTERED_AS_PATH_TOO_LONG );
        accept;
    }
{{- if .IrrdbFilter}}
    allas = [ {{.AllASNs}}
    ];
    # Ensure origin ASN is in the neighbors AS-SET
    if !(bgp_path.last_nonaggregated ~ allas) then {
        bgp_large_community.add( IXP_LC_FILTERED_IRRDB_ORIGIN_AS_FILTERED );
        accept;
    }
{{- end}}
{{- if and $.Router.RPKI $.RPKITrusted}}
    # RPKI test - if it's INVALID or VALID, we are done
    if filter_rpki() then accept;
{{- else}}
    # Skipping RPKI check -> RPKI not enabled / configured correctly.
    bgp_large_community.add( IXP_LC_INFO_RPKI_NOT_CHECKED );
{{- end}}
{{- if .IrrdbFilter}}
{{- if .AllNet}}
    allnet = [ {{.AllNet}}
    ];
    if ! (net ~ allnet) then {
        bgp_large_community.add( IXP_LC_FILTERED_IRRDB_PREFIX_FILTERED );
        bgp_large_community.add( {{if .RSMoreSpecifics}}IXP_LC_INFO_IRRDB_FILTERED_LOOSE{{else}}IXP_LC_INFO_IRRDB_FILTERED_STRICT{{end}} );
        accept;
    } else {
        bgp_large_community.add( IXP_LC_INFO_IRRDB_VALID );
    }
{{- else}}
    # Deny everything because the IRR database returned nothing
    bgp_large_community.add( IXP_LC_FILTERED_IRRDB_PREFIX_FILTERED );
    bgp_large_community.add( IXP_LC_INFO_IRRDB_PREFIX_EMPTY );
    accept;
{{- end}}
{{- else}}
    # This ASN was configured not to use IRRDB filtering
    bgp_large_community.add( IXP_LC_INFO_IRRDB_NOT_CHECKED );
{{- end}}
    accept;
}
# The route server export filter exists as the export gateway on the BGP protocol.
#
# Remember that standard IXP community filtering has already happened on the
# master -> bgp protocol pipe.
filter f_export_as{{.Autsys}}{
    # we should strip our own communities which we used for the looking glass and filtering
    bgp_large_community.delete( [( routeserverasn, *, * )] );
{{- if le $.Router.ASN 65535}}
    bgp_community.delete( [( routeserverasn, * )] );
{{- end}}
{{.UIExport}}
{{.SkinExport}}
    # default position is to accept:
    accept;
}
{{- end}}
protocol pipe pp_{{.FVliid}}_as{{.Autsys}} {
        description "Pipe for AS{{.Autsys}} - {{.CName}} - VLAN Interface {{.Vliid}}";
        table master{{$.Router.Protocol}};
        peer table t_{{.FVliid}}_as{{.Autsys}};
        import filter f_export_to_master;
        export where ixp_community_filter({{.Autsys}});
}
protocol bgp pb_{{.FVliid}}_as{{.Autsys}} from tb_rsclient {
        description "AS{{.Autsys}} - {{.CName}}";
        neighbor {{.Address}} as {{.Autsys}};
{{- if eq $.Env "vagrant"}}
        strict bind yes; # Needed to bind multiple listeners on the same machine / loopback interface
        multihop;        # needed for loopback interface binding
{{- end}}
        {{$.Ipproto}} {
            import limit {{.MaxPrefixes}} action restart;
            import filter f_import_as{{.Autsys}};
            table t_{{.FVliid}}_as{{.Autsys}};
            export filter f_export_as{{.Autsys}};
        };
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}        password "{{.Bgpmd5secret}}";{{if $.Y2025}}
        authentication md5;{{end}}
{{end}}}
{{- end}}
{{- end}}
`

// serverBird2 composes the Bird v2 route server configuration.
var serverBird2 = serverHeader + `
{{.CommunityDefs}}
` + communityFilter + rpkiTmpl + transitTmpl + serverNeighborTemplate + serverNeighbors + `
##
## END_OF_CONFIG_MARKER_FOR_{{.Handle}}
##
`

// headerCommonV1 is the bird v1 header tail (log syslog all + listen bgp).
const headerCommonV1 = `# standardise time formats:
timeformat base         iso long;
timeformat log          iso long;
timeformat protocol     iso long;
timeformat route        iso long;
log "/var/log/bird/{{.Handle}}.log" all;
log syslog all;
`

// martiansWithLenV1 returns the bird v1 martians list (which embeds the
// small-prefix filter line second) for the protocol.
func martiansWithLenV1(v6 bool, minLen int) string {
	n := minLen + 1
	if v6 {
		if minLen >= 128 {
			n = 128
		}
		return `        martians = [
                ::/0,                   # Default (can be advertised as a route in BGP to peers if desired)
                ::/96,                  # IPv4-compatible IPv6 address - deprecated by RFC4291
                ::/128,                 # Unspecified address
                ::1/128,                # Local host loopback address
                ::ffff:0.0.0.0/96+,     # IPv4-mapped addresses
                ::224.0.0.0/100+,       # Compatible address (IPv4 format)
                ::127.0.0.0/104+,       # Compatible address (IPv4 format)
                ::0.0.0.0/104+,         # Compatible address (IPv4 format)
                ::255.0.0.0/104+,       # Compatible address (IPv4 format)
                0000::/8+,              # Pool used for unspecified, loopback and embedded IPv4 addresses
                0200::/7+,              # OSI NSAP-mapped prefix set (RFC4548) - deprecated by RFC4048
                3ffe::/16+,             # Former 6bone, now decommissioned
                2001:db8::/32+,         # Reserved by IANA for special purposes and documentation
                2002:e000::/20+,        # Invalid 6to4 packets (IPv4 multicast)
                2002:7f00::/24+,        # Invalid 6to4 packets (IPv4 loopback)
                2002:0000::/24+,        # Invalid 6to4 packets (IPv4 default)
                2002:ff00::/24+,        # Invalid 6to4 packets
                2002:0a00::/24+,        # Invalid 6to4 packets (IPv4 private 10.0.0.0/8 network)
                2002:ac10::/28+,        # Invalid 6to4 packets (IPv4 private 172.16.0.0/12 network)
                2002:c0a8::/32+,        # Invalid 6to4 packets (IPv4 private 192.168.0.0/16 network)
                fc00::/7+,              # Unicast Unique Local Addresses (ULA) - RFC 4193
                fe80::/10+,             # Link-local Unicast
                fec0::/10+,             # Site-local Unicast - deprecated by RFC 3879 (replaced by ULA)
                ff00::/8+,              # Multicast
                ::/0{` + itoa(n) + `,128}            # Filter small prefixes
        ];`
	}
	if minLen >= 32 {
		n = 32
	}
	return `        martians = [
            0.0.0.0/32-,            # rfc5735 Special Use IPv4 Addresses
            0.0.0.0/0{` + itoa(n) + `,32},       # Filter small prefixes
            0.0.0.0/0{0,7},         # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
            10.0.0.0/8+,            # rfc1918 Address Allocation for Private Internets
            100.64.0.0/10+,         # rfc6598 IANA-Reserved IPv4 Prefix for Shared Address Space
            127.0.0.0/8+,           # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
            169.254.0.0/16+,        # rfc3927 Dynamic Configuration of IPv4 Link-Local Addresses
            172.16.0.0/12+,         # rfc1918 Address Allocation for Private Internets
            192.0.0.0/24+,          # rfc6890 Special-Purpose Address Registries
            192.0.2.0/24+,          # rfc5737 IPv4 Address Blocks Reserved for Documentation
            192.168.0.0/16+,        # rfc1918 Address Allocation for Private Internets
            198.18.0.0/15+,         # rfc2544 Benchmarking Methodology for Network Interconnect Devices
            198.51.100.0/24+,       # rfc5737 IPv4 Address Blocks Reserved for Documentation
            203.0.113.0/24+,        # rfc5737 IPv4 Address Blocks Reserved for Documentation
            224.0.0.0/4+,           # rfc1112 Host Extensions for IP Multicasting
            240.0.0.0/4+            # rfc6890 Special-Purpose Address Registries
        ];`
}

// avoidMartians2025 renders the bird2-2025 avoid_martians() (typed function with
// the prefix set declared inline). compact=true is the collector variant's
// one-level-shallower indentation.
func avoidMartians2025(v6, compact bool) string {
	list := martians4
	if v6 {
		list = martians6
	}
	indent := func(level int) string { return strings.Repeat(" ", level*4*2) }
	if compact {
		indent = func(level int) string { return strings.Repeat(" ", level*4) }
	}
	// The list constants are indented 16/8 spaces (two levels); re-indent per variant.
	lines := strings.Split(list, "\n")
	for i, l := range lines {
		t := strings.TrimLeft(l, " ")
		switch {
		case strings.HasSuffix(l, "= ["):
			lines[i] = indent(1) + "prefix set martians = ["
		case t == "];":
			lines[i] = indent(1) + "];"
		default:
			lines[i] = indent(2) + t
		}
	}
	return `
# This function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
function avoid_martians() -> bool
{
` + strings.Join(lines, "\n") + `
` + indent(1) + `# Avoid RFC1918 and similar networks
` + indent(1) + `if ( net ~ martians ) then {
` + indent(1) + `    return false;
` + indent(1) + `}
` + indent(1) + `return true;
}
`
}

func avoidMartiansV1(v6 bool, minLen int) string {
	return `
# This function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
function avoid_martians()
prefix set martians;
{
` + martiansWithLenV1(v6, minLen) + `

        # Avoid RFC1918 and similar networks
        if net ~ martians then
                return false;

        return true;
}
`
}

// communityFilterV1 is the bird v1 community filter.
const communityFilterV1 = `
##
## Standard IXP community filter
##
function ixp_community_filter(int peerasn)
{
        if !(source = RTS_BGP) then
                return false;
{{- if .Router.BgpLC}}
        # support for BGP Large Communities
        if (routeserverasn, 0, peerasn) ~ bgp_large_community then
                return false;
        if (routeserverasn, 1, peerasn) ~ bgp_large_community then
                return true;
        if (routeserverasn, 0, 0) ~ bgp_large_community then
                return false;
        if (routeserverasn, 1, 0) ~ bgp_large_community then
                return true;
{{- end}}
        # it's unwise to conduct a 32-bit check on a 16-bit value
        if peerasn > 65535 then
                return true;
        # Implement widely used community filtering schema.
        if (0, peerasn) ~ bgp_community then
                return false;
        if (routeserverasn, peerasn) ~ bgp_community then
                return true;
        if (0, routeserverasn) ~ bgp_community then
                return false;
        return true;
}
`

// serverBird1 is the Bird v1 route server configuration (per-VLI filters).
var serverBird1 = `
#
# Bird Route Server configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten. Please see:
#
# https://docs.ixpmanager.org/latest/features/route-servers/
#
# Generated: {{.Generated}}
#
# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommonV1 + `
define routeserverasn     = {{.Router.ASN}};
define routeserveraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

listen bgp address routeserveraddress;

# ignore interface up/down events
protocol device { }
{{.AvoidMartians}}
` + communityFilterV1 + `
##
## Route Server client configuration
##
template bgp tb_rsclient {
        local as routeserverasn;
        source address routeserveraddress;
        import filter {
                ## Prevent BGP NEXT_HOP Hijacking
                if !( from = bgp_next_hop ) then
                    reject "BGP neighbor address [", from, "] != next hop address [", bgp_next_hop, "]", ", net:[", net, "], path:[", bgp_path, "]";
                accept;
        };
        export all;
        rs client;
{{- if eq .Router.Protocol 6}}
        missing lladdr ignore;
{{- end}}
}

{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}
### AS{{.Autsys}} - {{.CName}} - VLAN Interface #{{.Vliid}}

table t_{{.FVliid}}_as{{.Autsys}};

filter f_import_{{.FVliid}}_as{{.Autsys}}
prefix set allnet;
int set allas;
{
    if !(avoid_martians()) then
            reject;

    # Route servers peering with route servers will cause the universe
    # to collapse.  Recommend evasive manoeuvers.
    if (bgp_path.first != {{.Autsys}} ) then
            reject;

{{- if .IrrdbFilter}}
{{- if .AllASNsV1}}
    allas = [ {{.AllASNsV1}} ];
    if !(bgp_path.last ~ allas) then
           reject;

{{- end}}
{{- if .AllNetV1}}
    allnet = [ {{.AllNetV1}} ];
    if ! (net ~ allnet) then
            reject;

{{- else}}
        reject;

{{- end}}
{{- end}}
    # RFC 8326 - facilitate Graceful BGP Session Shutdown
    if (65535, 0) ~ bgp_community then bgp_local_pref = 0;
    accept;
}
protocol pipe pp_{{.FVliid}}_as{{.Autsys}} {
        description "Pipe for AS{{.Autsys}} - {{.CName}} - VLAN Interface {{.Vliid}}";
        table master;
        mode transparent;
        peer table t_{{.FVliid}}_as{{.Autsys}};
        import filter f_import_{{.FVliid}}_as{{.Autsys}};
        export where ixp_community_filter({{.Autsys}});
}
protocol bgp pb_{{.FVliid}}_as{{.Autsys}} from tb_rsclient {
        description "AS{{.Autsys}} - {{.CName}}";
        neighbor {{.Address}} as {{.Autsys}};
        import limit {{.MaxPrefixes}} action restart;
        table t_{{.FVliid}}_as{{.Autsys}};
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}        password "{{.Bgpmd5secret}}";
{{end}}}
{{- end}}
{{- end}}
`

// ---------------------------------------------------------------------------
// Collectors
// ---------------------------------------------------------------------------

// collectorHeaderV2 is the Bird v2 route collector header.
const collectorHeaderV2 = `
#
# Bird v2 {{if .Y2025}}(2025) {{end}}Route Collector configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#

# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommon + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

# ignore interface up/down events
protocol device { }
{{.AvoidMartians}}
{{- if not .Y2025}}

##
## Route collector client configuration
##
{{- end}}
`

// martiansCollector4 / martiansCollector6 are the IANA registry lists used
// by the bird v1 collector and AS112 templates.
const martiansCollector4 = `        martiansv4 = [
                10.0.0.0/8+,            # RFC1918 - Private use
                100.64.0.0/10+,         # RFC6598 - Shared address space
                127.0.0.0/8+,           # RFC1122 - Loopback
                169.254.0.0/16+,        # RFC3927 - Link-local
                172.16.0.0/12+,         # RFC1918 - Private use
                192.0.0.0/24+,          # multiple RFCs
                192.0.2.0/24+,          # RFC5737 - Documentation - TEST-NET-1
                192.168.0.0/16+,        # RFC1918 - Private use
                198.18.0.0/15+,         # RFC2544 - Benchmarking
                198.51.100.0/24+,       # RFC5737 - Documentation - TEST-NET-2
                203.0.113.0/24+,        # RFC5737 - Documentation - TEST-NET-3
                224.0.0.0/4+,           # RFC3171 - Multicast
                240.0.0.0/4+,           # RFC1112 - Reserved
                0.0.0.0/32-,
                0.0.0.0/0{__MINLEN__,32},
                0.0.0.0/0{0,7}
        ];`

const martiansCollector6 = `        martiansv6 = [
                ::/0,                   # Default (can be advertised as a route in BGP to peers if desired)
                ::/96,                  # IPv4-compatible IPv6 address - deprecated by RFC4291
                ::/128,                 # Unspecified address
                ::1/128,                # Local host loopback address
                ::ffff:0.0.0.0/96+,     # IPv4-mapped addresses
                ::224.0.0.0/100+,       # Compatible address (IPv4 format)
                ::127.0.0.0/104+,       # Compatible address (IPv4 format)
                ::0.0.0.0/104+,         # Compatible address (IPv4 format)
                ::255.0.0.0/104+,       # Compatible address (IPv4 format)
                0000::/8+,              # Pool used for unspecified, loopback and embedded IPv4 addresses
                0100::/64+,             # RFC6666 - discard-only address block
                0200::/7+,              # RFC4548 - OSI NSAP-mapped prefix set, deprecated by RFC4048
                3ffe::/16+,             # Former 6bone, now decommissioned
                2001:2::/48+,           # RFC5180 - Benchmarking
                2001:10::/28+,          # RFC4843 - ORCHID
                2001:db8::/32+,         # RFC3849 - Reserved by IANA for special purposes and documentation
                2002:e000::/20+,        # Invalid 6to4 packets (IPv4 multicast)
                2002:7f00::/24+,        # Invalid 6to4 packets (IPv4 loopback)
                2002:0000::/24+,        # Invalid 6to4 packets (IPv4 default)
                2002:ff00::/24+,        # Invalid 6to4 packets
                2002:0a00::/24+,        # Invalid 6to4 packets (IPv4 private 10.0.0.0/8 network)
                2002:ac10::/28+,        # Invalid 6to4 packets (IPv4 private 172.16.0.0/12 network)
                2002:c0a8::/32+,        # Invalid 6to4 packets (IPv4 private 192.168.0.0/16 network)
                fc00::/7+,              # RFC4193 - Unicast Unique Local Addresses (ULA)
                fe80::/10+,             # Link-local Unicast
                fec0::/10+,             # Site-local Unicast - deprecated by RFC 3879 (replaced by ULA)
                ff00::/8+,              # Multicast
                ::/0{n,128}            # Filter small prefixes
        ];`

// collectorHeaderV1 is the Bird v1 route collector header.
var collectorHeaderV1 = `
#
# Bird Route Collector configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#

# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommonV1 + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

listen bgp address routeraddress;

# ignore interface up/down events
protocol device { }
# These function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
{{.AvoidMartians}}

##
## Route collector client configuration
##
`

// collectorNeighborsV2 is the Bird v2 collector per-neighbour block.
const collectorNeighborsV2 = `
########################################################################################
########################################################################################
#
# Route collector clients
#
########################################################################################
########################################################################################
{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}
{{- if .FirstForASN}}
########################################################################################
########################################################################################
###
### AS{{.Autsys}} - {{.CName}} - VLAN Interface #{{.Vliid}}
function f_import_as{{.Autsys}}(){{if $.Y2025}} -> bool{{end}}
{{- if not $.Y2025}}
prefix set allnet;
ip set allips;
int set allas;
{{- end}}
{
{{- if and $.Y2025 .IsRouteServer}}
    # This ASN is a route server

    # We assume (because this is an IXP Manager environment) that the route server
    # is configured to use the same filtering as the route collector, we we just
    # import everything.
    bgp_large_community.add( IXP_LC_INFO_FROM_IXROUTESERVER );

{{- else}}
{{- if $.Y2025}}
    prefix set allnet;
    ip set allips;
    int set allas;

{{- end}}
{{$.ImportPreExtra}}
    # Filter small prefixes
{{- if eq $.Router.Protocol 6}}
    if ( net ~ [ ::/0{{"{"}}{{$.MinLenPlus1}},128} ] ) then {
{{- else}}
    if ( net ~ [ 0.0.0.0/0{{"{"}}{{$.MinLenPlus1}},32} ] ) then {
{{- end}}
        bgp_large_community.add( IXP_LC_FILTERED_PREFIX_LEN_TOO_LONG );
    }
    if !(avoid_martians()) then {
        bgp_large_community.add( IXP_LC_FILTERED_BOGON );
    }
    # Belt and braces: must have at least one ASN in the path
    if( bgp_path.len < 1 ) then {
        bgp_large_community.add( IXP_LC_FILTERED_AS_PATH_TOO_SHORT );
        # we won't continue in this case: zero path asn is broken
        return true;
    }
    # Peer ASN == route's first ASN?
    if (bgp_path.first != {{.Autsys}} ) then {
        bgp_large_community.add( IXP_LC_FILTERED_FIRST_AS_NOT_PEER_AS );
    }
    # set of all IPs this ASN uses to peer with on this VLAN
    allips = [ {{.AllPeeringIPsJoined}} ];
    # Prevent BGP NEXT_HOP Hijacking
    if !( from = bgp_next_hop ) then {
        # need to differentiate between same ASN next hop or actual next hop hijacking
        if( bgp_next_hop ~ allips ) then {
            bgp_large_community.add( IXP_LC_INFO_SAME_AS_NEXT_HOP );
        } else {
            # looks like hijacking (intentional or not)
            bgp_large_community.add( IXP_LC_FILTERED_NEXT_HOP_NOT_PEER_IP );
        }
    }
    # Filter Known Transit Networks
    filter_has_transit_path();
    # Belt and braces: no one needs an ASN path with > 64 hops, that's just broken
    if( bgp_path.len > 64 ) then {
        bgp_large_community.add( IXP_LC_FILTERED_AS_PATH_TOO_LONG );
    }
{{- if .CollectorAllASNs}}
    allas = [ {{.CollectorAllASNs}}{{if not $.Y2025}}
    ];{{end}}
    # Ensure origin ASN is in the neighbors AS-SET
    if !(bgp_path.last_nonaggregated ~ allas) then {
        bgp_large_community.add( IXP_LC_FILTERED_IRRDB_ORIGIN_AS_FILTERED );
    }
{{- else if .CollectorAllASNsShort}}
    allas = [ {{.CollectorAllASNsShort}} ];
    # Ensure origin ASN is in the neighbors AS-SET
    if !(bgp_path.last_nonaggregated ~ allas) then {
        bgp_large_community.add( IXP_LC_FILTERED_IRRDB_ORIGIN_AS_FILTERED );
    }
{{- end}}
{{- if and $.Router.RPKI $.RPKITrusted}}
    # RPKI check
    if( roa_check( t_roa ) = ROA_INVALID ) then {
        bgp_large_community.add( IXP_LC_FILTERED_RPKI_INVALID );
    } else if( roa_check( t_roa ) = ROA_VALID ) then {
        bgp_large_community.add( IXP_LC_INFO_RPKI_VALID );
    } else {
        # RPKI unknown, keep checking and mark as unknown for info
        bgp_large_community.add( IXP_LC_INFO_RPKI_UNKNOWN );
    }
{{- else}}
    # Skipping RPKI check -> RPKI not enabled / configured correctly.
    bgp_large_community.add( IXP_LC_INFO_RPKI_NOT_CHECKED );
{{- end}}
{{- if .CollectorAllNet}}
    allnet = [ {{.CollectorAllNet}}{{if not $.Y2025}}
    ];{{end}}
    if ! (net ~ allnet) then {
        if bgp_large_community ~ [IXP_LC_INFO_RPKI_VALID] then {
            bgp_large_community.add( IXP_LC_INFO_IRRDB_INVALID );
        } else {
            bgp_large_community.add( IXP_LC_FILTERED_IRRDB_PREFIX_FILTERED );
        }
        bgp_large_community.add( {{if .RSMoreSpecifics}}IXP_LC_INFO_IRRDB_FILTERED_LOOSE{{else}}IXP_LC_INFO_IRRDB_FILTERED_STRICT{{end}} );
    } else {
        bgp_large_community.add( IXP_LC_INFO_IRRDB_VALID );
    }
{{- else if .CollectorAllASNsShort}}
    # Deny everything because the IRR database returned nothing
    bgp_large_community.add( IXP_LC_FILTERED_IRRDB_PREFIX_FILTERED );
    bgp_large_community.add( IXP_LC_INFO_IRRDB_PREFIX_EMPTY );
{{- else}}
    # This ASN was configured not to use IRRDB filtering
    bgp_large_community.add( IXP_LC_INFO_IRRDB_NOT_CHECKED );
{{- end}}
{{- end}}
    return true;
}
{{- end}}
protocol bgp pb_as{{.Autsys}}_vli{{.Vliid}}_ipv{{.Protocol}} {
    description "AS{{.Autsys}} - {{.CName}}";
    local as routerasn;
    source address routeraddress;
    strict bind yes;
{{- if eq $.Env "vagrant"}}
    multihop;        # needed for loopback interface binding
{{- end}}
    neighbor {{.Address}} as {{.Autsys}};
    {{$.Ipproto}} {
        # As a route collector, we want to import everything and export nothing.
        # The import filter listed here just accepts everything but adds tags.
        import where f_import_as{{.Autsys}}();
        export none;
    };
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}    password "{{.Bgpmd5secret}}";{{if $.Y2025}}
    authentication md5;{{end}}
{{end}}}
{{- end}}
{{- end}}
`

// collectorBird2 composes the Bird v2 route collector configuration.
var collectorBird2 = collectorHeaderV2 + `
{{.CommunityDefs}}
` + rpkiTmpl + transitTmpl + collectorNeighborsV2 + `
##
## END_OF_CONFIG_MARKER_FOR_{{.Handle}}
##
`

// collectorBird1 is the Bird v1 route collector configuration.
var collectorBird1 = collectorHeaderV1 + `
{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}
protocol bgp pb_as{{.Autsys}}_vli{{.Vliid}}_ipv{{.Protocol}} {
        description "AS{{.Autsys}} - {{.CName}}";
        local as routerasn;
        source address routeraddress;
        neighbor {{.Address}} as {{.Autsys}};
        # As a route collector, we want to import everything and export nothing:
        import all;
        export none;
        import limit {{.MaxPrefixes}} action restart;
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}        password "{{.Bgpmd5secret}}";
{{end}}}
{{- end}}
{{- end}}
`

// ---------------------------------------------------------------------------
// AS112
// ---------------------------------------------------------------------------

// as112HeaderV2 is the Bird v2 AS112 header.
const as112HeaderV2 = `
#
# Bird AS112 configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#
# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}}) - IPv{{.Router.Protocol}}
` + headerCommon + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

protocol kernel {
    ipv{{.Router.Protocol}} {
        export all;
    };
    scan time 120;
    netlink rx buffer 1703936;
}
protocol device {
    scan time 10;
}
# These function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
function avoid_martians() -> bool
prefix set martians;
{
{{.MartiansAS112}}
    # Avoid RFC1918 and similar networks
    if ( net ~ martians ) then {
        return false;
    }
    return true;
}

# This protocol defines the routes we want to export for AS112
protocol static static_as112 {
{{- if eq .Router.Protocol 4}}
    ipv4;
    route 192.175.48.0/24 blackhole;
    route 192.31.196.0/24 blackhole;
{{- else}}
    ipv6;
    route 2620:4f:8000::/48 blackhole;
    route 2001:4:112::/48 blackhole;
{{- end}}
}

##
## AS112 client configuration
##
`

// martiansAS112 returns the bird2 AS112 martians list (4-space indent, with
// the small-prefix filter line).
func martiansAS112(v6 bool, minLen int) string {
	if v6 {
		n := minLen + 1
		if minLen >= 128 {
			n = 128
		}
		return `    martians = [
        ::/0,                   # Default (can be advertised as a route in BGP to peers if desired)
        ::/96,                  # IPv4-compatible IPv6 address - deprecated by RFC4291
        ::/128,                 # Unspecified address
        ::1/128,                # Local host loopback address
        ::ffff:0.0.0.0/96+,     # IPv4-mapped addresses
        ::224.0.0.0/100+,       # Compatible address (IPv4 format)
        ::127.0.0.0/104+,       # Compatible address (IPv4 format)
        ::0.0.0.0/104+,         # Compatible address (IPv4 format)
        ::255.0.0.0/104+,       # Compatible address (IPv4 format)
        0000::/8+,              # Pool used for unspecified, loopback and embedded IPv4 addresses
        0200::/7+,              # OSI NSAP-mapped prefix set (RFC4548) - deprecated by RFC4048
        3ffe::/16+,             # Former 6bone, now decommissioned
        2001:db8::/32+,         # Reserved by IANA for special purposes and documentation
        2002:e000::/20+,        # Invalid 6to4 packets (IPv4 multicast)
        2002:7f00::/24+,        # Invalid 6to4 packets (IPv4 loopback)
        2002:0000::/24+,        # Invalid 6to4 packets (IPv4 default)
        2002:ff00::/24+,        # Invalid 6to4 packets
        2002:0a00::/24+,        # Invalid 6to4 packets (IPv4 private 10.0.0.0/8 network)
        2002:ac10::/28+,        # Invalid 6to4 packets (IPv4 private 172.16.0.0/12 network)
        2002:c0a8::/32+,        # Invalid 6to4 packets (IPv4 private 192.168.0.0/16 network)
        fc00::/7+,              # Unicast Unique Local Addresses (ULA) - RFC 4193
        fe80::/10+,             # Link-local Unicast
        fec0::/10+,             # Site-local Unicast - deprecated by RFC 3879 (replaced by ULA)
        ff00::/8+,              # Multicast
        ::/0{` + itoa(n) + `,128}            # Filter small prefixes
    ];`
	}
	n := minLen + 1
	if minLen >= 32 {
		n = 32
	}
	return `        martians = [
            0.0.0.0/32-,            # rfc5735 Special Use IPv4 Addresses
            0.0.0.0/0{` + itoa(n) + `,32},       # Filter small prefixes
            0.0.0.0/0{0,7},         # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
            10.0.0.0/8+,            # rfc1918 Address Allocation for Private Internets
            100.64.0.0/10+,         # rfc6598 IANA-Reserved IPv4 Prefix for Shared Address Space
            127.0.0.0/8+,           # rfc1122 Requirements for Internet Hosts -- Communication Layers 3.2.1.3
            169.254.0.0/16+,        # rfc3927 Dynamic Configuration of IPv4 Link-Local Addresses
            172.16.0.0/12+,         # rfc1918 Address Allocation for Private Internets
            192.0.0.0/24+,          # rfc6890 Special-Purpose Address Registries
            192.0.2.0/24+,          # rfc5737 IPv4 Address Blocks Reserved for Documentation
            192.168.0.0/16+,        # rfc1918 Address Allocation for Private Internets
            198.18.0.0/15+,         # rfc2544 Benchmarking Methodology for Network Interconnect Devices
            198.51.100.0/24+,       # rfc5737 IPv4 Address Blocks Reserved for Documentation
            203.0.113.0/24+,        # rfc5737 IPv4 Address Blocks Reserved for Documentation
            224.0.0.0/4+,           # rfc1112 Host Extensions for IP Multicasting
            240.0.0.0/4+            # rfc6890 Special-Purpose Address Registries
        ];`
}

// as112NeighborsV2 is the Bird v2 AS112 fn_import + neighbours.
const as112NeighborsV2 = `
function fn_import ( int remote_as ) -> bool
{
    if !(avoid_martians()) then {
        return false;
    }

    # Belt and braces: must have at least one ASN in the path
    if( bgp_path.len < 1 ) then {
        return false;
    }

    # Belt and braces: no one needs an ASN path with > 64 hops, that's just broken
    if( bgp_path.len > 64 ) then {
        return false;
    }

{{- if .Router.RPKI}}

    # RPKI check - deny invalids
    if( roa_check( t_roa ) = ROA_INVALID ) then {
        print "Ignore RPKI invalid ", net, " for ASN ", bgp_path.last;
        return false;
    }

{{- else}}

    # Skipping RPKI check, protocol not enabled.

{{- end}}

    return true;
}

{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}

protocol bgp pb_as{{.Autsys}}_vli{{.Vliid}}_ipv{{.Protocol}} {
        description "AS{{.Autsys}} - {{.CName}}";
        local as routerasn;
        source address routeraddress;
        neighbor {{.Address}} as {{.Autsys}};
        strict bind yes;
        enforce first as {{if .IsRouteServer}}off{{else}}on{{end}};
{{- if eq $.Env "vagrant"}}
        multihop;        # needed for loopback interface binding
{{- end}}
        ipv{{.Protocol}} {
{{- if .IsRouteServer}}
            # peer is route server at own IXP => prefixes already validated by route server
            import all;
{{- else}}
            import where fn_import( {{.Autsys}} );
            import limit {{.MaxPrefixes}} action restart;
{{- end}}
            export where proto = "static_as112";
        };
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}        password "{{.Bgpmd5secret}}";
{{end}}}
{{- end}}
{{- end}}
`

// as112Bird2 composes the Bird v2 AS112 configuration.
var as112Bird2 = as112HeaderV2 + rpkiTmpl + as112NeighborsV2 + `
##
## END_OF_CONFIG_MARKER_FOR_{{.Handle}}
##
`

// as112HeaderV1 is the Bird v1 AS112 header (avoid_martians_v4/v6 + policy).
var as112HeaderV1 = `
#
# Bird AS112 configuration generated by IXP Manager
#
# Do not edit this file, it will be overwritten.
#
# Generated: {{.Generated}}
#
# For VLAN: {{.Vlan.Name}} (Tag: {{.Vlan.Number}}, Database ID: {{.Vlan.ID}})
` + headerCommonV1 + `
define routerasn     = {{.Router.ASN}};
define routeraddress = {{.Router.PeeringIP}};

router id {{.Router.RouterID}};

listen bgp address routeraddress;

protocol kernel {
    export all;
    scan time 120;
}
protocol device {
    scan time 10;
}
# These function excludes weird networks
#  rfc1918, class D, class E, too long and too short prefixes
{{.MartiansCollector}}
filter f_import_policy
{
        if !(avoid_martians_v{{.Router.Protocol}}()) then
                reject;
        accept;
}

# This protocol defines the routes we want to export for AS112
protocol static static_as112 {
{{- if eq .Router.Protocol 4}}
    route 192.175.48.0/24 blackhole;
    route 192.31.196.0/24 blackhole;
{{- else}}
    route 2620:4f:8000::/48 blackhole;
    route 2001:4:112::/48 blackhole;
{{- end}}
}

##
## AS112 client configuration
##
`

// as112Bird1 is the Bird v1 AS112 configuration.
var as112Bird1 = as112HeaderV1 + `
{{- range .Ints}}
{{- if ne .Autsys $.Router.ASN}}

protocol bgp pb_as{{.Autsys}}_vli{{.Vliid}}_ipv{{.Protocol}} {
        description "AS{{.Autsys}} - {{.CName}}";
        local as routerasn;
        source address routeraddress;
{{- if eq $.Env "vagrant"}}
        multihop;        # needed for loopback interface binding
{{- end}}
        neighbor {{.Address}} as {{.Autsys}};
        import filter f_import_policy;
        export where proto = "static_as112";
        import limit {{.MaxPrefixes}} action restart;
{{if and .Bgpmd5secret (not $.Router.SkipMD5)}}        password "{{.Bgpmd5secret}}";
{{end}}}
{{- end}}
{{- end}}
`

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
