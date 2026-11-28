import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { t } from "@/i18n";
import { PageHeader, SearchInput, EmptyState, StatusBadge, CardSection, DetailList } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { Fld, Check } from "@/components/app/field";
import { PI_STATUS } from "@/lib/format";

// Core bundles (upstream admin/core-bundle/*): list, create / edit wizard,
// delete, add / delete core links.

interface CoreLink { id: number; enabled: boolean; bfd: boolean; ipv4_subnet: string | null; side_a: Side; side_b: Side }
interface Side { pi: { id: number; status: number; speed: number; duplex: string; virtualinterfaceid: number }; switch_port: { id: number; name: string; switchid: number } | null; switch: { id: number; name: string } | null }
export interface CoreBundle { id: number; description: string; type: number; graph_title: string; bfd: boolean; ipv4_subnet: string | null; ipv6_subnet: string | null; stp: boolean; cost: number | null; preference: number | null; enabled: boolean; customer_id: number; customer_name: string; links: CoreLink[] }
interface CBOpts { customers: { id: number; name: string }[]; switches: { id: number; name: string }[]; types: Record<string, string>; speeds: Record<string, string>; duplex: Record<string, string> }

const NONE = "__none__";
type Values = Record<string, string | boolean>;
const str = (v: Values, k: string) => (v[k] === undefined || v[k] === null ? "" : String(v[k]));
const bool = (v: Values, k: string) => v[k] === true || v[k] === "1" || v[k] === "true";
const TYPES: Record<number, string> = { 0: "ECMP", 1: "L2-LAG (e.g. LACP)", 2: "L3-LAG" };

