import { cloneElement, isValidElement, useEffect, useId, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Save } from "lucide-react";
import { toast } from "sonner";
import { get, post } from "@/lib/api";
import { PageHeader, CardSection } from "@/components/app/page";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { formatDate } from "@/lib/format";
import { t } from "@/i18n";

// Option sources served by GET /api/v4/ui/customers/form.
interface FormOptions {
  types: Record<string, string>;
  statuses: Record<string, string>;
  md5_list: string[];
  nochours: string[];
  peering_policies: string[];
  irrdbs: { id: number; source: string; host: string }[];
  resellers: { id: number; name: string }[];
  reseller_mode: boolean;
  countries: string[];
  country_codes: Record<string, string>;
  billing_frequencies: Record<string, string>;
  invoice_methods: Record<string, string>;
  jurisdictions: string[];
}

const NONE = "__none__";
const isNone = (v: string) => v === NONE || v === "";

/** Field wrapper: associates the label with a single input/textarea child
 * (id + aria-labelledby) so the control has an accessible name. */
export function Field({ label, children, className, hint, required }: { label: string; children: ReactNode; className?: string; hint?: ReactNode; required?: boolean }) {
  const id = useId();
  const plain = isValidElement(children) && children.type !== Select;
  const control = plain ? cloneElement(children as React.ReactElement<Record<string, unknown>>, { id: `${id}-input`, "aria-labelledby": `${id}-label` }) : children;
  return (
    <div className={className ?? "space-y-1.5"}>
      <Label id={`${id}-label`} htmlFor={plain ? `${id}-input` : undefined} className="text-xs font-medium text-muted-foreground">{label}{required && <span className="text-destructive"> *</span>}</Label>
      {control}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}

/** Render Laravel-style validation errors. */
export function FieldErrors({ errors }: { errors: Record<string, string[]> | undefined }) {
  if (!errors || Object.keys(errors).length === 0) return null;
  return (
    <div className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive">
      <p className="font-medium">{t("The given data was invalid.")}</p>
      <ul className="mt-1 list-disc space-y-0.5 pl-5">
        {Object.entries(errors).map(([k, msgs]) => msgs.map((m, i) => <li key={`${k}-${i}`}>{m}</li>))}
      </ul>
    </div>
  );
}

export function errorBody(e: unknown): Record<string, string[]> | undefined {
  const body = (e as { body?: unknown })?.body;
  return body && typeof body === "object" && "errors" in (body as object) ? (body as { errors: Record<string, string[]> }).errors : undefined;
}

interface CustFormState {
  name: string; type: string; shortname: string; abbreviatedName: string; corpwww: string; datejoin: string; dateleave: string;
  status: string; MD5Support: string; autsys: string; maxprefixes: string; maxprefixesv6: string; peeringemail: string;
  peeringmacro: string; peeringmacrov6: string; peeringpolicy: string; irrdb: string; nocphone: string; noc24hphone: string;
  nocemail: string; nochours: string; nocwww: string; isReseller: boolean; isResold: boolean; reseller: string;
  activepeeringmatrix: boolean; in_manrs: boolean; in_peeringdb: boolean; peeringdb_oauth: boolean;
}

const emptyForm: CustFormState = {
  name: "", type: "1", shortname: "", abbreviatedName: "", corpwww: "", datejoin: new Date().toISOString().slice(0, 10), dateleave: "",
  status: "1", MD5Support: NONE, autsys: "", maxprefixes: "", maxprefixesv6: "", peeringemail: "", peeringmacro: "", peeringmacrov6: "",
  peeringpolicy: NONE, irrdb: NONE, nocphone: "", noc24hphone: "", nocemail: "", nochours: NONE, nocwww: "", isReseller: false, isResold: false,
  reseller: NONE, activepeeringmatrix: false, in_manrs: false, in_peeringdb: false, peeringdb_oauth: false,
};

export function CustomerFormPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const editing = !!id;
  const { data: opts } = useQuery<FormOptions>({ queryKey: ["customer-form-opts"], queryFn: () => get<FormOptions>("/api/v4/ui/customers/form") });
  const { data: cust, isLoading } = useQuery<Record<string, unknown>>({ queryKey: ["customer", id], queryFn: () => get(`/api/v4/ui/customers/${id}`), enabled: editing });
  const [f, setF] = useState<CustFormState>(emptyForm);
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!cust) return;
    const s = (k: string) => (cust[k] === null || cust[k] === undefined ? "" : String(cust[k]));
    const n = (k: string) => (s(k) === "" ? NONE : s(k));
    setF({
      name: s("name"), type: s("type") || "1", shortname: s("shortname"), abbreviatedName: s("abbreviatedName"), corpwww: s("corpwww"),
      datejoin: (s("datejoin") || "").slice(0, 10), dateleave: (s("dateleave") || "").slice(0, 10), status: s("status") || "1", MD5Support: n("MD5Support"),
      autsys: s("autsys"), maxprefixes: s("maxprefixes"), maxprefixesv6: s("maxprefixesv6"), peeringemail: s("peeringemail"),
      peeringmacro: s("peeringmacro"), peeringmacrov6: s("peeringmacrov6"), peeringpolicy: n("peeringpolicy"), irrdb: n("irrdb"),
      nocphone: s("nocphone"), noc24hphone: s("noc24hphone"), nocemail: s("nocemail"), nochours: n("nochours"), nocwww: s("nocwww"),
      isReseller: !!cust.isReseller, isResold: !!cust.reseller && !!opts?.reseller_mode, reseller: n("reseller"),
      activepeeringmatrix: !!cust.activepeeringmatrix, in_manrs: !!cust.in_manrs, in_peeringdb: !!cust.in_peeringdb, peeringdb_oauth: !!cust.peeringdb_oauth,
    });
  }, [cust, opts?.reseller_mode]);

  const set = <K extends keyof CustFormState>(k: K, v: CustFormState[K]) => setF((p) => ({ ...p, [k]: v }));
  const associate = f.type === "2";

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrors(undefined);
    const num = (s: string) => (s === "" || isNone(s) ? 0 : Number(s));
    const body = {
      name: f.name, type: Number(f.type), shortname: f.shortname, abbreviatedName: f.abbreviatedName, corpwww: f.corpwww, datejoin: f.datejoin,
      dateleave: f.dateleave, status: Number(f.status), MD5Support: isNone(f.MD5Support) ? "" : f.MD5Support,
      autsys: num(f.autsys), maxprefixes: num(f.maxprefixes), maxprefixesv6: num(f.maxprefixesv6), peeringemail: f.peeringemail,
      peeringmacro: f.peeringmacro, peeringmacrov6: f.peeringmacrov6, peeringpolicy: isNone(f.peeringpolicy) ? "" : f.peeringpolicy,
      irrdb: num(f.irrdb), nocphone: f.nocphone, noc24hphone: f.noc24hphone, nocemail: f.nocemail, nochours: isNone(f.nochours) ? "" : f.nochours,
      nocwww: f.nocwww, isReseller: f.isReseller, isResold: f.isResold, reseller: num(f.reseller), activepeeringmatrix: f.activepeeringmatrix,
      in_manrs: f.in_manrs, in_peeringdb: f.in_peeringdb, peeringdb_oauth: f.peeringdb_oauth,
    };
    try {
      const res = await post<{ id: number; message: string }>(editing ? `/api/v4/ui/customers/${id}` : "/api/v4/ui/customers", body);
      toast.success(res.message ?? t("Saved"));
      qc.invalidateQueries({ queryKey: ["customer", String(res.id)] });
      qc.invalidateQueries({ queryKey: ["customers"] });
      navigate(`/admin/customers/${res.id}${editing ? "" : "/billing"}`);
    } catch (err) {
      setErrors(errorBody(err));
      toast.error((err as Error).message || t("Validation failed"));
    } finally {
      setSaving(false);
    }
  };

  if (isLoading || (editing && !cust) || !opts) return <div className="space-y-3"><Skeleton className="h-8 w-80" /><Skeleton className="h-96" /></div>;

  const sel = (label: string, value: string, onChange: (v: string) => void, items: [string, ReactNode][], placeholder = "Select…", allowNone = true, noneLabel = "— none —") => (
    <Select value={value} onValueChange={onChange} disabled={saving}>
      <SelectTrigger aria-label={label} className="bg-background"><SelectValue placeholder={placeholder} /></SelectTrigger>
      <SelectContent>
        {allowNone && <SelectItem value={NONE}>{t(noneLabel)}</SelectItem>}
        {items.map(([v, l]) => <SelectItem key={v} value={v}>{typeof l === "string" ? t(l) : l}</SelectItem>)}
      </SelectContent>
    </Select>
  );

  return (
    <form onSubmit={submit} className="space-y-4">
      <PageHeader
        title={editing ? `Edit ${String(cust?.name ?? "")}` : t("New customer")}
        description={editing ? t("Update the customer's details.") : t("Create a new customer. Billing and registration details follow on the next step.")}
        breadcrumbs={[{ label: t("Customers"), href: "/admin/customers" }, ...(editing ? [{ label: String(cust?.shortname ?? ""), href: `/admin/customers/${id}` }] : []), { label: editing ? t("Edit") : t("New") }]}
        actions={<>
          <Button type="button" variant="outline" size="sm" asChild><Link to={editing ? `/admin/customers/${id}` : "/admin/customers"}><ArrowLeft />{t("Back")}</Link></Button>
          <Button type="submit" size="sm" disabled={saving}><Save />{saving ? t("Saving…") : t("Save")}</Button>
        </>}
      />
      <FieldErrors errors={errors} />
      <div className="grid gap-4 xl:grid-cols-2">
        <CardSection title={t("Common details")}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("Name")} required className="sm:col-span-2"><Input value={f.name} onChange={(e) => set("name", e.target.value)} required maxLength={255} /></Field>
            <Field label={t("Type")} required>{sel("Type", f.type, (v) => set("type", v), Object.entries(opts.types))}</Field>
            <Field label={t("Status")} required>{sel("Status", f.status, (v) => set("status", v), Object.entries(opts.statuses))}</Field>
            <Field label={t("Short name")} required hint={t("Only a-z, 0-9; must be unique.")}><Input value={f.shortname} onChange={(e) => set("shortname", e.target.value)} required maxLength={30} /></Field>
            <Field label={t("Abbreviated name")} required><Input value={f.abbreviatedName} onChange={(e) => set("abbreviatedName", e.target.value)} required maxLength={30} /></Field>
            <Field label={t("Corporate website")}><Input type="url" placeholder={t("https://")} value={f.corpwww} onChange={(e) => set("corpwww", e.target.value)} /></Field>
            <Field label={t("Date joined")} required><Input type="date" value={f.datejoin} onChange={(e) => set("datejoin", e.target.value)} required /></Field>
            <Field label={t("Date left")}><Input type="date" value={f.dateleave} onChange={(e) => set("dateleave", e.target.value)} /></Field>
            <Field label={t("MD5 support")}>{sel("MD5 support", f.MD5Support, (v) => set("MD5Support", v), opts.md5_list.map((m) => [m, m]))}</Field>
          </div>
        </CardSection>
        <CardSection title={t("Other details")} description={associate ? t("Not applicable to associate members.") : undefined}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("AS number")}><Input type="number" min={1} value={f.autsys} onChange={(e) => set("autsys", e.target.value)} disabled={associate} /></Field>
            <Field label={t("Peering policy")}>{sel("Peering policy", f.peeringpolicy, (v) => set("peeringpolicy", v), opts.peering_policies.map((p) => [p, <span>{t(p)}</span>]))}</Field>
            <Field label={t("Max prefixes (IPv4)")}><Input type="number" min={0} value={f.maxprefixes} onChange={(e) => set("maxprefixes", e.target.value)} disabled={associate} /></Field>
            <Field label={t("Max prefixes (IPv6)")}><Input type="number" min={0} value={f.maxprefixesv6} onChange={(e) => set("maxprefixesv6", e.target.value)} disabled={associate} /></Field>
            <Field label={t("Peering email")}><Input type="email" value={f.peeringemail} onChange={(e) => set("peeringemail", e.target.value)} disabled={associate} /></Field>
            <Field label={t("Peering macro (IPv4)")} hint={t("e.g. AS-EXAMPLE")}><Input value={f.peeringmacro} onChange={(e) => set("peeringmacro", e.target.value.toUpperCase())} disabled={associate} /></Field>
            <Field label={t("Peering macro (IPv6)")}><Input value={f.peeringmacrov6} onChange={(e) => set("peeringmacrov6", e.target.value.toUpperCase())} disabled={associate} /></Field>
            <Field label={t("IRRDB source")}>{sel("IRRDB source", f.irrdb, (v) => set("irrdb", v), opts.irrdbs.map((i) => [String(i.id), `${i.source} (${i.host})`]))}</Field>
          </div>
        </CardSection>
        <CardSection title={t("NOC details")}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("NOC phone")}><Input value={f.nocphone} onChange={(e) => set("nocphone", e.target.value)} maxLength={25} disabled={associate} /></Field>
            <Field label={t("NOC 24h phone")}><Input value={f.noc24hphone} onChange={(e) => set("noc24hphone", e.target.value)} maxLength={25} disabled={associate} /></Field>
            <Field label={t("NOC email")}><Input type="email" value={f.nocemail} onChange={(e) => set("nocemail", e.target.value)} disabled={associate} /></Field>
            <Field label={t("NOC hours")}>{sel("NOC hours", f.nochours, (v) => set("nochours", v), opts.nochours.map((h) => [h, h]))}</Field>
            <Field label={t("NOC website")} className="sm:col-span-2"><Input type="url" placeholder={t("https://")} value={f.nocwww} onChange={(e) => set("nocwww", e.target.value)} disabled={associate} /></Field>
          </div>
        </CardSection>
        <CardSection title={t("Reseller & flags")}>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex items-center gap-2 sm:col-span-2"><Checkbox id="isReseller" checked={f.isReseller} onCheckedChange={(v) => set("isReseller", !!v)} /><Label htmlFor="isReseller">{t("This customer is a reseller")}</Label></div>
            {opts.reseller_mode && (
              <>
                <div className="flex items-center gap-2 sm:col-span-2"><Checkbox id="isResold" checked={f.isResold} onCheckedChange={(v) => set("isResold", !!v)} /><Label htmlFor="isResold">{t("This customer is resold by another customer")}</Label></div>
                {f.isResold && <Field label={t("Reseller")} required className="sm:col-span-2">{sel("Reseller", f.reseller, (v) => set("reseller", v), opts.resellers.map((r) => [String(r.id), r.name]))}</Field>}
              </>
            )}
            <div className="flex items-center gap-2"><Checkbox id="apm" checked={f.activepeeringmatrix} onCheckedChange={(v) => set("activepeeringmatrix", !!v)} /><Label htmlFor="apm">{t("Active peering matrix")}</Label></div>
            <div className="flex items-center gap-2"><Checkbox id="manrs" checked={f.in_manrs} onCheckedChange={(v) => set("in_manrs", !!v)} /><Label htmlFor="manrs">{t("In MANRS")}</Label></div>
            <div className="flex items-center gap-2"><Checkbox id="pdb" checked={f.in_peeringdb} onCheckedChange={(v) => set("in_peeringdb", !!v)} /><Label htmlFor="pdb">{t("In PeeringDB")}</Label></div>
            <div className="flex items-center gap-2"><Checkbox id="pdbOauth" checked={f.peeringdb_oauth} onCheckedChange={(v) => set("peeringdb_oauth", !!v)} /><Label htmlFor="pdbOauth">{t("PeeringDB OAuth")}</Label></div>
          </div>
        </CardSection>
      </div>
    </form>
  );
}

