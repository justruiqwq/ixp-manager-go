# IXP Manager — Go rewrite ("RIIG": Rewrite It In Go)

A from-scratch reimplementation of [IXP Manager](https://github.com/inex/IXP-Manager) v7.4.1 in Go,
with a modern shadcn/ui web frontend. It runs against the **same MySQL schema** as the PHP
application, so an existing deployment can point the Go binary at its database.

```
┌───────────────────────────── ixpm (single binary, embeds the SPA) ─────────────────────────────┐
│  cmd/ixpm            serve │ artisan-equivalent CLI (customer:find, router:generate-configuration…) │
│  internal/app        container + middleware (session, CSRF, API-key auth, privileges, 2FA)    │
│  internal/api        API v4 — all four upstream route files + SPA session/UI data endpoints   │
│  internal/services   grapher (dummy/mrtg/sflow/smokeping) · routercfg (Bird/AS112 templates)   │
│                      nagios · ixf (member export) · lookingglass (Bird's Eye) · irrdb (bgpq3/4)│
│  internal/store      repositories over the 73 upstream tables (sqlx)                        │
│  internal/cli        ~30 artisan commands + schedule:run (Console\Kernel port)                │
│  internal/auth       bcrypt ($2y$) · ixpm_ API keys · TOTP 2FA · password policy             │
│  web/                React 19 + Vite + Tailwind v4 + shadcn/ui SPA (served from go:embed)      │
└────────────────────────────────────────────────────────────────────────────────────────────────┘
```

## Build & run

```bash
make build                      # npm ci && vite build && go build -o bin/ixpm
bin/ixpm --env /path/to/.env serve --listen :8000
```

The `.env` file is the upstream one (`DB_*`, `APP_URL`, `APP_KEY`, `GRAPHER_*`, `2FA_*`, `IDENTITY_*`…).
Use `--api-only` to serve without the SPA. `bin/ixpm --help` lists the CLI.

Minimal `.env`:

```
APP_URL=https://ixp.example.com
APP_KEY=base64:<32 random bytes>
DB_HOST=127.0.0.1
DB_DATABASE=ixp
DB_USERNAME=ixp
DB_PASSWORD=…
GRAPHER_BACKENDS=mrtg
```

## Verification against the PHP application

* **API v4**: `tools/apicmp.py` requests 57 endpoints on both the PHP app (docker, `tools/php-ixpm`) and
  the Go server and diffs the normalised responses — **57/57 identical**.
* **Router configurations**: `cmd/rendercmp <handle>` vs `php artisan router:generate-configuration <handle>`
  for all twenty variants — bird / bird2 / bird2-2025 × route-server/collector/AS112 × IPv4/IPv6 ×
  LAN — zero diff (ignoring blank lines; PHP's Foil templates emit runs of blank lines that the Go
  renderer collapses).
* **RIR objects**: `rir:generate-object` byte-identical for the five supported objects.
* `IXPM_TEST_DSN=1 go test ./...` — unit tests plus schema-mapping tests over every table.
* **End-to-end (Playwright, `tools/e2e`)**: `e2e.mjs` (login + 2FA, admin/customer dashboards, every
  list page, light/dark), `newpages.mjs` (docstore, patch panels, customer forms as superuser and
  customer) and `flows.mjs` (create a patch panel → allocate/connect/cease a port with files and
  history, docstore upload/view/delete, customer create → billing → edit) — all green.

## 文档 / Documentation

* [部署教程（中文）](docs/deployment.zh.md) — 从零安装：数据库、`.env`、systemd、Nginx、调度器
* [从 PHP 版迁移（中文）](docs/migration-from-php.zh.md) — 同库并行运行、验证、切换、回滚
* The web UI is available in **English and 简体中文** (switch in the user menu or on the login
  page; the choice is remembered). UI strings are wrapped with `t()`; add new translations in
  `tools/i18n-zh-CN.py` and run it to regenerate `web/src/i18n/zh-CN.ts`
  (`node tools/i18n-codemod.mjs "web/src/pages/**/*.tsx"` wraps new strings automatically).

## Repository layout

```
cmd/ixpm            the binary (serve + artisan-equivalent CLI)      cmd/rendercmp  router-config parity tool
internal/           app, api, auth, cli, config, db, models, services, session, store, support
web/                React + shadcn/ui SPA (embedded by web/embed.go)
docs/               deployment & migration tutorials (中文)
tools/apicmp.py     API v4 parity harness (PHP container vs Go)
tools/php-ixpm/     PHP 8.5 image + schema dump used by the parity harness
tools/e2e/          Playwright end-to-end suites (e2e.mjs, flows.mjs, newpages.mjs, zh.mjs)
tools/snmpsim/      SNMPv2c switch simulator for the poller
tools/i18n-*.py/mjs Chinese dictionary generator / t() codemod
```

## Design notes

* The SPA keeps the upstream security model: cookie sessions (HttpOnly), CSRF token via
  `X-CSRF-TOKEN` (`GET /api/v4/csrf-token`), API-key auth with `X-IXP-Manager-API-Key`, privilege
  levels (`customer_to_users.privs`), and the 2FA enrolment/verification flow.
* Design: neutral greys with the IXP Manager green as the only accent; flat surfaces, no gradients.
* `/api/v4/ui/*` are Go-only JSON endpoints consumed by the SPA (lists, dashboard, notes, API keys…).
  Everything under `/api/v4`, `/admin/api/v4`, `/apiv1` and `/grapher` follows the upstream contract.

## Ported in this pass (parity with the PHP app)

* **SNMP polling** (`services/snmp`, `switch:snmp-poll`, `switch:reindex-ifindex`): a gosnmp v2c
  client that reproduces OSS_SNMP's value formatting (upper-case hex MACs, TimeTicks, MAU
  translation tables keyed by ifIndex, LAG membership) and all of OSS_SNMP's vendor platform
  parsers (Cisco IOS/XE/XR/NX-OS, Juniper, Arista, Brocade/Foundry, Extreme, HP ProCurve, Huawei,
  H3C, Cumulus/Linux, Dell FTOS, Alcatel, …). Verified by unit tests against an in-process SNMPv2c
  agent (`services/snmp/agent.go`, GET/GETNEXT/GETBULK), a live net-snmp `snmpd`, and full
  `switch:snmp-poll` runs against the simulator in `tools/snmpsim`
  (`go run ./tools/snmpsim -listen 127.0.0.1:161 -platform junos -ports 48`).
  **diagnostics suites** (customer, IRRDB, virtual interface,
  VLAN interface incl. live looking-glass BGP state), **RIR object generation** (`rir:generate-object`
  with `--send-email` / `--update-ripe-db`), **RIPE Atlas** (probe sync, measurement runs, scheduler),
  **helpdesk** (Zendesk backend, `helpdesk:sync`, customer/user sync hooks).
