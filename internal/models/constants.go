// Package models defines the persistence layer for IXP Manager.
//
// Structs map one-to-one onto the MySQL tables of the upstream schema (as
// of v7.4.1). Column names are reproduced verbatim — including the legacy
// camelCase names inherited from the Doctrine era — so that sqlx can scan
// rows directly and the Go application can run against an existing IXP
// Manager database unchanged.
//
// Nullable columns use the db.Null* types which serialise to JSON as the
// bare value or null (matching Eloquent's behaviour).
package models

import "strings"

// User privilege levels (User::AUTH_*).
const (
	AuthPublic    = 0
	AuthCustUser  = 1
	AuthCustAdmin = 2
	AuthSuperuser = 3
)

// PrivilegesText maps a privilege level to its display name.
var PrivilegesText = map[int]string{
	AuthCustUser:  "Customer User",
	AuthCustAdmin: "Customer Administrator",
	AuthSuperuser: "Superuser",
}

// PrivilegesTextAll includes the public level.
var PrivilegesTextAll = map[int]string{
	AuthPublic:    "Public / Non-User",
	AuthCustUser:  "Customer User",
	AuthCustAdmin: "Customer Administrator",
	AuthSuperuser: "Superuser",
}

// PrivilegesTextVShort is the very short form used in tables.
var PrivilegesTextVShort = map[int]string{
	AuthCustUser:  "CU",
	AuthCustAdmin: "CA",
	AuthSuperuser: "SU",
}

// Customer types (Customer::TYPE_*).
const (
	CustTypeFull      = 1
	CustTypeAssociate = 2
	CustTypeInternal  = 3
	CustTypeProBono   = 4
)

// CustTypesText maps customer type to label.
var CustTypesText = map[int]string{
	CustTypeFull:      "Full",
	CustTypeAssociate: "Associate",
	CustTypeInternal:  "Internal",
	CustTypeProBono:   "Pro-bono",
}

// Customer statuses (Customer::STATUS_*).
const (
	CustStatusNormal       = 1
	CustStatusNotConnected = 2
	CustStatusSuspended    = 3
)

// CustStatusText maps customer status to label.
var CustStatusText = map[int]string{
	CustStatusNormal:       "Normal",
	CustStatusNotConnected: "Not Connected",
	CustStatusSuspended:    "Suspended",
}

// Customer peering policies.
const (
	PeeringPolicyOpen      = "open"
	PeeringPolicySelective = "selective"
	PeeringPolicyMandatory = "mandatory"
	PeeringPolicyClosed    = "closed"
)

// PeeringPolicies is the ordered list of peering policies.
var PeeringPolicies = []string{PeeringPolicyOpen, PeeringPolicySelective, PeeringPolicyMandatory, PeeringPolicyClosed}

// NOC hours.
const (
	NocHours24x7 = "24x7"
	NocHours8x5  = "8x5"
	NocHours8x7  = "8x7"
	NocHours12x5 = "12x5"
	NocHours12x7 = "12x7"
)

// NocHoursList is the ordered list of NOC hours options.
var NocHoursList = []string{NocHours24x7, NocHours8x5, NocHours8x7, NocHours12x5, NocHours12x7}

// MD5 support levels.
const (
	MD5SupportUnknown   = "UNKNOWN"
	MD5SupportYes       = "YES"
	MD5SupportMandatory = "MANDATORY"
	MD5SupportPreferred = "PREFERRED"
	MD5SupportNo        = "NO"
)

// MD5SupportList is the ordered list of MD5 support options.
var MD5SupportList = []string{MD5SupportUnknown, MD5SupportYes, MD5SupportMandatory, MD5SupportPreferred, MD5SupportNo}

// MD5SupportText maps MD5 support value to label.
var MD5SupportText = map[string]string{
	MD5SupportUnknown:   "Unknown",
	MD5SupportYes:       "Yes",
	MD5SupportMandatory: "Yes - Mandatory",
	MD5SupportPreferred: "Yes - Preferred",
	MD5SupportNo:        "No",
}

// SQL fragments shared by the customer scopes (Customer::SQL_CUST_*).
const (
	SQLCustCurrent     = "cust.datejoin <= CURRENT_DATE() AND ( cust.dateleave IS NULL OR cust.dateleave >= CURRENT_DATE() )"
	SQLCustActive      = "cust.status IN ( 1, 2 )"
	SQLCustTrafficking = "cust.type != 2"
	SQLCustExternal    = "cust.type != 3"
	SQLCustConnected   = "cust.status = 1"
)

