import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { KeyRound, Trash2, Plus, Copy } from "lucide-react";
import { get, post } from "@/lib/api";
import { useSession } from "@/context/session";
import { PageHeader, StatusBadge, DetailList, CardSection, EmptyState } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { toast } from "sonner";
import { formatDate } from "@/lib/format";
import type { ApiKeyRow } from "@/lib/types";
import { t } from "@/i18n";

export function ProfilePage() {
  const { user, refresh } = useSession();
  const qc = useQueryClient();
  const [name, setName] = useState(user?.name ?? "");
  const [email, setEmail] = useState(user?.email ?? "");
  const [username, setUsername] = useState(user?.username ?? "");
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  useEffect(() => { if (user) { setName(user.name); setEmail(user.email); setUsername(user.username); } }, [user]);

  const saveProfile = async () => {
    try {
      await post("/api/v4/ui/profile", { name, email, username, actual_password: current });
      toast.success(t("Profile updated"));
      setCurrent("");
      await refresh();
    } catch (e) { toast.error((e as Error).message); }
  };
  const savePassword = async () => {
    if (password !== confirm) { toast.error(t("The passwords do not match")); return; }
    try {
      await post("/api/v4/ui/profile/password", { current_password: current, new_password: password, confirm_password: confirm });
      toast.success(t("Password changed"));
      setCurrent(""); setPassword(""); setConfirm("");
    } catch (e) { toast.error((e as Error).message); }
  };

  if (!user) return null;
  return (
    <>
      <PageHeader title={t("My Account")} description={user.customer_name} />
      <div className="grid gap-4 lg:grid-cols-3">
        <CardSection title={t("Profile")} className="lg:col-span-2">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-2"><Label>{t("Name")}</Label><Input value={name} onChange={(e) => setName(e.target.value)} /></div>
            <div className="space-y-2"><Label>{t("Username")}</Label><Input value={username} onChange={(e) => setUsername(e.target.value)} /></div>
            <div className="space-y-2"><Label>{t("Email")}</Label><Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} /></div>
            <div className="space-y-2"><Label>{t("Current password (required to save)")}</Label><Input type="password" value={current} onChange={(e) => setCurrent(e.target.value)} autoComplete="current-password" /></div>
          </div>
          <Button className="mt-4" size="sm" onClick={saveProfile} disabled={!current}>{t("Save profile")}</Button>
        </CardSection>
        <CardSection title={t("Account")}>
          <DetailList items={[
            { label: t("Privilege"), value: user.privs_text ? t(user.privs_text) : "" },
            { label: t("Customer"), value: `${user.customer_name} (AS${user.customer_asn})` },
            { label: t("2FA"), value: user.two_factor_enabled ? <StatusBadge tone="success">{t("Enabled")}</StatusBadge> : user.two_factor_configured ? <StatusBadge tone="warning">{t("Configured, disabled")}</StatusBadge> : <StatusBadge tone="secondary">{t("Not configured")}</StatusBadge> },
          ]} />
        </CardSection>
      </div>
      <CardSection title={t("Change password")} className="mt-4 lg:max-w-2xl">
        <div className="grid gap-4 sm:grid-cols-3">
          <div className="space-y-2"><Label>{t("Current password")}</Label><Input type="password" value={current} onChange={(e) => setCurrent(e.target.value)} /></div>
          <div className="space-y-2"><Label>{t("New password")}</Label><Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" /></div>
          <div className="space-y-2"><Label>{t("Confirm")}</Label><Input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" /></div>
        </div>
        <Button className="mt-4" size="sm" onClick={savePassword} disabled={!current || !password}>{t("Change password")}</Button>
      </CardSection>
      <NotificationPreferences />
    </>
  );
}

interface ProfileOptions { mailing_lists_enabled: boolean; mailing_lists: { key: string; name: string; desc: string; email: string; archive: string }[]; subscriptions: Record<string, string>; notify: string }

