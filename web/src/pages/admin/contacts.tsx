import { useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { get } from "@/lib/api";
import { t } from "@/i18n";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge } from "@/components/app/page";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { NewButton, RowActions, deleteEntity } from "@/components/app/entity-dialog";
import { f, type EntityField, type EntityValues } from "@/components/app/entity-dialog";
import { api } from "@/lib/api";
import { toast } from "sonner";
import { EntityDialog } from "@/components/app/entity-dialog";
import { SimpleEntityDialog } from "@/pages/admin/infra-forms";

// Contacts and contact groups (upstream admin/contact/* and admin/contact-group/*).

interface ContactGroup { id: number; name: string; description: string; type: string; active: boolean; limited_to: number }
interface ContactRow { id: number; custid: number | null; name: string; email: string | null; phone: string | null; mobile: string | null; position: string | null; notes: string | null; customer_name: string; groups: ContactGroup[] }

function ContactDialog({ open, onClose, contact, groups }: { open: boolean; onClose: () => void; contact: ContactRow | null; groups: ContactGroup[] }) {
  const qc = useQueryClient();
  const [selected, setSelected] = useState<number[]>([]);
  useEffect(() => { if (open) setSelected(contact ? contact.groups.map((g) => g.id) : []); }, [open, contact]);
  const fields: EntityField[] = [
    f("custid", "Customer", { type: "select", required: true, optionsEndpoint: "/api/v4/ui/customers", optionLabel: (o) => String(o.formatted_name ?? o.name ?? "") }),
    f("name", "Name", { required: true, maxLength: 255 }),
    f("position", "Position", { maxLength: 255 }),
    f("email", "Email", { maxLength: 255 }),
    f("phone", "Phone", { maxLength: 25 }),
    f("mobile", "Mobile", { maxLength: 25 }),
    f("notes", "Notes", { type: "textarea", wide: true }),
  ];
  const submit = async (v: EntityValues) => {
    const body = { ...v, custid: Number(v.custid) || 0, groups: selected };
    const r = await api<{ message: string }>("/api/v4/ui/contacts" + (contact ? `/${contact.id}` : ""), { method: "POST", body });
    toast.success(t(r.message ?? "Saved"));
    qc.invalidateQueries({ queryKey: ["contacts"] });
    qc.invalidateQueries({ queryKey: ["customer"] });
  };
  return (
    <EntityDialog
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={contact ? t("Edit contact {name}", { name: contact.name }) : t("New contact")}
      fields={fields}
      initial={contact ? (contact as unknown as Record<string, unknown>) : {}}
      onSubmit={submit}
      submitLabel={contact ? t("Save") : t("Create")}
      afterFields={
        <div className="space-y-1.5 sm:col-span-2">
          <Label>{t("Contact groups")}</Label>
          <div className="grid gap-2 sm:grid-cols-3">
            {groups.map((g) => (
              <label key={g.id} className="flex items-center gap-2 text-sm font-normal">
                <Checkbox checked={selected.includes(g.id)} onCheckedChange={(v) => setSelected((p) => (v ? [...p, g.id] : p.filter((x) => x !== g.id)))} />
                {g.name} <span className="text-xs text-muted-foreground">({g.type})</span>
              </label>
            ))}
          </div>
        </div>
      }
    />
  );
}

export function ContactsPage() {
  const qc = useQueryClient();
  const [tab, setTab] = useState("contacts");
  const [q, setQ] = useState("");
  const [dialog, setDialog] = useState<ContactRow | "new" | null>(null);
  const [groupDialog, setGroupDialog] = useState<Record<string, unknown> | "new" | null>(null);
  const { data } = useQuery<ContactRow[]>({ queryKey: ["contacts"], queryFn: () => get<ContactRow[]>("/api/v4/ui/contacts") });
  const { data: groups } = useQuery<ContactGroup[]>({ queryKey: ["/api/v4/ui/contact-groups"], queryFn: () => get<ContactGroup[]>("/api/v4/ui/contact-groups") });
  const rows = useMemo(() => (data ?? []).filter((c) => !q || [c.name, c.email ?? "", c.position ?? "", c.customer_name].some((x) => x.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const refresh = () => { qc.invalidateQueries({ queryKey: ["contacts"] }); qc.invalidateQueries({ queryKey: ["/api/v4/ui/contact-groups"] }); };
  const columns: ColumnDef<ContactRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}{row.original.position ? <span className="ml-2 text-xs text-muted-foreground">{row.original.position}</span> : null}</span> },
    { accessorKey: "email", header: t("Email"), cell: ({ getValue }) => <a className="hover:underline" href={`mailto:${getValue() as string}`}>{getValue() as string}</a> },
    { accessorKey: "phone", header: t("Phone") },
    { accessorKey: "mobile", header: t("Mobile") },
    { accessorKey: "groups", header: t("Groups"), cell: ({ row }) => <span className="flex flex-wrap gap-1">{row.original.groups.map((g) => <Badge key={g.id} variant={g.type === "ROLE" ? "default" : "outline"}>{g.name}</Badge>)}</span> },
    { accessorKey: "customer_name", header: t("Customer") },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onEdit={() => setDialog(row.original)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/contacts/${row.original.id}/delete`, t("contact"))) refresh(); }} /> },
  ];
  const groupRows = (groups ?? []).filter((g) => g.active);
  const groupCols: ColumnDef<ContactGroup, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}</span> },
    { accessorKey: "description", header: t("Description") },
    { accessorKey: "type", header: t("Type") },
    { accessorKey: "limited_to", header: t("Limited to"), cell: ({ row }) => (row.original.limited_to ? t("{n} contacts", { n: row.original.limited_to }) : "—") },
    { accessorKey: "active", header: t("Active"), cell: ({ row }) => <StatusBadge tone={row.original.active ? "success" : "secondary"}>{row.original.active ? t("Yes") : t("No")}</StatusBadge> },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }) => <RowActions onEdit={() => setGroupDialog(row.original as unknown as Record<string, unknown>)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/contact-groups/${row.original.id}/delete`, t("contact group"))) refresh(); }} /> },
  ];
  return (
    <>
      <PageHeader title={t("Contacts")} description={t("Member contacts and the groups (roles) they belong to.")} actions={tab === "contacts" ? <NewButton label={t("New contact")} onClick={() => setDialog("new")} /> : <NewButton label={t("New contact group")} onClick={() => setGroupDialog("new")} />} />
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList><TabsTrigger value="contacts">{t("Contacts")}</TabsTrigger><TabsTrigger value="groups">{t("Contact groups")}</TabsTrigger></TabsList>
        <TabsContent value="contacts" className="mt-4">
          <DataTable columns={columns} data={rows} empty={<EmptyState title={t("No contacts.")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by name, email, position or customer…")} />} />
        </TabsContent>
        <TabsContent value="groups" className="mt-4">
          <DataTable columns={groupCols} data={groupRows} empty={<EmptyState title={t("No contact groups")} />} />
        </TabsContent>
      </Tabs>
      <ContactDialog key={dialog === "new" ? "new" : String((dialog as ContactRow | null)?.id ?? "")} open={dialog !== null} contact={dialog === "new" ? null : dialog} groups={groups ?? []} onClose={() => setDialog(null)} />
      <SimpleEntityDialog entity="contact-groups" open={groupDialog !== null} row={groupDialog === "new" ? null : groupDialog} onClose={() => { setGroupDialog(null); refresh(); }} />
    </>
  );
}
