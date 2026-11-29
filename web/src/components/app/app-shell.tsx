import { Suspense, useEffect, useState } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
import {
  Building2, Users, Network, Router as RouterIcon, Cable, Layers, MapPin, Archive, Cpu,
  KeyRound, Activity, LogOut, ChevronRight, LayoutDashboard, PanelsTopLeft, Moon, Sun,
  Contact, Globe, BookOpen, UserCircle2, ChevronsUpDown, ArrowLeftRight, FolderOpen, FileText, Languages, Server, Terminal, History, ScrollText, Settings2, ShieldCheck, GitCompareArrows, Globe2, Image as ImageIcon, Bell, Filter, ShieldAlert, Map,
} from "lucide-react";
import { GlobalSearch } from "@/pages/search";
import { toast } from "sonner";
import {
  Sidebar, SidebarContent, SidebarGroup, SidebarGroupContent, SidebarHeader, SidebarMenu,
  SidebarMenuButton, SidebarMenuItem, SidebarFooter, SidebarRail, SidebarProvider, SidebarTrigger,
  SidebarInset, SidebarMenuSub, SidebarMenuSubButton, SidebarMenuSubItem,
} from "@/components/ui/sidebar";
import { Separator } from "@/components/ui/separator";
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage } from "@/components/ui/breadcrumb";
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { useSession, useIsSuper } from "@/context/session";
import { cn } from "@/lib/utils";
import { LANGS, t, useLang } from "@/i18n";

interface NavItem {
  to: string;
  label: string;
  icon?: React.ComponentType<{ className?: string }>;
  end?: boolean;
  children?: { to: string; label: string; admin?: boolean }[];
  admin?: boolean;
  /** custAdmin: customer admins (and superusers) only. */
  custAdmin?: boolean;
  disabled?: (cfg: NavConfig) => boolean;
  hidden?: boolean;
}

export interface NavConfig {
  disabled: Record<string, boolean>;
}

