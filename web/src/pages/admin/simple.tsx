import { useMemo, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { get } from "@/lib/api";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge, CardSection, DetailList } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Badge } from "@/components/ui/badge";
import { toast } from "sonner";
import { useSession } from "@/context/session";
import { formatBytes, formatMac, formatSpeed, formatDate, PI_STATUS, SWITCHPORT_TYPE } from "@/lib/format";
import { InterfaceCard } from "@/pages/dashboard";
import { t } from "@/i18n";
import { NewButton, RowActions, deleteEntity } from "@/components/app/entity-dialog";
import { SimpleEntityDialog } from "@/pages/admin/infra-forms";

// A generic keyed list page driven by a column spec. Each simple entity
// (locations, cabinets, vendors, …) is described declaratively.
export function SimpleListPage<T extends { id: number }>({ title, description, endpoint, columns, filterFields, entity, createLabel }: {
  title: string; description: string; endpoint: string; columns: ColumnDef<T, unknown>[]; filterFields: (row: T) => (string | number | null | undefined)[];
  /** Entity key for the generic create/edit dialog (e.g. "locations"). */
  entity?: string; createLabel?: string;
}) {
  const qc = useQueryClient();
  const [q, setQ] = useState("");
  const [dialog, setDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const { data, isLoading } = useQuery<T[]>({ queryKey: [endpoint], queryFn: () => get<T[]>(endpoint) });
  const rows = useMemo(() => (data ?? []).filter((r) => !q || filterFields(r).some((f) => f !== null && f !== undefined && String(f).toLowerCase().includes(q.toLowerCase()))), [data, q, filterFields])
  const refresh = () => qc.invalidateQueries({ queryKey: [endpoint] });
  const cols: ColumnDef<T, unknown>[] = entity
    ? [...columns, { id: "actions", header: "", enableSorting: false, cell: ({ row }: any) => (
        <RowActions
          onEdit={() => setDialog(row.original as Record<string, unknown>)}
          onDelete={async () => { if (await deleteEntity(`${endpoint}/${row.original.id}/delete`, title.toLowerCase().replace(/s$/, ""))) refresh(); }}
        />
      ) }]
    : columns;
  return (
    <>
      <PageHeader title={title} description={description} actions={entity ? <NewButton label={createLabel ?? t("New")} onClick={() => setDialog("new")} /> : undefined} />
      <DataTable columns={cols} data={rows} empty={<EmptyState title={isLoading ? t("Loading…") : t("No records")} />} toolbar={<SearchInput value={q} onChange={setQ} />} />
      {entity && <SimpleEntityDialog entity={entity} open={dialog !== null} row={dialog === "new" ? null : dialog} onClose={() => { setDialog(null); refresh(); }} />}
    </>
  );
}

export const LocationsPage = () => (
  <SimpleListPage
    title={t("Facilities")} description={t("Data centre locations where your equipment is hosted.")}
    endpoint="/api/v4/ui/locations"
    entity="locations" createLabel={t("New facility")}
    filterFields={(r: any) => [r.name, r.shortname, r.city, r.country, r.tag]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}{row.original.pdb_facility_id ? <Badge variant="outline" className="ml-2">{t("PeeringDB")}{row.original.pdb_facility_id}</Badge> : null}</span> },
      { accessorKey: "shortname", header: t("Short name") },
      { accessorKey: "tag", header: t("Tag") },
      { accessorKey: "city", header: t("City") },
      { accessorKey: "country", header: t("Country") },
      { accessorKey: "nocemail", header: t("NOC email") },
      { accessorKey: "nocphone", header: t("NOC phone") },
      { accessorKey: "address", header: t("Address"), cell: ({ getValue }: any) => <span className="text-muted-foreground">{getValue() as string}</span> },
    ]}
  />
);

export const CabinetsPage = () => (
  <SimpleListPage
    title={t("Racks")} description={t("Equipment racks (cabinets) within facilities.")}
    endpoint="/api/v4/ui/cabinets"
    entity="cabinets" createLabel={t("New rack")}
    filterFields={(r: any) => [r.name, r.colocation, r.Location?.name, r.type]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}</span> },
      { accessorKey: "colocation", header: t("Colocation") },
      { id: "location", header: t("Facility"), cell: ({ row }: any) => row.original.Location?.name ?? "—" },
      { accessorKey: "height", header: t("Height (U)") },
      { accessorKey: "type", header: t("Type") },
      { accessorKey: "u_counts_from", header: t("U count from"), cell: ({ getValue }: any) => (getValue() === 2 ? t("Bottom") : t("Top")) },
    ]}
  />
);

