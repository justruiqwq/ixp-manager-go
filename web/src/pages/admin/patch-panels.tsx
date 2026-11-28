import { useId, useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Download, Eye, File as FileIcon, Pencil, Plus, Split, Trash2, MoveRight, Upload, Lock, Unlock, Mail } from "lucide-react";
import { PortEmailDialog, PPP_EMAIL_TYPES } from "@/pages/admin/patch-panel-email";
import { toast } from "sonner";
import { api, get, post } from "@/lib/api";
import { PageHeader, StatusBadge, EmptyState, CardSection, DetailList, SearchInput } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { formatDate } from "@/lib/format";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// ---------------------------------------------------------------------------
// Patch panels (upstream: admin/patch-panel, admin/patch-panel-port, patch-panel-port/view)
// ---------------------------------------------------------------------------

export const PPP_STATES: Record<number, string> = { 1: "Available", 2: "Awaiting X-Connect", 3: "Connected", 4: "Awaiting Cease", 5: "Ceased", 6: "Broken", 7: "Reserved", 8: "Prewired", 999: "Other" };
export const PPP_ALLOCATED = [2, 3, 4];
export const PPP_INITIAL = [1, 7, 999, 2];
const CHARGEABLES: Record<number, string> = { 1: "Yes", 2: "No", 3: "Half", 4: "Other" };
const OWNED_BY: Record<number, string> = { 1: "Customer", 2: "IXP", 3: "Service Provider", 4: "Data Centre", 5: "Other" };
const NONE = "__none__";

export function pppTone(state: number, superUser = true): "success" | "secondary" | "destructive" | "warning" | "default" | "outline" {
  switch (state) {
    case 1: case 7: case 8: case 5: return "success";
    case 3: return "default";
    case 2: return "warning";
    case 4: return superUser ? "warning" : "default";
    case 6: return "destructive";
  }
  return "outline";
}

export interface PPPPanel { id: number; name: string; colo_reference: string; cabinet_id: number | null; cable_type: number; connector_type: number; installation_date: string | null; port_prefix: string; active: boolean; colo_pp_type: number; chargeable: number | null; location_notes: string; u_position: number | null; mounted_at: number | null; cabinet_name?: string; location_name?: string; ports?: number; available?: number; cable_type_text?: string; connector_type_text?: string }
export interface PPPPort {
  id: number; number: number; patch_panel_id: number | null; switch_port_id: number | null; customer_id: number | null; state: number; notes: string | null;
  assigned_at: string | null; connected_at: string | null; cease_requested_at: string | null; ceased_at: string | null; last_state_change: string | null;
  internal_use: boolean; chargeable: number; duplex_master_id: number | null; colo_circuit_ref: string | null; ticket_ref: string | null; private_notes: string | null;
  owned_by: number; loa_code: string | null; description: string | null; colo_billing_ref: string | null;
  // list-row extras
  name?: string; state_text?: string; ppname?: string; prefix?: string; spname?: string | null; sname?: string | null; cname?: string | null;
  files?: number; histories?: number; nbslave?: number; slavenumber?: number | null; cabinet_name?: string | null; location_name?: string | null; locationid?: number | null;
}
export interface PPPFile { id: number; patch_panel_port_id: number; name: string; type: string; uploaded_at: string; uploaded_by: string; size: number; is_private: boolean; storage_location: string }
export interface PPPHistory { id: number; patch_panel_port_id: number | null; state: number; customer: string | null; cust_id: number | null; number: number; notes: string | null; assigned_at: string | null; connected_at: string | null; ceased_at: string | null; private_notes: string | null; duplex_master_id: number | null; files?: PPPFile[]; patch_panel?: { name: string; port_prefix: string } | null }
export interface PortDetail {
  ppp: PPPPort & { name: string; state_text: string; patch_panel: PPPPanel | null; cabinet: { id: number; name: string } | null; location: { id: number; name: string } | null; switch_port: { id: number; name: string } | null; switcher: { id: number; name: string } | null; physical_interface: { id: number; status: number } | null; customer: { id: number; name: string; shortname: string } | null; duplex_master: PPPPort | null; duplex_slaves: PPPPort[]; files: PPPFile[] };
  histories: PPPHistory[];
  states: Record<string, string>; allocated_states: number[]; chargeables: Record<string, string>; owned_by: Record<string, string>;
  customers: { id: number; name: string; shortname: string; abbreviated_name: string }[];
  switches: { id: number; name: string }[];
  switch_ports: { id: number; name: string; type: number }[];
  partner_ports: { id: number; name: string; number: number; duplex_master_id: number | null }[];
  has_duplex: boolean;
  lang_customer?: string;
}

export function useDownload() {
  return async (path: string, name?: string) => {
    try {
      const resp = await fetch(path, { credentials: "include" });
      if (!resp.ok) throw new Error(t("Download failed"));
      const blob = await resp.blob();
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = name ?? path.split("/").pop() ?? "file";
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(a.href);
    } catch (e) { toast.error((e as Error).message); }
  };
}

