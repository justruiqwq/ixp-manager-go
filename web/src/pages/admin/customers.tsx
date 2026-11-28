import { useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Plus } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { get } from "@/lib/api";
import type { CustomerListRow } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { PageHeader, DataTable, SearchInput, StatusBadge, EmptyState } from "@/components/app/page";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { CUST_STATUS } from "@/lib/format";
import { t } from "@/i18n";

export function CustomersPage() {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [q, setQ] = useState("");
  const [status, setStatus] = useState<string>(params.get("status") ?? "all");
  const type = params.get("associate") ? "2" : params.get("type") ?? "all";
  const { data, isLoading } = useQuery<CustomerListRow[]>({ queryKey: ["customers", "list"], queryFn: () => get<CustomerListRow[]>("/api/v4/ui/customers") });

  const rows = useMemo(() => {
    let out = data ?? [];
    if (type !== "all") out = out.filter((c) => String(c.type) === type);
    if (status !== "all") out = out.filter((c) => String(c.status) === status);
    if (q) {
      const lq = q.toLowerCase();
      out = out.filter((c) => [c.name, c.shortname, c.abbreviatedName, String(c.autsys)].some((f) => f?.toLowerCase().includes(lq)));
    }
    return out;
  }, [data, q, status, type]);

  const columns: ColumnDef<CustomerListRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => (
      <div>
        <Link to={`/admin/customers/${row.original.id}`} className="font-medium hover:underline">{row.original.name}</Link>
        {row.original.reseller_name && <div className="text-xs text-muted-foreground">{t("resold via")}{row.original.reseller_name}</div>}
      </div>
    ) },
    { accessorKey: "autsys", header: t("ASN"), cell: ({ getValue }) => <span className="font-mono text-xs">{t("AS")}{getValue() as number}</span> },
    { id: "type", header: t("Type"), accessorFn: (c) => c.type_text, cell: ({ row }) => <StatusBadge tone={row.original.type === 3 ? "secondary" : row.original.type === 2 ? "outline" : "default"}>{t(row.original.type_text ?? "")}</StatusBadge> },
    { id: "status", header: t("Status"), accessorFn: (c) => c.status_text, cell: ({ row }) => <StatusBadge tone={CUST_STATUS[row.original.status ?? 1]?.tone}>{t(row.original.status_text ?? "")}</StatusBadge> },
    { accessorKey: "shortname", header: t("Short name") },
    { accessorKey: "peeringpolicy", header: t("Peering policy"), cell: ({ getValue }) => <span>{t(((getValue() as string | null) ?? "—"))}</span> },
    { accessorKey: "virtual_interfaces", header: t("VIs") },
    { accessorKey: "vlan_interfaces", header: t("VLIs") },
    { accessorKey: "users", header: t("Users") },
    { id: "rs", header: t("RS client"), cell: ({ row }) => (row.original.rs_client ? <StatusBadge tone="success">{t("Yes")}</StatusBadge> : <span className="text-muted-foreground">{t("No")}</span>) },
    { id: "irrdb", header: t("IRRDB"), cell: ({ row }) => (row.original.irrdb_filtered ? <StatusBadge tone="default">{t("Filtered")}</StatusBadge> : <span className="text-muted-foreground">—</span>) },
    { accessorKey: "datejoin", header: t("Joined"), cell: ({ getValue }) => <span className="text-muted-foreground">{(getValue() as string | null)?.slice(0, 10) ?? "—"}</span> },
  ];

  return (
    <>
      <PageHeader
        title={type === "2" ? t("Associate members") : t("Customers")}
        description={t("Members of the exchange, their status and connectivity.")}
        actions={<Button size="sm" asChild><Link to="/admin/customers/new"><Plus />{t("New")}{type === "2" ? t("associate") : t("customer")}</Link></Button>}
      />
      <DataTable
        columns={columns}
        data={rows}
        onRowClick={(c) => navigate(`/admin/customers/${c.id}`)}
        empty={<EmptyState title={isLoading ? t("Loading…") : t("No customers match the current filters")} />}
        toolbar={
          <div className="flex flex-wrap items-center gap-2">
            <SearchInput value={q} onChange={setQ} placeholder={t("Filter by name, short name or ASN…")} />
            <ToggleGroup type="single" value={type} onValueChange={(v) => { if (v) { const next = new URLSearchParams(params); if (v === "2") next.set("associate", "1"); else next.delete("associate"); if (v !== "all") next.set("type", v); else next.delete("type"); setParams(next, { replace: true }); } }} variant="outline" size="sm">
              <ToggleGroupItem value="all">{t("All")}</ToggleGroupItem>
              <ToggleGroupItem value="1">{t("Full")}</ToggleGroupItem>
              <ToggleGroupItem value="2">{t("Associates")}</ToggleGroupItem>
              <ToggleGroupItem value="3">{t("Internal")}</ToggleGroupItem>
              <ToggleGroupItem value="4">{t("Pro-bono")}</ToggleGroupItem>
            </ToggleGroup>
            <Select value={status} onValueChange={setStatus}>
              <SelectTrigger className="h-8 w-40"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t("Any status")}</SelectItem>
                {Object.entries(CUST_STATUS).map(([k, v]) => <SelectItem key={k} value={k}>{t(v.label)}</SelectItem>)}
              </SelectContent>
            </Select>
          </div>
        }
      />
    </>
  );
}
