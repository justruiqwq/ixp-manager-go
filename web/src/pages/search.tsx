import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { get } from "@/lib/api";
import { PageHeader, EmptyState, CardSection, StatusBadge } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { useSession } from "@/context/session";
import { t } from "@/i18n";

// Global search (upstream SearchController@do). The query syntax decides the
// result type: IPv4/IPv6, MAC, AS number, AS-ASxxx macro, @username, email,
// "PPP-n" / "xc: ref" patch panel ports, or a wildcard customer search.

interface SearchResult {
  search: string; type: string; redirect: string;
  customers: { id: number; name: string; shortname: string; abbreviated_name: string; autsys: number; peeringmacro: string }[];
  interfaces: { custid: number; vi_id: number; vi_name: string; vli_id: number | null; vlan_number: number | null; ipv4: string; ipv6: string; mac: string; source: string }[];
  users: { id: number; username: string; email: string; name: string; customers: string }[];
  contacts: { id: number; name: string; email: string; customer: string; custid: number }[];
  patch_panel_ports: { id: number; name: string; description: string; cust_id: number | null; customer: string; panel: string; colo_circuit_ref: string }[];
}

const TYPE_TITLES: Record<string, string> = { asn: "AS Number", asmacro: "AS Macro", cust_wild: "Wildcard Customer Search", email: "Email Address", ipv4: "IPv4 Addresses", ipv6: "IPv6 Addresses", mac: "MAC Addresses", "ppp_xc": "Patch Panel Port Colo Circuit Reference", username: "Users from Username" };

/** Header search box: submits to /search?q=… */
export function GlobalSearch() {
  const navigate = useNavigate();
  const { user } = useSession();
  const [q, setQ] = useState("");
  if (!user) return null;
  return (
    <form className="hidden md:block" onSubmit={(e) => { e.preventDefault(); if (q.trim()) navigate(`/search?q=${encodeURIComponent(q.trim())}`); }}>
      <div className="relative">
        <Search className="absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("Search…")} aria-label={t("Search")} className="h-8 w-56 bg-background pl-7 lg:w-72" />
      </div>
    </form>
  );
}

function HelpDialog() {
  return (
    <Dialog>
      <DialogTrigger asChild><Button type="button" variant="outline" size="sm">{t("Help")}</Button></DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{t("Search syntax")}</DialogTitle><DialogDescription>{t("What you type decides what is searched.")}</DialogDescription></DialogHeader>
        <ul className="list-disc space-y-1 pl-5 text-sm">
          <li>{t("Anything else: wildcard search on customer name, short name, abbreviated name and registered name.")}</li>
          <li><span className="font-mono">1234</span> / <span className="font-mono">as1234</span> — {t("customer by AS number")}</li>
          <li><span className="font-mono">AS-NAME</span> — {t("customer by peering macro (IPv4 or IPv6)")}</li>
          <li><span className="font-mono">192.0.2.1</span> / <span className="font-mono">.1</span> — {t("VLAN interfaces by IPv4 address (suffix match)")}</li>
          <li><span className="font-mono">2001:db8::1</span> / <span className="font-mono">:1</span> — {t("VLAN interfaces by IPv6 address (suffix match)")}</li>
          <li><span className="font-mono">aa:bb:cc:dd:ee:ff</span> / <span className="font-mono">aabbccddeeff</span> — {t("interfaces by discovered or configured MAC address")}</li>
          <li><span className="font-mono">@username</span> — {t("users by username")}</li>
          <li><span className="font-mono">user@example.com</span> — {t("users and contacts by email")}</li>
          <li><span className="font-mono">PPP-123</span> — {t("jump straight to a patch panel port")}</li>
          <li><span className="font-mono">xc: reference</span> — {t("patch panel ports by colo circuit / billing reference")}</li>
        </ul>
      </DialogContent>
    </Dialog>
  );
}

