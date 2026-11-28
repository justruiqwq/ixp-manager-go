import { isValidElement, cloneElement, useId, type ReactNode } from "react";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
import { t } from "@/i18n";

/**
 * Form field wrapper: label + control + hint. The control (any single element
 * except a Radix Select, which is labelled via aria-label) gets an id and an
 * aria-labelledby so that <label for> and accessibility tooling work.
 */
export function Fld({ label, children, className, hint, required, hintId }: { label: string; children: ReactNode; className?: string; hint?: string; required?: boolean; hintId?: string }) {
  const id = useId();
  let control = children;
  if (isValidElement(children) && children.type !== Select) {
    control = cloneElement(children as React.ReactElement<Record<string, unknown>>, { id: `${id}-input`, "aria-labelledby": `${id}-label` });
  }
  return <div className={className ?? "space-y-1.5"}><Label id={`${id}-label`} htmlFor={isValidElement(children) && children.type !== Select ? `${id}-input` : undefined}>{t(label)}{required && <span className="text-destructive"> *</span>}</Label>{control}{hint && <p className="text-xs text-muted-foreground">{t(hint)}</p>}</div>;
}

/** Labelled checkbox row. */
export function Check({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return <label className="flex items-center gap-2 text-sm font-normal"><Checkbox checked={checked} disabled={disabled} onCheckedChange={(x) => onChange(!!x)} />{t(label)}</label>;
}
