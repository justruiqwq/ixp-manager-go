package snmp

import (
	"regexp"
	"strings"
	"time"
)

// Platform is the result of parsing sysDescr / sysObjectID (and a few
// vendor MIBs), mirroring OSS_SNMP\Platform + the Platforms/vendor_*.php
// parsers shipped with the library.
type Platform struct {
	Vendor       string
	Model        string
	OS           string
	OSVersion    string
	OSDate       *time.Time
	SerialNumber string
}

// Platform queries the device and parses its platform description. An
// unreachable agent or a missing sysDescr is reported as an error.
func (c *Client) Platform() (*Platform, error) {
	descr, err := c.Get(oidSysDescr)
	if err != nil {
		return nil, err
	}
	objectID, _ := c.Get(oidSysObject)
	p := &Platform{}
	parsePlatform(descr, objectID, p)
	p.applyVendorExtras(c, descr, objectID)
	return p, nil
}

var (
	// Upstream's pattern demands "Version X RELEASE" (no comma); real IOS-XE strings
	// read "Version 16.12.04, RELEASE SOFTWARE", so PHP never matches and stores
	// nothing. Both forms are accepted here.
	reCiscoXE    = regexp.MustCompile(`Cisco IOS Software, IOS-XE Software,\s([a-zA-Z0-9\s]+[a-zA-Z0-9])\s+Software\s\(([0-9A-Za-z\(\)_\.\-]+)\),\sVersion\s([0-9A-Za-z\.]+)[,\s]*RELEASE SOFTWARE.*`)
	reCiscoIOS   = regexp.MustCompile(`Cisco IOS Software(?: \[\w+\])?,\s([\w\s]+)\sSoftware \((.+)\), Version\s([0-9A-Za-z\(\)\.]+), RELEASE SOFTWARE\s\((.+)\)`)
	reCiscoC2950 = regexp.MustCompile(`Cisco(.+)C2950 Software(.+)Version\s([0-9A-Za-z\(\)\.]+),\sRELEASE SOFTWARE.*`)
	reCiscoXR    = regexp.MustCompile(`Cisco IOS XR Software \(([\w\s\-]+)\),\s+Version\s([0-9A-Za-z\(\)\.\[\]]+)\s+.*`)
	reCiscoNX1   = regexp.MustCompile(`^Cisco NX\-OS\(tm\) (n[\d+]+), Software \([a-zA-Z0-9\-]+\), Version ([a-zA-Z0-9\.\(\)]+), RELEASE SOFTWARE Copyright \(c\) (?:\d+)-(?:\d+) by Cisco Systems, Inc\.(?: Device Manager Version nms\.sro not found,)?\s+Compiled (\d+)\/(\d+)\/(\d+) (\d+):(\d+):(\d+)$`)
	reCiscoNX2   = regexp.MustCompile(`^Cisco NX\-OS\(tm\) ([a-zA-Z0-9\.]+), Software \([a-zA-Z0-9\-]+\), Version ([a-zA-Z0-9\.\(\)]+), RELEASE SOFTWARE Copyright \(c\) (?:\d+)-(?:\d+) by Cisco Systems, Inc\.(?: Device Manager Version nms\.sro not found,)?\s+Compiled (\d+)\/(\d+)\/(\d+) (\d+):(\d+):(\d+)$`)
	reJunos      = regexp.MustCompile(`(Juniper Networks), Inc. ([^\s]+) .* kernel ([^\s]+) ([^\s,]+)`)
	reJunosBuild = regexp.MustCompile(`Build date: (\d\d\d\d-\d\d-\d\d) (\d\d:\d\d:\d\d) ([A-Za-z]+)`)
	reJunosEX    = regexp.MustCompile(`(Juniper Networks) (\w+) Ethernet Switch .* Release ([\w\-.]+) EX series`)
	reArista     = regexp.MustCompile(`Arista Networks EOS version (.+) running on an Arista Networks (.+)$`)
)

