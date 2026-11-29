package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Application version constants, mirroring version.php.
const (
	ApplicationVersion   = "7.4.1"
	ApplicationVerDate   = "2026092800"
	DocumentationVersion = "7.4"
)

// User privilege levels, mirroring IXP\Models\User::AUTH_*.
const (
	AuthPublic    = 0
	AuthCustUser  = 1
	AuthCustAdmin = 2
	AuthSuperuser = 3
)

// Config is the fully resolved configuration tree. Field groups mirror the
// PHP config/*.php files so operators can cross-reference the existing
// IXP Manager documentation.
type Config struct {
	App          AppConfig
	Identity     IdentityConfig
	IXP          IXPConfig
	IXPAPI       IXPAPIConfig
	IXPFe        IXPFeConfig
	IXPTools     IXPToolsConfig
	Grapher      GrapherConfig
	ContactGroup ContactGroupConfig
	Helpdesk     HelpdeskConfig
	Services     ServicesConfig
	Google2FA    Google2FAConfig
	Password     PasswordPolicyConfig
	Mail         MailConfig
	MailLists    MailingListConfig
	Session      SessionConfig
	Cache        CacheConfig
	Queue        QueueConfig
	Logging      LoggingConfig
	Auth         AuthConfig
}

// AuthConfig holds lockout / remember-me settings (config/auth.php).
type AuthConfig struct {
	PasswordAttempts          int
	MaxLoginThrottleMin       int
	PasswordAttemptsExpiryMin int
	RememberTokenExpireMin    int // AUTH_TOKEN_EXPIRE, 30 days
	PasswordResetExpireMin    int // 7 days
	PeeringDBEnabled          bool
	PeeringDBPrivs            int
	// SessionCookie is computed like Str::slug(APP_NAME)."_session".
	SessionCookie string
}

type AppConfig struct {
	Name     string
	Env      string // local / production / testing
	Debug    bool
	URL      string // APP_URL, no trailing slash
	Key      string // APP_KEY (Laravel base64:... ; used for cookie encryption)
	Timezone string
	Locale   string
}

type IdentityConfig struct {
	LegalName       string
	OrgName         string
	Name            string
	Sitename        string
	TitleName       string
	Email           string
	TestEmail       string
	RSVPEmail       string
	Watermark       string
	SupportEmail    string
	SupportPhone    string
	SupportHours    string
	BillingEmail    string
	BillingPhone    string
	BillingHours    string
	CorporateURL    string
	BigLogo         string
	LocationCity    string
	LocationCountry string
	DefaultVLAN     int
}

type IXPConfig struct {
	Reseller struct {
		Enabled   bool
		NoBilling bool
	}
	AS112UIActive  bool
	PeeringManager struct {
		TestMode  bool
		TestEmail string
		TestNote  string
		TestDate  string
	}
	PeeringMatrixLookbackDays int
	IRRDB                     struct {
		Utility              string // bgpq3 | bgpq4
		BGPQ3Path            string
		BGPQ4Path            string
		DefaultMaxPrefixes   int
		DefaultMaxPrefixesV6 int
		MinV4SubnetSize      int
		MinV6SubnetSize      int
	}
	Exec struct {
		Arping string
	}
	RPKI struct {
		RTR1 RPKIServer
		RTR2 RPKIServer
	}
	NoTransitASNs struct {
		Exclude  []string
		Override []string // IXP_NO_TRANSIT_ASNS_OVERRIDE; empty+Set = disable filtering
		Set      bool     // whether the override env var was present
	}
	SNMP struct {
		AllowedInterfaceTypes []int
	}
}

type RPKIServer struct {
	Host       string
	Port       int
	MinVersion int
	MaxVersion int
	Enabled    bool
}

type IXPAPIConfig struct {
	JSONExportSchema struct {
		Public    bool
		AccessKey string
		Excludes  JSONExportExcludes
	}
	RIR struct {
		Password   string
		EmailFrom  string
		EmailTo    string
		RipeAPIKey string
	}
	Nagios struct {
		BirdseyeCheck           string
		BirdseyeBGPSessionCheck string
		InfraHost               string
		CustomerHost            string
		InfraService            string
		CustomerService         string
	}
	PeeringDB struct {
		APIKey      string
		URL         string
		IXPWWW      string
		APICacheTTL int
	}
	IXPManagerDotOrg struct {
		BaseURL string
	}
	IXPDB struct {
		IXPAPI string
		IXPWWW string
	}
	Whois struct {
		CacheTTL int
		ASN      WhoisServer
		ASN2     WhoisServer
		Prefix   WhoisServer
	}
	AtlasMeasurementKey      string
	UnsecuredAPIAccess       bool
	AllowAPIKeysGetParameter bool
}

type JSONExportExcludes struct {
	RFC5398 bool
	RFC6996 bool
	Tags    bool
	ASNum   bool
	Switch  bool
	IXP     bool
	Member  bool
	IntInfo bool
	// Raw pipe-separated lists from the environment (IXP_API_JSONEXPORTSCHEMA_EXCLUDE_*).
	ExcludeASNumList   string
	ExcludeTagList     string
	ExcludeSwitchList  string
	ExcludeIXPList     string
	ExcludeMemberList  string
	ExcludeIntInfoList string
}

type WhoisServer struct {
	Host string
	Port int
}

// ContactGroupConfig mirrors config/contact_group.php (types).
type ContactGroupConfig struct {
	// Types maps the group type key to its label (ROLE is special: it drives
	// the "role" form elements).
	Types map[string]string
}

