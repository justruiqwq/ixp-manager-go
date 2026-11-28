import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, Info } from "lucide-react";
import { toast } from "sonner";
import { api, get } from "@/lib/api";
import { PageHeader, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { t } from "@/i18n";

// Settings screen (upstream SettingsController): edits the .env file through the
// panel definitions of config/ixp_fe_settings.php. One form, one Save button.

interface Field { id: string; config_key: string; dotenv_key: string; type: "text" | "integer" | "textarea" | "radio" | "select"; invert: boolean; name: string; docs_url: string | null; help: string; value: unknown; options?: { type?: string; list?: Record<string, string> } }
interface Panel { id: string; name: string; title: string; fields: Field[] }
interface SettingsData { panels: Panel[]; writable: boolean; last_modified: string; problem: string; country_codes: Record<string, string> }

const NONE = "__none__";

export function SettingsPage() {
  const qc = useQueryClient();
  const { data, isLoading, error } = useQuery<SettingsData>({ queryKey: ["settings"], queryFn: () => get<SettingsData>("/api/v4/ui/settings") });
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string[]>>({});
  useEffect(() => {
    if (!data) return;
    const v: Record<string, string> = {};
    for (const p of data.panels) for (const f of p.fields) {
      v[f.id] = f.type === "radio" ? (f.value ? "1" : "0") : f.value === null || f.value === undefined ? "" : String(f.value);
    }
    setValues(v);
  }, [data]);
  const set = (k: string, val: string) => setValues((p) => ({ ...p, [k]: val }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors({});
    try {
      const r = await api<{ message: string; changes: { new: string[]; changed: string[]; cleared: string[] } }>("/api/v4/ui/settings", { method: "POST", body: values });
      toast.success(t(r.message ?? "Settings have been successfully updated"));
      const n = r.changes?.new?.length ?? 0, c = r.changes?.changed?.length ?? 0, d = r.changes?.cleared?.length ?? 0;
      if (n || c || d) toast.info(t("{new} added, {changed} changed, {cleared} removed in .env", { new: n, changed: c, cleared: d }));
      qc.invalidateQueries({ queryKey: ["settings"] });
      qc.invalidateQueries({ queryKey: ["config"] });
    } catch (err) {
      setErrors(errorBody(err) ?? {});
      toast.error((err as Error).message || t("Validation failed"));
    } finally { setBusy(false); }
  };
  if (isLoading) return <PageHeader title={t("Settings")} />;
  if (error) return <PageHeader title={t("Settings")} description={String((error as Error).message)} />;
  if (!data) return null;
  if (data.problem) {
    return (
      <>
        <PageHeader title={t("Settings")} />
        <CardSection title={t("Compatibility check")}>
          <Alert variant="destructive"><AlertTitle>{t("The .env file cannot be edited from the web interface")}</AlertTitle><AlertDescription>{t(data.problem)}</AlertDescription></Alert>
        </CardSection>
      </>
    );
  }
  const countries = Object.entries(data.country_codes).sort((a, b) => a[1].localeCompare(b[1])) as [string, string][];
  return (
    <>
      <PageHeader title={t("Settings")} description={t("Edit the IXP Manager .env file. Changes take effect immediately for the web interface; background services pick them up on their next run.")} />
      {!data.writable && <Alert className="mb-4"><AlertTitle>{t("Server has no write permissions for .env file. Changes disabled.")}</AlertTitle></Alert>}
      <form onSubmit={submit}>
        <Tabs defaultValue={data.panels[0]?.id}>
          <TabsList className="flex-wrap">
            {data.panels.map((p) => <TabsTrigger key={p.id} value={p.id}>{t(p.title)}</TabsTrigger>)}
          </TabsList>
          {data.panels.map((p) => (
            <TabsContent key={p.id} value={p.id} className="mt-4">
              <CardSection title={t(p.title)}>
                <FieldErrors errors={errors} />
                <div className="grid gap-x-8 gap-y-5 xl:grid-cols-2">
                  {p.fields.map((f) => {
                    const id = `set-${p.id}-${f.id}`;
                    const label = <span>{t(f.name)}{f.docs_url ? <a href={f.docs_url} target="_blank" rel="noreferrer" className="ml-1 inline-block text-muted-foreground hover:text-foreground"><ExternalLink className="inline h-3.5 w-3.5" /></a> : null}</span>;
                    const help = f.help ? <div className="flex items-start gap-1.5 text-xs text-muted-foreground"><Info className="mt-0.5 h-3.5 w-3.5 shrink-0" /><span>{t(f.help)}</span></div> : null;
                    const err = errors[f.id];
                    if (f.type === "radio") {
                      return (
                        <div key={f.id} className="space-y-1.5">
                          <div className="flex items-center gap-2"><Checkbox id={id} checked={values[f.id] === "1"} disabled={busy || !data.writable} onCheckedChange={(x) => set(f.id, x ? "1" : "0")} /><Label htmlFor={id} className="text-sm font-normal">{label}</Label></div>
                          {help}
                          {err && <p className="text-xs text-destructive">{err.join(" ")}</p>}
                        </div>
                      );
                    }
                    if (f.type === "select") {
                      const opts: [string, string][] = f.options?.type === "array" && f.options.list ? Object.entries(f.options.list) : countries.map(([code, name]) => [code, name]);
                      return (
                        <div key={f.id} className="space-y-1.5">
                          <Label htmlFor={id}>{label}</Label>
                          <Select value={values[f.id] || NONE} disabled={busy || !data.writable} onValueChange={(x) => set(f.id, x === NONE ? "" : x)}>
                            <SelectTrigger id={id} aria-label={f.name} className="bg-background"><SelectValue placeholder={t("Select an option")} /></SelectTrigger>
                            <SelectContent>
                              <SelectItem value={NONE}>{t("— none —")}</SelectItem>
                              {opts.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}
                            </SelectContent>
                          </Select>
                          {help}
                          {err && <p className="text-xs text-destructive">{err.join(" ")}</p>}
                        </div>
                      );
                    }
                    if (f.type === "textarea") {
                      return (
                        <div key={f.id} className="space-y-1.5 xl:col-span-2">
                          <Label htmlFor={id}>{label}</Label>
                          <Textarea id={id} rows={3} value={values[f.id] ?? ""} disabled={busy || !data.writable} onChange={(e) => set(f.id, e.target.value)} className="bg-background" />
                          {help}
                          {err && <p className="text-xs text-destructive">{err.join(" ")}</p>}
                        </div>
                      );
                    }
                    return (
                      <div key={f.id} className="space-y-1.5">
                        <Label htmlFor={id}>{label}</Label>
                        <Input id={id} type={f.type === "integer" ? "number" : "text"} value={values[f.id] ?? ""} disabled={busy || !data.writable} onChange={(e) => set(f.id, e.target.value)} className="bg-background" />
                        {help}
                        {err && <p className="text-xs text-destructive">{err.join(" ")}</p>}
                      </div>
                    );
                  })}
                </div>
              </CardSection>
            </TabsContent>
          ))}
        </Tabs>
        <div className="mt-4 flex flex-wrap items-center gap-3">
          <Button type="submit" disabled={busy || !data.writable}>{busy ? t("Saving…") : t("Save Changes")}</Button>
          <span className="text-xs text-muted-foreground"><code>.env</code> {t("last modified")}: {data.last_modified}</span>
        </div>
      </form>
    </>
  );
}
