// Package server assembles the HTTP router, mirroring how Laravel's
// RouteServiceProvider mounts the routes/*.php files with their middleware
// groups.
package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"ixpm/internal/api"
	"ixpm/internal/app"
	"ixpm/internal/models"
	"ixpm/internal/services/grapher"
	"ixpm/internal/services/routercfg"
	"ixpm/internal/support"
	webapp "ixpm/web"
)

// Options tunes the server assembly.
type Options struct {
	// BaseDir is the application root (for skins/static files).
	BaseDir string
	// NoWeb disables the web UI (API only mode).
	NoWeb bool
}

// Build returns the root handler.
func Build(a *app.App, opt Options) http.Handler {
	// Services.
	installServices(a, opt)

	r := chi.NewRouter()
	r.Use(chimw.RealIP)
	r.Use(chimw.RequestID)
	r.Use(a.RequestLogger)
	r.Use(chimw.Recoverer)

	h := api.New(a)
	// Grapher-aware wrapper puts the service in the request context.
	withGrapher := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if g, ok := a.Grapher.(*grapher.Service); ok && g != nil {
				next.ServeHTTP(w, r.WithContext(grapher.WithService(r.Context(), g)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	_ = withGrapher

	// ---- routes/apiv1-aliases.php (no middleware) ----
	r.Get("/apiv1/member-list/list", h.MemberExport)
	r.Get("/apiv1/member-list/list/version/{version}", h.MemberExport)
	r.Get("/static/support", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/public-content/support", http.StatusFound)
	})

	// ---- routes/apiv4.php: /api/v4  [web + public/api/v4] ----
	r.Route("/api/v4", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(a.Session, a.CSRF, a.ControllerEnabled, a.APIMaybeAuth)
			any(r, "/ping", h.Ping)
			any(r, "/test", h.Test)
			r.Get("/member-export/ixf", h.MemberExport)
			r.Get("/member-export/ixf/{version}", h.MemberExport)
			r.Get("/ixpmanager-users/ixf-ids", h.IXFIDs)
			r.With(withGrapher).Get("/statistics/overall-by-month", h.OverallByMonth)
		})
		// ---- routes/apiv4-auth.php: /api/v4  [web + api/v4 + auth] ----
		r.Group(func(r chi.Router) {
			// Upstream mounts [web, api/v4, auth]: the session `auth` middleware
			// redirects API-key-only callers to /login (parity).
			r.Use(a.Session, a.CSRF, a.ControllerEnabled, a.APIAuth, a.WebAuth)
			// Laravel's optional {showFeMessage?} segment: register both depths.
			r.With(app.ControllerKey("l2-address")).Post("/ixps/store", h.Layer2AddressStore)
			r.With(app.ControllerKey("l2-address")).Post("/ixps/store/{showFeMessage}", h.Layer2AddressStore)
			r.With(app.ControllerKey("l2-address")).Delete("/ixps/{l2a}", h.Layer2AddressDelete)
			r.With(app.ControllerKey("l2-address")).Delete("/ixps/{l2a}/{showFeMessage}", h.Layer2AddressDelete)
			r.Get("/customer-note/ping/{c}", h.CustomerNotesPing)
			r.Get("/customer-note/ping", h.CustomerNotesPing)
			r.Get("/customer-note/get/{cn}", h.CustomerNotesGet)
			r.Post("/utils/markdown", h.UtilsMarkdown)
			r.Post("/customer/by-vlan-and-protocol", h.CustomerByVlanAndProtocol)
			r.Post("/irrdb-prefix/by-customer-and-protocol", h.IrrdbPrefixByCustomer)
			r.Get("/aut-num/{asn}", h.WhoisASN)
			r.Get("/prefix-whois/{prefix}/{mask}", h.WhoisPrefix)
			r.Get("/prefix-whois/{prefix}", h.WhoisPrefix)
			any(r, "/test-auth", h.Test)
		})
	})

	// ---- superuser API: /admin/api/v4 [web + api/v4 + assert.privilege:3] ----
	//      and external: /admin/api/v4 [api/v4 + assert.privilege:3] (no CSRF) ----
	super := func(r chi.Router) {
		r.Get("/customer/query-peeringdb/asn/{asn}", h.CustomerQueryPeeringDB)
		r.Post("/customer/{cust}/switches", h.CustomerSwitches)
		r.Get("/patch-panel-port/{ppp}", h.PatchPanelPortDetail)
		r.Get("/patch-panel-port/deep/{ppp}", h.PatchPanelPortDetailDeep)
		r.Post("/patch-panel/{pp}/free-port", h.PatchPanelFreePort)
		r.Post("/patch-panel/{pp}/free-duplex-port", h.PatchPanelFreeDuplexPort)
		r.Get("/switch-port/{sp}/customer", h.SwitchPortCustomer)
		r.Get("/switch-port/{sp}/physical-interface", h.SwitchPortPhysicalInterface)
		r.Get("/switch/{s}/ports", h.SwitchPorts)
		r.Get("/switch/{s}/status", h.SwitchStatus)
		r.Get("/switch/{s}/core-bundles-status", h.SwitchCoreBundlesStatus)
		r.Post("/switch/{s}/switch-port-for-ppp", h.SwitchPortForPPP)
		r.Post("/switch/{s}/switch-port-prewired", h.SwitchPortPrewired)
		r.Get("/vlan/{v}/ip-addresses", h.VlanIPAddresses)
		r.Post("/vlan/ip-address/used-across-vlans", h.VlanUsedAcrossVlans)
		r.Get("/customer-note/notify-toggle/customer/{cust}", h.CustomerNotesNotifyToggleCustomer)
		r.Get("/customer-note/notify-toggle/note/{cn}", h.CustomerNotesNotifyToggleNote)
		r.Post("/customer-note/create/customer/{cust}", h.CustomerNotesCreate)
		r.Put("/customer-note/update/{cn}", h.CustomerNotesUpdate)
		r.Delete("/customer-note/delete/{cn}", h.CustomerNotesDelete)
		r.Post("/store", h.IrrdbConfigStore)
		// Provisioner (YamlController).
		r.Get("/provisioner/layer2interfaces/switch/{switch}.{outformat}", h.ProvLayer2ForSwitch)
		r.Get("/provisioner/layer2interfaces/switch-name/{switchname}.{outformat}", h.ProvLayer2ForSwitchByName)
		r.Get("/provisioner/vlans/switch-id/{switch}.{outformat}", h.ProvVlansForSwitch)
		r.Get("/provisioner/vlans/switch-name/{switchname}.{outformat}", h.ProvVlansForSwitchByName)
		r.Get("/provisioner/layer3interfaces/switch-id/{switch}.{outformat}", h.ProvLayer3ForSwitch)
		r.Get("/provisioner/layer3interfaces/switch-name/{switchname}.{outformat}", h.ProvLayer3ForSwitchByName)
		r.Get("/provisioner/switch/list.{outformat}", h.ProvSwitchList)
		r.Get("/provisioner/switch/switch-id/{switch}.{outformat}", h.ProvSwitchShow)
		r.Get("/provisioner/switch/switch-name/{switchname}.{outformat}", h.ProvSwitchShowByName)
		r.Get("/provisioner/routing/switch-id/{switch}.{outformat}", h.ProvBGPForSwitch)
		r.Get("/provisioner/routing/switch-name/{switchname}.{outformat}", h.ProvBGPForSwitchByName)
		r.Get("/provisioner/corebundle/list.{outformat}", h.ProvCoreBundleList)
	}
	ext := func(r chi.Router) {
		r.Get("/dns/arpa/{vlan}/{protocol}/{template}", h.DNSArpaTemplated)
		r.Get("/dns/arpa/{vlan}/{protocol}", h.DNSArpa)
		r.Get("/user/json/{priv}", h.UserJSON)
		r.Get("/user/json", h.UserJSON)
		r.Get("/user/formatted/{priv}/{template}", h.UserFormatted)
		r.Get("/user/formatted/{priv}", h.UserFormatted)
		r.Get("/user/formatted", h.UserFormatted)
		r.Post("/user/formatted/{priv}/{template}", h.UserFormatted)
		r.Post("/user/formatted/{priv}", h.UserFormatted)
		r.Post("/user/formatted", h.UserFormatted)
		r.Get("/mailing-list/subscribers/{listname}", h.MailingListSubscribers)
		r.Get("/mailing-list/subscribers/json/{listname}", h.MailingListSubscribers)
		r.Get("/mailing-list/unsubscribed/{listname}", h.MailingListUnsubscribed)
		r.Get("/mailing-list/unsubscribed/json/{listname}", h.MailingListUnsubscribed)
		r.Post("/mailing-list/init/{listname}", h.MailingListInit)
		r.Post("/mailing-list/init/json/{listname}", h.MailingListInit)
		r.Get("/router/gen_config/{handle}", h.RouterGenConfig)
		r.Get("/router/gen-config/{handle}", h.RouterGenConfig)
		r.Post("/router/get-update-lock/{handle}", h.RouterGetUpdateLock)
		r.Post("/router/release-update-lock/{handle}", h.RouterReleaseUpdateLock)
		r.Post("/router/updated/{handle}", h.RouterSetLastUpdated)
		r.Get("/router/updated/{handle}", h.RouterGetLastUpdated)
		r.Get("/router/updated", h.RouterGetAllLastUpdated)
		r.Get("/router/updated-before/{threshold}", h.RouterGetAllLastUpdatedBefore)
		r.Get("/router/locked-longer-than/{threshold}", h.RouterGetAllLockedLongerThan)
		r.Get("/sflow-receivers/pretag.map", h.SflowPretagMap)
		r.Get("/sflow-receivers/receivers.lst", h.SflowReceiversLst)
		r.Get("/sflow-receivers.{format}", h.SflowReceiverList)
		r.Get("/vlan-interface/l2-addresses/{vli}", h.VlanInterfaceL2Addresses)
		r.Get("/sflow-db-mapper/learned-macs", h.SflowLearnedMacs)
		r.Get("/sflow-db-mapper/configured-macs", h.SflowConfiguredMacs)
		r.Get("/nagios/customers/{vlan}/{protocol}/{template}", h.NagiosCustomers)
		r.Get("/nagios/customers/{vlan}/{protocol}", h.NagiosCustomers)
		r.Post("/nagios/customers/{vlan}/{protocol}/{template}", h.NagiosCustomers)
		r.Post("/nagios/customers/{vlan}/{protocol}", h.NagiosCustomers)
		r.Get("/nagios/switches/{infra}/{template}", h.NagiosSwitches)
		r.Get("/nagios/switches/{infra}", h.NagiosSwitches)
		r.Post("/nagios/switches/{infra}/{template}", h.NagiosSwitches)
		r.Post("/nagios/switches/{infra}", h.NagiosSwitches)
		r.Get("/nagios/birdseye-daemons/{template}/{vlan}", h.NagiosBirdseyeDaemons)
		r.Get("/nagios/birdseye-daemons/{template}", h.NagiosBirdseyeDaemons)
		r.Get("/nagios/birdseye-daemons", h.NagiosBirdseyeDaemons)
		r.Post("/nagios/birdseye-daemons/{template}/{vlan}", h.NagiosBirdseyeDaemons)
		r.Post("/nagios/birdseye-daemons/{template}", h.NagiosBirdseyeDaemons)
		r.Post("/nagios/birdseye-daemons", h.NagiosBirdseyeDaemons)
		r.Get("/nagios/birdseye-bgp-sessions/{vlan}/{protocol}/{type}/{template}", h.NagiosBirdseyeBGPSessions)
		r.Get("/nagios/birdseye-bgp-sessions/{vlan}/{protocol}/{type}", h.NagiosBirdseyeBGPSessions)
		r.Post("/nagios/birdseye-bgp-sessions/{vlan}/{protocol}/{type}/{template}", h.NagiosBirdseyeBGPSessions)
		r.Post("/nagios/birdseye-bgp-sessions/{vlan}/{protocol}/{type}", h.NagiosBirdseyeBGPSessions)
	}
	r.Route("/admin/api/v4", func(r chi.Router) {
		// Web-wrapped (CSRF applies to non-GET).
		r.Group(func(r chi.Router) {
			r.Use(a.Session, a.CSRF, a.ControllerEnabled, a.APIAuth, a.AssertPrivilege(3))
			super(r)
		})
		// External (no web group → no CSRF).
		r.Group(func(r chi.Router) {
			r.Use(a.Session, a.ControllerEnabled, a.APIAuth, a.AssertPrivilege(3))
			ext(r)
		})
	})
	if a.Config.IXPAPI.UnsecuredAPIAccess {
		r.Route("/api/v4", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(a.Session, a.APIAuth, a.AssertPrivilege(3), a.APIDeprecated)
				super(r)
				ext(r)
			})
		})
	}

	// ---- routes/publicapi.php: /api/v4/public (no cookies) ----
	r.Route("/api/v4/public", func(r chi.Router) {
		r.With(withGrapher).Get("/statistics/overall-by-month", h.OverallByMonth)
		r.Get("/content/members/{priv}/list.json", h.SimpleMembers)
	})

	// ---- Session endpoints for the SPA (cookie session + CSRF) ----
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie)
		r.Post("/password/forgot", h.UIForgotPassword)
		r.Post("/password/forgot-username", h.UIForgotUsername)
		r.Post("/password/reset", h.UIResetPassword)
		r.Post("/login", h.SessionLogin)
		r.Post("/api/v4/session", h.SessionLogin)
		r.Get("/logout", h.SessionLogout)
		r.Post("/logout", h.SessionLogout)
		r.Post("/api/v4/session/logout", h.SessionLogout)
		r.Get("/api/v4/session", h.SessionMe)
	})
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.CSRF, a.APIMaybeAuth)
		r.Get("/api/v4/csrf-token", h.SessionCSRF)
		r.Get("/api/v4/public/password/policy", h.UIPasswordPolicy)
		r.Get("/api/v4/public/password/reset/{token}", h.UIPasswordResetValid)
		r.Get("/api/v4/ui/config", h.UIConfig)
	})
	// Session introspection / 2FA enrolment: available once a username+
	// password login succeeded, even if 2FA has not been completed yet.
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.CSRF, a.MaybeSessionUser)
		r.Get("/api/v4/session", h.SessionMe)
		r.Post("/api/v4/session/2fa", h.SessionTwoFactor)
		r.Get("/api/v4/ui/2fa/setup", h.TwoFASetup)
		r.Post("/api/v4/ui/2fa/enable", h.TwoFAEnable)
		r.Post("/api/v4/ui/2fa/disable", h.TwoFADisable)
	})
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.CSRF, a.APIAuth)
		// Peering Manager (member tool) — own customer only.
		r.Get("/api/v4/ui/peering-manager", h.UIPeeringManager)
		r.Get("/api/v4/ui/peering-manager/form", h.UIPeeringManagerForm)
		r.Post("/api/v4/ui/peering-manager/send", h.UIPeeringManagerSend)
		r.Post("/api/v4/ui/peering-manager/notes", h.UIPeeringManagerNotes)
		r.Post("/api/v4/ui/peering-manager/{id}/mark-peering/{status}", h.UIPeeringManagerMark)
		// Profile: notification preference and mailing list subscriptions.
		r.Get("/api/v4/ui/profile/options", h.UIProfileOptions)
		r.Post("/api/v4/ui/profile/notification", h.UIProfileNotification)
		r.Post("/api/v4/ui/profile/mailing-lists", h.UIProfileMailingLists)
		r.Get("/api/v4/ui/filtered-prefixes/{cust}", h.UIFilteredPrefixes)
		r.Get("/api/v4/ui/weathermaps", h.UIWeathermaps)
		r.Get("/api/v4/ui/weathermaps/{id}", h.UIWeathermaps)
		// Route server filters (UI edition): customer admins for their own customer, superusers for all.
		r.Get("/api/v4/ui/rs-filters/{cust}", h.UIRsFilterList)
		r.Get("/api/v4/ui/rs-filters/{cust}/form", h.UIRsFilterForm)
		r.Post("/api/v4/ui/rs-filters/{cust}/revert", h.UIRsFilterRevert)
		r.Post("/api/v4/ui/rs-filters/{cust}/commit", h.UIRsFilterCommit)
		r.Post("/api/v4/ui/rs-filters/{cust}", h.UIRsFilterStore)
		r.Post("/api/v4/ui/rs-filters/{cust}/{id}", h.UIRsFilterStore)
		r.Post("/api/v4/ui/rs-filters/{cust}/{id}/toggle/{enable}", h.UIRsFilterToggle)
		r.Post("/api/v4/ui/rs-filters/{cust}/{id}/order/{dir}", h.UIRsFilterOrder)
		r.Post("/api/v4/ui/rs-filters/{cust}/{id}/delete", h.UIRsFilterDelete)
		r.Post("/api/v4/session/customer", h.SessionSwitchCustomer)
		r.Post("/api/v4/session/logout", h.SessionLogout)
		r.Get("/api/v4/ui/api-keys", h.UIApiKeys)
		r.Post("/api/v4/ui/api-keys", h.UIApiKeyCreate)
		r.Post("/api/v4/ui/api-keys/{id}/delete", h.UIApiKeyDelete)
		r.Post("/api/v4/ui/profile", h.UIProfile)
		r.Post("/api/v4/ui/profile/password", h.UIProfilePassword)
		r.Get("/api/v4/lg/{handle}", h.UILookingGlass)
		r.Get("/api/v4/lg/{handle}/{cmd}", h.UILookingGlass)
		// Grapher images/logs (access control per graph type).
		r.With(withGrapher).Get("/grapher/{type}", h.Grapher)
		r.With(withGrapher).Get("/grapher/{type}/*", func(w http.ResponseWriter, r *http.Request) {
			http.StripPrefix("/grapher/"+urlParam(r, "type"), http.HandlerFunc(h.Grapher)).ServeHTTP(w, r)
		})
	})

	// ---- UI data API (SPA) ----
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.APIAuth)
		// Configured MAC addresses: any logged-in user (filtered to own interfaces for non-superusers).
		r.Get("/api/v4/ui/layer2-addresses", func(w http.ResponseWriter, req *http.Request) {
			if !app.IsSuperUser(req.Context()) && app.Atoi64(req.URL.Query().Get("vli")) == 0 {
				app.JSON(w, http.StatusOK, h.EmptyLayer2(), false)
				return
			}
			h.UILayer2Addresses(w, req)
		})
		r.Get("/api/v4/ui/dashboard", h.UIDashboard)
		r.Get("/api/v4/ui/locations", h.UILocations)
		r.Get("/api/v4/ui/vlans", h.UIVlans)
		// Statistics (members / member drill-down / P2P table) for any logged-in user.
		r.Get("/api/v4/ui/statistics/members", h.UIStatisticsMembers)
		r.Get("/api/v4/ui/statistics/member/{id}", h.UIStatisticsMember)
		r.Get("/api/v4/ui/statistics/p2p-table", h.UIStatisticsP2pTable)
	})
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.APIAuth)
		// Static content pages: public (priv 0) or privilege-gated; see UIContent.
		r.Get("/api/v4/ui/content/{priv}/{page}", h.UIContent)
	})
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.CSRF, a.APIAuth, a.AssertPrivilege(3))
		r.Get("/api/v4/ui/customers", h.UICustomers)
		r.Get("/api/v4/ui/customers/form", h.UICustomerForm)
		r.Get("/api/v4/ui/customers/{id}", h.UICustomer)
		r.Post("/api/v4/ui/customers", h.UICustomerStore)
		r.Post("/api/v4/ui/customers/{id}", h.UICustomerStore)
		r.Post("/api/v4/ui/customers/{id}/billing-registration", h.UICustomerBilling)
		r.Get("/api/v4/ui/customers/{id}/logo", h.UICustomerLogo)
		r.Post("/api/v4/ui/customers/{id}/logo", h.UICustomerLogoUpload)
		r.Post("/api/v4/ui/customers/{id}/logo/delete", h.UICustomerLogoDelete)
		r.Get("/api/v4/ui/customers/{id}/welcome-email", h.UICustomerWelcomeEmail)
		r.Post("/api/v4/ui/customers/{id}/welcome-email/send", h.UICustomerWelcomeEmailSend)
		r.Get("/api/v4/ui/customers/{id}/delete-recap", h.UICustomerDeleteRecap)
		r.Post("/api/v4/ui/customers/{id}/delete", h.UICustomerDelete)
		r.Get("/api/v4/ui/ixf-compare", h.UIIxfCompare)
		r.Post("/api/v4/ui/ixf-compare", h.UIIxfCompare)
		r.Get("/api/v4/ui/users", h.UIUsers)
		r.Get("/api/v4/ui/virtual-interfaces", h.UIVirtualInterfaces)
		r.Get("/api/v4/ui/routers", h.UIRouters)
		r.Get("/api/v4/ui/switches", h.UISwitches)
		r.Get("/api/v4/ui/switches/{id}/ports-for-wizard", h.UISwitchPortsForWizard)
		r.Get("/api/v4/ui/cabinets", h.UICabinets)
		r.Get("/api/v4/ui/vendors", h.UIVendors)
		r.Get("/api/v4/ui/infrastructures", h.UIInfrastructures)
		r.Get("/api/v4/ui/patch-panels", h.UIPatchPanels)
		r.Get("/api/v4/ui/irrdb-configs", h.UIIrrdbConfigs)
		r.Get("/api/v4/ui/network-info", h.UINetworkInfo)
		r.Get("/api/v4/ui/contact-groups", h.UIContactGroups)
		r.Get("/api/v4/ui/console-servers", h.UIConsoleServers)
		r.Get("/api/v4/ui/console-server-connections", h.UIConsoleServerConnections)
		r.Get("/api/v4/ui/cust-kit", h.UICustKit)
		r.Get("/api/v4/ui/options/{name}", h.UISelectOptions)
		r.Get("/api/v4/ui/logs", h.UILogs)
		r.Get("/api/v4/ui/logs/{id}", h.UILog)
		r.Get("/api/v4/ui/login-history", h.UILoginHistory)
		r.Get("/api/v4/ui/login-history/{id}", h.UILoginHistoryUser)
		r.Get("/api/v4/ui/search", h.UISearch)
		r.Get("/api/v4/ui/settings", h.UISettings)
		r.Post("/api/v4/ui/settings", h.UISettingsUpdate)
		r.Get("/api/v4/ui/rs-filters/customers", h.UIRsFilterCustomers)
		r.Get("/api/v4/ui/customer-note/unread-notes", h.UICustomerNoteUnread)
		r.Get("/api/v4/ui/logos", h.UILogos)
		r.Post("/api/v4/ui/logos/{id}/delete", h.UILogoDelete)
		r.Get("/api/v4/ui/ixp-registration", h.UIIxpRegistration)
		r.Post("/api/v4/ui/ixp-registration", h.UIIxpRegistrationSubmit)
		r.Post("/api/v4/ui/customer-note/read-all", h.UICustomerNoteReadAll)
		r.Get("/api/v4/ui/validation", h.UIValidation)
		r.Get("/api/v4/ui/validation/{suite}", h.UIValidation)
		r.Get("/api/v4/ui/statistics/league-table", h.UIStatisticsLeagueTable)
		r.Get("/api/v4/ui/statistics/utilisation", h.UIStatisticsUtilisation)
		r.Get("/api/v4/ui/irrdb/summary", h.UIIrrdbSummary)
		r.Get("/api/v4/ui/irrdb/{cust}/{type}/{protocol}", h.UIIrrdbList)
		r.Post("/api/v4/ui/irrdb/{cust}/{type}/{protocol}/update", h.UIIrrdbUpdate)
		r.Post("/api/v4/ui/customers/{id}/notes", h.UICustomerNoteCreate)
		r.Post("/api/v4/ui/customers/{id}/notes/{nid}", h.UICustomerNoteUpdate)
		r.Post("/api/v4/ui/customers/{id}/notes/{nid}/delete", h.UICustomerNoteDelete)
		r.Post("/api/v4/ui/customer-to-users/{id}/privs", h.UIUserPrivs)
		// Users (UserController / CustomerToUserController).
		r.Get("/api/v4/ui/users/form", h.UIUserForm)
		r.Post("/api/v4/ui/users/check-email", h.UIUserCheckEmail)
		r.Post("/api/v4/ui/users", h.UIUserStore)
		r.Post("/api/v4/ui/users/{id}", h.UIUserUpdate)
		r.Post("/api/v4/ui/users/{id}/delete", h.UIUserDelete)
		r.Post("/api/v4/ui/users/{id}/resend-welcome", h.UIUserResendWelcome)
		r.Post("/api/v4/ui/users/{id}/2fa/delete", h.UIUser2FADelete)
		r.Post("/api/v4/ui/customer-to-users", h.UICustomerToUserStore)
		r.Post("/api/v4/ui/customer-to-users/{id}/delete", h.UICustomerToUserDelete)
		// Contacts.
		r.Get("/api/v4/ui/contacts", h.UIContacts)
		r.Post("/api/v4/ui/contacts", h.UIContactStore)
		r.Post("/api/v4/ui/contacts/{id}", h.UIContactStore)
		r.Post("/api/v4/ui/contacts/{id}/delete", h.UIContactDelete)
		// Core bundles and links.
		r.Get("/api/v4/ui/core-bundles", h.UICoreBundles)
		r.Get("/api/v4/ui/core-bundles/form", h.UICoreBundleForm)
		r.Post("/api/v4/ui/core-bundles/wizard", h.UICoreBundleWizard)
		r.Post("/api/v4/ui/core-bundles/{id}/wizard", h.UICoreBundleWizard)
		r.Post("/api/v4/ui/core-bundles/{id}/delete", h.UICoreBundleDelete)
		r.Post("/api/v4/ui/core-bundles/{id}/links", h.UICoreBundleAddLink)
		r.Post("/api/v4/ui/core-links/{id}/delete", h.UICoreLinkDelete)
		// Interfaces (virtual / physical / VLAN) and sFlow receivers.
		r.Get("/api/v4/ui/interfaces/form", h.UIInterfaceForm)
		r.Get("/api/v4/ui/interfaces/{id}", h.UIInterfaceDetail)
		r.Post("/api/v4/ui/virtual-interfaces/wizard", h.UIWizardStore)
		r.Post("/api/v4/ui/virtual-interfaces", h.UIVirtualInterfaceStore)
		r.Post("/api/v4/ui/virtual-interfaces/{id}", h.UIVirtualInterfaceStore)
		r.Post("/api/v4/ui/virtual-interfaces/{id}/delete", h.UIVirtualInterfaceDelete)
		r.Get("/api/v4/ui/physical-interfaces", h.UIPhysicalInterfaces)
		r.Post("/api/v4/ui/physical-interfaces", h.UIPhysicalInterfaceStore)
		r.Post("/api/v4/ui/physical-interfaces/{id}", h.UIPhysicalInterfaceStore)
		r.Post("/api/v4/ui/physical-interfaces/{id}/delete", h.UIPhysicalInterfaceDelete)
		r.Get("/api/v4/ui/vlan-interfaces", h.UIVlanInterfaces)
		r.Post("/api/v4/ui/vlan-interfaces", h.UIVlanInterfaceStore)
		r.Post("/api/v4/ui/vlan-interfaces/{id}", h.UIVlanInterfaceStore)
		r.Post("/api/v4/ui/vlan-interfaces/{id}/delete", h.UIVlanInterfaceDelete)
		r.Post("/api/v4/ui/vlan-interfaces/{id}/duplicate", h.UIVlanInterfaceDuplicate)
		r.Get("/api/v4/ui/sflow-receivers", h.UISflowReceivers)
		r.Post("/api/v4/ui/sflow-receivers", h.UISflowReceiverStore)
		r.Post("/api/v4/ui/sflow-receivers/{id}", h.UISflowReceiverStore)
		r.Post("/api/v4/ui/sflow-receivers/{id}/delete", h.UISflowReceiverDelete)
		// IP address pools, configured MAC addresses, learned MAC addresses.
		r.Get("/api/v4/ui/ip-addresses", h.UIIPAddresses)
		r.Get("/api/v4/ui/ip-addresses/free", h.UIIPAddressFree)
		r.Post("/api/v4/ui/ip-addresses", h.UIIPAddressStore)
		r.Post("/api/v4/ui/ip-addresses/delete-by-network/{vlan}", h.UIIPAddressDeleteByNetwork)
		r.Post("/api/v4/ui/ip-addresses/{id}/delete", h.UIIPAddressDelete)
		r.Get("/api/v4/ui/mac-addresses", h.UIMacAddresses)
		// Infrastructure object create / edit / delete forms.
		r.Get("/api/v4/ui/routers/form", h.UIRouterForm)
		r.Post("/api/v4/ui/routers", h.UIRouterStore)
		r.Post("/api/v4/ui/routers/{id}", h.UIRouterStore)
		r.Post("/api/v4/ui/routers/{id}/delete", h.UIRouterDelete)
		r.Get("/api/v4/ui/switches/form", h.UISwitchForm)
		r.Post("/api/v4/ui/switches", h.UISwitchStore)
		r.Post("/api/v4/ui/switches/{id}", h.UISwitchStore)
		r.Post("/api/v4/ui/switches/{id}/delete", h.UISwitchDelete)
		r.Post("/api/v4/ui/{entity}", h.UIEntityStore)
		r.Post("/api/v4/ui/{entity}/{id}", h.UIEntityStore)
		r.Post("/api/v4/ui/{entity}/{id}/delete", h.UIEntityDelete)
		r.Post("/api/v4/ui/routers/{id}/reset-update-timestamps", h.UIResetRouterUpdateTimestamps)
		r.Post("/admin/api/v4/router/pause/{handle}", h.UIRouterPause)
		r.Post("/admin/api/v4/router/resume/{handle}", h.UIRouterResume)
		// Diagnostics suites (upstream: admin/diagnostics/{customer,irrdb}/{id}).
		r.Get("/admin/api/v4/diagnostics/customer/{id}", h.UIDiagnosticsCustomer)
		r.Get("/admin/api/v4/diagnostics/irrdb/{id}", h.UIDiagnosticsIrrdb)
		r.Get("/admin/api/v4/diagnostics/virtual-interface/{id}", h.UIDiagnosticsVirtualInterface)
		r.Get("/admin/api/v4/diagnostics/vlan-interface/{id}", h.UIDiagnosticsVlanInterface)

		// Docstore (admin/docstore, admin/docstorec) — superuser only.
		r.With(frontendEnabled("docstore", a)).Route("/admin/api/v4/docstore", func(r chi.Router) {
			r.Get("/tree", h.UIDocstoreTree)
			r.Post("/dir", h.UIDocstoreDirStore)
			r.Put("/dir/{id}", h.UIDocstoreDirStore)
			r.Post("/dir/{id}", h.UIDocstoreDirStore)
			r.Delete("/dir/{id}", h.UIDocstoreDirDelete)
			r.Post("/dir/{id}/delete", h.UIDocstoreDirDelete)
			r.Post("/file", h.UIDocstoreFileStore)
			r.Post("/file/upload", h.UIDocstoreFileStore)
			r.Put("/file/{id}", h.UIDocstoreFileUpdate)
			r.Post("/file/{id}", h.UIDocstoreFileUpdate)
			r.Delete("/file/{id}", h.UIDocstoreFileDelete)
			r.Post("/file/{id}/delete", h.UIDocstoreFileDelete)
			r.Get("/file/info/{id}", h.UIDocstoreFileInfo)
			r.Get("/file/{id}/logs", h.UIDocstoreFileLogs)
			r.Get("/file/{id}/unique-logs", h.UIDocstoreFileLogs)
		})
		r.With(frontendEnabled("docstore_customer", a)).Route("/admin/api/v4/docstorec", func(r chi.Router) {
			r.Get("/customers", h.UIDocstorecCustomers)
			r.Get("/{cust}/list", h.UIDocstorecList)
			r.Post("/{cust}/dir", h.UIDocstorecDirStore)
			r.Post("/{cust}/file", h.UIDocstorecFileStore)
			r.Delete("/{cust}/dir", h.UIDocstorecPurge)
			r.Post("/{cust}/dir/purge", h.UIDocstorecPurge)
			r.Put("/dir/{id}", h.UIDocstorecDirStore)
			r.Post("/dir/{id}", h.UIDocstorecDirStore)
			r.Delete("/dir/{id}", h.UIDocstorecDirDelete)
			r.Post("/dir/{id}/delete", h.UIDocstorecDirDelete)
			r.Put("/file/{id}", h.UIDocstorecFileUpdate)
			r.Post("/file/{id}", h.UIDocstorecFileUpdate)
			r.Delete("/file/{id}", h.UIDocstorecFileDelete)
			r.Post("/file/{id}/delete", h.UIDocstorecFileDelete)
			r.Get("/file/info/{id}", h.UIDocstorecFileInfo)
		})

		// Patch panels (admin/patch-panel, admin/patch-panel-port).
		ppEnabled := frontendEnabled("patch_panel", a)
		r.With(ppEnabled).Get("/api/v4/ui/patch-panels/form", h.UIPatchPanelForm)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels", h.UIPatchPanelStore)
		r.With(ppEnabled).Get("/api/v4/ui/patch-panels/{id}", h.UIPatchPanelDetail)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels/{id}", h.UIPatchPanelStore)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels/{id}/status", h.UIPatchPanelStatus)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels/{id}/unused-ports/{scope}/{state}", h.UIPatchPanelUnusedPortsState)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels/{id}/unused-ports/duplex/{mode}", h.UIPatchPanelUnusedPortsDuplex)
		r.With(ppEnabled).Get("/api/v4/ui/patch-panels/{id}/expunge", h.UIPatchPanelExpunge)
		r.With(ppEnabled).Post("/api/v4/ui/patch-panels/{id}/expunge", h.UIPatchPanelExpunge)
		r.Get("/api/v4/ui/patch-panel-ports", h.UIPatchPanelPorts)
		r.Get("/api/v4/ui/patch-panel-ports/{id}", h.UIPatchPanelPort)
		r.Post("/api/v4/ui/patch-panel-ports/{id}", h.UIPatchPanelPortUpdate)
		r.Get("/api/v4/ui/patch-panel-ports/{id}/email/{type}", h.UIPatchPanelPortEmail)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/email/{type}/send", h.UIPatchPanelPortEmailSend)
		r.Get("/api/v4/ui/patch-panel-ports/{id}/loa.pdf", h.UIPatchPanelLoaPDF)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/status/{status}", h.UIPatchPanelPortStatus)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/notes", h.UIPatchPanelPortNotes)
		r.Get("/api/v4/ui/patch-panel-ports/{id}/move-form", h.UIPatchPanelPortMoveForm)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/move", h.UIPatchPanelPortMove)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/split", h.UIPatchPanelPortSplit)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/delete", h.UIPatchPanelPortDelete)
		r.Post("/api/v4/ui/patch-panel-ports/{id}/files", h.UIPatchPanelPortFileUpload)
		r.Post("/api/v4/ui/patch-panel-port-files/{id}/delete", h.UIPatchPanelPortFileDelete)
		r.Post("/api/v4/ui/patch-panel-port-files/{id}/toggle-privacy", h.UIPatchPanelPortFilePrivacy)
		r.Post("/api/v4/ui/patch-panel-port-history-files/{id}/delete", h.UIPatchPanelPortHistoryFileDelete)
		r.Post("/api/v4/ui/patch-panel-port-history-files/{id}/toggle-privacy", h.UIPatchPanelPortHistoryFilePrivacy)
	})
	// Customer-facing patch panel port pages (web-auth: any logged-in user).
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.APIAuth)
		r.With(frontendEnabled("patch_panel_port", a)).Get("/api/v4/ui/patch-panel-port/{id}/view", h.UIPatchPanelPortView)
		r.With(frontendEnabled("patch_panel_port", a)).Get("/api/v4/ui/patch-panel-port/{id}/loa", h.UIPatchPanelLoa)
		r.Get("/api/v4/ui/patch-panel-port-files/{id}/download", h.UIPatchPanelPortFileDownload)
		r.Get("/api/v4/ui/patch-panel-port-history-files/{id}/download", h.UIPatchPanelPortHistoryFileDownload)
		r.With(frontendEnabled("docstore_customer", a)).Route("/api/v4/ui/docstorec", func(r chi.Router) {
			r.Get("/{cust}/list", h.UIDocstorecList)
			r.Get("/{cust}/file/download/{id}", h.UIDocstorecFileDownload)
			r.Get("/{cust}/file/view/{id}", h.UIDocstorecFileView)
			r.Get("/{cust}/patch-panel-port-files", h.UIDocstorecPPPFiles)
			r.Get("/{cust}/patch-panel-port-history-files", h.UIDocstorecPPPHistoryFiles)
		})
	})
	// Public docstore (routes/web.php: docstore, public or logged in).
	r.Group(func(r chi.Router) {
		r.Use(a.Session, a.RememberCookie, a.CSRF, a.APIMaybeAuth, frontendEnabled("docstore", a))
		r.Get("/api/v4/ui/docstore/list", h.UIDocstoreList)
		r.Get("/api/v4/ui/docstore/file/download/{id}", h.UIDocstoreFileDownload)
		r.Get("/api/v4/ui/docstore/file/view/{id}", h.UIDocstoreFileView)
	})

	// ---- Web UI (SPA) ----
	if !opt.NoWeb {
		r.Group(func(r chi.Router) {
			r.Use(a.Session, a.RememberCookie)
			r.NotFound(webapp.Handler().ServeHTTP)
			r.Get("/", webapp.Handler().ServeHTTP)
			r.Get("/app", webapp.Handler().ServeHTTP)
			r.Get("/app/*", webapp.Handler().ServeHTTP)
			r.Get("/assets/*", webapp.Handler().ServeHTTP)
			r.Get("/login", webapp.Handler().ServeHTTP)
			r.Get("/password/forgot", webapp.Handler().ServeHTTP)
			r.Get("/password/forgot-username", webapp.Handler().ServeHTTP)
			r.Get("/password/reset/{token}", webapp.Handler().ServeHTTP)
			r.Get("/password/reset/{token}/*", webapp.Handler().ServeHTTP)
			r.Get("/favicon.ico", webapp.Handler().ServeHTTP)
		})
	}

	// Static assets (js/css/images from the upstream public/ dir).
	if opt.BaseDir != "" {
		public := opt.BaseDir + "/public"
		if _, err := os.Stat(public); err == nil {
			fileServer := http.FileServer(http.Dir(public))
			r.Get("/css/*", func(w http.ResponseWriter, r *http.Request) { fileServer.ServeHTTP(w, r) })
			r.Get("/js/*", func(w http.ResponseWriter, r *http.Request) { fileServer.ServeHTTP(w, r) })
			r.Get("/images/*", func(w http.ResponseWriter, r *http.Request) { fileServer.ServeHTTP(w, r) })
			r.Get("/skins/*", func(w http.ResponseWriter, r *http.Request) { fileServer.ServeHTTP(w, r) })
			r.Get("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, public+"/favicon.ico") })
		}
	}

	// Member logos (uploaded through the customer overview; LogoController).
	if opt.BaseDir != "" {
		logos := http.FileServer(http.Dir(opt.BaseDir + "/public/logos"))
		r.Get("/logos/*", func(w http.ResponseWriter, r *http.Request) { http.StripPrefix("/logos/", logos).ServeHTTP(w, r) })
	}

	// Health probe.
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.Ping(ctx); err != nil {
			app.JSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		app.JSON(w, http.StatusOK, map[string]string{"status": "ok"}, false)
	})
	return r
}

