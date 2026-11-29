import { cloneElement, isValidElement, useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link2Off, Pencil, Plus, RefreshCw, Split, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { api, get, post } from "@/lib/api";
import { t } from "@/i18n";
import { PageHeader, SearchInput, EmptyState, StatusBadge, CardSection, DetailList } from "@/components/app/page";
import { Skeleton } from "@/components/ui/skeleton";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { Fld, Check } from "@/components/app/field";
import { InterfaceCard } from "@/pages/dashboard";
import { formatMac, PI_STATUS } from "@/lib/format";

// Virtual / physical / VLAN interfaces (upstream admin/interfaces/*): list,
// three-step wizard, editor (PIs, VLIs, sFlow receivers).

export interface VIOpts {
  customers: { id: number; name: string }[];
  vlans: { id: number; name: string }[];
  switches: { id: number; name: string }[];
  speeds: Record<string, string>;
  duplex: Record<string, string>;
  statuses: Record<string, string>;
  max_prefix_enabled: boolean;
  hostname_required: boolean;
}
export const useVIOpts = (enabled = true) => useQuery<VIOpts>({ queryKey: ["vi-opts"], queryFn: () => get<VIOpts>("/api/v4/ui/interfaces/form"), enabled });

export interface PI { id: number; switchportid: number | null; status: number; speed: number; duplex: string; rate_limit: number | null; notes: string | null; fanout_physical_interface_id: number | null; autoneg: boolean; switch_port_name: string; switch_port_type: number; switch_id: number; switch_name: string; fanout_switch_port: string }
export interface VLI { id: number; vlanid: number; ipv4enabled: boolean; ipv4_address: { id: number; address: string } | null; ipv4hostname: string | null; ipv4bgpmd5secret: string | null; ipv4maxbgpprefix: number | null; ipv4canping: boolean; ipv4monitorrcbgp: boolean; ipv6enabled: boolean; ipv6_address: { id: number; address: string } | null; ipv6hostname: string | null; ipv6bgpmd5secret: string | null; ipv6maxbgpprefix: number | null; ipv6canping: boolean; ipv6monitorrcbgp: boolean; mcastenabled: boolean; irrdbfilter: boolean; rsclient: boolean; rsmorespecifics: boolean; as112client: boolean; busyhost: boolean; notes: string | null; Vlan: { id: number; name: string; number: number } | null; Layer2Addresses: { id: number; mac: string }[] }
export interface InterfaceDetail { vi: { id: number; custid: number; name: string | null; description: string | null; mtu: number | null; trunk: boolean; channelgroup: number | null; lag_framing: boolean; fastlacp: boolean }; customer: { id: number; name: string; shortname: string; formatted_name: string }; physical_interfaces: PI[]; vlan_interfaces: VLI[]; sflow_receivers: { id: number; virtual_interface_id: number | null; dst_ip: string; dst_port: number }[] }

const NONE = "__none__";
type Values = Record<string, string | boolean>;
const str = (vals: Values, k: string) => (vals[k] === undefined || vals[k] === null ? "" : String(vals[k]));
const bool = (vals: Values, k: string) => vals[k] === true || vals[k] === "1" || vals[k] === "true";
const num = (vals: Values, k: string) => Number(str(vals, k)) || 0;
const fromObject = (o: Record<string, unknown> | null | undefined): Values => { const out: Values = {}; if (o) for (const [k, x] of Object.entries(o)) out[k] = x === null || x === undefined ? "" : typeof x === "boolean" ? x : String(x); return out; };
const rnd = (n: number) => Array.from(crypto.getRandomValues(new Uint8Array(n))).map((x) => "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"[x % 62]).join("");

function Sel({ label, value, onChange, options, disabled, required }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; disabled?: boolean; required?: boolean }) {
  return (
    <div className="space-y-1.5"><Label>{t(label)}{required && <span className="text-destructive"> *</span>}</Label>
      <Select value={value || NONE} onValueChange={(x) => onChange(x === NONE ? "" : x)} disabled={disabled}><SelectTrigger aria-label={t(label)} className="w-full bg-background"><SelectValue /></SelectTrigger><SelectContent>
        {!required && <SelectItem value={NONE}>{t("— none —")}</SelectItem>}
        {options.map((o) => <SelectItem key={o.value} value={o.value}>{t(o.label)}</SelectItem>)}
      </SelectContent></Select>
    </div>
  );
}
const mapOpts = (m: Record<string, string> | undefined) => Object.entries(m ?? {}).map(([value, label]) => ({ value, label }));

/** Address picker: free addresses of the VLAN as datalist + free text. */
function AddressInput({ label, value, onChange, vlan, protocol, required }: { label: string; value: string; onChange: (v: string) => void; vlan: number; protocol: number; required?: boolean }) {
  const { data } = useQuery<{ id: number; address: string }[]>({ queryKey: ["free-addresses", vlan, protocol], queryFn: () => get<{ id: number; address: string }[]>(`/api/v4/ui/ip-addresses/free?vlan=${vlan}&protocol=${protocol}&count=200`), enabled: vlan > 0 });
  const id = `addr-${protocol}-${label.replace(/\W+/g, "")}`;
  return (
    <Fld label={label} required={required} hint="Pick a free address from the VLAN pool or type a new one.">
      <Input id={id} list={id + "-list"} className="font-mono" value={value} onChange={(e) => onChange(e.target.value)} disabled={vlan <= 0} />
      <datalist id={id + "-list"}>{(data ?? []).map((a) => <option key={a.id} value={a.address}>{t("free")}</option>)}</datalist>
    </Fld>
  );
}

