import { useEffect, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Network } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { t } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";

// Public password pages (upstream auth/forgot-password, auth/forgot-username,
// auth/reset-password).

function Shell({ title, subtitle, children }: { title: string; subtitle?: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-svh items-center justify-center bg-muted/40 p-4">
      <div className="w-full max-w-sm space-y-6">
        <div className="flex flex-col items-center gap-2 text-center">
          <div className="flex size-12 items-center justify-center rounded-md bg-primary text-primary-foreground"><Network className="size-6" /></div>
          <h1 className="text-2xl font-semibold tracking-tight">{t("IXP Manager")}</h1>
          <p className="text-sm text-muted-foreground">{t("Sign in to manage your exchange")}</p>
        </div>
        <Card>
          <CardHeader><CardTitle className="text-base">{title}</CardTitle>{subtitle && <CardDescription>{subtitle}</CardDescription>}</CardHeader>
          <CardContent>{children}</CardContent>
        </Card>
        <p className="text-center text-xs text-muted-foreground"><Link className="hover:text-foreground" to="/login">{t("Back to sign in")}</Link></p>
      </div>
    </div>
  );
}

export function ForgotPasswordPage() {
  const navigate = useNavigate();
  const [username, setUsername] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await post<{ message: string }>("/password/forgot", { username });
      toast.info(t(r.message));
      navigate("/login");
    } catch (err) {
      toast.error((err as Error).message || t("Validation failed"));
    } finally { setBusy(false); }
  };
  return (
    <Shell title={t("Forgot password")} subtitle={t("Enter your username and we will email a password reset link.")}>
      <form onSubmit={submit} className="space-y-4">
        <div className="space-y-2"><Label htmlFor="fp-username">{t("Username")}</Label><Input id="fp-username" autoComplete="username" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} required /></div>
        <Button type="submit" className="w-full" disabled={busy}>{busy ? t("Sending…") : t("Send reset link")}</Button>
      </form>
    </Shell>
  );
}

export function ForgotUsernamePage() {
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await post<{ message: string }>("/password/forgot-username", { email });
      toast.info(t(r.message));
      navigate("/login");
    } catch (err) {
      toast.error((err as Error).message || t("Validation failed"));
    } finally { setBusy(false); }
  };
  return (
    <Shell title={t("Forgot username")} subtitle={t("Enter your email address and we will email your username(s).")}>
      <form onSubmit={submit} className="space-y-4">
        <div className="space-y-2"><Label htmlFor="fu-email">{t("Email")}</Label><Input id="fu-email" type="email" autoComplete="email" autoFocus value={email} onChange={(e) => setEmail(e.target.value)} required /></div>
        <Button type="submit" className="w-full" disabled={busy}>{busy ? t("Sending…") : t("Send")}</Button>
      </form>
    </Shell>
  );
}

export function ResetPasswordPage() {
  const { token = "" } = useParams();
  const [params] = useSearchParams();
  const username = params.get("username") ?? "";
  const navigate = useNavigate();
  const { data: check } = useQuery<{ valid: boolean }>({ queryKey: ["reset-check", token, username], queryFn: () => get(`/api/v4/public/password/reset/${encodeURIComponent(token)}`, { username }) });
  const { data: policy } = useQuery<{ rules: string[] }>({ queryKey: ["password-policy"], queryFn: () => get("/api/v4/public/password/policy") });
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      await post("/password/reset", { token, username, password, password_confirmation: confirm });
      toast.success(t("Your password has been reset!"));
      navigate(`/login?username=${encodeURIComponent(username)}`);
    } catch (err) {
      setErrors(errorBody(err));
      toast.error((err as Error).message || t("Validation failed"));
    } finally { setBusy(false); }
  };
  if (check && !check.valid) {
    return (
      <Shell title={t("Reset password")}>
        <Alert variant="destructive"><AlertDescription>{t("This password reset token is invalid.")}</AlertDescription></Alert>
        <Button className="mt-4 w-full" asChild><Link to="/password/forgot">{t("Request a new link")}</Link></Button>
      </Shell>
    );
  }
  return (
    <Shell title={t("Reset password")} subtitle={t("Choose a new password for your account.")}>
      <form onSubmit={submit} className="space-y-4">
        <FieldErrors errors={errors} />
        <div className="space-y-2"><Label htmlFor="rp-username">{t("Username")}</Label><Input id="rp-username" value={username} readOnly className="bg-muted" /></div>
        <div className="space-y-2"><Label htmlFor="rp-password">{t("New password")}</Label><Input id="rp-password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} required autoFocus />
          {policy?.rules && policy.rules.length > 0 && <ul className="list-disc pl-5 text-xs text-muted-foreground">{policy.rules.map((r, i) => <li key={i}>{t(r)}</li>)}</ul>}
        </div>
        <div className="space-y-2"><Label htmlFor="rp-confirm">{t("Confirm password")}</Label><Input id="rp-confirm" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required /></div>
        <Button type="submit" className="w-full" disabled={busy || !check}>{busy ? t("Saving…") : t("Reset password")}</Button>
      </form>
    </Shell>
  );
}
