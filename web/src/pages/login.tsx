import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Network } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { useSession } from "@/context/session";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/utils";
import { InputOTP, InputOTPGroup, InputOTPSlot } from "@/components/ui/input-otp";
import { LANGS, t, useLang } from "@/i18n";

export function LangSwitch({ className }: { className?: string }) {
  const [lang, setLang] = useLang();
  return (
    <div className={cn("flex items-center gap-1 rounded-md border p-0.5", className)}>
      {LANGS.map((l) => (
        <button key={l.code} type="button" onClick={() => setLang(l.code)} className={cn("rounded px-2 py-1 text-xs", lang === l.code ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground")}>{l.label}</button>
      ))}
    </div>
  );
}

export function LoginPage() {
  const { login, pending2fa, verify2fa } = useSession();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [remember, setRemember] = useState(false);
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const next = params.get("next") || "/dashboard";

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const r = await login(username, password, remember);
      if (!r.twoFactorRequired) navigate(next, { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("Login failed"));
    } finally {
      setBusy(false);
    }
  };

  const submit2fa = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await verify2fa(code);
      navigate(next, { replace: true });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("Verification failed"));
      setCode("");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="relative flex min-h-svh items-center justify-center bg-muted/40 p-4">
      <LangSwitch className="absolute right-4 top-4" />
      <div className="w-full max-w-sm space-y-6">
        <div className="flex flex-col items-center gap-2 text-center">
          <div className="flex size-12 items-center justify-center rounded-md bg-primary text-primary-foreground">
            <Network className="size-6" />
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">{t("IXP Manager")}</h1>
          <p className="text-sm text-muted-foreground">{t("Sign in to manage your exchange")}</p>
        </div>
        <Card>
          {!pending2fa ? (
            <>
              <CardHeader>
                <CardTitle className="text-base">{t("Sign in")}</CardTitle>
                <CardDescription>{t("Use your IXP Manager username and password.")}</CardDescription>
              </CardHeader>
              <CardContent>
                <form onSubmit={submit} className="space-y-4">
                  {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
                  <div className="space-y-2">
                    <Label htmlFor="username">{t("Username")}</Label>
                    <Input id="username" autoComplete="username" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} required />
                  </div>
                  <div className="space-y-2">
                    <Label htmlFor="password">{t("Password")}</Label>
                    <Input id="password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
                  </div>
                  <div className="flex items-center gap-2">
                    <Checkbox id="remember" checked={remember} onCheckedChange={(v) => setRemember(v === true)} />
                    <Label htmlFor="remember" className="text-sm font-normal">{t("Remember me on this device")}</Label>
                  </div>
                  <Button type="submit" className="w-full" disabled={busy}>{busy ? t("Signing in…") : t("Sign in")}</Button>
                </form>
              </CardContent>
            </>
          ) : (
            <>
              <CardHeader>
                <CardTitle className="text-base">{t("Two-factor authentication")}</CardTitle>
                <CardDescription>{t("Enter the 6-digit code from your authenticator app.")}</CardDescription>
              </CardHeader>
              <CardContent>
                <form onSubmit={submit2fa} className="space-y-4">
                  {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
                  <div className="flex justify-center">
                    <InputOTP maxLength={6} value={code} onChange={setCode} autoFocus>
                      <InputOTPGroup>
                        {[0, 1, 2, 3, 4, 5].map((i) => <InputOTPSlot key={i} index={i} />)}
                      </InputOTPGroup>
                    </InputOTP>
                  </div>
                  <Button type="submit" className="w-full" disabled={busy || code.length !== 6}>{busy ? t("Verifying…") : t("Verify")}</Button>
                </form>
              </CardContent>
            </>
          )}
        </Card>
        <p className="text-center text-xs text-muted-foreground">
          <Link className="hover:text-foreground" to="/password/forgot">{t("Forgot password?")}</Link>
          {" · "}
          <Link className="hover:text-foreground" to="/password/forgot-username">{t("Forgot username?")}</Link>
          {" · "}
          <a className="hover:text-foreground" href="https://docs.ixpmanager.org/latest/" target="_blank" rel="noreferrer">{t("Documentation")}</a>
          {" · "}
          <a className="hover:text-foreground" href="https://www.ixpmanager.org/" target="_blank" rel="noreferrer">{t("ixpmanager.org")}</a>
        </p>
      </div>
    </div>
  );
}