export const VendorsPage = () => (
  <SimpleListPage
    title={t("Vendors")} description={t("Equipment vendors.")}
    endpoint="/api/v4/ui/vendors"
    entity="vendors" createLabel={t("New vendor")}
    filterFields={(r: any) => [r.name, r.shortname, r.nagios_name, r.bundle_name]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}</span> },
      { accessorKey: "shortname", header: t("Short name") },
      { accessorKey: "nagios_name", header: t("Nagios name") },
      { accessorKey: "bundle_name", header: t("Bundle name") },
    ]}
  />
);

export const InfrastructuresPage = () => (
  <SimpleListPage
    title={t("Infrastructures")} description={t("Peering LAN infrastructures (an IXP may host several).")}
    endpoint="/api/v4/ui/infrastructures"
    entity="infrastructures" createLabel={t("New infrastructure")}
    filterFields={(r: any) => [r.name, r.shortname, r.country]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}{row.original.isPrimary ? <Badge variant="outline" className="ml-2">{t("primary")}</Badge> : null}{row.original.exclude_from_ixf_export ? <Badge variant="outline" className="ml-2">{t("not exported")}</Badge> : null}</span> },
      { accessorKey: "shortname", header: t("Short name") },
      { accessorKey: "ixf_ix_id", header: t("IX-F ID") },
      { accessorKey: "peeringdb_ix_id", header: t("PeeringDB ID") },
      { accessorKey: "country", header: t("Country") },
      { accessorKey: "notes", header: t("Notes"), cell: ({ getValue }: any) => <span className="text-muted-foreground">{getValue() as string}</span> },
    ]}
  />
);

export const IrrdbConfigsPage = () => (
  <SimpleListPage
    title={t("IRRDB sources")} description={t("IRR database sources used to resolve member AS-SETs.")}
    endpoint="/api/v4/ui/irrdb-configs"
    entity="irrdb-configs" createLabel={t("New IRRDB source")}

    filterFields={(r: any) => [r.host, r.source, r.notes]}
    columns={[
      { accessorKey: "source", header: t("Source"), cell: ({ row }: any) => <span className="font-medium">{row.original.source}</span> },
      { accessorKey: "host", header: t("Host"), cell: ({ getValue }: any) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "notes", header: t("Notes") },
    ]}
  />
);

export const CustomerTagsPage = () => (
  <SimpleListPage
    title={t("Customer tags")}
    description={t("Tags for grouping members (shown on the member list and details).")}
    endpoint="/api/v4/ui/customer-tags"
    entity="customer-tags" createLabel={t("New customer tag")}
    filterFields={(r: any) => [r.tag, r.display_as, r.description]}
    columns={[
      { accessorKey: "tag", header: t("Tag"), cell: ({ row }: any) => <span className="font-medium font-mono text-xs">{row.original.tag}</span> },
      { accessorKey: "display_as", header: t("Display as") },
      { accessorKey: "description", header: t("Description"), cell: ({ getValue }: any) => <span className="text-muted-foreground">{getValue() as string}</span> },
      { accessorKey: "internal_only", header: t("Internal"), cell: ({ row }: any) => <StatusBadge tone={row.original.internal_only ? "default" : "outline"}>{row.original.internal_only ? t("Yes") : t("No")}</StatusBadge> },
    ]}
  />
);

export const ContactGroupsPage = () => (
  <SimpleListPage
    title={t("Contact groups")} description={t("Role and group tags applicable to contacts.")}
    endpoint="/api/v4/ui/contact-groups"
    filterFields={(r: any) => [r.name, r.description, r.type]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}</span> },
      { accessorKey: "type", header: t("Type"), cell: ({ row }: any) => <Badge variant="outline">{row.original.type}</Badge> },
      { accessorKey: "description", header: t("Description") },
      { accessorKey: "active", header: t("Active"), cell: ({ row }: any) => (row.original.active ? <StatusBadge tone="success">{t("Yes")}</StatusBadge> : <StatusBadge tone="secondary">{t("No")}</StatusBadge>) },
    ]}
  />
);