function Sel({ label, value, onChange, options, required, disabled }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; required?: boolean; disabled?: boolean }) {
  return (
    <div className="space-y-1.5"><Label>{t(label)}{required && <span className="text-destructive"> *</span>}</Label>
      <Select value={value || NONE} onValueChange={(x) => onChange(x === NONE ? "" : x)} disabled={disabled}><SelectTrigger aria-label={t(label)} className="w-full bg-background"><SelectValue /></SelectTrigger><SelectContent>
        {!required && <SelectItem value={NONE}>{t("— none —")}</SelectItem>}
        {options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
      </SelectContent></Select>
    </div>
  );
}

/** One core link row of the wizard: enabled, BFD, subnet, port A, port B. */
function LinkRow({ idx, link, setLink, opts, errors }: { idx: number; link: Values; setLink: (k: string, v: string | boolean) => void; opts: CBOpts; errors?: Record<string, string[]> }) {
  const [swA, setSwA] = useState("");
  const [swB, setSwB] = useState("");
  const portsA = useQuery<{ ports: { id: number; name: string; pi_id: number | null }[] }>({ queryKey: ["wizard-ports", swA], queryFn: () => get(`/api/v4/ui/switches/${swA}/ports-for-wizard`), enabled: !!swA });
  const portsB = useQuery<{ ports: { id: number; name: string; pi_id: number | null }[] }>({ queryKey: ["wizard-ports", swB], queryFn: () => get(`/api/v4/ui/switches/${swB}/ports-for-wizard`), enabled: !!swB });
  const portOpts = (d: typeof portsA.data) => (d?.ports ?? []).filter((p) => !p.pi_id).map((p) => ({ value: String(p.id), label: p.name }));
  return (
    <CardSection title={`${t("Core link")} #${idx + 1}`}>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <Sel label="Switch (side A)" value={swA} onChange={setSwA} options={(opts.switches ?? []).map((s) => ({ value: String(s.id), label: s.name }))} required />
        <Sel label="Switch port (side A)" value={str(link, "sp-a")} onChange={(v) => setLink("sp-a", v)} options={portOpts(portsA.data)} required />
        <Sel label="Switch (side B)" value={swB} onChange={setSwB} options={(opts.switches ?? []).map((s) => ({ value: String(s.id), label: s.name }))} required />
        <Sel label="Switch port (side B)" value={str(link, "sp-b")} onChange={(v) => setLink("sp-b", v)} options={portOpts(portsB.data)} required />
        <Fld label="IPv4 subnet" hint="Point-to-point /30 subnet of this link (L3-LAG / ECMP)."><Input className="font-mono" value={str(link, "subnet")} onChange={(e) => setLink("subnet", e.target.value)} /></Fld>
        <div className="flex flex-wrap gap-4 pt-5"><Check label="Enabled" checked={bool(link, "enabled")} onChange={(x) => setLink("enabled", x)} /><Check label="BFD" checked={bool(link, "bfd")} onChange={(x) => setLink("bfd", x)} /></div>
      </div>
      {errors?.[`cl-details.${idx}`] && <p className="mt-2 text-xs text-destructive">{errors[`cl-details.${idx}`].join(" ")}</p>}
    </CardSection>
  );
}

export function CoreBundleWizardDialog({ open, onClose, cb }: { open: boolean; onClose: () => void; cb?: CoreBundle | null }) {
  const qc = useQueryClient();
  const opts = useQuery<CBOpts>({ queryKey: ["cb-opts"], queryFn: () => get<CBOpts>("/api/v4/ui/core-bundles/form") });
  const [vals, setVals] = useState<Values>({});
  const [links, setLinks] = useState<Values[]>([{}]);
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!open) return;
    setErrors(undefined);
    if (cb) {
      setVals({ custid: String(cb.customer_id), description: cb.description, type: String(cb.type), graph_title: cb.graph_title, bfd: cb.bfd, ipv4_subnet: cb.ipv4_subnet ?? "", ipv6_subnet: cb.ipv6_subnet ?? "", stp: cb.stp, cost: String(cb.cost ?? ""), preference: String(cb.preference ?? ""), enabled: cb.enabled });
      setLinks([{}]);
    } else {
      setVals({ type: "1", bfd: false, stp: false, enabled: true, framing: false, "fast-lacp": false, "auto-neg": true, mtu: "9000", speed: "10000", duplex: "full" });
      setLinks([{ enabled: true }]);
    }
  }, [open, cb]);
  const set = (k: string, x: string | boolean) => setVals((p) => ({ ...p, [k]: x }));
  const setLink = (i: number) => (k: string, x: string | boolean) => setLinks((p) => p.map((l, j) => (j === i ? { ...l, [k]: x } : l)));
  const type = Number(str(vals, "type"));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try {
      const body: Record<string, unknown> = { ...vals, custid: Number(str(vals, "custid")) || 0, type: Number(str(vals, "type")) || 0, mtu: Number(str(vals, "mtu")) || 0, speed: Number(str(vals, "speed")) || 0, cost: Number(str(vals, "cost")) || 0, preference: Number(str(vals, "preference")) || 0,
        "cl-details": links.map((l) => ({ "enabled-cl": bool(l, "enabled"), bfd: bool(l, "bfd"), subnet: str(l, "subnet"), "hidden-sp-a": str(l, "sp-a"), "hidden-sp-b": str(l, "sp-b") })) };
      if (cb) delete body["cl-details"];
      const r = await post<{ message: string }>(`/api/v4/ui/core-bundles${cb ? `/${cb.id}/wizard` : "/wizard"}`, body);
      toast.success(t(r.message ?? "Saved"));
      qc.invalidateQueries({ queryKey: ["core-bundles"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const switchOpts = (opts.data?.switches ?? []).map((s) => ({ value: String(s.id), label: s.name }));
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-4xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{cb ? t("Edit core bundle") : t("New core bundle")}</DialogTitle><DialogDescription>{t("A core bundle links two of your switches: it creates the virtual interfaces, physical interfaces and core links in one go.")}</DialogDescription></DialogHeader>
        {open && opts.data && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <div className="grid gap-4 sm:grid-cols-2">
              <Sel label="Customer" value={str(vals, "custid")} onChange={(x) => set("custid", x)} options={(opts.data.customers ?? []).map((c) => ({ value: String(c.id), label: c.name }))} required />
              <Sel label="Type" value={str(vals, "type")} onChange={(x) => set("type", x)} options={Object.entries(opts.data.types).map(([value, label]) => ({ value, label }))} required />
              <Fld label="Description" required><Input value={str(vals, "description")} onChange={(e) => set("description", e.target.value)} maxLength={255} /></Fld>
              <Fld label="Graph title" required><Input value={str(vals, "graph_title")} onChange={(e) => set("graph_title", e.target.value)} maxLength={255} /></Fld>
              <Fld label="IPv4 subnet" required={type === 2}><Input className="font-mono" value={str(vals, "ipv4_subnet")} onChange={(e) => set("ipv4_subnet", e.target.value)} maxLength={18} /></Fld>
              <Fld label="IPv6 subnet"><Input className="font-mono" value={str(vals, "ipv6_subnet")} onChange={(e) => set("ipv6_subnet", e.target.value)} maxLength={43} /></Fld>
              <Fld label="Cost"><Input type="number" value={str(vals, "cost")} onChange={(e) => set("cost", e.target.value)} /></Fld>
              <Fld label="Preference"><Input type="number" value={str(vals, "preference")} onChange={(e) => set("preference", e.target.value)} /></Fld>
              <div className="flex flex-wrap gap-4 pt-5 sm:col-span-2"><Check label="Enabled" checked={bool(vals, "enabled")} onChange={(x) => set("enabled", x)} /><Check label="BFD" checked={bool(vals, "bfd")} onChange={(x) => set("bfd", x)} /><Check label="STP" checked={bool(vals, "stp")} onChange={(x) => set("stp", x)} /></div>
              {!cb && (<>
                <Fld label="MTU" required><Input type="number" min={0} max={64000} value={str(vals, "mtu")} onChange={(e) => set("mtu", e.target.value)} /></Fld>
                <Sel label="Speed" value={str(vals, "speed")} onChange={(x) => set("speed", x)} options={Object.entries(opts.data.speeds).map(([value, label]) => ({ value, label }))} required />
                <Sel label="Duplex" value={str(vals, "duplex")} onChange={(x) => set("duplex", x)} options={Object.entries(opts.data.duplex).map(([value, label]) => ({ value, label }))} required />
                <div className="flex flex-wrap gap-4 pt-5"><Check label="802.1Q framing" checked={bool(vals, "framing")} onChange={(x) => set("framing", x)} /><Check label="Fast LACP" checked={bool(vals, "fast-lacp")} onChange={(x) => set("fast-lacp", x)} /><Check label="Auto-negotiation" checked={bool(vals, "auto-neg")} onChange={(x) => set("auto-neg", x)} /></div>
                {type !== 0 && (<>
                  <Fld label="VI name (side A)" required><Input value={str(vals, "vi-name-a")} onChange={(e) => set("vi-name-a", e.target.value)} maxLength={255} /></Fld>
                  <Fld label="VI channel group (side A)" required><Input type="number" min={0} value={str(vals, "vi-channel-number-a")} onChange={(e) => set("vi-channel-number-a", e.target.value)} /></Fld>
                  <Fld label="VI name (side B)" required><Input value={str(vals, "vi-name-b")} onChange={(e) => set("vi-name-b", e.target.value)} maxLength={255} /></Fld>
                  <Fld label="VI channel group (side B)" required><Input type="number" min={0} value={str(vals, "vi-channel-number-b")} onChange={(e) => set("vi-channel-number-b", e.target.value)} /></Fld>
                </>)}
              </>)}
            </div>
            {!cb && (<>
              {links.map((l, i) => <LinkRow key={i} idx={i} link={l} setLink={setLink(i)} opts={opts.data} errors={errors} />)}
              <div className="flex flex-wrap gap-2">
                <Button type="button" variant="outline" size="sm" onClick={() => setLinks((p) => [...p, { enabled: true }])}><Plus />{t("Add another core link")}</Button>
                {links.length > 1 && <Button type="button" variant="ghost" size="sm" className="text-destructive" onClick={() => setLinks((p) => p.slice(0, -1))}><Trash2 />{t("Remove last core link")}</Button>}
              </div>
            </>)}
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{busy ? t("Saving…") : cb ? t("Save") : t("Create")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

function AddLinkDialog({ open, onClose, cbId }: { open: boolean; onClose: () => void; cbId: number }) {
  const qc = useQueryClient();
  const opts = useQuery<CBOpts>({ queryKey: ["cb-opts"], queryFn: () => get<CBOpts>("/api/v4/ui/core-bundles/form"), enabled: open });
  const [link, setLink] = useState<Values>({ enabled: true });
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setLink({ enabled: true }); setErrors(undefined); } }, [open]);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try {
      const body = { "cl-details": [{ "enabled-cl": bool(link, "enabled"), bfd: bool(link, "bfd"), subnet: str(link, "subnet"), "hidden-sp-a": str(link, "sp-a"), "hidden-sp-b": str(link, "sp-b") }] };
      const r = await post<{ message: string }>(`/api/v4/ui/core-bundles/${cbId}/links`, body);
      toast.success(t(r.message ?? "Core link created."));
      qc.invalidateQueries({ queryKey: ["core-bundles"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("Add core link")}</DialogTitle></DialogHeader>
        {open && opts.data && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <LinkRow idx={0} link={link} setLink={(k, v) => setLink((p) => ({ ...p, [k]: v }))} opts={opts.data} errors={errors} />
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Add")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

export function CoreBundlesPage() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [wizard, setWizard] = useState<"new" | CoreBundle | null>(null);
  const [addLink, setAddLink] = useState<CoreBundle | null>(null);
  const { data } = useQuery<CoreBundle[]>({ queryKey: ["core-bundles"], queryFn: () => get<CoreBundle[]>("/api/v4/ui/core-bundles") });
  const rows = useMemo(() => (data ?? []).filter((cb) => !q || [cb.description, cb.graph_title, cb.customer_name, TYPES[cb.type]].some((x) => x?.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const del = async (cb: CoreBundle) => {
    if (!confirm(t("Delete this {what}?", { what: t("core bundle") }))) return;
    try { const r = await post<{ message: string }>(`/api/v4/ui/core-bundles/${cb.id}/delete`); toast.success(t(r.message)); qc.invalidateQueries({ queryKey: ["core-bundles"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const delLink = async (cl: CoreLink) => {
    if (!confirm(t("Delete this {what}?", { what: t("core link") }))) return;
    try { const r = await post<{ success?: boolean; message: string }>(`/api/v4/ui/core-links/${cl.id}/delete`); if (r.success === false) { toast.error(t(r.message)); return; } toast.success(t(r.message)); qc.invalidateQueries({ queryKey: ["core-bundles"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] }); } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <>
      <PageHeader title={t("Core bundles")} description={t("Inter-switch links (L2/L3 LAG, ECMP) between your peering LAN switches.")} actions={<Button size="sm" onClick={() => setWizard("new")}><Plus />{t("New core bundle")}</Button>} />
      <SearchInput value={q} onChange={setQ} placeholder={t("Filter by description, title, customer or type…")} />
      <div className="mt-4 space-y-4">
        {rows.map((cb) => (
          <div key={cb.id} className="rounded-lg border">
            <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
              <span className="font-medium">{cb.description}</span>
              <StatusBadge tone={cb.enabled ? "success" : "secondary"}>{cb.enabled ? t("Enabled") : t("Disabled")}</StatusBadge>
              <StatusBadge tone="default">{TYPES[cb.type]}</StatusBadge>
              <span className="text-sm text-muted-foreground">{cb.graph_title}</span>
              <span className="ml-auto flex gap-1">
                <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setWizard(cb)}><Pencil /></Button>
                <Button variant="ghost" size="icon-sm" title={t("Add core link")} onClick={() => setAddLink(cb)}><Plus /></Button>
                <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(cb)}><Trash2 /></Button>
              </span>
            </div>
            <div className="grid gap-4 p-4 md:grid-cols-3">
              <DetailList items={[{ label: t("Customer"), value: <Link className="hover:underline" to={`/admin/customers/${cb.customer_id}`}>{cb.customer_name}</Link> }, { label: t("IPv4 subnet"), value: cb.ipv4_subnet || "—" }, { label: t("IPv6 subnet"), value: cb.ipv6_subnet || "—" }, { label: t("Cost"), value: cb.cost ?? "—" }, { label: t("Preference"), value: cb.preference ?? "—" }, { label: t("BFD / STP"), value: `${cb.bfd ? "BFD" : "—"} / ${cb.stp ? "STP" : "—"}` }]} />
              <div className="md:col-span-2">
                <Table>
                  <TableHeader><TableRow><TableHead>{t("Enabled")}</TableHead><TableHead>{t("Side A")}</TableHead><TableHead>{t("Side B")}</TableHead><TableHead>{t("Subnet")}</TableHead><TableHead className="w-12" /></TableRow></TableHeader>
                  <TableBody>
                    {cb.links.map((cl) => (
                      <TableRow key={cl.id}>
                        <TableCell>{cl.enabled ? <StatusBadge tone="success">{t("Yes")}</StatusBadge> : <StatusBadge tone="secondary">{t("No")}</StatusBadge>}</TableCell>
                        <TableCell><span className="font-medium">{cl.side_a.switch?.name ?? "—"}</span> <span className="font-mono text-xs">{cl.side_a.switch_port?.name ?? "—"}</span></TableCell>
                        <TableCell><span className="font-medium">{cl.side_b.switch?.name ?? "—"}</span> <span className="font-mono text-xs">{cl.side_b.switch_port?.name ?? "—"}</span></TableCell>
                        <TableCell className="font-mono text-xs">{cl.ipv4_subnet ?? "—"}{cl.bfd ? " · BFD" : ""}</TableCell>
                        <TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" disabled={cb.links.length <= 1} onClick={() => delLink(cl)}><Trash2 /></Button></TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            </div>
          </div>
        ))}
        {rows.length === 0 && <EmptyState title={t("No core bundles")} />}
      </div>
      <CoreBundleWizardDialog open={wizard !== null} cb={wizard === "new" ? null : wizard} onClose={() => setWizard(null)} />
      {addLink && <AddLinkDialog open={!!addLink} cbId={addLink.id} onClose={() => setAddLink(null)} />}
    </>
  );
}