// CustScope returns the SQL scope fragment with the table alias replaced
// (the constants above assume the table is aliased `cust`). Pass "c" when
// the query uses `FROM cust c`.
func CustScope(fragment, alias string) string {
	return strings.ReplaceAll(fragment, "cust.", alias+".")
}

// PhysicalInterface statuses.
const (
	PIStatusConnected    = 1
	PIStatusDisabled     = 2
	PIStatusNotConnected = 3
	PIStatusXConnect     = 4
	PIStatusQuarantine   = 5
)

// PIStatesText maps PI status to label.
var PIStatesText = map[int]string{
	PIStatusConnected:    "Connected",
	PIStatusDisabled:     "Disabled",
	PIStatusNotConnected: "Not Connected",
	PIStatusXConnect:     "Awaiting X-Connect",
	PIStatusQuarantine:   "Quarantine",
}

// APIStatesText maps PI status to the lowercase API label.
var APIStatesText = map[int]string{
	PIStatusConnected:    "connected",
	PIStatusDisabled:     "disabled",
	PIStatusNotConnected: "notconnected",
	PIStatusXConnect:     "awaitingxconnect",
	PIStatusQuarantine:   "quarantine",
}

// PISpeeds maps port speed (Mbps) to label.
var PISpeeds = map[int]string{
	10:     "10 Mbps",
	100:    "100 Mbps",
	1000:   "1 Gbps",
	10000:  "10 Gbps",
	25000:  "25 Gbps",
	40000:  "40 Gbps",
	100000: "100 Gbps",
	400000: "400 Gbps",
}

// PISpeedKeys is the sorted list of supported speeds.
var PISpeedKeys = []int{10, 100, 1000, 10000, 25000, 40000, 100000, 400000}

// PIDuplex options.
var PIDuplex = map[string]string{"full": "full", "half": "half"}

// SwitchPort types (SwitchPort::TYPE_*).
const (
	SwitchPortTypeUnset      = 0
	SwitchPortTypePeering    = 1
	SwitchPortTypeMonitor    = 2
	SwitchPortTypeCore       = 3
	SwitchPortTypeOther      = 4
	SwitchPortTypeManagement = 5
	SwitchPortTypeFanout     = 6
	SwitchPortTypeReseller   = 7
)

// SwitchPortTypes maps switch port type to label.
var SwitchPortTypes = map[int]string{
	SwitchPortTypeUnset:      "Unset / Unknown",
	SwitchPortTypePeering:    "Peering",
	SwitchPortTypeMonitor:    "Monitor",
	SwitchPortTypeCore:       "Core",
	SwitchPortTypeOther:      "Other",
	SwitchPortTypeManagement: "Management",
	SwitchPortTypeFanout:     "Fanout",
	SwitchPortTypeReseller:   "Reseller",
}

// CoreBundle types.
const (
	CoreBundleTypeECMP  = 1
	CoreBundleTypeL2LAG = 2
	CoreBundleTypeL3LAG = 3
)

// CoreBundleTypes maps type to label.
var CoreBundleTypes = map[int]string{
	CoreBundleTypeECMP:  "ECMP",
	CoreBundleTypeL2LAG: "L2-LAG (e.g. LACP)",
	CoreBundleTypeL3LAG: "L3-LAG",
}

// Router constants (Router::*).
const (
	RouterProtocolIPv4 = "4"
	RouterProtocolIPv6 = "6"

	RouterTypeRouteServer    = 1
	RouterTypeRouteCollector = 2
	RouterTypeAS112          = 3
	RouterTypeOther          = 99

	RouterSoftwareBird      = 1
	RouterSoftwareQuagga    = 2
	RouterSoftwareFRRouting = 3
	RouterSoftwareOpenBGPD  = 4
	RouterSoftwareCisco     = 5
	RouterSoftwareBird2     = 6
	RouterSoftwareBird3     = 7
	RouterSoftwareOther     = 99

	RouterAPITypeNone     = 0
	RouterAPITypeBirdseye = 1
	RouterAPITypeOther    = 99
)

// RouterProtocols lists the protocol values.
var RouterProtocols = map[string]string{RouterProtocolIPv4: "IPv4", RouterProtocolIPv6: "IPv6"}

