import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, get } from "@/lib/api";
import { toast } from "sonner";
import { t } from "@/i18n";
import { EntityDialog, f, type EntityField, type EntityValues } from "@/components/app/entity-dialog";

// Create / edit dialogs for the infrastructure objects (routers, switches,
// VLANs, facilities, racks, vendors, infrastructures, IRRDB sources). The
// backend mirrors the upstream Store* request rules.

function opts(map: Record<string, string> | undefined, numeric: boolean): { value: string; label: string }[] {
  if (!map) return [];
  return Object.entries(map).map(([k, v]) => ({ value: numeric ? String(Number(k)) : k, label: v }));
}

// ---------------------------------------------------------------------------
// Routers
// ---------------------------------------------------------------------------

interface RouterOpts {
  vlans: { id: number; name: string }[];
  routers: { id: number; name: string }[];
  protocols: Record<string, string>;
  types: Record<string, string>;
  softwares: Record<string, string>;
  api_types: Record<string, string>;
  privileges: Record<string, string>;
  templates: string[];
}

export function RouterFormDialog({ open, onClose, router }: { open: boolean; onClose: () => void; router?: Record<string, unknown> | null }) {
  const qc = useQueryClient();
  const { data } = useQuery<RouterOpts>({ queryKey: ["router-form"], queryFn: () => get<RouterOpts>("/api/v4/ui/routers/form"), enabled: open });
  const fields: EntityField[] = [
    f("handle", "Handle", { required: true, maxLength: 255, mono: true, help: t("Lowercase letters, digits and dashes only (e.g. rs1-lan1-ipv4). Used to fetch the configuration.") }),
    f("vlan_id", "VLAN", { type: "select", required: true, options: (data?.vlans ?? []).map((v) => ({ value: String(v.id), label: v.name })) }),
    f("protocol", "Protocol", { type: "select", required: true, options: opts(data?.protocols, true) }),
    f("type", "Type", { type: "select", required: true, options: opts(data?.types, true) }),
    f("name", "Name", { required: true, maxLength: 255 }),
    f("shortname", "Short name", { required: true, maxLength: 30 }),
    f("router_id", "Router ID (IPv4)", { required: true, mono: true }),
    f("peering_ip", "Peering IP", { required: true, mono: true }),
    f("asn", "ASN", { required: true }),
    f("software", "Software", { type: "select", required: true, options: opts(data?.softwares, true) }),
    f("template", "Template", { required: true, wide: true, mono: true, help: t("One of the supported templates, e.g. api/v4/router/server/bird2-2025/standard") }),
    f("mgmt_host", "Management host", { required: true, maxLength: 255, mono: true }),
    f("pair_id", "Paired router (IPv4/IPv6)", { type: "select", options: (data?.routers ?? []).map((v) => ({ value: String(v.id), label: v.name })) }),
    f("api_type", "API type", { type: "select", required: true, options: opts(data?.api_types, true) }),
    f("api", "API URL", { mono: true, placeholder: "https://birdseye.example.net/api", help: t("Bird's Eye API endpoint (without a trailing slash).") }),
    f("lg_access", "Looking glass access", { type: "select", options: opts(data?.privileges, true), help: t("Minimum privilege to use the looking glass for this router.") }),
    f("software_version", "Software version", { maxLength: 255 }),
    f("operating_system", "Operating system", { maxLength: 255 }),
    f("operating_system_version", "OS version", { maxLength: 255 }),
    f("quarantine", "Quarantine", { type: "checkbox", help: t("Only quarantined interfaces are configured on this router.") }),
    f("bgp_lc", "BGP large communities", { type: "checkbox" }),
    f("rpki", "RPKI", { type: "checkbox" }),
    f("rfc1997_passthru", "RFC1997 passthru", { type: "checkbox" }),
    f("skip_md5", "Skip MD5", { type: "checkbox" }),
  ];
  const submit = async (v: EntityValues) => {
    const body = { ...v, asn: Number(v.asn) || 0, protocol: Number(v.protocol) || 0, type: Number(v.type) || 0, software: Number(v.software) || 0, api_type: Number(v.api_type) || 0, lg_access: Number(v.lg_access) || 0, vlan_id: Number(v.vlan_id) || 0, pair_id: Number(v.pair_id) || 0 };
    const r = await api<{ message: string; warning?: string }>("/api/v4/ui/routers" + (router ? `/${router.id}` : ""), { method: "POST", body });
    toastMsg(t(r.message ?? ""), r.warning ? t(r.warning) : undefined);
    qc.invalidateQueries({ queryKey: ["routers"] });
    qc.invalidateQueries({ queryKey: ["router", String(router?.id ?? "")] });
  };
  return <EntityDialog open={open} onOpenChange={(o) => !o && onClose()} title={router ? t("Edit router {name}", { name: String(router.handle) }) : t("New router")} fields={fields} initial={router ?? {}} onSubmit={submit} submitLabel={router ? t("Save") : t("Create")} />;
}