const NAV: NavItem[] = [
  { to: "/dashboard", label: t("Dashboard"), icon: LayoutDashboard, end: true },
  {
    to: "/admin/customers", label: t("Customers"), icon: Building2, admin: true,
    children: [
      { to: "/admin/customers", label: t("Members") },
      { to: "/admin/customers?associate=1", label: t("Associates") },
      { to: "/admin/interfaces", label: t("Interfaces") },
      { to: "/admin/core-bundles", label: t("Core bundles") },
      { to: "/admin/rs-filters", label: t("Route Server Filters") },
    ],
  },
  { to: "/admin/users", label: t("Users"), icon: Users, admin: true },
  { to: "/admin/routers", label: t("Routers"), icon: RouterIcon, admin: true,
    children: [
      { to: "/admin/routers", label: t("Routers") },
      { to: "/admin/routers/status", label: t("Router status") },
    ],
  },
  {
    to: "/admin/switches", label: t("Switches"), icon: Cable, admin: true,
    children: [
      { to: "/admin/switches", label: t("Switches") },
      { to: "/admin/switches/ports", label: t("Switch Ports") },
      { to: "/admin/physical-interfaces", label: t("Physical interfaces") },
      { to: "/admin/vlan-interfaces", label: t("VLAN interfaces") },
      { to: "/admin/sflow-receivers", label: t("sFlow receivers") },
      { to: "/admin/ip-addresses", label: t("IP Addresses") },
      { to: "/admin/layer2-addresses", label: t("Configured MACs") },
      { to: "/admin/mac-addresses", label: t("Learned MACs") },
    ],
  },
  { to: "/admin/vlans", label: t("VLANs"), icon: Layers, admin: true },
  { to: "/admin/locations", label: t("Facilities"), icon: MapPin, admin: true },
  { to: "/admin/cabinets", label: t("Racks"), icon: Archive, admin: true },
  { to: "/admin/vendors", label: t("Vendors"), icon: Cpu, admin: true },
  { to: "/admin/patch-panels", label: t("Patch Panels"), icon: PanelsTopLeft, admin: true, disabled: (c) => c.disabled["patch_panel"],
    children: [
      { to: "/admin/patch-panels", label: t("Panels") },
      { to: "/admin/patch-panels/ports", label: t("Ports") },
    ] },
  { to: "/admin/docstore", label: t("Documents"), icon: FolderOpen, admin: true, disabled: (c) => c.disabled["docstore"],
    children: [
      { to: "/admin/docstore", label: t("Public / shared") },
      { to: "/admin/docstorec", label: t("Per member") },
    ] },
  { to: "/admin/contacts", label: t("Contacts"), icon: Contact, admin: true },
  { to: "/admin/cust-kit", label: t("Colocated equipment"), icon: Server, admin: true, disabled: (c) => c.disabled["cust-kit"] },
  { to: "/admin/console-servers", label: t("Console servers"), icon: Terminal, admin: true, disabled: (c) => c.disabled["console-server-connection"],
    children: [
      { to: "/admin/console-servers", label: t("Servers") },
      { to: "/admin/console-server-connections", label: t("Console server connections") },
    ],
  },
  { to: "/admin/irrdb", label: t("IRRDB"), icon: BookOpen, admin: true,
    children: [
      { to: "/admin/irrdb", label: t("Summary") },
      { to: "/admin/irrdb-configs", label: t("IRRDB sources") },
    ],
  },
  { to: "/admin/login-history", label: t("Login History"), icon: History, admin: true },
  { to: "/admin/logs", label: t("Logs"), icon: ScrollText, admin: true, disabled: (c) => c.disabled["logs"] },
  { to: "/admin/settings", label: t("Settings"), icon: Settings2, admin: true, disabled: (c) => c.disabled["settings"] },
  { to: "/admin/validation", label: t("Validation"), icon: ShieldCheck, admin: true },
  { to: "/admin/utils/ixf-compare", label: t("IX-F Compare"), icon: GitCompareArrows, admin: true },
  { to: "/admin/ixp-registration", label: t("Register your IXP"), icon: Globe2, admin: true, hidden: true },
  { to: "/admin/logos", label: t("Member logos"), icon: ImageIcon, admin: true, hidden: true, disabled: (c) => c.disabled["logo"] },
  { to: "/admin/customer-note/unread", label: t("Unread notes"), icon: Bell, admin: true, hidden: true },
  { to: "/docstore", label: t("Documents"), icon: FileText, admin: true, hidden: true, disabled: (c) => c.disabled["docstore"] },
  { to: "/docstorec", label: t("Member documents"), icon: FileText, disabled: (c) => c.disabled["docstore_customer"] },
  { to: "/statistics", label: t("Statistics"), icon: Activity, disabled: (c) => c.disabled["statistics"],
    children: [
      { to: "/statistics", label: t("Overall") },
      { to: "/statistics/members", label: t("Member Statistics") },
      { to: "/statistics/p2p-table", label: t("P2P Table") },
      { to: "/admin/statistics/league-table", label: t("League Table"), admin: true },
      { to: "/admin/statistics/utilisation", label: t("Utilisation"), admin: true },
    ],
  },
  { to: "/peering-manager", label: t("Peering Manager"), icon: ArrowLeftRight, disabled: (c) => c.disabled["peering-manager"] },
  { to: "/rs-filtering", label: t("Route Server Filters"), icon: Filter, disabled: (c) => c.disabled["rs-filters"], custAdmin: true },
  { to: "/filtered-prefixes", label: t("Filtered prefixes"), icon: ShieldAlert, disabled: (c) => c.disabled["filtered-prefixes"] },
  { to: "/weathermap", label: t("Weathermap"), icon: Map, disabled: (c) => c.disabled["weathermap"] },
  { to: "/looking-glass", label: t("Looking Glass"), icon: Globe, disabled: (c) => c.disabled["lg"] },
  { to: "/profile", label: t("My Account"), icon: UserCircle2, end: true },
  { to: "/profile/api-keys", label: t("API Keys"), icon: KeyRound },
];

