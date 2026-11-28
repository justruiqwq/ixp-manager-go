import { useEffect, useRef } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { PageHeader, DataTable, EmptyState, StatusBadge, CardSection, DetailList, SearchInput } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { formatDate } from "@/lib/format";
import { t } from "@/i18n";

// IRRDB summary and entry lists (upstream IrrdbController@summary / @list / @update).

interface SummaryRow { id: number; name: string; abbreviated_name: string; autsys: number; irrdb_update_log: { prefix_v4: string | null; prefix_v6: string | null; asn_v4: string | null; asn_v6: string | null } | null; running: boolean }
type IrrdbType = "asn" | "prefix";

function When({ v }: { v: string | null | undefined }) {
  if (!v) return <span className="text-muted-foreground">—</span>;
  return <span className="text-xs" title={v}>{formatDate(v)}</span>;
}

export function IrrdbSummaryPage() {
  const [q, setQ] = useSearchParams();
  const filter = q.get("q") ?? "";
  const { data, isLoading } = useQuery<SummaryRow[]>({ queryKey: ["irrdb-summary"], queryFn: () => get<SummaryRow[]>("/api/v4/ui/irrdb/summary"), refetchInterval: 5000 });
  const rows = (data ?? []).filter((r) => !filter || [r.name, r.abbreviated_name, r.autsys].some((x) => String(x).toLowerCase().includes(filter.toLowerCase())));
  const cols = [
    { accessorKey: "name", header: t("Customer"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}{row.original.running ? <RefreshCw className="ml-2 inline h-3.5 w-3.5 animate-spin text-muted-foreground" /> : null}</span> },
    { accessorKey: "autsys", header: "AS", cell: ({ row }: any) => <span className="font-mono text-xs">AS{row.original.autsys}</span> },
    { id: "ipv4", header: t("IPv4 Prefixes"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/irrdb/${row.original.id}/prefix/4`}><When v={row.original.irrdb_update_log?.prefix_v4} /></Link> },
    { id: "ipv6", header: t("IPv6 Prefixes"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/irrdb/${row.original.id}/prefix/6`}><When v={row.original.irrdb_update_log?.prefix_v6} /></Link> },
    { id: "asn4", header: t("IPv4 ASNs"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/irrdb/${row.original.id}/asn/4`}><When v={row.original.irrdb_update_log?.asn_v4} /></Link> },
    { id: "asn6", header: t("IPv6 ASNs"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/irrdb/${row.original.id}/asn/6`}><When v={row.original.irrdb_update_log?.asn_v6} /></Link> },
    { id: "cust", header: "", cell: ({ row }: any) => <Link className="text-xs hover:underline" to={`/admin/customers/${row.original.id}`}>{t("Overview")}</Link> },
  ];
  return (
    <>
      <PageHeader title={t("IRRDB")} description={t("Route server clients with IRRDB filtering and when their ASN / prefix lists were last updated.")} actions={<Button variant="outline" size="sm" asChild><Link to="/admin/irrdb-configs">{t("IRRDB sources")}</Link></Button>} />
      <DataTable columns={cols as any} data={rows} empty={<EmptyState title={isLoading ? t("Loading…") : t("No route server clients with IRRDB filtering")} />} toolbar={<SearchInput value={filter} onChange={(v) => { const p = new URLSearchParams(q); if (v) p.set("q", v); else p.delete("q"); setQ(p, { replace: true }); }} />} pageSize={50} />
    </>
  );
}

interface Entry { id: number; value: string; first_seen: string | null; last_seen: string | null }
interface ListData { customer: { id: number; name: string; shortname: string; abbreviated_name: string; autsys: number; as_macro: string }; type: IrrdbType; protocol: number; entries: Entry[]; log: { prefix_v4: string | null; prefix_v6: string | null; asn_v4: string | null; asn_v6: string | null } | null; updating: boolean; updated: { at: string; result: { v4?: { count: number; stale: string[]; new: string[]; db_updated?: boolean }; v6?: { count: number; stale: string[]; new: string[]; db_updated?: boolean } } | null; error: string } | null }