// RouterTypes maps router type to label.
var RouterTypes = map[int]string{
	RouterTypeRouteServer:    "Route Server",
	RouterTypeRouteCollector: "Route Collector",
	RouterTypeAS112:          "AS112",
	RouterTypeOther:          "Other",
}

// RouterTypesShort maps router type to short label.
var RouterTypesShort = map[int]string{
	RouterTypeRouteServer:    "RS",
	RouterTypeRouteCollector: "RC",
	RouterTypeAS112:          "AS112",
	RouterTypeOther:          "Other",
}

// RouterSoftwares maps router software to label.
var RouterSoftwares = map[int]string{
	RouterSoftwareBird:      "Bird",
	RouterSoftwareQuagga:    "Quagga",
	RouterSoftwareFRRouting: "FRRouting",
	RouterSoftwareOpenBGPD:  "OpenBGPd",
	RouterSoftwareCisco:     "Cisco",
	RouterSoftwareBird2:     "Bird v2",
	RouterSoftwareBird3:     "Bird v3",
	RouterSoftwareOther:     "Other",
}

// RouterAPITypes maps api_type to label.
var RouterAPITypes = map[int]string{
	RouterAPITypeNone:     "None",
	RouterAPITypeBirdseye: "Bird's Eye",
	RouterAPITypeOther:    "Other",
}

// CompanyBillingDetail enums.
const (
	InvoiceMethodEmail = "EMAIL"
	InvoiceMethodPost  = "POST"

	BillingFrequencyMonthly    = "MONTHLY"
	BillingFrequency2Monthly   = "2MONTHLY"
	BillingFrequencyQuarterly  = "QUARTERLY"
	BillingFrequencyHalfYearly = "HALFYEARLY"
	BillingFrequencyAnnually   = "ANNUALLY"
	BillingFrequencyNoBilling  = "NOBILLING"
)

// InvoiceMethods lists the invoice methods.
var InvoiceMethods = map[string]string{InvoiceMethodEmail: "Email", InvoiceMethodPost: "Post"}

// BillingFrequencies lists the billing frequencies.
var BillingFrequencies = map[string]string{
	BillingFrequencyMonthly:    "Monthly",
	BillingFrequency2Monthly:   "Every 2 Months",
	BillingFrequencyQuarterly:  "Quarterly",
	BillingFrequencyHalfYearly: "Half-Yearly",
	BillingFrequencyAnnually:   "Annually",
	BillingFrequencyNoBilling:  "No Billing",
}

// PatchPanel enums.
const (
	CableTypeUTP   = 1
	CableTypeSMF   = 2
	CableTypeMMF   = 3
	CableTypeOther = 999

	ColoPPTypeSimplex = 0
	ColoPPTypeDuplex  = 1

	ConnectorTypeRJ45  = 1
	ConnectorTypeSC    = 2
	ConnectorTypeLC    = 3
	ConnectorTypeMU    = 4
	ConnectorTypeOther = 999

	MountedAtFront = 1
	MountedAtRear  = 2
)

// CableTypes maps cable type to label.
var CableTypes = map[int]string{
	CableTypeUTP: "UTP", CableTypeSMF: "SMF", CableTypeMMF: "MMF", CableTypeOther: "Other",
}

// FibreCableTypes lists the fibre cable types.
var FibreCableTypes = []int{CableTypeSMF, CableTypeMMF}

// ConnectorTypes maps connector type to label.
var ConnectorTypes = map[int]string{
	ConnectorTypeRJ45: "RJ45", ConnectorTypeSC: "SC", ConnectorTypeLC: "LC", ConnectorTypeMU: "MU", ConnectorTypeOther: "Other",
}

// MountedAtOptions maps mounted_at to label.
var MountedAtOptions = map[int]string{MountedAtFront: "Front", MountedAtRear: "Rear"}

// PatchPanelPort states.
const (
	PPPAvailable        = 1
	PPPAwaitingXConnect = 2
	PPPConnected        = 3
	PPPAwaitingCease    = 4
	PPPCeased           = 5
	PPPBroken           = 6
	PPPReserved         = 7
	PPPPrewired         = 8
	PPPOther            = 999
)

// PPPStates maps port state to label.
var PPPStates = map[int]string{
	PPPAvailable:        "Available",
	PPPAwaitingXConnect: "Awaiting X-Connect",
	PPPConnected:        "Connected",
	PPPAwaitingCease:    "Awaiting Cease",
	PPPCeased:           "Ceased",
	PPPBroken:           "Broken",
	PPPReserved:         "Reserved",
	PPPPrewired:         "Prewired",
	PPPOther:            "Other",
}

