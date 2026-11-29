import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ExternalLink, Mail, MapPin, Receipt, Building2, Pencil, Trash2 } from "lucide-react";
import { get, post } from "@/lib/api";
import type { CustomerDetail, CustomerNote } from "@/lib/types";
import { PageHeader, StatusBadge, DetailList, CardSection, EmptyState } from "@/components/app/page";
import { InterfaceCard } from "@/pages/dashboard";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Card, CardContent } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { toast } from "sonner";
import { CUST_STATUS, PRIVS_SHORT, formatDate } from "@/lib/format";
import { useSession } from "@/context/session";
import { UserAddToCustomerDialog, UserCreateDialog } from "@/pages/admin/users";
import { deleteEntity } from "@/components/app/entity-dialog";
import { CustomerActions, CustomerLogoBadge } from "@/pages/admin/customer-actions";
import { t } from "@/i18n";

export function CustomerDetailPage() {
  const { id } = useParams();
  const [search] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const tabParam = search.get("tab");
  const { data: c, isLoading, refetch } = useQuery<CustomerDetail>({ queryKey: ["customer", id], queryFn: () => get<CustomerDetail>(`/api/v4/ui/customers/${id}`), enabled: !!id });
  // Mark this customer's notes as read (upstream overview JS pings customer-note/ping).
  useEffect(() => { if (id) get(`/admin/api/v4/customer-note/ping/${id}`).catch(() => {}); }, [id]);
  if (isLoading || !c) return <div className="space-y-3"><Skeleton className="h-8 w-80" /><Skeleton className="h-64" /></div>;

  const breadcrumbs = [{ label: t("Customers"), href: "/admin/customers" }, { label: c.shortname }];

  return (
    <>
      <PageHeader
        title={<span className="flex flex-wrap items-center gap-3">{c.formatted_name}<StatusBadge tone={CUST_STATUS[c.status ?? 1]?.tone}>{t(c.status_text)}</StatusBadge><StatusBadge tone={c.type === 3 ? "secondary" : c.type === 2 ? "outline" : "default"}>{t(c.type_text)}</StatusBadge></span>}
        description={<>{t("AS{n}", { n: c.autsys ?? 0 })} · {c.shortname}{c.reseller_customer && <> {t("· resold via {name}", { name: c.reseller_customer.name })}</>}</>}
        breadcrumbs={breadcrumbs}
        actions={
          <>
            <Button variant="outline" size="sm" asChild><Link to="/admin/customers"><ArrowLeft />{t("Back")}</Link></Button>
            <Button variant="outline" size="sm" asChild><Link to={`/admin/customers/${id}/billing`}><Receipt />{t("Billing & registration")}</Link></Button>
            <Button variant="outline" size="sm" asChild><Link to={`/admin/customers/${id}/edit`}><Pencil />{t("Edit")}</Link></Button>
            {c.corpwww && <Button variant="outline" size="sm" asChild><a href={c.corpwww} target="_blank" rel="noreferrer"><ExternalLink />{t("Website")}</a></Button>}
            <CustomerActions custId={id} shortname={c.shortname} />
          </>
        }
      />
      <Tabs value={tabParam || "overview"} onValueChange={(v) => { const u = new URLSearchParams(location.search); u.set("tab", v); navigate({ pathname: location.pathname, search: u.toString() }, { replace: true }); }}>
        <TabsList>
          <TabsTrigger value="overview">{t("Overview")}</TabsTrigger>
          <TabsTrigger value="interfaces">{t("Interfaces")} <Badge variant="secondary" className="ml-1">{(c.interfaces ?? []).reduce((n, vi) => n + (vi.PhysicalInterfaces ?? []).length, 0)}</Badge></TabsTrigger>
          <TabsTrigger value="users">{t("Users")} <Badge variant="secondary" className="ml-1">{c.users.length}</Badge></TabsTrigger>
          <TabsTrigger value="contacts">{t("Contacts")} <Badge variant="secondary" className="ml-1">{c.contacts.length}</Badge></TabsTrigger>
          <TabsTrigger value="notes">{t("Notes")} <Badge variant="secondary" className="ml-1">{c.notes.length}</Badge></TabsTrigger>
          <TabsTrigger value="billing">{t("Billing")}</TabsTrigger>
          <TabsTrigger value="tags">{t("Tags")}</TabsTrigger>
          <TabsTrigger value="peering">{t("Peering")}</TabsTrigger>
        </TabsList>
        <TabsContent value="overview" className="mt-4 space-y-4">
          <div className="grid gap-4 lg:grid-cols-2">
            <CardSection title={t("Organisation")} icon={<Building2 className="size-4" />}>
              <div className="mb-3"><CustomerLogoBadge custId={id} name={c.shortname} /></div>
              <DetailList items={[
                { label: t("Legal name"), value: str(c.registered, "registeredName") },
                { label: t("Registered number"), value: str(c.registered, "companyNumber") },
                { label: t("Jurisdiction"), value: str(c.registered, "jurisdiction") },
                { label: t("Country"), value: str(c.registered, "country") },
                { label: t("Member since"), value: formatDate(c.datejoin) },
                { label: t("Left"), value: c.dateleave ? formatDate(c.dateleave) : "—" },
                { label: t("Website"), value: c.corpwww },
                { label: t("Peering policy"), value: c.peeringpolicy ? <span>{t(c.peeringpolicy)}</span> : "—" },
                { label: t("Peering email"), value: c.peeringemail },
                { label: t("Max prefixes"), value: c.maxprefixes ? `${c.maxprefixes} v4 / ${c.maxprefixesv6 ?? "—"} v6` : "—" },
                { label: t("MD5 support"), value: c.MD5Support ? t(c.MD5Support) : "—" },
              ]} />
            </CardSection>
            <CardSection title={t("NOC")} icon={<MapPin className="size-4" />}>
              <DetailList items={[
                { label: t("NOC email"), value: c.nocemail },
                { label: t("NOC phone"), value: c.nocphone },
                { label: t("24h phone"), value: c.noc24hphone },
                { label: t("Hours"), value: c.nochours },
                { label: t("NOC website"), value: c.nocwww },
                { label: t("IRRDB config"), value: c.irrdb_config ? `${c.irrdb_config.host} / ${c.irrdb_config.source}` : "—" },
                { label: t("AS-SET (v4)"), value: c.peeringmacro },
                { label: t("AS-SET (v6)"), value: c.peeringmacrov6 },
                { label: t("Route server client"), value: c.rs_client ? t("Yes") : t("No") },
                { label: t("IRRDB filtered"), value: c.irrdb_filtered ? (c.fully_irrdb_filtered ? t("Yes (all VLIs)") : t("Partially")) : t("No") },
                { label: t("AS112 client"), value: c.as112_client ? t("Yes") : t("No") },
                { label: t("MANRS"), value: c.in_manrs ? t("Yes") : t("No") },
                { label: t("PeeringDB"), value: c.in_peeringdb ? t("Yes") : t("No") },
              ]} />
            </CardSection>
          </div>
          <CardSection title={t("Route server filtering (UI based)")} description={t("Community based filters applied on the route servers.")}>
            {c.route_server_filters.length === 0 ? <EmptyState title={t("No route server filters configured")} /> : <FiltersTable filters={c.route_server_filters} />}
          </CardSection>
        </TabsContent>
        <TabsContent value="interfaces" className="mt-4 space-y-4">
          {(c.interfaces ?? []).length === 0 ? <EmptyState title={t("No virtual interfaces")} description={t("Provisioning of interfaces is available via the API v4 and the provisioning UI.")} /> : (c.interfaces ?? []).map((vi) => <InterfaceCard key={vi.id} vi={vi} />)}
        </TabsContent>
        <TabsContent value="users" className="mt-4">
          <UsersTable c={c} onChanged={() => refetch()} />
        </TabsContent>
        <TabsContent value="contacts" className="mt-4">
          <Table>
            <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Email")}</TableHead><TableHead>{t("Phone")}</TableHead><TableHead>{t("Mobile")}</TableHead><TableHead>{t("Position")}</TableHead><TableHead>{t("Notes")}</TableHead></TableRow></TableHeader>
            <TableBody>
              {c.contacts.map((ct) => (
                <TableRow key={ct.id}>
                  <TableCell className="font-medium">{ct.name}</TableCell>
                  <TableCell>{ct.email && <a className="hover:underline" href={`mailto:${ct.email}`}><Mail className="mr-1 inline size-3" />{ct.email}</a>}</TableCell>
                  <TableCell>{ct.phone}</TableCell>
                  <TableCell>{ct.mobile}</TableCell>
                  <TableCell>{ct.position}</TableCell>
                  <TableCell className="max-w-xs truncate text-muted-foreground">{ct.notes}</TableCell>
                </TableRow>
              ))}
              {c.contacts.length === 0 && <TableRow><TableCell colSpan={6} className="text-muted-foreground">{t("No contacts.")}</TableCell></TableRow>}
            </TableBody>
          </Table>
        </TabsContent>
        <TabsContent value="notes" className="mt-4 space-y-4">
          <NotesTab custId={c.id} notes={c.notes} onChanged={() => refetch()} />
        </TabsContent>
        <TabsContent value="billing" className="mt-4">
          <CardSection title={t("Billing details")} icon={<Receipt className="size-4" />} actions={<Button variant="outline" size="sm" asChild><Link to={`/admin/customers/${id}/billing`}><Pencil />{t("Edit")}</Link></Button>}>
            <DetailList items={[
              { label: t("Contact"), value: str(c.billing, "billingContactName") },
              { label: t("Email"), value: str(c.billing, "billingEmail") },
              { label: t("Phone"), value: str(c.billing, "billingTelephone") },
              { label: t("Address"), value: [str(c.billing, "billingAddress1"), str(c.billing, "billingAddress2"), str(c.billing, "billingTownCity"), str(c.billing, "billingPostcode"), str(c.billing, "billingCountry")].filter(Boolean).join(", ") },
              { label: t("VAT number"), value: str(c.billing, "vatNumber") },
              { label: t("Invoice method"), value: str(c.billing, "invoiceMethod") },
              { label: t("Billing frequency"), value: str(c.billing, "billingFrequency") },
              { label: t("Purchase order required"), value: (c.billing?.purchaseOrderRequired as boolean) ? t("Yes") : t("No") },
              { label: t("PO number"), value: str(c.billing, "purchaseOrderNumber") },
            ]} />
          </CardSection>
        </TabsContent>
        <TabsContent value="tags" className="mt-4">
          <div className="flex flex-wrap gap-2">
            {c.tags.map((tag) => <Badge key={tag.id} variant={tag.internal_only ? "outline" : "default"}>{tag.display_as}{tag.internal_only && <span className="ml-1 text-xs opacity-70">{t("internal")}</span>}</Badge>)}
            {c.tags.length === 0 && <p className="text-sm text-muted-foreground">{t("No tags.")}</p>}
          </div>
        </TabsContent>
        <TabsContent value="peering" className="mt-4">
          <PeeringTab c={c} />
        </TabsContent>
      </Tabs>
    </>
  );
}

