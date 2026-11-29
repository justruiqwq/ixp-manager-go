import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { api, get, post } from "@/lib/api";
import { PageHeader, CardSection, EmptyState, DataTable } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { useSession } from "@/context/session";
import { formatDate } from "@/lib/format";
import { t } from "@/i18n";

// ixpmanager.org registration, static content pages, filtered prefixes,
// weathermaps and the unread customer notes list.

// ---------------------------------------------------------------------------
// IXP registration (admin/ixp-registration)
// ---------------------------------------------------------------------------

interface Infra { id: number; name: string; shortname: string; country: string; peeringdbid: number; ixfid: number }
interface RegData { infrastructures: Infra[]; check_error: string; website: string; ixpmurl: string; countries: Record<string, string>; identity: { orgname: string; email: string; name: string } }

export function IxpRegistrationPage() {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<RegData>({ queryKey: ["ixp-registration"], queryFn: () => get<RegData>("/api/v4/ui/ixp-registration") });
  const [v, setV] = useState<{ website: string; ixpmurl: string; since: string; submitted_by_name: string; submitted_by_email: string; submitted_by_ml: boolean; infrastructure: Record<string, Record<string, string>> }>({ website: "", ixpmurl: "", since: "", submitted_by_name: "", submitted_by_email: "", submitted_by_ml: false, infrastructure: {} });
  const [errors, setErrors] = useState<Record<string, string[]>>({});
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    if (!data || loaded) return;
    setLoaded(true);
    const infra: Record<string, Record<string, string>> = {};
    for (const i of data.infrastructures) infra[String(i.id)] = { register: "1", fullname: i.name, shortname: i.shortname, country: i.country, city: "", peeringdbid: String(i.peeringdbid || ""), ixfid: String(i.ixfid || ""), gpsx: "", gpsy: "" };
    setV({ website: data.website, ixpmurl: data.ixpmurl, since: "", submitted_by_name: data.identity.name, submitted_by_email: data.identity.email, submitted_by_ml: false, infrastructure: infra });
  }, [data, loaded]);
  const setI = (id: string, k: string, val: string) => setV((p) => ({ ...p, infrastructure: { ...p.infrastructure, [id]: { ...p.infrastructure[id], [k]: val } } }));
  const countries = Object.entries(data?.countries ?? {}).sort((a, b) => a[0].localeCompare(b[0])) as [string, string][];
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors({});
    try {
      const r = await api<{ message: string }>("/api/v4/ui/ixp-registration", { method: "POST", body: v });
      toast.success(t(r.message ?? "Registration received!"));
      qc.invalidateQueries({ queryKey: ["ixp-registration"] });
    } catch (err) { setErrors(errorBody(err) ?? {}); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  if (isLoading) return <PageHeader title={t("Register your IXP")} />;
  if (data && data.infrastructures.length === 0) return <><PageHeader title={t("Register your IXP")} /><EmptyState title={data.check_error ? t("Could not connect to IXP Manager website to check for registration") : t("No infrastructures need to be registered")} action={<a className="text-sm hover:underline" href="https://www.ixpmanager.org/community/users" target="_blank" rel="noreferrer">ixpmanager.org</a>} /></>;
  const F = ({ label, k, type = "text", required }: { label: string; k: "website" | "ixpmurl" | "since" | "submitted_by_name" | "submitted_by_email"; type?: string; required?: boolean }) => <div className="space-y-1.5"><Label htmlFor={`reg-${k}`}>{label}{required && <span className="text-destructive"> *</span>}</Label><Input id={`reg-${k}`} type={type} value={v[k]} onChange={(e) => setV({ ...v, [k]: e.target.value })} className="bg-background" />{errors[k] && <p className="text-xs text-destructive">{errors[k].join(" ")}</p>}</div>;
  return (
    <>
      <PageHeader title={t("Register your IXP")} description={t("Register your infrastructures on ixpmanager.org so other IXPs can find you. IX-F export must not exclude them.")} />
      <form onSubmit={submit} className="space-y-4">
        <CardSection title={t("Your IXP")}>
          <FieldErrors errors={errors} />
          <div className="grid gap-4 sm:grid-cols-2">
            <F label={t("Website")} k="website" required />
            <F label={t("IXP Manager URL")} k="ixpmurl" />
            <F label={t("IXP active since (year)")} k="since" />
            <F label={t("Submitted by name")} k="submitted_by_name" />
            <F label={t("Submitted by email")} k="submitted_by_email" />
            <div className="flex items-center gap-2 pt-6"><Checkbox id="reg-ml" checked={v.submitted_by_ml} onCheckedChange={(x) => setV({ ...v, submitted_by_ml: !!x })} /><Label htmlFor="reg-ml" className="text-sm font-normal">{t("Subscribe the submitter to the IXP Manager mailing list")}</Label></div>
          </div>
        </CardSection>
        {data!.infrastructures.map((i) => {
          const f = v.infrastructure[String(i.id)] ?? {};
          return (
            <CardSection key={i.id} title={<span className="flex items-center gap-3"><Checkbox checked={f.register === "1"} onCheckedChange={(x) => setI(String(i.id), "register", x ? "1" : "")} /><span className="underline decoration-dotted decoration-2 underline-offset-4">{i.name}</span></span>}>
              {f.register === "1" && (
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-full`}>{t("Full name")} <span className="text-destructive">*</span></Label><Input id={`reg-${i.id}-full`} value={f.fullname ?? ""} onChange={(e) => setI(String(i.id), "fullname", e.target.value)} className="bg-background" />{errors.fullname && <p className="text-xs text-destructive">{errors.fullname.join(" ")}</p>}</div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-short`}>{t("Short name")} <span className="text-destructive">*</span></Label><Input id={`reg-${i.id}-short`} maxLength={30} value={f.shortname ?? ""} onChange={(e) => setI(String(i.id), "shortname", e.target.value)} className="bg-background" />{errors.shortname && <p className="text-xs text-destructive">{errors.shortname.join(" ")}</p>}</div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-city`}>{t("City")}</Label><Input id={`reg-${i.id}-city`} maxLength={30} value={f.city ?? ""} onChange={(e) => setI(String(i.id), "city", e.target.value)} className="bg-background" /></div>
                  <div className="space-y-1.5"><Label>{t("Country")} <span className="text-destructive">*</span></Label>
                    <Select value={f.country || "__none__"} onValueChange={(x) => setI(String(i.id), "country", x === "__none__" ? "" : x)}><SelectTrigger aria-label={t("Country")} className="bg-background"><SelectValue /></SelectTrigger><SelectContent className="max-h-64">{countries.map(([n, c]) => <SelectItem key={c} value={c}>{n} ({c})</SelectItem>)}</SelectContent></Select>
                    {errors.country && <p className="text-xs text-destructive">{errors.country.join(" ")}</p>}
                  </div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-pdb`}>{t("PeeringDB IX ID")}</Label><Input id={`reg-${i.id}-pdb`} value={f.peeringdbid ?? ""} onChange={(e) => setI(String(i.id), "peeringdbid", e.target.value)} className="bg-background" /></div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-ixf`}>{t("IX-F IX ID")}</Label><Input id={`reg-${i.id}-ixf`} value={f.ixfid ?? ""} onChange={(e) => setI(String(i.id), "ixfid", e.target.value)} className="bg-background" /></div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-gx`}>{t("GPS longitude")}</Label><Input id={`reg-${i.id}-gx`} placeholder="-6.2587" value={f.gpsx ?? ""} onChange={(e) => setI(String(i.id), "gpsx", e.target.value)} className="bg-background" /></div>
                  <div className="space-y-1.5"><Label htmlFor={`reg-${i.id}-gy`}>{t("GPS latitude")}</Label><Input id={`reg-${i.id}-gy`} placeholder="53.3512" value={f.gpsy ?? ""} onChange={(e) => setI(String(i.id), "gpsy", e.target.value)} className="bg-background" /></div>
                </div>
              )}
            </CardSection>
          );
        })}
        <div className="flex items-center gap-3">
          <Button type="submit" disabled={busy}>{busy ? t("Submitting…") : t("Submit")}</Button>
          <a className="inline-flex items-center gap-1 text-xs hover:underline" href="https://www.ixpmanager.org/community/users/submit" target="_blank" rel="noreferrer">{t("Manual registration form")}<ExternalLink className="h-3 w-3" /></a>
        </div>
      </form>
    </>
  );
}