// ---------------------------------------------------------------------------
// Switches
// ---------------------------------------------------------------------------

interface SwitchOpts {
  vendors: { id: number; name: string }[];
  cabinets: { id: number; name: string }[];
  infrastructures: { id: number; name: string }[];
}

export function SwitchFormDialog({ open, onClose, sw }: { open: boolean; onClose: () => void; sw?: Record<string, unknown> | null }) {
  const qc = useQueryClient();
  const { data } = useQuery<SwitchOpts>({ queryKey: ["switch-form"], queryFn: () => get<SwitchOpts>("/api/v4/ui/switches/form"), enabled: open });
  const fields: EntityField[] = [
    f("name", "Name", { required: true, maxLength: 255 }),
    f("hostname", "Hostname", { required: true, maxLength: 255, mono: true }),
    f("cabinetid", "Rack", { type: "select", required: true, options: (data?.cabinets ?? []).map((v) => ({ value: String(v.id), label: v.name })) }),
    f("vendorid", "Vendor", { type: "select", required: true, options: (data?.vendors ?? []).map((v) => ({ value: String(v.id), label: v.name })) }),
    f("infrastructure", "Infrastructure", { type: "select", required: true, options: (data?.infrastructures ?? []).map((v) => ({ value: String(v.id), label: v.name })) }),
    f("snmppasswd", "SNMP community", { maxLength: 255, mono: true, help: t("SNMP v2c community string; leave empty to disable polling.") }),
    f("ipv4addr", "IPv4 address", { mono: true }),
    f("ipv6addr", "IPv6 address", { mono: true }),
    f("model", "Model", { maxLength: 255 }),
    f("asn", "ASN", { help: t("Optional; e.g. the switch's loopback ASN.") }),
    f("loopback_ip", "Loopback IP", { maxLength: 39, mono: true }),
    f("loopback_name", "Loopback name", { maxLength: 255 }),
    f("mgmt_mac_address", "Management MAC", { maxLength: 17, mono: true }),
    f("os", "Operating system", { maxLength: 255 }),
    f("osVersion", "OS version", { maxLength: 255 }),
    f("serialNumber", "Serial number", { maxLength: 255 }),
    f("notes", "Notes", { type: "textarea", wide: true }),
    f("active", "Active", { type: "checkbox" }),
    f("poll", "Poll via SNMP", { type: "checkbox" }),
  ];
  const submit = async (v: EntityValues) => {
    const body = { ...v, cabinetid: Number(v.cabinetid) || 0, vendorid: Number(v.vendorid) || 0, infrastructure: Number(v.infrastructure) || 0, asn: Number(v.asn) || 0 };
    const r = await api<{ message: string }>("/api/v4/ui/switches" + (sw ? `/${sw.id}` : ""), { method: "POST", body });
    toastMsg(t(r.message ?? ""));
    qc.invalidateQueries({ queryKey: ["switches"] });
  };
  return <EntityDialog open={open} onOpenChange={(o) => !o && onClose()} title={sw ? t("Edit switch {name}", { name: String(sw.name ?? "") }) : t("New switch")} fields={fields} initial={sw ?? { active: true, poll: true }} onSubmit={submit} submitLabel={sw ? t("Save") : t("Create")} />;
}

// ---------------------------------------------------------------------------
// Simple entities
// ---------------------------------------------------------------------------

/** Console server connection baud rates (ConsoleServerConnection::$SPEED). */
export const CONSOLE_SPEEDS = [300, 600, 1200, 2400, 4800, 9600, 14400, 19200, 28800, 38400, 57600, 115200, 230400];
/** Console server connection constants (ConsoleServerConnection::$PARITY / $FLOW_CONTROL / $STOP_BITS). */
export const CONSOLE_PARITY: Record<number, string> = { 1: "even", 2: "odd", 3: "none" };
export const CONSOLE_FLOW_CONTROL: Record<number, string> = { 1: "none", 2: "rts/cts", 3: "xon/xoff" };

