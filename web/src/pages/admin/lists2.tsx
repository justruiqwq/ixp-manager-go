import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pause, Play, RefreshCw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { formatDate, formatSpeed, PI_STATUS } from "@/lib/format";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// Standalone list pages: physical interfaces, VLAN interfaces, sFlow receivers,
// router status and the customer logo gallery.

function useFilter<T>(rows: T[] | undefined, fields: (r: T) => (string | number | null | undefined)[]) {
  const [q, setQ] = useState("");
  const filtered = (rows ?? []).filter((r) => !q || fields(r).some((f) => f !== null && f !== undefined && String(f).toLowerCase().includes(q.toLowerCase())));
  return { q, setQ, filtered };
}

export function PhysicalInterfacesPage() {
  const { data, isLoading } = useQuery<any[]>({ queryKey: ["physical-interfaces"] , queryFn: () => get<any[]>("/api/v4/ui/physical-interfaces") });
  const { q, setQ, filtered } = useFilter(data, (r: any) => [r.customer, r.shortname, r.switch_name, r.switch_port, r.vi_name]);
  const cols = [
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }: any) => row.original.custid ? <Link className="font-medium hover:underline" to={`/admin/customers/${row.original.custid}`}>{row.original.customer}</Link> : "—" },
    { accessorKey: "vi_name", header: t("Virtual interface"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/interfaces/${row.original.virtualinterfaceid}`}>{row.original.vi_name || `VI #${row.original.virtualinterfaceid}`}</Link> },
    { accessorKey: "switch_name", header: t("Switch"), cell: ({ row }: any) => <span>{row.original.switch_name}{row.original.switch_port ? <span className="font-mono text-xs text-muted-foreground"> :: {row.original.switch_port}</span> : null}</span> },
    { accessorKey: "status", header: t("Status"), cell: ({ row }: any) => { const st = PI_STATUS[row.original.status]; return <StatusBadge tone={st?.tone ?? "secondary"}>{st ? t(st.label) : String(row.original.status)}</StatusBadge>; } },
    { accessorKey: "speed", header: t("Speed"), cell: ({ row }: any) => formatSpeed(row.original.rate_limit ?? row.original.speed) },
    { accessorKey: "duplex", header: t("Duplex") },
    { accessorKey: "rate_limit", header: t("Rate limit"), cell: ({ row }: any) => row.original.rate_limit ? formatSpeed(row.original.rate_limit) : "—" },
  ];
  return (
    <>
      <PageHeader title={t("Physical interfaces")} description={t("Every switch port assigned to a virtual interface.")} />
      <DataTable columns={cols as any} data={filtered} empty={<EmptyState title={isLoading ? t("Loading…") : t("No physical interfaces")} />} toolbar={<SearchInput value={q} onChange={setQ} />} pageSize={50} />
    </>
  );
}