// ---------------------------------------------------------------------------
// Static content pages
// ---------------------------------------------------------------------------

export function ContentPage({ publicPage }: { publicPage?: boolean }) {
  const { priv, page } = useParams();
  const p = publicPage ? "0" : priv ?? "0";
  const name = page ?? "";
  const { data, isLoading, error } = useQuery<{ html: string; title: string }>({ queryKey: ["content", p, name], queryFn: () => get<{ html: string; title: string }>(`/api/v4/ui/content/${p}/${name}`) });
  if (isLoading) return <PageHeader title={t("Loading…")} />;
  if (error || !data) return <><PageHeader title={t("Page not found")} /><EmptyState title={t("Requested page not found")} action={<Link className="text-sm hover:underline" to="/dashboard">{t("Back to dashboard")}</Link>} /></>;
  return (
    <>
      <PageHeader title={t(data.title)} />
      <CardSection>
        <div className="prose prose-sm max-w-none text-sm [&_a]:text-primary [&_a]:underline [&_h3]:mt-4 [&_h3]:text-base [&_h3]:font-semibold [&_.alert]:mb-3 [&_.alert]:rounded-md [&_.alert]:border [&_.alert]:p-3 [&_.alert-danger]:bg-destructive/10 [&_.alert-info]:bg-info/10" dangerouslySetInnerHTML={{ __html: data.html }} />
      </CardSection>
    </>
  );
}

