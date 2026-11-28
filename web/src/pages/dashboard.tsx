import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Building2, Network, Router as RouterIcon, Server, Users, AlertTriangle, Layers, StickyNote } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { get, graphUrl } from "@/lib/api";
import type { Dashboard, VirtualInterface } from "@/lib/types";
import { PageHeader, StatCard, StatusBadge, DetailList, GraphImage } from "@/components/app/page";
import { useSession, useIsSuper } from "@/context/session";
import { CUST_STATUS, CUST_TYPE, PI_STATUS, formatMac, formatSpeed, formatDate, formatNumber } from "@/lib/format";
import { useState } from "react";
import { cn } from "@/lib/utils";
import { t } from "@/i18n";

export function DashboardPage() {
  const isSuper = useIsSuper();
  const { user } = useSession();
  const { data, isLoading, isError, error, refetch } = useQuery<Dashboard>({ queryKey: ["dashboard"], queryFn: () => get<Dashboard>("/api/v4/ui/dashboard") });
  if (isLoading) return <DashboardSkeleton />;
  if (isError || !data) return <Card className="p-6 text-sm text-destructive">{t("Could not load the dashboard:")}{(error as Error)?.message ?? t("unknown error")} <Button variant="outline" size="sm" className="ml-2" onClick={() => refetch()}>{t("Retry")}</Button></Card>;

  return (
    <>
      <PageHeader
        title={t("Welcome, {name}", { name: user?.name || user?.username || "" })}
        description={user ? `${user.customer_name} · AS${user.customer_asn}` : undefined}
      />
      {isSuper && data.admin ? <AdminDashboard data={data.admin} /> : data.customer ? <CustomerDashboard data={data.customer} /> : null}
    </>
  );
}

function DashboardSkeleton() {
  return (
    <div className="space-y-6">
      <Skeleton className="h-8 w-64" />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">{Array.from({ length: 8 }).map((_, i) => <Skeleton key={i} className="h-24" />)}</div>
    </div>
  );
}