export function SearchPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const q = params.get("q") ?? "";
  const [val, setVal] = useState(q);
  useEffect(() => setVal(q), [q]);
  const { data, isLoading, isFetching } = useQuery<SearchResult>({ queryKey: ["search", q], queryFn: () => get<SearchResult>(`/api/v4/ui/search?q=${encodeURIComponent(q)}`), enabled: !!q });
  useEffect(() => { if (data?.redirect) navigate(data.redirect); }, [data?.redirect, navigate]);
  const r = data;
  const count = r ? (r.type === "email" ? r.users.length + r.contacts.length : r.type === "username" ? r.users.length : r.type === "ppp-xc" ? r.patch_panel_ports.length : r.customers.length) : 0;
  const interfacesFor = (custId: number) => (r?.interfaces ?? []).filter((i) => i.custid === custId);
  return (
    <>
      <PageHeader title={t("Search")} />
      <CardSection title={t("Search")}>
        <form className="flex flex-wrap items-center gap-2" onSubmit={(e) => { e.preventDefault(); navigate(`/search?q=${encodeURIComponent(val.trim())}`); }}>
          <Input value={val} onChange={(e) => setVal(e.target.value)} placeholder={t("Search for…")} aria-label={t("Search")} className="max-w-md bg-background" autoFocus />
          <Button type="submit" size="sm">{t("Search")}</Button>
          <HelpDialog />
        </form>
      </CardSection>
      {q && (
        <div className="mt-4">
          <CardSection title={`${count} ${count === 1 ? t("Result") : t("Results")}${r?.type && TYPE_TITLES[r.type] ? ` - ${t(TYPE_TITLES[r.type])}` : ""}`}>
            {isLoading || isFetching ? <EmptyState title={t("Loading…")} /> : !r || count === 0 ? <EmptyState title={t("No results")} /> : (
              <>
                {r.type === "email" && r.users.length > 0 && (
                  <div className="mb-4">
                    <div className="mb-2 text-sm font-medium">{t("Users")}</div>
                    <ul className="space-y-1">{r.users.map((u) => <li key={u.id}><Link className="font-medium hover:underline" to={`/admin/customers?u=${u.id}`}>{t("@{username}", { username: u.username })}</Link> <span className="text-muted-foreground">— {u.name} ({u.email}) · {u.customers}</span></li>)}</ul>
                  </div>
                )}
                {r.type === "username" && (
                  <ul className="space-y-1">{r.users.map((u) => <li key={u.id}><Link className="font-medium hover:underline" to={`/admin/customers?u=${u.id}`}>{t("@{username}", { username: u.username })}</Link> <span className="text-muted-foreground">— {u.name} ({u.email}) · {u.customers}</span></li>)}</ul>
                )}
                {r.type === "email" && r.contacts.length > 0 && (
                  <div>
                    <div className="mb-2 text-sm font-medium">{t("Contacts")}</div>
                    <ul className="space-y-1">{r.contacts.map((c) => <li key={c.id}>{c.name} <span className="text-muted-foreground">({c.email})</span> — {c.custid ? <Link className="hover:underline" to={`/admin/customers/${c.custid}`}>{c.customer}</Link> : c.customer}</li>)}</ul>
                  </div>
                )}
                {r.type === "ppp-xc" && (
                  <ul className="space-y-1">{r.patch_panel_ports.map((p) => <li key={p.id}><Link className="font-medium hover:underline" to={`/patch-panel-port/${p.id}`}>{p.panel} / {p.name}</Link> <span className="text-muted-foreground">— {p.description}{p.colo_circuit_ref ? ` · ${p.colo_circuit_ref}` : ""} · {p.customer || "—"}</span></li>)}</ul>
                )}
                {(r.type === "asn" || r.type === "asmacro" || r.type === "cust_wild" || r.type === "ipv4" || r.type === "ipv6" || r.type === "mac") && (
                  <div className="space-y-3">
                    {r.customers.map((c) => (
                      <div key={c.id} className="rounded-lg border p-4">
                        <div className="flex flex-wrap items-center gap-3">
                          <Link className="text-lg font-medium hover:underline" to={`/admin/customers/${c.id}`}>{c.name}</Link>
                          <StatusBadge tone="default">AS{c.autsys}</StatusBadge>
                          <span className="text-sm text-muted-foreground">{c.shortname}{c.abbreviated_name && c.abbreviated_name !== c.name ? ` · ${c.abbreviated_name}` : ""}{c.peeringmacro ? ` · ${c.peeringmacro}` : ""}</span>
                        </div>
                        {interfacesFor(c.id).length > 0 && (
                          <div className="mt-3 grid gap-3 md:grid-cols-2">
                            {interfacesFor(c.id).map((i) => (
                              <div key={`${i.vi_id}-${i.vli_id ?? i.mac}`} className="rounded-md bg-muted/50 p-3 text-sm">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span className="font-mono">{i.mac || (r.type === "ipv6" ? i.ipv6 : i.ipv4) || (i.ipv4 || i.ipv6)}</span>
                                  {i.vlan_number && <StatusBadge tone="secondary">VLAN {i.vlan_number}</StatusBadge>}
                                  {i.mac && <StatusBadge tone={i.source === "discovered" ? "outline" : "default"}>{t(i.source === "discovered" ? "Discovered" : "Configured")}</StatusBadge>}
                                  <Link className="ml-auto text-xs hover:underline" to={`/admin/interfaces/${i.vi_id}`}>{t("Virtual interface")}{i.vi_name ? ` ${i.vi_name}` : ` #${i.vi_id}`}</Link>
                                </div>
                                {i.ipv4 || i.ipv6 ? <div className="mt-1 font-mono text-xs text-muted-foreground">{i.ipv4}{i.ipv4 && i.ipv6 ? " · " : ""}{i.ipv6}</div> : null}
                              </div>
                            ))}
                          </div>
                        )}
                        <div className="mt-3 flex flex-wrap gap-2">
                          <Button size="sm" variant="outline" asChild><Link to={`/admin/customers/${c.id}`}>{t("Overview")}</Link></Button>
                          <Button size="sm" variant="outline" asChild><Link to={`/admin/customers/${c.id}?tab=ports`}>{t("Ports")}</Link></Button>
                          <Button size="sm" variant="outline" asChild><Link to={`/statistics?cust=${c.id}`}>{t("Statistics")}</Link></Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
          </CardSection>
        </div>
      )}
    </>
  );
}
