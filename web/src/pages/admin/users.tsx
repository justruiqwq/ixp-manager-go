import { useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { ColumnDef } from "@tanstack/react-table";
import { KeyRound, Mail, Pencil, Plus, Trash2, UserPlus } from "lucide-react";
import { toast } from "sonner";
import { get, post, api } from "@/lib/api";
import { t } from "@/i18n";
import { useSession } from "@/context/session";
import { PageHeader, DataTable, SearchInput, EmptyState, StatusBadge, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";
import { EntityDialog, NewButton, RowActions, deleteEntity, f, type EntityField, type EntityValues } from "@/components/app/entity-dialog";
import type { UserListRow } from "@/lib/types";
import { PRIVS_SHORT } from "@/lib/format";

// Users (upstream admin/user/*): list, create (email check → form), edit,
// delete, resend welcome email, disable 2FA, and add / remove users to /
// from a customer (CustomerToUserController).

interface UserFormOpts { customers: { id: number; name: string }[]; privileges: Record<string, string> }

function useUserFormOpts() {
  return useQuery<UserFormOpts>({ queryKey: ["user-form"], queryFn: () => get<UserFormOpts>("/api/v4/ui/users/form") });
}

const NONE = "__none__";

/** Create-user dialog with the upstream "check email" step. */
export function UserCreateDialog({ open, onClose, custId }: { open: boolean; onClose: () => void; custId?: number }) {
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-2xl max-h-[90vh] overflow-y-auto">
        <DialogHeader><DialogTitle>{t("New user")}</DialogTitle><DialogDescription>{t("A welcome email with a password reset link is sent to the user.")}</DialogDescription></DialogHeader>
        {open && <UserCreateForm onClose={onClose} custId={custId} />}
      </DialogContent>
    </Dialog>
  );
}

function UserCreateForm({ onClose, custId }: { onClose: () => void; custId?: number }) {
  const qc = useQueryClient();
  const opts = useUserFormOpts();
  const [step, setStep] = useState<"email" | "form">("email");
  const [email, setEmail] = useState("");
  const [existing, setExisting] = useState<null | { id: number; username: string; name: string; customers: { id: number; name: string; privs: number }[] }>(null);
  const [values, setValues] = useState<EntityValues>({ custid: custId ? String(custId) : "", privs: "1", enabled: true });
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  const check = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await post<{ exists: boolean; user?: typeof existing }>("/api/v4/ui/users/check-email", { email });
      if (r.exists) setExisting(r.user ?? null);
      setValues((p) => ({ ...p, email }));
      setStep("form");
    } catch (err) {
      setErrors(errorBody(err));
    } finally { setBusy(false); }
  };
  const fields: EntityField[] = [
    f("email", "Email", { required: true, type: "email" }),
    f("username", "Username", { required: true, help: t("3-255 characters: a-z, 0-9, -, _, .") }),
    f("name", "Name", { required: true, maxLength: 255 }),
    f("custid", "Customer", { type: "select", required: true, options: (opts.data?.customers ?? []).map((c) => ({ value: String(c.id), label: c.name })) }),
    f("privs", "Privilege", { type: "select", required: true, options: Object.entries(opts.data?.privileges ?? {}).map(([v, l]) => ({ value: v, label: l })) }),
    f("authorisedMobile", "Authorised mobile", { maxLength: 25, help: t("Used for 2FA recovery.") }),
    f("enabled", "Enabled", { type: "checkbox" }),
  ];
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      const body = { ...values, email, custid: Number(values.custid) || 0, privs: Number(values.privs) || 0 };
      const r = await post<{ id: number; message: string; warning?: string }>("/api/v4/ui/users", body);
      toast.success(t(r.message ?? "User created."));
      if (r.warning) toast.warning(t(r.warning));
      qc.invalidateQueries({ queryKey: ["users"] });
      qc.invalidateQueries({ queryKey: ["customer"] });
      onClose();
    } catch (err) {
      setErrors(errorBody(err));
      toast.error((err as Error).message || t("Validation failed"));
    } finally { setBusy(false); }
  };
  return (
    <>
      {step === "email" ? (
        <form onSubmit={check} className="space-y-4">
          <FieldErrors errors={errors} />
          <div className="space-y-1.5"><Label htmlFor="uc-email">{t("Email")} <span className="text-destructive">*</span></Label><Input id="uc-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus /></div>
          <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Continue")}</Button></DialogFooter>
        </form>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          {existing && (
            <CardSection title={t("A user with this email already exists")}>
              <p className="text-sm">{existing.name} <span className="font-mono text-xs">({existing.username})</span> — {existing.customers.map((c) => c.name).join(", ") || t("No customer")}</p>
              <p className="mt-1 text-xs text-muted-foreground">{t("You can continue to create a second account with the same email address, or cancel and add the existing user to a customer instead.")}</p>
            </CardSection>
          )}
          <FieldErrors errors={errors} />
          <div className="grid gap-4 sm:grid-cols-2">
            {fields.map((fld) => {
              const id = `uc-${fld.name}`;
              if (fld.type === "checkbox") return <div key={fld.name} className="flex items-center gap-2 pt-6"><Checkbox id={id} checked={Boolean(values[fld.name])} onCheckedChange={(v) => setValues((p) => ({ ...p, [fld.name]: !!v }))} /><Label htmlFor={id} className="font-normal">{t(fld.label)}</Label></div>;
              if (fld.type === "select") return (
                <div key={fld.name} className="space-y-1.5"><Label htmlFor={id}>{t(fld.label)}{fld.required && <span className="text-destructive"> *</span>}</Label>
                  <Select value={String(values[fld.name] ?? "") || NONE} onValueChange={(v) => setValues((p) => ({ ...p, [fld.name]: v === NONE ? "" : v }))}><SelectTrigger id={id} aria-label={t(fld.label)} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>{fld.options?.map((o) => <SelectItem key={o.value} value={o.value}>{t(o.label)}</SelectItem>)}</SelectContent></Select>
                </div>);
              return <div key={fld.name} className="space-y-1.5"><Label htmlFor={id}>{t(fld.label)}{fld.required && <span className="text-destructive"> *</span>}</Label><Input id={id} type={fld.type === "email" ? "email" : "text"} value={String(values[fld.name] ?? "")} onChange={(e) => setValues((p) => ({ ...p, [fld.name]: e.target.value }))} maxLength={fld.maxLength} required={fld.required} />{fld.help && <p className="text-xs text-muted-foreground">{fld.help}</p>}</div>;
            })}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button>
            <Button type="button" variant="outline" size="sm" onClick={() => setStep("email")}>{t("Back")}</Button>
            <Button type="submit" size="sm" disabled={busy}>{busy ? t("Saving…") : t("Create")}</Button>
          </DialogFooter>
        </form>
      )}
    </>
  );
}

