import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { get } from "@/lib/api";
import { PageHeader, CardSection, EmptyState } from "@/components/app/page";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Search } from "lucide-react";
import { t } from "@/i18n";

type Router = { id: number; handle: string; type: number; protocol: number; api: string | null; vlan_name: string; quarantine: boolean };

/** Looking glass: proxies Bird's Eye through the Go backend (/api/v4/lg). */
export function LookingGlassPage() {
  const { data: routers } = useQuery<Router[]>({ queryKey: ["routers"], queryFn: () => get<Router[]>("/api/v4/ui/routers") });
  const lgRouters = (routers ?? []).filter((r) => r.api && r.type === 1 && !r.quarantine);
  const [handle, setHandle] = useState("");
  const router = lgRouters.find((r) => r.handle === handle) ?? lgRouters[0];
  const [tab, setTab] = useState("summary");
  const [protocol, setProtocol] = useState("");
  const [prefix, setPrefix] = useState("");
  const enabled = !!router;

  const lg = (path: string) => `/api/v4/lg/${encodeURIComponent(router?.handle ?? "")}/${path.replace(/^\//, "")}`;
  const summary = useQuery<any>({ queryKey: ["lg", router?.handle, "summary"], queryFn: () => get<any>(lg("bgp-summary")), enabled: enabled && tab === "summary" });
  const routes = useQuery<any>({ queryKey: ["lg", router?.handle, "routes", protocol], queryFn: () => get<any>(lg(`routes/protocol/${encodeURIComponent(protocol)}`)), enabled: enabled && tab === "routes" && !!protocol });
  const search = useQuery<any>({ queryKey: ["lg", router?.handle, "search", prefix], queryFn: () => get<any>(lg(`route/${encodeURIComponent(prefix)}/protocol/${encodeURIComponent(protocol || "master4")}`)), enabled: enabled && tab === "search" && prefix.includes("/") });

  return (
    <>
      <PageHeader title={t("Looking Glass")} description={t("Live BGP state from the route servers (Bird's Eye).")} actions={
        <Select value={router?.handle ?? ""} onValueChange={setHandle}>
          <SelectTrigger className="w-64"><SelectValue placeholder={t("Select route server")} /></SelectTrigger>
          <SelectContent>{lgRouters.map((r) => <SelectItem key={r.id} value={r.handle}>{r.handle} · {r.vlan_name} · {r.protocol === 6 ? t("IPv6") : t("IPv4")}</SelectItem>)}</SelectContent>
        </Select>
      } />
      {!enabled ? <EmptyState title={t("No looking glass routers")} description={t("No route server with a Bird's Eye API is configured.")} /> : (
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList><TabsTrigger value="summary">{t("BGP summary")}</TabsTrigger><TabsTrigger value="routes">{t("Routes for protocol")}</TabsTrigger><TabsTrigger value="search">{t("Route search")}</TabsTrigger></TabsList>
          <TabsContent value="summary" className="mt-4">
            <CardSection title={`Protocols on ${router?.handle}`}>
              {summary.isLoading ? <p className="text-sm text-muted-foreground">{t("Loading…")}</p> : summary.error ? <p className="text-sm text-destructive">{t("Looking glass unavailable.")}</p> : (
                <ProtoTable data={summary.data} />
              )}
            </CardSection>
          </TabsContent>
          <TabsContent value="routes" className="mt-4 space-y-3">
            <div className="flex gap-2"><Input value={protocol} onChange={(e) => setProtocol(e.target.value)} placeholder={t("Protocol name, e.g. pb_0001_as1213")} className="w-80 font-mono text-xs" /></div>
            {routes.data ? <RawJson data={routes.data} /> : <EmptyState title={t("Enter a protocol")} />}
          </TabsContent>
          <TabsContent value="search" className="mt-4 space-y-3">
            <div className="flex gap-2"><Input value={prefix} onChange={(e) => setPrefix(e.target.value)} placeholder={t("Prefix, e.g. 192.0.2.0/24")} className="w-80 font-mono text-xs" /><Input value={protocol} onChange={(e) => setProtocol(e.target.value)} placeholder={t("Protocol (blank = table)")} className="w-64 font-mono text-xs" /></div>
            {search.data ? <RawJson data={search.data} /> : <EmptyState title={t("Enter a prefix")} />}
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}

function ProtoTable({ data }: { data: any }) {
  const protocols: any[] = Array.isArray(data?.protocols) ? data.protocols : [];
  if (protocols.length === 0) return <p className="text-sm text-muted-foreground">{t("No protocols reported.")}</p>;
  return (
    <Table>
      <TableHeader><TableRow><TableHead>{t("Protocol")}</TableHead><TableHead>{t("State")}</TableHead><TableHead>{t("Since")}</TableHead><TableHead>{t("Routes")}</TableHead><TableHead>{t("Routes received")}</TableHead><TableHead>{t("Info")}</TableHead></TableRow></TableHeader>
      <TableBody>
        {protocols.map((p, i) => (
          <TableRow key={i}>
            <TableCell className="font-mono text-xs">{p.name ?? p.neighbor_address}</TableCell>
            <TableCell><Badge variant={p.state === "up" ? "default" : "destructive"}>{p.state ?? "—"}</Badge></TableCell>
            <TableCell className="text-muted-foreground">{p.last_change ?? p.since ?? "—"}</TableCell>
            <TableCell className="tabular-nums">{p.routes ?? "—"} {p.routes_received ? `(${p.routes_received})` : ""}</TableCell>
            <TableCell className="tabular-nums">{p.routes_received ?? "—"}</TableCell>
            <TableCell className="text-muted-foreground">{p.info ?? ""}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function RawJson({ data }: { data: any }) {
  return <pre className="max-h-[40rem] overflow-auto rounded-md bg-muted p-4 font-mono text-xs leading-5">{JSON.stringify(data, null, 2)}</pre>;
}
