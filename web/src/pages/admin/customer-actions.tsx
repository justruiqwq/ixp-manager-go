import { useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ImagePlus, Mail, Trash2, Upload } from "lucide-react";
import { toast } from "sonner";
import { api, get } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { StatusBadge, DetailList } from "@/components/app/page";
import { t } from "@/i18n";
import { useSession } from "@/context/session";

// Customer actions from upstream's customer overview: logo upload / delete
// (LogoController), welcome email (CustomerController@welcomeEmail) and delete
// with a recap of what will be removed (CustomerController@deleteRecap).

interface Logo { id: number; original_name: string; stored_name: string; width: number; height: number; uploaded_by: string; url: string }

function useLogo(custId: string | undefined) {
  return useQuery<{ logo: Logo | null }>({ queryKey: ["customer-logo", custId], queryFn: () => get<{ logo: Logo | null }>(`/api/v4/ui/customers/${custId}/logo`), enabled: !!custId });
}

export function CustomerLogo({ custId, name }: { custId: string | undefined; name: string }) {
  const qc = useQueryClient();
  const { data } = useLogo(custId);
  const [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  const upload = async (f: File) => {
    const fd = new FormData();
    fd.append("logo", f);
    setBusy(true);
    try {
      const r = await api<{ message: string }>(`/api/v4/ui/customers/${custId}/logo`, { method: "POST", body: fd });
      toast.success(t(r.message ?? "Logo uploaded."));
      qc.invalidateQueries({ queryKey: ["customer-logo"] });
    } catch (e) { toast.error((e as Error).message || t("Logo upload failed")); } finally { setBusy(false); }
  };
  const del = async () => {
    if (!confirm(t("Delete this {what}?", { what: t("logo") }))) return;
    try {
      const r = await api<{ message: string }>(`/api/v4/ui/customers/${custId}/logo/delete`, { method: "POST", body: {} });
      toast.success(t(r.message ?? "Logo deleted."));
      qc.invalidateQueries({ queryKey: ["customer-logo"] });
    } catch (e) { toast.error((e as Error).message); }
  };
  const logo = data?.logo;
  return (
    <div className="flex flex-wrap items-center gap-3">
      {logo ? <img src={logo.url} alt={name} className="h-20 rounded border bg-white p-1" /> : <div className="flex h-20 w-32 items-center justify-center rounded border text-xs text-muted-foreground">{t("No logo")}</div>}
      <div className="space-y-1">
        <input ref={file} type="file" accept="image/png,image/jpeg,image/gif" className="hidden" onChange={(e) => { const f = e.target.files?.[0]; if (f) upload(f); e.target.value = ""; }} />
        <Button variant="outline" size="sm" disabled={busy} onClick={() => file.current?.click()}><Upload />{t("Upload logo")}</Button>
        {logo && <div className="text-xs text-muted-foreground">{logo.original_name} · {logo.width}×{logo.height} · {t("by {who}", { who: logo.uploaded_by })} <button className="text-destructive hover:underline" onClick={del}>{t("Delete")}</button></div>}
      </div>
    </div>
  );
}

export function WelcomeEmailDialog({ custId, open, onClose }: { custId: string | undefined; open: boolean; onClose: () => void }) {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<{ to: string; cc: string; bcc: string; subject: string; body: string; customer: { formatted_name: string } }>({ queryKey: ["welcome-email", custId], queryFn: () => get(`/api/v4/ui/customers/${custId}/welcome-email`), enabled: open && !!custId });
  const [v, setV] = useState<{ to: string; cc: string; bcc: string; subject: string; body: string }>({ to: "", cc: "", bcc: "", subject: "", body: "" });
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);
  if (data && !loaded) { setLoaded(true); setV({ to: data.to, cc: data.cc, bcc: data.bcc, subject: data.subject, body: data.body }); }
  if (!open) { if (loaded) { setLoaded(false); } return null; }
  const send = async () => {
    setBusy(true);
    try {
      const r = await api<{ message: string }>(`/api/v4/ui/customers/${custId}/welcome-email/send`, { method: "POST", body: { to: v.to, cc: v.cc, bcc: v.bcc, subject: v.subject, message: v.body } });
      toast.success(t(r.message ?? "Welcome email sent."));
      qc.invalidateQueries({ queryKey: ["logs"] });
      onClose();
    } catch (e) { toast.error((e as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const F = ({ label, k }: { label: string; k: "to" | "cc" | "bcc" | "subject" }) => <div className="space-y-1.5"><Label htmlFor={`we-${k}`}>{label}</Label><Input id={`we-${k}`} value={v[k]} onChange={(e) => setV({ ...v, [k]: e.target.value })} className="bg-background" /></div>;
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("Send Welcome Email")}</DialogTitle><DialogDescription>{isLoading ? t("Loading…") : data?.customer.formatted_name}</DialogDescription></DialogHeader>
        <div className="grid gap-4 sm:grid-cols-2">
          <F label={t("To")} k="to" /><F label={t("Subject")} k="subject" />
          <F label={t("CC")} k="cc" /><F label={t("BCC")} k="bcc" />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="we-body">{t("Message")}</Label>
          <Textarea id="we-body" rows={20} className="font-mono text-xs bg-background" value={v.body} onChange={(e) => setV({ ...v, body: e.target.value })} />
          <p className="text-xs text-muted-foreground">{t("Markdown body. The sample text can be skinned in the PHP views; here it is editable per email.")}</p>
        </div>
        <DialogFooter><Button variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button size="sm" onClick={send} disabled={busy || !loaded || !v.body}><Mail />{busy ? t("Sending…") : t("Send")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

interface Recap { can_delete: boolean; reason?: string; customer: { formatted_name: string }; counts: Record<string, number> }

export function DeleteCustomerDialog({ custId, open, onClose }: { custId: string | undefined; open: boolean; onClose: () => void }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data, isLoading } = useQuery<Recap>({ queryKey: ["customer-delete-recap", custId], queryFn: () => get<Recap>(`/api/v4/ui/customers/${custId}/delete-recap`), enabled: open && !!custId });
  const [busy, setBusy] = useState(false);
  const [confirmText, setConfirmText] = useState("");
  const del = async () => {
    setBusy(true);
    try {
      const r = await api<{ message: string }>(`/api/v4/ui/customers/${custId}/delete`, { method: "POST", body: {} });
      toast.success(t(r.message ?? "Customer deleted."));
      qc.invalidateQueries({ queryKey: ["customers"] });
      qc.invalidateQueries({ queryKey: ["logs"] });
      navigate("/admin/customers");
    } catch (e) { toast.error((e as Error).message); } finally { setBusy(false); }
  };
  const LABELS: Record<string, string> = { virtual_interfaces: t("virtual interfaces"), physical_interfaces: t("physical interfaces (switch ports)"), vlan_interfaces: t("VLAN interfaces (IPv4 / IPv6 assignments)"), contacts: t("contacts"), users: t("user accounts"), patch_panel_ports: t("patch panel ports"), console_server_connections: t("console server connections"), customer_equipment: t("colocated kit entries"), core_bundles: t("core bundles"), route_server_filters: t("route server filters"), notes: t("notes"), docstore_directories: t("document store directories"), docstore_files: t("document store files"), tags: t("tags"), irrdb_prefixes: t("IRRDB prefixes"), irrdb_asns: t("IRRDB ASNs") };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Delete Customer")}</DialogTitle><DialogDescription>{data?.customer.formatted_name ?? (isLoading ? t("Loading…") : "")}</DialogDescription></DialogHeader>
        {data && !data.can_delete && (
          <div className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-sm">{t(data.reason ?? "This customer cannot be deleted.")}</div>
        )}
        {data?.can_delete && (
          <>
            <div className="text-sm">
              <p className="mb-2">{t("We recommend closing customer accounts (edit the customer and set Date Left) rather than deleting them.")}</p>
              <p className="mb-2">{t("Deleting a customer removes all of the following along with the customer record itself:")}</p>
              <ul className="list-disc space-y-1 pl-5">
                {Object.entries(data.counts).filter(([, n]) => n > 0).map(([k, n]) => <li key={k}><b>{n}</b> {LABELS[k] ?? k}</li>)}
              </ul>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="del-confirm">{t("Type the customer short name to confirm")}</Label>
              <Input id="del-confirm" value={confirmText} onChange={(e) => setConfirmText(e.target.value)} className="bg-background" autoComplete="off" />
            </div>
          </>
        )}
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button>
          {data?.can_delete && <Button variant="destructive" size="sm" disabled={busy || !confirmText} onClick={del}><Trash2 />{busy ? t("Deleting…") : t("Delete")}</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** The header actions for the customer overview (logo, welcome email, delete). */
export function CustomerActions({ custId, shortname }: { custId: string | undefined; shortname: string }) {
  const { user } = useSession();
  const [welcome, setWelcome] = useState(false);
  const [del, setDel] = useState(false);
  const [logo, setLogo] = useState(false);
  if (!user || (user.privs ?? 0) < 3) return null;
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setLogo(true)}><ImagePlus />{t("Logo")}</Button>
      <Button variant="outline" size="sm" onClick={() => setWelcome(true)}><Mail />{t("Welcome email")}</Button>
      <Button variant="destructive" size="sm" onClick={() => setDel(true)}><Trash2 />{t("Delete")}</Button>
      <WelcomeEmailDialog custId={custId} open={welcome} onClose={() => setWelcome(false)} />
      <DeleteCustomerDialog custId={custId} open={del} onClose={() => setDel(false)} />
      <Dialog open={logo} onOpenChange={(o) => !o && setLogo(false)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader><DialogTitle>{t("Customer logo")}</DialogTitle><DialogDescription>{shortname}</DialogDescription></DialogHeader>
          <CustomerLogo custId={custId} name={shortname} />
          <p className="text-xs text-muted-foreground">{t("PNG, JPEG or GIF; resized to 80px high keeping the aspect ratio and stored as PNG.")}</p>
        </DialogContent>
      </Dialog>
    </>
  );
}

export function CustomerLogoBadge({ custId, name }: { custId: string | undefined; name: string }) {
  const { data } = useLogo(custId);
  return data?.logo ? <img src={data.logo.url} alt={name} className="h-16 rounded border bg-white p-1" /> : <StatusBadge tone="secondary">{t("No logo")}</StatusBadge>;
}

export function CustomerDetailSummary({ items }: { items: { label: string; value: React.ReactNode }[] }) {
  return <DetailList items={items} />;
}