/** Edit-user dialog (superuser fields). */
export function UserEditDialog({ open, onClose, user }: { open: boolean; onClose: () => void; user: { id: number; name: string; username: string; email: string; authorisedMobile?: string | null; disabled?: boolean } | null }) {
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Edit user {name}", { name: user?.username ?? "" })}</DialogTitle></DialogHeader>
        {open && user && <UserEditForm user={user} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  );
}

function UserEditForm({ user, onClose }: { user: { id: number; name: string; username: string; email: string; authorisedMobile?: string | null; disabled?: boolean }; onClose: () => void }) {
  const qc = useQueryClient();
  const [values, setValues] = useState<EntityValues>({ name: user.name ?? "", username: user.username ?? "", email: user.email ?? "", authorisedMobile: user.authorisedMobile ?? "", enabled: !user.disabled });
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      await post(`/api/v4/ui/users/${user.id}`, values);
      toast.success(t("User updated"));
      qc.invalidateQueries({ queryKey: ["users"] });
      qc.invalidateQueries({ queryKey: ["customer"] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const set = (k: string, v: string | boolean) => setValues((p) => ({ ...p, [k]: v }));
  return (
        <form onSubmit={submit} className="space-y-4">
          <FieldErrors errors={errors} />
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5"><Label htmlFor="ue-name">{t("Name")} *</Label><Input id="ue-name" value={String(values.name ?? "")} onChange={(e) => set("name", e.target.value)} required /></div>
            <div className="space-y-1.5"><Label htmlFor="ue-username">{t("Username")} *</Label><Input id="ue-username" className="font-mono" value={String(values.username ?? "")} onChange={(e) => set("username", e.target.value.toLowerCase())} required /></div>
            <div className="space-y-1.5 sm:col-span-2"><Label htmlFor="ue-email">{t("Email")} *</Label><Input id="ue-email" type="email" value={String(values.email ?? "")} onChange={(e) => set("email", e.target.value)} required /></div>
            <div className="space-y-1.5"><Label htmlFor="ue-mobile">{t("Authorised mobile")}</Label><Input id="ue-mobile" maxLength={25} value={String(values.authorisedMobile ?? "")} onChange={(e) => set("authorisedMobile", e.target.value)} /></div>
            <div className="flex items-center gap-2 pt-6"><Checkbox id="ue-enabled" checked={Boolean(values.enabled)} onCheckedChange={(v) => set("enabled", !!v)} /><Label htmlFor="ue-enabled" className="font-normal">{t("Enabled")}</Label></div>
          </div>
          <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy}>{t("Save")}</Button></DialogFooter>
        </form>
  );
}

/** Add an existing user to a customer (CustomerToUserController@store). */
export function UserAddToCustomerDialog(props: { open: boolean; onClose: () => void; custId?: number; userId?: number }) {
  const { open, onClose } = props;
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader><DialogTitle>{t("Add user to customer")}</DialogTitle></DialogHeader>
        {open && <UserAddToCustomerForm {...props} />}
      </DialogContent>
    </Dialog>
  );
}

