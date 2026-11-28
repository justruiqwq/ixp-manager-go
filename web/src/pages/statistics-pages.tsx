import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { get, graphUrl } from "@/lib/api";
import { PageHeader, CardSection, EmptyState, StatusBadge, DataTable, DetailList, GraphImage } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { formatBytes, formatDate, formatSpeed } from "@/lib/format";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// Statistics pages mirroring upstream StatisticsController: members graph wall,
// member drill-down, league table, utilisation and P2P table.

const PERIODS: [string, string][] = [["day", "Day"], ["week", "Week"], ["month", "Month"], ["year", "Year"]];
const CATEGORIES: [string, string][] = [["bits", "Bits"], ["pkts", "Packets"]];

function Picker({ label, value, onChange, items }: { label: string; value: string; onChange: (v: string) => void; items: [string, string][] }) {
  return (
    <div className="w-44">
      <Label className="text-xs text-muted-foreground">{label}</Label>
      <Select value={value || "__none__"} onValueChange={(v) => onChange(v === "__none__" ? "" : v)}>
        <SelectTrigger aria-label={label} className="bg-background"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value="__none__">{t("— none —")}</SelectItem>
          {items.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}
        </SelectContent>
      </Select>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Members: graph wall for a VLAN or infrastructure
// ---------------------------------------------------------------------------

interface MemberTarget { cust_id: number; cust_name: string; shortname: string; vi_id: number; vi_name: string; vli_id: number | null; ipv4: string; ipv6: string; speed: number; num_ports: number; vlan_number: number | null }
interface MembersData { targets: MemberTarget[]; vlans: { id: number; name: string; number: number; private: boolean }[]; infrastructures: { id: number; name: string }[] }

export function MembersStatsPage() {
  const [params, setParams] = useSearchParams();
  const scope = params.get("infra") ? "infra" : "vlan";
  const vlan = params.get("vlan") ?? "", infra = params.get("infra") ?? "";
  const protocol = params.get("protocol") ?? "4", category = params.get("category") ?? "bits", period = params.get("period") ?? "week";
  const { data, isLoading } = useQuery<MembersData>({ queryKey: ["stats-members", vlan, infra], queryFn: () => get<MembersData>(`/api/v4/ui/statistics/members?${vlan ? `vlan=${vlan}` : ""}${infra ? `infra=${infra}` : ""}`) });
  const set = (k: string, v: string) => { const p = new URLSearchParams(params); if (v) p.set(k, v); else p.delete(k); setParams(p, { replace: true }); };
  const vlans = (data?.vlans ?? []).filter((v) => !v.private);
  const infras = data?.infrastructures ?? [];
  return (
    <>
      <PageHeader title={t("Member Statistics")} description={t("Traffic graphs for every member on a peering LAN or infrastructure.")} />
      <CardSection>
        <div className="flex flex-wrap items-end gap-3">
          <ToggleGroup type="single" value={scope} variant="outline" size="sm" onValueChange={(v) => { if (v === "vlan") { set("infra", ""); } else if (v === "infra") { set("vlan", ""); set("protocol", ""); } }}>
            <ToggleGroupItem value="vlan">{t("VLAN")}</ToggleGroupItem>
            <ToggleGroupItem value="infra">{t("Infrastructure")}</ToggleGroupItem>
          </ToggleGroup>
          {scope === "vlan" ? <Picker label={t("VLAN")} value={vlan} onChange={(v) => set("vlan", v)} items={vlans.map((v) => [String(v.id), `${v.name} (tag ${v.number})`])} /> : <Picker label={t("Infrastructure")} value={infra} onChange={(v) => set("infra", v)} items={infras.map((i) => [String(i.id), i.name])} />}
          <Picker label={t("Protocol")} value={protocol} onChange={(v) => set("protocol", v)} items={[["4", "IPv4"], ["6", "IPv6"]]} />
          <Picker label={t("Category")} value={category} onChange={(v) => set("category", v)} items={CATEGORIES} />
          <Picker label={t("Period")} value={period} onChange={(v) => set("period", v)} items={PERIODS} />
        </div>
      </CardSection>
      <div className="mt-4">
        {isLoading ? <EmptyState title={t("Loading…")} /> : !(data?.targets.length) ? <EmptyState title={t("No member interfaces found")} description={t("Choose a VLAN or infrastructure above.")} /> : (
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
            {data.targets.map((m) => {
              const src = scope === "vlan" && m.vli_id ? graphUrl("vlaninterface", { id: m.vli_id, period, category, protocol }) : graphUrl("virtualinterface", { id: m.vi_id, period, category, protocol: "all" });
              return (
                <CardSection key={`${m.vi_id}-${m.vli_id ?? ""}`} className="p-3" title={<Link className="hover:underline" to={`/statistics/members/${m.cust_id}`}>{m.cust_name}</Link>}>
                  <div className="mb-1 text-xs text-muted-foreground">{m.shortname} · {formatSpeed(m.speed)}{m.num_ports > 1 ? ` (${m.num_ports} ports)` : ""}</div>
                  {m.ipv4 || m.ipv6 ? <div className="mb-1 font-mono text-[11px] text-muted-foreground">{[m.ipv4, m.ipv6].filter(Boolean).join(" · ")}</div> : null}
                  <GraphImage key={src} src={src} alt={m.cust_name} className="mt-1 w-full" />
                </CardSection>
              );
            })}
          </div>
        )}
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// Member drill-down
// ---------------------------------------------------------------------------

export function MemberStatsPage() {
  const { id } = useParams();
  const [params, setParams] = useSearchParams();
  const category = params.get("category") ?? "bits";
  const period = params.get("period") ?? "week";
  const { data, isLoading } = useQuery<{ customer: { id: number; name: string; formatted_name: string; autsys: number }; interfaces: any[] }>({ queryKey: ["stats-member", id], queryFn: () => get(`/api/v4/ui/statistics/member/${id}`), enabled: !!id });
  const set = (k: string, v: string) => { const p = new URLSearchParams(params); p.set(k, v); setParams(p, { replace: true }); };
  if (isLoading || !data) return <PageHeader title={t("Member Statistics")} />;
  const c = data.customer;
  return (
    <>
      <PageHeader title={c.formatted_name} description={<span>{t("Member Statistics")} · AS{c.autsys}</span>} actions={<Button variant="outline" size="sm" asChild><Link to="/statistics/members">{t("Back")}</Link></Button>} />
      <div className="mb-4 flex flex-wrap items-end gap-3">
        <Picker label={t("Category")} value={category} onChange={(v) => set("category", v)} items={CATEGORIES} />
        <Picker label={t("Period")} value={period} onChange={(v) => set("period", v)} items={PERIODS} />
      </div>
      <div className="grid gap-4 lg:grid-cols-3">
        <div className="lg:col-span-2 space-y-4">
          <CardSection title={t("Aggregate")}>
            <GraphImage src={graphUrl("customer", { id: c.id, period, category, protocol: "all" })} alt={c.name} className="w-full" />
          </CardSection>
          {data.interfaces.map((vi: any) => (
            <CardSection key={vi.id} title={<span className="flex flex-wrap items-center gap-2"><Link className="hover:underline" to={`/admin/interfaces/${vi.id}`}>{vi.name || `VI #${vi.id}`}</Link>{vi.vlan_interfaces?.map((vli: any) => <StatusBadge key={vli.id} tone="secondary">VLAN {vli.vlan}</StatusBadge>)}</span>}>
              <GraphImage src={graphUrl("virtualinterface", { id: vi.id, period, category, protocol: "all" })} alt={vi.name || `VI ${vi.id}`} className="w-full" />
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                {(vi.physical_interfaces ?? []).map((pi: any) => (
                  <div key={pi.id} className="space-y-1">
                    <div className="text-xs text-muted-foreground">{pi.switch} :: {pi.switchport} · {formatSpeed(pi.speed)} {pi.status === 1 ? "" : `· ${t("not connected")}`}</div>
                    <GraphImage src={graphUrl("physicalinterface", { id: pi.id, period, category, protocol: "all" })} alt={pi.switchport} className="w-full" />
                  </div>
                ))}
              </div>
            </CardSection>
          ))}
        </div>
        <CardSection title={t("Member")}>
          <DetailList items={[{ label: t("Name"), value: c.name }, { label: t("ASN"), value: `AS${c.autsys}` }, { label: t("Interfaces"), value: data.interfaces.length }, { label: t("Overview"), value: <Link className="hover:underline" to={`/admin/customers/${c.id}`}>{t("Customer overview")}</Link> }, { label: t("P2P"), value: <Link className="hover:underline" to={`/statistics/p2p-table?custid=${c.id}`}>{t("P2P table")}</Link> }]} />
        </CardSection>
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// League table (admin)
// ---------------------------------------------------------------------------

interface LeagueRow { cust_id: number; name: string; shortname: string; day_tot_in: number; day_tot_out: number; day_max_in: number; day_max_out: number; day_avg_in: number; day_avg_out: number; week_tot_in: number; week_tot_out: number; week_max_in: number; week_max_out: number; week_avg_in: number; week_avg_out: number; month_tot_in: number; month_tot_out: number; month_max_in: number; month_max_out: number; month_avg_in: number; month_avg_out: number; year_tot_in: number; year_tot_out: number; year_max_in: number; year_max_out: number; year_avg_in: number; year_avg_out: number }
interface LeagueData { rows: LeagueRow[]; days: string[]; day: string; metric: string; metric_col: string; category: string }
const METRIC_COL: Record<string, string> = { Total: "tot", Max: "max", Average: "avg" };

export function LeagueTablePage() {
  const [params, setParams] = useSearchParams();
  const day = params.get("day") ?? "", metric = params.get("metric") ?? "Total", category = params.get("category") ?? "bits";
  const { data, isLoading } = useQuery<LeagueData>({ queryKey: ["league", day, metric, category], queryFn: () => get<LeagueData>(`/api/v4/ui/statistics/league-table?${new URLSearchParams({ day, metric, category })}`) });
  const set = (k: string, v: string) => { const p = new URLSearchParams(params); p.set(k, v); setParams(p, { replace: true }); };
  const effDay = data?.day ?? day;
  const col = (r: LeagueRow, period: string, m: string, dir: "in" | "out") => (r as any)[`${period}_${METRIC_COL[m] ?? "tot"}_${dir}`] as number | null;
  const cols = [{ id: "rank", header: "#", cell: ({ row }: any) => <span className="text-muted-foreground">{row.index + 1}</span> }, { accessorKey: "name", header: t("Member"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/statistics/members/${row.original.cust_id}`}>{row.original.name}</Link> }];
  for (const period of ["day", "week", "month", "year"]) {
    for (const dir of ["in", "out", "total"] as const) {
      cols.push({ id: `${period}-${dir}`, header: `${t(period[0].toUpperCase() + period.slice(1))} ${dir === "in" ? t("In") : dir === "out" ? t("Out") : t("Total")}`, cell: ({ row }: any) => {
        const i = col(row.original, period, metric, "in"), o = col(row.original, period, metric, "out");
        return <span className="font-mono text-xs">{dir === "total" ? formatBytes((i ?? 0) + (o ?? 0)) : formatBytes(dir === "in" ? i : o)}</span>;
      } });
    }
  }
  return (
    <>
      <PageHeader title={t("League Table")} description={t("Members ranked by traffic for the selected day, metric and category.")} />
      <CardSection>
        <div className="flex flex-wrap items-end gap-3">
          <Picker label={t("Day")} value={effDay} onChange={(v) => set("day", v)} items={(data?.days ?? (day ? [day] : [])).map((d) => [d, formatDate(d)])} />
          <Picker label={t("Metric")} value={metric} onChange={(v) => set("metric", v)} items={[["Total", t("Total")], ["Max", t("Max")], ["Average", t("Average")]]} />
          <Picker label={t("Category")} value={category} onChange={(v) => set("category", v)} items={CATEGORIES} />
        </div>
      </CardSection>
      <div className="mt-4">
        <DataTable columns={cols as any} data={(data?.rows ?? []).map((r, i) => ({ ...r, index: i }))} empty={<EmptyState title={isLoading ? t("Loading…") : t("No traffic data for this day")} description={isLoading ? undefined : t("Run the daily traffic statistics task to populate the table.")} />} pageSize={50} />
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// Utilisation (admin)
// ---------------------------------------------------------------------------

interface UtilRow { cust_id: number; cust_name: string; switch: string; vi_id: number; max_in: number; max_out: number; num_ports_in_lag: number; vi_speed: number; util: number }
interface UtilData { rows: UtilRow[]; days: string[]; day: string; period: string; category: string; vlan: number; vlans: { id: number; name: string; number: number; private: boolean }[] }

export function UtilisationPage() {
  const [params, setParams] = useSearchParams();
  const qs = (k: string, d = "") => params.get(k) ?? d;
  const { data, isLoading } = useQuery<UtilData>({ queryKey: ["utilisation", qs("day"), qs("metric"), qs("category"), qs("period"), qs("vlan")], queryFn: () => get<UtilData>(`/api/v4/ui/statistics/utilisation?${new URLSearchParams({ day: qs("day"), metric: qs("metric"), category: qs("category", "bits"), period: qs("period", "month"), vlan: qs("vlan") })}`) });
  const set = (k: string, v: string) => { const p = new URLSearchParams(params); if (v) p.set(k, v); else p.delete(k); setParams(p, { replace: true }); };
  const cols = [
    { accessorKey: "cust_name", header: t("Member"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/statistics/members/${row.original.cust_id}`}>{row.original.cust_name}</Link> },
    { accessorKey: "switch", header: t("Switch") },
    { accessorKey: "vi_speed", header: t("Speed"), cell: ({ row }: any) => <span>{formatSpeed(row.original.vi_speed)}{row.original.num_ports_in_lag > 1 ? <span className="text-muted-foreground"> ({row.original.num_ports_in_lag})</span> : null}</span> },
    { id: "max_in", header: t("Max In"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.max_in)}</span> },
    { id: "max_out", header: t("Max Out"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.max_out)}</span> },
    { accessorKey: "util", header: t("Utilisation"), cell: ({ row }: any) => { const u = Number(row.original.util ?? 0); return <div className="flex items-center gap-2"><div className="h-2 w-24 overflow-hidden rounded bg-muted"><div className="h-full bg-primary" style={{ width: `${Math.min(100, u)}%` }} /></div><span className="font-mono text-xs">{u.toFixed(2)}%</span></div>; } },
    { id: "graph", header: "", cell: ({ row }: any) => <Link className="text-xs hover:underline" to={`/statistics/members/${row.original.cust_id}`}>{t("Graph")}</Link> },
  ];
  return (
    <>
      <PageHeader title={t("Utilisation")} description={t("Member port utilisation for the selected day and period.")} />
      <CardSection>
        <div className="flex flex-wrap items-end gap-3">
          <Picker label={t("Day")} value={data?.day ?? qs("day")} onChange={(v) => set("day", v)} items={(data?.days ?? (qs("day") ? [qs("day")] : [])).map((d) => [d, formatDate(d)])} />
          <Picker label={t("Metric")} value={qs("metric", "Max")} onChange={(v) => set("metric", v)} items={[["Max", t("Max")], ["Total", t("Total")], ["Average", t("Average")]]} />
          <Picker label={t("Category")} value={qs("category", "bits")} onChange={(v) => set("category", v)} items={CATEGORIES} />
          <Picker label={t("Period")} value={qs("period", "month")} onChange={(v) => set("period", v)} items={PERIODS} />
          <Picker label={t("VLAN")} value={qs("vlan")} onChange={(v) => set("vlan", v)} items={(data?.vlans ?? []).filter((v) => !v.private).map((v) => [String(v.id), `${v.name} (tag ${v.number})`])} />
        </div>
      </CardSection>
      <div className="mt-4">
        <DataTable columns={cols as any} data={data?.rows ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No traffic data")} description={isLoading ? undefined : t("Run the daily traffic statistics task to populate the table.")} />} pageSize={50} />
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// P2P table
// ---------------------------------------------------------------------------

interface P2pRow { peer_id: number; peer_name: string; ipv4_total_in: number; ipv4_total_out: number; ipv6_total_in: number; ipv6_total_out: number; ipv4_max_in: number; ipv4_max_out: number; ipv6_max_in: number; ipv6_max_out: number }
interface P2pData { days: string[]; day: string; stats: P2pRow[]; customers: { id: number; name: string }[]; cust_id: number; customer: { id: number; name: string } | null }

export function P2pTablePage() {
  const { user } = useSession();
  const [params, setParams] = useSearchParams();
  const day = params.get("day") ?? "", custid = params.get("custid") ?? "";
  const isSuper = (user?.privs ?? 0) >= 3;
  const { data, isLoading } = useQuery<P2pData>({ queryKey: ["p2p-table", day, custid], queryFn: () => get<P2pData>(`/api/v4/ui/statistics/p2p-table?${new URLSearchParams({ day, custid })}`) });
  const set = (k: string, v: string) => { const p = new URLSearchParams(params); if (v) p.set(k, v); else p.delete(k); setParams(p, { replace: true }); };
  const c = data?.customer;
  const cols = [
    { accessorKey: "peer_name", header: t("Member"), cell: ({ row }: any) => (isSuper ? <Link className="font-medium hover:underline" to={`/admin/customers/${row.original.peer_id}`}>{row.original.peer_name}</Link> : row.original.peer_name) },
    { id: "v4in", header: t("IPv4 In"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.ipv4_total_in)}</span> },
    { id: "v4out", header: t("IPv4 Out"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.ipv4_total_out)}</span> },
    { id: "v6in", header: t("IPv6 In"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.ipv6_total_in)}</span> },
    { id: "v6out", header: t("IPv6 Out"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes(row.original.ipv6_total_out)}</span> },
    { id: "total", header: t("Total"), cell: ({ row }: any) => <span className="font-mono text-xs">{formatBytes((row.original.ipv4_total_in ?? 0) + (row.original.ipv4_total_out ?? 0) + (row.original.ipv6_total_in ?? 0) + (row.original.ipv6_total_out ?? 0))}</span> },
  ];
  return (
    <>
      <PageHeader title={t("P2P Table")} description={t("Daily peer-to-peer traffic totals between a member and its peers.")} />
      <CardSection>
        <div className="flex flex-wrap items-end gap-3">
          <Picker label={t("Day")} value={data?.day ?? day} onChange={(v) => set("day", v)} items={(data?.days ?? (day ? [day] : [])).map((d) => [d, formatDate(d)])} />
          {isSuper ? <Picker label={t("Member")} value={custid ? String(custid) : ""} onChange={(v) => set("custid", v)} items={(data?.customers ?? []).map((x) => [String(x.id), x.name])} /> : null}
        </div>
      </CardSection>
      <div className="mt-4">
        {!data?.days.length && !isLoading ? <EmptyState title={t("The P2P daily stats database table is empty.")} /> : !custid && isSuper ? <EmptyState title={t("Select a member")} /> : <DataTable columns={cols as any} data={data?.stats ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No P2P data for this day")} />} pageSize={50} />}
      </div>
    </>
  );
}