/** Customer-note notification preference and mailing list subscriptions (upstream profile page). */
function NotificationPreferences() {
  const qc = useQueryClient();
  const { data } = useQuery<ProfileOptions>({ queryKey: ["profile-options"], queryFn: () => get<ProfileOptions>("/api/v4/ui/profile/options") });
  const [notify, setNotify] = useState<string>("");
  const [subs, setSubs] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (data) { setNotify(data.notify || "all"); setSubs(Object.fromEntries(data.mailing_lists.map((l) => [l.key, data.subscriptions[l.key] === "1"]))); } }, [data]);
  const saveNotify = async () => {
    setBusy(true);
    try { const r = await post<{ message: string }>("/api/v4/ui/profile/notification", { notify }); toast.success(t(r.message ?? "Notification preference updated.")); qc.invalidateQueries({ queryKey: ["profile-options"] }); } catch (e) { toast.error((e as Error).message); } finally { setBusy(false); }
  };
  const saveLists = async () => {
    setBusy(true);
    try {
      const body: Record<string, boolean> = {};
      for (const [k, v] of Object.entries(subs)) body[`ml_${k}`] = v;
      const r = await post<{ message: string }>("/api/v4/ui/profile/mailing-lists", body);
      toast.success(t(r.message ?? "Mailing list subscriptions updated."));
      qc.invalidateQueries({ queryKey: ["profile-options"] });
    } catch (e) { toast.error((e as Error).message); } finally { setBusy(false); }
  };
  return (
    <div className="mt-4 grid gap-4 lg:grid-cols-2 lg:max-w-4xl">
      <CardSection title={t("Customer notes notification")} description={t("Receive e-mail notifications when customer notes are created or updated.")}>
        <div className="space-y-2 text-sm">
          {([["all", "All notes"], ["watched", "Watched customers / notes only"], ["none", "No notifications"]] as [string, string][]).map(([v, l]) => (
            <label key={v} className="flex items-center gap-2"><input type="radio" name="notify" value={v} checked={notify === v} onChange={() => setNotify(v)} />{t(l)}</label>
          ))}
        </div>
        <Button className="mt-3" size="sm" onClick={saveNotify} disabled={busy}>{t("Save notification preference")}</Button>
      </CardSection>
      <CardSection title={t("Mailing lists")} description={data?.mailing_lists_enabled ? t("Subscriptions are synced with the mailing list server within 12 hours.") : t("Mailing list subscriptions is not enabled.")}>
        {data?.mailing_lists_enabled && (
          <>
            <div className="space-y-3 text-sm">
              {data!.mailing_lists.map((l) => (
                <label key={l.key} className="flex items-start gap-2"><Checkbox className="mt-0.5" checked={!!subs[l.key]} onCheckedChange={(x) => setSubs((p) => ({ ...p, [l.key]: !!x }))} /><span><span className="font-medium">{l.name}</span>{l.desc ? <span className="text-muted-foreground"> — {l.desc}</span> : null}{l.archive ? <a className="block text-xs hover:underline" href={l.archive} target="_blank" rel="noreferrer">{t("Archive")}</a> : null}</span></label>
              ))}
              {data!.mailing_lists.length === 0 && <p className="text-muted-foreground">{t("No mailing lists configured.")}</p>}
            </div>
            <Button className="mt-3" size="sm" onClick={saveLists} disabled={busy}>{t("Save mailing list subscriptions")}</Button>
          </>
        )}
      </CardSection>
    </div>
  );
}

export function ApiKeysPage() {
  const { user } = useSession();
  const qc = useQueryClient();
  const { data: keys } = useQuery<ApiKeyRow[]>({ queryKey: ["api-keys", user?.id], queryFn: () => get<ApiKeyRow[]>(`/api/v4/ui/api-keys`), enabled: !!user });
  const [created, setCreated] = useState<string | null>(null);
  const createKey = async () => {
    try {
      const r = await post<{ key: string; api_key: ApiKeyRow }>("/api/v4/ui/api-keys", {});
      setCreated(r.key);
      toast.success(t("API key created — copy it now, it will not be shown again"));
      qc.invalidateQueries({ queryKey: ["api-keys"] });
    } catch (e) { toast.error((e as Error).message); }
  };
  const revoke = async (k: ApiKeyRow) => {
    if (!confirm(t("Revoke this API key?"))) return;
    try {
      await post(`/api/v4/ui/api-keys/${k.id}/delete`, {});
      qc.invalidateQueries({ queryKey: ["api-keys"] });
      toast.success(t("API key revoked"));
    } catch (e) { toast.error((e as Error).message); }
  };
  return (
    <>
      <PageHeader title={t("API Keys")} description={t("Keys for scripted access to the API v4 (send as the X-IXP-Manager-API-Key header).")} actions={<Button size="sm" onClick={createKey}><Plus />{t("Create API key")}</Button>} />
      {created && (
        <CardSection title={t("New API key")} className="mb-4 border-warning/40">
          <p className="mb-2 text-sm">{t("Store this key securely. It is shown only once.")}</p>
          <div className="flex items-center gap-2">
            <code className="flex-1 break-all rounded bg-muted p-3 font-mono text-xs">{created}</code>
            <Button size="sm" variant="outline" onClick={() => { navigator.clipboard.writeText(created); toast.success(t("Copied")); }}><Copy />{t("Copy")}</Button>
          </div>
        </CardSection>
      )}
      <Table>
        <TableHeader><TableRow><TableHead>{t("ID")}</TableHead><TableHead>{t("Key")}</TableHead><TableHead>{t("Description")}</TableHead><TableHead>{t("Expires")}</TableHead><TableHead>{t("Last used")}</TableHead><TableHead>{t("Created")}</TableHead><TableHead></TableHead></TableRow></TableHeader>
        <TableBody>
          {(keys ?? []).map((k) => (
            <TableRow key={k.id}>
              <TableCell className="text-muted-foreground">{k.id}</TableCell>
              <TableCell className="font-mono text-xs">{k.token_identifier ? `${"ixpm_"}${k.token_identifier}_…` : (k.api_key ?? "—")}</TableCell>
              <TableCell>{k.description ?? "—"}</TableCell>
              <TableCell>{formatDate(k.expires)}</TableCell>
              <TableCell className="text-muted-foreground">{k.last_seen_at ? `${formatDate(k.last_seen_at, true)}${k.last_seen_from ? ` · ${k.last_seen_from}` : ""}` : t("never")}</TableCell>
              <TableCell className="text-muted-foreground">{formatDate(k.created_at)}</TableCell>
              <TableCell className="text-right"><Button size="icon" variant="ghost" className="size-8 text-destructive" onClick={() => revoke(k)}><Trash2 /></Button></TableCell>
            </TableRow>
          ))}
          {(keys ?? []).length === 0 && <TableRow><TableCell colSpan={7} className="text-muted-foreground"><EmptyState title={t("No API keys")} /></TableCell></TableRow>}
        </TableBody>
      </Table>
    </>
  );
}