// ---------------------------------------------------------------------------
// Filtered prefixes (member-facing)
// ---------------------------------------------------------------------------

interface FP { prefix: string; reasons: string[]; routers: string[]; found_at: Record<string, string> }
export function FilteredPrefixesPage() {
  const { cust } = useParams();
  const { user } = useSession();
  const custId = cust ?? String(user?.customer_id);
  const { data, isLoading, isFetching, refetch } = useQuery<{ customer: { formatted_name: string }; prefixes: FP[]; error: string; cached_at: string }>({ queryKey: ["filtered-prefixes", custId], queryFn: () => get(`/api/v4/ui/filtered-prefixes/${custId}`), enabled: !!custId });
  const reset = async () => { try { await get(`/api/v4/ui/filtered-prefixes/${custId}?reset_cache=1`); refetch(); } catch (e) { toast.error((e as Error).message); } };
  const cols = [
    { accessorKey: "prefix", header: t("Prefix"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.prefix}</span> },
    { accessorKey: "reasons", header: t("Reason (large community)"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.reasons?.join(", ")}</span> },
    { accessorKey: "routers", header: t("Routers where filtered"), cell: ({ row }: any) => row.original.routers?.join(", ") },
  ];
  return (
    <>
      <PageHeader title={t("Filtered prefixes")} description={data?.customer.formatted_name} actions={<Button variant="outline" size="sm" onClick={reset} disabled={isFetching}><RefreshCw className={isFetching ? "animate-spin" : ""} />{t("Refresh")}</Button>} />
      <p className="mb-4 text-sm text-muted-foreground">{t("Prefixes from your network that the route servers filtered in the last check (large community 1101). Requires Bird's Eye on the route servers.")}</p>
      {data?.error ? <EmptyState title={t("Could not fetch filtered prefixes")} description={data.error} /> : isLoading || isFetching ? <EmptyState title={t("Fetching filtered prefixes from the route servers…")} /> : <DataTable columns={cols as any} data={data?.prefixes ?? []} empty={<EmptyState title={t("No filtered prefixes found")} />} />}
      {data?.cached_at && <p className="mt-2 text-xs text-muted-foreground">{t("Checked")}: {formatDate(data.cached_at, true)}</p>}
    </>
  );
}

// ---------------------------------------------------------------------------
// Weathermap
// ---------------------------------------------------------------------------

interface WM { id: number; name: string; menu: string; url: string; width: number; height: number }

export function WeathermapPage() {
  const { id } = useParams();
  const { data: wms } = useQuery<WM[]>({ queryKey: ["weathermaps"], queryFn: () => get<WM[]>("/api/v4/ui/weathermaps") });
  const wm = (wms ?? []).find((x) => String(x.id) === id) ?? (wms ?? [])[0];
  if (!wm) return <><PageHeader title={t("Weathermap")} /><EmptyState title={t("No weathermap configured")} /></>;
  return (
    <>
      <PageHeader title={wm.name} description={(wms ?? []).length > 1 ? <span className="flex gap-3">{wms!.map((x) => <Link key={x.id} className={`hover:underline ${String(x.id) === id ? "font-medium" : ""}`} to={`/weathermap/${x.id}`}>{x.menu}</Link>)}</span> : undefined} />
      <CardSection>
        <iframe src={wm.url} title={wm.name} width={wm.width} height={wm.height} className="max-w-full border-0" />
      </CardSection>
    </>
  );
}

// ---------------------------------------------------------------------------
// Unread customer notes (user menu)
// ---------------------------------------------------------------------------

export function UnreadNotesPage() {
  const qc = useQueryClient();
  const { data, isLoading, refetch } = useQuery<{ notes: { cust_id: number; name: string; shortname: string; latest: string }[] }>({ queryKey: ["unread-notes"], queryFn: () => get("/api/v4/ui/customer-note/unread-notes") });
  const readAll = async () => {
    try { const r = await post<{ message: string }>("/api/v4/ui/customer-note/read-all"); toast.success(t(r.message ?? "All notes have been mark as read.")); qc.invalidateQueries({ queryKey: ["unread-notes"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const cols = [
    { accessorKey: "name", header: t("Customer"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/admin/customers/${row.original.cust_id}?tab=notes`}>{row.original.name}</Link> },
    { accessorKey: "shortname", header: t("Short name") },
    { accessorKey: "latest", header: t("Latest note"), cell: ({ row }: any) => formatDate(row.original.latest, true) },
  ];
  return (
    <>
      <PageHeader title={t("Unread notes")} description={t("Customers whose notes changed since you last read them.")} actions={<><Button variant="outline" size="sm" onClick={() => refetch()}><RefreshCw />{t("Refresh")}</Button><Button size="sm" onClick={readAll}>{t("Mark all as read")}</Button></>} />
      <DataTable columns={cols as any} data={data?.notes ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No unread notes")} />} />
    </>
  );
}
