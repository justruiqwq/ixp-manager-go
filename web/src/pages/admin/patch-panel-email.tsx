import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Mail } from "lucide-react";
import { toast } from "sonner";
import { api, get } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { t } from "@/i18n";

// Patch panel port emails (upstream patch-panel-port/email/{ppp}/{type}):
// connect, cease, info and LoA mails with prefilled recipients and body.

export const PPP_EMAIL_TYPES: Record<number, string> = { 1: "Connect email", 2: "Cease email", 3: "Info email", 4: "LoA email" };

interface Prefill { type: number; subject: string; to: string; bcc: string; body: string }

export function PortEmailDialog({ portId, type, onClose }: { portId: number; type: number | null; onClose: () => void }) {
  const { data, isLoading } = useQuery<Prefill>({ queryKey: ["ppp-email", portId, type], queryFn: () => get<Prefill>(`/api/v4/ui/patch-panel-ports/${portId}/email/${type}`), enabled: !!type });
  const [v, setV] = useState({ to: "", cc: "", bcc: "", subject: "", body: "" });
  const [attachLoA, setAttachLoA] = useState(false);
  const [busy, setBusy] = useState(false);
  const [loaded, setLoaded] = useState(false);
  useEffect(() => { setLoaded(false); setAttachLoA(false); }, [type]);
  if (data && !loaded) {
    setLoaded(true);
    setV({ to: data.to, cc: "", bcc: data.bcc, subject: data.subject, body: data.body });
  }
  const send = async () => {
    if (!type) return;
    setBusy(true);
    try {
      const r = await api<{ message: string }>(`/api/v4/ui/patch-panel-ports/${portId}/email/${type}/send`, { method: "POST", body: { email_to: v.to, email_cc: v.cc, email_bcc: v.bcc, email_subject: v.subject, email_text: v.body, loa: attachLoA } });
      toast.success(t(r.message ?? "Email sent."));
      onClose();
    } catch (e) { toast.error((e as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  if (!type) return null;
  const F = ({ label, k }: { label: string; k: "to" | "cc" | "bcc" | "subject" }) => <div className="space-y-1.5"><Label htmlFor={`pe-${k}`}>{label}</Label><Input id={`pe-${k}`} value={v[k]} onChange={(e) => setV({ ...v, [k]: e.target.value })} className="bg-background" /></div>;
  return (
    <Dialog open={!!type} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl max-h-[92vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t(PPP_EMAIL_TYPES[type] ?? "Email")}</DialogTitle><DialogDescription>{isLoading ? t("Loading…") : t("Markdown body; recipients are comma separated.")}</DialogDescription></DialogHeader>
        <div className="grid gap-4 sm:grid-cols-2">
          <F label={t("To")} k="to" /><F label={t("Subject")} k="subject" />
          <F label={t("CC")} k="cc" /><F label={t("BCC")} k="bcc" />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="pe-body">{t("Message")}</Label>
          <Textarea id="pe-body" rows={16} className="font-mono text-xs bg-background" value={v.body} onChange={(e) => setV({ ...v, body: e.target.value })} />
        </div>
        <div className="flex items-center gap-2"><Checkbox id="pe-loa" checked={attachLoA} onCheckedChange={(x) => setAttachLoA(!!x)} /><Label htmlFor="pe-loa" className="text-sm font-normal">{t("Attach the LoA as a PDF")}</Label></div>
        <DialogFooter><Button variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button size="sm" onClick={send} disabled={busy}><Mail />{busy ? t("Sending…") : t("Send")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