// ---------------------------------------------------------------------------
// Forms
// ---------------------------------------------------------------------------

/** Shared VLAN-interface fields (IPv4 + IPv6 sections). */
function VLIFields({ vals, set, opts, vlan, errors }: { vals: Values; set: (k: string, v: string | boolean) => void; opts: VIOpts; vlan: number; errors?: Record<string, string[]> }) {
  const section = (p: "ipv4" | "ipv6", title: string, proto: number) => {
    const en = bool(vals, p + "enabled");
    return (
      <CardSection key={p} title={`${title} ${en ? "" : t("(disabled)")}`} actions={<Check label={`${title} enabled`} checked={en} onChange={(x) => set(p + "enabled", x)} />}>
        <div className="grid gap-4 sm:grid-cols-2">
          <AddressInput label={`${title} address`} value={str(vals, p + "address")} onChange={(x) => set(p + "address", x)} vlan={vlan} protocol={proto} required={en && opts.hostname_required} />
          <Fld label={`${title} hostname`} required={en && opts.hostname_required}><Input value={str(vals, p + "hostname")} onChange={(e) => set(p + "hostname", e.target.value)} maxLength={255} /></Fld>
          <Fld label={`${title} BGP MD5 secret`} hint="MD5 secret for route server / collector / AS112 BGP sessions.">
            <div className="flex gap-2"><Input className="font-mono" value={str(vals, p + "bgpmd5secret")} onChange={(e) => set(p + "bgpmd5secret", e.target.value)} maxLength={255} /><Button type="button" variant="outline" size="icon-sm" title={t("Generate")} onClick={() => set(p + "bgpmd5secret", rnd(20))}><RefreshCw /></Button></div>
          </Fld>
          {(opts.max_prefix_enabled || str(vals, p + "maxbgpprefix")) && <Fld label={`${title} max BGP prefixes`}><Input type="number" min={0} value={str(vals, p + "maxbgpprefix")} onChange={(e) => set(p + "maxbgpprefix", e.target.value)} /></Fld>}
          <div className="flex flex-wrap gap-4 pt-4"><Check label={`${title} ping allowed`} checked={bool(vals, p + "canping")} onChange={(x) => set(p + "canping", x)} /><Check label={`${title} monitor route collector BGP`} checked={bool(vals, p + "monitorrcbgp")} onChange={(x) => set(p + "monitorrcbgp", x)} /></div>
        </div>
      </CardSection>
    );
  };
  return (
    <>
      <Sel label="VLAN" value={str(vals, "vlanid")} onChange={(x) => set("vlanid", x)} options={(opts.vlans ?? []).map((x) => ({ value: String(x.id), label: x.name }))} required />
      <div className="flex flex-wrap gap-4"><Check label="Route server client" checked={bool(vals, "rsclient")} onChange={(x) => set("rsclient", x)} /><Check label="IRRDB filtering" checked={bool(vals, "irrdbfilter")} onChange={(x) => set("irrdbfilter", x)} /><Check label="Allow more specifics" checked={bool(vals, "rsmorespecifics")} onChange={(x) => set("rsmorespecifics", x)} /><Check label="Multicast enabled" checked={bool(vals, "mcastenabled")} onChange={(x) => set("mcastenabled", x)} /><Check label="AS112 client" checked={bool(vals, "as112client")} onChange={(x) => set("as112client", x)} /></div>
      <div className="grid gap-4 lg:grid-cols-2">{section("ipv4", "IPv4", 4)}{section("ipv6", "IPv6", 6)}</div>
      <Fld label="Notes"><Textarea rows={2} value={str(vals, "notes")} onChange={(e) => set("notes", e.target.value)} /></Fld>
    </>
  );
}

