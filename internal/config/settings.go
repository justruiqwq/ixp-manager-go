package config

import "strings"

// SettingValue returns the effective configuration value for a Laravel
// config() key used by the Settings screen (config/ixp_fe_settings.php).
func (c *Config) SettingValue(key string) (any, bool) {
	id := &c.Identity
	switch key {
	case "ixp.as112.ui_active":
		return c.IXP.AS112UIActive, true
	case "ixp_fe.login_history.enabled":
		return c.IXPFe.LoginHistory.Enabled, true
	case "ixp_fe.vlaninterfaces.max_prefix_enabled":
		return c.IXPFe.VLANInterfaces.MaxPrefixEnabled, true
	case "identity.orgname":
		return id.OrgName, true
	case "identity.name":
		return id.Name, true
	case "identity.sitename":
		return id.Sitename, true
	case "identity.titlename":
		return id.TitleName, true
	case "identity.legalname":
		return id.LegalName, true
	case "identity.location.city":
		return id.LocationCity, true
	case "identity.location.country":
		return id.LocationCountry, true
	case "identity.email":
		return id.Email, true
	case "identity.corporate_url":
		return id.CorporateURL, true
	case "identity.url":
		return c.App.URL, true
	case "mail.alerts_recipient.name":
		return c.Mail.AlertsRecipientName, true
	case "mail.alerts_recipient.address":
		return c.Mail.AlertsRecipientAddress, true
	case "identity.watermark":
		return id.Watermark, true
	case "identity.support_email":
		return id.SupportEmail, true
	case "identity.support_phone":
		return id.SupportPhone, true
	case "identity.support_hours":
		return id.SupportHours, true
	case "identity.billing_email":
		return id.BillingEmail, true
	case "identity.billing_phone":
		return id.BillingPhone, true
	case "identity.billing_hours":
		return id.BillingHours, true
	case "identity.biglogo":
		return id.BigLogo, true
	case "google2fa.enabled":
		return c.Google2FA.Enabled, true
	case "google2fa.ixpm_2fa_enforce_for_users":
		return c.Google2FA.EnforceForUsers, true
	case "session.secure":
		return c.Session.Secure, true
	case "auth.peeringdb.enabled":
		return c.Auth.PeeringDBEnabled, true
	case "services.peeringdb.client_id":
		return c.Services.PeeringDB.ClientID, true
	case "services.peeringdb.client_secret":
		return c.Services.PeeringDB.ClientSecret, true
	case "password_policy.minimum_length":
		return c.Password.MinimumLength, true
	case "password_policy.not_compromised":
		return c.Password.NotCompromised, true
	case "password_policy.require_mixed_case":
		return c.Password.RequireMixedCase, true
	case "password_policy.require_numbers":
		return c.Password.RequireNumbers, true
	case "password_policy.require_symbols":
		return c.Password.RequireSymbols, true
	case "ixp_api.rir.ripe_api_key":
		return c.IXPAPI.RIR.RipeAPIKey, true
	case "ixp_api.unsecured_api_access":
		return c.IXPAPI.UnsecuredAPIAccess, true
	case "ixp_api.allow_apikeys_get_parameter":
		return c.IXPAPI.AllowAPIKeysGetParameter, true
	case "ixp_api.peeringDB.api-key":
		return c.IXPAPI.PeeringDB.APIKey, true
	case "ixp_api.json_export_schema.public":
		return c.IXPAPI.JSONExportSchema.Public, true
	case "ixp_api.json_export_schema.access_key":
		return c.IXPAPI.JSONExportSchema.AccessKey, true
	case "ixp_api.json_export_schema.excludes.rfc5398":
		return c.IXPAPI.JSONExportSchema.Excludes.RFC5398, true
	case "ixp_api.json_export_schema.excludes.rfc6996":
		return c.IXPAPI.JSONExportSchema.Excludes.RFC6996, true
	case "ixp_api.json_export_schema.excludes.tags":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeTagList, true
	case "ixp_api.json_export_schema.excludes.asnum":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeASNumList, true
	case "ixp_api.json_export_schema.excludes.switch":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeSwitchList, true
	case "ixp_api.json_export_schema.excludes.ixp":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeIXPList, true
	case "ixp_api.json_export_schema.excludes.member":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeMemberList, true
	case "ixp_api.json_export_schema.excludes.intinfo":
		return c.IXPAPI.JSONExportSchema.Excludes.ExcludeIntInfoList, true
	case "ixp_fe.admin_dashboard.default_graph_period":
		return c.IXPFe.AdminDashboard.DefaultGraphPeriod, true
	case "ixp_fe.interfaces.channelgroup_start":
		return c.IXPFe.Interfaces.ChannelGroupStart, true
	case "ixp_fe.interfaces.channelgroup_end":
		return c.IXPFe.Interfaces.ChannelGroupEnd, true
	case "ixp_fe.customer.billing_updates_notify":
		return c.IXPFe.Customer.BillingUpdatesNotify, true
	case "ixp.irrdb.min_v4_subnet_size":
		return c.IXP.IRRDB.MinV4SubnetSize, true
	case "ixp.irrdb.min_v6_subnet_size":
		return c.IXP.IRRDB.MinV6SubnetSize, true
	case "ixp_fe.rs-filters.ttl":
		return c.IXPFe.RSFilters.TTL, true
	case "ixp.rpki.rtr1.host":
		return c.IXP.RPKI.RTR1.Host, true
	case "ixp.rpki.rtr1.port":
		return c.IXP.RPKI.RTR1.Port, true
	case "ixp.rpki.rtr2.host":
		return c.IXP.RPKI.RTR2.Host, true
	case "ixp.rpki.rtr2.port":
		return c.IXP.RPKI.RTR2.Port, true
	case "ixp.irrdb.utility":
		return c.IXP.IRRDB.Utility, true
	case "ixp.irrdb.bgpq3.path":
		return c.IXP.IRRDB.BGPQ3Path, true
	case "ixp.irrdb.bgpq4.path":
		return c.IXP.IRRDB.BGPQ4Path, true
	}
	if strings.HasPrefix(key, "ixp_fe.frontend.disabled.") {
		return c.IXPFe.Frontend.Disabled[strings.TrimPrefix(key, "ixp_fe.frontend.disabled.")], true
	}
	return nil, false
}
