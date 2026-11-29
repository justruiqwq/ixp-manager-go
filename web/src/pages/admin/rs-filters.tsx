import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Eye, Pencil, Plus, Power, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { PageHeader, CardSection, DataTable, EmptyState, StatusBadge, DetailList } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// Route server filters, UI edition (upstream rs-filter/*): staged rules are
// edited here and committed to the production table used by the route server
// configuration generator.

interface RSF { id: number; customer_id: number; peer_id: number | null; vlan_id: number | null; received_prefix: string | null; advertised_prefix: string | null; protocol: number | null; action_advertise: string | null; action_receive: string | null; enabled: boolean; order_by: number; peer_name: string; vlan_name: string }
interface ListData { customer: { id: number; name: string; formatted_name: string }; filters: RSF[]; filters_prod: RSF[]; in_sync: boolean; ttl: string; advertise_actions: Record<string, string>; receive_actions: Record<string, string> }
interface FormData { rsf: RSF | null; vlans: { id: number; name: string }[]; protocols: Record<string, string>; peers: { id: number; name: string }[]; advertised_prefixes: string[]; advertise_actions: Record<string, string>; receive_actions: Record<string, string> }

export function RsFilterCustomersPage() {
  const { data, isLoading } = useQuery<{ id: number; name: string; prod_rules: number }[]>({ queryKey: ["rs-filter-customers"], queryFn: () => get("/api/v4/ui/rs-filters/customers") });
  const cols = [
    { accessorKey: "name", header: t("Customer"), cell: ({ row }: any) => <Link className="font-medium hover:underline" to={`/admin/rs-filters/${row.original.id}`}>{row.original.name}</Link> },
    { accessorKey: "prod_rules", header: t("Production rules") },
  ];
  return (
    <>
      <PageHeader title={t("Route Server Filters")} description={t("Customers with route server filters in production.")} />
      <DataTable columns={cols as any} data={data ?? []} empty={<EmptyState title={isLoading ? t("Loading…") : t("No customers with route server filters")} />} />
    </>
  );
}

