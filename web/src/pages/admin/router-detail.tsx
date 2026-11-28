import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Copy, Download, Pause, Pencil, Play, RefreshCw } from "lucide-react";
import { get, post } from "@/lib/api";
import type { RouterRow } from "@/lib/types";
import { PageHeader, StatusBadge, DetailList, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Separator } from "@/components/ui/separator";
import { toast } from "sonner";
import { formatDate, formatRelative } from "@/lib/format";
import { t } from "@/i18n";
import { RouterFormDialog } from "@/pages/admin/infra-forms";

export function RouterDetailPage() {
  const { id } = useParams();
  const [editing, setEditing] = useState(false);
  const { data: routers } = useQuery<RouterRow[]>({ queryKey: ["routers"], queryFn: () => get<RouterRow[]>("/api/v4/ui/routers") });
  const r = routers?.find((x) => String(x.id) === id);
  const [config, setConfig] = useState<string | null>(null);
  const [loadingCfg, setLoadingCfg] = useState(false);

  if (!routers) return <Skeleton className="h-64" />;
  if (!r) return <div className="text-sm text-muted-foreground">{t("Router not found.")}</div>;

  const loadConfig = async () => {
    setLoadingCfg(true);
    try {
      const resp = await fetch(`/admin/api/v4/router/gen-config/${encodeURIComponent(r.handle)}`, { credentials: "include" });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      setConfig(await resp.text());
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setLoadingCfg(false);
    }
  };
  const action = async (path: string, ok: string) => {
    try {
      await post(`/admin/api/v4/router/${path}/${encodeURIComponent(r.handle)}`, {});
      toast.success(ok);
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  return (
    <>
      <PageHeader
        title={<span className="flex flex-wrap items-center gap-3">{r.name}<span className="font-mono text-base font-normal text-muted-foreground">{r.handle}</span></span>}
        description={`${r.type_text} · ${r.protocol_text} · ${r.vlan_name}`}
        breadcrumbs={[{ label: t("Routers"), href: "/admin/routers" }, { label: r.handle }]}
        actions={
          <>
            <Button variant="outline" size="sm" asChild><Link to="/admin/routers"><ArrowLeft />{t("Back")}</Link></Button>
            <Button variant="outline" size="sm" onClick={() => setEditing(true)}><Pencil />{t("Edit")}</Button>
            {r.pause_updates ? <Button size="sm" variant="outline" onClick={() => action("resume", "Updates resumed")}><Play />{t("Resume updates")}</Button> : <Button size="sm" variant="outline" onClick={() => action("pause", "Updates paused")}><Pause />{t("Pause updates")}</Button>}
            <Button size="sm" variant="outline" onClick={() => action("updated", "Marked as updated")}><RefreshCw />{t("Mark updated")}</Button>
          </>
        }
      />
      <div className="grid gap-4 lg:grid-cols-3">
        <CardSection title={t("Router")}>
          <DetailList items={[
            { label: t("Type"), value: r.type_text },
            { label: t("Protocol"), value: r.protocol_text },
            { label: t("ASN"), value: `AS${r.asn}` },
            { label: t("Router ID"), value: <span className="font-mono text-xs">{r.router_id}</span> },
            { label: t("Peering IP"), value: <span className="font-mono text-xs">{r.peering_ip}</span> },
            { label: t("VLAN"), value: `${r.vlan_name} (tag ${r.vlan_tag})` },
            { label: t("Software"), value: `${r.software_text}${r.software_version ? ` ${r.software_version}` : ""}` },
            { label: t("Template"), value: <span className="font-mono text-xs">{r.template}</span> },
            { label: t("Management host"), value: r.mgmt_host },
            { label: t("API"), value: r.api ? <span className="font-mono text-xs">{r.api}</span> : "—" },
            { label: t("LG access"), value: r.lg_access === 0 ? t("Public") : r.lg_access === 3 ? t("Superuser") : `Privilege ≥ ${r.lg_access}` },
          ]} />
        </CardSection>
        <CardSection title={t("Options")}>
          <DetailList items={[
            { label: t("RPKI"), value: r.rpki ? t("Enabled") : t("Disabled") },
            { label: t("Large communities"), value: r.bgp_lc ? t("Enabled") : t("Disabled") },
            { label: t("RFC1997 passthru"), value: r.rfc1997_passthru ? t("Enabled") : t("Disabled") },
            { label: t("Skip MD5"), value: r.skip_md5 ? t("Yes") : t("No") },
            { label: t("Quarantine"), value: r.quarantine ? <StatusBadge tone="warning">{t("Yes")}</StatusBadge> : t("No") },
            { label: t("Updates"), value: r.pause_updates ? <StatusBadge tone="secondary">{t("Paused")}</StatusBadge> : r.updating ? <StatusBadge tone="default">{t("In progress")}</StatusBadge> : t("Active") },
          ]} />
        </CardSection>
        <CardSection title={t("Update state")}>
          <DetailList items={[
            { label: t("Last updated"), value: r.last_updated ? `${formatRelative(r.last_updated)} (${formatDate(r.last_updated, true)})` : t("never") },
            { label: t("Update started"), value: r.last_update_started ? formatRelative(r.last_update_started) : "—" },
          ]} />
          <Separator className="my-4" />
          <Button size="sm" onClick={loadConfig} disabled={loadingCfg}>{loadingCfg ? t("Generating…") : t("Generate configuration")}</Button>
          {config !== null && (
            <div className="mt-4 flex gap-2">
              <Button size="sm" variant="outline" onClick={() => { navigator.clipboard.writeText(config); toast.success(t("Copied to clipboard")); }}><Copy />{t("Copy")}</Button>
              <Button size="sm" variant="outline" asChild><a href={`/admin/api/v4/router/gen-config/${encodeURIComponent(r.handle)}`} download={`${r.handle}.conf`}><Download />{t("Download")}</a></Button>
            </div>
          )}
        </CardSection>
      </div>
      {config !== null && (
        <CardSection title={t("Configuration")} className="mt-4">
          <pre className="max-h-[36rem] overflow-auto rounded-md bg-muted p-4 font-mono text-xs leading-5">{config}</pre>
        </CardSection>
      )}
      <RouterFormDialog open={editing} router={r as unknown as Record<string, unknown>} onClose={() => setEditing(false)} />
    </>
  );
}
