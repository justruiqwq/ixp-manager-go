import { useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { get } from "@/lib/api";
import type { UserListRow, RouterRow, SwitchRow, VlanRow } from "@/lib/types";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { PageHeader, DataTable, SearchInput, StatusBadge, EmptyState } from "@/components/app/page";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { formatDate, formatRelative, ROUTER_TYPE, PRIVS_SHORT, formatMac } from "@/lib/format";
import { t } from "@/i18n";
import { EntityDialog, NewButton, RowActions, deleteEntity } from "@/components/app/entity-dialog";
import { RouterFormDialog, SwitchFormDialog, SimpleEntityDialog } from "@/pages/admin/infra-forms";

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

export function UsersPage() {
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const { data } = useQuery<UserListRow[]>({ queryKey: ["users"], queryFn: () => get<UserListRow[]>("/api/v4/ui/users") });
  const rows = useMemo(() => (data ?? []).filter((u) => !q || [u.username, u.email, u.name, u.customers].some((f) => f?.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const columns: ColumnDef<UserListRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}{row.original.disabled ? <span className="ml-2 text-xs text-destructive">{t("disabled")}</span> : null}</span> },
    { accessorKey: "username", header: t("Username"), cell: ({ row }) => <span className="font-mono text-xs">{row.original.username}</span> },
    { accessorKey: "email", header: t("Email") },
    { accessorKey: "customers", header: t("Customers"), cell: ({ getValue }) => <span className="text-sm text-muted-foreground">{(getValue() as string).split("\n").join(", ")}</span> },
    { accessorKey: "privs", header: t("Privs"), cell: ({ getValue }) => {
      const map: Record<string, number> = { CU: 1, CA: 2, SU: 3 };
      return <span className="flex gap-1">{(getValue() as string).split("\n").map((p, i) => <StatusBadge key={i} tone={p === "SU" ? "destructive" : p === "CA" ? "default" : "secondary"}>{PRIVS_SHORT[map[p] ?? 0]}</StatusBadge>)}</span>;
    } },
  ];
  return (
    <>
      <PageHeader title={t("Users")} description={t("User accounts and their privileges.")} />
      <DataTable columns={columns} data={rows} onRowClick={() => undefined} empty={<EmptyState title={t("No users")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by name, username, email or customer…")} />} />
    </>
  );
}

// ---------------------------------------------------------------------------
// Routers
// ---------------------------------------------------------------------------

export function RoutersPage() {
  const qc = useQueryClient();
  const [dialog, setDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const refresh = () => qc.invalidateQueries({ queryKey: ["routers"] });
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [type, setType] = useState("all");
  const { data } = useQuery<RouterRow[]>({ queryKey: ["routers"], queryFn: () => get<RouterRow[]>("/api/v4/ui/routers") });
  const rows = useMemo(() => (data ?? []).filter((r) => (type === "all" || String(r.type) === type) && (!q || [r.handle, r.name, r.peering_ip].some((f) => f?.toLowerCase().includes(q.toLowerCase())))), [data, q, type]);
  const columns: ColumnDef<RouterRow, unknown>[] = [
    { accessorKey: "handle", header: t("Handle"), cell: ({ row }) => <Link to={`/admin/routers/${row.original.id}`} className="font-medium hover:underline">{row.original.handle}</Link> },
    { accessorKey: "type_text", header: t("Type") },
    { accessorKey: "protocol_text", header: t("Protocol") },
    { accessorKey: "vlan_name", header: t("VLAN"), cell: ({ row }) => `${row.original.vlan_name} (${row.original.vlan_tag})` },
    { accessorKey: "peering_ip", header: t("Peering IP"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "asn", header: t("ASN") },
    { accessorKey: "software_text", header: t("Software") },
    { accessorKey: "quarantine", header: t("Quarantine"), cell: ({ row }) => (row.original.quarantine ? <StatusBadge tone="warning">{t("Yes")}</StatusBadge> : <span className="text-muted-foreground">{t("No")}</span>) },
    { accessorKey: "pause_updates", header: t("Updates"), cell: ({ row }) => row.original.pause_updates ? <StatusBadge tone="secondary">{t("Paused")}</StatusBadge> : row.original.updating ? <StatusBadge tone="default">{t("In progress")}</StatusBadge> : <span className="text-muted-foreground">{t("Active")}</span> },
    { accessorKey: "last_updated", header: t("Last updated"), cell: ({ row }) => <span className="text-muted-foreground" title={row.original.last_updated ?? ""}>{formatRelative(row.original.last_updated)}</span> },
  ];
  return (
    <>
      <PageHeader title={t("Routers")} description={t("Route servers, route collectors and AS112 services.")} actions={<NewButton label={t("New router")} onClick={() => setDialog("new")} />} />
      <DataTable columns={[...columns, { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onEdit={() => setDialog(row.original as unknown as Record<string, unknown>)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/routers/${row.original.id}/delete`, t("router"))) refresh(); }} /> }]} data={rows} onRowClick={(r) => navigate(`/admin/routers/${r.id}`)} empty={<EmptyState title={t("No routers")} />} toolbar={
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput value={q} onChange={setQ} placeholder={t("Filter by handle, name or IP…")} />
          <Select value={type} onValueChange={setType}><SelectTrigger className="h-8 w-44"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("All types")}</SelectItem>{Object.entries(ROUTER_TYPE).map(([k, v]) => <SelectItem key={k} value={k}>{t(v)}</SelectItem>)}</SelectContent></Select>
        </div>
      } />
      <RouterFormDialog open={dialog !== null} router={dialog === "new" ? null : dialog} onClose={() => setDialog(null)} />
    </>
  );
}

// ---------------------------------------------------------------------------
// Switches
// ---------------------------------------------------------------------------

export function SwitchesPage() {
  const qc = useQueryClient();
  const [dialog, setDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const [q, setQ] = useState("");
  const [infra, setInfra] = useState("all");
  const { data } = useQuery<SwitchRow[]>({ queryKey: ["switches", infra], queryFn: () => get<SwitchRow[]>("/api/v4/ui/switches", { infrastructure: infra === "all" ? undefined : infra }) });
  const rows = useMemo(() => (data ?? []).filter((s) => !q || [s.name, s.hostname, s.vendor_name, s.location_name, s.ipv4addr ?? ""].some((f) => f?.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const columns: ColumnDef<SwitchRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}{!row.original.active ? <span className="ml-2 text-xs text-muted-foreground">{t("inactive")}</span> : null}</span> },
    { accessorKey: "hostname", header: t("Hostname"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "ipv4addr", header: t("IPv4"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "vendor_name", header: t("Vendor") },
    { accessorKey: "model", header: t("Model") },
    { accessorKey: "osVersion", header: t("OS") },
    { accessorKey: "location_name", header: t("Facility") },
    { accessorKey: "cabinet_name", header: t("Rack") },
    { accessorKey: "infrastructure_name", header: t("Infrastructure") },
    { accessorKey: "active_ports", header: t("Ports"), cell: ({ row }) => `${row.original.active_ports} / ${row.original.ports}` },
    { accessorKey: "lastPolled", header: t("SNMP"), cell: ({ row }) => !row.original.poll ? <span className="text-muted-foreground">{t("off")}</span> : !row.original.lastPolled ? <StatusBadge tone="destructive">{t("never polled")}</StatusBadge> : <span className="text-muted-foreground" title={row.original.lastPolled}>{formatRelative(row.original.lastPolled)}</span> },
  ];
  return (
    <>
      <PageHeader title={t("Switches")} description={t("Peering LAN switches and their SNMP polling state.")} actions={<NewButton label={t("New switch")} onClick={() => setDialog("new")} />} />
      <DataTable columns={[...columns, { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onEdit={() => setDialog(row.original as unknown as Record<string, unknown>)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/switches/${row.original.id}/delete`, t("switch"))) qc.invalidateQueries({ queryKey: ["switches"] }); }} /> }]} data={rows} empty={<EmptyState title={t("No switches")} />} toolbar={
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput value={q} onChange={setQ} placeholder={t("Filter by name, hostname, vendor…")} />
          <Select value={infra} onValueChange={setInfra}><SelectTrigger className="h-8 w-48"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("All infrastructures")}</SelectItem></SelectContent></Select>
        </div>
      } />
      <SwitchFormDialog open={dialog !== null} sw={dialog === "new" ? null : dialog} onClose={() => setDialog(null)} />
    </>
  );
}

// ---------------------------------------------------------------------------
// VLANs
// ---------------------------------------------------------------------------

export function VlansPage() {
  const qc = useQueryClient();
  const [dialog, setDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const [q, setQ] = useState("");
  const [searchParams, setSearchParams] = useSearchParams();
  const scope = searchParams.get("private") === "1" ? "private" : "all";
  const { data } = useQuery<VlanRow[]>({ queryKey: ["vlans"], queryFn: () => get<VlanRow[]>("/api/v4/ui/vlans") });
  const rows = useMemo(() => (data ?? []).filter((v) => (scope === "private" ? v.private : true) && (!q || [v.name, v.config_name ?? "", String(v.number)].some((f) => f.toLowerCase().includes(q.toLowerCase())))), [data, q, scope]);
  const columns: ColumnDef<VlanRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}{row.original.private ? <StatusBadge tone="secondary" className="ml-2">{t("private")}</StatusBadge> : null}{!row.original.export_to_ixf ? <StatusBadge tone="outline" className="ml-2">{t("not exported")}</StatusBadge> : null}</span> },
    { accessorKey: "number", header: t("Tag") },
    { accessorKey: "config_name", header: t("Config name") },
    { accessorKey: "infrastructure_name", header: t("Infrastructure") },
    { accessorKey: "interfaces", header: t("Interfaces") },
    { accessorKey: "ipv4_used", header: t("IPv4 in use") },
    { accessorKey: "ipv6_used", header: t("IPv6 in use") },
    { accessorKey: "peering_matrix", header: t("Peering matrix"), cell: ({ row }) => (row.original.peering_matrix ? t("Yes") : t("No")) },
    { accessorKey: "peering_manager", header: t("Peering manager"), cell: ({ row }) => (row.original.peering_manager ? t("Yes") : t("No")) },
  ];
  return (
    <>
      <PageHeader title={scope === "private" ? t("Private VLANs") : t("VLANs")} description={t("Peering and private VLANs.")} actions={<><ToggleGroup type="single" value={scope} onValueChange={(v) => { if (v) { const u = new URLSearchParams(searchParams); if (v === "private") u.set("private", "1"); else u.delete("private"); setSearchParams(u, { replace: true }); } }} variant="outline" size="sm"><ToggleGroupItem value="all">{t("All VLANs")}</ToggleGroupItem><ToggleGroupItem value="private">{t("Private VLANs")}</ToggleGroupItem></ToggleGroup><NewButton label={t("New VLAN")} onClick={() => setDialog("new")} /></>} />
      <DataTable columns={[...columns, { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onEdit={() => setDialog(row.original as unknown as Record<string, unknown>)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/vlans/${row.original.id}/delete`, t("VLAN"))) qc.invalidateQueries({ queryKey: ["vlans"] }); }} /> }]} data={rows} empty={<EmptyState title={t("No VLANs")} />} toolbar={<SearchInput value={q} onChange={setQ} />} />
      <SimpleEntityDialog entity="vlans" open={dialog !== null} row={dialog === "new" ? null : dialog} onClose={() => { setDialog(null); qc.invalidateQueries({ queryKey: ["vlans"] }); }} />
    </>
  );
}
