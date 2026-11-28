import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ShieldCheck, KeyRound } from "lucide-react";
import { get, post, ApiError } from "@/lib/api";
import { useSession } from "@/context/session";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { InputOTP, InputOTPGroup, InputOTPSlot } from "@/components/ui/input-otp";
import { QRCodeSVG } from "qrcode.react";
import { t } from "@/i18n";

/** Gate shown when the session has not satisfied the 2FA policy. */
export function TwoFactorGate() {
  const { user } = useSession();
  if (!user) return null;
  return user.two_factor_configured ? <VerifyForm /> : <SetupForm />;
}

function VerifyForm() {
  const { verify2fa } = useSession();
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try { await verify2fa(code); } catch (err) { setError(err instanceof ApiError ? err.message : t("Verification failed")); setCode(""); } finally { setBusy(false); }
  };
  return (
    <GateShell icon={<ShieldCheck className="size-6" />} title={t("Two-factor authentication required")} description={t("Enter the 6-digit code from your authenticator app to continue.")}>
      <form onSubmit={submit} className="space-y-4">
        {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
        <div className="flex justify-center">
          <InputOTP maxLength={6} value={code} onChange={setCode} autoFocus>
            <InputOTPGroup>{[0, 1, 2, 3, 4, 5].map((i) => <InputOTPSlot key={i} index={i} />)}</InputOTPGroup>
          </InputOTP>
        </div>
        <Button type="submit" className="w-full" disabled={busy || code.length !== 6}>{busy ? t("Verifying…") : t("Verify")}</Button>
      </form>
    </GateShell>
  );
}

function SetupForm() {
  const { refresh } = useSession();
  const qc = useQueryClient();
  // Each setup call generates a new secret — never refetch automatically or
  // the secret shown to the user would silently change.
  const { data } = useQuery<{ secret: string; otpauth: string }>({
    queryKey: ["2fa", "setup"],
    queryFn: () => get<{ secret: string; otpauth: string }>("/api/v4/ui/2fa/setup"),
    staleTime: Infinity, gcTime: Infinity, refetchOnWindowFocus: false, refetchOnReconnect: false, refetchOnMount: false, retry: false,
  });
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  useEffect(() => { setCode(""); setError(null); }, [data?.secret]);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError(null);
    try {
      await post("/api/v4/ui/2fa/enable", { one_time_password: code });
      await refresh();
      qc.invalidateQueries();
    } catch (err) { setError(err instanceof ApiError ? err.message : t("Could not enable two-factor authentication")); setCode(""); } finally { setBusy(false); }
  };
  return (
    <GateShell icon={<KeyRound className="size-6" />} title={t("Set up two-factor authentication")} description={t("Your exchange requires two-factor authentication for your account. Scan the QR code with your authenticator app (or enter the secret manually), then confirm with a generated code.")}>
      <div className="space-y-4">
        {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
        {data ? (
          <div className="flex flex-col items-center gap-3">
            <div className="rounded-md border bg-white p-3">{data.otpauth ? <QRCodeSVG value={data.otpauth} size={160} /> : null}</div>
            <div className="flex items-center gap-2">
              <code className="rounded bg-muted px-2 py-1 font-mono text-xs tracking-wider">{data.secret}</code>
              <Button type="button" size="sm" variant="outline" onClick={() => { navigator.clipboard.writeText(data.secret); setCopied(true); setTimeout(() => setCopied(false), 1500); }}>{copied ? t("Copied") : t("Copy")}</Button>
            </div>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{t("Generating secret…")}</p>
        )}
        <form onSubmit={submit} className="space-y-3">
          <div className="flex justify-center">
            <InputOTP maxLength={6} value={code} onChange={setCode}>
              <InputOTPGroup>{[0, 1, 2, 3, 4, 5].map((i) => <InputOTPSlot key={i} index={i} />)}</InputOTPGroup>
            </InputOTP>
          </div>
          <Button type="submit" className="w-full" disabled={busy || code.length !== 6 || !data}>{busy ? t("Enabling…") : t("Enable two-factor authentication")}</Button>
        </form>
      </div>
    </GateShell>
  );
}

function GateShell({ icon, title, description, children }: { icon: React.ReactNode; title: string; description: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-svh items-center justify-center bg-muted/40 p-4">
      <Card className="w-full max-w-sm">
        <CardHeader className="items-center text-center">
          <div className="mb-2 flex size-12 items-center justify-center rounded-md bg-primary text-primary-foreground">{icon}</div>
          <CardTitle className="text-lg">{title}</CardTitle>
          <CardDescription>{description}</CardDescription>
        </CardHeader>
        <CardContent>{children}</CardContent>
      </Card>
    </div>
  );
}
