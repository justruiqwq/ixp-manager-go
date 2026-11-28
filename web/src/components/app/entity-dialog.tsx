import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { get } from "@/lib/api";
import { t } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FieldErrors, errorBody } from "@/pages/admin/customer-form";

// A schema-driven create / edit dialog used by the infrastructure list
// pages (routers, switches, VLANs, facilities, racks, vendors, …).

export type EntityValues = Record<string, string | boolean>;

export interface EntityOption { value: string; label: string }

export interface EntityField {
  name: string;
  label: string;
  type?: "text" | "number" | "password" | "textarea" | "checkbox" | "select";
  required?: boolean;
  maxLength?: number;
  placeholder?: string;
  help?: string;
  /** Render the input in a monospace font (IPs, hostnames). */
  mono?: boolean;
  /** Static options for selects. */
  options?: EntityOption[];
  /** Or options loaded from a list endpoint (optionValue/optionLabel pick the fields). */
  optionsEndpoint?: string;
  optionValue?: string;
  optionLabel?: string | ((o: Record<string, unknown>) => string);
  /** Only show when this predicate holds (e.g. API URL when api_type != 0). */
  showIf?: (v: EntityValues) => boolean;
  /** Span both columns. */
  wide?: boolean;
}

/** Helper to declare a field list with compact syntax. */
export function f(name: string, label: string, extra: Partial<EntityField> = {}): EntityField {
  return { name, label, type: "text", ...extra };
}

const NONE = "__none__";

export function EntityDialog({ open, onOpenChange, title, description, fields, initial, onSubmit, submitLabel }: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  description?: string;
  fields: EntityField[];
  initial?: Record<string, unknown> | null;
  /** Receives the form values; throw an ApiError with body.errors to show field errors. */
  onSubmit: (values: EntityValues) => Promise<void>;
  submitLabel?: string;
}) {
  const [values, setValues] = useState<EntityValues>({});
  const [errors, setErrors] = useState<Record<string, string[]>>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!open) return;
    setErrors(undefined);
    const v: EntityValues = {};
    for (const fld of fields) {
      const raw = initial?.[fld.name];
      v[fld.name] = fld.type === "checkbox" ? Boolean(raw) : raw === null || raw === undefined ? "" : String(raw);
    }
    setValues(v);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initial]);
  const endpoints = useMemo(() => Array.from(new Set(fields.map((x) => x.optionsEndpoint).filter(Boolean) as string[])), [fields]);
  const optionData = useQuery({
    enabled: open && endpoints.length > 0,
    queryKey: ["entity-options", endpoints],
    queryFn: async () => {
      const out: Record<string, Record<string, unknown>[]> = {};
      for (const ep of endpoints) out[ep] = await get<Record<string, unknown>[]>(ep);
      return out;
    },
  });
  const set = (name: string, val: string | boolean) => setValues((p) => ({ ...p, [name]: val }));
  const visible = fields.filter((fld) => !fld.showIf || fld.showIf(values));
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErrors(undefined);
    try {
      await onSubmit(values);
      onOpenChange(false);
    } catch (err) {
      setErrors(errorBody(err));
      toast.error((err as Error).message || t("Validation failed"));
    } finally {
      setBusy(false);
    }
  };
  const optionLabelOf = (fld: EntityField, o: Record<string, unknown>) =>
    typeof fld.optionLabel === "function" ? fld.optionLabel(o) : String(o[fld.optionLabel ?? "name"] ?? "");
  const optionValueOf = (fld: EntityField, o: Record<string, unknown>) => String(o[fld.optionValue ?? "id"] ?? "");
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onOpenChange(false)}>
      <DialogContent className="max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        <FieldErrors errors={errors} />
        <form onSubmit={submit} className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            {visible.map((fld) => {
              const key = `${fld.name}`;
              const id = `fld-${fld.name}`;
              if (fld.type === "checkbox") {
                return (
                  <div key={key} className="flex items-center gap-2 pt-6">
                    <Checkbox id={id} checked={Boolean(values[fld.name])} onCheckedChange={(v) => set(fld.name, !!v)} disabled={busy} />
                    <Label htmlFor={id} className="text-sm font-normal">{t(fld.label)}</Label>
                  </div>
                );
              }
              if (fld.type === "select") {
                let opts: EntityOption[] = fld.options ?? [];
                if (fld.optionsEndpoint && optionData.data?.[fld.optionsEndpoint]) {
                  opts = optionData.data[fld.optionsEndpoint].map((o) => ({ value: optionValueOf(fld, o), label: optionLabelOf(fld, o) }));
                }
                const val = String(values[fld.name] ?? "");
                return (
                  <div key={key} className={fld.wide ? "space-y-1.5 sm:col-span-2" : "space-y-1.5"}>
                    <Label htmlFor={id}>{t(fld.label)}{fld.required && <span className="text-destructive"> *</span>}</Label>
                    <Select value={val || NONE} onValueChange={(v) => set(fld.name, v === NONE ? "" : v)} disabled={busy}>
                      <SelectTrigger id={id} aria-label={t(fld.label)} className="bg-background"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        {(!fld.required || val === "") && <SelectItem value={NONE}>{t("— none —")}</SelectItem>}
                        {opts.map((o) => <SelectItem key={o.value} value={o.value}>{t(o.label)}</SelectItem>)}
                      </SelectContent>
                    </Select>
                    {fld.help && <p className="text-xs text-muted-foreground">{fld.help}</p>}
                  </div>
                );
              }
              const cls = fld.mono ? "font-mono text-sm" : undefined;
              return (
                <div key={key} className={fld.wide ? "space-y-1.5 sm:col-span-2" : "space-y-1.5"}>
                  <Label htmlFor={id}>{t(fld.label)}{fld.required && <span className="text-destructive"> *</span>}</Label>
                  {fld.type === "textarea" ? (
                    <Textarea id={id} rows={3} value={String(values[fld.name] ?? "")} onChange={(e) => set(fld.name, e.target.value)} maxLength={fld.maxLength} disabled={busy} />
                  ) : (
                    <Input id={id} type={fld.type === "password" ? "password" : fld.type === "number" ? "text" : "text"} inputMode={fld.type === "number" ? "numeric" : undefined} className={cls} value={String(values[fld.name] ?? "")} onChange={(e) => set(fld.name, e.target.value)} placeholder={fld.placeholder} maxLength={fld.maxLength} disabled={busy} />
                  )}
                  {fld.help && <p className="text-xs text-muted-foreground">{fld.help}</p>}
                </div>
              );
            })}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)} disabled={busy}>{t("Cancel")}</Button>
            <Button type="submit" size="sm" disabled={busy}>{busy ? t("Saving…") : submitLabel ?? t("Save")}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Row action buttons shared by the list pages. */