const SIMPLE: Record<string, { title: string; create: string; fields: EntityField[] }> = {
  vlans: {
    title: "VLAN", create: "New VLAN",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("number", "Tag", { required: true, help: t("802.1Q tag (1-4096).") }),
      f("config_name", "Config name", { required: true, maxLength: 32, mono: true, help: t("Letters, numbers, dashes and underscores; used in router configurations.") }),
      f("infrastructureid", "Infrastructure", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/infrastructures", optionLabel: "name" }),
      f("private", "Private VLAN", { type: "checkbox" }),
      f("peering_matrix", "Peering matrix", { type: "checkbox" }),
      f("peering_manager", "Peering manager", { type: "checkbox" }),
      f("export_to_ixf", "Export to IX-F", { type: "checkbox" }),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  locations: {
    title: "Facility", create: "New facility",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("shortname", "Short name", { required: true, maxLength: 255 }),
      f("tag", "Tag", { required: true, maxLength: 255 }),
      f("city", "City", { required: true, maxLength: 50 }),
      f("country", "Country", { required: true, maxLength: 2, placeholder: "IE", help: t("ISO 3166-1 alpha-2 code.") }),
      f("address", "Address", { maxLength: 255, wide: true }),
      f("nocphone", "NOC phone", { maxLength: 25 }),
      f("nocemail", "NOC email", { maxLength: 255 }),
      f("nocfax", "NOC fax", { maxLength: 25 }),
      f("officephone", "Office phone", { maxLength: 25 }),
      f("officeemail", "Office email", { maxLength: 255 }),
      f("officefax", "Office fax", { maxLength: 25 }),
      f("pdb_facility_id", "PeeringDB facility ID"),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  cabinets: {
    title: "Rack", create: "New rack",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("locationid", "Facility", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/locations", optionLabel: "name" }),
      f("colocation", "Colocation", { required: true, maxLength: 255, help: t("Colocation provider / reference.") }),
      f("height", "Height (U)"),
      f("u_counts_from", "U count from", { type: "select", required: true, options: [{ value: "1", label: t("Top") }, { value: "2", label: t("Bottom") }] }),
      f("type", "Type", { maxLength: 255 }),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  vendors: {
    title: "Vendor", create: "New vendor",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("shortname", "Short name", { required: true, maxLength: 255 }),
      f("nagios_name", "Nagios name", { maxLength: 255 }),
      f("bundle_name", "Bundle name", { maxLength: 255 }),
    ],
  },
  infrastructures: {
    title: "Infrastructure", create: "New infrastructure",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("shortname", "Short name", { required: true, maxLength: 255 }),
      f("country", "Country", { required: true, maxLength: 2, placeholder: "IE" }),
      f("isPrimary", "Primary peering LAN", { type: "checkbox" }),
      f("exclude_from_ixf_export", "Exclude from IX-F export", { type: "checkbox" }),
      f("peeringdb_ix_id", "PeeringDB IX ID"),
      f("ixf_ix_id", "IX-F IX ID"),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  "contact-groups": {
    title: "Contact group", create: "New contact group",
    fields: [
      f("name", "Name", { required: true, maxLength: 20 }),
      f("description", "Description", { required: true, maxLength: 255 }),
      f("type", "Type", { type: "select", required: true, options: [{ value: "ROLE", label: t("Role") }] }),
      f("limited_to", "Limited to", { help: t("Maximum number of contacts per member for this group (0 = unlimited).") }),
      f("active", "Active", { type: "checkbox" }),
    ],
  },
  "customer-tags": {
    title: "Customer tag", create: "New customer tag",
    fields: [
      f("tag", "Tag", { required: true, maxLength: 255, mono: true, help: t("Unique internal identifier, e.g. AS112 or RS-CLIENT.") }),
      f("display_as", "Display as", { required: true, maxLength: 255 }),
      f("description", "Description", { type: "textarea", wide: true }),
      f("internal_only", "Internal only", { type: "checkbox", help: t("Hide this tag from member users.") }),
    ],
  },
  "network-info": {
    title: "Network info", create: "New network info",
    fields: [
      f("vlanid", "VLAN", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/vlans", optionLabel: "name" }),
      f("protocol", "Protocol", { type: "select", required: true, options: [{ value: "4", label: "IPv4" }, { value: "6", label: "IPv6" }] }),
      f("network", "Network", { required: true, mono: true, placeholder: "192.0.2.0" }),
      f("masklen", "Mask length", { required: true, help: t("IPv4: 16-29, IPv6: 32-64.") }),
      f("rs1address", "Route server 1 address", { maxLength: 40, mono: true }),
      f("rs2address", "Route server 2 address", { maxLength: 40, mono: true }),
      f("dnsfile", "DNS file", { maxLength: 255 }),
    ],
  },
  "irrdb-configs": {
    title: "IRRDB source", create: "New IRRDB source",
    fields: [
      f("host", "Host", { required: true, maxLength: 255, mono: true, placeholder: "whois.radb.net" }),
      f("source", "Source", { required: true, maxLength: 255, placeholder: "RIPE" }),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  "console-servers": {
    title: "Console server", create: "New console server",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("hostname", "Hostname", { required: true, maxLength: 255, mono: true, help: t("FQDN or IP address of the console server.") }),
      f("cabinet_id", "Rack", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/cabinets", optionLabel: "name" }),
      f("vendor_id", "Vendor", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/vendors", optionLabel: "name" }),
      f("model", "Model", { maxLength: 255 }),
      f("serialNumber", "Serial number", { maxLength: 255 }),
      f("active", "Active", { type: "checkbox" }),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  "console-server-connections": {
    title: "Console server connection", create: "New console server connection",
    fields: [
      f("console_server_id", "Console server", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/console-servers", optionLabel: "name" }),
      f("custid", "Customer", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/customers", optionLabel: "name" }),
      f("description", "Description", { required: true, maxLength: 255 }),
      f("port", "Port", { required: true, maxLength: 255, mono: true }),
      f("speed", "Speed (baud)", { type: "select", options: CONSOLE_SPEEDS.map((x) => ({ value: String(x), label: String(x) })) }),
      f("parity", "Parity", { type: "select", options: [{ value: "1", label: "even" }, { value: "2", label: "odd" }, { value: "3", label: "none" }] }),
      f("stopbits", "Stop bits", { type: "select", options: [{ value: "1", label: "1" }, { value: "2", label: "2" }] }),
      f("flowcontrol", "Flow control", { type: "select", options: [{ value: "1", label: "none" }, { value: "2", label: "rts/cts" }, { value: "3", label: "xon/xoff" }] }),
      f("autobaud", "Autobaud", { type: "checkbox", help: t("Speed, parity, stop bits and flow control are ignored when autobaud is on.") }),
      f("notes", "Notes", { type: "textarea", wide: true }),
    ],
  },
  "cust-kit": {
    title: "Colocated equipment", create: "New colocated equipment",
    fields: [
      f("name", "Name", { required: true, maxLength: 255 }),
      f("custid", "Customer", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/customers", optionLabel: "name" }),
      f("cabinetid", "Rack", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/options/cabinets", optionLabel: "name" }),
      f("descr", "Description", { maxLength: 255 }),
    ],
  },
};


export function SimpleEntityDialog({ entity, open, onClose, row, extraInitial, onSaved }: { entity: string; open: boolean; onClose: () => void; row?: Record<string, unknown> | null; extraInitial?: Record<string, unknown>; onSaved?: (id: number) => void }) {
  const qc = useQueryClient();
  const spec = SIMPLE[entity];
  const submit = async (v: EntityValues) => {
    const numeric = ["number", "infrastructureid", "locationid", "height", "u_counts_from", "pdb_facility_id", "peeringdb_ix_id", "ixf_ix_id", "vlanid", "protocol", "masklen", "limited_to", "custid", "cabinetid", "cabinet_id", "vendor_id", "console_server_id", "speed", "parity", "stopbits", "flowcontrol"];
    const body: Record<string, unknown> = { ...v };
    for (const k of numeric) if (k in body) body[k] = body[k] === "" || body[k] === undefined ? null : Number(body[k]);
    const r = await api<{ message: string; id?: number }>(`/api/v4/ui/${entity}` + (row ? `/${row.id}` : ""), { method: "POST", body });
    toastMsg(t(r.message ?? ""));
    qc.invalidateQueries({ queryKey: [`/api/v4/ui/${entity}`] });
    qc.invalidateQueries({ queryKey: ["entity-options"] });
    qc.invalidateQueries({ queryKey: ["/api/v4/ui/console-servers"] });
    qc.invalidateQueries({ queryKey: ["/api/v4/ui/console-server-connections"] });
    if (r.id) onSaved?.(r.id);
  };
  if (!spec) return null;
  return (
    <EntityDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={row ? t("Edit {what}", { what: spec.title }) : spec.create}
      fields={spec.fields}
      initial={row ? { ...row, ...extraInitial } : { u_counts_from: entity === "cabinets" ? "1" : undefined, active: entity === "console-servers" ? true : undefined, ...extraInitial }}
      onSubmit={submit}
      submitLabel={row ? t("Save") : t("Create")}
    />
  );
}

export const SIMPLE_ENTITIES = SIMPLE;

function toastMsg(message?: string, warning?: string) {
  if (message) toast.success(message);
  if (warning) toast.warning(warning);
}