* **Document store**: public/member documents (`/docstore`), per-member documents (`/docstorec`,
  `/admin/docstorec`) with folder CRUD, upload (random 40-hex name + sha256, min-privilege), inline
  `.txt`/`.md` viewing, download logging (all / unique), file info; files live under
  `<base>/storage/docstore[_customers]` exactly like the Laravel disks.
* **Patch panels**: panels (create/edit/activate/expunge, unused-port state & duplex pairing),
  ports (allocate / prewire / edit / state changes / notes / move / split / delete with history
  archiving), port files (upload, privacy toggle, download, delete), LoA, history files, and the
  member-facing port view. Files are stored sharded under `<base>/storage/files/ppp/x/y/<sha256>`.
* **Customer forms**: create / edit (Customer\Store validation rules incl. phone, AS-macro and
  shortname rules, reseller mode) and billing & registration details.
* **Infrastructure object CRUD** (schema-driven dialogs): routers (StoreRouter rules — handle
  normalisation, unique handle, IPv4/IPv6 by protocol, Bird's Eye URL + LG privilege, template
  list, ASN32 warning), switches (StoreSwitcher rules, "in use" guard on delete), VLANs
  (duplicate name/tag per infrastructure), facilities, racks, vendors, infrastructures and IRRDB
  sources — each with upstream-equivalent validation and referential "in use" checks.

* **Users & contacts**: user CRUD (email check, welcome / resend welcome e-mail, 2FA reset,
  customer-to-user membership), forgot / reset password and forgot-username pages with the
  upstream password policy; contact CRUD with group membership; contact groups.
* **Interfaces**: three-step provisioning wizard (customer / VLAN / switch port → IPv4 + IPv6 →
  review), the full editor (physical interfaces incl. LAG / fan-out, VLAN interfaces with
  duplicate-to-VLAN, sFlow receivers, configured MACs) and cascading delete.