function UserAddToCustomerForm({ onClose, custId, userId: presetUserId }: { onClose: () => void; custId?: number; userId?: number }) {
  const qc = useQueryClient();
  const { user: me } = useSession();
  const opts = useUserFormOpts();
  const [q, setQ] = useState("");
  const [userId, setUserId] = useState<string>(presetUserId ? String(presetUserId) : "");
  const [cust, setCust] = useState<string>(custId ? String(custId) : "");
  const [privs, setPrivs] = useState("1");
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  const users = useQuery<UserListRow[]>({ queryKey: ["users", "search", q], queryFn: () => get<UserListRow[]>("/api/v4/ui/users", { q }), enabled: q.length > 1 });
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErrors(undefined);
    try {
      const r = await post<{ message: string }>("/api/v4/ui/customer-to-users", { user_id: Number(userId) || 0, customer_id: Number(cust) || 0, privs: Number(privs) || 0 });
      toast.success(t(r.message ?? "User added to customer."));
      qc.invalidateQueries({ queryKey: ["users"] });
      qc.invalidateQueries({ queryKey: ["customer"] });
      onClose();
    } catch (err) { setErrors(errorBody(err)); toast.error((err as Error).message || t("Validation failed")); } finally { setBusy(false); }
  };
  const list = users.data ?? [];
  return (
        <form onSubmit={submit} className="space-y-4">
          <FieldErrors errors={errors} />
          <div className="space-y-1.5"><Label htmlFor="uc-user">{t("User")} *</Label>
            <Input id="uc-user" list="uc-users" placeholder={t("Type at least 2 characters of name, username or email…")} value={q} onChange={(e) => { const v = e.target.value; setQ(v); const hit = list.find((u) => String(u.id) === v.trim()); setUserId(hit ? String(hit.id) : /^\d+$/.test(v.trim()) ? v.trim() : ""); }} required autoFocus />
            <datalist id="uc-users">{list.map((u) => <option key={u.id} value={String(u.id)}>{u.name} · {u.username} · {u.email}</option>)}</datalist>
            <p className="text-xs text-muted-foreground">{userId ? t("Selected user ID {id}", { id: userId }) : t("Pick a suggestion (its ID fills the field) or enter a user ID.")}</p>
          </div>
          {!custId && me?.is_superuser && (
            <div className="space-y-1.5"><Label htmlFor="uc-cust">{t("Customer")} *</Label>
              <Select value={cust || NONE} onValueChange={(v) => setCust(v === NONE ? "" : v)}><SelectTrigger id="uc-cust" aria-label={t("Customer")} className="bg-background"><SelectValue /></SelectTrigger><SelectContent>{(opts.data?.customers ?? []).map((c) => <SelectItem key={c.id} value={String(c.id)}>{c.name}</SelectItem>)}</SelectContent></Select>
            </div>
          )}
          <div className="space-y-1.5"><Label htmlFor="uc-privs">{t("Privilege")} *</Label>
            <Select value={privs} onValueChange={setPrivs}><SelectTrigger id="uc-privs" aria-label={t("Privilege")} className="bg-background w-64"><SelectValue /></SelectTrigger><SelectContent>{Object.entries(opts.data?.privileges ?? {}).map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent></Select>
          </div>
          <DialogFooter><Button type="button" variant="outline" size="sm" onClick={onClose}>{t("Cancel")}</Button><Button type="submit" size="sm" disabled={busy || !userId || !cust}>{t("Add")}</Button></DialogFooter>
        </form>
  );
}