interface BillingFormState {
  registeredName: string; companyNumber: string; jurisdiction: string; address1: string; address2: string; address3: string; townCity: string; postcode: string; country: string; notes: string;
  billingContactName: string; billingFrequency: string; billingAddress1: string; billingAddress2: string; billingAddress3: string; billingTownCity: string; billingPostcode: string;
  billingCountry: string; billingEmail: string; billingTelephone: string; invoiceMethod: string; invoiceEmail: string; vatRate: string; vatNumber: string; purchaseOrderNumber: string;
  purchaseOrderRequired: boolean; billingNotes: string;
}

export function CustomerBillingPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data: opts } = useQuery<FormOptions>({ queryKey: ["customer-form-opts"], queryFn: () => get<FormOptions>("/api/v4/ui/customers/form") });
  const { data: c, isLoading } = useQuery<Record<string, any>>({ queryKey: ["customer", id], queryFn: () => get(`/api/v4/ui/customers/${id}`), enabled: !!id });
  const billingLocked = !!c && !!c.reseller && !!opts?.reseller_mode;
  const [f, setF] = useState<BillingFormState | null>(null);
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!c || f) return;
    const s = (o: Record<string, unknown> | null | undefined, k: string) => (o && o[k] !== null && o[k] !== undefined ? String(o[k]) : "");
    const n = (v: string) => (v === "" ? NONE : v);
    const r = c.registered, b = c.billing;
    setF({
      registeredName: s(r, "registeredName"), companyNumber: s(r, "companyNumber"), jurisdiction: s(r, "jurisdiction"), address1: s(r, "address1"), address2: s(r, "address2"),
      address3: s(r, "address3"), townCity: s(r, "townCity"), postcode: s(r, "postcode"), country: n(s(r, "country")), notes: s(r, "notes"),
      billingContactName: s(b, "billingContactName"), billingFrequency: n(s(b, "billingFrequency")), billingAddress1: s(b, "billingAddress1"), billingAddress2: s(b, "billingAddress2"),
      billingAddress3: s(b, "billingAddress3"), billingTownCity: s(b, "billingTownCity"), billingPostcode: s(b, "billingPostcode"), billingCountry: n(s(b, "billingCountry")),
      billingEmail: s(b, "billingEmail"), billingTelephone: s(b, "billingTelephone"), invoiceMethod: n(s(b, "invoiceMethod")), invoiceEmail: s(b, "invoiceEmail"), vatRate: s(b, "vatRate"),
      vatNumber: s(b, "vatNumber"), purchaseOrderNumber: s(b, "purchaseOrderNumber"), purchaseOrderRequired: !!b?.purchaseOrderRequired, billingNotes: s(b, "notes"),
    });
  }, [c, f]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!f) return;
    setSaving(true);
    setErrors(undefined);
    const nz = (v: string) => (isNone(v) ? "" : v);
    const body = { ...f, country: nz(f.country), billingFrequency: nz(f.billingFrequency), billingCountry: nz(f.billingCountry), invoiceMethod: nz(f.invoiceMethod) };
    try {
      const res = await post<{ message: string }>(`/api/v4/ui/customers/${id}/billing-registration`, body);
      toast.success(res.message ?? t("Saved"));
      qc.invalidateQueries({ queryKey: ["customer", id] });
      navigate(`/admin/customers/${id}`);
    } catch (err) {
      setErrors(errorBody(err));
      toast.error((err as Error).message || t("Validation failed"));
    } finally {
      setSaving(false);
    }
  };

  if (isLoading || !c || !f || !opts) return <div className="space-y-3"><Skeleton className="h-8 w-80" /><Skeleton className="h-96" /></div>;
  const set = <K extends keyof BillingFormState>(k: K, v: BillingFormState[K]) => setF((p) => (p ? { ...p, [k]: v } : p));
  const sel = (label: string, value: string, onChange: (v: string) => void, items: [string, ReactNode][], noneLabel = "— none —") => (
    <Select value={value} onValueChange={onChange} disabled={saving}>
      <SelectTrigger aria-label={label} className="bg-background"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={NONE}>{t(noneLabel)}</SelectItem>
        {items.map(([v, l]) => <SelectItem key={v} value={v}>{typeof l === "string" ? t(l) : l}</SelectItem>)}
      </SelectContent>
    </Select>
  );
  const countries = Object.entries(opts.country_codes).sort((a, b) => a[0].localeCompare(b[0])) as [string, string][];

  return (
    <form onSubmit={submit} className="space-y-4">
      <PageHeader
        title={t("Billing & registration details")}
        description={`For ${c.formatted_name ?? c.name}`}
        breadcrumbs={[{ label: t("Customers"), href: "/admin/customers" }, { label: c.shortname, href: `/admin/customers/${id}` }, { label: t("Billing & registration") }]}
        actions={<>
          <Button type="button" variant="outline" size="sm" asChild><Link to={`/admin/customers/${id}`}><ArrowLeft />{t("Back")}</Link></Button>
          <Button type="submit" size="sm" disabled={saving}><Save />{saving ? t("Saving…") : t("Save")}</Button>
        </>}
      />
      <FieldErrors errors={errors} />
      <div className="grid gap-4 xl:grid-cols-2">
        <CardSection title={t("Registered company details")}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("Registered name")} className="sm:col-span-2"><Input value={f.registeredName} onChange={(e) => set("registeredName", e.target.value)} maxLength={255} /></Field>
            <Field label={t("Company number")}><Input value={f.companyNumber} onChange={(e) => set("companyNumber", e.target.value)} maxLength={255} /></Field>
            <Field label={t("Jurisdiction")}>
              <Input list="jurisdictions" value={f.jurisdiction} onChange={(e) => set("jurisdiction", e.target.value)} maxLength={255} />
              <datalist id="jurisdictions">{opts.jurisdictions.map((j) => <option key={j} value={j} />)}</datalist>
            </Field>
            <Field label={t("Registered address 1")}><Input value={f.address1} onChange={(e) => set("address1", e.target.value)} /></Field>
            <Field label={t("Registered address 2")}><Input value={f.address2} onChange={(e) => set("address2", e.target.value)} /></Field>
            <Field label={t("Registered address 3")}><Input value={f.address3} onChange={(e) => set("address3", e.target.value)} /></Field>
            <Field label={t("Registered town / city")}><Input value={f.townCity} onChange={(e) => set("townCity", e.target.value)} /></Field>
            <Field label={t("Registered postcode")}><Input value={f.postcode} onChange={(e) => set("postcode", e.target.value)} /></Field>
            <Field label={t("Country")}>{sel("Country (registered)", f.country, (v) => set("country", v), countries.map(([n, c]) => [c, n]))}</Field>
            <Field label={t("Registration notes")} className="sm:col-span-2"><Textarea rows={3} value={f.notes} onChange={(e) => set("notes", e.target.value)} /></Field>
          </div>
        </CardSection>
        <CardSection title={t("Billing details")} description={billingLocked ? t("Billing for resold customers is handled by the reseller.") : undefined}>
          <fieldset disabled={billingLocked} className="grid gap-4 sm:grid-cols-2">
            <Field label={t("Billing contact")}><Input value={f.billingContactName} onChange={(e) => set("billingContactName", e.target.value)} /></Field>
            <Field label={t("Billing frequency")}>{sel("Billing frequency", f.billingFrequency, (v) => set("billingFrequency", v), Object.entries(opts.billing_frequencies))}</Field>
            <Field label={t("Billing address 1")}><Input value={f.billingAddress1} onChange={(e) => set("billingAddress1", e.target.value)} /></Field>
            <Field label={t("Billing address 2")}><Input value={f.billingAddress2} onChange={(e) => set("billingAddress2", e.target.value)} /></Field>
            <Field label={t("Billing address 3")}><Input value={f.billingAddress3} onChange={(e) => set("billingAddress3", e.target.value)} /></Field>
            <Field label={t("Billing town / city")}><Input value={f.billingTownCity} onChange={(e) => set("billingTownCity", e.target.value)} /></Field>
            <Field label={t("Billing postcode")}><Input value={f.billingPostcode} onChange={(e) => set("billingPostcode", e.target.value)} /></Field>
            <Field label={t("Country")}>{sel("Country (billing)", f.billingCountry, (v) => set("billingCountry", v), countries.map(([n, c]) => [c, n]))}</Field>
            <Field label={t("Billing email")}><Input type="email" value={f.billingEmail} onChange={(e) => set("billingEmail", e.target.value)} /></Field>
            <Field label={t("Billing telephone")}><Input value={f.billingTelephone} onChange={(e) => set("billingTelephone", e.target.value)} maxLength={25} /></Field>
            <Field label={t("Invoice method")}>{sel("Invoice method", f.invoiceMethod, (v) => set("invoiceMethod", v), Object.entries(opts.invoice_methods))}</Field>
            <Field label={t("Invoice email")}><Input value={f.invoiceEmail} onChange={(e) => set("invoiceEmail", e.target.value)} /></Field>
            <Field label={t("VAT rate")}><Input value={f.vatRate} onChange={(e) => set("vatRate", e.target.value)} /></Field>
            <Field label={t("VAT number")}><Input value={f.vatNumber} onChange={(e) => set("vatNumber", e.target.value)} /></Field>
            <Field label={t("Purchase order number")}><Input value={f.purchaseOrderNumber} onChange={(e) => set("purchaseOrderNumber", e.target.value)} maxLength={50} /></Field>
            <div className="flex items-center gap-2 pt-5"><Checkbox id="poRequired" checked={f.purchaseOrderRequired} onCheckedChange={(v) => set("purchaseOrderRequired", !!v)} /><Label htmlFor="poRequired">{t("Purchase order required")}</Label></div>
            <Field label={t("Billing notes")} className="sm:col-span-2"><Textarea rows={3} value={f.billingNotes} onChange={(e) => set("billingNotes", e.target.value)} /></Field>
          </fieldset>
        </CardSection>
      </div>
      <p className="text-xs text-muted-foreground">{t("Member since")}{formatDate(c.datejoin)}{c.dateleave ? ` · left ${formatDate(c.dateleave)}` : ""}</p>
    </form>
  );
}
