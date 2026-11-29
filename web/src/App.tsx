import { Navigate, Outlet, Route, Routes, useNavigate, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { ErrorBoundary } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { AppShell, type NavConfig } from "@/components/app/app-shell";
import { useSession } from "@/context/session";
import { get } from "@/lib/api";
import { LoginPage } from "@/pages/login";
import { DashboardPage } from "@/pages/dashboard";
import { CustomersPage } from "@/pages/admin/customers";
import { CustomerDetailPage } from "@/pages/admin/customer-detail";
import { RouterDetailPage } from "@/pages/admin/router-detail";
import { RoutersPage, SwitchesPage, VlansPage } from "@/pages/admin/lists";
import { UsersPage } from "@/pages/admin/users";
import { LocationsPage, CabinetsPage, VendorsPage, InfrastructuresPage, IrrdbConfigsPage, CustomerTagsPage, NetworkInfoPage } from "@/pages/admin/simple";
import { ConsoleServersPage, ConsoleServerDetailPage, ConsoleServerConnectionsPage, CustKitPage } from "@/pages/admin/facilities";
import { InterfacesPage, InterfaceEditorPage } from "@/pages/admin/interfaces";
import { CoreBundlesPage } from "@/pages/admin/core-bundles";
import { ContactsPage } from "@/pages/admin/contacts";
import { IPAddressesPage, Layer2AddressesPage, Layer2AddressVliPage, MacAddressesPage } from "@/pages/admin/ip-addresses";
import { ForgotPasswordPage, ForgotUsernamePage, ResetPasswordPage } from "@/pages/admin/password";
import { CustomerFormPage, CustomerBillingPage } from "@/pages/admin/customer-form";
import { PatchPanelsAdminPage, PatchPanelDetailPage, PatchPanelPortsPage, PatchPanelPortViewPage } from "@/pages/admin/patch-panels";
import { DocstorePage, DocstoreCustomerPage, AdminDocstorePage, AdminDocstoreCustomersPage, AdminDocstoreCustomerPage } from "@/pages/docstore";
import { StatisticsPage } from "@/pages/statistics";
import { SearchPage } from "@/pages/search";
import { LogsPage, LoginHistoryPage, LoginHistoryUserPage } from "@/pages/admin/logs";
import { SettingsPage } from "@/pages/admin/settings";
import { ValidationPage } from "@/pages/admin/validation";
import { IxfComparePage } from "@/pages/admin/ixf-compare";
import { PeeringManagerPage } from "@/pages/peering-manager";
import { useParams as useRouteParams } from "react-router-dom";
import { RsFilterCustomersPage, RsFilterListPage } from "@/pages/admin/rs-filters";
import { PhysicalInterfacesPage, VlanInterfacesPage, SflowReceiversPage, RouterStatusPage, LogosPage } from "@/pages/admin/lists2";
import { IxpRegistrationPage, ContentPage, FilteredPrefixesPage, WeathermapPage, UnreadNotesPage } from "@/pages/misc2";
import { IrrdbSummaryPage, IrrdbListPage } from "@/pages/admin/irrdb";
import { MembersStatsPage, MemberStatsPage, LeagueTablePage, UtilisationPage, P2pTablePage } from "@/pages/statistics-pages";
import { LookingGlassPage } from "@/pages/looking-glass";
import { ProfilePage, ApiKeysPage } from "@/pages/profile";
import { TwoFactorGate } from "@/pages/two-factor";

function Loading() {
  return <div className="flex min-h-svh items-center justify-center text-muted-foreground"><Loader2 className="size-6 animate-spin" /></div>;
}

/** Module config (frontend feature flags) consumed by the shell navigation. */
function useNavConfig(): { cfg: NavConfig; loading: boolean } {
  const { data, isLoading } = useQuery<{ disabled: Record<string, boolean> }>({ queryKey: ["config"], queryFn: () => get<{ disabled: Record<string, boolean> }>("/api/v4/ui/config") });
  return { cfg: { disabled: data?.disabled ?? {} }, loading: isLoading };
}

function Protected() {
  const { user, loading } = useSession();
  const { cfg, loading: cfgLoading } = useNavConfig();
  if (loading || cfgLoading) return <Loading />;
  if (!user) return <Navigate to="/login" replace />;
  if (user.two_factor_required) return <TwoFactorGate />;
  return <ErrorBoundary><AppShell navConfig={cfg} /></ErrorBoundary>;
}

/** Admin routes are superuser-only (mirrors assert.privilege:3). */
function Admin() {
  const { user } = useSession();
  if (!user?.is_superuser) {
    return (
      <div className="rounded-lg border p-6">
        <p className="font-medium">Insufficient permissions</p>
        <p className="mt-1 text-sm text-muted-foreground">This area is restricted to superusers.</p>
        <Button variant="outline" size="sm" className="mt-3" asChild><a href="/dashboard">Back to dashboard</a></Button>
      </div>
    );
  }
  return <Outlet />;
}

/** Legacy URL /admin/users/new/{cust}: open the user create wizard pre-selected on the customer. */
function UserWizardRedirect() {
  const { cust } = useRouteParams();
  return <Navigate to={`/admin/users?create=1&cust=${cust ?? ""}`} replace />;
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginGate />} />
      <Route path="/password/forgot" element={<ForgotPasswordPage />} />
      <Route path="/password/forgot-username" element={<ForgotUsernamePage />} />
      <Route path="/password/reset/:token" element={<ResetPasswordPage />} />
      <Route element={<Protected />}>
        <Route index element={<Navigate to="/dashboard" replace />} />
        <Route path="/dashboard" element={<DashboardPage />} />
        <Route element={<Admin />}>
        <Route path="/admin/customers" element={<CustomersPage />} />
        <Route path="/admin/customers/new" element={<CustomerFormPage />} />
        <Route path="/admin/customers/:id" element={<CustomerDetailPage />} />
        <Route path="/admin/customers/:id/edit" element={<CustomerFormPage />} />
        <Route path="/admin/customers/:id/billing" element={<CustomerBillingPage />} />
        <Route path="/admin/interfaces" element={<InterfacesPage />} />
        <Route path="/admin/interfaces/:id" element={<InterfaceEditorPage />} />
        <Route path="/admin/core-bundles" element={<CoreBundlesPage />} />
        <Route path="/admin/users" element={<UsersPage />} />
        <Route path="/admin/users/new" element={<UsersPage />} />
        <Route path="/admin/users/new/:cust" element={<UserWizardRedirect />} />
        <Route path="/admin/routers" element={<RoutersPage />} />
        <Route path="/admin/routers/:id" element={<RouterDetailPage />} />
        <Route path="/admin/switches" element={<SwitchesPage />} />
        <Route path="/admin/switches/ports" element={<SwitchesPage />} />
        <Route path="/admin/ip-addresses" element={<IPAddressesPage />} />
        <Route path="/admin/layer2-addresses" element={<Layer2AddressesPage />} />
        <Route path="/admin/layer2-addresses/vli/:vli" element={<Layer2AddressVliPage admin />} />
        <Route path="/admin/mac-addresses" element={<MacAddressesPage />} />
        <Route path="/admin/vlans" element={<VlansPage />} />
        <Route path="/admin/locations" element={<LocationsPage />} />
        <Route path="/admin/cabinets" element={<CabinetsPage />} />
        <Route path="/admin/vendors" element={<VendorsPage />} />
        <Route path="/admin/infrastructures" element={<InfrastructuresPage />} />
        <Route path="/admin/irrdb" element={<IrrdbSummaryPage />} />
        <Route path="/admin/irrdb-configs" element={<IrrdbConfigsPage />} />
        <Route path="/admin/irrdb/:cust/:type/:protocol" element={<IrrdbListPage />} />
        <Route path="/admin/statistics/league-table" element={<LeagueTablePage />} />
        <Route path="/admin/statistics/utilisation" element={<UtilisationPage />} />
        <Route path="/admin/patch-panels" element={<PatchPanelsAdminPage />} />
        <Route path="/admin/patch-panels/ports" element={<PatchPanelPortsPage />} />
        <Route path="/admin/patch-panels/:id" element={<PatchPanelDetailPage />} />
        <Route path="/admin/docstore" element={<AdminDocstorePage />} />
        <Route path="/admin/docstorec" element={<AdminDocstoreCustomersPage />} />
        <Route path="/admin/docstorec/:cust" element={<AdminDocstoreCustomerPage />} />
        <Route path="/admin/contacts" element={<ContactsPage />} />
        <Route path="/admin/customer-tags" element={<CustomerTagsPage />} />
        <Route path="/admin/network-info" element={<NetworkInfoPage />} />
        <Route path="/admin/console-servers" element={<ConsoleServersPage />} />
        <Route path="/admin/console-servers/:id" element={<ConsoleServerDetailPage />} />
        <Route path="/admin/console-server-connections" element={<ConsoleServerConnectionsPage />} />
        <Route path="/admin/cust-kit" element={<CustKitPage />} />
        </Route>
        <Route path="/docstore" element={<DocstorePage />} />
        <Route path="/docstorec" element={<DocstoreCustomerPage />} />
        <Route path="/patch-panel-port/:id" element={<PatchPanelPortViewPage />} />
        <Route path="/layer2-addresses/:vli" element={<Layer2AddressVliPage />} />
        <Route path="/statistics" element={<StatisticsPage />} />
        <Route path="/statistics/members" element={<MembersStatsPage />} />
        <Route path="/statistics/members/:id" element={<MemberStatsPage />} />
        <Route path="/statistics/p2p-table" element={<P2pTablePage />} />
        <Route path="/search" element={<SearchPage />} />
        <Route path="/peering-manager" element={<PeeringManagerPage />} />
        <Route path="/rs-filtering" element={<RsFilterListPage member />} />
        <Route path="/filtered-prefixes" element={<FilteredPrefixesPage />} />
        <Route path="/filtered-prefixes/:cust" element={<FilteredPrefixesPage />} />
        <Route path="/weathermap" element={<WeathermapPage />} />
        <Route path="/weathermap/:id" element={<WeathermapPage />} />
        <Route path="/public-content/:page" element={<ContentPage publicPage />} />
        <Route path="/content/:priv/:page" element={<ContentPage />} />
        <Route path="/admin/logs" element={<LogsPage />} />
        <Route path="/admin/settings" element={<SettingsPage />} />
        <Route path="/admin/validation" element={<ValidationPage />} />
        <Route path="/admin/utils/ixf-compare" element={<IxfComparePage />} />
        <Route path="/admin/ixp-registration" element={<IxpRegistrationPage />} />
        <Route path="/admin/logos" element={<LogosPage />} />
        <Route path="/admin/customer-note/unread" element={<UnreadNotesPage />} />
        <Route path="/admin/physical-interfaces" element={<PhysicalInterfacesPage />} />
        <Route path="/admin/vlan-interfaces" element={<VlanInterfacesPage />} />
        <Route path="/admin/sflow-receivers" element={<SflowReceiversPage />} />
        <Route path="/admin/routers/status" element={<RouterStatusPage />} />
        <Route path="/admin/rs-filters" element={<RsFilterCustomersPage />} />
        <Route path="/admin/rs-filters/:cust" element={<RsFilterListPage />} />
        <Route path="/admin/login-history" element={<LoginHistoryPage />} />
        <Route path="/admin/login-history/:id" element={<LoginHistoryUserPage />} />
        <Route path="/looking-glass" element={<LookingGlassPage />} />
        <Route path="/profile" element={<ProfilePage />} />
        <Route path="/profile/api-keys" element={<ApiKeysPage />} />
        <Route path="*" element={<Navigate to="/dashboard" replace />} />
      </Route>
    </Routes>
  );
}

function LoginGate() {
  const { user, loading } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  if (loading) return <Loading />;
  if (user && !user.two_factor_pending) {
    navigate(params.get("next") || "/dashboard", { replace: true });
    return null;
  }
  return <LoginPage />;
}
