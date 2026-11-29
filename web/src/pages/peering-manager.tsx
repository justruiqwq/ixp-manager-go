import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, Mail, Star } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { PageHeader, CardSection, EmptyState, StatusBadge } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// Peering Manager (upstream peering-manager/index): members of the peering
// LANs grouped as potential / potential-bilateral / peered / rejected, with
// "Request Peering" e-mails and per-peer notes.

interface Peer { custid: number; autsys: number; name: string; shortname: string; peeringpolicy: string; peeringemail: string; ispotential: boolean; vlans: Record<string, Record<string, number>> }
interface PMRecord { id: number; custid: number; peerid: number; email_last_sent: string | null; emails_sent: number; peered: boolean; rejected: boolean; notes: string; email_days: number }
interface PMData { me: { id: number; autsys: number; name: string; vlan_interfaces: Record<string, boolean> }; custs: Record<string, Peer>; vlans: { id: number; name: string; number: number }[]; protos: number[]; peers: Record<string, PMRecord>; potential: Record<string, true>; potential_bilat: Record<string, true>; peered: Record<string, true>; rejected: Record<string, true>; testmode?: boolean; error?: string; disabled?: boolean }

export function PeeringManagerPage() {
  const qc = useQueryClient();
  const { user } = useSession();
  const { data, isLoading, refetch } = useQuery<PMData>({ queryKey: ["peering-manager", String(user?.customer_id)], queryFn: () => get<PMData>("/api/v4/ui/peering-manager") });
  const [tab, setTab] = useState("potential");
  const [emailPeer, setEmailPeer] = useState<Peer | null>(null);
  const [notesPeer, setNotesPeer] = useState<Peer | null>(null);
  const custs = Object.values(data?.custs ?? {}).sort((a, b) => a.name.localeCompare(b.name));
  const lists: Record<string, Record<string, true>> = { potential: data?.potential ?? {}, "potential-bilat": data?.potential_bilat ?? {}, peers: data?.peered ?? {}, rejected: data?.rejected ?? {} };
  const mark = async (p: Peer, status: "peered" | "rejected") => {
    try {
      const r = await post<{ message: string }>(`/api/v4/ui/peering-manager/${p.custid}/mark-peering/${status}`);
      toast.success(t(r.message ?? "Updated"));
      qc.invalidateQueries({ queryKey: ["peering-manager"] });
    } catch (e) { toast.error((e as Error).message); }
  };
  const table = (list: Record<string, true>) => {
    const rows = custs.filter((c) => list[String(c.autsys)] !== undefined);
    if (!rows.length) return <EmptyState title={t("No members found")} />;
    return (
      <div className="overflow-x-auto rounded-md border">
        <table className="w-full text-sm">
          <thead><tr className="border-b bg-muted/50 text-left text-xs text-muted-foreground"><th className="px-3 py-2">{t("Member")}</th><th className="px-3 py-2">ASN</th><th className="px-3 py-2">{t("Policy")}</th>{(data?.vlans ?? []).filter((v) => data?.me.vlan_interfaces[String(v.number)]).map((v) => <th key={v.id} className="px-3 py-2">{v.name}</th>)}<th className="px-3 py-2" /></tr></thead>
          <tbody>
            {rows.map((c) => {
              const rec = data?.peers[String(c.custid)];
              return (
                <tr key={c.custid} className="border-b last:border-b-0">
                  <td className="px-3 py-2 font-medium">{c.name}</td>
                  <td className="px-3 py-2 font-mono text-xs">{c.autsys}</td>
                  <td className="px-3 py-2">{c.peeringpolicy || "—"}</td>
                  {(data?.vlans ?? []).filter((v) => data?.me.vlan_interfaces[String(v.number)]).map((v) => (
                    <td key={v.id} className="px-3 py-2">{c.vlans?.[String(v.number)] ? <div className="flex gap-1">{(data?.protos ?? []).filter((p) => c.vlans[String(v.number)][String(p)] !== undefined).map((p) => <StatusBadge key={p} tone={c.vlans[String(v.number)][String(p)] ? "success" : "destructive"}>IPv{p}</StatusBadge>)}</div> : null}</td>
                  ))}
                  <td className="px-3 py-2">
                    <div className="flex items-center justify-end gap-1">
                      <Button variant="outline" size="sm" disabled={!c.ispotential} onClick={() => setEmailPeer(c)} title={rec?.emails_sent ? t("Last sent {days} days ago", { days: rec.email_days }) : undefined}><Mail />{rec?.emails_sent ? t("Request Again") : t("Request Peering")}</Button>
                      <Button variant="outline" size="sm" onClick={() => setNotesPeer(c)}><Star className={rec?.notes ? "text-amber-500" : "text-muted-foreground"} />{t("Notes")}</Button>
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild><Button variant="outline" size="sm" className={rec?.peered || rec?.rejected ? "bg-info/10" : ""}>{t("Mark")}<ChevronDown /></Button></DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onClick={() => mark(c, "peered")}>{rec?.peered ? t("Unmark as Peered") : t("Move to Peered")}</DropdownMenuItem>
                          <DropdownMenuItem onClick={() => mark(c, "rejected")}>{rec?.rejected ? t("Unmark as Rejected / Ignored") : t("Move to Rejected / Ignored")}</DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    );
  };
  if (data?.disabled) return <><PageHeader title={t("Peering Manager")} /><EmptyState title={t("The peering manager has been disabled.")} /></>;
  if (data?.error) return <><PageHeader title={t("Peering Manager")} /><EmptyState title={t(data.error)} action={<a className="text-sm hover:underline" href="https://docs.ixpmanager.org/latest/features/peering-manager/" target="_blank" rel="noreferrer">{t("See the IXP Manager documentation")}</a>} /></>;
  return (
    <>
      <PageHeader title={t("Peering Manager")} description={t("Use the Peering Manager to request peering with other members of the exchange.")} actions={<Button variant="outline" size="sm" onClick={() => refetch()}>{t("Refresh")}</Button>} />
      {isLoading ? <EmptyState title={t("Loading…")} /> : (
        <CardSection>
          <Tabs value={tab} onValueChange={setTab}>
            <TabsList className="flex-wrap">
              <TabsTrigger value="potential">{t("Potential")}</TabsTrigger>
              <TabsTrigger value="potential-bilat">{t("Potential Bilateral")}</TabsTrigger>
              <TabsTrigger value="peers">{t("Peered")}</TabsTrigger>
              <TabsTrigger value="rejected">{t("Rejected / Ignored")}</TabsTrigger>
            </TabsList>
            <TabsContent value="potential" className="mt-4 space-y-3">
              <p className="text-sm">{t("You currently do not exchange any routes in any way with the following members of the exchange")} <strong>{t("over the highlighted - in red - protocol(s) and LAN(s)")}</strong> {t("because:")}</p>
              <ul className="list-disc pl-5 text-sm"><li>{t("either you, they or both of you are not route server clients; and")}</li><li>{t("we have not detected that you have a bilateral peering session with them.")}</li></ul>
              {table(lists.potential)}
            </TabsContent>
            <TabsContent value="potential-bilat" className="mt-4 space-y-3">
              <p className="text-sm">{t("Using redundant route servers means that you do not need to establish bilateral peering sessions with every member of the exchange.")}</p>
              <p className="text-sm">{t("If your preference is to prefer bilateral peering sessions, then the following table shows the members that we have failed to detect a bilateral peering session with you.")}</p>
              <p className="text-sm">{t("Any members shown with a green badge indicates that you exchange routes with that member via the route servers.")}</p>
              {table(lists["potential-bilat"])}
            </TabsContent>
            <TabsContent value="peers" className="mt-4 space-y-3">
              <p className="text-sm">{t("You exchange routes by some mechanism (route server and / or bilateral peerings) with the following members.")}</p>
              <p className="text-sm">{t("Any members shown with a red badge indicates that you can potentially improve your peering with that member on the LAN and protocol displayed.")}</p>
              {table(lists.peers)}
            </TabsContent>
            <TabsContent value="rejected" className="mt-4 space-y-3">
              <p className="text-sm">{t("Any peers appearing below are here because you (or one of your colleagues) selected to have them Rejected / Ignored in the drop down actions.")}</p>
              {table(lists.rejected)}
            </TabsContent>
          </Tabs>
        </CardSection>
      )}
      <PeeringEmailDialog peer={emailPeer} onClose={() => { setEmailPeer(null); refetch(); }} />
      <PeeringNotesDialog peer={notesPeer} onClose={() => { setNotesPeer(null); refetch(); }} />
    </>
  );
}

function PeeringEmailDialog({ peer, onClose }: { peer: Peer | null; onClose: () => void }) {
  const { data, isLoading } = useQuery<{ to: string; cc: string; bcc: string; subject: string; message: string; pp: { my: { ipv4_address?: { address: string }; ipv6_address?: { address: string } }; vlan: { name: string } }[]; testmode: boolean }>({ queryKey: ["pm-email", peer?.custid], queryFn: () => get(`/api/v4/ui/peering-manager/form?peerid=${peer?.custid}&form=email`), enabled: !!peer });
  const [v, setV] = useState({ to: "", cc: "", bcc: "", subject: "", message: "" });
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (data && !loaded) { setLoaded(true); setV({ to: data.to, cc: data.cc, bcc: data.bcc, subject: data.subject, message: data.message }); } }, [data, loaded]);
  if (!peer) { if (loaded) setLoaded(false); return null; }
  const send = async (marksent: boolean, sendtome: boolean) => {
    setBusy(true);
    try {
      const r = await post<{ error: boolean; message: string }>("/api/v4/ui/peering-manager/send", { peerid: peer.custid, to: v.to, cc: v.cc, bcc: v.bcc, subject: v.subject, message: v.message, marksent, sendtome });
      if (r.error) { toast.error(t(r.message)); return; }
      toast.success(t(r.message));
      onClose();
    } catch (e) { toast.error((e as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const F = ({ label, k }: { label: string; k: "to" | "cc" | "bcc" | "subject" }) => <div className="space-y-1.5"><Label htmlFor={`pm-${k}`}>{label}</Label><Input id={`pm-${k}`} value={v[k]} onChange={(e) => setV({ ...v, [k]: e.target.value })} className="bg-background" /></div>;
  return (
    <Dialog open={!!peer} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("Request Peering")}: {peer?.name}</DialogTitle><DialogDescription>{isLoading ? t("Loading…") : t("Markdown body; recipients are comma separated.")}</DialogDescription></DialogHeader>
        <div className="grid gap-4 sm:grid-cols-2"><F label={t("To")} k="to" /><F label={t("Subject")} k="subject" /><F label={t("CC")} k="cc" /><F label={t("BCC")} k="bcc" /></div>
        <div className="space-y-1.5"><Label htmlFor="pm-body">{t("Message")}</Label><Textarea id="pm-body" rows={20} className="font-mono text-xs bg-background" value={v.message} onChange={(e) => setV({ ...v, message: e.target.value })} /></div>
        {data?.testmode && <p className="text-xs text-amber-600">{t("Peering Manager test mode is enabled: e-mails are sent to the configured test address only.")}</p>}
        <DialogFooter className="flex-wrap gap-2">
          <Button variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button>
          <Button variant="outline" size="sm" disabled={busy || !loaded} onClick={() => send(true, false)} title={t("Don't send this email but mark it as sent")}>{t("Mark Sent")}</Button>
          <Button variant="outline" size="sm" disabled={busy || !loaded} onClick={() => send(false, true)} title={t("Just send this email to me so I can see how it looks.")}>{t("Send to Me")}</Button>
          <Button size="sm" disabled={busy || !loaded} onClick={() => send(false, false)}><Mail />{t("Send")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function PeeringNotesDialog({ peer, onClose }: { peer: Peer | null; onClose: () => void }) {
  const { data } = useQuery<{ notes: string }>({ queryKey: ["pm-notes", peer?.custid], queryFn: () => get(`/api/v4/ui/peering-manager/form?peerid=${peer?.custid}&form=notes`), enabled: !!peer });
  const [notes, setNotes] = useState("");
  const [loaded, setLoaded] = useState(false);
  useEffect(() => { if (data && !loaded) { setLoaded(true); setNotes(data.notes ?? ""); } }, [data, loaded]);
  if (!peer) { if (loaded) setLoaded(false); return null; }
  const save = async () => {
    try { const r = await post<{ message: string }>("/api/v4/ui/peering-manager/notes", { peerid: peer.custid, notes }); toast.success(t(r.message)); onClose(); } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <Dialog open={!!peer} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{t("Peering notes")}: {peer?.name}</DialogTitle><DialogDescription>{t("Notes are only visible to your own organisation (Markdown).")}</DialogDescription></DialogHeader>
        <Textarea rows={14} className="font-mono text-xs bg-background" value={notes} onChange={(e) => setNotes(e.target.value)} />
        <DialogFooter><Button variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button size="sm" onClick={save}>{t("Save notes")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