func urlParam(r *http.Request, name string) string { return chi.URLParam(r, name) }

// frontendEnabled mirrors upstream `if( !config( 'ixp_fe.frontend.disabled.X' ) )`:
// routes for a disabled frontend controller do not exist (404).
func frontendEnabled(key string, a *app.App) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if a.Config.IXPFe.Frontend.Disabled[key] {
				if support.ExpectsJSON(r) {
					app.JSONError(w, http.StatusNotFound, "Not Found")
					return
				}
				http.NotFound(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// any registers a handler for every method (Laravel Route::any).
func any(r chi.Router, pattern string, h http.HandlerFunc) {
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions} {
		r.Method(m, pattern, h)
	}
}

// installServices wires the grapher and router config generator.
func installServices(a *app.App, opt Options) {
	gcfg := a.Config.Grapher
	fetch := func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, os.ErrNotExist
		}
		return readAll(resp)
	}
	backends, err := grapher.BuildBackends(gcfg.Backends, grapher.Config{
		DummyLogDir: gcfg.Dummy.LogDir, MRTGDBType: gcfg.MRTG.DBType, MRTGWorkDir: gcfg.MRTG.WorkDir, MRTGLogDir: gcfg.MRTG.LogDir,
		MRTGTrunks: map[string]grapher.TrunkDefinition{}, SflowRoot: gcfg.Sflow.Root, SmokepingURL: gcfg.Smokeping.URL,
		SmokepingOverrides: map[string]string{}, CacheDir: opt.BaseDir + "/storage/grapher",
	}, fetch)
	if err == nil {
		a.Grapher = grapher.NewService(backends, a.Config.Identity.OrgName, a.Config.Identity.Watermark)
	}
	rg := routercfg.New(a.Config, a.Store, routercfg.IrrdbSource{
		ASNs: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			a, err := a.Store.Irrdb.ASNsForCustomer(ctx, custID, protocol)
			out := make([]string, len(a))
			for i, x := range a {
				out[i] = strconv.FormatInt(x, 10)
			}
			return out, err
		},
		Prefixes: func(ctx context.Context, custID int64, protocol int) ([]string, error) {
			return a.Store.Irrdb.ForCustomerAndProtocol(ctx, custID, protocol, "prefix")
		},
	}, func(ctx context.Context, custID int64, vlanID *int64, protocol *int64) ([]models.RouteServerFilterProd, error) {
		v, p := int64(0), int64(4)
		if vlanID != nil {
			v = *vlanID
		}
		if protocol != nil {
			p = *protocol
		}
		f, err := a.Store.Routing.RSFiltersForRouter(ctx, custID, v, p)
		out := make([]models.RouteServerFilterProd, len(f))
		for i := range f {
			out[i] = models.RouteServerFilterProd{RouteServerFilter: f[i]}
		}
		return out, err
	})
	rg.Env = a.Config.App.Env
	a.RouterCfg = rg
}

// ListenAndServe runs the HTTP server with sane timeouts.
func ListenAndServe(srv *http.Server) error { return srv.ListenAndServe() }

// readAll reads a response body.
func readAll(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
