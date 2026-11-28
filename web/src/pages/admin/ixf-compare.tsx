import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { get, api } from "@/lib/api";
import { PageHeader, CardSection, EmptyState, StatusBadge } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { formatSpeed } from "@/lib/format";
import { t } from "@/i18n";

// IX-F compare (upstream Utils\IxfCompareController): compare two IX-F member
// lists (e.g. PeeringDB vs. your own export) by AS number.

interface Compare { shared: Record<string, { name: string; aspeed: number; bspeed: number }>; aonly: Record<string, { name: string; speed: number }>; bonly: Record<string, { name: string; speed: number }>; sourcea: string; sourceb: string }

export function IxfComparePage() {
  const [a, setA] = useState("");
  const [b, setB] = useState("");
  const [run, setRun] = useState<{ a: string; b: string; n: number } | null>(null);
  const sources = useQuery<{ sources: string[] }>({ queryKey: ["ixf-sources"], queryFn: () => get<{ sources: string[] }>("/api/v4/ui/ixf-compare") });
  const { data, isLoading, error } = useQuery<Compare>({ queryKey: ["ixf-compare", run], queryFn: () => api<Compare>("/api/v4/ui/ixf-compare", { method: "POST", body: { sourcea: run?.a, sourceb: run?.b } }), enabled: !!run });
  const list = sources.data?.sources ?? [];
  const keys = (o: Record<string, unknown>) => Object.keys(o).sort((x, y) => Number(x) - Number(y));
  return (
    <>
      <PageHeader title={t("IX-F Compare")} description={t("Compare the member lists of two IX-F exports by AS number.")} />
      <CardSection title={t("Sources")}>
        <div className="flex flex-wrap items-end gap-3">
          <div className="w-64 space-y-1.5"><Label>{t("Source A")}</Label>
            <Select value={a || "__none__"} onValueChange={(v) => setA(v === "__none__" ? "" : v)}><SelectTrigger aria-label={t("Source A")} className="bg-background"><SelectValue placeholder={t("Select an option")} /></SelectTrigger><SelectContent>{list.map((s) => <SelectItem key={s} value={s}>{s}</SelectItem>)}</SelectContent></Select>
          </div>
          <div className="w-64 space-y-1.5"><Label>{t("Source B")}</Label>
            <Select value={b || "__none__"} onValueChange={(v) => setB(v === "__none__" ? "" : v)}><SelectTrigger aria-label={t("Source B")} className="bg-background"><SelectValue placeholder={t("Select an option")} /></SelectTrigger><SelectContent>{list.map((s) => <SelectItem key={s} value={s}>{s}</SelectItem>)}</SelectContent></Select>
          </div>
          <Button size="sm" disabled={!a || !b || a === b} onClick={() => setRun({ a, b, n: Date.now() })}>{t("Compare")}</Button>
        </div>
      </CardSection>
      {run && (isLoading ? <EmptyState title={t("Loading…")} /> : error ? <EmptyState title={t("Comparison failed")} description={(error as Error).message} /> : data && (
        <div className="mt-4 space-y-4">
          <CardSection title={t("Members in both ({n})", { n: keys(data.shared).length })}>
            {keys(data.shared).length === 0 ? <EmptyState title={t("No results")} /> : (
              <table className="w-full text-sm"><thead><tr className="border-b text-left text-xs text-muted-foreground"><th className="py-1 pr-4">AS</th><th className="py-1 pr-4">{t("Member")}</th><th className="py-1 pr-4 text-right">{data.sourcea}</th><th className="py-1 text-right">{data.sourceb}</th></tr></thead>
                <tbody>{keys(data.shared).map((as) => <tr key={as} className="border-b last:border-b-0"><td className="py-1 pr-4 font-mono text-xs">{as}</td><td className="py-1 pr-4">{data.shared[as].name}</td><td className="py-1 pr-4 text-right font-mono text-xs">{formatSpeed(data.shared[as].aspeed)}</td><td className="py-1 text-right font-mono text-xs">{formatSpeed(data.shared[as].bspeed)}</td></tr>)}</tbody></table>
            )}
          </CardSection>
          <div className="grid gap-4 lg:grid-cols-2">
            <CardSection title={t("Only in {source} ({n})", { source: data.sourcea, n: keys(data.aonly).length })}>
              {keys(data.aonly).length === 0 ? <EmptyState title={t("No results")} /> : <ul className="space-y-1 text-sm">{keys(data.aonly).map((as) => <li key={as} className="flex justify-between"><span>{data.aonly[as].name} <span className="font-mono text-xs text-muted-foreground">AS{as}</span></span><span className="font-mono text-xs">{formatSpeed(data.aonly[as].speed)}</span></li>)}</ul>}
            </CardSection>
            <CardSection title={t("Only in {source} ({n})", { source: data.sourceb, n: keys(data.bonly).length })}>
              {keys(data.bonly).length === 0 ? <EmptyState title={t("No results")} /> : <ul className="space-y-1 text-sm">{keys(data.bonly).map((as) => <li key={as} className="flex justify-between"><span>{data.bonly[as].name} <span className="font-mono text-xs text-muted-foreground">AS{as}</span></span><span className="font-mono text-xs">{formatSpeed(data.bonly[as].speed)}</span></li>)}</ul>}
            </CardSection>
          </div>
        </div>
      ))}
    </>
  );
}
