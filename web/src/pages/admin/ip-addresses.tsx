import { useMemo, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { Plus, Trash2, Network as NetworkIcon, Copy } from "lucide-react";
import { toast } from "sonner";
import { api, get, post } from "@/lib/api";
import { t } from "@/i18n";
import { useSession } from "@/context/session";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { RowActions } from "@/components/app/entity-dialog";
import { formatMac, formatDate } from "@/lib/format";

// IP address pools (upstream admin/ip-address/*): list per VLAN/protocol,
// bulk add from a network, delete, delete-by-network.

interface IPRow { id: number; address: string; vlan: string; vlanid: number; vliid: number | null; hostname: string; customer: string | null; customerid: number | null; viid: number | null }
interface IPList { protocol: number; vlan: number; ips: IPRow[]; vlans: { id: number; name: string }[] }

const NONE = "__none__";

export function IPAddressesPage() {
  const qc = useQueryClient();
  const [sp, setSp] = useSearchParams();
  const params = { get: (k: string) => sp.get(k) };
  const setParams = (p: { protocol: string; vlan: string }) => setSp({ protocol: p.protocol, vlan: p.vlan });
  const protocol = Number(params.get("protocol") ?? "4");
  const vlan = params.get("vlan") ?? "";
  const [q, setQ] = useState("");
  const [add, setAdd] = useState(false);
  const [delNet, setDelNet] = useState(false);
  const { data } = useQuery<IPList>({ queryKey: ["ip-addresses", protocol, vlan], queryFn: () => get<IPList>("/api/v4/ui/ip-addresses", { protocol, vlan: vlan || undefined }) });
  const rows = useMemo(() => (data?.ips ?? []).filter((ip) => !q || [ip.address, ip.hostname, ip.customer ?? ""].some((x) => x.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const refresh = () => qc.invalidateQueries({ queryKey: ["ip-addresses"] });
  const del = async (ip: IPRow) => {
    const r = await post<{ success: boolean; message: string }>(`/api/v4/ui/ip-addresses/${ip.id}/delete?protocol=${protocol}`);
    if (!r.success) { toast.error(t(r.message)); return; }
    toast.success(t(r.message));
    refresh();
  };
  const columns: ColumnDef<IPRow, unknown>[] = [
    { accessorKey: "address", header: t("Address"), cell: ({ row }) => <span className="font-mono text-xs">{row.original.address}</span> },
    { accessorKey: "hostname", header: t("Hostname") },
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }) => row.original.customerid ? <Link className="hover:underline" to={`/admin/customers/${row.original.customerid}`}>{row.original.customer}</Link> : <StatusBadge tone="success">{t("Free")}</StatusBadge> },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onDelete={row.original.vliid ? undefined : async () => { if (confirm(t("Delete this {what}?", { what: row.original.address }))) await del(row.original); }} deleteLabel={t("Delete IP address")} /> },
  ];
  return (
    <>
      <PageHeader title={t("IP addresses")} description={t("Per-VLAN address pools. Addresses are assigned to VLAN interfaces from the interface editor.")}
        actions={<>
          <Button variant="outline" size="sm" disabled={!vlan} onClick={() => setDelNet(true)}><Trash2 />{t("Delete by network")}</Button>
          <Button size="sm" disabled={!vlan} onClick={() => setAdd(true)}><Plus />{t("Add addresses")}</Button>
        </>} />
      <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border p-3">
        <div className="space-y-1"><Label>{t("Protocol")}</Label>
          <Select value={String(protocol)} onValueChange={(v) => setParams({ protocol: v, vlan })}><SelectTrigger className="w-32 bg-background"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="4">IPv4</SelectItem><SelectItem value="6">IPv6</SelectItem></SelectContent></Select>
        </div>
        <div className="space-y-1"><Label>{t("VLAN")}</Label>
          <Select value={vlan || NONE} onValueChange={(v) => setParams({ protocol: String(protocol), vlan: v === NONE ? "" : v })}><SelectTrigger className="w-64 bg-background"><SelectValue placeholder={t("Select a VLAN…")} /></SelectTrigger><SelectContent><SelectItem value={NONE}>{t("— none —")}</SelectItem>{(data?.vlans ?? []).map((v) => <SelectItem key={v.id} value={String(v.id)}>{v.name}</SelectItem>)}</SelectContent></Select>
        </div>
        {!vlan && <p className="text-xs text-muted-foreground">{t("Select a VLAN to list, add or delete its addresses.")}</p>}
      </div>
      <DataTable columns={columns} data={rows} empty={<EmptyState title={t("No addresses")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by address, hostname or customer…")} />} />
      <AddAddressesDialog open={add} onClose={() => setAdd(false)} vlan={Number(vlan)} protocol={protocol} onDone={() => { refresh(); setAdd(false); }} />
      <DeleteByNetworkDialog open={delNet} onClose={() => setDelNet(false)} vlan={Number(vlan)} onDone={() => { refresh(); setDelNet(false); }} />
    </>
  );
}

function AddAddressesDialog({ open, onClose, vlan, protocol, onDone }: { open: boolean; onClose: () => void; vlan: number; protocol: number; onDone: () => void }) {
  const [network, setNetwork] = useState("");
  const [decimal, setDecimal] = useState(false);
  const [skip, setSkip] = useState(true);
  const [overflow, setOverflow] = useState(false);
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      const r = await post<{ success: boolean; message: string; warning?: boolean }>("/api/v4/ui/ip-addresses", { vlan, network, decimal, skip, overflow });
      if (r.warning) toast.warning(t(r.message)); else toast.success(t(r.message));
      onDone();
    } catch (err) {
      setErrors(errorBody(err));
      const body = (err as { body?: { message?: string } }).body;
      toast.error(body?.message ?? (err as Error).message);
    } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Add addresses")}</DialogTitle><DialogDescription>{t("Every address of the network is added to the VLAN's pool.")}</DialogDescription></DialogHeader>
        {open && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <div className="space-y-1.5"><Label htmlFor="ipa-network">{t("Network")} *</Label><Input id="ipa-network" className="font-mono" placeholder={protocol === 6 ? "2001:db8::/64" : "192.0.2.0/24"} value={network} onChange={(e) => setNetwork(e.target.value)} required autoFocus /></div>
            {protocol === 6 && (
              <div className="flex items-center gap-2"><Checkbox id="ipa-decimal" checked={decimal} onCheckedChange={(v) => setDecimal(!!v)} /><Label htmlFor="ipa-decimal" className="font-normal">{t("Decimal only — last hextet must be numeric (e.g. 2001:db8::1, ::2 …).")}</Label></div>
            )}
            <div className="flex items-center gap-2"><Checkbox id="ipa-skip" checked={skip} onCheckedChange={(v) => setSkip(!!v)} /><Label htmlFor="ipa-skip" className="font-normal">{t("Skip addresses that already exist in the database.")}</Label></div>
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Add")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

function DeleteByNetworkDialog({ open, onClose, vlan, onDone }: { open: boolean; onClose: () => void; vlan: number; onDone: () => void }) {
  const [network, setNetwork] = useState("");
  const [preview, setPreview] = useState<{ protocol: number; ips: { id: number; address: string }[] } | null>(null);
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const run = async (doDelete: boolean) => {
    setBusy(true); setErrors(undefined);
    try {
      const r = await post<{ ips: { id: number; address: string }[]; protocol?: number; success?: boolean; message?: string }>(`/api/v4/ui/ip-addresses/delete-by-network/${vlan}`, { network, doDelete: doDelete ? "1" : "" });
      if (doDelete) { toast.success(t(r.message ?? "IP Addresses deleted.")); onDone(); } else { setPreview(r as typeof preview); if ((r.ips ?? []).length === 0) toast.info(t("No free addresses in this network.")); }
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Delete free addresses in a network")}</DialogTitle><DialogDescription>{t("Only addresses not assigned to a VLAN interface are deleted.")}</DialogDescription></DialogHeader>
        {open && (
          <form onSubmit={(e) => { e.preventDefault(); preview ? run(true) : run(false); }} className="space-y-4">
            <FieldErrors errors={errors} />
            <div className="space-y-1.5"><Label htmlFor="ipd-network">{t("Network")} *</Label><Input id="ipd-network" className="font-mono" value={network} onChange={(e) => { setNetwork(e.target.value); setPreview(null); }} required autoFocus /></div>
            {preview && (
              <div className="max-h-60 overflow-auto rounded-md border">
                <Table><TableBody>{preview.ips.map((ip) => <TableRow key={ip.id}><TableCell className="font-mono text-xs">{ip.address}</TableCell></TableRow>)}{(preview.ips ?? []).length === 0 && <TableRow><TableCell className="text-muted-foreground">{t("No free addresses in this network.")}</TableCell></TableRow>}</TableBody></Table>
              </div>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button>
              {!preview ? <Button type="submit" size="sm" variant="outline" disabled={busy}><NetworkIcon />{t("Preview")}</Button>
                : <Button type="submit" size="sm" variant="destructive" disabled={busy || (preview.ips ?? []).length === 0}><Trash2 />{t("Delete {n} addresses", { n: (preview.ips ?? []).length })}</Button>}
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

// ---------------------------------------------------------------------------
// Configured MAC addresses (Layer2AddressController) and learned MACs
// ---------------------------------------------------------------------------

interface L2Row { id: number; mac: string; firstseen: string | null; lastseen: string | null; created_at: string | null; vliid: number; viid: number; vlan: string; vlanid: number; customer: string; customerid: number; switchname: string | null; switchport: string | null; ip4: string | null; ip6: string | null; organisation: string }
interface L2List { l2addresses: L2Row[]; vli: number; limits: { min_addresses: number; max_addresses: number; customer_can_edit: boolean } }

function macVariants(mac: string) {
  const m = (mac ?? "").toLowerCase().replace(/[^a-f0-9]/g, "");
  if (m.length !== 12) return { colon: mac, comma: mac, dot: mac, dash: mac };
  const p = m.match(/.{2}/g)!;
  return { colon: p.join(":"), comma: p.join(","), dot: p.join("."), dash: p.join("-") };
}

export function Layer2AddressesPage() {
  const [q, setQ] = useState("");
  const { data } = useQuery<L2List>({ queryKey: ["layer2-addresses"], queryFn: () => get<L2List>("/api/v4/ui/layer2-addresses") });
  const rows = useMemo(() => (data?.l2addresses ?? []).filter((l) => !q || [l.mac, l.customer, l.switchport ?? "", l.ip4 ?? "", l.ip6 ?? "", l.organisation].some((x) => x.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const columns: ColumnDef<L2Row, unknown>[] = [
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }) => <Link className="hover:underline" to={`/admin/customers/${row.original.customerid}`}>{row.original.customer}</Link> },
    { accessorKey: "switchport", header: t("Interface(s)"), cell: ({ row }) => <span>{row.original.switchport ?? "—"}{row.original.switchname ? <span className="text-xs text-muted-foreground"> on {row.original.switchname}</span> : null}</span> },
    { accessorKey: "vlan", header: t("VLAN") },
    { accessorKey: "ip4", header: t("IPv4"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "ip6", header: t("IPv6"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "mac", header: t("MAC Address"), cell: ({ row }) => <Link className="font-mono text-xs hover:underline" to={`/admin/layer2-addresses/vli/${row.original.vliid}`}>{formatMac(row.original.mac)}</Link> },
    { accessorKey: "organisation", header: t("Manufacturer") },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions editLabel={t("Manage MAC addresses")} onEdit={() => window.location.href = `/admin/layer2-addresses/vli/${row.original.vliid}`} /> },
  ];
  return (
    <>
      <PageHeader title={t("Configured MAC addresses")} description={t("MAC addresses configured on VLAN interfaces (used by switch configuration and MAC filtering).")} />
      <DataTable columns={columns} data={rows} empty={<EmptyState title={t("No configured MAC addresses")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by customer, interface, IP or MAC…")} />} />
    </>
  );
}

export function Layer2AddressVliPage({ admin }: { admin?: boolean }) {
  const { vli } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { user } = useSession();
  const { data } = useQuery<L2List>({ queryKey: ["layer2-addresses", "vli", vli], queryFn: () => get<L2List>("/api/v4/ui/layer2-addresses", { vli }), enabled: !!vli });
  const [macs, setMacs] = useState("");
  const [busy, setBusy] = useState(false);
  const [modal, setModal] = useState<string | null>(null);
  const rows = data?.l2addresses ?? [];
  const first = rows[0];
  const refresh = () => qc.invalidateQueries({ queryKey: ["layer2-addresses"] });
  const add = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const list = macs.split(/[\s,;]+/).map((m) => m.trim()).filter(Boolean);
      let ok = 0;
      for (const m of list) {
        const r = await post<{ success?: boolean; message?: string }>("/api/v4/ixps/store/msg", { vlan_interface_id: Number(vli), mac: m });
        if (!r.success) { toast.error(r.message ?? "Failed"); } else { ok++; }
      }
      if (ok) toast.success(t("{n} MAC address(es) added.", { n: ok }));
      setMacs("");
      refresh();
    } catch (err) { toast.error((err as Error).message); } finally { setBusy(false); }
  };
  const del = async (id: number) => {
    if (!confirm(t("Delete this {what}?", { what: t("MAC address") }))) return;
    try { await api(`/api/v4/ixps/${id}`, { method: "DELETE" }); toast.success(t("MAC address deleted.")); refresh(); } catch (err) { toast.error((err as Error).message); }
  };
  const copy = (text: string) => { navigator.clipboard?.writeText(text); toast.success(t("Copied to clipboard")); };
  const canEdit = !!user && (user.is_superuser || data?.limits.customer_can_edit);
  const v = macVariants(modal ?? "");
  return (
    <>
      <PageHeader title={t("Configured MAC Address Management")} description={first ? `${first.customer} · ${first.vlan} · ${[first.ip4, first.ip6].filter(Boolean).join(" / ")}` : undefined}
        breadcrumbs={[{ label: t("Configured MAC addresses"), href: admin ? "/admin/layer2-addresses" : undefined }, { label: `VLI #${vli}` }]}
        actions={<Button variant="outline" size="sm" onClick={() => navigate(-1)}>{t("Back")}</Button>} />
      <CardSection title={t("Configured MAC Address Management")} actions={canEdit && (
        <form onSubmit={add} className="flex items-end gap-2">
          <div className="space-y-1"><Label htmlFor="l2a-macs">{t("Add MAC address(es)")}</Label><Input id="l2a-macs" className="w-72 font-mono" placeholder="aa:bb:cc:dd:ee:ff, aa:bb:cc:dd:ee:00" value={macs} onChange={(e) => setMacs(e.target.value)} disabled={busy} /></div>
          <Button type="submit" size="sm" disabled={busy || !macs.trim()}><Plus />{t("Add")}</Button>
        </form>
      )}>
        {rows.length === 0 ? <EmptyState title={t("No configured MAC addresses")} description={data ? t("Limits: min {min}, max {max} per VLAN interface.", { min: data.limits.min_addresses, max: data.limits.max_addresses }) : undefined} /> : (
          <Table>
            <TableHeader><TableRow><TableHead>{t("MAC Address")}</TableHead><TableHead>{t("Created")}</TableHead><TableHead>{t("Updated")}</TableHead><TableHead className="w-24">{t("Action")}</TableHead></TableRow></TableHeader>
            <TableBody>
              {rows.map((l) => (
                <TableRow key={l.id}>
                  <TableCell><button type="button" className="font-mono text-xs hover:underline" onClick={() => setModal(l.mac)}>{formatMac(l.mac)}</button><span className="ml-2 text-xs text-muted-foreground">{l.organisation}</span></TableCell>
                  <TableCell className="text-muted-foreground">{formatDate(l.created_at, true)}</TableCell>
                  <TableCell className="text-muted-foreground">{l.lastseen ? formatDate(l.lastseen, true) : "—"}</TableCell>
                  <TableCell>{canEdit && <Button variant="ghost" size="icon-sm" className="text-destructive" title={t("Delete")} onClick={() => del(l.id)}><Trash2 /></Button>}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardSection>
      <Dialog open={!!modal} onOpenChange={(o) => !o && setModal(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader><DialogTitle>{t("MAC address formats")}</DialogTitle></DialogHeader>
          {(["colon", "comma", "dot", "dash"] as const).map((k) => (
            <div key={k} className="flex items-center gap-2">
              <Input readOnly className="font-mono text-xs" value={v[k]} aria-label={k} />
              <Button variant="outline" size="icon-sm" title={t("Copy")} onClick={() => copy(v[k])}><Copy /></Button>
            </div>
          ))}
        </DialogContent>
      </Dialog>
    </>
  );
}

export function MacAddressesPage() {
  const [q, setQ] = useState("");
  const { data } = useQuery<L2Row[]>({ queryKey: ["mac-addresses"], queryFn: () => get<L2Row[]>("/api/v4/ui/mac-addresses") });
  const rows = useMemo(() => (data ?? []).filter((l) => !q || [l.mac, l.customer, l.switchport ?? "", l.ip4 ?? "", l.ip6 ?? "", l.organisation].some((x) => x.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const columns: ColumnDef<L2Row, unknown>[] = [
    { accessorKey: "customer", header: t("Customer"), cell: ({ row }) => <Link className="hover:underline" to={`/admin/customers/${row.original.customerid}`}>{row.original.customer}</Link> },
    { accessorKey: "switchport", header: t("Interface(s)"), cell: ({ row }) => <span>{row.original.switchport ?? "—"}{row.original.switchname ? <span className="text-xs text-muted-foreground"> on {row.original.switchname}</span> : null}</span> },
    { accessorKey: "ip4", header: t("IPv4"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "ip6", header: t("IPv6"), cell: ({ getValue }) => <span className="font-mono text-xs">{getValue() as string}</span> },
    { accessorKey: "mac", header: t("MAC Address"), cell: ({ row }) => <span className="font-mono text-xs">{formatMac(row.original.mac)}</span> },
    { accessorKey: "organisation", header: t("Manufacturer") },
  ];
  return (
    <>
      <PageHeader title={t("Learned MAC addresses")} description={t("MAC addresses learned on switch ports via SNMP (read-only).")} />
      <DataTable columns={columns} data={rows} empty={<EmptyState title={t("No learned MAC addresses")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by customer, interface, IP or MAC…")} />} />
    </>
  );
}