type IXPFeConfig struct {
	SkinningSmarty     string
	CustomerNameFormat string
	Lang               struct {
		Customer struct {
			One    string
			Many   string
			Owner  string
			Owners string
		}
	}
	Frontend struct {
		Disabled map[string]bool
	}
	Interfaces struct {
		ChannelGroupStart int
		ChannelGroupEnd   int
	}
	RSFilters struct {
		TTL string
	}
	Customer struct {
		Form struct {
			Placeholders struct {
				Phone string
			}
		}
		BillingUpdatesNotify string
		Notes                struct {
			OnlySendTo string
		}
		DetailsPublic bool
	}
	Layer2Addresses struct {
		CustomerCanEdit        bool
		MinAddresses           int
		MaxAddresses           int
		EmailOnSuperuserChange bool
		EmailOnCustomerChange  bool
		EmailOnChangeDest      string
	}
	AdminDashboard struct {
		DefaultGraphPeriod string
	}
	User struct {
		HideMobile bool
	}
	LoginHistory struct {
		Enabled bool
	}
	APIKeys struct {
		MaxKeys              int
		HistoryRetentionDays int
		MaxExpiresDuration   string
	}
	AppPasswords struct {
		MaxPasswords         int
		DefaultAlgorithm     string
		UserCanChange        bool
		HistoryRetentionDays int
		MaxExpiresDuration   string
	}
	VLANInterfaces struct {
		HostnameRequired bool
		MaxPrefixEnabled bool
	}
	IXFSources    []IXFSource
	Documentation struct {
		BaseURL string
	}
}

type IXFSource struct {
	Name string
	URL  string
	IXID int
}

type IXPToolsConfig struct {
	PeeringMatrix            []PeeringMatrixLAN
	PrimaryPeeringLANVLANTag int
	BillingUpdatesNotify     string
	RIRRipePassword          string
	Weathermap               []Weathermap
	Logger                   struct {
		Email struct {
			From   string
			To     string
			Prefix string
			Level  int
		}
	}
}

type PeeringMatrixLAN struct {
	Name   string
	Number int
}