function AdminDashboard({ data }: { data: NonNullable<Dashboard["admin"]> }) {
  const [period, setPeriod] = useState("week");
  return (
    <div className="space-y-6">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard label={t("Customers")} value={formatNumber(data.customers)} hint={t("{n} connected", { n: formatNumber(data.connected) })} icon={Building2} />
        <StatCard label={t("Trafficking members")} value={formatNumber(data.trafficking)} icon={Network} />
        <StatCard label={t("Switches")} value={formatNumber(data.switches)} hint={t("{n} never polled", { n: formatNumber(data.switches_never_polled) })} icon={Server} tone={data.switches_never_polled > 0 ? "warning" : "default"} />
        <StatCard label={t("VLANs")} value={formatNumber(data.vlans)} icon={Layers} />
        <StatCard label={t("Users")} value={formatNumber(data.users)} icon={Users} />
        <StatCard label={t("Route servers")} value={formatNumber(data.routers)} hint={t("{n} not updated in 24h", { n: formatNumber(data.routers_stale) })} icon={RouterIcon} tone={data.routers_stale > 0 ? "warning" : "default"} />
        <StatCard label={t("Customer notes")} value={formatNumber(data.notes)} icon={StickyNote} />
        <StatCard label={t("Switch SNMP stale")} value={formatNumber(data.switches_stale)} hint={t("polled > 10 min ago")} icon={AlertTriangle} tone={data.switches_stale > 0 ? "danger" : "success"} />
      </div>

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-base">{t("IXP traffic")}</CardTitle>
            <Select value={period} onValueChange={setPeriod}>
              <SelectTrigger className="h-8 w-32"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="day">{t("Day")}</SelectItem><SelectItem value="week">{t("Week")}</SelectItem><SelectItem value="month">{t("Month")}</SelectItem><SelectItem value="year">{t("Year")}</SelectItem>
              </SelectContent>
            </Select>
          </CardHeader>
          <CardContent>
            <GraphImage src={graphUrl("ixp", { period })} alt={t("IXP aggregate traffic")} />
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="pb-2"><CardTitle className="text-base">{t("Members by type")}</CardTitle></CardHeader>
          <CardContent>
            <TypeBars data={data.customers_by_type} total={data.customers} />
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-2"><CardTitle className="text-base">{t("Members by status")}</CardTitle></CardHeader>
          <CardContent><TypeBars data={data.customers_by_status} total={data.customers} /></CardContent>
        </Card>
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-base">{t("Recently added")}</CardTitle>
            <Button variant="outline" size="sm" asChild><Link to="/admin/customers">{t("All customers")}</Link></Button>
          </CardHeader>
          <CardContent>
            <Table>
              <TableBody>
                {data.recent_customers.map((c) => (
                  <TableRow key={c.id}>
                    <TableCell><Link to={`/admin/customers/${c.id}`} className="font-medium hover:underline">{c.name}</Link><div className="text-xs text-muted-foreground">{t("AS")}{c.autsys}</div></TableCell>
                    <TableCell><StatusBadge tone={CUST_STATUS[c.status ?? 1]?.tone ?? "default"}>{t(CUST_STATUS[c.status ?? 1]?.label ?? "")}</StatusBadge></TableCell>
                    <TableCell className="text-right text-muted-foreground">{formatDate(c.datejoin ?? c.created_at)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

function TypeBars({ data, total }: { data: Record<string, number>; total: number }) {
  const entries = Object.entries(data).sort((a, b) => b[1] - a[1]);
  const max = Math.max(1, ...entries.map((e) => e[1]));
  return (
    <div className="space-y-3">
      {entries.map(([k, v]) => (
        <div key={k}>
          <div className="mb-1 flex justify-between text-sm"><span>{t(k)}</span><span className="tabular-nums text-muted-foreground">{formatNumber(v)} · {total ? Math.round((v / total) * 100) : 0}%</span></div>
          <div className="h-2 w-full overflow-hidden rounded-sm bg-muted"><div className="h-full bg-primary" style={{ width: `${(v / max) * 100}%` }} /></div>
        </div>
      ))}
      {entries.length === 0 && <p className="text-sm text-muted-foreground">{t("No data.")}</p>}
    </div>
  );
}

function CustomerDashboard({ data }: { data: NonNullable<Dashboard["customer"]> }) {
  const [period, setPeriod] = useState("week");
  const c = data.customer;
  const interfaces = data.interfaces ?? [];
  return (
    <div className="space-y-6">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard label={t("Member since")} value={formatDate(c.datejoin)} icon={Building2} />
        <StatCard label={t("ASN")} value={`AS${c.autsys}`} />
        <StatCard label={t("Virtual interfaces")} value={formatNumber(interfaces.length)} icon={Network} />
        <StatCard label={t("Route server client")} value={data.rs_client ? t("Yes") : t("No")} tone={data.rs_client ? "success" : "default"} icon={RouterIcon} />
      </div>
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-base">{t("Member traffic")}</CardTitle>
            <Select value={period} onValueChange={setPeriod}>
              <SelectTrigger className="h-8 w-32"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="day">{t("Day")}</SelectItem><SelectItem value="week">{t("Week")}</SelectItem><SelectItem value="month">{t("Month")}</SelectItem><SelectItem value="year">{t("Year")}</SelectItem>
              </SelectContent>
            </Select>
          </CardHeader>
          <CardContent>
            <GraphImage src={graphUrl("customer", { id: c.id, period })} alt={t("Member traffic")} />
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="pb-2"><CardTitle className="text-base">{t("Your details")}</CardTitle></CardHeader>
          <CardContent>
            <DetailList items={[
              { label: t("Status"), value: <StatusBadge tone={CUST_STATUS[c.status ?? 1]?.tone}>{t(CUST_STATUS[c.status ?? 1]?.label ?? "")}</StatusBadge> },
              { label: t("Type"), value: CUST_TYPE[c.type ?? 1] },
              { label: t("Peering policy"), value: c.peeringpolicy ?? "—" },
              { label: t("NOC email"), value: c.nocemail },
              { label: t("NOC phone"), value: c.nocphone },
              { label: t("NOC hours"), value: c.nochours },
              { label: t("Max prefixes"), value: c.maxprefixes ? `${c.maxprefixes} (v4) / ${c.maxprefixesv6 ?? "—"} (v6)` : "—" },
              { label: t("AS-SET"), value: c.peeringmacro },
            ]} />
          </CardContent>
        </Card>
      </div>
      <Card>
        <CardHeader className="pb-2"><CardTitle className="text-base">{t("Interfaces")}</CardTitle></CardHeader>
        <CardContent className="space-y-4">
          {interfaces.map((vi) => <InterfaceCard key={vi.id} vi={vi} />)}
          {interfaces.length === 0 && <p className="text-sm text-muted-foreground">{t("No interfaces configured.")}</p>}
        </CardContent>
      </Card>
    </div>
  );
}

export function InterfaceCard({ vi, onOpen }: { vi: VirtualInterface; onOpen?: () => void }) {
  const name = vi.name || (vi.lag_framing ? `LAG ${vi.channelgroup ?? ""}` : `VI #${vi.id}`);
  return (
    <div className={`rounded-lg border ${onOpen ? "cursor-pointer transition-colors hover:border-primary/50" : ""}`} onClick={() => onOpen?.()}>
      <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
        <span className="font-medium">{name}</span>
        {vi.description && <span className="text-sm text-muted-foreground">{vi.description}</span>}
        {vi.mtu && <span className="text-xs text-muted-foreground">{t("MTU")}{vi.mtu}</span>}
        {vi.trunk && <span className="text-xs text-muted-foreground">{t("802.1Q trunk")}</span>}
      </div>
      <div className="grid gap-4 p-4 md:grid-cols-2 lg:grid-cols-3">
        <div>
          <p className="mb-1 text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("Physical ports")}</p>
          <ul className="space-y-1 text-sm">
            {(vi.PhysicalInterfaces ?? []).map((pi) => {
              const st = PI_STATUS[pi.status ?? 0] ?? { label: t("Unknown"), tone: "outline" as const };
              return (
                <li key={pi.id} className="flex flex-wrap items-center gap-2">
                  <StatusBadge tone={st.tone}>{t(st.label)}</StatusBadge>
                  <span>{pi.SwitchPort?.ifName ?? pi.SwitchPort?.name ?? `PI #${pi.id}`}</span>
                  <span className="text-muted-foreground">{t("on")}{pi.Switcher?.name ?? "—"}</span>
                  <span className="text-muted-foreground">{formatSpeed(pi.speed)}</span>
                  {pi.rate_limit ? <span className="text-muted-foreground">{t("(limited to {speed})", { speed: formatSpeed(pi.rate_limit) })}</span> : null}
                </li>
              );
            })}
            {vi.PhysicalInterfaces.length === 0 && <li className="text-muted-foreground">{t("None")}</li>}
          </ul>
        </div>
        <div className="lg:col-span-2">
          <p className="mb-1 text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("VLAN interfaces")}</p>
          <ul className="space-y-1 text-sm">
            {(vi.VlanInterfaces ?? []).map((vli) => (
              <li key={vli.id} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="font-medium">{vli.Vlan?.name ?? `VLAN #${vli.vlanid}`}</span>
                {vli.ipv4enabled && vli.IPv4Address && <span className="font-mono text-xs">{vli.IPv4Address.address}</span>}
                {vli.ipv6enabled && vli.IPv6Address && <span className="font-mono text-xs">{vli.IPv6Address.address}</span>}
                {vli.rsclient && <span className="text-xs text-muted-foreground">{t("RS client")}</span>}
                {vli.irrdbfilter && <span className="text-xs text-muted-foreground">{t("IRRDB filtered")}</span>}
                {vli.as112client && <span className="text-xs text-muted-foreground">{t("AS112")}</span>}
                {(vli.Layer2Addresses ?? []).length > 0 && <span className="font-mono text-xs text-muted-foreground">{(vli.Layer2Addresses ?? []).map((l) => formatMac(l.mac)).join(", ")}</span>}
                <Link className="text-xs text-primary hover:underline" to={`/layer2-addresses/${vli.id}`}>{t("Manage MAC addresses")}</Link>
              </li>
            ))}
            {vi.VlanInterfaces.length === 0 && <li className="text-muted-foreground">{t("None")}</li>}
          </ul>
        </div>
      </div>
    </div>
  );
}