export function IrrdbListPage() {
  const { cust = "", type = "", protocol = "" } = useParams();
  const qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  const reset = params.get("reset_cache") === "1";
  const { data, isLoading, isFetching } = useQuery<ListData>({ queryKey: ["irrdb-list", cust, type, protocol, reset], queryFn: () => get<ListData>(`/api/v4/ui/irrdb/${cust}/${type}/${protocol}${reset ? "?reset_cache=1" : ""}`), refetchInterval: (q) => (q.state.data?.updating ? 2000 : false) as false });
  const started = useRef(false);
  useEffect(() => { if (reset && data && !data.updating && started.current === false) { started.current = true; setParams({}, { replace: true }); } }, [reset, data, setParams]);
  const update = async () => {
    try {
      const r = await post<{ message: string }>(`/api/v4/ui/irrdb/${cust}/${type}/${protocol}/update`);
      toast.success(t(r.message ?? "IRRDB update started."));
      qc.invalidateQueries({ queryKey: ["irrdb-list"] });
      qc.invalidateQueries({ queryKey: ["irrdb-summary"] });
    } catch (e) { toast.error((e as Error).message); }
  };
  const c = data?.customer;
  const label = type === "asn" ? "ASNs" : "Prefixes";
  const res = data?.updated?.result;
  const pr = res ? (protocol === "6" ? res.v6 : res.v4) : null;
  const logKey = `${type}_${protocol === "6" ? "v6" : "v4"}` as "prefix_v4" | "prefix_v6" | "asn_v4" | "asn_v6";
  return (
    <>
      <PageHeader title={c ? c.name : t("IRRDB")} description={c ? <span>{t("IRRDB")} {t(label)} IPv{protocol} · <span className="font-mono">AS{c.autsys}</span> {c.as_macro ? <span className="font-mono">({c.as_macro})</span> : null} · {t("Last updated")}: <When v={data?.log?.[logKey]} /></span> : undefined} actions={<><Button variant="outline" size="sm" asChild><Link to="/admin/irrdb">{t("Back")}</Link></Button><div className="flex gap-1 rounded-md border p-0.5">{(["prefix", "asn"] as IrrdbType[]).flatMap((ty) => [4, 6].map((p) => <Link key={`${ty}${p}`} to={`/admin/irrdb/${cust}/${ty}/${p}`} className={`rounded px-2 py-1 text-xs hover:bg-accent ${ty === type && String(p) === protocol ? "bg-accent font-medium" : ""}`}>{t(ty === "asn" ? "ASNs" : "Prefixes")} v{p}</Link>))}</div><Button size="sm" onClick={update} disabled={data?.updating}><RefreshCw className={data?.updating ? "animate-spin" : ""} />{t("Update {label}", { label: t(label) })}</Button></>} />
      {data?.updating && <CardSection><div className="flex items-center gap-2 text-sm"><RefreshCw className="h-4 w-4 animate-spin" />{t("IRRDB update in progress — please wait a few moments and then refresh.")}</div></CardSection>}
      {data?.updated && !data.updating && (
        <CardSection title={t("Last update") + ": " + formatDate(data.updated.at)} className={data.updated.error ? "border-destructive" : ""}>
          {data.updated.error ? <div className="text-sm text-destructive">{data.updated.error}</div> : pr ? (
            <div className="space-y-2 text-sm">
              <div>{t("There are a total of {count} IPv{protocol} {label}", { count: pr.count, protocol, label: t(label) })} — <b>{t("{n} are new and have been added", { n: pr.new.length })}; {t("{s} are stale and have been removed", { s: pr.stale.length })}</b>{pr.db_updated ? "" : ` (${t("database not updated")})`}</div>
              {pr.new.length > 0 && <div><div className="font-medium">{t("New/Added")}</div><div className="flex flex-wrap gap-1">{pr.new.map((x) => <StatusBadge key={x} tone="success">{x}</StatusBadge>)}</div></div>}
              {pr.stale.length > 0 && <div><div className="font-medium">{t("Stale/Removed")}</div><div className="flex flex-wrap gap-1">{pr.stale.map((x) => <StatusBadge key={x} tone="destructive">{x}</StatusBadge>)}</div></div>}
            </div>
          ) : null}
        </CardSection>
      )}
      <div className={data?.updating || data?.updated ? "mt-4" : ""}>
        <CardSection title={t("IRRDB {label} IPv{protocol} entries ({n})", { label: t(label), protocol, n: data?.entries.length ?? 0 })}>
          <DataTable columns={[
            { accessorKey: "value", header: type === "asn" ? t("ASN") : t("Prefix"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.value}</span> },
            { accessorKey: "first_seen", header: t("First seen"), cell: ({ row }: any) => <When v={row.original.first_seen} /> },
            { accessorKey: "last_seen", header: t("Last seen"), cell: ({ row }: any) => <When v={row.original.last_seen} /> },
          ] as any} data={data?.entries ?? []} empty={<EmptyState title={isLoading || isFetching ? t("Loading…") : t("No entries")} />} pageSize={50} />
        </CardSection>
      </div>
      {c && (
        <div className="mt-4">
          <CardSection title={t("Customer")}>
            <DetailList items={[{ label: t("Name"), value: c.name }, { label: t("Short name"), value: c.shortname }, { label: "ASN", value: `AS${c.autsys}` }, { label: t("AS macro"), value: <span className="font-mono">{c.as_macro || "—"}</span> }, { label: t("Overview"), value: <Link className="hover:underline" to={`/admin/customers/${c.id}`}>{t("Customer overview")}</Link> }]} />
          </CardSection>
        </div>
      )}
    </>
  );
}