type Weathermap struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Menu   string `json:"menu"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type GrapherConfig struct {
	Backends []string // ordered list: dummy | mrtg | sflow | smokeping
	Dummy    struct {
		LogDir string
	}
	MRTG struct {
		DBType     string // log | rrd
		WorkDir    string
		LogDir     string
		SNMPPasswd string
		Trunks     map[string]TrunkDefinition
	}
	Sflow struct {
		Enabled               bool
		ShowGraphsOnIndexPage bool
		Root                  string
	}
	Smokeping struct {
		Enabled   bool
		URL       string
		Overrides map[string]SmokepingOverride
	}
	Cache struct {
		Enabled  bool
		Store    string
		Lifetime int
	}
	Access struct {
		IXP            int
		Infrastructure int
		Location       int
		Switch         int
		Trunk          int
		VLAN           int
		Customer       string // privilege level or 'own_graphs_only'
		P2P            string
		Latency        string
	}
	CLI struct {
		TrafficDifferentials struct {
			StddevCalcLength int
		}
		TrafficDaily struct {
			DeleteOld     bool
			DeleteOldDays int
		}
	}
}

// TrunkDefinition mirrors config/grapher_trunks.php entries.
type TrunkDefinition struct {
	Title      string
	Ports      []string // switchid:port pairs
	BitRate    int64
	Stddev     int
	LatencyURL string
}

// SmokepingOverride mirrors config/grapher_smokeping_overrides.php entries.
type SmokepingOverride struct {
	IXP      string
	Infra    string
	Switch   string
	Location string
	Customer string
	VLAN     string
	P2P      string
	Trunk    string
}

type HelpdeskConfig struct {
	Backend string // none | zendesk
	Zendesk struct {
		Subdomain string
		Token     string
		Email     string
	}
}

type ServicesConfig struct {
	PeeringDB struct {
		ClientID     string
		ClientSecret string
		Redirect     string
	}
	Mailgun struct {
		Domain   string
		Secret   string
		Endpoint string
	}
}

type Google2FAConfig struct {
	Enabled            bool
	Window             int
	EnforceForUsers    int
	View               string
	SessionVar         string
	OTPInput           string
	ErrorWrongOTP      string
	ErrorCannotBeEmpty string
	ErrorUnknown       string
}

type PasswordPolicyConfig struct {
	MinimumLength    int
	MaximumLength    int
	NotCompromised   bool
	RequireNumbers   bool
	RequireMixedCase bool
	RequireSymbols   bool
}

type MailConfig struct {
	Mailer      string // smtp | sendmail | log | array
	Host        string
	Port        int
	Username    string
	Password    string
	Encryption  string
	FromAddress string
	FromName    string
	// AlertsRecipient is mail.alerts_recipient (IDENTITY_ALERTS_NAME / IDENTITY_ALERTS_EMAIL).
	AlertsRecipientName    string
	AlertsRecipientAddress string
}

type MailingListConfig struct {
	Enabled bool
	Lists   map[string]MailingList
	Mailman struct {
		ListMembers   string
		AddMembers    string
		RemoveMembers string
		ChangePw      string
	}
}

type MailingList struct {
	Name    string
	Desc    string
	Email   string
	Archive string
}

type SessionConfig struct {
	Driver        string // file | database | redis | array
	Lifetime      int    // minutes
	ExpireOnClose bool
	Secure        bool
	HttpOnly      bool
	SameSite      string
	Path          string
	Domain        string
}

type CacheConfig struct {
	Driver string // file | array | database | redis
	Path   string
}

type QueueConfig struct {
	Driver   string // sync | database | redis
	Database string
	Table    string
	Redis    string
}

type LoggingConfig struct {
	Level string
	Path  string
	Daily bool
	Days  int
}

// Load builds a Config from the .env at envPath (if present) and the process
// environment. baseDir is the application root and is used to resolve
// relative defaults the PHP app derives from base_path().
func Load(envPath, baseDir string) (*Config, error) {
	env, err := LoadDotEnv(envPath)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	c.fill(env, baseDir)
	return c, nil
}

func (c *Config) fill(e *Env, baseDir string) {
	// ---- app ----
	c.App.Env = e.StringOpt("APP_ENV", "production")
	c.App.Debug = e.Bool("APP_DEBUG", false)
	c.App.URL = strings.TrimRight(e.StringOpt("APP_URL", "http://localhost"), "/")
	c.App.Key = e.StringOpt("APP_KEY", "")
	c.App.Timezone = e.StringOpt("APP_TIMEZONE", "UTC")
	c.App.Locale = e.StringOpt("APP_LOCALE", "en")
	c.App.Name = e.StringOpt("APP_NAME", "IXP Manager")

	// ---- identity ----
	id := &c.Identity
	id.LegalName = e.StringOpt("IDENTITY_LEGALNAME", "IXP")
	id.OrgName = e.StringOpt("IDENTITY_ORGNAME", "IXP")
	id.Name = e.StringOpt("IDENTITY_NAME", "IXP")
	id.Sitename = e.StringOpt("IDENTITY_SITENAME", "IXP Manager")
	id.TitleName = e.StringOpt("IDENTITY_TITLENAME", e.StringOpt("IDENTITY_SITENAME", "IXP Manager"))
	id.Email = e.StringOpt("IDENTITY_EMAIL", "ixp@example.com")
	id.TestEmail = e.StringOpt("IDENTITY_TESTEMAIL", "ixp@example.com")
	id.RSVPEmail = e.StringOpt("IDENTITY_RSVPEMAIL", "ixp@example.com")
	id.Watermark = e.StringOpt("IDENTITY_WATERMARK", "IXP Manager")
	id.SupportEmail = e.StringOpt("IDENTITY_SUPPORT_EMAIL", "ixp@example.com")
	id.SupportPhone = e.StringOpt("IDENTITY_SUPPORT_PHONE", "+353 20 912 2000")
	id.SupportHours = e.StringOpt("IDENTITY_SUPPORT_HOURS", "24x7")
	id.BillingEmail = e.StringOpt("IDENTITY_BILLING_EMAIL", "ixp@example.com")
	id.BillingPhone = e.StringOpt("IDENTITY_BILLING_PHONE", "+353 20 912 2000")
	id.BillingHours = e.StringOpt("IDENTITY_BILLING_HOURS", "8x5")
	id.CorporateURL = e.StringOpt("IDENTITY_CORPORATE_URL", "https://www.example.com/")
	id.BigLogo = e.StringOpt("IDENTITY_BIGLOGO", "https://www.ixpmanager.org/images/logos/ixp-manager.png")
	id.LocationCity = e.StringOpt("IDENTITY_CITY", "Cork")
	id.LocationCountry = e.StringOpt("IDENTITY_COUNTRY", "IE")
	id.DefaultVLAN = e.Int("IDENTITY_DEFAULT_VLAN", 1)

	// ---- ixp ----
	c.ContactGroup.Types = map[string]string{"ROLE": "Role"}
	if raw := strings.TrimSpace(e.StringOpt("IXP_CONTACT_GROUP_TYPES", "")); raw != "" {
		c.ContactGroup.Types = map[string]string{}
		for _, kv := range strings.Split(raw, ",") {
			p := strings.SplitN(kv, "=", 2)
			if len(p) == 2 {
				c.ContactGroup.Types[strings.TrimSpace(p[0])] = strings.TrimSpace(p[1])
			} else {
				c.ContactGroup.Types[strings.TrimSpace(p[0])] = strings.TrimSpace(p[0])
			}
		}
	}
	c.IXP.Reseller.Enabled = e.Bool("IXP_RESELLER_ENABLED", false)
	c.IXP.Reseller.NoBilling = e.Bool("IXP_RESELLER_RESOLD_BILLING", false)
	c.IXP.AS112UIActive = e.Bool("IXP_AS112_UI_ACTIVE", false)
	c.IXP.PeeringManager.TestMode = e.Bool("PEERING_MANAGER_TESTMODE", false)
	c.IXP.PeeringManager.TestEmail = e.StringOpt("PEERING_MANAGER_TESTEMAIL", "user@example.com")
	c.IXP.PeeringManager.TestNote = e.StringOpt("PEERING_MANAGER_TESTNOTE", "")
	c.IXP.PeeringManager.TestDate = e.StringOpt("PEERING_MANAGER_TESTDATE", "")
	c.IXP.PeeringMatrixLookbackDays = e.Int("IXP_PEERING_MATRIX_LOOKBACK_DAYS", 28)
	c.IXP.IRRDB.Utility = e.StringOpt("IXP_IRRDB_UTILITY", "bgpq3")
	c.IXP.IRRDB.MinV4SubnetSize = e.Int("IXP_IRRDB_MIN_V4_SUBNET_SIZE", 24)
	c.IXP.IRRDB.MinV6SubnetSize = e.Int("IXP_IRRDB_MIN_V6_SUBNET_SIZE", 48)
	c.IXP.IRRDB.BGPQ3Path = e.StringOpt("IXP_IRRDB_BGPQ3_PATH", "bgpq3")
	c.IXP.IRRDB.BGPQ4Path = e.StringOpt("IXP_IRRDB_BGPQ4_PATH", "bgpq4")
	c.IXP.IRRDB.DefaultMaxPrefixes = e.Int("IXP_IRRDB_DEFAULT_MAXPREFIXES", 20)
	c.IXP.IRRDB.DefaultMaxPrefixesV6 = e.Int("IXP_IRRDB_DEFAULT_MAXPREFIXES_V6", 5)
	c.IXP.Exec.Arping = e.StringOpt("IXP_EXEC_ARPING", "/usr/bin/arping")
	rpki := &c.IXP.RPKI
	rpki.RTR1.Host = e.StringNullable("IXP_RPKI_RTR1_HOST")
	rpki.RTR1.Port = e.Int("IXP_RPKI_RTR1_PORT", 3323)
	rpki.RTR1.MinVersion = e.Int("IXP_RPKI_RTR1_MIN_VERSION", 0)
	rpki.RTR1.MaxVersion = e.Int("IXP_RPKI_RTR1_MAX_VERSION", 0)
	rpki.RTR1.Enabled = rpki.RTR1.Host != ""
	rpki.RTR2.Host = e.StringNullable("IXP_RPKI_RTR2_HOST")
	rpki.RTR2.Port = e.Int("IXP_RPKI_RTR2_PORT", 3323)
	rpki.RTR2.MinVersion = e.Int("IXP_RPKI_RTR2_MIN_VERSION", 0)
	rpki.RTR2.MaxVersion = e.Int("IXP_RPKI_RTR2_MAX_VERSION", 0)
	rpki.RTR2.Enabled = rpki.RTR2.Host != ""
	c.IXP.NoTransitASNs.Exclude = e.StringSlice("IXP_NO_TRANSIT_ASNS_EXCLUDE", nil)
	if _, ok := e.Get("IXP_NO_TRANSIT_ASNS_OVERRIDE"); ok && e.StringOpt("IXP_NO_TRANSIT_ASNS_OVERRIDE", "") != "false" {
		c.IXP.NoTransitASNs.Set = true
		c.IXP.NoTransitASNs.Override = e.StringSlice("IXP_NO_TRANSIT_ASNS_OVERRIDE", nil)
	}
	for _, s := range e.StringSlice("IXP_SNMP_ALLOWED_INTERFACE_TYPES", []string{"6", "117", "161", "53", "135"}) {
		if n, err := strconv.Atoi(s); err == nil {
			c.IXP.SNMP.AllowedInterfaceTypes = append(c.IXP.SNMP.AllowedInterfaceTypes, n)
		}
	}

	// ---- ixp_api ----
	js := &c.IXPAPI.JSONExportSchema
	js.Public = e.Bool("IXP_API_JSONEXPORTSCHEMA_PUBLIC", true)
	js.AccessKey = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_ACCESS_KEY")
	js.Excludes.RFC5398 = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_RFC5398", true)
	js.Excludes.RFC6996 = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_RFC6996", true)
	js.Excludes.Tags = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_TAGS", false)
	js.Excludes.ASNum = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_ASNUM", false)
	js.Excludes.Switch = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_SWITCH", false)
	js.Excludes.IXP = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_IXP", false)
	js.Excludes.Member = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_MEMBER", false)
	js.Excludes.IntInfo = e.Bool("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_INTINFO", false)
	js.Excludes.ExcludeASNumList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_ASNUM")
	js.Excludes.ExcludeTagList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_TAGS")
	js.Excludes.ExcludeSwitchList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_SWITCH")
	js.Excludes.ExcludeIXPList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_IXP")
	js.Excludes.ExcludeMemberList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_MEMBER")
	js.Excludes.ExcludeIntInfoList = e.StringNullable("IXP_API_JSONEXPORTSCHEMA_EXCLUDE_INTINFO")
	c.IXPAPI.RIR.Password = e.StringOpt("IXP_API_RIR_PASSWORD", "xxxxx")
	c.IXPAPI.RIR.EmailFrom = e.StringNullable("IXP_API_RIR_EMAIL_FROM")
	c.IXPAPI.RIR.EmailTo = e.StringNullable("IXP_API_RIR_EMAIL_TO")
	c.IXPAPI.RIR.RipeAPIKey = e.StringNullable("IXP_RIPE_API_KEY")
	ng := &c.IXPAPI.Nagios
	ng.BirdseyeCheck = e.StringOpt("IXP_API_NAGIOS_BIRDSEYE_CHECK", "/usr/local/nagios-plugins-other/nagios-check-birdseye.php")
	ng.BirdseyeBGPSessionCheck = e.StringOpt("IXP_API_NAGIOS_BIRDSEYE_BGP_SESSION_CHECK", "/usr/local/nagios-plugins-other/nagios-check-birdseye-bgp-sessions.php")
	ng.InfraHost = e.StringOpt("IXP_API_NAGIOS_INFRA_HOST", "generic-host")
	ng.CustomerHost = e.StringOpt("IXP_API_NAGIOS_CUSTOMER_HOST", "generic-host")
	ng.InfraService = e.StringOpt("IXP_API_NAGIOS_INFRA_SERVICE", "generic-service")
	ng.CustomerService = e.StringOpt("IXP_API_NAGIOS_CUSTOMER_SERVICE", "generic-service")
	c.IXPAPI.PeeringDB.APIKey = e.StringNullable("IXP_API_PEERING_DB_API_KEY")
	c.IXPAPI.PeeringDB.URL = e.StringOpt("IXP_API_PEERING_DB_URL", "https://www.peeringdb.com/api")
	c.IXPAPI.PeeringDB.IXPWWW = e.StringOpt("IXP_WWW_PEERING_DB_IXP_URL", "https://www.peeringdb.com/ix/%%COL%%")
	c.IXPAPI.PeeringDB.APICacheTTL = 3600
	c.IXPAPI.IXPManagerDotOrg.BaseURL = e.StringOpt("IXP_MANAGER_DOTORG_BASE_URL", "https://www.ixpmanager.org")
	c.IXPAPI.IXPDB.IXPAPI = e.StringOpt("IXP_API_IXPDB_IXP_URL", "https://api.ixpdb.net/v1/provider/list")
	c.IXPAPI.IXPDB.IXPWWW = e.StringOpt("IXP_WWW_IXPDB_IXP_URL", "https://ixpdb.euro-ix.net/en/explore/ixp/%%COL%%/")
	w := &c.IXPAPI.Whois
	w.CacheTTL = e.Int("IXP_API_WHOIS_CACHE_TTL", 60*60*12)
	w.ASN = WhoisServer{Host: e.StringOpt("IXP_API_WHOIS_ASN_HOST", "whois.peeringdb.com"), Port: e.Int("IXP_API_WHOIS_ASN_PORT", 43)}
	w.ASN2 = WhoisServer{Host: e.StringOpt("IXP_API_WHOIS_ASN2_HOST", "whois.cymru.com"), Port: e.Int("IXP_API_WHOIS_ASN2_PORT", 43)}
	w.Prefix = WhoisServer{Host: e.StringOpt("IXP_API_WHOIS_PREFIX_HOST", "bgp.tools"), Port: e.Int("IXP_API_WHOIS_PREFIX_PORT", 43)}
	c.IXPAPI.AtlasMeasurementKey = e.StringOpt("ATLAS_MEASUREMENT_KEY", "")
	c.IXPAPI.UnsecuredAPIAccess = e.Bool("UNSECURED_API_ACCESS", false)
	c.IXPAPI.AllowAPIKeysGetParameter = e.Bool("IXP_ALLOW_DEPRECATED_APIKEYS_VIA_GET", false)

	// ---- ixp_fe ----
	fe := &c.IXPFe
	fe.SkinningSmarty = e.StringOpt("VIEW_SMARTY_SKIN", "")
	fe.CustomerNameFormat = e.StringOpt("IXP_FE_CUSTOMER_NAME_FORMAT", "%a (AS%i)")
	fe.Lang.Customer.One = e.StringOpt("IXP_FE_FRONTEND_CUSTOMER_ONE", "member")
	fe.Lang.Customer.Many = e.StringOpt("IXP_FE_FRONTEND_CUSTOMER_MANY", "members")
	fe.Lang.Customer.Owner = e.StringOpt("IXP_FE_FRONTEND_CUSTOMER_OWNER", "member's")
	fe.Lang.Customer.Owners = e.StringOpt("IXP_FE_FRONTEND_CUSTOMER_OWNERS", "members'")
	fe.Frontend.Disabled = map[string]bool{
		"app-passwords":                      e.Bool("IXP_FE_FRONTEND_DISABLED_APP_PASSWORD", false),
		"console-server-connection":          e.Bool("IXP_FE_FRONTEND_DISABLED_CONSOLE", false),
		"cust-kit":                           e.Bool("IXP_FE_FRONTEND_DISABLED_CUSTKIT", false),
		"docstore":                           e.Bool("IXP_FE_FRONTEND_DISABLED_DOCSTORE", false),
		"docstore_customer":                  e.Bool("IXP_FE_FRONTEND_DISABLED_DOCSTORE_CUSTOMER", false),
		"" /* placeholder for config key */ : false,
		"filtered-prefixes":                  e.Bool("IXP_FE_FRONTEND_DISABLED_FILTERED_PREFIXES", true),
		"logs":                               e.Bool("IXP_FE_FRONTEND_DISABLED_LOGS", false),
		"logo":                               e.Bool("IXP_FE_FRONTEND_DISABLED_LOGO", true),
		"lg":                                 e.Bool("IXP_FE_FRONTEND_DISABLED_LOOKING_GLASS", true),
		"peering-manager":                    e.Bool("IXP_FE_FRONTEND_DISABLED_PEERING_MANAGER", false),
		"peering-matrix":                     e.Bool("IXP_FE_FRONTEND_DISABLED_PEERING_MATRIX", false),
		"phpinfo":                            e.Bool("IXP_FE_FRONTEND_DISABLED_PHPINFO", true),
		"ripe-atlas":                         true,
		"rs-filters":                         e.Bool("IXP_FE_FRONTEND_DISABLED_RS_FILTERS", true),
		"settings":                           e.Bool("IXP_FE_FRONTEND_DISABLED_SETTINGS", false),
	}
	delete(fe.Frontend.Disabled, "")
	fe.Interfaces.ChannelGroupStart = e.Int("IXP_FE_CHANNELGROUP_START", 1)
	fe.Interfaces.ChannelGroupEnd = e.Int("IXP_FE_CHANNELGROUP_END", 1000)
	fe.RSFilters.TTL = e.StringOpt("IXP_FE_RS_FILTERS_TIME_TO_LIVE", "There is no information available as to how often the route servers are updated.")
	fe.Customer.Form.Placeholders.Phone = e.StringOpt("IXP_FE_CUSTOMER_FORM_PLACEHOLDER_PHONE", "+353 20 910 1234")
	fe.Customer.BillingUpdatesNotify = e.StringNullable("IXP_FE_CUSTOMER_BILLING_UPDATES_NOTIFY")
	fe.Customer.Notes.OnlySendTo = e.StringNullable("IXP_FE_CUSTOMER_NOTES_ONLYSENDTO")
	fe.Customer.DetailsPublic = e.Bool("IXP_FE_CUSTOMER_DETAILS_PUBLIC", true)
	l2 := &fe.Layer2Addresses
	l2.CustomerCanEdit = e.Bool("IXP_FE_LAYER2_ADDRESSES_CUST_CAN_EDIT", false)
	l2.MinAddresses = e.Int("IXP_FE_LAYER2_ADDRESSES_CUST_PARAMS_MIN_ADDRESSES", 1)
	l2.MaxAddresses = e.Int("IXP_FE_LAYER2_ADDRESSES_CUST_PARAMS_MAX_ADDRESSES", 2)
	l2.EmailOnSuperuserChange = e.Bool("IXP_FE_LAYER2_ADDRESSES_EMAIL_ON_SUPERUSER_CHANGE", false)
	l2.EmailOnCustomerChange = e.Bool("IXP_FE_LAYER2_ADDRESSES_EMAIL_ON_CUSTOMER_CHANGE", false)
	l2.EmailOnChangeDest = e.StringNullable("IXP_FE_LAYER2_ADDRESSES_EMAIL_ON_CHANGE_DEST")
	fe.AdminDashboard.DefaultGraphPeriod = e.StringOpt("IXP_FE_ADMIN_DASHBOARD_DEFAULT_GRAPH_PERIOD", "week")
	fe.User.HideMobile = e.Bool("IXP_FE_USER_HIDE_MOBILE", false)
	fe.LoginHistory.Enabled = e.Bool("IXP_FE_LOGIN_HISTORY_ENABLED", true)
	fe.APIKeys.MaxKeys = e.Int("IXP_FE_API_KEYS_MAX", 10)
	fe.APIKeys.HistoryRetentionDays = e.Int("IXP_FE_API_KEYS_HISTORY_RETENTION_DAYS", 90)
	fe.APIKeys.MaxExpiresDuration = e.StringOpt("IXP_FE_API_KEYS_MAX_EXPIRES_DURATION", "1 year")
	fe.AppPasswords.MaxPasswords = e.Int("IXP_FE_APP_PASSWORDS_MAX", 50)
	fe.AppPasswords.DefaultAlgorithm = e.StringOpt("IXP_FE_APP_PASSWORDS_DEFAULT_ALGO", "bcrypt")
	fe.AppPasswords.UserCanChange = e.Bool("IXP_FE_APP_PASSWORDS_USER_CAN_CHANGE", false)
	fe.AppPasswords.HistoryRetentionDays = e.Int("IXP_FE_APP_PASSWORDS_HISTORY_RETENTION_DAYS", 90)
	fe.AppPasswords.MaxExpiresDuration = e.StringOpt("IXP_FE_APP_PASSWORDS_MAX_EXPIRES_DURATION", "1 year")
	fe.VLANInterfaces.HostnameRequired = e.Bool("IXP_FE_VLANINTERFACES_HOSTNAME_REQUIRED", true)
	fe.VLANInterfaces.MaxPrefixEnabled = e.Bool("IXP_FE_VLANINTERFACES_MAX_PREFIX_ENABLED", true)
	fe.IXFSources = defaultIXFSources()
	fe.Documentation.BaseURL = e.StringOpt("IXP_FE_DOCUMENTATION_BASE_URL", "https://docs.ixpmanager.org/"+DocumentationVersion)

	// ---- ixp_tools ----
	c.IXPTools.PeeringMatrix = []PeeringMatrixLAN{
		{Name: "Public Peering LAN #1", Number: 100},
		{Name: "Public Peering LAN #2", Number: 120},
	}
	c.IXPTools.PrimaryPeeringLANVLANTag = 1
	c.IXPTools.BillingUpdatesNotify = "accounts1@example.com"
	c.IXPTools.RIRRipePassword = "supersecret"
	c.IXPTools.Weathermap = []Weathermap{{
		ID: 1, Name: "Weathermap for Peering LAN 1", Menu: "Weathermap - LAN 1",
		URL: "https://www.example.com/weathermap-lan1-plain.html", Width: 900, Height: 1200,
	}}
	c.IXPTools.Logger.Email.From = "ixp-logger@example.com"
	c.IXPTools.Logger.Email.To = "ixp-notify-list@example.com"
	c.IXPTools.Logger.Email.Prefix = "IXP_ERROR"
	c.IXPTools.Logger.Email.Level = 3

	// ---- grapher ----
	g := &c.Grapher
	g.Backends = e.StringSlice("GRAPHER_BACKENDS", []string{"dummy"})
	// GRAPHER_BACKENDS is pipe separated in PHP: "mrtg|sflow"
	if raw, ok := e.Get("GRAPHER_BACKENDS"); ok && strings.Contains(raw, "|") {
		g.Backends = nil
		for _, b := range strings.Split(raw, "|") {
			if b = strings.TrimSpace(b); b != "" {
				g.Backends = append(g.Backends, b)
			}
		}
	}
	g.Dummy.LogDir = e.StringOpt("GRAPHER_BACKEND_DUMMY_LOGDIR", filepath.Join(baseDir, "data", "grapher", "dummy"))
	g.MRTG.DBType = e.StringOpt("GRAPHER_BACKEND_MRTG_DBTYPE", "log")
	g.MRTG.WorkDir = e.StringOpt("GRAPHER_BACKEND_MRTG_WORKDIR", "/tmp")
	g.MRTG.LogDir = e.StringOpt("GRAPHER_BACKEND_MRTG_LOGDIR", "/tmp")
	g.MRTG.SNMPPasswd = e.StringOpt("GRAPHER_BACKEND_MRTG_SNMPPASSWD", "soopersecret")
	g.MRTG.Trunks = map[string]TrunkDefinition{}
	g.Sflow.Enabled = e.Bool("GRAPHER_BACKEND_SFLOW_ENABLED", false)
	g.Sflow.ShowGraphsOnIndexPage = e.Bool("GRAPHER_BACKEND_SFLOW_SHOW_ON_INDEX", false)
	g.Sflow.Root = e.StringOpt("GRAPHER_BACKEND_SFLOW_ROOT", "http://www.example.com/")
	g.Smokeping.Enabled = e.Bool("GRAPHER_BACKEND_SMOKEPING_ENABLED", false)
	g.Smokeping.URL = e.StringOpt("GRAPHER_BACKEND_SMOKEPING_URL", "http://www.example.com/")
	g.Smokeping.Overrides = map[string]SmokepingOverride{}
	g.Cache.Enabled = e.Bool("GRAPHER_CACHE_ENABLED", true)
	g.Cache.Store = e.StringOpt("GRAPHER_CACHE_STORE", "file")
	g.Cache.Lifetime = 5
	g.Access.IXP = accessLevel(e, "GRAPHER_ACCESS_IXP", AuthPublic)
	g.Access.Infrastructure = accessLevel(e, "GRAPHER_ACCESS_INFRASTRUCTURE", AuthPublic)
	g.Access.Location = accessLevel(e, "GRAPHER_ACCESS_LOCATION", AuthPublic)
	g.Access.Switch = accessLevel(e, "GRAPHER_ACCESS_SWITCH", AuthPublic)
	g.Access.Trunk = accessLevel(e, "GRAPHER_ACCESS_TRUNK", AuthPublic)
	g.Access.VLAN = accessLevel(e, "GRAPHER_ACCESS_VLAN", AuthPublic)
	g.Access.Customer = accessString(e, "GRAPHER_ACCESS_CUSTOMER", "own_graphs_only")
	g.Access.P2P = accessString(e, "GRAPHER_ACCESS_P2P", "own_graphs_only")
	g.Access.Latency = accessString(e, "GRAPHER_ACCESS_LATENCY", "own_graphs_only")
	g.CLI.TrafficDifferentials.StddevCalcLength = e.Int("GRAPHER_CLI_TRAFFICDIFFERENTIALS_CALC_LEN", 60)
	g.CLI.TrafficDaily.DeleteOld = e.Bool("GRAPHER_CLI_TRAFFICDAILY_DELETE_OLD", true)
	g.CLI.TrafficDaily.DeleteOldDays = e.Int("GRAPHER_CLI_TRAFFICDAILY_DELETE_OLD_DAYS", 140)

	// ---- helpdesk ----
	c.Helpdesk.Backend = e.StringOpt("HELPDESK_BACKEND", "none")
	c.Helpdesk.Zendesk.Subdomain = e.StringOpt("HELPDESK_ZENDESK_SUBDOMAIN", "xxx")
	c.Helpdesk.Zendesk.Token = e.StringOpt("HELPDESK_ZENDESK_TOKEN", "xxx")
	c.Helpdesk.Zendesk.Email = e.StringOpt("HELPDESK_ZENDESK_EMAIL", "xxx")

	// ---- services ----
	c.Services.PeeringDB.ClientID = e.StringNullable("PEERINGDB_OAUTH_CLIENT_ID")
	c.Services.PeeringDB.ClientSecret = e.StringNullable("PEERINGDB_OAUTH_CLIENT_SECRET")
	c.Services.PeeringDB.Redirect = e.StringNullable("PEERINGDB_OAUTH_REDIRECT")
	c.Services.Mailgun.Domain = e.StringNullable("MAILGUN_DOMAIN")
	c.Services.Mailgun.Secret = e.StringNullable("MAILGUN_SECRET")
	c.Services.Mailgun.Endpoint = e.StringOpt("MAILGUN_ENDPOINT", "api.mailgun.net")

	// ---- 2fa / passwords ----
	c.Google2FA.Enabled = e.Bool("2FA_ENABLED", true)
	c.Google2FA.Window = e.Int("2FA_WINDOW", 1)
	c.Google2FA.EnforceForUsers = e.Int("2FA_ENFORCE_FOR_USERS", AuthCustUser)
	c.Google2FA.View = "user.2fa.login-form"
	c.Google2FA.SessionVar = "google2fa"
	c.Google2FA.OTPInput = "one_time_password"
	c.Google2FA.ErrorWrongOTP = "The one time password entered was wrong."
	c.Google2FA.ErrorCannotBeEmpty = "One time password cannot be empty."
	c.Google2FA.ErrorUnknown = "An unknown error has occurred. Please try again."

	pp := &c.Password
	defMin := 15
	if c.Google2FA.Enabled && c.Google2FA.EnforceForUsers != 0 {
		defMin = 8
	}
	pp.MinimumLength = clamp(e.Int("PASSWORD_POLICY_MINIMUM_LENGTH", defMin), 8, 72)
	pp.MaximumLength = 72
	pp.NotCompromised = e.Bool("PASSWORD_POLICY_REQUIRE_NOT_COMPROMISED", true)
	pp.RequireNumbers = e.Bool("PASSWORD_POLICY_REQUIRE_NUMBERS", false)
	pp.RequireMixedCase = e.Bool("PASSWORD_POLICY_REQUIRE_MIXED_CASE", false)
	pp.RequireSymbols = e.Bool("PASSWORD_POLICY_REQUIRE_SYMBOLS", false)

	// ---- mail ----
	c.Mail.Mailer = e.StringOpt("MAIL_MAILER", "smtp")
	c.Mail.Host = e.StringOpt("MAIL_HOST", "localhost")
	c.Mail.Port = e.Int("MAIL_PORT", 25)
	c.Mail.Username = e.StringNullable("MAIL_USERNAME")
	c.Mail.Password = e.StringNullable("MAIL_PASSWORD")
	c.Mail.Encryption = e.StringOpt("MAIL_ENCRYPTION", "")
	c.Mail.FromAddress = e.StringOpt("MAIL_FROM_ADDRESS", id.Email)
	c.Mail.FromName = e.StringOpt("MAIL_FROM_NAME", id.Sitename)
	c.Mail.AlertsRecipientAddress = e.StringNullable("IDENTITY_ALERTS_EMAIL")
	c.Mail.AlertsRecipientName = e.StringOpt("IDENTITY_ALERTS_NAME", "IXP Manager Alerts")

	// ---- mailing lists ----
	// Mailing lists: upstream reads config/mailinglists.php; here the lists are
	// provided as JSON in MAILINGLISTS_LISTS, e.g.
	//   [{"name":"members","desc":"Members list","email":"members@example.com","archive":"https://..."}]
	c.MailLists.Enabled = e.Bool("MAILINGLISTS_ENABLED", false)
	c.MailLists.Lists = map[string]MailingList{}
	if raw := e.StringOpt("MAILINGLISTS_LISTS", ""); strings.TrimSpace(raw) != "" {
		var lists []MailingList
		if err := json.Unmarshal([]byte(raw), &lists); err == nil {
			for _, l := range lists {
				if l.Name != "" {
					c.MailLists.Lists[l.Name] = l
				}
			}
		}
	} else if lists := loadMailingListsFile(e.Path(), baseDir); len(lists) > 0 {
		c.MailLists.Lists = lists
		c.MailLists.Enabled = e.Bool("MAILINGLISTS_ENABLED", true)
	}
	c.MailLists.Mailman.ListMembers = "/usr/local/mailman/bin/list_members"
	c.MailLists.Mailman.AddMembers = "/usr/local/mailman/bin/add_members -r - -w n -a n"
	c.MailLists.Mailman.RemoveMembers = "/usr/local/mailman/bin/remove_members -f - -n -N"
	c.MailLists.Mailman.ChangePw = "/usr/local/mailman/bin/withlist -q -l -r changepw"
	c.MailLists.Mailman.ListMembers = e.StringOpt("MAILINGLISTS_MAILMAN_LIST_MEMBERS", c.MailLists.Mailman.ListMembers)
	c.MailLists.Mailman.AddMembers = e.StringOpt("MAILINGLISTS_MAILMAN_ADD_MEMBERS", c.MailLists.Mailman.AddMembers)
	c.MailLists.Mailman.RemoveMembers = e.StringOpt("MAILINGLISTS_MAILMAN_REMOVE_MEMBERS", c.MailLists.Mailman.RemoveMembers)

	// ---- session / cache / queue ----
	c.Session.Driver = e.StringOpt("SESSION_DRIVER", "file")
	c.Session.Lifetime = e.Int("SESSION_LIFETIME", 60)
	c.Session.ExpireOnClose = e.Bool("SESSION_EXPIRE_ON_CLOSE", false)
	c.Session.Secure = e.Bool("SESSION_SECURE_COOKIE", false)
	c.Session.HttpOnly = e.Bool("SESSION_HTTP_ONLY", true)
	c.Session.SameSite = e.StringOpt("SESSION_SAME_SITE", "lax")
	c.Session.Path = e.StringOpt("SESSION_PATH", "/")
	c.Session.Domain = e.StringNullable("SESSION_DOMAIN")
	c.Cache.Driver = e.StringOpt("CACHE_DRIVER", "file")
	c.Cache.Path = e.StringOpt("CACHE_PATH", filepath.Join(baseDir, "storage", "framework", "cache"))
	c.Queue.Driver = e.StringOpt("QUEUE_CONNECTION", "database")

	// ---- auth ----
	c.Auth.PasswordAttempts = e.Int("AUTH_LOCKOUT_PASSWORD_ATTEMPTS", 5)
	c.Auth.MaxLoginThrottleMin = e.Int("AUTH_LOCKOUT_MAX_LOGIN_THROTTLE", 15)
	c.Auth.PasswordAttemptsExpiryMin = e.Int("AUTH_LOCKOUT_PASSWORD_ATTEMPTS_EXPIRY", 1440)
	c.Auth.RememberTokenExpireMin = e.Int("AUTH_TOKEN_EXPIRE", 43200)
	c.Auth.PasswordResetExpireMin = 10080
	c.Auth.PeeringDBEnabled = e.Bool("AUTH_PEERINGDB_ENABLED", false)
	c.Auth.PeeringDBPrivs = e.Int("AUTH_PEERINGDB_PRIVS", AuthCustUser)
	c.Auth.SessionCookie = e.StringOpt("SESSION_COOKIE", slug(e.StringOpt("APP_NAME", "laravel"))+"_session")

	// ---- logging ----
	c.Logging.Level = e.StringOpt("LOG_LEVEL", "debug")
	c.Logging.Daily = e.StringOpt("LOG_CHANNEL", "stack") == "daily"
	c.Logging.Path = e.StringOpt("LOG_PATH", filepath.Join(baseDir, "storage", "logs"))
	c.Logging.Days = e.Int("LOG_DAILY_DAYS", 14)
}

// accessLevel parses a numeric privilege level env value.
func accessLevel(e *Env, key string, def int) int {
	v, ok := e.Get(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

// accessString parses grapher access settings that may be numeric (a
// privilege level) or the literal 'own_graphs_only' / 'own_graphs_only'.
func accessString(e *Env, key, def string) string {
	return e.StringOpt(key, def)
}

// slug mirrors Laravel's Str::slug for simple ASCII names: lowercased,
// spaces to the separator, anything not alphanumeric kept as the separator.
func slug(s string) string {
	var sb strings.Builder
	prevSep := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevSep = false
			continue
		}
		if !prevSep && sb.Len() > 0 {
			sb.WriteByte('_')
			prevSep = true
		}
	}
	return strings.Trim(sb.String(), "_")
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func defaultIXFSources() []IXFSource {
	return []IXFSource{
		{Name: "INEX LAN1", URL: "https://www.inex.ie/ixp/api/v4/member-export/ixf/1.0", IXID: 1},
		{Name: "INEX LAN2", URL: "https://www.inex.ie/ixp/api/v4/member-export/ixf/1.0", IXID: 2},
		{Name: "INEX LAN3", URL: "https://www.inex.ie/ixp/api/v4/member-export/ixf/1.0", IXID: 3},
		{Name: "LONAP", URL: "https://portal.lonap.net/api/v4/member-export/ixf/1.0", IXID: 1},
		{Name: "LINX LON1", URL: "https://portal.linx.net/members.json", IXID: 0},
		{Name: "LINX LON2", URL: "https://portal.linx.net/members.json", IXID: 1},
		{Name: "LINX Manchester", URL: "https://portal.linx.net/members.json", IXID: 2},
		{Name: "LINX Scotland", URL: "https://portal.linx.net/members.json", IXID: 3},
		{Name: "LINX NoVA", URL: "https://portal.linx.net/members.json", IXID: 4},
		{Name: "LINX Wales", URL: "https://portal.linx.net/members.json", IXID: 5},
		{Name: "LINX JED-IX", URL: "https://portal.linx.net/members.json", IXID: 6},
		{Name: "LINX ManxIX", URL: "https://portal.linx.net/members.json", IXID: 7},
	}
}

// DocumentationURL mirrors the documentation_url() helper.
func (c *Config) DocumentationURL(path string) string {
	return strings.TrimRight(c.IXPFe.Documentation.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
}

// IXPManagerWebsiteURL mirrors ixp_manager_website_url().
func (c *Config) IXPManagerWebsiteURL(path string) string {
	return strings.TrimRight(c.IXPAPI.IXPManagerDotOrg.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
}

// Now returns the current time in the configured timezone.
func (c *Config) Now() time.Time {
	loc, err := time.LoadLocation(c.App.Timezone)
	if err != nil {
		return time.Now().UTC()
	}
	return time.Now().In(loc)
}

// Location returns the configured timezone location, falling back to UTC.
func (c *Config) Location() *time.Location {
	if loc, err := time.LoadLocation(c.App.Timezone); err == nil {
		return loc
	}
	return time.UTC
}

// DBConfig holds the database connection settings.
type DBConfig struct {
	Host       string
	Port       int
	Database   string
	Username   string
	Password   string
	UnixSocket string
}

// DB resolves DB_* settings.
func (c *Config) DB(env *Env) DBConfig {
	d := DBConfig{
		Host:       env.StringOpt("DB_HOST", "127.0.0.1"),
		Port:       env.Int("DB_PORT", 3306),
		Database:   env.StringOpt("DB_DATABASE", "ixp"),
		Username:   env.StringOpt("DB_USERNAME", "ixp"),
		Password:   env.StringOpt("DB_PASSWORD", ""),
		UnixSocket: env.StringNullable("DB_SOCKET"),
	}
	return d
}

// DSN renders a go-sql-driver DSN.
func (d DBConfig) DSN() string {
	if d.UnixSocket != "" {
		return fmt.Sprintf("%s:%s@unix(%s)/%s?parseTime=true&charset=utf8mb4&loc=UTC",
			d.Username, d.Password, d.UnixSocket, d.Database)
	}
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&charset=utf8mb4&loc=UTC",
		d.Username, d.Password, d.Host, d.Port, d.Database)
}

var _ = fmt.Sprintf

// loadMailingListsFile reads a JSON mailing list definition from
// <base>/config/mailinglists.json when present.
func loadMailingListsFile(envPath, baseDir string) map[string]MailingList {
	for _, dir := range []string{baseDir, filepath.Dir(envPath)} {
		if dir == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "config", "mailinglists.json"))
		if err != nil {
			continue
		}
		var lists []MailingList
		if err := json.Unmarshal(raw, &lists); err != nil {
			continue
		}
		out := map[string]MailingList{}
		for _, l := range lists {
			if l.Name != "" {
				out[l.Name] = l
			}
		}
		return out
	}
	return nil
}