export function RsFilterListPage({ member }: { member?: boolean }) {
  const { cust } = useParams();
  const { user } = useSession();
  const qc = useQueryClient();
  const custId = member ? String(user?.customer_id) : cust;
  const base = `/api/v4/ui/rs-filters/${custId}`;
  const { data, isLoading } = useQuery<ListData>({ queryKey: ["rs-filters", custId], queryFn: () => get<ListData>(base), enabled: !!custId });
  const [form, setForm] = useState<RSF | "new" | null>(null);
  const [view, setView] = useState<RSF | null>(null);
  const [busy, setBusy] = useState(false);
  const refresh = () => qc.invalidateQueries({ queryKey: ["rs-filters"] });
  const act = async (path: string, what?: string) => {
    try { const r = await post<{ success?: boolean; message: string }>(`${base}${path}`); if (r.success === false) toast.error(t(r.message)); else toast.success(t(r.message)); refresh(); } catch (e) { toast.error((e as Error).message); }
  };
  if (!data) return <PageHeader title={t("Route Server Filters")} description={isLoading ? t("Loading…") : t("Not found")} />;
  // As upstream: the staged table always carries the actions; the production
  // table is shown read-only below when it differs from the staged one.
  const rows = data.filters;
  const cols = [
    { accessorKey: "enabled", header: t("Enabled"), cell: ({ row }: any) => <StatusBadge tone={row.original.enabled ? "success" : "secondary"}>{row.original.enabled ? t("Yes") : t("No")}</StatusBadge> },
    { accessorKey: "peer_name", header: t("Peer"), cell: ({ row }: any) => row.original.peer_name || t("All Peers") },
    { accessorKey: "vlan_name", header: t("VLAN"), cell: ({ row }: any) => row.original.vlan_name || t("All LANs") },
    { accessorKey: "protocol", header: t("Protocol"), cell: ({ row }: any) => row.original.protocol ? `IPv${row.original.protocol}` : "—" },
    { accessorKey: "received_prefix", header: t("Received prefix"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.received_prefix ?? "*"}</span> },
    { accessorKey: "advertised_prefix", header: t("Advertised prefix"), cell: ({ row }: any) => <span className="font-mono text-xs">{row.original.advertised_prefix ?? "*"}</span> },
    { accessorKey: "action_advertise", header: t("Advertise action"), cell: ({ row }: any) => data.advertise_actions[row.original.action_advertise ?? ""] ?? "—" },
    { accessorKey: "action_receive", header: t("Receive action"), cell: ({ row }: any) => data.receive_actions[row.original.action_receive ?? ""] ?? "—" },
    { id: "actions", header: "", enableSorting: false, cell: ({ row, index }: any) => (
      <div className="flex justify-end gap-1">
        <Button variant="ghost" size="icon-sm" title={t("View")} onClick={() => setView(row.original)}><Eye /></Button>
        <Button variant="ghost" size="icon-sm" title={t("Edit")} onClick={() => setForm(row.original)}><Pencil /></Button>
        <Button variant="ghost" size="icon-sm" title={row.original.enabled ? t("Disable") : t("Enable")} onClick={() => act(`/${row.original.id}/toggle/${row.original.enabled ? 0 : 1}`)}><Power /></Button>
        <Button variant="ghost" size="icon-sm" title={t("Delete")} className="text-destructive" onClick={() => { if (confirm(t("Delete this {what}?", { what: t("route server filter") }))) act(`/${row.original.id}/delete`); }}><Trash2 /></Button>
        {!data.in_sync && <><Button variant="ghost" size="icon-sm" title={t("Move up")} disabled={index === 0} onClick={() => act(`/${row.original.id}/order/up`)}><ArrowUp /></Button><Button variant="ghost" size="icon-sm" title={t("Move down")} disabled={index === rows.length - 1} onClick={() => act(`/${row.original.id}/order/down`)}><ArrowDown /></Button></>}
      </div>
    ) },
  ];
  return (
    <>
      <PageHeader
        title={t("Route Server Filters")}{...(member ? {} : { description: data.customer.formatted_name })}
        actions={<>
          {!member && <Button variant="outline" size="sm" asChild><Link to="/admin/rs-filters">{t("Back")}</Link></Button>}
          <Button size="sm" onClick={() => setForm("new")}><Plus />{t("Add a new filter")}</Button>
          {!data.in_sync && <Button variant="outline" size="sm" disabled={busy} onClick={async () => { setBusy(true); await act("/revert"); setBusy(false); }}>{t("Revert Changes")}</Button>}
          {!data.in_sync && <Button variant="outline" size="sm" disabled={busy} onClick={async () => { setBusy(true); await act("/commit"); setBusy(false); }}>{t("Commit Changes to Production")}</Button>}
        </>}
      />
      <div className="mb-4 rounded-md border bg-muted/40 p-3 text-sm">
        {data.in_sync ? <div>{t("Staged and production filters are in sync.")} <ul className="mt-1 list-disc pl-5 text-muted-foreground"><li>{t("The production table is what the route servers use.")}</li><li>{t("Making changes stages them; commit them to update the production table.")}</li></ul></div>
          : <div><b>{t("You have staged changes that have not been committed to production.")}</b><ul className="mt-1 list-disc pl-5 text-muted-foreground"><li>{t("Revert to discard the staged changes and restore the production filters.")}</li><li>{t("Commit to copy the staged filters to production.")} {data.ttl && t("Changes take effect within {ttl}.", { ttl: data.ttl })}</li></ul></div>}
      </div>
      <DataTable columns={cols as any} data={rows} empty={<EmptyState title={t("No route server filters configured")} />} />
      {!data.in_sync && data.filters_prod.length > 0 && (
        <CardSection title={t("Production filters")} description={t("The production table is what the route servers use.")} className="mt-4">
          <DataTable columns={cols.filter((c: any) => c.id !== "actions").map((c: any) => ({ ...c, enableSorting: false })) as any} data={data.filters_prod} />
        </CardSection>
      )}
      {form !== null && <RsFilterFormDialog base={base} rsf={form === "new" ? null : form} open onClose={() => { setForm(null); refresh(); }} />}
      <RsFilterViewDialog rsf={view} actions={{ adv: data.advertise_actions, rec: data.receive_actions }} onClose={() => setView(null)} />
    </>
  );
}