export function AppShell({ navConfig }: { navConfig: NavConfig }) {
  const { user, logout, switchCustomer } = useSession();
  const isSuper = useIsSuper();
  const location = useLocation();
  const items = NAV.filter((n) => !n.hidden).filter((n) => !n.admin || isSuper).filter((n) => !n.custAdmin || isSuper || (user?.privs ?? 0) >= 2).filter((n) => !(n.disabled && n.disabled(navConfig)));

  const title = (() => {
    const item = items.find((n) => (n.end ? location.pathname === n.to : location.pathname.startsWith(n.to.split("?")[0])));
    const sub = item?.children?.find((c) => location.pathname + location.search === c.to);
    return sub ? `${item?.label} / ${sub.label}` : item?.label ?? t("IXP Manager");
  })();

  return (
    <SidebarProvider>
      <AppSidebar items={items} />
      <SidebarInset>
        <header className="flex h-14 shrink-0 items-center gap-2 border-b bg-card px-4">
          <SidebarTrigger className="-ml-1" />
          <Separator orientation="vertical" className="mr-1 h-5" />
          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem className="hidden md:block">
                <BreadcrumbLink asChild><NavLink to="/dashboard">{t("Home")}</NavLink></BreadcrumbLink>
              </BreadcrumbItem>
              {title !== "Home" && (
                <>
                  <BreadcrumbItem className="hidden md:block"><ChevronRight className="h-4 w-4" /></BreadcrumbItem>
                  <BreadcrumbItem><BreadcrumbPage>{title}</BreadcrumbPage></BreadcrumbItem>
                </>
              )}
            </BreadcrumbList>
          </Breadcrumb>
          <div className="ml-auto flex items-center gap-2">
            <GlobalSearch />
            <ThemeToggle />
            <UserMenu user={user} onLogout={logout} onSwitch={switchCustomer} />
          </div>
        </header>
        <main className="flex-1 p-4 md:p-6">
          <Suspense fallback={null}>
            <Outlet />
          </Suspense>
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}

function AppSidebar({ items }: { items: NavItem[] }) {
  const { user } = useSession();
  const isSuper = useIsSuper();
  const location = useLocation();
  return (
    <Sidebar collapsible="icon" variant="inset">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" asChild>
              <a href="/dashboard" className="gap-2">
                <div className="flex aspect-square size-8 items-center justify-center rounded-sm bg-primary text-primary-foreground">
                  <Network className="size-4" />
                </div>
                <div className="grid flex-1 text-left text-sm leading-tight">
                  <span className="truncate font-semibold">{t("IXP Manager")}</span>
                  <span className="truncate text-xs text-muted-foreground">{user?.customer_shortname ?? ""}</span>
                </div>
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupContent>
            <SidebarMenu>
              {items.map((item) => {
                const active = item.end ? location.pathname === item.to : location.pathname.startsWith(item.to.split("?")[0]);
                const Icon = item.icon;
                if (!item.children) {
                  return (
                    <SidebarMenuItem key={item.to}>
                      <SidebarMenuButton asChild isActive={active} tooltip={item.label}>
                        <NavLink to={item.to} end={item.end}>
                          {Icon && <Icon />}<span>{item.label}</span>
                        </NavLink>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  );
                }
                return (
                  <SidebarMenuItem key={item.to}>
                    <SidebarMenuButton asChild isActive={active} tooltip={item.label}>
                      <NavLink to={item.to}>
                        {Icon && <Icon />}<span>{item.label}</span>
                      </NavLink>
                    </SidebarMenuButton>
                    {active && (
                      <SidebarMenuSub>
                        {item.children.filter((c) => !c.admin || isSuper).map((c) => (
                          <SidebarMenuSubItem key={c.to}>
                            <SidebarMenuSubButton asChild isActive={location.pathname + location.search === c.to}>
                              <NavLink to={c.to}>{c.label}</NavLink>
                            </SidebarMenuSubButton>
                          </SidebarMenuSubItem>
                        ))}
                      </SidebarMenuSub>
                    )}
                  </SidebarMenuItem>
                );
              })}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>
        <div className={cn("px-2 py-1 text-[10px] text-muted-foreground group-data-[collapsible=icon]:hidden")}>
          {t("v")}{__APP_VERSION__} {isSuper ? "" : ""}
        </div>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}

function UserMenu({ user, onLogout, onSwitch }: { user: ReturnType<typeof useSession>["user"]; onLogout: () => Promise<void>; onSwitch: (id: number) => Promise<void> }) {
  const navigate = useNavigate();
  const [lang, setLang] = useLang();
  const initials = (user?.name || user?.username || "?").split(/\s+/).map((p) => p[0]).slice(0, 2).join("").toUpperCase();
  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <button className="flex items-center gap-2 rounded-full outline-none ring-ring hover:bg-accent focus-visible:ring-2 data-[state=open]:bg-accent">
          <Avatar className="size-8"><AvatarFallback className="text-xs">{initials}</AvatarFallback></Avatar>
          <ChevronsUpDown className="size-3 text-muted-foreground" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuLabel>
          <div className="font-medium">{user?.name}</div>
          <div className="text-xs font-normal text-muted-foreground">{user?.username} · {user?.privs_text ? t(user.privs_text) : ""}</div>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem onClick={() => navigate("/profile")}><UserCircle2 />{t("Profile")}</DropdownMenuItem>
          <DropdownMenuItem onClick={() => navigate("/profile/api-keys")}><KeyRound />{t("API Keys")}</DropdownMenuItem>
          {((user?.privs ?? 0) >= 3) && <DropdownMenuItem onClick={() => navigate("/admin/customer-note/unread")}><Bell />{t("Unread notes")}</DropdownMenuItem>}
        </DropdownMenuGroup>
        {user && user.customers.length > 1 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>{t("Switch to")}</DropdownMenuLabel>
            <DropdownMenuGroup>
              {user.customers.map((c) => (
                <DropdownMenuItem key={c.id} disabled={c.current} onClick={() => onSwitch(c.id)}>
                  <Building2 />
                  <span className="truncate">{c.name}</span>
                  {c.current && <span className="ml-auto text-xs text-muted-foreground">{t("current")}</span>}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuLabel>{t("Language")}</DropdownMenuLabel>
        <DropdownMenuGroup>
          {LANGS.map((l) => (
            <DropdownMenuItem key={l.code} onClick={() => setLang(l.code)}>
              <Languages />
              <span>{l.label}</span>
              {lang === l.code && <span className="ml-auto text-xs text-muted-foreground">✓</span>}
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => onLogout().catch(() => toast.error(t("Logout failed")))}><LogOut />{t("Log out")}</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

declare const __APP_VERSION__: string;

/** Light/dark toggle (shadcn's class-based dark variant), persisted locally. */
export function ThemeToggle() {
  const [dark, setDark] = useState<boolean>(() => typeof document !== "undefined" && document.documentElement.classList.contains("dark"));
  useEffect(() => {
    const stored = localStorage.getItem("ixpm-theme");
    const prefersDark = stored ? stored === "dark" : window.matchMedia("(prefers-color-scheme: dark)").matches;
    setDark(prefersDark);
    document.documentElement.classList.toggle("dark", prefersDark);
  }, []);
  const toggle = () => {
    const next = !dark;
    setDark(next);
    document.documentElement.classList.toggle("dark", next);
    localStorage.setItem("ixpm-theme", next ? "dark" : "light");
  };
  return (
    <button type="button" onClick={toggle} aria-label={dark ? t("Switch to light mode") : t("Switch to dark mode")} className="rounded-md p-2 text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring">
      {dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
    </button>
  );
}