export function UsersPage() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [params] = useSearchParams();
  const custFilter = params.get("customer");
  const { data: cfg } = useQuery<{ disabled: Record<string, boolean>; two_factor_enabled?: boolean }>({ queryKey: ["config"], queryFn: () => get("/api/v4/ui/config") });
  const [q, setQ] = useState("");
  // /admin/users/new?cust=<id> opens the create wizard straight away (upstream user@create-wizard/{cust}).
  const [create, setCreate] = useState(params.get("create") === "1" || window.location.pathname.endsWith("/new"));
  const [editing, setEditing] = useState<UserListRow | null>(null);
  const [add, setAdd] = useState(false);
  const { data } = useQuery<UserListRow[]>({ queryKey: ["users"], queryFn: () => get<UserListRow[]>("/api/v4/ui/users") });
  const rows = useMemo(() => (data ?? []).filter((u) => !q || [u.username, u.email, u.name, u.customers].some((f) => f?.toLowerCase().includes(q.toLowerCase()))), [data, q]);
  const refresh = () => { qc.invalidateQueries({ queryKey: ["users"] }); qc.invalidateQueries({ queryKey: ["customer"] }); };
  const action = async (u: UserListRow, what: "resend-welcome" | "2fa/delete") => {
    try { const r = await post<{ message: string }>(`/api/v4/ui/users/${u.id}/${what}`); toast.success(t(r.message)); refresh(); } catch (e) { toast.error((e as Error).message); }
  };
  const columns: ColumnDef<UserListRow, unknown>[] = [
    { accessorKey: "name", header: t("Name"), cell: ({ row }) => <span className="font-medium">{row.original.name}{row.original.disabled ? <span className="ml-2 text-xs text-destructive">{t("disabled")}</span> : null}</span> },
    { accessorKey: "username", header: t("Username"), cell: ({ row }) => <span className="font-mono text-xs">{row.original.username}</span> },
    { accessorKey: "email", header: t("Email") },
    { accessorKey: "customers", header: t("Customers"), cell: ({ getValue }) => <span className="text-sm text-muted-foreground">{(getValue() as string).split("\n").join(", ")}</span> },
    { accessorKey: "privs", header: t("Privs"), cell: ({ getValue }) => {
      const map: Record<string, number> = { CU: 1, CA: 2, SU: 3 };
      return <span className="flex gap-1">{(getValue() as string).split("\n").map((p, i) => <StatusBadge key={i} tone={p === "SU" ? "destructive" : p === "CA" ? "default" : "secondary"}>{PRIVS_SHORT[map[p] ?? 0]}</StatusBadge>)}</span>;
    } },
    { id: "actions", header: "", enableSorting: false, cell: ({ row }) => (
      <span className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
        <Button variant="ghost" size="icon-sm" title={t("Resend welcome email")} onClick={() => action(row.original, "resend-welcome")}><Mail /></Button>
        <Button variant="ghost" size="icon-sm" title={t("Disable two-factor authentication")} onClick={() => action(row.original, "2fa/delete")}><KeyRound /></Button>
        <RowActions onEdit={() => setEditing(row.original)} onDelete={async () => { if (await deleteEntity(`/api/v4/ui/users/${row.original.id}/delete`, t("user"))) refresh(); }} />
      </span>
    ) },
  ];
  return (
    <>
      <PageHeader title={t("Users")} description={t("User accounts and their privileges.")} actions={<>
        <Button variant="outline" size="sm" onClick={() => setAdd(true)}><UserPlus />{t("Add user to customer")}</Button>
        <NewButton label={t("New user")} onClick={() => setCreate(true)} />
      </>} />
      <DataTable columns={columns} data={rows} empty={<EmptyState title={t("No users")} />} toolbar={<SearchInput value={q} onChange={setQ} placeholder={t("Filter by name, username, email or customer…")} />} />
      <UserCreateDialog open={create} onClose={() => setCreate(false)} custId={custFilter ? Number(custFilter) : params.get("cust") ? Number(params.get("cust")) : undefined} />
      <UserEditDialog open={!!editing} user={editing} onClose={() => setEditing(null)} />
      <UserAddToCustomerDialog open={add} onClose={() => setAdd(false)} custId={custFilter ? Number(custFilter) : undefined} />
    </>
  );
}

export { UserAddToCustomerDialog as AddUserDialog };