// parsePlatform ports OSS_SNMP/Platforms/vendor_*.php for sysDescr.
func parsePlatform(descr, sysObjectID string, p *Platform) {
	d := descr
	lower := strings.ToLower(d)
	switch {
	case strings.HasPrefix(d, "Alcatel-Lucent"):
		p.Vendor, p.OS = "Alcatel-Lucent", "AOS"
		if strings.HasPrefix(d, "Alcatel-Lucent OS9") {
			if m := regexp.MustCompile(`Alcatel-Lucent (OS.+CFM) ([0-9A-Za-z\(\)\.]+) GA,\s([a-zA-Z]+)\s(\d+),\s(\d+)\.`).FindStringSubmatch(d); m != nil {
				p.Model = strings.Split(m[1], "/")[0]
				p.OSVersion = m[2]
				p.OSDate = phpDate(m[5] + "-" + m[3] + "-" + m[4])
			}
		} else if strings.HasPrefix(d, "Alcatel-Lucent OS6") {
			if m := regexp.MustCompile(`Alcatel-Lucent (OS.+) ([0-9A-Za-z\(\)\.]+) GA,\s([a-zA-Z]+)\s(\d+),\s(\d+)\.`).FindStringSubmatch(d); m != nil {
				p.Model = m[1]
				p.OSVersion = m[2]
				p.OSDate = phpDate(m[5] + "-" + m[3] + "-" + m[4])
			}
		}
	case strings.HasPrefix(d, "Allied Telesis"):
		p.Vendor, p.OS = "Allied Telesis", "AW+"
		m := regexp.MustCompile(`Allied Telesis router\/switch, AW\+ v([0-9\-\.]+)`).FindStringSubmatch(d)
		if sysObjectID == ".1.3.6.1.4.1.207.1.14.118" {
			p.Model = "AT-28GTX"
		} else {
			p.Model = "Unknown"
		}
		if m != nil {
			p.OSVersion = m[1]
		} else {
			p.OSVersion = "Unknown"
		}
	case strings.HasPrefix(d, "Arista "):
		m := reArista.FindStringSubmatch(d)
		p.Vendor, p.OS = "Arista", "EOS"
		if m != nil {
			p.Model, p.OSVersion = m[2], m[1]
		} else {
			p.Model, p.OSVersion = "Unknown", "Unknown"
		}
	case strings.HasPrefix(d, "Brocade ") || strings.HasPrefix(d, "Foundry Networks, Inc. "):
		if m := regexp.MustCompile(`Brocade Communication[s]* Systems, Inc. [(Stacking System)]*(.+),\s([a-zA-Z]+)\sVersion\s(.+)\sCompiled\son\s(([a-zA-Z]+)\s+(\d+)\s(\d+)\s)at\s((\d\d):(\d\d):(\d\d))\slabeled\sas\s(.+)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Brocade", m[1], m[2], m[3]
			p.OSDate = phpDate(m[6] + "/" + m[5] + "/" + m[7] + ":" + m[8] + " +0000")
		} else if m := regexp.MustCompile(`Brocade ((NetIron )?[a-zA-Z0-9]+).*IronWare\sVersion\s(.+)\s+Compiled\s+on\s+(([a-zA-Z]+)\s+(\d+)\s+(\d+)\s+)at\s+((\d\d):(\d\d):(\d\d))\s+labeled\s+as\s+(.+)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Brocade", m[1], "IronWare", m[3]
			p.OSDate = phpDate(m[6] + "/" + m[5] + "/" + m[7] + ":" + m[8] + " +0000")
		} else if m := regexp.MustCompile(`^Foundry Networks, Inc\. ([A-Za-z0-9\s]+), IronWare Version ([0-9a-zA-Z\.]+) Compiled on (([a-zA-Z]+) (\d+) (\d+) )at ((\d\d):(\d\d):(\d\d)) labeled as ([A-Za-z0-9\.]+)$`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Foundry Networks", m[1], "IronWare", m[2]
			p.OSDate = phpDate(m[5] + "/" + m[4] + "/" + m[6] + ":" + m[7] + " +0000")
		} else if m := regexp.MustCompile(`Brocade VDX Switch,\s(.+), Network Operating System Software Version\s(.+)\.`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Brocade", m[1], "Network Operating System Software", m[2]
		}
	case strings.HasPrefix(d, "Cisco IOS Software, IOS-XE"):
		m := reCiscoXE.FindStringSubmatch(d)
		p.Vendor, p.OS = "Cisco Systems", "IOS-XE"
		if m != nil {
			p.Model = m[1]
			p.OSVersion = m[3]
		}
	case strings.HasPrefix(d, "Cisco IOS Software"):
		m := reCiscoIOS.FindStringSubmatch(d)
		p.Vendor, p.OS = "Cisco Systems", "IOS"
		p.Model = "Unknown" // refined from ENTITY-MIB entPhysicalName.1 by applyVendorExtras
		if m != nil {
			p.OSVersion = m[3]
		}
	case strings.HasPrefix(d, "Cisco Internetwork Operating System Software IOS"):
		m := reCiscoC2950.FindStringSubmatch(collapseSpaces(d))
		p.Vendor, p.Model, p.OS = "Cisco Systems", "C2950", "IOS"
		if m != nil {
			p.OSVersion = m[3]
		}
	case strings.HasPrefix(d, "Cisco IOS XR Software"):
		m := reCiscoXR.FindStringSubmatch(d)
		p.Vendor, p.OS = "Cisco Systems", "IOS XR"
		if m != nil {
			p.Model, p.OSVersion = m[1], m[2]
		}
	case strings.HasPrefix(d, "Cisco NX-OS"):
		m := reCiscoNX1.FindStringSubmatch(d)
		if m == nil {
			m = reCiscoNX2.FindStringSubmatch(d)
			if m != nil {
				m[1] = "nXXXX"
			}
		}
		if m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Cisco Systems", m[1], "NX-OS", m[2]
			p.OSDate = phpDate(m[5] + "/" + m[3] + "/" + m[4] + " " + m[6] + ":" + m[7] + ":" + m[8] + " +0000")
		}
	case strings.HasPrefix(d, "Cumulus"):
		p.Vendor, p.OS = "Cumulus Networks", "Cumulus Linux"
		m := regexp.MustCompile(`Cumulus.[lL]inux\s+([\d\.]+)\s+`).FindStringSubmatch(d)
		if m != nil {
			p.OSVersion = m[1]
		}
	case strings.HasPrefix(d, "Dell "):
		m := regexp.MustCompile(`^Dell (Force10|Networking) OS Operating System Version: ([\d\.]+) Application Software Version:\s([A-Z0-9\(\)\.]+)\sSeries:\s([A-Z0-9]+)\sCopyright \(c\) \d+-\d+ by Dell Inc. All Rights Reserved. Build Time:\s[A-Za-z0-9]+\s(([a-zA-Z]+)\s+(\d+)\s((\d\d):(\d\d):(\d\d))\s(\d+))$`).FindStringSubmatch(strings.ReplaceAll(strings.ReplaceAll(d, "\r\n", " "), "\n", " "))
		if m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Dell "+m[1], m[4], "FTOS "+m[2], m[3]
			p.OSDate = phpDate(m[7] + "/" + m[6] + "/" + m[12] + ":" + m[8] + " +0000")
		}
	case strings.HasPrefix(d, "ExtremeXOS "):
		p.Vendor, p.OS = "Extreme Networks", "ExtremeXOS"
		switch {
		case strings.HasPrefix(d, "ExtremeXOS version"):
			m := regexp.MustCompile(`ExtremeXOS\sversion\s([a-zA-Z0-9\.\-]+\s[a-zA-Z0-9\.\-]+)\sby\srelease-manager\son\s([a-zA-Z]+)\s([a-zA-Z]+)\s(\d+)\s((\d\d):(\d\d):(\d\d))\s([a-zA-Z]+)\s(\d\d\d\d)`).FindStringSubmatch(d)
			if m != nil {
				p.OSVersion = m[1]
				p.OSDate = phpDate(m[4] + " " + m[3] + " " + m[10] + " " + m[5] + " +0000")
			}
			p.Model = "" // from ENTITY-MIB entPhysicalDescr.1 by applyVendorExtras
		case strings.HasPrefix(d, "ExtremeXOS ("):
			t := strings.TrimSpace(d)
			if m := regexp.MustCompile(`ExtremeXOS\s\((.+)\)\sversion\s([a-zA-Z0-9\.\-]+\s[a-zA-Z0-9\.\-]+)\sby\srelease-manager\son\s([a-zA-Z]+)\s([a-zA-Z]+)\s(\d+)\s((\d\d?):(\d\d):(\d\d))\s([a-zA-Z]+)\s(\d{4})\s*$`).FindStringSubmatch(t); m != nil {
				p.Model, p.OSVersion = m[1], m[2]
				p.OSDate = phpDate(m[5] + " " + m[4] + " " + m[11] + " " + m[6] + " +0000")
			} else if m := regexp.MustCompile(`(?i)ExtremeXOS\s\((.+)\)\sversion\s([a-zA-Z0-9\.\-]+\s[a-zA-Z0-9\.\-]+)\sby\srelease-manager\son\s([a-zA-Z]+)\s([a-zA-Z]+)\s(\d+)\s((\d\d?):(\d\d):(\d\d))\s(AM|PM)\s([a-zA-Z]+)\s(\d{4})\s*$`).FindStringSubmatch(t); m != nil {
				p.Model, p.OSVersion = m[1], m[2]
				p.OSDate = phpDate(m[5] + " " + m[4] + " " + m[12] + " " + m[6] + " " + m[10] + " +0000")
			} else if m := regexp.MustCompile(`(?i)ExtremeXOS\s\((.+)\)\sversion\s([a-zA-Z0-9\.\-]+\s[a-zA-Z0-9\.\-]+)\sby\srelease-manager\son\s([a-zA-Z]+)\s(\d+)\s([a-zA-Z]+)\s(\d{4})\s((\d\d?):(\d\d):(\d\d))\s(AM|PM)\s([a-zA-Z]+)\s*$`).FindStringSubmatch(t); m != nil {
				p.Model, p.OSVersion = m[1], m[2]
				p.OSDate = phpDate(m[4] + " " + m[5] + " " + m[6] + " " + m[7] + " " + m[11] + " +0000")
			} else if m := regexp.MustCompile(`ExtremeXOS\s\((.+)\)\sversion\s([a-zA-Z0-9\.\-]+\s[a-zA-Z0-9\.\-]+)`).FindStringSubmatch(t); m != nil {
				p.Model, p.OSVersion = m[1], m[2]
			}
		default:
			p.Model, p.OSVersion = "Unknown", "Unknown"
		}
	case strings.HasPrefix(d, "Extreme BR"):
		p.Vendor, p.OS = "Extreme Networks", "SLX"
		if m := regexp.MustCompile(`^Extreme ([\w\-]+) Router, SLX Operating System Version ([\w.\-]+)\.$`).FindStringSubmatch(d); m != nil {
			p.Model, p.OSVersion = m[1], m[2]
		}
	case strings.HasPrefix(d, "Juniper Networks"):
		if m := reJunos.FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = m[1], m[2], m[3], m[4]
			if b := reJunosBuild.FindStringSubmatch(d); b != nil {
				p.OSDate = phpDate(b[1] + " " + b[2] + " +00:00")
			}
		} else if m := reJunosEX.FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = m[1], m[2], "JUNOS", m[3]
		}
	case strings.HasPrefix(d, "Linux "):
		if m := regexp.MustCompile(`Linux ([^ ]+) ([^ ]+)\+([^ ]+) #([^ ]+) SMP ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Cumulus Networks", "Generic", "Linux", m[2]
			p.OSDate = phpDate(m[7] + "/" + m[6] + "/" + m[10] + ":" + m[8] + " +0000")
		} else if m := regexp.MustCompile(`Linux ([^ ]+) ([^ ]+)-([^ ]+) #[^ ]+-([^ ]+) SMP(?: PREEMPT_DYNAMIC)? ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) ([^ ]+) (.*)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = m[4], "Generic", "Linux", m[2]
			p.OSDate = phpDate(m[7] + "/" + m[6] + "/" + m[10] + ":" + m[8] + " +0000")
		}
	case strings.HasPrefix(d, "ProCurve "):
		if m := regexp.MustCompile(`ProCurve (\w+) Switch (\w+).*, revision ([A-Z0-9\.]+), ROM ([A-Z0-9\.]+ .*)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = "Hewlett-Packard", "Procurve Switch "+m[2]+" ("+m[1]+")", "ProCurve", m[3]
		}
	case strings.HasPrefix(lower, "huawei"):
		parseHuawei(d, sysObjectID, p)
	case strings.HasPrefix(d, "H3C Comware software"):
		m := regexp.MustCompile(`H3C Comware software. (.+) Product Version\s(.+)\. Copyright`).FindStringSubmatch(d)
		p.Vendor, p.OS = "H3C", "Comware"
		p.Model = "Unknown" // refined from ENTITY-MIB entPhysicalName.1 by applyVendorExtras
		if m != nil {
			p.OSVersion = m[2]
		}
	case strings.HasPrefix(d, "H3C Switch"):
		m := regexp.MustCompile(`H3C Switch (.+) Software Version (.+)Copyright`).FindStringSubmatch(collapseSpaces(d))
		p.Vendor = "H3C"
		if m != nil {
			p.Model, p.OSVersion = m[1], m[2]
		}
	case strings.HasPrefix(d, "H3C Comware Platform Software"):
		m := regexp.MustCompile(`H3C Comware Platform Software, Software Version (.+) H3C (.+)Copyright`).FindStringSubmatch(collapseSpaces(d))
		p.Vendor, p.OS = "H3C", "Comware"
		if m != nil {
			p.OSVersion, p.Model = m[1], m[2]
		}
	case strings.HasPrefix(d, "FSOS "):
		p.Vendor, p.OS = "FiberStore", "FSOS"
		if m := regexp.MustCompile(`FSOS\s+software,\s+[\w]+\s+software\s+\(([\w\s]+)\),\s+Version\s+([\w.]+).*`).FindStringSubmatch(d); m != nil {
			p.Model, p.OSVersion = m[1], m[2]
		}
	case d == "FS728TP":
		p.Vendor, p.Model, p.OS = "Netgear", d, "Netgear"
		p.OSVersion = "" // from .1.3.6.1.4.1.4526.17.2.4.0 by applyVendorExtras
	case strings.HasPrefix(lower, "fastpath switching"):
		p.Vendor, p.Model, p.OS = "Quanta", "Quanta", "VxWorks"
	case strings.HasPrefix(d, "LX Console Manager"):
		p.Vendor = "MRV"
		if m := regexp.MustCompile(`LX Console Manager,\ss\/w\sversion=([0-9a-zA-Z\.]+)$`).FindStringSubmatch(d); m != nil {
			p.OSVersion = m[1]
		}
		// Model / OS come from MRV_System by applyVendorExtras.
	case d == "FNS-SFP-24":
		p.Vendor, p.Model = "IgniteNet", "FNS-SFP-24"
	case strings.HasPrefix(d, "Hitachi Cable"):
		if m := regexp.MustCompile(`(Hitachi Cable) Ethernet Switch ([^\s]+) ([^\s]+)`).FindStringSubmatch(d); m != nil {
			p.Vendor, p.Model, p.OS, p.OSVersion = m[1], m[2], "hitachi os", m[3]
		}
		if b := reJunosBuild.FindStringSubmatch(d); b != nil {
			p.OSDate = phpDate(b[1] + " " + b[2] + " +00:00")
		}
	}
}

// parseHuawei ports vendor_huawei.php.
func parseHuawei(d, sysObjectID string, p *Platform) {
	p.Vendor = "Huawei"
	switch sysObjectID {
	case ".1.3.6.1.4.1.2011.2.123":
		p.Model = "MA5603T"
	case ".1.3.6.1.4.1.2011.2.169":
		p.Model = "MA5616"
	case ".1.3.6.1.4.1.2011.2.80.8":
		p.Model = "MA5600T"
	case ".1.3.6.1.4.1.2011.2.6.6.1":
		p.Model = "MA5300V1"
	case ".1.3.6.1.4.1.2011.2.239.32":
		p.Model = "CE6870-48S6CQ-EI"
	case ".1.3.6.1.4.1.2011.2.239.51":
		p.Model = "CE8861EI"
	case ".1.3.6.1.4.1.2011.2.239.66":
		p.Model = "CE6881-48S6CQ"
	case ".1.3.6.1.4.1.2011.2.239.50":
		p.Model = "CE8850-64CQ-EI"
	case ".1.3.6.1.4.1.2011.2.223.2":
		p.Model = "S7706"
	case ".1.3.6.1.4.1.2011.2.220.35":
		p.Model = "ATN 910C-D"
	}
	if strings.Contains(d, "Huawei Versatile Routing Platform Software") {
		p.OS = "Huawei Versatile Routing Platform Software"
		if pos := strings.Index(d, "uptime is"); pos >= 0 {
			d = strings.TrimSpace(d[:pos])
		}
		if m := regexp.MustCompile(`(?is)^Huawei\s+.*[Vv]ersion\s+([\w.\d]+)\s+.*\s+([\w\-]+)$`).FindStringSubmatch(d); m != nil {
			p.OSVersion = m[1]
			if p.Model == "" {
				p.Model = m[2]
			}
		} else {
			p.OSVersion = "" // Huawei_System softwareVersion() by applyVendorExtras
		}
	} else if m := regexp.MustCompile(`^(S\d+\-[A-Z0-9\-]+)\s+Huawei Versatile Routing Platform Software\s+VRP \(R\) software,Version ([0-9\.]+) \((S[0-9]+) [A-Z0-9]+\)\s+Copyright \(C\) 2007 Huawei Technologies.*$`).FindStringSubmatch(d); m != nil {
		p.Model, p.OS, p.OSVersion = m[1], "Huawei Versatile Routing Platform Software VRP", m[2]
	}
}

// applyVendorExtras performs the extra SNMP lookups the vendor parsers do
// after parsing sysDescr (model/serial from ENTITY-MIB or vendor MIBs).
func (p *Platform) applyVendorExtras(c *Client, descr, sysObjectID string) {
	get := func(oid string) (string, bool) {
		v, err := c.Get(oid)
		return v, err == nil
	}
	switch {
	case strings.HasPrefix(descr, "Brocade ") || strings.HasPrefix(descr, "Foundry Networks, Inc. "):
		if v, ok := get(".1.3.6.1.4.1.1991.1.1.1.1.2.0"); ok {
			p.SerialNumber = v
		} else {
			p.SerialNumber = "(error)"
		}
	case strings.HasPrefix(descr, "Cisco IOS Software") && !strings.HasPrefix(descr, "Cisco IOS Software, IOS-XE"):
		// Plain IOS: model from entPhysicalName.1
		if names, err := c.entityNames(); err == nil && names[1] != "" {
			p.Model = names[1]
		} else {
			p.Model = "Unknown"
		}
	case strings.HasPrefix(descr, "Cumulus"):
		if v, ok := get(oidEntPhysicalDescr + ".1"); ok {
			parts := strings.Fields(v)
			if len(parts) >= 2 {
				p.Model = parts[0] + " " + parts[len(parts)-1]
			}
		}
		if v, ok := get(oidEntPhysicalSerial + ".1"); ok {
			p.SerialNumber = v
		}
	case strings.HasPrefix(descr, "Dell "):
		if v, ok := get(oidEntPhysicalSerial + ".2"); ok {
			p.SerialNumber = v
		} else {
			p.SerialNumber = "(error)"
		}
	case strings.HasPrefix(descr, "ExtremeXOS version"):
		if v, ok := get(oidEntPhysicalDescr + ".1"); ok {
			p.Model = v
		}
	case strings.HasPrefix(descr, "ExtremeXOS "):
		if v, ok := get(".1.3.6.1.4.1.1916.1.1.1.16.0"); ok {
			p.SerialNumber = v
		} else {
			p.SerialNumber = "(error)"
		}
	case strings.HasPrefix(descr, "ProCurve "):
		if v, ok := get(".1.3.6.1.4.1.11.2.36.1.1.2.9.0"); ok {
			p.SerialNumber = v
		} else {
			p.SerialNumber = "(error)"
		}
	case strings.HasPrefix(strings.ToLower(descr), "huawei") && p.OSVersion == "":
		if v, ok := get(".1.3.6.1.4.1.2011.6.3.1.3.0"); ok {
			p.OSVersion = v
		}
	case strings.HasPrefix(descr, "H3C Comware software"):
		if names, err := c.entityNames(); err == nil && names[1] != "" {
			p.Model = names[1]
		} else {
			p.Model = "Unknown"
		}
	case descr == "FS728TP":
		if v, ok := get(".1.3.6.1.4.1.4526.17.2.4.0"); ok {
			p.OSVersion = v
		}
	case strings.HasPrefix(strings.ToLower(descr), "fastpath switching"):
		if v, ok := get(oidEntPhysicalSerial + ".1"); ok {
			p.SerialNumber = v
		} else {
			p.SerialNumber = "(error)"
		}
	case strings.HasPrefix(descr, "LX Console Manager"):
		if v, ok := get(".1.3.6.1.4.1.33.100.1.1.12.0"); ok {
			p.Model = v
		}
		if v, ok := get(".1.3.6.1.4.1.33.100.1.1.1.0"); ok {
			p.OS = v
		}
	}
}

func collapseSpaces(s string) string { return strings.TrimSpace(strings.Join(strings.Fields(s), " ")) }

// phpDate parses the date strings the vendor parsers feed to DateTime.
// It returns nil for anything unparseable (PHP would throw, caught upstream
// for Extreme; other vendors never hit it in practice).
func phpDate(s string) *time.Time {
	layouts := []string{"2006/01/02 15:04:05 -0700", "2006/01/02 15:04:05 -07:00", "2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05 -07:00",
		"2006-01-02", "2006/01/02 15:04:05", "Jan _2 2006 15:04:05 -0700", "Jan _2 2006 15:04:05 -07:00",
		"Jan 2 2006 15:04:05 -0700", "Jan _2 2006 15:04:05", "Jan 2 2006 15:04:05"}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}
