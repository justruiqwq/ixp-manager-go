import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, ExternalLink } from "lucide-react";
import { get } from "@/lib/api";
import { PageHeader, DataTable, EmptyState, StatusBadge, CardSection, DetailList, SearchInput } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { formatDate } from "@/lib/format";
import { t } from "@/i18n";
import { useSession } from "@/context/session";

// Change log viewer (upstream LogController) and login history (LoginHistoryController).

export interface LogEntry { id: number; user_id: number | null; model: string; model_id: number | null; action: string; message: string; models: { new?: Record<string, unknown> | null; old?: Record<string, unknown> | null; changed?: Record<string, unknown> | null } | null; created_at: string; username: string }
interface LogsData { logs: LogEntry[]; models: string[]; users: { user_id: number; username: string }[]; total: number; per_page: number; current_page: number; last_page: number; filters: { model: string; model_id: string; user: string; action: string; created_at: string } }

function actionTone(a: string): "success" | "warning" | "destructive" {
  return a === "CREATED" ? "success" : a === "UPDATED" ? "warning" : "destructive";
}

/** Renders an attribute map as the key/value table used by the log view. */
function AttrTable({ attrs, changed, title }: { attrs: Record<string, unknown> | null | undefined; changed?: Record<string, unknown> | null; title: string }) {
  if (!attrs) return <div className="text-sm text-muted-foreground">{t("— none —")}</div>;
  const keys = Object.keys(attrs).sort();
  return (
    <div>
      <div className="mb-2 text-sm font-medium">{title}</div>
      <div className="overflow-hidden rounded-md border">
        <table className="w-full text-xs">
          <tbody>
            {keys.map((k) => (
              <tr key={k} className="border-b last:border-b-0">
                <td className="bg-muted/50 px-2 py-1 font-mono">{k}</td>
                <td className="px-2 py-1 font-mono break-all">{attrs[k] === null || attrs[k] === undefined ? <span className="text-muted-foreground">NULL</span> : typeof attrs[k] === "object" ? JSON.stringify(attrs[k]) : String(attrs[k])}</td>
                {changed && <td className="w-8 px-2 py-1 text-center">{k in changed ? <span className="font-medium text-amber-600">•</span> : null}</td>}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function LogViewDialog({ id, onClose }: { id: number | null; onClose: () => void }) {
  const { data } = useQuery<LogEntry>({ queryKey: ["log", id], queryFn: () => get<LogEntry>(`/api/v4/ui/logs/${id}`), enabled: !!id });
  return (
    <Dialog open={!!id} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("Log entry")} #{id}</DialogTitle></DialogHeader>
        {data && (
          <div className="space-y-4">
            <DetailList items={[
              { label: t("Model"), value: <span className="font-mono">{data.model}</span> },
              { label: t("Model ID"), value: data.model_id },
              { label: t("Action"), value: <StatusBadge tone={actionTone(data.action)}>{data.action}</StatusBadge> },
              { label: t("User"), value: data.user_id ? <Link className="hover:underline" to={`/admin/users?u=${data.user_id}`}>{data.username || `#${data.user_id}`}</Link> : "—" },
              { label: t("Created"), value: formatDate(data.created_at) },
            ]} />
            <div className="rounded-md bg-muted p-3 font-mono text-xs break-all">{data.message}</div>
            {data.action === "UPDATED" && data.models?.changed && Object.keys(data.models.changed).length > 0 && (
              <CardSection title={t("Changed")}>
                <div className="grid gap-3 sm:grid-cols-2">
                  {Object.entries(data.models.changed).map(([k, v]) => (
                    <div key={k} className="rounded border p-2 text-xs">
                      <div className="font-mono font-medium">{k}</div>
                      <div className="font-mono text-muted-foreground line-through">{String(data.models?.old?.[k] ?? "NULL")}</div>
                      <div className="font-mono">{typeof v === "object" ? JSON.stringify(v) : String(v)}</div>
                    </div>
                  ))}
                </div>
              </CardSection>
            )}
            <div className="grid gap-4 lg:grid-cols-2">
              {data.action !== "CREATED" && <AttrTable attrs={data.models?.old} changed={data.models?.changed} title={t("Old")} />}
              {data.action !== "DELETED" && <AttrTable attrs={data.models?.new} changed={data.models?.changed} title={t("New")} />}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

export function LogsPage() {
  const navigate = useNavigate();
  const { search } = useLocation();
  const params = new URLSearchParams(search);
  const [f, setF] = useState({ model: params.get("model") ?? "", model_id: params.get("model_id") ?? "", user: params.get("user") ?? "", action: params.get("action") ?? "", created_at: params.get("created_at") ?? "" });
  const page = Number(params.get("page") ?? "1") || 1;
  const qs = new URLSearchParams({ ...Object.fromEntries(Object.entries(f).filter(([, v]) => v !== "")), page: String(page) }).toString();
  const { data, isLoading } = useQuery<LogsData>({ queryKey: ["logs", qs], queryFn: () => get<LogsData>(`/api/v4/ui/logs?${qs}`) });
  const [view, setView] = useState<number | null>(null);
  const apply = (next: Partial<typeof f>, p = 1) => {
    const merged = { ...f, ...next };
    setF(merged);
    const q = new URLSearchParams({ ...Object.fromEntries(Object.entries(merged).filter(([, v]) => v !== "")), ...(p > 1 ? { page: String(p) } : {}) }).toString();
    navigate(`/admin/logs${q ? `?${q}` : ""}`);
  };
  const Fld = ({ label, children }: { label: string; children: React.ReactNode }) => <div className="space-y-1.5"><Label className="text-xs">{label}</Label>{children}</div>;
  const cols = [
    { accessorKey: "created_at", header: t("Created"), cell: ({ row }: any) => <span className="text-xs text-muted-foreground">{formatDate(row.original.created_at)}</span> },
    { accessorKey: "model", header: t("Model"), cell: ({ row }: any) => <span className="font-medium">{row.original.model}</span> },
    { accessorKey: "model_id", header: t("Model ID") },
    { accessorKey: "action", header: t("Action"), cell: ({ row }: any) => <StatusBadge tone={actionTone(row.original.action)}>{row.original.action}</StatusBadge> },
    { accessorKey: "username", header: t("User"), cell: ({ row }: any) => row.original.username || "—" },
    { accessorKey: "message", header: t("Message"), enableSorting: false, cell: ({ row }: any) => <span className="block max-w-md truncate font-mono text-xs text-muted-foreground">{row.original.message}</span> },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }: any) => <Button variant="ghost" size="icon-sm" title={t("View")} onClick={() => setView(row.original.id)}><ExternalLink /></Button> },
  ];
  return (
    <>
      <PageHeader title={t("Logs")} description={t("Audit trail of changes to customers, interfaces, routers and other objects.")} />
      <CardSection title={t("Filter")}>
        <div className="grid gap-3 md:grid-cols-6">
          <Fld label={t("Model")}>
            <Select value={f.model || "__any__"} onValueChange={(v) => apply({ model: v === "__any__" ? "" : v })}>
              <SelectTrigger aria-label={t("Model")} className="bg-background"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__any__">{t("Any model")}</SelectItem>
                {(data?.models ?? (f.model ? [f.model] : [])).map((m) => <SelectItem key={m} value={m}>{m}</SelectItem>)}
              </SelectContent>
            </Select>
          </Fld>
          <Fld label={t("Model ID")}><Input value={f.model_id} onChange={(e) => setF({ ...f, model_id: e.target.value })} onKeyDown={(e) => e.key === "Enter" && apply({})} className="bg-background" /></Fld>
          <Fld label={t("User")}>
            <Select value={f.user || "__any__"} onValueChange={(v) => apply({ user: v === "__any__" ? "" : v })}>
              <SelectTrigger aria-label={t("User")} className="bg-background"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__any__">{t("Any user")}</SelectItem>
                {(data?.users ?? []).filter((u) => u.username).map((u) => <SelectItem key={u.user_id} value={u.username}>{u.username}</SelectItem>)}
              </SelectContent>
            </Select>
          </Fld>
          <Fld label={t("Action")}>
            <Select value={f.action || "__any__"} onValueChange={(v) => apply({ action: v === "__any__" ? "" : v })}>
              <SelectTrigger aria-label={t("Action")} className="bg-background"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="__any__">{t("Any action")}</SelectItem>
                {["CREATED", "UPDATED", "DELETED"].map((a) => <SelectItem key={a} value={a}>{t(a)}</SelectItem>)}
              </SelectContent>
            </Select>
          </Fld>
          <Fld label={t("Created at")}><Input placeholder="YYYY-MM-DD" value={f.created_at} onChange={(e) => setF({ ...f, created_at: e.target.value })} onKeyDown={(e) => e.key === "Enter" && apply({})} className="bg-background font-mono" /></Fld>
          <div className="flex items-end gap-2">
            <Button type="button" size="sm" onClick={() => apply({})}>{t("Filter")}</Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => { setF({ model: "", model_id: "", user: "", action: "", created_at: "" }); navigate("/admin/logs"); }}>{t("Reset")}</Button>
          </div>
        </div>
      </CardSection>
      <div className="mt-4">
        <DataTable columns={cols as any} data={data?.logs ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No log entries")} />} rowClassName={() => "cursor-pointer"} onRowClick={(row) => setView(row.id)} />
        {data && data.total > data.per_page && (
          <div className="mt-3 flex items-center justify-between text-sm">
            <span className="text-muted-foreground">{t("{from}–{to} of {total}", { from: (data.current_page - 1) * data.per_page + 1, to: Math.min(data.current_page * data.per_page, data.total), total: data.total })}</span>
            <div className="flex items-center gap-1">
              <Button variant="outline" size="icon-sm" disabled={data.current_page <= 1} onClick={() => apply({}, data.current_page - 1)}><ChevronLeft /></Button>
              <span>{data.current_page} / {data.last_page}</span>
              <Button variant="outline" size="icon-sm" disabled={data.current_page >= data.last_page} onClick={() => apply({}, data.current_page + 1)}><ChevronRight /></Button>
            </div>
          </div>
        )}
      </div>
      <LogViewDialog id={view} onClose={() => setView(null)} />
    </>
  );
}

// ---------------------------------------------------------------------------
// Login history
// ---------------------------------------------------------------------------

export interface LoginHistoryRow { id: number; c2u_id: number; username: string; email: string; cust_id: number; cust_name: string; last_login_via: string | null; last_login_date: string | null }

export function LoginHistoryPage() {
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const { data, isLoading } = useQuery<LoginHistoryRow[]>({ queryKey: ["login-history"], queryFn: () => get<LoginHistoryRow[]>("/api/v4/ui/login-history") });
  const rows = (data ?? []).filter((r) => !q || [r.username, r.email, r.cust_name].some((x) => x?.toLowerCase().includes(q.toLowerCase())));
  const cols = [
    { accessorKey: "username", header: t("Username"), cell: ({ row }: any) => <span className="font-medium">{row.original.username}</span> },
    { accessorKey: "email", header: t("Email") },
    { accessorKey: "cust_name", header: t("Customer"), cell: ({ row }: any) => <Link className="hover:underline" to={`/admin/customers/${row.original.cust_id}`}>{row.original.cust_name}</Link> },
    { accessorKey: "last_login_via", header: t("Via"), cell: ({ row }: any) => row.original.last_login_via || "—" },
    { accessorKey: "last_login_date", header: t("Last login"), cell: ({ row }: any) => row.original.last_login_date ? formatDate(row.original.last_login_date) : <span className="text-muted-foreground">{t("Never")}</span> },
  ];
  return (
    <>
      <PageHeader title={t("Login history")} description={t("Last login per user / customer membership. Click a row for the full history.")} />
      <DataTable columns={cols as any} data={rows} empty={<EmptyState title={isLoading ? t("Loading…") : t("No login history")} />} toolbar={<SearchInput value={q} onChange={setQ} />} rowClassName={() => "cursor-pointer"} onRowClick={(row) => navigate(`/admin/login-history/${row.id}`)} />
    </>
  );
}

export function LoginHistoryUserPage() {
  const { id } = useParams();
  const [limit, setLimit] = useState("50");
  const { data, isLoading } = useQuery<{ user: { id: number; username: string; email: string; name: string }; histories: { id: number; ip: string; at: string; via: string; cust_name: string }[]; memberships: { id: number; customer_id: number; privs: number }[] }>({ queryKey: ["login-history", id, limit], queryFn: () => get(`/api/v4/ui/login-history/${id}?limit=${limit}`), enabled: !!id });
  const cols = [
    { accessorKey: "at", header: t("Date"), cell: ({ row }: any) => formatDate(row.original.at) },
    { accessorKey: "ip", header: t("IP"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.ip}</span> },
    { accessorKey: "via", header: t("Via") },
    { accessorKey: "cust_name", header: t("Customer") },
  ];
  return (
    <>
      <PageHeader title={data ? data.user.username : t("Login history")} description={t("Login history")} actions={<Button variant="outline" size="sm" asChild><Link to="/admin/login-history"><ChevronLeft />{t("Back")}</Link></Button>} />
      {data && (
        <div className="grid gap-4 lg:grid-cols-3">
          <CardSection title={t("User")}>
            <DetailList items={[{ label: t("Username"), value: data.user.username }, { label: t("Email"), value: data.user.email }, { label: t("Name"), value: data.user.name || "—" }, { label: t("Logins shown"), value: data.histories.length }]} />
            <div className="mt-3 flex items-center gap-2">
              <Label className="text-xs">{t("Limit")}</Label>
              <Select value={limit} onValueChange={setLimit}>
                <SelectTrigger aria-label={t("Limit")} className="w-32 bg-background"><SelectValue /></SelectTrigger>
                <SelectContent>{["10", "25", "50", "100", "0"].map((l) => <SelectItem key={l} value={l}>{l === "0" ? t("All") : l}</SelectItem>)}</SelectContent>
              </Select>
            </div>
          </CardSection>
          <div className="lg:col-span-2">
            <DataTable columns={cols as any} data={data.histories} empty={<EmptyState title={isLoading ? t("Loading…") : t("No logins recorded")} />} />
          </div>
        </div>
      )}
    </>
  );
}
