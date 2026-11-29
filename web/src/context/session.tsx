import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { get, post, resetCsrfToken, ApiError } from "@/lib/api";
import { PRIVS, type SessionResponse, type SessionUser } from "@/lib/types";

interface SessionValue {
  user: SessionUser | null;
  loading: boolean;
  pending2fa: boolean;
  login: (username: string, password: string, remember: boolean) => Promise<{ twoFactorRequired: boolean }>;
  verify2fa: (code: string) => Promise<void>;
  logout: () => Promise<void>;
  switchCustomer: (id: number) => Promise<void>;
  refresh: () => Promise<void>;
}

const SessionContext = createContext<SessionValue | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [pending2fa, setPending2fa] = useState(false);

  const query = useQuery<SessionResponse>({
    queryKey: ["session"],
    queryFn: () => get<SessionResponse>("/api/v4/session"),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });

  const user = query.data?.authenticated ? query.data.user : null;

  // Redirect unauthenticated users away from protected pages.
  useEffect(() => {
    if (query.isLoading || pending2fa) return;
    const path = window.location.pathname;
    if (!user && !path.startsWith("/login") && !path.startsWith("/password/") && !path.startsWith("/public-content")) {
      navigate(`/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`, { replace: true });
    }
  }, [user, query.isLoading, pending2fa, navigate]);

  const login = useCallback(async (username: string, password: string, remember: boolean) => {
    resetCsrfToken();
    const r = await post<{ authenticated: boolean; two_factor_required?: boolean; user?: SessionUser }>("/api/v4/session", { username, password, remember });
    await qc.invalidateQueries({ queryKey: ["session"] });
    if (r.two_factor_required) {
      setPending2fa(true);
      return { twoFactorRequired: true };
    }
    setPending2fa(false);
    return { twoFactorRequired: false };
  }, [qc]);

  const verify2fa = useCallback(async (code: string) => {
    await post("/api/v4/session/2fa", { one_time_password: code });
    setPending2fa(false);
    await qc.invalidateQueries({ queryKey: ["session"] });
  }, [qc]);

  const logout = useCallback(async () => {
    try {
      await post("/api/v4/session/logout");
    } catch (e) {
      if (!(e instanceof ApiError)) throw e;
    }
    resetCsrfToken();
    qc.clear();
    navigate("/login", { replace: true });
  }, [qc, navigate]);

  const switchCustomer = useCallback(async (id: number) => {
    await post("/api/v4/session/customer", { id });
    await qc.invalidateQueries();
  }, [qc]);

  const refresh = useCallback(async () => {
    await qc.invalidateQueries({ queryKey: ["session"] });
  }, [qc]);

  const value = useMemo<SessionValue>(
    () => ({ user, loading: query.isLoading, pending2fa, login, verify2fa, logout, switchCustomer, refresh }),
    [user, query.isLoading, pending2fa, login, verify2fa, logout, switchCustomer, refresh],
  );
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): SessionValue {
  const v = useContext(SessionContext);
  if (!v) throw new Error("useSession must be used within SessionProvider");
  return v;
}

export function useIsSuper(): boolean {
  return useSession().user?.privs === PRIVS.SUPERUSER;
}

/** Renders children only for users with at least the given privilege. */
export function Authorise({ privs, children, fallback = null }: { privs: number; children: ReactNode; fallback?: ReactNode }) {
  const { user, loading } = useSession();
  const warned = useRef(false);
  useEffect(() => {
    if (!loading && user && user.privs < privs && !warned.current) {
      warned.current = true;
    }
  }, [user, loading, privs]);
  if (loading) return null;
  if (!user || user.privs < privs) return <>{fallback}</>;
  return <>{children}</>;
}