function str(o: Record<string, unknown> | null | undefined, k: string): string | null {
  const v = o?.[k];
  return v === null || v === undefined || v === "" ? null : String(v);
}

function FiltersTable({ filters }: { filters: CustomerDetail["route_server_filters"] }) {
  type F = { id: number; peer_id: number | null; vlan_id: number | null; received_prefix: string | null; advertised_prefix: string | null; protocol: number | null; action_advertise: string | null; action_receive: string | null; enabled: boolean; order_by: number; Peer?: { abbreviatedName: string; autsys: number }; Vlan?: { name: string } };
  return (
    <Table>
      <TableHeader><TableRow><TableHead>#</TableHead><TableHead>{t("Peer")}</TableHead><TableHead>{t("VLAN")}</TableHead><TableHead>{t("Prefix (received)")}</TableHead><TableHead>{t("Prefix (advertised)")}</TableHead><TableHead>{t("Advertise action")}</TableHead><TableHead>{t("Receive action")}</TableHead><TableHead>{t("Enabled")}</TableHead></TableRow></TableHeader>
      <TableBody>
        {(filters as unknown as F[]).map((f) => (
          <TableRow key={f.id}>
            <TableCell className="text-muted-foreground">{f.order_by}</TableCell>
            <TableCell>{f.Peer ? `${f.Peer.abbreviatedName} (AS${f.Peer.autsys})` : f.peer_id ? `#${f.peer_id}` : <span className="text-muted-foreground">{t("Any")}</span>}</TableCell>
            <TableCell>{f.Vlan?.name ?? (f.vlan_id ? `#${f.vlan_id}` : t("Any"))}{f.protocol ? ` / ${f.protocol === 4 ? t("IPv4") : t("IPv6")}` : ""}</TableCell>
            <TableCell className="font-mono text-xs">{f.received_prefix ?? "—"}</TableCell>
            <TableCell className="font-mono text-xs">{f.advertised_prefix ?? "—"}</TableCell>
            <TableCell><span>{t(f.action_advertise?.replaceAll("_", " ").toLowerCase() ?? "—")}</span></TableCell>
            <TableCell><span>{t(f.action_receive?.replaceAll("_", " ").toLowerCase() ?? "—")}</span></TableCell>
            <TableCell><StatusBadge tone={f.enabled ? "success" : "secondary"}>{f.enabled ? t("Yes") : t("No")}</StatusBadge></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function UsersTable({ c, onChanged }: { c: CustomerDetail; onChanged?: () => void }) {
  const { user: me } = useSession();
  const [create, setCreate] = useState(false);
  const [add, setAdd] = useState(false);
  const setPrivs = async (c2uId: number, privs: string) => {
    try {
      await post(`/api/v4/ui/customer-to-users/${c2uId}/privs`, { privs: Number(privs) });
      toast.success(t("Privileges updated"));
      onChanged?.();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const remove = async (c2uId: number) => {
    if (await deleteEntity(`/api/v4/ui/customer-to-users/${c2uId}/delete`, t("user membership"))) onChanged?.();
  };
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap justify-end gap-2">
        {me?.is_superuser && <Button variant="outline" size="sm" onClick={() => setAdd(true)}>{t("Add existing user")}</Button>}
        <Button size="sm" onClick={() => setCreate(true)}>{t("New user")}</Button>
      </div>
      <Table>
      <TableHeader><TableRow><TableHead>{t("User")}</TableHead><TableHead>{t("Username")}</TableHead><TableHead>{t("Email")}</TableHead><TableHead>{t("Privilege")}</TableHead><TableHead>{t("Last login")}</TableHead>{me?.is_superuser && <TableHead className="w-16" />}</TableRow></TableHeader>
      <TableBody>
        {c.users.map((u) => (
          <TableRow key={u.id}>
            <TableCell className="font-medium"><Link to={`/admin/users?customer=${c.id}`} className="hover:underline">{u.user.name}</Link>{u.user.disabled ? <Badge variant="destructive" className="ml-2">{t("disabled")}</Badge> : null}</TableCell>
            <TableCell>{u.user.username}</TableCell>
            <TableCell>{u.user.email}</TableCell>
            <TableCell>
              {me?.is_superuser ? (
                <select className="h-8 rounded-md border bg-transparent px-2 text-sm" value={String(u.privs)} onChange={(e) => setPrivs(u.id, e.target.value)}>
                  {[1, 2, 3].map((p) => <option key={p} value={p}>{PRIVS_SHORT[p]} — {t(u.privs_text && p === u.privs ? u.privs_text : ["", "Customer User", "Customer Administrator", "Superuser"][p] ?? "")}</option>)}
                </select>
              ) : <StatusBadge tone={u.privs === 3 ? "destructive" : u.privs === 2 ? "default" : "secondary"}>{t(u.privs_text ?? "")}</StatusBadge>}
            </TableCell>
            <TableCell className="text-muted-foreground">{u.last_login_date ? formatDate(u.last_login_date, true) : t("never")}{u.last_login_from ? ` · ${u.last_login_from}` : ""}</TableCell>
            {me?.is_superuser && <TableCell className="text-right"><Button variant="ghost" size="icon-sm" title={t("Remove from customer")} className="text-destructive" onClick={() => remove(u.id)}><Trash2 /></Button></TableCell>}
          </TableRow>
        ))}
        {c.users.length === 0 && <TableRow><TableCell colSpan={6} className="text-muted-foreground">{t("No users.")}</TableCell></TableRow>}
      </TableBody>
      </Table>
      <UserCreateDialog open={create} onClose={() => { setCreate(false); onChanged?.(); }} custId={c.id} />
      <UserAddToCustomerDialog open={add} onClose={() => { setAdd(false); onChanged?.(); }} custId={c.id} />
    </div>
  );
}

function NotesTab({ custId, notes, onChanged }: { custId: number; notes: CustomerNote[]; onChanged: () => void }) {
  const qc = useQueryClient();
  const { data: prefs } = useQuery<{ customer_watching: Record<string, string>; note_watching: Record<string, string> }>({ queryKey: ["profile-options"], queryFn: () => get("/api/v4/ui/profile/options") });
  const watchingAll = !!prefs?.customer_watching?.[String(custId)];
  const toggleWatch = async (path: string) => {
    try { const r = await get<string>(path); toast.success(t(r === "Unwatch" || r === "Unwatch All" ? "Watching for note changes" : "No longer watching for note changes")); qc.invalidateQueries({ queryKey: ["profile-options"] }); } catch (e) { toast.error((e as Error).message); }
  };
  const [title, setTitle] = useState("");
  const [note, setNote] = useState("");
  const [isPublic, setIsPublic] = useState(false);
  const [editing, setEditing] = useState<CustomerNote | null>(null);
  const [html, setHtml] = useState<Record<number, string>>({});

  const preview = async (n: CustomerNote) => {
    if (html[n.id]) return;
    try {
      const r = await post<{ html: string }>("/api/v4/utils/markdown", { text: n.note });
      setHtml((h) => ({ ...h, [n.id]: r.html }));
    } catch { /* ignore */ }
  };

  const save = async () => {
    try {
      if (editing) await post(`/api/v4/ui/customers/${custId}/notes/${editing.id}`, { title, note, public: isPublic });
      else await post(`/api/v4/ui/customers/${custId}/notes`, { title, note, public: isPublic });
      setTitle(""); setNote(""); setIsPublic(false); setEditing(null);
      toast.success(t("Note saved"));
      onChanged();
    } catch (e) { toast.error((e as Error).message); }
  };
  const remove = async (n: CustomerNote) => {
    if (!confirm(`Delete note "${n.title}"?`)) return;
    try {
      await post(`/api/v4/ui/customers/${custId}/notes/${n.id}/delete`, {});
      toast.success(t("Note deleted"));
      onChanged();
    } catch (e) { toast.error((e as Error).message); }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <CardContent className="space-y-3 pt-6">
          <p className="text-sm font-medium">{editing ? t("Edit note") : t("New note")}</p>
          <Input placeholder={t("Title")} value={title} onChange={(e) => setTitle(e.target.value)} />
          <Textarea placeholder={t("Note (Markdown supported)")} rows={5} value={note} onChange={(e) => setNote(e.target.value)} />
          <div className="flex items-center gap-2">
            <Checkbox id="public" checked={isPublic} onCheckedChange={(v) => setIsPublic(v === true)} />
            <Label htmlFor="public" className="text-sm font-normal">{t("Visible to the customer")}</Label>
          </div>
          <div className="flex gap-2">
            <Button size="sm" onClick={save} disabled={!title || !note}>{t("Save")}</Button>
            {editing && <Button size="sm" variant="outline" onClick={() => { setEditing(null); setTitle(""); setNote(""); }}>{t("Cancel")}</Button>}
          </div>
        </CardContent>
      </Card>
      <div className="space-y-3">
        <div className="flex justify-end">
          <Button size="sm" variant="outline" onClick={() => toggleWatch(`/admin/api/v4/customer-note/notify-toggle/customer/${custId}`)}>{watchingAll ? t("Unwatch All") : t("Watch All")}</Button>
        </div>
        {notes.map((n) => (
          <Card key={n.id}>
            <CardContent className="pt-5">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <p className="font-medium">{n.title}</p>
                  <p className="text-xs text-muted-foreground">{n.private ? t("Private") : t("Customer visible")} {t("· updated")}{formatDate(n.updated_at ?? n.created_at, true)}</p>
                </div>
                <div className="flex shrink-0 gap-1">
                  <Button size="sm" variant="ghost" onClick={() => preview(n)}>{t("Preview")}</Button>
                  <Button size="sm" variant="ghost" onClick={() => toggleWatch(`/admin/api/v4/customer-note/notify-toggle/note/${n.id}`)}>{prefs?.note_watching?.[String(n.id)] ? t("Unwatch") : t("Watch")}</Button>
                  <Button size="sm" variant="ghost" onClick={() => { setEditing(n); setTitle(n.title); setNote(n.note); setIsPublic(!n.private); }}>{t("Edit")}</Button>
                  <Button size="sm" variant="ghost" className="text-destructive" onClick={() => remove(n)}>{t("Delete")}</Button>
                </div>
              </div>
              {html[n.id]
                ? <div className="prose prose-sm mt-2 max-w-none text-sm [&_*]:!text-foreground" dangerouslySetInnerHTML={{ __html: html[n.id] }} />
                : <p className="mt-2 whitespace-pre-wrap text-sm text-muted-foreground">{n.note}</p>}
            </CardContent>
          </Card>
        ))}
        {notes.length === 0 && <EmptyState title={t("No notes")} />}
      </div>
    </div>
  );
}

function PeeringTab({ c }: { c: CustomerDetail }) {
  const peers = c.peers as unknown as { id: number; peerid: number; emails_sent: number; peered: boolean; rejected: boolean; notes: string | null; email_last_sent: string | null }[];
  return (
    <>
      <CardSection title={t("Peering manager")} description={t("Outbound peering requests tracked for this member.")}>
        <Table>
          <TableHeader><TableRow><TableHead>{t("Peer")}</TableHead><TableHead>{t("Emails sent")}</TableHead><TableHead>{t("Last email")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead>{t("Notes")}</TableHead></TableRow></TableHeader>
          <TableBody>
            {peers.map((p) => (
              <TableRow key={p.id}>
                <TableCell>{t("Peer #")}{p.peerid}</TableCell>
                <TableCell>{p.emails_sent}</TableCell>
                <TableCell className="text-muted-foreground">{p.email_last_sent ? formatDate(p.email_last_sent, true) : "—"}</TableCell>
                <TableCell>{p.peered ? <StatusBadge tone="success">{t("Peered")}</StatusBadge> : p.rejected ? <StatusBadge tone="destructive">{t("Rejected")}</StatusBadge> : <StatusBadge tone="outline">{t("Pending")}</StatusBadge>}</TableCell>
                <TableCell className="text-muted-foreground">{p.notes}</TableCell>
              </TableRow>
            ))}
            {peers.length === 0 && <TableRow><TableCell colSpan={5} className="text-muted-foreground">{t("No peering requests recorded.")}</TableCell></TableRow>}
          </TableBody>
        </Table>
      </CardSection>
      <CardSection title={t("Colocated equipment")} className="mt-4">
        <Table><TableBody>{c.equipment.map((e) => <TableRow key={e.id}><TableCell className="font-medium">{e.name}</TableCell><TableCell className="text-muted-foreground">{e.descr}</TableCell></TableRow>)}{c.equipment.length === 0 && <TableRow><TableCell className="text-muted-foreground">{t("None")}</TableCell></TableRow>}</TableBody></Table>
      </CardSection>
    </>
  );
}
