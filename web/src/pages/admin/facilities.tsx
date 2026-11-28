import { useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Pencil, Plus, Trash2 } from "lucide-react";
import { get } from "@/lib/api";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge, CardSection, DetailList } from "@/components/app/page";
import { Skeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useSession } from "@/context/session";
import { formatDate } from "@/lib/format";
import { t } from "@/i18n";
import { deleteEntity } from "@/components/app/entity-dialog";
import { SimpleListPage } from "@/pages/admin/simple";
import { SimpleEntityDialog, CONSOLE_PARITY, CONSOLE_FLOW_CONTROL } from "@/pages/admin/infra-forms";

// Console servers, console server connections and colocated customer equipment
// (upstream ConsoleServerController, ConsoleServerConnectionController, CustKitController).

export interface ConsoleServer { id: number; name: string; hostname: string; model: string | null; serialNumber: string | null; active: boolean; notes: string | null; vendor_id: number | null; vendor: string; cabinet_id: number | null; cabinet: string; location_id: number | null; facility: string; num_connections: number; created_at: string | null }
export interface ConsoleServerConnection { id: number; custid: number | null; customer: string; console_server_id: number | null; console_server: string; description: string | null; port: string | null; speed: number | null; parity: number | null; stopbits: number | null; flowcontrol: number | null; autobaud: boolean; notes: string | null }

const CONN_ENDPOINT = "/api/v4/ui/console-server-connections";
const SERVERS_ENDPOINT = "/api/v4/ui/console-servers";

function ActiveCell({ v }: { v: boolean }) {
  return v ? <StatusBadge tone="success">{t("Yes")}</StatusBadge> : <StatusBadge tone="secondary">{t("No")}</StatusBadge>;
}

export const ConsoleServersPage = () => (
  <SimpleListPage
    title={t("Console servers")} description={t("Out-of-band console servers and their connections to member equipment.")}
    endpoint={SERVERS_ENDPOINT} entity="console-servers" createLabel={t("New console server")}
    filterFields={(r: ConsoleServer) => [r.name, r.hostname, r.vendor, r.cabinet, r.facility, r.model, r.serialNumber]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/admin/console-servers/${row.original.id}`}>{row.original.name}</Link> },
      { accessorKey: "facility", header: t("Facility") },
      { accessorKey: "cabinet", header: t("Rack") },
      { accessorKey: "vendor", header: t("Vendor") },
      { accessorKey: "model", header: t("Model") },
      { accessorKey: "num_connections", header: t("Connections"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/console-servers/${row.original.id}`}>{row.original.num_connections}</Link> },
      { accessorKey: "active", header: t("Active"), cell: ({ row }: any) => <ActiveCell v={row.original.active} /> },
    ]}
  />
);