export function VlanInterfacesPage() {
  const { data, isLoading } = useQuery<any[]>({ queryKey: ["vlan-interfaces-all"], queryFn: () => get<any[]>("/api/v4/ui/vlan-interfaces") });
  const { q, setQ, filtered } = useFilter(data, (r: any) => [r.customer, r.shortname, r.vlan_name, r.ipv4, r.ipv6, r.ipv4hostname, r.ipv6hostname]);
  const cols = [
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/admin/customers/${row.original.custid}`}>{row.original.customer}</Link> },
    { accessorKey: "vi_name", header: t("Virtual interface"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/interfaces/${row.original.virtualinterfaceid}`}>{row.original.vi_name || `VI #${row.original.virtualinterfaceid}`}</Link> },
    { accessorKey: "vlan_name", header: t("VLAN"), cell: ({ row }: any) => `${row.original.vlan_name} (${row.original.vlan_number})` },
    { accessorKey: "ipv4", header: "IPv4", cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.ipv4enabled ? row.original.ipv4 || "(no address)" : "—"}</span> },
    { accessorKey: "ipv6", header: "IPv6", cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.ipv6enabled ? row.original.ipv6 || "(no address)" : "—"}</span> },
    { accessorKey: "rsclient", header: t("RS client"), cell: ({ row }: any) => <StatusBadge tone={row.original.rsclient ? "success" : "secondary"}>{row.original.rsclient ? t("Yes") : t("No")}</StatusBadge> },
    { accessorKey: "irrdbfilter", header: t("IRRDB filtered"), cell: ({ row }: any) => <StatusBadge tone={row.original.irrdbfilter ? "success" : "secondary"}>{row.original.irrdbfilter ? t("Yes") : t("No")}</StatusBadge> },
    { accessorKey: "macs", header: t("MACs") },
    { accessorKey: "busyhost", header: t("Busy host"), cell: ({ row }: any) => row.original.busyhost ? t("Yes") : "—" },
  ];
  return (
    <>
      <PageHeader title={t("VLAN interfaces")} description={t("Every VLAN interface (IP assignment) across all customers and VLANs.")} />
      <DataTable columns={cols as any} data={filtered} empty={<EmptyState title={isLoading ? t("Loading…") : t("No VLAN interfaces")} />} toolbar={<SearchInput value={q} onChange={setQ} />} pageSize={50} />
    </>
  );
}