* **Core bundles**: wizard creating bundle + both virtual interfaces + links, add / delete links,
  edit, delete (CoreLink::deleteObject semantics).
* **Addresses**: IPv4 / IPv6 pools (add network, free-address picker, delete), configured and
  learned MAC address screens.
* **Facilities**: console servers, console server connections (per-server port uniqueness,
  serial settings) and colocated customer equipment.
* **Operations screens**: login history (per user / membership and per-user detail), the change
  log viewer fed by an audit trail equivalent to `IXP\Traits\Observable` (every create / update /
  delete of the observed models is written to `log` with the model's attributes), the global
  search (IPv4 / IPv6 / MAC / AS / AS-macro / @user / email / `PPP-n` / `xc:` / wildcard),
  the IRRDB summary and per-customer ASN / prefix lists with asynchronous updates, and the
  **Settings** screen editing `.env` through the `ixp_fe_settings.php` panel definitions
  (Laravel rule subset, inverted DISABLED keys, `.env` rewritten line-by-line like
  `DotEnvWriter`, configuration reloaded live).
* **Statistics**: member graph wall, member drill-down, league table, utilisation and P2P table.
* **Customer actions**: logo upload (resized to 80 px, sharded under `public/logos`), welcome
  e-mail (upstream template), delete with recap and `CustomerAggregator::deleteObject` semantics.
* **Patch panel e-mails**: connect / cease / info / LoA mails from the upstream templates with
  the LoA PDF (built-in text PDF writer) and public port files attached; LoA PDF download.
* **Utilities**: IX-F compare, ixpmanager.org registration, validation suites (`Basic`, cache, UI features, contact groups,
  patch panels, grapher backends, security, scheduler, Nagios, AS112, RPKI / routers, PeeringDB,
  ixpmanager.org registration, latest version), weathermap pages, static content pages
  (`<base>/public/content/{priv}/{page}.html`, default support page), member logo gallery.
* **Peering Manager** (`/peering-manager`): members grouped as potential / potential-bilateral / peered /
  rejected / ignored from the route-server BGP session data, request-peering e-mails from the upstream
  template (send / mark sent / send to me, test mode), per-peer notes and flags.
* **Route server filters (UI edition)**: admin list of customers with production rules, per-customer staged
  vs production tables with add / edit / enable / reorder / delete, revert and commit, and the member-facing
  `/rs-filtering` page for customer admins. Filtered-prefixes page (`/filtered-prefixes`) via Bird's Eye.
* **Customer notes**: unread-notes page and "mark all as read", watch / unwatch per customer and per note,
  notes marked read when viewing a customer. **Profile**: customer-note notification preference and
  mailing-list subscriptions (`MAILINGLISTS_ENABLED`, `MAILINGLISTS_LISTS` JSON or
  `<base>/config/mailinglists.json`).
* **Standalone lists**: physical interfaces, VLAN interfaces, sFlow receivers, private-VLAN view,
  orphaned-interfaces toggle, router status page with pause / resume / reset-timestamps.
* **CLI parity**: every `artisan` command of 7.4.1 now has a Go equivalent, including
  `mailing-list:init / get-subscribers / sync-script`, `grapher:email-port-utilisations /
  email-ports-with-counts / email-traffic-deltas` (PNG graphs attached), `grapher:upload-daily-p2p`,
  `customer:update-global-max-prefixes`, `update:max-prefixes-7.1.0`, `update:reset-mysql-views`,
  `upgrade:cleanup-expunged-patch-panel-files` and the `vagrant:generate-*` development tools.

## Not yet ported

Laravel-specific tooling only: Horizon, Telescope, Blade skins / view overrides, the `phpinfo` page and
the PHP extension checks (replaced by their Go equivalents in the validation suites). Everything else in
the PHP app's 7.4.1 routes, menus and console commands has a Go counterpart.

### Playwright flows

`tools/e2e/*.mjs` drive the SPA end-to-end (login, navigation, Chinese UI, customer / user /
contact / router / switch / infrastructure CRUD, interfaces, core bundles, facilities, logs,
search, settings, statistics, validation, patch panel e-mails, Peering Manager, route server
filters, notes, profile, lists, registration, content). Run them against a demo instance:

```
cd tools/e2e && npm install && node crud8.mjs http://127.0.0.1:8080
```