export function RowActions({ onEdit, onDelete, editLabel, deleteLabel }: { onEdit?: () => void; onDelete?: () => void; editLabel?: string; deleteLabel?: string }) {
  return (
    <span className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
      {onEdit && <Button variant="ghost" size="icon-sm" title={editLabel ?? t("Edit")} aria-label={editLabel ?? t("Edit")} onClick={onEdit}><Pencil /></Button>}
      {onDelete && <Button variant="ghost" size="icon-sm" title={deleteLabel ?? t("Delete")} aria-label={deleteLabel ?? t("Delete")} className="text-destructive" onClick={onDelete}><Trash2 /></Button>}
    </span>
  );
}

export function NewButton({ label, onClick }: { label: string; onClick: () => void }) {
  return <Button size="sm" onClick={onClick}><Plus />{label}</Button>;
}

/** Deletes an entity after a confirmation, surfacing "in use" errors as toasts. */
export async function deleteEntity(path: string, what: string): Promise<boolean> {
  if (!confirm(t("Delete this {what}?", { what }))) return false;
  try {
    const { api } = await import("@/lib/api");
    const r = await api<{ success: boolean; message?: string }>(path, { method: "POST" });
    if (!r.success) {
      toast.error(t(r.message ?? "Validation failed"));
      return false;
    }
    toast.success(t(r.message ?? "Deleted"));
    return true;
  } catch (e) {
    toast.error((e as Error).message);
    return false;
  }
}

/** Extra dialog content slot (unused placeholder for extensibility). */
export type EntityDialogExtra = ReactNode;