export const NetworkInfoPage = () => (
  <SimpleListPage
    title={t("Network info")} description={t("Peering LAN prefixes advertised per VLAN/protocol.")}
    endpoint="/api/v4/ui/network-info"
    entity="network-info" createLabel={t("New network info")}
    filterFields={(r: any) => [r.network, r.vlan_name, String(r.masklen)]}
    columns={[
      { accessorKey: "vlan_name", header: t("VLAN"), cell: ({ row }: any) => <span className="font-medium">{row.original.vlan_name}</span> },
      { accessorKey: "protocol", header: t("Protocol"), cell: ({ row }: any) => `IPv${row.original.protocol}` },
      { accessorKey: "network", header: t("Prefix"), cell: ({ getValue }: any) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "masklen", header: t("Mask") },
      { accessorKey: "rs1address", header: t("Route server 1"), cell: ({ getValue }: any) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "rs2address", header: t("Route server 2"), cell: ({ getValue }: any) => <span className="font-mono text-xs">{getValue() as string}</span> },
      { accessorKey: "dnsfile", header: t("DNS file") },
    ]}
  />
);

// ---------------------------------------------------------------------------
// Interfaces (all customers) — a flat, filterable view.
// ---------------------------------------------------------------------------

export function InterfacesPage() {
  const [q, setQ] = useState("");
  const { data } = useQuery<any[]>({ queryKey: ["vis"], queryFn: () => get<any[]>("/api/v4/ui/virtual-interfaces") });
  const { data: customers } = useQuery<any[]>({ queryKey: ["customers", "list"], queryFn: () => get<any[]>("/api/v4/ui/customers") });
  const byId = useMemo(() => new Map((customers ?? []).map((c) => [c.id, c])), [customers]);
  const rows = useMemo(() => (data ?? []).filter((vi) => {
    if (!q) return true;
    const c = byId.get(vi.custid);
    return [vi.name, vi.description, c?.name, c?.shortname, String(c?.autsys), ...vi.PhysicalInterfaces.flatMap((p: any) => [p.Switcher?.name, p.SwitchPort?.ifName])].some((f) => f?.toLowerCase().includes(q.toLowerCase()));
  }), [data, q, byId]);
  return (
    <>
      <PageHeader title={t("Interfaces")} description={t("All virtual interfaces across members.")} />
      <SearchInput value={q} onChange={setQ} placeholder={t("Filter by member, ASN, switch or port…")} />
      <div className="mt-4 space-y-3">
        {rows.map((vi) => (
          <div key={vi.id} className="space-y-1">
            <div className="flex items-center gap-2 text-sm">
              <span className="font-medium">{byId.get(vi.custid)?.name ?? `Customer #${vi.custid}`}</span>
              <span className="text-muted-foreground">{t("AS")}{byId.get(vi.custid)?.autsys}</span>
            </div>
            <InterfaceCard vi={vi} />
          </div>
        ))}
        {rows.length === 0 && <EmptyState title={t("No interfaces")} />}
      </div>
    </>
  );
}

// ---------------------------------------------------------------------------
// Patch panels
// ---------------------------------------------------------------------------

export const PatchPanelsPage = () => (
  <SimpleListPage
    title={t("Patch Panels")} description={t("Cross-connect patch panels and port availability.")}
    endpoint="/api/v4/ui/patch-panels"
    filterFields={(r: any) => [r.name, r.colo_reference, r.cabinet_name, r.location_name]}
    columns={[
      { accessorKey: "name", header: t("Name"), cell: ({ row }: any) => <span className="font-medium">{row.original.name}{!row.original.active ? <Badge variant="secondary" className="ml-2">{t("inactive")}</Badge> : null}</span> },
      { accessorKey: "colo_reference", header: t("Colo ref") },
      { accessorKey: "cabinet_name", header: t("Rack") },
      { accessorKey: "location_name", header: t("Facility") },
      { accessorKey: "cable_type_text", header: t("Cable") },
      { accessorKey: "connector_type_text", header: t("Connector") },
      { accessorKey: "ports", header: t("Ports"), cell: ({ row }: any) => `${row.original.ports - row.original.available} used / ${row.original.ports}` },
      { accessorKey: "available", header: t("Available"), cell: ({ row }: any) => <StatusBadge tone={row.original.available ? "success" : "secondary"}>{row.original.available}</StatusBadge> },
    ]}
  />
);