/** Connections list with add / edit / delete. `cs` pins the dialog to one console server. */
export function ConnectionsTable({ rows, cs, showServer, onChanged, isLoading }: { rows: ConsoleServerConnection[]; cs?: number; showServer?: boolean; onChanged: () => void; isLoading?: boolean }) {
  const { user } = useSession();
  const [dialog, setDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const del = async (c: ConsoleServerConnection) => {
    if (await deleteEntity(`${CONN_ENDPOINT}/${c.id}/delete`, t("console server connection"))) onChanged();
  };
  const cols = [
    ...(showServer ? [{ id: "server", header: t("Console server"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/console-servers/${row.original.console_server_id}`}>{row.original.console_server}</Link> }] : []),
    { id: "customer", header: t("Customer"), cell: ({ row }: any) => row.original.custid ? <Link className="hover:underline" to={`/admin/customers/${row.original.custid}`}>{row.original.customer}</Link> : <span className="text-muted-foreground">—</span> },
    { accessorKey: "description", header: t("Description"), cell: ({ row }: any) => <span className="font-medium">{row.original.description}</span> },
    { accessorKey: "port", header: t("Port"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.port}</span> },
    { id: "serial", header: t("Serial settings"), cell: ({ row }: any) => { const c: ConsoleServerConnection = row.original; return c.autobaud ? <StatusBadge tone="secondary">{t("Autobaud")}</StatusBadge> : <span className="font-mono text-xs">{c.speed ?? "—"} {CONSOLE_PARITY[c.parity ?? 0] ?? "—"} {c.stopbits ?? "—"} {CONSOLE_FLOW_CONTROL[c.flowcontrol ?? 0] ?? "—"}</span>; } },
    { id: "notes", header: t("Notes"), cell: ({ row }: any) => <span className="text-xs text-muted-foreground">{row.original.notes}</span> },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }: any) => (
      <div className="flex justify-end gap-1">
        <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setDialog(row.original as Record<string, unknown>)}><Pencil /></Button>
        <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(row.original)}><Trash2 /></Button>
      </div>
    ) },
  ];
  return (
    <CardSection title={t("Console server connections")} actions={(user?.privs ?? 0) >= 2 ? <Button size="sm" variant="outline" onClick={() => setDialog("new")}><Plus />{t("New console server connection")}</Button> : undefined}>
      {isLoading ? <Skeleton className="h-40 w-full" /> : rows.length === 0 ? <EmptyState title={t("No console server connections")} /> : <DataTable columns={cols as any} data={rows} />}
      <SimpleEntityDialog entity="console-server-connections" open={dialog !== null} row={dialog === "new" ? null : dialog} extraInitial={cs ? { console_server_id: String(cs) } : undefined} onClose={() => { setDialog(null); onChanged(); }} />
    </CardSection>
  );
}

export const ConsoleServerConnectionsPage = () => {
  const qc = useQueryClient();
  const [cs, setCs] = useState("");
  const [q, setQ] = useState("");
  const servers = useQuery<ConsoleServer[]>({ queryKey: [SERVERS_ENDPOINT], queryFn: () => get<ConsoleServer[]>(SERVERS_ENDPOINT) });
  const { data, isLoading } = useQuery<ConsoleServerConnection[]>({ queryKey: [CONN_ENDPOINT, cs], queryFn: () => get<ConsoleServerConnection[]>(CONN_ENDPOINT + (cs ? `?cs=${cs}` : "")) });
  const rows = useMemo(() => (data ?? []).filter((c) => !q || [c.console_server, c.customer, c.description, c.port, c.notes].some((x) => x?.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const refresh = () => { qc.invalidateQueries({ queryKey: [CONN_ENDPOINT] }); qc.invalidateQueries({ queryKey: [SERVERS_ENDPOINT] }); };
  return (
    <>
      <PageHeader title={t("Console server connections")} description={t("Console ports on your console servers that are cross-connected to member equipment.")} />
      <div className="flex flex-wrap items-center gap-3">
        <SearchInput value={q} onChange={setQ} placeholder={t("Filter by server, customer, description or port…")} />
        <div className="w-72">
          <Select value={cs || "__all__"} onValueChange={(v) => setCs(v === "__all__" ? "" : v)}>
            <SelectTrigger aria-label={t("Console server")} className="bg-background"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{t("All console servers")}</SelectItem>
              {(servers.data ?? []).map((s) => <SelectItem key={s.id} value={String(s.id)}>{s.name}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
      </div>
      <div className="mt-4">
        <ConnectionsTable rows={rows} cs={cs ? Number(cs) : undefined} showServer onChanged={refresh} isLoading={isLoading} />
      </div>
    </>
  );
};

export function ConsoleServerDetailPage() {
  const { id } = useParams();
  const qc = useQueryClient();
  const [edit, setEdit] = useState(false);
  const servers = useQuery<ConsoleServer[]>({ queryKey: [SERVERS_ENDPOINT], queryFn: () => get<ConsoleServer[]>(SERVERS_ENDPOINT) });
  const cs = (servers.data ?? []).find((s) => String(s.id) === id);
  const { data: conns, isLoading } = useQuery<ConsoleServerConnection[]>({ queryKey: [CONN_ENDPOINT, `cs-${id}`], queryFn: () => get<ConsoleServerConnection[]>(`${CONN_ENDPOINT}?cs=${id}`), enabled: !!id });
  const refresh = () => { qc.invalidateQueries({ queryKey: [CONN_ENDPOINT] }); qc.invalidateQueries({ queryKey: [SERVERS_ENDPOINT] }); };
  if (servers.isLoading) return <Skeleton className="h-40 w-full" />;
  if (!cs) return <EmptyState title={t("Console server not found")} />;
  return (
    <>
      <PageHeader title={cs.name} description={t("Console server")} actions={<><Button variant="outline" size="sm" asChild><Link to="/admin/console-servers"><ArrowLeft />{t("Back")}</Link></Button><Button variant="outline" size="sm" onClick={() => setEdit(true)}><Pencil />{t("Edit")}</Button></>} />
      <div className="grid gap-4 lg:grid-cols-3">
        <CardSection title={t("Console server")}>
          <DetailList items={[
            { label: t("Hostname"), value: <span className="font-mono">{cs.hostname}</span> },
            { label: t("Vendor"), value: cs.vendor || "—" },
            { label: t("Rack"), value: cs.cabinet || "—" },
            { label: t("Facility"), value: cs.facility || "—" },
            { label: t("Model"), value: cs.model || "—" },
            { label: t("Serial number"), value: cs.serialNumber || "—" },
            { label: t("Active"), value: <ActiveCell v={cs.active} /> },
            { label: t("Created"), value: formatDate(cs.created_at) },
          ]} />
          {cs.notes && <div className="mt-3 whitespace-pre-wrap rounded-md bg-muted p-3 text-sm">{cs.notes}</div>}
        </CardSection>
        <div className="lg:col-span-2">
          <ConnectionsTable rows={conns ?? []} cs={cs.id} onChanged={refresh} isLoading={isLoading} />
        </div>
      </div>
      <SimpleEntityDialog entity="console-servers" open={edit} row={cs as unknown as Record<string, unknown>} onClose={() => { setEdit(false); refresh(); }} />
    </>
  );
}

export const CustKitPage = () => (
  <SimpleListPage
    title={t("Colocated equipment")} description={t("Member equipment colocated in your racks (customer kit).")}
    endpoint="/api/v4/ui/cust-kit" entity="cust-kit" createLabel={t("New colocated equipment")}
    filterFields={(r: any) => [r.name, r.customer, r.cabinet, r.descr]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}</span> },
      { accessorKey: "customer", header: t("Customer"), cell: ({ row }: any) => row.original.custid ? <Link className="hover:underline" to={`/admin/customers/${row.original.custid}`}>{row.original.customer}</Link> : "—" },
      { accessorKey: "cabinet", header: t("Rack") },
      { accessorKey: "descr", header: t("Description"), cell: ({ row }: any) => <span className="text-muted-foreground">{row.original.descr}</span> },
    ]}
  />
);