function RsFilterFormDialog({ base, rsf, open, onClose }: { base: string; rsf: RSF | null; open: boolean; onClose: () => void }) {
  const { data } = useQuery<FormData>({ queryKey: ["rs-filter-form", base, rsf?.id], queryFn: () => get<FormData>(`${base}/form${rsf ? `?id=${rsf.id}` : ""}`), enabled: open });
  // The form (and its selects) only renders once the form data is loaded, so the
  // initial values can be derived synchronously from that first payload; later
  // background refetches (react-query returns a new object) never reset them.
  const [v, setV] = useState<Record<string, string> | null>(null);
  const [errors, setErrors] = useState<Record<string, string[]>>({});
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!data || v) return;
    const r = data.rsf;
    setV({ peer_id: r?.peer_id ? String(r.peer_id) : "0", vlan_id: r?.vlan_id ? String(r.vlan_id) : "0", protocol: r?.protocol ? String(r.protocol) : "", advertised_prefix: r?.advertised_prefix ?? "*", received_prefix: r?.received_prefix ?? "*", action_advertise: r?.action_advertise ?? "", action_receive: r?.action_receive ?? "" });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data]);
  const set = (k: string, val: string) => setV((p) => ({ ...(p ?? {}), [k]: val }));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!v) return;
    setBusy(true); setErrors({});
    try {
      const body = { ...v, peer_id: v.peer_id === "0" ? "" : v.peer_id, vlan_id: v.vlan_id === "0" ? "" : v.vlan_id, protocol: v.protocol || "" };
      const r = await post<{ message: string }>(`${base}${rsf ? `/${rsf.id}` : ""}`, body);
      toast.success(t(r.message));
      onClose();
    } catch (err) { setErrors(errorBody(err) ?? {}); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  if (!open) return null;
  const NONE = "__none__";
  const Sel = ({ label, k, options, noneLabel }: { label: string; k: string; options: [string, string][]; noneLabel?: string }) => (
    <div className="space-y-1.5"><Label htmlFor={`rsf-${k}`}>{label}</Label>
      <Select value={v?.[k] === "" ? NONE : (v?.[k] ?? NONE)} onValueChange={(x) => set(k, x === NONE ? "" : x)}><SelectTrigger id={`rsf-${k}`} aria-label={label} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>{noneLabel && <SelectItem value={NONE}>{noneLabel}</SelectItem>}{options.map(([val, l]) => <SelectItem key={val} value={val}>{l}</SelectItem>)}</SelectContent></Select>
      {errors[k] && <p className="text-xs text-destructive">{errors[k].join(" ")}</p>}
    </div>
  );
  const advOpts: [string, string][] = Object.entries(data?.advertise_actions ?? {}).map(([k, l]) => [k, l]);
  const recOpts: [string, string][] = Object.entries(data?.receive_actions ?? []).map(([k, l]) => [k, l]);
  const prefixList = (data?.advertised_prefixes ?? []);
  const prefixId = "rsf-adv-list";
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-2xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{rsf ? t("Edit route server filter") : t("Add a new filter")}</DialogTitle><DialogDescription>{t("Filters are staged until committed to production.")}</DialogDescription></DialogHeader>
        {data && v && (
          <form onSubmit={submit} className="space-y-4">
            <FieldErrors errors={errors} />
            <div className="grid gap-4 sm:grid-cols-2">
              <Sel label={t("Peer")} k="peer_id" options={data.peers.map((p) => [String(p.id), p.id === 0 ? t("All Peers") : p.name])} />
              <Sel label={t("VLAN")} k="vlan_id" options={data.vlans.map((x) => [String(x.id), x.id === 0 ? t("All LANs") : x.name])} />
              <Sel label={t("Protocol")} k="protocol" options={Object.entries(data.protocols).map(([k, l]) => [k, l])} noneLabel={t("— none —")} />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5"><Label htmlFor="rsf-adv">{t("Advertised prefix")}</Label><Input id="rsf-adv" list={prefixId} className="font-mono bg-background" value={v.advertised_prefix ?? ""} onChange={(e) => set("advertised_prefix", e.target.value)} placeholder="*" />{prefixList.length > 0 && <datalist id={prefixId}>{prefixList.map((p) => <option key={p} value={p} />)}</datalist>}<p className="text-xs text-muted-foreground">{prefixList.length > 0 ? t("Your IRRDB prefixes are offered; * matches any prefix.") : t("* matches any prefix.")}</p>{errors.advertised_prefix && <p className="text-xs text-destructive">{errors.advertised_prefix.join(" ")}</p>}</div>
              <div className="space-y-1.5"><Label htmlFor="rsf-rec">{t("Received prefix")}</Label><Input id="rsf-rec" className="font-mono bg-background" value={v.received_prefix ?? ""} onChange={(e) => set("received_prefix", e.target.value)} placeholder="*" /><p className="text-xs text-muted-foreground">{t("* matches any prefix.")}</p>{errors.received_prefix && <p className="text-xs text-destructive">{errors.received_prefix.join(" ")}</p>}</div>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <Sel label={t("Advertise action")} k="action_advertise" options={advOpts} noneLabel={t("— none —")} />
              <Sel label={t("Receive action")} k="action_receive" options={recOpts} noneLabel={t("— none —")} />
            </div>
            <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{rsf ? t("Save Changes") : t("Create")}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

function RsFilterViewDialog({ rsf, actions, onClose }: { rsf: RSF | null; actions: { adv: Record<string, string>; rec: Record<string, string> }; onClose: () => void }) {
  return (
    <Dialog open={!!rsf} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Route server filter")}</DialogTitle><DialogDescription>{rsf ? `#${rsf.id}` : ""}</DialogDescription></DialogHeader>
        {rsf && <DetailList items={[
          { label: t("Enabled"), value: rsf.enabled ? t("Yes") : t("No") },
          { label: t("Peer"), value: rsf.peer_name || t("All Peers") },
          { label: t("VLAN"), value: rsf.vlan_name || t("All LANs") },
          { label: t("Protocol"), value: rsf.protocol ? `IPv${rsf.protocol}` : "—" },
          { label: t("Received prefix"), value: <span className="font-mono text-xs">{rsf.received_prefix ?? "*"}</span> },
          { label: t("Advertised prefix"), value: <span className="font-mono text-xs">{rsf.advertised_prefix ?? "*"}</span> },
          { label: t("Advertise action"), value: actions.adv[rsf.action_advertise ?? ""] ?? "—" },
          { label: t("Receive action"), value: actions.rec[rsf.action_receive ?? ""] ?? "—" },
          { label: t("Order"), value: rsf.order_by },
        ]} />}
      </DialogContent>
    </Dialog>
  );
}