function fmtBytes(n: number) { return n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} kB` : `${(n / 1048576).toFixed(2)} MB`; }

// ---------------------------------------------------------------------------
// Panels list + create/edit
// ---------------------------------------------------------------------------

interface PanelFormOpts { cabinets: { id: number; name: string; locationid: number | null; location?: { name: string } | null }[]; cable_types: Record<string, string>; connector_types: Record<string, string>; mounted_at: Record<string, string>; colo_pp_types: Record<string, string>; chargeables: Record<string, string>; initial_port_states: number[] }

function PanelForm({ opts, initial, onDone }: { opts: PanelFormOpts; initial?: PPPPanel; onDone: () => void }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [f, setF] = useState({
    name: initial?.name ?? "", colo_reference: initial?.colo_reference ?? "", cabinet_id: initial?.cabinet_id ? String(initial.cabinet_id) : "", cable_type: initial ? String(initial.cable_type) : "1",
    connector_type: initial ? String(initial.connector_type) : "1", installation_date: (initial?.installation_date ?? "").slice(0, 10) || new Date().toISOString().slice(0, 10),
    port_prefix: initial?.port_prefix ?? "", u_position: initial?.u_position ? String(initial.u_position) : "", colo_pp_type: String(initial?.colo_pp_type ?? 0), mounted_at: initial?.mounted_at ? String(initial.mounted_at) : NONE,
    location_notes: initial?.location_notes ?? "", chargeable: initial?.chargeable ? String(initial.chargeable) : "2", numberOfPorts: "", active: initial?.active ?? true, create_ports_as_duplex: false, initial_port_state: "1",
  });
  const [busy, setBusy] = useState(false);
  const [errs, setErrs] = useState<Record<string, string[]>>();
  const set = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((p) => ({ ...p, [k]: v }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrs(undefined);
    try {
      const body = { ...f, cabinet_id: Number(f.cabinet_id || 0), cable_type: Number(f.cable_type), connector_type: Number(f.connector_type), u_position: Number(f.u_position || 0), colo_pp_type: Number(f.colo_pp_type), mounted_at: f.mounted_at === NONE ? 0 : Number(f.mounted_at), chargeable: Number(f.chargeable), numberOfPorts: Number(f.numberOfPorts || 0), initial_port_state: Number(f.initial_port_state) };
      const res = await post<{ id: number }>(initial ? `/api/v4/ui/patch-panels/${initial.id}` : "/api/v4/ui/patch-panels", body);
      toast.success(initial ? t("Patch panel updated") : t("Patch panel created"));
      qc.invalidateQueries({ queryKey: ["patch-panels"] });
      qc.invalidateQueries({ queryKey: ["patch-panel", String(res.id)] });
      onDone();
      if (!initial) navigate(`/admin/patch-panels/${res.id}`);
    } catch (err) {
      const body = (err as { body?: { errors?: Record<string, string[]> } }).body;
      setErrs(body?.errors);
      toast.error((err as Error).message || t("Failed"));
    } finally { setBusy(false); }
  };
  const sel = (label: string, value: string, onChange: (v: string) => void, items: [string, ReactNode][], noneLabel?: string) => (
    <div className="space-y-1.5"><Label>{label}</Label>
      <Select value={value} onValueChange={onChange} disabled={busy}><SelectTrigger aria-label={label} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>
        {noneLabel && <SelectItem value={NONE}>{t(noneLabel)}</SelectItem>}
        {items.map(([v, l]) => <SelectItem key={v} value={v}>{typeof l === "string" ? t(l) : l}</SelectItem>)}
      </SelectContent></Select>
    </div>
  );
  return (
    <form onSubmit={submit} className="space-y-4">
      {errs && <ul className="list-disc pl-5 text-sm text-destructive">{Object.values(errs).flat().map((m, i) => <li key={i}>{m}</li>)}</ul>}
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5"><Label>{t("Name *")}</Label><Input aria-label={t("Name *")} value={f.name} onChange={(e) => set("name", e.target.value)} required maxLength={255} /></div>
        <div className="space-y-1.5"><Label>{t("Colocation reference *")}</Label><Input aria-label={t("Colocation reference *")} value={f.colo_reference} onChange={(e) => set("colo_reference", e.target.value)} required maxLength={255} /></div>
        {sel("Rack / cabinet *", f.cabinet_id, (v) => set("cabinet_id", v), opts.cabinets.map((c) => [String(c.id), `${c.name}${c.location?.name ? ` — ${c.location.name}` : ""}`]))}
        {sel("Cable type *", f.cable_type, (v) => set("cable_type", v), Object.entries(opts.cable_types))}
        {sel("Connector type *", f.connector_type, (v) => set("connector_type", v), Object.entries(opts.connector_types))}
        <div className="space-y-1.5"><Label>{t("Installation date")}</Label><Input aria-label={t("Installation date")} type="date" value={f.installation_date} onChange={(e) => set("installation_date", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Port prefix")}</Label><Input aria-label={t("Port prefix")} value={f.port_prefix} onChange={(e) => set("port_prefix", e.target.value)} placeholder={t("e.g. PP1")} /></div>
        {sel("Port type", f.colo_pp_type, (v) => set("colo_pp_type", v), Object.entries(opts.colo_pp_types))}
        {sel("Mounted at", f.mounted_at, (v) => set("mounted_at", v), Object.entries(opts.mounted_at), "— unknown —")}
        <div className="space-y-1.5"><Label>{t("U position")}</Label><Input aria-label={t("U position")} type="number" value={f.u_position} onChange={(e) => set("u_position", e.target.value)} /></div>
        {sel("Chargeable (default for ports)", f.chargeable, (v) => set("chargeable", v), Object.entries(opts.chargeables))}
        <div className="space-y-1.5 sm:col-span-2"><Label>{t("Location notes")}</Label><Textarea rows={2} value={f.location_notes} onChange={(e) => set("location_notes", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{initial ? t("Add ports (number)") : t("Number of ports *")}</Label><Input aria-label={initial ? t("Add ports (number)") : t("Number of ports *")} type="number" min={0} value={f.numberOfPorts} onChange={(e) => set("numberOfPorts", e.target.value)} required={!initial} />{initial && <p className="text-xs text-muted-foreground">{t("New ports are numbered after the current highest port.")}</p>}</div>
        {!initial && sel("Initial port state", f.initial_port_state, (v) => set("initial_port_state", v), opts.initial_port_states.map((s) => [String(s), t(PPP_STATES[s] ?? "")] as const))}
        <div className="flex items-center gap-6 pt-5">
          <label className="flex items-center gap-2 text-sm"><Checkbox checked={f.active} onCheckedChange={(v) => set("active", !!v)} />{t("Active")}</label>
          <label className="flex items-center gap-2 text-sm"><Checkbox checked={f.create_ports_as_duplex} onCheckedChange={(v) => set("create_ports_as_duplex", !!v)} />{t("Create ports as duplex pairs")}</label>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" size="sm" onClick={onDone} disabled={busy}>{t("Cancel")}</Button>
        <Button type="submit" size="sm" disabled={busy}>{initial ? t("Save") : t("Create")}</Button>
      </DialogFooter>
    </form>
  );
}

export function PatchPanelsAdminPage() {
  const qc = useQueryClient();
  const [showInactive, setShowInactive] = useState(false);
  const [q, setQ] = useState("");
  const [dialog, setDialog] = useState<{ mode: "new" | "edit"; panel?: PPPPanel } | null>(null);
  const [expunge, setExpunge] = useState<PPPPanel | null>(null);
  const panels = useQuery<PPPPanel[]>({ queryKey: ["patch-panels"], queryFn: () => get<PPPPanel[]>("/api/v4/ui/patch-panels") });
  const opts = useQuery<PanelFormOpts>({ queryKey: ["patch-panel-form"], queryFn: () => get<PanelFormOpts>("/api/v4/ui/patch-panels/form") });
  const expungeInfo = useQuery<{ stats: { numPorts: number; numFiles: number; numHistories: number; numHistoryFiles: number } }>({ queryKey: ["patch-panel-expunge", expunge?.id], queryFn: () => get(`/api/v4/ui/patch-panels/${expunge!.id}/expunge`), enabled: !!expunge });
  const rows = useMemo(() => (panels.data ?? []).filter((p) => (showInactive || p.active) && (!q || [p.name, p.colo_reference, p.cabinet_name, p.location_name].some((v) => v?.toLowerCase().includes(q.toLowerCase())))), [panels.data, showInactive, q]);
  const toggleStatus = async (p: PPPPanel, active: boolean) => {
    try { const r = await post<{ message: string }>(`/api/v4/ui/patch-panels/${p.id}/status`, { active }); toast.success(r.message); qc.invalidateQueries({ queryKey: ["patch-panels"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const doExpunge = async () => {
    if (!expunge) return;
    try { const r = await post<{ message: string }>(`/api/v4/ui/patch-panels/${expunge.id}/expunge`); toast.success(r.message); setExpunge(null); qc.invalidateQueries({ queryKey: ["patch-panels"] }); } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <>
      <PageHeader title={t("Patch panels")} description={t("Cross-connect patch panels, ports and their allocation to members.")} actions={<Button size="sm" onClick={() => setDialog({ mode: "new" })} disabled={!opts.data}><Plus />{t("New patch panel")}</Button>} />
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <SearchInput value={q} onChange={setQ} placeholder={t("Filter panels…")} />
        <label className="flex items-center gap-2 text-sm"><Checkbox checked={showInactive} onCheckedChange={(v) => setShowInactive(!!v)} />{t("Show inactive panels")}</label>
      </div>
      <div className="rounded-lg border">
        <Table>
          <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Colo ref")}</TableHead><TableHead>{t("Rack")}</TableHead><TableHead>{t("Facility")}</TableHead><TableHead>{t("Cable")}</TableHead><TableHead>{t("Connector")}</TableHead><TableHead className="text-right">{t("Ports")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-40" /></TableRow></TableHeader>
          <TableBody>
            {panels.isLoading && <TableRow><TableCell colSpan={9}><Skeleton className="h-8 w-full" /></TableCell></TableRow>}
            {rows.length === 0 && !panels.isLoading && <TableRow><TableCell colSpan={9} className="text-center text-muted-foreground">{t("No patch panels")}</TableCell></TableRow>}
            {rows.map((p) => (
              <TableRow key={p.id}>
                <TableCell className="font-medium"><Link className="hover:underline" to={`/admin/patch-panels/${p.id}`}>{p.name}</Link>{!p.active && <Badge variant="secondary" className="ml-2">{t("inactive")}</Badge>}</TableCell>
                <TableCell>{p.colo_reference}</TableCell>
                <TableCell>{p.cabinet_name ?? "—"}</TableCell>
                <TableCell>{p.location_name ?? "—"}</TableCell>
                <TableCell>{t(p.cable_type_text ?? String(p.cable_type))}</TableCell>
                <TableCell>{t(p.connector_type_text ?? String(p.connector_type))}</TableCell>
                <TableCell className="text-right text-muted-foreground">{(p.ports ?? 0) - (p.available ?? 0)} {t("used /")}{p.ports ?? 0}</TableCell>
                <TableCell><StatusBadge tone={p.active ? "success" : "secondary"}>{p.active ? t("Active") : t("Inactive")}</StatusBadge></TableCell>
                <TableCell className="text-right">
                  <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setDialog({ mode: "edit", panel: p })}><Pencil /></Button>
                  <Button variant="ghost" size="icon-sm" title={p.active ? t("Mark inactive") : t("Mark active")} onClick={() => toggleStatus(p, !p.active)}>{p.active ? <Lock /> : <Unlock />}</Button>
                  {!p.active && <Button variant="ghost" size="icon-sm" title={t("Expunge (delete permanently)")} className="text-destructive" onClick={() => setExpunge(p)}><Trash2 /></Button>}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader><DialogTitle>{dialog?.mode === "edit" ? `Edit ${dialog.panel?.name}` : t("New patch panel")}</DialogTitle><DialogDescription>{t("Ports are created with the initial state; duplex pairs odd/even ports.")}</DialogDescription></DialogHeader>
          {opts.data && dialog && <PanelForm opts={opts.data} initial={dialog.panel} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>
      <Dialog open={!!expunge} onOpenChange={(o) => !o && setExpunge(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader><DialogTitle>{t("Expunge")}{expunge?.name}?</DialogTitle><DialogDescription>{t("This permanently deletes the panel and all of its data. The panel must be inactive.")}</DialogDescription></DialogHeader>
          {expungeInfo.data && (
            <ul className="list-disc pl-5 text-sm">
              <li>{expungeInfo.data.stats.numPorts} {t("ports")}</li><li>{expungeInfo.data.stats.numFiles} {t("port files")}</li><li>{expungeInfo.data.stats.numHistories} {t("port histories")}</li><li>{expungeInfo.data.stats.numHistoryFiles} {t("history files")}</li>
            </ul>
          )}
          <DialogFooter><Button variant="outline" size="sm" onClick={() => setExpunge(null)}>{t("Cancel")}</Button><Button variant="destructive" size="sm" onClick={doExpunge}>{t("Expunge")}</Button></DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

// ---------------------------------------------------------------------------
// Port edit / allocate form (upstream edit/{ppp}[/allocate|/prewired])
// ---------------------------------------------------------------------------

const PI_STATUS: Record<number, string> = { 1: "Connected", 2: "Disabled", 3: "Awaiting X-Connect", 4: "Quarantine", 5: "Not in service" };

function PortForm({ d, portId, mode, onDone }: { d: PortDetail; portId: number; mode: "edit" | "allocate" | "prewired"; onDone: () => void }) {
  const qc = useQueryClient();
  const p = d.ppp;
  const [switchId, setSwitchId] = useState(p.switcher?.id ? String(p.switcher.id) : NONE);
  const [switchPorts, setSwitchPorts] = useState(d.switch_ports);
  const [switchPortId, setSwitchPortId] = useState(p.switch_port_id ? String(p.switch_port_id) : NONE);
  const states: [string, string][] = mode === "allocate" ? PPP_ALLOCATED.map((s) => [String(s), t(PPP_STATES[s] ?? "")] as [string, string]) : mode === "prewired" ? ([["8", PPP_STATES[8]]] as [string, string][]).map(([k, v]) => [k, t(v ?? "")]) : Object.entries(PPP_STATES).map(([k, v]) => [k, t(v)] as [string, string]);
  const [f, setF] = useState({
    state: String(p.state), customer_id: p.customer_id ? String(p.customer_id) : NONE, duplex: d.has_duplex, partner_port: "", chargeable: String(p.chargeable ?? 2), owned_by: String(p.owned_by ?? 1),
    description: p.description ?? "", colo_circuit_ref: p.colo_circuit_ref ?? "", colo_billing_ref: p.colo_billing_ref ?? "", ticket_ref: p.ticket_ref ?? "",
    assigned_at: (p.assigned_at ?? "").slice(0, 10), connected_at: (p.connected_at ?? "").slice(0, 10), cease_requested_at: (p.cease_requested_at ?? "").slice(0, 10), ceased_at: (p.ceased_at ?? "").slice(0, 10),
    notes: p.notes ?? "", private_notes: p.private_notes ?? "", internal_use: p.internal_use, pi_status: p.physical_interface ? String(p.physical_interface.status ?? "") : "",
  });
  const [busy, setBusy] = useState(false);
  const [errs, setErrs] = useState<Record<string, string[]>>();
  const set = <K extends keyof typeof f>(k: K, v: (typeof f)[K]) => setF((x) => ({ ...x, [k]: v }));
  // Free ports of the selected switch (upstream switch/{s}/switch-port-for-ppp).
  const onSwitch = async (v: string) => {
    setSwitchId(v);
    setSwitchPortId(NONE);
    if (v === NONE) { setSwitchPorts([]); return; }
    try {
      const r = await api<{ listPorts: { id: number; name: string; type: number }[] }>(`/admin/api/v4/switch/${v}/switch-port-for-ppp`, { method: "POST", query: { custId: f.customer_id === NONE ? 0 : Number(f.customer_id), spId: 0 } });
      setSwitchPorts(r.listPorts ?? []);
    } catch { setSwitchPorts([]); }
  };
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrs(undefined);
    try {
      const body = {
        ...f, state: Number(f.state), customer_id: f.customer_id === NONE ? 0 : Number(f.customer_id), switch: switchId === NONE ? 0 : Number(switchId), switch_port_id: switchPortId === NONE ? 0 : Number(switchPortId),
        partner_port: Number(f.partner_port || 0), chargeable: Number(f.chargeable), owned_by: Number(f.owned_by), pi_status: Number(f.pi_status || 0), allocated: mode === "allocate", prewired: mode === "prewired",
      };
      const r = await post<{ success: boolean; message?: string }>(`/api/v4/ui/patch-panel-ports/${portId}`, body);
      toast.success(r.success ? (mode === "allocate" ? t("Port allocated") : t("Port updated")) : r.message ?? t("Failed"));
      qc.invalidateQueries({ queryKey: ["patch-panel"] });
      qc.invalidateQueries({ queryKey: ["patch-panel-port", String(portId)] });
      qc.invalidateQueries({ queryKey: ["patch-panel-ports"] });
      onDone();
    } catch (err) {
      const body = (err as { body?: { errors?: Record<string, string[]> } }).body;
      setErrs(body?.errors);
      toast.error((err as Error).message || t("Failed"));
    } finally { setBusy(false); }
  };
  const sel = (label: string, value: string, onChange: (v: string) => void, items: [string, ReactNode][], noneLabel?: string) => (
    <div className="space-y-1.5"><Label>{label}</Label>
      <Select value={value} onValueChange={onChange} disabled={busy}><SelectTrigger aria-label={label} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>
        {noneLabel && <SelectItem value={NONE}>{t(noneLabel)}</SelectItem>}
        {items.map(([v, l]) => <SelectItem key={v} value={v}>{typeof l === "string" ? t(l) : l}</SelectItem>)}
      </SelectContent></Select>
    </div>
  );
  const customerName = (c: { name: string; abbreviated_name: string; shortname: string }) => c.abbreviated_name && c.abbreviated_name !== c.name ? `${c.abbreviated_name} - ${c.name}` : c.name;
  return (
    <form onSubmit={submit} className="space-y-4">
      {errs && <ul className="list-disc pl-5 text-sm text-destructive">{Object.values(errs).flat().map((m, i) => <li key={i}>{m}</li>)}</ul>}
      <div className="grid gap-4 sm:grid-cols-2">
        {sel("State", f.state, (v) => set("state", v), states)}
        {sel(`Customer (${d.lang_customer ?? t("member")})`, f.customer_id, (v) => set("customer_id", v), d.customers.map((c) => [String(c.id), customerName(c)]), "— none —")}
        {sel("Switch", switchId, onSwitch, d.switches.map((s) => [String(s.id), s.name]), "— none —")}
        {sel("Switch port", switchPortId, setSwitchPortId, switchPorts.map((sp) => [String(sp.id), sp.name]), "— none —")}
        {sel("Chargeable", f.chargeable, (v) => set("chargeable", v), Object.entries(d.chargeables).map(([k, v]) => [k, t(v)] as const))}
        {sel("Owned by", f.owned_by, (v) => set("owned_by", v), Object.entries(d.owned_by).map(([k, v]) => [k, t(v)] as const))}
        {mode !== "prewired" && p.physical_interface && sel("Physical interface status", f.pi_status, (v) => set("pi_status", v), Object.entries(PI_STATUS).map(([k, v]) => [k, t(v)] as const), "— unchanged —")}
        <div className="space-y-1.5"><Label>{t("Assigned at")}</Label><Input aria-label={t("Assigned at")} type="date" value={f.assigned_at} onChange={(e) => set("assigned_at", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Connected at")}</Label><Input aria-label={t("Connected at")} type="date" value={f.connected_at} onChange={(e) => set("connected_at", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Cease requested at")}</Label><Input aria-label={t("Cease requested at")} type="date" value={f.cease_requested_at} onChange={(e) => set("cease_requested_at", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Ceased at")}</Label><Input aria-label={t("Ceased at")} type="date" value={f.ceased_at} onChange={(e) => set("ceased_at", e.target.value)} /></div>
        <div className="space-y-1.5"><Label>{t("Description")}</Label><Input aria-label={t("Description")} value={f.description} onChange={(e) => set("description", e.target.value)} maxLength={255} /></div>
        <div className="space-y-1.5"><Label>{t("Colo circuit ref")}</Label><Input aria-label={t("Colo circuit ref")} value={f.colo_circuit_ref} onChange={(e) => set("colo_circuit_ref", e.target.value)} maxLength={255} /></div>
        <div className="space-y-1.5"><Label>{t("Colo billing ref")}</Label><Input aria-label={t("Colo billing ref")} value={f.colo_billing_ref} onChange={(e) => set("colo_billing_ref", e.target.value)} maxLength={255} /></div>
        <div className="space-y-1.5"><Label>{t("Ticket ref")}</Label><Input aria-label={t("Ticket ref")} value={f.ticket_ref} onChange={(e) => set("ticket_ref", e.target.value)} maxLength={255} /></div>
        <div className="space-y-1.5 sm:col-span-2"><Label>{t("Notes")}</Label><Textarea rows={3} value={f.notes} onChange={(e) => set("notes", e.target.value)} /></div>
        <div className="space-y-1.5 sm:col-span-2"><Label>{t("Private notes (staff only)")}</Label><Textarea rows={3} value={f.private_notes} onChange={(e) => set("private_notes", e.target.value)} /></div>
        <div className="flex items-center gap-2 pt-5"><Checkbox id="iuse" checked={f.internal_use} onCheckedChange={(v) => set("internal_use", !!v)} /><Label htmlFor="iuse">{t("Internal use")}</Label></div>
        <div className="flex items-center gap-2 pt-5"><Checkbox id="duplex" checked={f.duplex} onCheckedChange={(v) => set("duplex", !!v)} /><Label htmlFor="duplex">{t("Duplex port (pair with a partner port)")}</Label></div>
        {f.duplex && sel("Partner (slave) port", f.partner_port || (d.ppp.duplex_slaves?.[0] ? String(d.ppp.duplex_slaves[0].id) : NONE), (v) => set("partner_port", v === NONE ? "" : v), d.partner_ports.map((pp) => [String(pp.id), pp.name]), "— select —")}
      </div>
      <p className="text-xs text-muted-foreground">{t("Port:")}{p.name}{p.loa_code ? ` · LoA code ${p.loa_code}` : ""}</p>
      <DialogFooter>
        <Button type="button" variant="outline" size="sm" onClick={onDone} disabled={busy}>{t("Cancel")}</Button>
        <Button type="submit" size="sm" disabled={busy}>{mode === "allocate" ? t("Allocate") : t("Save")}</Button>
      </DialogFooter>
    </form>
  );
}

// ---------------------------------------------------------------------------
// Port files
// ---------------------------------------------------------------------------

function PortFiles({ portId, files, superUser, onChanged }: { portId: number; files: PPPFile[]; superUser: boolean; onChanged: () => void }) {
  const dl = useDownload();
  const [uploading, setUploading] = useState(false);
  const upload = async (file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    setUploading(true);
    try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panel-ports/${portId}/files`, fd); r.success ? toast.success(r.message) : toast.error(r.message); onChanged(); } catch (e) { toast.error((e as Error).message); } finally { setUploading(false); }
  };
  const visible = superUser ? files : files.filter((f) => !f.is_private);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-semibold">{t("Files")}</h4>
        {superUser && <Label className="inline-flex h-8 cursor-pointer items-center gap-2 rounded-md border px-3 text-sm hover:bg-accent"><Upload />{uploading ? t("Uploading…") : t("Upload file")}<input type="file" className="hidden" onChange={(e) => { const f = e.target.files?.[0]; if (f) upload(f); e.target.value = ""; }} /></Label>}
      </div>
      {visible.length === 0 ? <p className="text-sm text-muted-foreground">{t("No files.")}</p> : (
        <ul className="divide-y rounded-md border">
          {visible.map((f) => (
            <li key={f.id} className="flex items-center gap-3 px-3 py-2 text-sm">
              <FileIcon className="size-4 text-muted-foreground" /><span className="font-medium">{f.name}</span>
              <span className="text-xs text-muted-foreground">{f.type.replace(";", " ·")} · {fmtBytes(f.size)} · {f.uploaded_by} · {formatDate(f.uploaded_at, true)}</span>
              {f.is_private && <Badge variant="outline"><Lock className="mr-1 size-3" />{t("private")}</Badge>}
              <span className="ml-auto flex gap-1">
                {superUser && <Button variant="ghost" size="icon-sm" title={f.is_private ? t("Make visible to customer") : t("Make private")} onClick={async () => { try { await post(`/api/v4/ui/patch-panel-port-files/${f.id}/toggle-privacy`); onChanged(); } catch (e) { toast.error((e as Error).message); } }}>{f.is_private ? <Lock /> : <Unlock />}</Button>}
                <Button variant="ghost" size="icon-sm" title={t("Download")} onClick={() => dl(`/api/v4/ui/patch-panel-port-files/${f.id}/download`, f.name)}><Download /></Button>
                {superUser && <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={async () => { if (!confirm(`Delete ${f.name}?`)) return; try { await post(`/api/v4/ui/patch-panel-port-files/${f.id}/delete`); onChanged(); } catch (e) { toast.error((e as Error).message); } }}><Trash2 /></Button>}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------
// Panel detail: ports list + actions
// ---------------------------------------------------------------------------

export function PatchPanelDetailPage() {
  const { id } = useParams();
  const qc = useQueryClient();
  const [edit, setEdit] = useState<{ mode: "edit" | "allocate" | "prewired"; portId: number } | null>(null);
  const [editPanel, setEditPanel] = useState(false);
  const [move, setMove] = useState<PPPPort | null>(null);
  const [notesFor, setNotesFor] = useState<PPPPort | null>(null);
  const [histFor, setHistFor] = useState<number | null>(null);
  const [q, setQ] = useState("");
  const [scope, setScope] = useState("all");
  const [state, setState] = useState("1");
  const detail = useQuery<{ pp: PPPPanel; ports: PPPPort[]; total_ports: number; available_ports: number; cabinets: PanelFormOpts["cabinets"]; cable_types: Record<string, string>; connector_types: Record<string, string>; mounted_at: Record<string, string>; colo_pp_types: Record<string, string>; chargeables: Record<string, string>; initial_port_states?: number[] }>({ queryKey: ["patch-panel", id], queryFn: () => get(`/api/v4/ui/patch-panels/${id}`), enabled: !!id });
  const list = useQuery<{ ports: PPPPort[] }>({ queryKey: ["patch-panel-ports", "panel", id], queryFn: () => get<{ ports: PPPPort[] }>("/api/v4/ui/patch-panel-ports", { pp: id }), enabled: !!id });
  const refresh = () => {
    for (const k of ["patch-panel", "patch-panel-ports", "patch-panels", "patch-panel-port", "patch-panel-port-view"]) qc.invalidateQueries({ queryKey: [k] });
  };
  const moveTargets = useQuery<{ targets: { id: number; name: string; panel: string; available: boolean; duplex: boolean }[] }>({ queryKey: ["ppp-move", move?.id], queryFn: () => get(`/api/v4/ui/patch-panel-ports/${move!.id}/move-form`), enabled: !!move });
  const [moveTarget, setMoveTarget] = useState("");
  const [moveSlave, setMoveSlave] = useState("");
  const rows = useMemo(() => (list.data?.ports ?? []).filter((p) => !q || [String(p.number), p.cname, p.spname, p.sname, PPP_STATES[p.state]].some((v) => v?.toLowerCase().includes(q.toLowerCase()))), [list.data, q]);

  const changeStatus = async (p: PPPPort, s: number) => {
    try { const r = await post<{ success: boolean; message?: string; info?: string }>(`/api/v4/ui/patch-panel-ports/${p.id}/status/${s}`); r.success ? toast.success(r.info ?? `Port set to ${t(PPP_STATES[s] ?? "")}`) : toast.error(r.message ?? t("Failed")); refresh(); } catch (e) { toast.error((e as Error).message); }
  };
  const doMove = async () => {
    if (!move) return;
    try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panel-ports/${move.id}/move`, { port_id: Number(moveTarget), slave_id: Number(moveSlave || 0) }); r.success ? toast.success(r.message) : toast.error(r.message); setMove(null); refresh(); } catch (e) { toast.error((e as Error).message); }
  };
  const split = async (p: PPPPort) => { try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panel-ports/${p.id}/split`); r.success ? toast.success(r.message) : toast.error(r.message); refresh(); } catch (e) { toast.error((e as Error).message); } };
  const remove = async (p: PPPPort) => { if (!confirm(`Delete port ${p.name ?? p.number} and its history?`)) return; try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panel-ports/${p.id}/delete`); toast.success(r.message); refresh(); } catch (e) { toast.error((e as Error).message); } };
  const unusedState = async () => { try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panels/${id}/unused-ports/${scope}/${state}`); r.success ? toast.success(r.message) : toast.error(r.message); refresh(); } catch (e) { toast.error((e as Error).message); } };
  const duplexMode = async (mode: "duplex" | "simplex") => { try { const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/patch-panels/${id}/unused-ports/duplex/${mode}`); r.success ? toast.success(r.message) : toast.error(r.message); refresh(); } catch (e) { toast.error((e as Error).message); } };
  const opts: PanelFormOpts | undefined = detail.data ? { cabinets: detail.data.cabinets, cable_types: detail.data.cable_types, connector_types: detail.data.connector_types, mounted_at: detail.data.mounted_at, colo_pp_types: detail.data.colo_pp_types, chargeables: detail.data.chargeables, initial_port_states: detail.data.initial_port_states ?? [1] } : undefined;

  if (detail.isLoading || !detail.data) return <div className="space-y-3"><Skeleton className="h-8 w-80" /><Skeleton className="h-64" /></div>;
  const pp = detail.data.pp;
  return (
    <>
      <PageHeader title={<span className="flex flex-wrap items-center gap-2">{pp.name}<StatusBadge tone={pp.active ? "success" : "secondary"}>{pp.active ? t("Active") : t("Inactive")}</StatusBadge></span>}
        description={<>{pp.colo_reference} · {(pp as PPPPanel).cabinet_name ?? "—"} · {t(pp.cable_type_text ?? String(pp.cable_type))}/{t(pp.connector_type_text ?? String(pp.connector_type))} · {pp.port_prefix ? `ports ${pp.port_prefix}.N` : ""}</>}
        breadcrumbs={[{ label: t("Patch panels"), href: "/admin/patch-panels" }, { label: pp.name }]}
        actions={<><Button variant="outline" size="sm" asChild><Link to="/admin/patch-panels"><ArrowLeft />{t("Back")}</Link></Button><Button variant="outline" size="sm" onClick={() => setEditPanel(true)} disabled={!opts}><Pencil />{t("Edit panel")}</Button></>} />
      <div className="mb-4 grid gap-3 sm:grid-cols-4">
        <CardSection title={t("Ports")}><p className="text-2xl font-semibold">{detail.data.total_ports}</p><p className="text-xs text-muted-foreground">{detail.data.available_ports} {t("available for use")}</p></CardSection>
        <CardSection title={t("Set unused ports state")}>
          <div className="flex flex-wrap items-center gap-2">
            <Select value={scope} onValueChange={setScope}><SelectTrigger className="h-8 w-32 bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("All unused")}</SelectItem><SelectItem value="reserved">{t("Reserved")}</SelectItem><SelectItem value="unreserved">{t("Unreserved")}</SelectItem></SelectContent></Select>
            <Select value={state} onValueChange={setState}><SelectTrigger className="h-8 w-36 bg-background"><SelectValue /></SelectTrigger><SelectContent>{PPP_INITIAL.map((s) => <SelectItem key={s} value={String(s)}>{t(PPP_STATES[s] ?? "")}</SelectItem>)}</SelectContent></Select>
            <Button size="sm" variant="outline" onClick={unusedState}>{t("Apply")}</Button>
          </div>
        </CardSection>
        <CardSection title={t("Duplex mode")}>
          <div className="flex gap-2"><Button size="sm" variant="outline" onClick={() => duplexMode("duplex")}>{t("Pair unused as duplex")}</Button><Button size="sm" variant="outline" onClick={() => duplexMode("simplex")}>{t("Set unused as simplex")}</Button></div>
        </CardSection>
        <CardSection title={t("Panel notes")}><p className="line-clamp-4 text-sm text-muted-foreground">{pp.location_notes || "—"}</p></CardSection>
      </div>
      <div className="mb-3"><SearchInput value={q} onChange={setQ} placeholder={t("Filter ports…")} /></div>
      <div className="rounded-lg border">
        <Table>
          <TableHeader><TableRow><TableHead>{t("Port")}</TableHead><TableHead>{t("State")}</TableHead><TableHead>{t("Customer")}</TableHead><TableHead>{t("Switch port")}</TableHead><TableHead className="hidden md:table-cell">{t("Ref")}</TableHead><TableHead className="hidden md:table-cell">{t("Assigned")}</TableHead><TableHead className="hidden md:table-cell">{t("Connected")}</TableHead><TableHead className="hidden md:table-cell">{t("Chargeable")}</TableHead><TableHead className="text-right">{t("Files")}</TableHead><TableHead className="w-72" /></TableRow></TableHeader>
          <TableBody>
            {rows.length === 0 && <TableRow><TableCell colSpan={10} className="text-center text-muted-foreground">{list.isLoading ? t("Loading…") : t("No ports")}</TableCell></TableRow>}
            {rows.map((p) => {
              const slave = p.nbslave ? ` / ${p.slavenumber}` : "";
              return (
                <TableRow key={p.id}>
                  <TableCell className="font-medium">{p.prefix ? `${p.prefix}.` : ""}{p.number}{slave}</TableCell>
                  <TableCell><StatusBadge tone={pppTone(p.state)}>{t(p.state_text ?? PPP_STATES[p.state] ?? "")}</StatusBadge></TableCell>
                  <TableCell>{p.cname ?? "—"}</TableCell>
                  <TableCell className="text-muted-foreground">{p.sname && p.spname ? `${p.sname} :: ${p.spname}` : "—"}</TableCell>
                  <TableCell className="hidden md:table-cell text-muted-foreground">{p.colo_circuit_ref ?? "—"}</TableCell>
                  <TableCell className="hidden md:table-cell text-muted-foreground">{formatDate(p.assigned_at)}</TableCell>
                  <TableCell className="hidden md:table-cell text-muted-foreground">{formatDate(p.connected_at)}</TableCell>
                  <TableCell className="hidden md:table-cell text-muted-foreground">{t(CHARGEABLES[p.chargeable] ?? String(p.chargeable))}</TableCell>
                  <TableCell className="text-right text-muted-foreground">{p.files ?? 0}{p.histories ? <span className="text-xs"> (+{p.histories} {t("hist)")}</span> : null}</TableCell>
                  <TableCell className="text-right">
                    <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setEdit({ mode: "edit", portId: p.id })}><Pencil /></Button>
                    <Button variant="ghost" size="icon-sm" title={t("Notes")} onClick={() => setNotesFor(p)}><FileIcon /></Button>
                    <Button variant="ghost" size="icon-sm" title={t("View (history & files)")} onClick={() => setHistFor(p.id)}><Eye /></Button>
                    <Select value={String(p.state)} onValueChange={(v) => changeStatus(p, Number(v))}>
                      <SelectTrigger className="h-8 w-8 justify-center bg-transparent p-0 [&>svg]:hidden" title={t("Change state")}><span className="text-xs">⇄</span></SelectTrigger>
                      <SelectContent position="popper">{Object.entries(PPP_STATES).map(([v, l]) => <SelectItem key={v} value={v} disabled={Number(v) === p.state}>{l}</SelectItem>)}</SelectContent>
                    </Select>
                    <Button variant="ghost" size="icon-sm" title={t("Move to another port")} onClick={() => { setMoveTarget(""); setMoveSlave(""); setMove(p); }}><MoveRight /></Button>
                    {p.nbslave ? <Button variant="ghost" size="icon-sm" title={t("Split duplex pair")} onClick={() => split(p)}><Split /></Button> : null}
                    <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => remove(p)}><Trash2 /></Button>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>

      <Dialog open={!!edit} onOpenChange={(o) => !o && setEdit(null)}>
        <DialogContent className="sm:max-w-3xl max-h-[90vh] overflow-y-auto">
          <DialogHeader><DialogTitle>{edit?.mode === "allocate" ? t("Allocate port") : edit?.mode === "prewired" ? t("Set prewired") : t("Edit port")}</DialogTitle></DialogHeader>
          {edit && <PortFormLoader portId={edit.portId} mode={edit.mode} onDone={() => setEdit(null)} />}
        </DialogContent>
      </Dialog>
      <Dialog open={editPanel} onOpenChange={(o) => !o && setEditPanel(false)}>
        <DialogContent className="sm:max-w-2xl max-h-[90vh] overflow-y-auto"><DialogHeader><DialogTitle>{t("Edit")}{pp.name}</DialogTitle></DialogHeader>{opts && <PanelForm opts={opts} initial={pp} onDone={() => { setEditPanel(false); refresh(); }} />}</DialogContent>
      </Dialog>
      <Dialog open={!!move} onOpenChange={(o) => !o && setMove(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader><DialogTitle>{t("Move port")}{move?.prefix}.{move?.number}</DialogTitle><DialogDescription>{t("The port's data and files move to the destination port; the source is archived and reset.")}</DialogDescription></DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5"><Label>{t("Destination port")}</Label>
              <Select value={moveTarget} onValueChange={setMoveTarget}><SelectTrigger aria-label={t("Destination port")} className="bg-background"><SelectValue placeholder={t("Select a free port…")} /></SelectTrigger><SelectContent>{(moveTargets.data?.targets ?? []).filter((tg) => tg.available).map((tg) => <SelectItem key={tg.id} value={String(tg.id)}>{tg.panel} / {tg.name}</SelectItem>)}</SelectContent></Select>
            </div>
            {move?.nbslave ? <div className="space-y-1.5"><Label>{t("Slave port (destination has none)")}</Label>
              <Select value={moveSlave} onValueChange={setMoveSlave}><SelectTrigger aria-label={t("Slave port (destination has none)")} className="bg-background"><SelectValue placeholder={t("Optional")} /></SelectTrigger><SelectContent>{(moveTargets.data?.targets ?? []).filter((tg) => tg.available && !tg.duplex).map((tg) => <SelectItem key={tg.id} value={String(tg.id)}>{tg.panel} / {tg.name}</SelectItem>)}</SelectContent></Select>
            </div> : null}
          </div>
          <DialogFooter><Button variant="outline" size="sm" onClick={() => setMove(null)}>{t("Cancel")}</Button><Button size="sm" disabled={!moveTarget} onClick={doMove}>{t("Move")}</Button></DialogFooter>
        </DialogContent>
      </Dialog>
      <Dialog open={!!notesFor} onOpenChange={(o) => !o && setNotesFor(null)}>
        <DialogContent className="sm:max-w-xl"><DialogHeader><DialogTitle>{t("Notes — port")}{notesFor?.prefix}.{notesFor?.number}</DialogTitle></DialogHeader>
          {notesFor && <PortNotesForm port={notesFor} onDone={() => { setNotesFor(null); refresh(); }} />}
        </DialogContent>
      </Dialog>
      <Dialog open={histFor !== null} onOpenChange={(o) => !o && setHistFor(null)}>
        <DialogContent className="sm:max-w-4xl max-h-[90vh] overflow-y-auto"><DialogHeader><DialogTitle>{t("Port history")}</DialogTitle></DialogHeader>
          {histFor !== null && <PortView id={histFor} superUser />}
        </DialogContent>
      </Dialog>
    </>
  );
}

function PortFormLoader({ portId, mode, onDone }: { portId: number; mode: "edit" | "allocate" | "prewired"; onDone: () => void }) {
  const { data, isLoading } = useQuery<PortDetail>({ queryKey: ["patch-panel-port", String(portId)], queryFn: () => get(`/api/v4/ui/patch-panel-ports/${portId}`) });
  if (isLoading || !data) return <Skeleton className="h-64 w-full" />;
  return <PortForm d={data} portId={data.ppp.id} mode={mode} onDone={onDone} />;
}

function PortNotesForm({ port, onDone }: { port: PPPPort; onDone: () => void }) {
  const [notes, setNotes] = useState(port.notes ?? "");
  const [priv, setPriv] = useState(port.private_notes ?? "");
  const ids = { n: useId(), p: useId(), c: useId() };
  const [ccr, setCcr] = useState(port.colo_circuit_ref ?? "");
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true);
    try { await post(`/api/v4/ui/patch-panel-ports/${port.id}/notes`, { notes, private_notes: priv, colo_circuit_ref: ccr }); toast.success(t("Notes saved")); onDone(); } catch (err) { toast.error((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <form onSubmit={submit} className="space-y-3">
      <div className="space-y-1.5"><Label>{t("Notes (customer visible)")}</Label><Textarea rows={4} value={notes} onChange={(e) => setNotes(e.target.value)} /></div>
      <div className="space-y-1.5"><Label>{t("Private notes (staff only)")}</Label><Textarea rows={4} value={priv} onChange={(e) => setPriv(e.target.value)} /></div>
      <div className="space-y-1.5"><Label>{t("Colo circuit reference")}</Label><Input aria-label={t("Colo circuit reference")} value={ccr} onChange={(e) => setCcr(e.target.value)} /></div>
      <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onDone}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button></DialogFooter>
    </form>
  );
}

/** Shared port view (upstream patch-panel-port/view/{ppp}): details, history and files. */
export function PortView({ id, superUser }: { id: number; superUser: boolean }) {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<{ ppp: PortDetail["ppp"]; histories: PPPHistory[] }>({ queryKey: ["patch-panel-port-view", String(id), superUser], queryFn: () => get(`/api/v4/ui/patch-panel-port/${id}/view`) });
  const [expanded, setExpanded] = useState<number | null>(null);
  const [emailType, setEmailType] = useState<number | null>(null);
  const dl = useDownload();
  if (isLoading || !data) return <Skeleton className="h-64 w-full" />;
  const p = data.ppp;
  const refresh = () => qc.invalidateQueries({ queryKey: ["patch-panel-port-view"] });
  const rows: { label: string; value: ReactNode }[] = [
    { label: t("Port"), value: p.name },
    { label: t("State"), value: <StatusBadge tone={pppTone(p.state, superUser)}>{p.state_text}</StatusBadge> },
    { label: t("Customer"), value: p.customer?.name ?? "—" },
    { label: t("Patch panel"), value: p.patch_panel ? `${p.patch_panel.name} (${p.patch_panel.colo_reference ?? ""})` : "—" },
    { label: t("Facility / rack"), value: [p.location?.name, p.cabinet?.name].filter(Boolean).join(" / ") || "—" },
    { label: t("Switch port"), value: p.switch_port && p.switcher ? `${p.switcher.name} :: ${p.switch_port.name}` : "—" },
    { label: t("Circuit reference"), value: p.colo_circuit_ref || "—" },
    { label: t("Description"), value: p.description || "—" },
    { label: t("Ticket ref"), value: superUser ? p.ticket_ref || "—" : "—" },
    { label: t("Assigned"), value: formatDate(p.assigned_at) },
    { label: t("Connected"), value: formatDate(p.connected_at) },
    { label: t("Cease requested"), value: formatDate(p.cease_requested_at) },
    { label: t("Ceased"), value: formatDate(p.ceased_at) },
    { label: t("Chargeable"), value: CHARGEABLES[p.chargeable] ?? p.chargeable },
    { label: t("Owned by"), value: t(OWNED_BY[p.owned_by] ?? (p.owned_by ? String(p.owned_by) : "—")) },
    { label: t("Notes"), value: <span className="whitespace-pre-wrap">{p.notes || "—"}</span> },
  ];
  if (superUser) rows.push({ label: t("Private notes"), value: <span className="whitespace-pre-wrap">{p.private_notes || "—"}</span> }, { label: t("LoA code"), value: p.loa_code || "—" }, { label: t("Colo billing ref"), value: p.colo_billing_ref || "—" });
  return (
    <div className="space-y-4">
      <DetailList items={rows} />
      <div className="flex flex-wrap gap-2">
        {p.loa_code && <Button variant="outline" size="sm" asChild><a href={`/api/v4/ui/patch-panel-ports/${id}/loa.pdf`}>{t("Download LoA (PDF)")}</a></Button>}
        {p.loa_code && <Button variant="outline" size="sm" asChild><a href={`/api/v4/ui/patch-panel-port/${id}/loa`} target="_blank" rel="noreferrer">{t("View LoA")}</a></Button>}
        {p.customer && superUser && Object.entries(PPP_EMAIL_TYPES).map(([k, label]) => <Button key={k} variant="outline" size="sm" onClick={() => setEmailType(Number(k))}><Mail />{t(label)}</Button>)}
      </div>
      <PortEmailDialog portId={id} type={emailType} onClose={() => setEmailType(null)} />
      <PortFiles portId={id} files={p.files ?? []} superUser={superUser} onChanged={refresh} />
      {superUser && (
        <div className="space-y-2">
          <h4 className="text-sm font-semibold">{t("History")}</h4>
          {data.histories.length === 0 ? <p className="text-sm text-muted-foreground">{t("No history.")}</p> : data.histories.map((h) => (
            <div key={h.id} className="rounded-md border">
              <button type="button" className="flex w-full items-center gap-3 px-3 py-2 text-left text-sm hover:bg-accent" onClick={() => setExpanded(expanded === h.id ? null : h.id)}>
                <StatusBadge tone={pppTone(h.state)}>{t(PPP_STATES[h.state] ?? "")}</StatusBadge>
                <span className="font-medium">{h.customer || "—"}</span>
                <span className="text-muted-foreground">{t("ceased")}{formatDate(h.ceased_at)}</span>
                <span className="ml-auto text-xs text-muted-foreground">{(h.files ?? []).length} {"file"}{(h.files ?? []).length === 1 ? "" : t("s")}</span>
              </button>
              {expanded === h.id && (
                <div className="space-y-2 border-t px-3 py-2 text-sm">
                  <p className="text-muted-foreground">{t("Number")}{h.number} {t("· assigned")}{formatDate(h.assigned_at)} {t("· connected")}{formatDate(h.connected_at)}</p>
                  {h.notes && <p className="whitespace-pre-wrap">{h.notes}</p>}
                  {h.private_notes && <p className="whitespace-pre-wrap text-muted-foreground">{t("Private:")}{h.private_notes}</p>}
                  <ul className="space-y-1">
                    {(h.files ?? []).map((f) => (
                      <li key={f.id} className="flex items-center gap-2"><FileIcon className="size-4" />{f.name}<span className="text-xs text-muted-foreground">{f.uploaded_by} · {formatDate(f.uploaded_at, true)}</span>
                        <span className="ml-auto flex gap-1">
                          <Button variant="ghost" size="icon-sm" title={f.is_private ? t("Make visible to customer") : t("Make private")} onClick={async () => { try { await post(`/api/v4/ui/patch-panel-port-history-files/${f.id}/toggle-privacy`); refresh(); } catch (e) { toast.error((e as Error).message); } }}>{f.is_private ? <Lock /> : <Unlock />}</Button>
                          <Button variant="ghost" size="icon-sm" title={t("Download")} onClick={() => dl(`/api/v4/ui/patch-panel-port-history-files/${f.id}/download`, f.name)}><Download /></Button>
                          <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={async () => { if (!confirm(`Delete ${f.name}?`)) return; try { await post(`/api/v4/ui/patch-panel-port-history-files/${f.id}/delete`); refresh(); } catch (e) { toast.error((e as Error).message); } }}><Trash2 /></Button>
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** Customer-facing patch panel port page (upstream patch-panel-port/view/{ppp}). */
export function PatchPanelPortViewPage() {
  const { id } = useParams();
  const { user } = useSession();
  const navigate = useNavigate();
  return (
    <>
      <PageHeader title={t("Cross connect")} description={t("Patch panel port details, files and letter of authority.")} breadcrumbs={[{ label: t("Dashboard"), href: "/dashboard" }, { label: `Port ${id}` }]}
        actions={<Button variant="outline" size="sm" onClick={() => navigate(-1)}><ArrowLeft />{t("Back")}</Button>} />
      {id && <PortView id={Number(id)} superUser={!!user?.is_superuser} />}
    </>
  );
}

/** All ports with the advanced filters (upstream admin/patch-panel-port/list + advanced-list). */
export function PatchPanelPortsPage() {
  const [f, setF] = useState({ location: "", cabinet: "", type: "", available: false, prewiredOnly: false });
  const [advanced, setAdvanced] = useState(false);
  const list = useQuery<{ ports: PPPPort[]; summary?: string }>({ queryKey: ["patch-panel-ports", "all", advanced, f], queryFn: () => get<{ ports: PPPPort[]; summary?: string }>("/api/v4/ui/patch-panel-ports", { advanced: advanced ? 1 : undefined, ...f }) });
  const form = useQuery<{ cabinets: PanelFormOpts["cabinets"]; cable_types: Record<string, string> }>({ queryKey: ["patch-panel-form"], queryFn: () => get("/api/v4/ui/patch-panels/form") });
  const locations = useMemo(() => {
    const m = new Map<number, string>();
    for (const c of form.data?.cabinets ?? []) if (c.locationid && c.location?.name) m.set(c.locationid, c.location.name);
    return Array.from(m.entries());
  }, [form.data]);
  return (
    <>
      <PageHeader title={t("Patch panel ports")} description={t("All ports across panels. Use the filters to find a free port for a cross connect.")} />
      <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border p-3">
        <label className="flex items-center gap-2 text-sm"><Checkbox checked={advanced} onCheckedChange={(v) => setAdvanced(!!v)} />{t("Advanced filter")}</label>
        {advanced && (
          <>
            <div className="space-y-1"><Label>{t("Location")}</Label><Select value={f.location || NONE} onValueChange={(v) => setF((p) => ({ ...p, location: v === NONE ? "" : v }))}><SelectTrigger className="h-8 w-40 bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("All locations")}</SelectItem>{locations.map(([id, n]) => <SelectItem key={String(id)} value={String(id)}>{n}</SelectItem>)}</SelectContent></Select></div>
            <div className="space-y-1"><Label>{t("Rack")}</Label><Select value={f.cabinet || NONE} onValueChange={(v) => setF((p) => ({ ...p, cabinet: v === NONE ? "" : v }))}><SelectTrigger className="h-8 w-40 bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("All cabinets")}</SelectItem>{(form.data?.cabinets ?? []).map((c) => <SelectItem key={c.id} value={String(c.id)}>{c.name}</SelectItem>)}</SelectContent></Select></div>
            <div className="space-y-1"><Label>{t("Cable type")}</Label><Select value={f.type || NONE} onValueChange={(v) => setF((p) => ({ ...p, type: v === NONE ? "" : v }))}><SelectTrigger className="h-8 w-36 bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("All cable types")}</SelectItem>{Object.entries(form.data?.cable_types ?? {}).map(([k, v]) => <SelectItem key={k} value={k}>{v}</SelectItem>)}</SelectContent></Select></div>
            <label className="flex items-center gap-2 pb-2 text-sm"><Checkbox checked={f.available} onCheckedChange={(v) => setF((p) => ({ ...p, available: !!v }))} />{t("Available for use")}</label>
            <label className="flex items-center gap-2 pb-2 text-sm"><Checkbox checked={f.prewiredOnly} onCheckedChange={(v) => setF((p) => ({ ...p, prewiredOnly: !!v }))} />{t("Prewired only")}</label>
          </>
        )}
        {list.data?.summary && <p className="w-full text-xs text-muted-foreground">{list.data.summary}</p>}
      </div>
      <div className="rounded-lg border">
        <Table>
          <TableHeader><TableRow><TableHead>{t("Panel")}</TableHead><TableHead>{t("Port")}</TableHead><TableHead>{t("State")}</TableHead><TableHead>{t("Customer")}</TableHead><TableHead>{t("Facility")}</TableHead><TableHead>{t("Switch port")}</TableHead><TableHead className="text-right">{t("Files")}</TableHead><TableHead className="w-20" /></TableRow></TableHeader>
          <TableBody>
            {(list.data?.ports ?? []).map((p) => (
              <TableRow key={p.id}>
                <TableCell>{p.ppname}</TableCell>
                <TableCell className="font-medium">{p.prefix}.{p.number}{p.nbslave ? ` / ${p.slavenumber}` : ""}</TableCell>
                <TableCell><StatusBadge tone={pppTone(p.state)}>{t(p.state_text ?? PPP_STATES[p.state] ?? "")}</StatusBadge></TableCell>
                <TableCell>{p.cname ?? "—"}</TableCell>
                <TableCell className="text-muted-foreground">{p.location_name ?? "—"}</TableCell>
                <TableCell className="text-muted-foreground">{p.sname && p.spname ? `${p.sname} :: ${p.spname}` : "—"}</TableCell>
                <TableCell className="text-right text-muted-foreground">{p.files ?? 0}</TableCell>
                <TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Open panel")} asChild><Link to={`/admin/patch-panels/${p.patch_panel_id}`}><ArrowLeft /></Link></Button></TableCell>
              </TableRow>
            ))}
            {list.data && list.data.ports.length === 0 && <TableRow><TableCell colSpan={8} className="text-center text-muted-foreground">{t("No ports")}</TableCell></TableRow>}
          </TableBody>
        </Table>
      </div>
    </>
  );
}