export function SflowReceiversPage() {
  const qc = useQueryClient();
  const { user } = useSession();
  const isSuper = (user?.privs ?? 0) >= 3;
  const { data, isLoading } = useQuery<any[]>({ queryKey: ["sflow-receivers"], queryFn: () => get<any[]>("/api/v4/ui/sflow-receivers") });
  const { q, setQ, filtered } = useFilter(data, (r: any) => [r.customer, r.dst_ip]);
  const del = async (id: number) => {
    if (!confirm(t("Delete this {what}?", { what: t("sFlow receiver") }))) return;
    try { const r = await post<{ message: string }>(`/api/v4/ui/sflow-receivers/${id}/delete`); toast.success(t(r.message ?? "Deleted")); qc.invalidateQueries({ queryKey: ["sflow-receivers"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const cols = [
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }: any) => row.original.customer || "—" },
    { accessorKey: "virtual_interface_id", header: t("Virtual interface"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/interfaces/${row.original.virtual_interface_id}`}>VI #{row.original.virtual_interface_id}</Link> },
    { accessorKey: "dst_ip", header: t("Destination IP"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.dst_ip}</span> },
    { accessorKey: "dst_port", header: t("Port") },
    ...(isSuper ? [{ id: "actions", header: "", cell: ({ row }: any) => <div className="flex justify-end"><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(row.original.id)}><Trash2 /></Button></div> }] : []),
  ];
  return (
    <>
      <PageHeader title={t("sFlow receivers")} description={t("sFlow receivers collecting samples from member virtual interfaces.")} />
      <DataTable columns={cols as any} data={filtered} empty={<EmptyState title={isLoading ? t("Loading…") : t("No sFlow receivers")} />} toolbar={<SearchInput value={q} onChange={setQ} />} />
    </>
  );
}

export function RouterStatusPage() {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<any[]>({ queryKey: ["routers", "all"], queryFn: () => get<any[]>("/api/v4/ui/routers"), refetchInterval: 60000 });
  const act = async (path: string, ok: string) => {
    try { await post(`/admin/api/v4/router/${path}`); toast.success(t(ok)); qc.invalidateQueries({ queryKey: ["routers"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const cols = [
    { accessorKey: "name", header: t("Router"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/admin/routers/${row.original.id}`}>{row.original.name}</Link> },
    { accessorKey: "handle", header: t("Handle"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.handle}</span> },
    { accessorKey: "type_text", header: t("Type") },
    { accessorKey: "protocol_text", header: t("Protocol") },
    { accessorKey: "api_type_text", header: t("API"), cell: ({ row }: any) => row.original.api_type ? row.original.api_type_text ?? row.original.api_type : "—" },
    { accessorKey: "quarantine", header: t("Quarantine"), cell: ({ row }: any) => <StatusBadge tone={row.original.quarantine ? "warning" : "secondary"}>{row.original.quarantine ? t("Yes") : t("No")}</StatusBadge> },
    { accessorKey: "last_updated", header: t("Last updated"), cell: ({ row }: any) => row.original.last_updated ? <span title={row.original.last_updated}>{formatDate(row.original.last_updated, true)}</span> : <span className="text-muted-foreground">{t("never")}</span> },
    { accessorKey: "last_update_started", header: t("Update started"), cell: ({ row }: any) => row.original.last_update_started ? formatDate(row.original.last_update_started, true) : "—" },
    { accessorKey: "pause_updates", header: t("Updates"), cell: ({ row }: any) => <StatusBadge tone={row.original.pause_updates ? "warning" : "success"}>{row.original.pause_updates ? t("Paused") : t("Active")}</StatusBadge> },
    { id: "actions", header: "", cell: ({ row }: any) => (
      <div className="flex justify-end gap-1">
        {row.original.pause_updates ? <Button variant="ghost" size="icon-sm" title={t("Resume updates")} onClick={() => act(`resume/${row.original.handle}`, "Updates resumed")}><Play /></Button> : <Button variant="ghost" size="icon-sm" title={t("Pause updates")} onClick={() => act(`pause/${row.original.handle}`, "Updates paused")}><Pause /></Button>}
        <Button variant="ghost" size="icon-sm" title={t("Reset update timestamps")} onClick={() => act(`reset-update-timestamps/${row.original.handle}`, "Update timestamps reset")}><RefreshCw /></Button>
      </div>
    ) },
  ];
  return (
    <>
      <PageHeader title={t("Router status")} description={t("When each router last fetched its configuration, and update controls.")} />
      <DataTable columns={cols as any} data={data ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No routers")} />} />
    </>
  );
}

export function LogosPage() {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<any[]>({ queryKey: ["logos"], queryFn: () => get<any[]>("/api/v4/ui/logos") });
  const del = async (id: number, name: string) => {
    if (!confirm(t("Delete this {what}?", { what: t("logo") + ` (${name})` }))) return;
    try { const r = await post<{ message: string }>(`/api/v4/ui/logos/${id}/delete`); toast.success(t(r.message ?? "Logo deleted.")); qc.invalidateQueries({ queryKey: ["logos"] }); qc.invalidateQueries({ queryKey: ["customer-logo"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const cols = [
    { accessorKey: "original_name", header: t("Logo"), cell: ({ row }: any) => <div className="flex items-center gap-3"><img src={row.original.url} alt={row.original.customer_name} className="h-12 rounded border bg-white p-1" /><div><div className="font-medium">{row.original.customer_name}</div><div className="text-xs text-muted-foreground">{row.original.original_name} · {row.original.width}×{row.original.height} · {t("by {who}", { who: row.original.uploaded_by })}</div></div></div> },
    { accessorKey: "customer_name", header: t("Customer"), cell: ({ row }: any) => row.original.customer_id ? <Link className="hover:underline" to={`/admin/customers/${row.original.customer_id}`}>{row.original.shortname}</Link> : "—" },
    { accessorKey: "created_at", header: t("Uploaded"), cell: ({ row }: any) => formatDate(row.original.created_at) },
    { id: "actions", header: "", cell: ({ row }: any) => <div className="flex justify-end"><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(row.original.id, row.original.customer_name)}><Trash2 /></Button></div> },
  ];
  return (
    <>
      <PageHeader title={t("Member logos")} description={t("Logos uploaded through the customer overview; upload or replace one from a customer's page.")} />
      <DataTable columns={cols as any} data={data ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No logos uploaded")} />} />
    </>
  );
}
