import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, CheckCircle2, ExternalLink, Info, Lightbulb, RefreshCw, XCircle } from "lucide-react";
import { get } from "@/lib/api";
import { PageHeader, CardSection, StatusBadge } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { t } from "@/i18n";

// Validation suites (upstream ValidationController): on-demand checks of the
// installation, configuration, security settings and scheduled tasks.

interface Result { message: string; severity: "debug" | "info" | "suggestion" | "warning" | "error"; additional_info: { type: "text" | "url"; text: string; url?: string }[]; docs_url: string | null; settings_url: string | null }
interface Suite { name: string; description: string; results: Result[]; software: { name: string; version: string }[] }

function tone(sev: string): "success" | "secondary" | "destructive" | "warning" | "default" | "outline" {
  switch (sev) {
    case "info": return "success";
    case "warning": return "warning";
    case "error": return "destructive";
    case "suggestion": return "outline";
    default: return "secondary";
  }
}
function Icon({ sev }: { sev: string }) {
  switch (sev) {
    case "info": return <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-green-600" />;
    case "warning": return <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" />;
    case "error": return <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-red-600" />;
    case "suggestion": return <Lightbulb className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />;
    default: return <Info className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />;
  }
}

export function ValidationPage() {
  const [nonce, setNonce] = useState(0);
  const { data, isLoading, isFetching, refetch } = useQuery<{ suites: Suite[] }>({ queryKey: ["validation", nonce], queryFn: () => get<{ suites: Suite[] }>("/api/v4/ui/validation"), staleTime: 0 });
  const suites = data?.suites ?? [];
  const counts = { error: 0, warning: 0 };
  for (const s of suites) for (const r of s.results) if (r.severity === "error") counts.error++; else if (r.severity === "warning") counts.warning++;
  return (
    <>
      <PageHeader title={t("Validation")} description={t("Run IXP Manager's validation suites to check your installation and configuration.")} actions={<Button size="sm" onClick={() => refetch()} disabled={isFetching}><RefreshCw className={isFetching ? "animate-spin" : ""} />{t("Re-run")}</Button>} />
      {(counts.error > 0 || counts.warning > 0) && !isFetching && (
        <div className="mb-4 flex gap-2">
          {counts.error > 0 && <StatusBadge tone="destructive">{t("{n} errors", { n: counts.error })}</StatusBadge>}
          {counts.warning > 0 && <StatusBadge tone="warning">{t("{n} warnings", { n: counts.warning })}</StatusBadge>}
        </div>
      )}
      <div className="space-y-4">
        {suites.map((s) => (
          <CardSection key={s.name} title={s.name} description={s.description} actions={s.software.length > 0 ? <div className="flex flex-wrap gap-2">{s.software.map((sw) => <StatusBadge key={sw.name} tone="secondary">{sw.name}: {sw.version}</StatusBadge>)}</div> : undefined}>
            {isLoading && !s.results.length ? <div className="text-sm text-muted-foreground">{t("Loading…")}</div> : s.results.length === 0 ? <div className="text-sm text-muted-foreground">{t("No checks produced results.")}</div> : (
              <ul className="space-y-3">
                {s.results.map((r, i) => (
                  <li key={i} className="flex gap-2 text-sm">
                    <Icon sev={r.severity} />
                    <div className="space-y-1">
                      <div>{r.message}</div>
                      {(r.additional_info?.length ?? 0) > 0 && (
                        <ul className="space-y-0.5 pl-3 text-xs text-muted-foreground">
                          {r.additional_info.map((a, j) => <li key={j}>{a.type === "url" ? <a href={a.url} className="hover:underline">{a.text}</a> : a.text}</li>)}
                        </ul>
                      )}
                      <div className="flex gap-3 text-xs">
                        {r.docs_url && <a href={r.docs_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 hover:underline">{t("Documentation")}<ExternalLink className="h-3 w-3" /></a>}
                        {r.settings_url && <a href={r.settings_url} className="inline-flex items-center gap-1 hover:underline">{t("Settings")}</a>}
                      </div>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </CardSection>
        ))}
      </div>
    </>
  );
}