/** Physical interface form (switch → port → status/speed/duplex…, fanout). */
function PIFields({ vals, set, opts, errors, currentPort }: { vals: Values; set: (k: string, v: string | boolean) => void; opts: VIOpts; errors?: Record<string, string[]>; currentPort?: number }) {
  const switchId = str(vals, "switch");
  const ports = useQuery<{ ports: { id: number; name: string; type: number; pi_id: number | null; vi_id: number | null }[] }>({ queryKey: ["wizard-ports", switchId], queryFn: () => get(`/api/v4/ui/switches/${switchId}/ports-for-wizard`), enabled: !!switchId });
  const portOpts = useMemo(() => (ports.data?.ports ?? []).filter((p) => !p.pi_id || p.id === currentPort || p.id === num(vals, "switchportid")).map((p) => ({ value: String(p.id), label: `${p.name}${p.pi_id ? t(" (in use)") : ""}` })), [ports.data, currentPort, vals]);
  const fanout = bool(vals, "fanout");
  return (
    <>
      <div className="grid gap-4 sm:grid-cols-2">
        <Sel label="Switch" value={switchId} onChange={(x) => { set("switch", x); set("switchportid", ""); }} options={(opts.switches ?? []).map((s) => ({ value: String(s.id), label: s.name }))} required />
        <Sel label="Switch port" value={str(vals, "switchportid")} onChange={(x) => set("switchportid", x)} options={portOpts} required />
        <Sel label="Status" value={str(vals, "status")} onChange={(x) => set("status", x)} options={mapOpts(opts.statuses)} required />
        <Sel label="Speed" value={str(vals, "speed")} onChange={(x) => set("speed", x)} options={mapOpts(opts.speeds)} required />
        <Sel label="Duplex" value={str(vals, "duplex")} onChange={(x) => set("duplex", x)} options={mapOpts(opts.duplex)} required />
        <Fld label="Rate limit" hint="Optional rate limit in Kbps."><Input type="number" min={0} value={str(vals, "rate_limit")} onChange={(e) => set("rate_limit", e.target.value)} /></Fld>
        <div className="flex flex-wrap gap-4 pt-5"><Check label="Auto-negotiation" checked={bool(vals, "autoneg")} onChange={(x) => set("autoneg", x)} /><Check label="Fanout port" checked={fanout} onChange={(x) => set("fanout", x)} /></div>
        {fanout && <Sel label="Fanout switch port" value={str(vals, "switch-port-fanout")} onChange={(x) => set("switch-port-fanout", x)} options={portOpts} required />}
        <Fld label="Notes" className="sm:col-span-2"><Textarea rows={2} value={str(vals, "notes")} onChange={(e) => set("notes", e.target.value)} /></Fld>
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// Wizard
// ---------------------------------------------------------------------------

export function InterfaceWizardDialog({ open, onClose, custId }: { open: boolean; onClose: () => void; custId?: number }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const opts = useVIOpts(open);
  const [step, setStep] = useState(1);
  const [vals, setVals] = useState<Values>({ custid: custId ? String(custId) : "", status: "1", speed: "1000", duplex: "full", autoneg: true, ipv4enabled: true, ipv6enabled: false, rsclient: false, irrdbfilter: false, rsmorespecifics: false, as112client: false, mcastenabled: false, trunk: false });
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setStep(1); setErrors(undefined); setVals({ custid: custId ? String(custId) : "", status: "1", speed: "1000", duplex: "full", autoneg: true, ipv4enabled: true, ipv6enabled: false, rsclient: false, irrdbfilter: false, rsmorespecifics: false, as112client: false, mcastenabled: false, trunk: false }); } }, [open, custId]);
  const set = (k: string, x: string | boolean) => setVals((p) => ({ ...p, [k]: x }));
  const body = () => {
    const o: Record<string, unknown> = { ...vals };
    for (const k of ["custid", "vlanid", "switch", "switchportid", "status", "speed", "rate_limit", "ipv4maxbgpprefix", "ipv6maxbgpprefix"]) o[k] = num(vals, k);
    return o;
  };
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      const r = await post<{ id: number; message: string; warning?: string }>("/api/v4/ui/virtual-interfaces/wizard", body());
      toast.success(t(r.message ?? "Virtual interface created."));
      if (r.warning) toast.warning(t(r.warning));
      qc.invalidateQueries({ queryKey: ["vis"] });
      qc.invalidateQueries({ queryKey: ["customer"] });
      qc.invalidateQueries({ queryKey: ["wizard-ports"] });
      onClose();
      navigate(`/admin/interfaces/${r.id}`);
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const custOpts = (opts.data?.customers ?? []).map((c) => ({ value: String(c.id), label: c.name }));
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-4xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("New virtual interface")}</DialogTitle><DialogDescription>{t("Step {n} of 3: {what}", { n: step, what: step === 1 ? t("member, VLAN and physical port") : step === 2 ? t("IPv4 details") : t("IPv6 details") })}</DialogDescription></DialogHeader>
        {open && opts.data && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            {step === 1 && (
              <>
                <Sel label="Customer" value={str(vals, "custid")} onChange={(x) => set("custid", x)} options={custOpts} required />
                <Sel label="VLAN" value={str(vals, "vlanid")} onChange={(x) => set("vlanid", x)} options={(opts.data?.vlans ?? []).map((x) => ({ value: String(x.id), label: x.name }))} required />
                <PIFields vals={vals} set={set} opts={opts.data!} />
                <div className="flex flex-wrap gap-4"><Check label="802.1Q trunk" checked={bool(vals, "trunk")} onChange={(x) => set("trunk", x)} /><Check label="Route server client" checked={bool(vals, "rsclient")} onChange={(x) => set("rsclient", x)} /><Check label="IRRDB filtering" checked={bool(vals, "irrdbfilter")} onChange={(x) => set("irrdbfilter", x)} /><Check label="Allow more specifics" checked={bool(vals, "rsmorespecifics")} onChange={(x) => set("rsmorespecifics", x)} /><Check label="AS112 client" checked={bool(vals, "as112client")} onChange={(x) => set("as112client", x)} /><Check label="Multicast enabled" checked={bool(vals, "mcastenabled")} onChange={(x) => set("mcastenabled", x)} /></div>
              </>
            )}
            {step === 2 && <CardSection title="IPv4" actions={<Check label="IPv4 enabled" checked={bool(vals, "ipv4enabled")} onChange={(x) => set("ipv4enabled", x)} />}><div className="grid gap-4 sm:grid-cols-2"><AddressInput label="IPv4 address" value={str(vals, "ipv4address")} onChange={(x) => set("ipv4address", x)} vlan={num(vals, "vlanid")} protocol={4} required={bool(vals, "ipv4enabled") && !!opts.data?.hostname_required} /><Fld label="IPv4 hostname" required={bool(vals, "ipv4enabled") && !!opts.data?.hostname_required}><Input value={str(vals, "ipv4hostname")} onChange={(e) => set("ipv4hostname", e.target.value)} maxLength={255} /></Fld><Fld label="IPv4 BGP MD5 secret"><div className="flex gap-2"><Input className="font-mono" value={str(vals, "ipv4bgpmd5secret")} onChange={(e) => set("ipv4bgpmd5secret", e.target.value)} maxLength={255} /><Button type="button" variant="outline" size="icon-sm" onClick={() => set("ipv4bgpmd5secret", rnd(20))}><RefreshCw /></Button></div></Fld>{opts.data?.max_prefix_enabled && <Fld label="IPv4 max BGP prefixes"><Input type="number" min={0} value={str(vals, "ipv4maxbgpprefix")} onChange={(e) => set("ipv4maxbgpprefix", e.target.value)} /></Fld>}<div className="flex flex-wrap gap-4 pt-4"><Check label="IPv4 ping allowed" checked={bool(vals, "ipv4canping")} onChange={(x) => set("ipv4canping", x)} /><Check label="IPv4 monitor route collector BGP" checked={bool(vals, "ipv4monitorrcbgp")} onChange={(x) => set("ipv4monitorrcbgp", x)} /></div></div></CardSection>}
            {step === 3 && <CardSection title="IPv6" actions={<Check label="IPv6 enabled" checked={bool(vals, "ipv6enabled")} onChange={(x) => set("ipv6enabled", x)} />}><div className="grid gap-4 sm:grid-cols-2"><AddressInput label="IPv6 address" value={str(vals, "ipv6address")} onChange={(x) => set("ipv6address", x)} vlan={num(vals, "vlanid")} protocol={6} required={bool(vals, "ipv6enabled") && !!opts.data?.hostname_required} /><Fld label="IPv6 hostname" required={bool(vals, "ipv6enabled") && !!opts.data?.hostname_required}><Input value={str(vals, "ipv6hostname")} onChange={(e) => set("ipv6hostname", e.target.value)} maxLength={255} /></Fld><Fld label="IPv6 BGP MD5 secret"><div className="flex gap-2"><Input className="font-mono" value={str(vals, "ipv6bgpmd5secret")} onChange={(e) => set("ipv6bgpmd5secret", e.target.value)} maxLength={255} /><Button type="button" variant="outline" size="icon-sm" onClick={() => set("ipv6bgpmd5secret", rnd(20))}><RefreshCw /></Button></div></Fld>{opts.data?.max_prefix_enabled && <Fld label="IPv6 max BGP prefixes"><Input type="number" min={0} value={str(vals, "ipv6maxbgpprefix")} onChange={(e) => set("ipv6maxbgpprefix", e.target.value)} /></Fld>}<div className="flex flex-wrap gap-4 pt-4"><Check label="IPv6 ping allowed" checked={bool(vals, "ipv6canping")} onChange={(x) => set("ipv6canping", x)} /><Check label="IPv6 monitor route collector BGP" checked={bool(vals, "ipv6monitorrcbgp")} onChange={(x) => set("ipv6monitorrcbgp", x)} /></div></div></CardSection>}
            <DialogFooter>
              <Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button>
              {step > 1 && <Button type="button" variant="outline" size="sm" onClick={() => setStep(step - 1)}>{t("Back")}</Button>}
              {step < 3 ? <Button key="next" type="button" size="sm" onClick={() => setStep(step + 1)}>{t("Next")}</Button> : <Button key="create" type="submit" size="sm" disabled={busy}>{busy ? t("Saving…") : t("Create")}</Button>}
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

// ---------------------------------------------------------------------------
// Editor page
// ---------------------------------------------------------------------------

function VIDialog({ open, onClose, d }: { open: boolean; onClose: () => void; d: InterfaceDetail }) {
  const qc = useQueryClient();
  const [vals, setVals] = useState<Values>({});
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setVals({ ...fromObject(d.vi as unknown as Record<string, unknown>), custid: String(d.vi.custid), lag_framing: d.vi.lag_framing, fastlacp: d.vi.fastlacp, trunk: d.vi.trunk }); setErrors(undefined); } }, [open, d]);
  const set = (k: string, x: string | boolean) => setVals((p) => ({ ...p, [k]: x }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try {
      const body = { ...vals, custid: num(vals, "custid"), mtu: str(vals, "mtu") === "" ? null : num(vals, "mtu"), channelgroup: str(vals, "channelgroup") === "" ? null : num(vals, "channelgroup") };
      await post(`/api/v4/ui/virtual-interfaces/${d.vi.id}`, body);
      toast.success(t("Virtual interface updated."));
      qc.invalidateQueries({ queryKey: ["interface", String(d.vi.id)] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Edit virtual interface")}</DialogTitle></DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <FieldErrors errors={errors} />
          <Sel label="Customer" value={str(vals, "custid")} onChange={(x) => set("custid", x)} options={(d ? [{ value: String(d.customer.id), label: d.customer.formatted_name }] : [])} required />
          <div className="grid gap-4 sm:grid-cols-2">
            <Fld label="Name" hint="Bundle name (LAG), e.g. Po1 / ae0."><Input value={str(vals, "name")} onChange={(e) => set("name", e.target.value)} maxLength={255} /></Fld>
            <Fld label="Description"><Input value={str(vals, "description")} onChange={(e) => set("description", e.target.value)} maxLength={255} /></Fld>
            <Fld label="MTU"><Input type="number" min={1} max={64000} value={str(vals, "mtu")} onChange={(e) => set("mtu", e.target.value)} /></Fld>
            <Fld label="Channel group number"><Input type="number" value={str(vals, "channelgroup")} onChange={(e) => set("channelgroup", e.target.value)} /></Fld>
            <div className="flex flex-wrap gap-4 pt-5 sm:col-span-2"><Check label="LAG framing" checked={bool(vals, "lag_framing")} onChange={(x) => set("lag_framing", x)} /><Check label="Fast LACP" checked={bool(vals, "fastlacp")} onChange={(x) => set("fastlacp", x)} /><Check label="802.1Q trunk" checked={bool(vals, "trunk")} onChange={(x) => set("trunk", x)} /></div>
          </div>
          <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function PIDialog({ open, onClose, d, pi }: { open: boolean; onClose: () => void; d: InterfaceDetail; pi?: PI | null }) {
  const qc = useQueryClient();
  const opts = useVIOpts(open);
  const [vals, setVals] = useState<Values>({});
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!open) return;
    setErrors(undefined);
    if (pi) {
      const sw = String(pi.switch_id);
      setVals({ virtualinterfaceid: String(d.vi.id), switch: sw, switchportid: String(pi.switchportid ?? ""), status: String(pi.status), speed: String(pi.speed), duplex: pi.duplex, rate_limit: String(pi.rate_limit ?? ""), notes: pi.notes ?? "", autoneg: pi.autoneg, fanout: !!pi.fanout_physical_interface_id, "switch-port-fanout": "" });
    } else {
      setVals({ virtualinterfaceid: String(d.vi.id), switch: "", switchportid: "", status: "1", speed: "1000", duplex: "full", rate_limit: "", notes: "", autoneg: true, fanout: false, "switch-port-fanout": "" });
    }
  }, [open, pi, d]);
  const set = (k: string, x: string | boolean) => setVals((p) => ({ ...p, [k]: x }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try {
      const body: Record<string, unknown> = { ...vals, virtualinterfaceid: d.vi.id, switch: num(vals, "switch"), switchportid: num(vals, "switchportid"), status: num(vals, "status"), speed: num(vals, "speed"), rate_limit: num(vals, "rate_limit") };
      const r = await post<{ message: string; infos?: string[]; warnings?: string[] }>(`/api/v4/ui/physical-interfaces${pi ? `/${pi.id}` : ""}`, body);
      toast.success(t(r.message ?? "Saved"));
      (r.infos ?? []).forEach((m) => toast.info(m)); (r.warnings ?? []).forEach((m) => toast.warning(m));
      qc.invalidateQueries({ queryKey: ["interface", String(d.vi.id)] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{pi ? t("Edit physical interface") : t("Add physical interface")}</DialogTitle></DialogHeader>
        {open && opts.data && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <PIFields vals={vals} set={set} opts={opts.data} currentPort={pi?.switchportid ?? 0} />
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

function VLIDialog({ open, onClose, d, vli, duplicateTo }: { open: boolean; onClose: () => void; d: InterfaceDetail; vli?: VLI | null; duplicateTo?: number }) {
  const qc = useQueryClient();
  const opts = useVIOpts(open);
  const [vals, setVals] = useState<Values>({});
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!open) return;
    setErrors(undefined);
    if (vli) {
      setVals({ virtualinterfaceid: String(d.vi.id), vlanid: String(duplicateTo ?? vli.vlanid ?? ""), ipv4enabled: vli.ipv4enabled, ipv4address: duplicateTo ? "" : vli.ipv4_address?.address ?? "", ipv4hostname: vli.ipv4hostname ?? "", ipv4bgpmd5secret: vli.ipv4bgpmd5secret ?? "", ipv4maxbgpprefix: String(vli.ipv4maxbgpprefix ?? ""), ipv4canping: vli.ipv4canping, ipv4monitorrcbgp: vli.ipv4monitorrcbgp, ipv6enabled: vli.ipv6enabled, ipv6address: duplicateTo ? "" : vli.ipv6_address?.address ?? "", ipv6hostname: vli.ipv6hostname ?? "", ipv6bgpmd5secret: vli.ipv6bgpmd5secret ?? "", ipv6maxbgpprefix: String(vli.ipv6maxbgpprefix ?? ""), ipv6canping: vli.ipv6canping, ipv6monitorrcbgp: vli.ipv6monitorrcbgp, mcastenabled: vli.mcastenabled, irrdbfilter: vli.irrdbfilter, rsclient: vli.rsclient, rsmorespecifics: vli.rsmorespecifics, as112client: vli.as112client, notes: vli.notes ?? "" });
    } else {
      setVals({ virtualinterfaceid: String(d.vi.id), vlanid: "", ipv4enabled: true, ipv6enabled: false, rsclient: false, irrdbfilter: false, rsmorespecifics: false, as112client: false, mcastenabled: false, ipv4canping: true, ipv4monitorrcbgp: true });
    }
  }, [open, vli, duplicateTo, d]);
  const set = (k: string, x: string | boolean) => setVals((p) => ({ ...p, [k]: x }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try {
      const body: Record<string, unknown> = { ...vals, virtualinterfaceid: d.vi.id, vlanid: num(vals, "vlanid"), ipv4maxbgpprefix: num(vals, "ipv4maxbgpprefix"), ipv6maxbgpprefix: num(vals, "ipv6maxbgpprefix") };
      const path = duplicateTo ? `/api/v4/ui/vlan-interfaces/${vli!.id}/duplicate` : `/api/v4/ui/vlan-interfaces${vli ? `/${vli.id}` : ""}`;
      const r = await post<{ message: string; warning?: string }>(path, body);
      toast.success(t(r.message ?? "Saved"));
      if (r.warning) toast.warning(t(r.warning));
      qc.invalidateQueries({ queryKey: ["interface", String(d.vi.id)] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-4xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{duplicateTo ? t("Duplicate VLAN interface to another VLAN") : vli ? t("Edit VLAN interface") : t("Add VLAN interface")}</DialogTitle></DialogHeader>
        {open && opts.data && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <VLIFields vals={vals} set={set} opts={opts.data} vlan={num(vals, "vlanid")} />
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

export function InterfaceEditorPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const vlans = useQuery<{ id: number; name: string }[]>({ queryKey: ["vlans"], queryFn: async () => ((await get<Record<string, unknown>[]>("/api/v4/ui/vlans")) as { id: number; name: string }[]) });
  const { data: d, isLoading } = useQuery<InterfaceDetail>({ queryKey: ["interface", id], queryFn: () => get<InterfaceDetail>(`/api/v4/ui/interfaces/${id}`), enabled: !!id });
  const [viEdit, setViEdit] = useState(false);
  const [pi, setPi] = useState<PI | "new" | null>(null);
  const [vli, setVli] = useState<VLI | "new" | null>(null);
  const [dup, setDup] = useState<VLI | null>(null);
  const [dupVlan, setDupVlan] = useState("");
  const [dupTarget, setDupTarget] = useState(0);
  const [sflow, setSflow] = useState(false);
  const refresh = () => { qc.invalidateQueries({ queryKey: ["interface", id] }); qc.invalidateQueries({ queryKey: ["vis"] }); qc.invalidateQueries({ queryKey: ["customer"] }); qc.invalidateQueries({ queryKey: ["wizard-ports"] }); };
  if (isLoading || !d) return <div className="space-y-3"><Skeleton className="h-8 w-80" /><Skeleton className="h-64" /></div>;
  const del = async (path: string, what: string, after?: () => void) => {
    if (!confirm(t("Delete this {what}?", { what }))) return;
    try { const r = await post<{ success?: boolean; message?: string }>(path); if (r.success === false) { toast.error(t(r.message ?? "Failed")); return; } toast.success(t(r.message ?? "Deleted")); refresh(); after?.(); } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <>
      <PageHeader
        title={<span className="flex flex-wrap items-center gap-3">{d.vi.name || (d.vi.lag_framing ? `LAG ${d.vi.channelgroup ?? ""}` : `VI #${d.vi.id}`)}<span className="text-base font-normal text-muted-foreground">· {d.customer.formatted_name}</span></span>}
        description={<>{d.vi.description}{d.vi.mtu ? ` · MTU ${d.vi.mtu}` : ""}{d.vi.trunk ? ` · ${t("802.1Q trunk")}` : ""}</>}
        breadcrumbs={[{ label: t("Interfaces"), href: "/admin/interfaces" }, { label: `VI #${d.vi.id}` }]}
        actions={<><Button variant="outline" size="sm" asChild><Link to="/admin/interfaces">{t("Back")}</Link></Button><Button variant="outline" size="sm" onClick={() => setViEdit(true)}><Pencil />{t("Edit")}</Button><Button variant="destructive" size="sm" onClick={() => del(`/api/v4/ui/virtual-interfaces/${d.vi.id}/delete`, t("virtual interface"), () => navigate("/admin/interfaces"))}><Trash2 />{t("Delete")}</Button></>}
      />
      <div className="grid gap-4 lg:grid-cols-3">
        <CardSection title={t("Virtual interface")}>
          <DetailList items={[{ label: t("Customer"), value: <Link className="hover:underline" to={`/admin/customers/${d.customer.id}`}>{d.customer.formatted_name}</Link> }, { label: t("Name"), value: d.vi.name || "—" }, { label: t("Description"), value: d.vi.description || "—" }, { label: t("MTU"), value: d.vi.mtu ? String(d.vi.mtu) : "—" }, { label: t("Channel group"), value: d.vi.channelgroup ? String(d.vi.channelgroup) : "—" }, { label: t("LAG framing"), value: d.vi.lag_framing ? t("Yes") : t("No") }, { label: t("Fast LACP"), value: d.vi.fastlacp ? t("Yes") : t("No") }]} />
        </CardSection>
        <div className="space-y-4 lg:col-span-2">
          <CardSection title={t("Physical interfaces")} actions={<Button size="sm" variant="outline" onClick={() => setPi("new")}><Plus />{t("Add physical interface")}</Button>}>
            {d.physical_interfaces.length === 0 ? <EmptyState title={t("No physical interfaces")} /> : (
              <Table><TableHeader><TableRow><TableHead>{t("Switch port")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead>{t("Speed")}</TableHead><TableHead>{t("Duplex")}</TableHead><TableHead>{t("Rate limit")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
                <TableBody>{d.physical_interfaces.map((p) => (
                  <TableRow key={p.id}>
                    <TableCell><span className="font-medium">{p.switch_port_name || "—"}</span><span className="block text-xs text-muted-foreground">{p.switch_name}{p.fanout_switch_port ? ` · fanout: ${p.fanout_switch_port}` : ""}</span></TableCell>
                    <TableCell><StatusBadge tone={(p.status === 1 ? "success" : p.status === 2 ? "secondary" : "warning") as "success" | "secondary" | "warning"}>{PI_STATUS[p.status]?.label ?? p.status}</StatusBadge></TableCell>
                    <TableCell>{p.speed >= 1000 ? `${p.speed / 1000} Gbps` : `${p.speed} Mbps`}</TableCell>
                    <TableCell>{p.duplex}</TableCell>
                    <TableCell>{p.rate_limit ?? "—"}</TableCell>
                    <TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setPi(p)}><Pencil /></Button><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(`/api/v4/ui/physical-interfaces/${p.id}/delete`, t("physical interface"))}><Trash2 /></Button></TableCell>
                  </TableRow>
                ))}</TableBody></Table>
            )}
          </CardSection>
          <CardSection title={t("VLAN interfaces")} actions={<Button size="sm" variant="outline" onClick={() => setVli("new")}><Plus />{t("Add VLAN interface")}</Button>}>
            {d.vlan_interfaces.length === 0 ? <EmptyState title={t("No VLAN interfaces")} /> : (
              <Table><TableHeader><TableRow><TableHead>{t("VLAN")}</TableHead><TableHead>IPv4</TableHead><TableHead>IPv6</TableHead><TableHead>{t("RS client")}</TableHead><TableHead>{t("MACs")}</TableHead><TableHead className="w-28" /></TableRow></TableHeader>
                <TableBody>{d.vlan_interfaces.map((x) => (
                  <TableRow key={x.id}>
                    <TableCell className="font-medium">{x.Vlan?.name ?? `VLAN #${x.vlanid}`}</TableCell>
                    <TableCell><span className="font-mono text-xs">{x.ipv4_address?.address ?? "—"}</span>{x.ipv4hostname && <span className="block text-xs text-muted-foreground">{x.ipv4hostname}</span>}</TableCell>
                    <TableCell><span className="font-mono text-xs">{x.ipv6_address?.address ?? "—"}</span>{x.ipv6hostname && <span className="block text-xs text-muted-foreground">{x.ipv6hostname}</span>}</TableCell>
                    <TableCell>{x.rsclient ? <StatusBadge tone="default">RS</StatusBadge> : "—"}{x.irrdbfilter ? <StatusBadge tone="secondary" className="ml-1">IRRDB</StatusBadge> : null}{x.as112client ? <StatusBadge tone="outline" className="ml-1">AS112</StatusBadge> : null}</TableCell>
                    <TableCell><span className="font-mono text-xs">{(x.Layer2Addresses ?? []).map((l) => formatMac(l.mac)).join(", ") || "—"}</span></TableCell>
                    <TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setVli(x)}><Pencil /></Button><Button variant="ghost" size="icon-sm" title={t("Duplicate to another VLAN")} onClick={() => { setDup(x); setDupVlan(""); }}><Split /></Button><Button variant="ghost" size="icon-sm" title={t("Manage MAC addresses")} asChild><Link to={`/admin/layer2-addresses/vli/${x.id}`}>{t("MACs")}</Link></Button><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(`/api/v4/ui/vlan-interfaces/${x.id}/delete`, t("VLAN interface"))}><Trash2 /></Button></TableCell>
                  </TableRow>
                ))}</TableBody></Table>
            )}
          </CardSection>
          <CardSection title={t("sFlow receivers")} actions={<Button size="sm" variant="outline" onClick={() => setSflow(true)}><Plus />{t("Add sFlow receiver")}</Button>}>
            {d.sflow_receivers.length === 0 ? <EmptyState title={t("No sFlow receivers")} /> : (
              <Table><TableHeader><TableRow><TableHead>Destination</TableHead><TableHead className="w-20" /></TableRow></TableHeader><TableBody>{d.sflow_receivers.map((s) => (
                <TableRow key={s.id}><TableCell className="font-mono text-xs">{s.dst_ip}:{s.dst_port}</TableCell><TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(`/api/v4/ui/sflow-receivers/${s.id}/delete`, t("sFlow receiver"))}><Trash2 /></Button></TableCell></TableRow>
              ))}</TableBody></Table>
            )}
          </CardSection>
        </div>
      </div>
      <VIDialog open={viEdit} onClose={() => { setViEdit(false); refresh(); }} d={d} />
      <PIDialog open={pi !== null} onClose={() => { setPi(null); refresh(); }} d={d} pi={pi === "new" ? null : pi} />
      <VLIDialog open={vli !== null} onClose={() => { setVli(null); setDupTarget(0); refresh(); }} d={d} vli={vli === "new" ? null : vli} duplicateTo={vli && vli !== "new" && dupTarget ? dupTarget : undefined} />
      <Dialog open={!!dup} onOpenChange={(o) => !o && setDup(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader><DialogTitle>{t("Duplicate VLAN interface")}</DialogTitle><DialogDescription>{t("Copies the settings and configured MAC addresses onto a new VLAN interface on the chosen VLAN.")}</DialogDescription></DialogHeader>
          <div className="space-y-1.5"><Label>{t("Target VLAN")} *</Label>
            <Select value={dupVlan || NONE} onValueChange={(x) => setDupVlan(x === NONE ? "" : x)}><SelectTrigger aria-label={t("Target VLAN")} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>{(vlans.data ?? []).map((x) => <SelectItem key={x.id} value={String(x.id)}>{x.name}</SelectItem>)}</SelectContent></Select>
          </div>
          <DialogFooter><Button variant="outline" size="sm" onClick={() => setDup(null)}>{t("Cancel")}</Button><Button size="sm" disabled={!dupVlan} onClick={() => { setDupTarget(Number(dupVlan)); setVli(dup); setDup(null); }}>{t("Continue")}</Button></DialogFooter>
        </DialogContent>
      </Dialog>
      <SflowDialog open={sflow} onClose={() => { setSflow(false); refresh(); }} viId={d.vi.id} />
    </>
  );
}

function SflowDialog({ open, onClose, viId }: { open: boolean; onClose: () => void; viId: number }) {
  const [ip, setIp] = useState("");
  const [port, setPort] = useState("6343");
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setIp(""); setPort("6343"); setErrors(undefined); } }, [open]);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setErrors(undefined);
    try { await post("/api/v4/ui/sflow-receivers", { virtual_interface_id: viId, dst_ip: ip, dst_port: Number(port) || 0 }); toast.success(t("sFlow receiver created.")); onClose(); } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader><DialogTitle>{t("Add sFlow receiver")}</DialogTitle></DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <FieldErrors errors={errors} />
          <Fld label="Destination IP" required><Input className="font-mono" value={ip} onChange={(e) => setIp(e.target.value)} required /></Fld>
          <Fld label="Destination port" required><Input type="number" value={port} onChange={(e) => setPort(e.target.value)} required /></Fld>
          <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Add")}</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// ---------------------------------------------------------------------------
// List page
// ---------------------------------------------------------------------------

export function InterfacesPage() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [cust, setCust] = useState("");
  const [create, setCreate] = useState(false);
  const [searchParams, setSearchParams] = useSearchParams();
  const orphaned = searchParams.get("orphaned") === "1";
  const { data } = useQuery<any[]>({ queryKey: ["vis"], queryFn: () => get<any[]>("/api/v4/ui/virtual-interfaces") });
  const { data: customers } = useQuery<any[]>({ queryKey: ["customers", "list"], queryFn: () => get<any[]>("/api/v4/ui/customers") });
  const byId = useMemo(() => new Map((customers ?? []).map((c) => [c.id, c])), [customers]);
  const rows = useMemo(() => (data ?? []).filter((vi) => {
    if (cust && String(vi.custid) !== cust) return false;
    if (orphaned && (vi.PhysicalInterfaces ?? []).length > 0) return false;
    if (!q) return true;
    const c = byId.get(vi.custid);
    return [vi.name, vi.description, c?.name, c?.shortname, String(c?.autsys), String(vi.id), ...vi.PhysicalInterfaces.flatMap((p: any) => [p.Switcher?.name, p.SwitchPort?.name, p.SwitchPort?.ifName])].some((f) => f?.toLowerCase().includes(q.toLowerCase()));
  }), [data, q, byId, cust, orphaned]);
  const del = async (id: number) => {
    if (!confirm(t("Delete this {what}?", { what: t("virtual interface") }))) return;
    try { const r = await post<{ success?: boolean; message: string }>(`/api/v4/ui/virtual-interfaces/${id}/delete`); if (r.success === false) { toast.error(t(r.message)); return; } toast.success(t(r.message)); qc.invalidateQueries({ queryKey: ["vis"] }); } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <>
      <PageHeader title={t("Interfaces")} description={t("All virtual interfaces across members.")} actions={<Button size="sm" onClick={() => setCreate(true)}><Plus />{t("New interface")}</Button>} />
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput value={q} onChange={setQ} placeholder={t("Filter by member, ASN, switch or port…")} />
        <Select value={cust || NONE} onValueChange={(x) => setCust(x === NONE ? "" : x)}><SelectTrigger aria-label={t("Customer")} className="h-8 w-56 bg-background"><SelectValue placeholder={t("All customers")} /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("All customers")}</SelectItem>{(customers ?? []).map((c) => <SelectItem key={c.id} value={String(c.id)}>{c.formatted_name ?? c.name}</SelectItem>)}</SelectContent></Select>
        <Button variant={orphaned ? "secondary" : "outline"} size="sm" className="h-8" onClick={() => { const u = new URLSearchParams(searchParams); if (orphaned) u.delete("orphaned"); else u.set("orphaned", "1"); setSearchParams(u, { replace: true }); }}>{orphaned ? <><Link2Off />{t("Showing orphaned interfaces")}</> : t("Orphaned interfaces only")}</Button>
      </div>
      <div className="mt-4 space-y-4">
        {rows.map((vi) => (
          <div key={vi.id} className="space-y-1">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <button type="button" className="font-medium hover:underline" onClick={() => navigate(`/admin/interfaces/${vi.id}`)}>{byId.get(vi.custid)?.name ?? `Customer #${vi.custid}`}</button>
              <span className="text-muted-foreground">{t("AS")}{byId.get(vi.custid)?.autsys}</span>
              {vi.lag_framing && <StatusBadge tone="default">LAG {vi.channelgroup ?? ""}</StatusBadge>}
              {vi.PhysicalInterfaces.length === 0 && <StatusBadge tone="warning">{t("Orphaned — no physical interface")}</StatusBadge>}
              <span className="ml-auto flex gap-1"><Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => navigate(`/admin/interfaces/${vi.id}`)}><Pencil /></Button><Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => del(vi.id)}><Trash2 /></Button></span>
            </div>
            <InterfaceCard vi={vi} onOpen={() => navigate(`/admin/interfaces/${vi.id}`)} />
          </div>
        ))}
        {rows.length === 0 && <EmptyState title={t("No interfaces")} />}
      </div>
      <InterfaceWizardDialog open={create} onClose={() => setCreate(false)} />
    </>
  );
}