// PPPInitialPortStates lists states a newly created port may take.
var PPPInitialPortStates = []int{PPPAvailable, PPPReserved, PPPOther, PPPAwaitingXConnect}

// PPPAvailableForAllocationStates lists states from which a port can be allocated.
var PPPAvailableForAllocationStates = []int{PPPAvailable, PPPPrewired}

// PPPAllocatedStates lists states meaning the port is allocated.
var PPPAllocatedStates = []int{PPPAwaitingXConnect, PPPConnected, PPPAwaitingCease}

// PPPAvailableStates lists states meaning the port is available (incl. ceased).
var PPPAvailableStates = []int{PPPAvailable, PPPPrewired, PPPAwaitingCease, PPPCeased}

// PPPColoAssignedStates lists states for which the colo considers the port assigned.
var PPPColoAssignedStates = []int{PPPConnected, PPPAwaitingCease}

// Port ownership.
const (
	OwnedByCust       = 1
	OwnedByIXP        = 2
	OwnedByServPro    = 3
	OwnedByDataCenter = 4
	OwnedByOther      = 5
)

// OwnedByText maps owner type to label.
var OwnedByText = map[int]string{
	OwnedByCust: "Customer", OwnedByIXP: "IXP", OwnedByServPro: "Service Provider", OwnedByDataCenter: "Data Center", OwnedByOther: "Other",
}

// Chargeable options.
const (
	ChargeableYes   = 1
	ChargeableNo    = 2
	ChargeableHalf  = 3
	ChargeableOther = 4
)

// Chargeables maps chargeable to label.
var Chargeables = map[int]string{
	ChargeableYes: "Yes", ChargeableNo: "No", ChargeableHalf: "Half", ChargeableOther: "Other",
}

// Patch panel port email types.
const (
	PPPEmailConnect = 1
	PPPEmailCease   = 2
	PPPEmailInfo    = 3
	PPPEmailLoa     = 4
)

// Route server filter actions.
const (
	RSFilterAsIs          = "AS_IS"
	RSFilterNoAdvertise   = "NO_ADVERTISE"
	RSFilterPrependOnce   = "PREPEND_ONCE"
	RSFilterPrependTwice  = "PREPEND_TWICE"
	RSFilterPrependThrice = "PREPEND_THRICE"
)

// AdvertiseActions lists the advertise actions.
var AdvertiseActions = []string{RSFilterAsIs, RSFilterNoAdvertise, RSFilterPrependOnce, RSFilterPrependTwice, RSFilterPrependThrice}

// ReceiveActions lists the receive actions.
var ReceiveActions = []string{RSFilterAsIs, RSFilterNoAdvertise}

// Cabinet U-count direction.
const (
	UCountsFromTop    = 1
	UCountsFromBottom = 2
)

// ContactGroup type ROLE.
const ContactGroupTypeRole = "ROLE"

// Log actions.
const (
	LogActionCreated = "CREATED"
	LogActionUpdated = "UPDATED"
	LogActionDeleted = "DELETED"
)

// TaskLastRun keys.
const (
	TaskSchedulerCronJob          = "scheduler_cron_job"
	TaskNagiosCustomers           = "nagios_customers"
	TaskNagiosSwitches            = "nagios_switches"
	TaskNagiosBirdseyeDaemons     = "nagios_birdseye_daemons"
	TaskNagiosBirdseyeBGPSessions = "nagios_birdseye_bgp_sessions"
)

// API key prefix.
const APIKeyPrefix = "ixpm_"

// Protocol constants used across the API (4/6) and grapher (ipv4/ipv6/all).
const (
	ProtoIPv4 = 4
	ProtoIPv6 = 6
)

// ProtocolToString converts 4/6 to ipv4/ipv6.
func ProtocolToString(p int) string {
	if p == ProtoIPv6 {
		return "ipv6"
	}
	return "ipv4"
}

// ProtocolFromString converts "ipv4"/"ipv6"/4/6 to 4/6 (0 if unknown).
func ProtocolFromString(s string) int {
	switch s {
	case "ipv6", "6":
		return ProtoIPv6
	case "ipv4", "4":
		return ProtoIPv4
	}
	return 0
}
