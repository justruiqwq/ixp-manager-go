import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { get, graphUrl } from "@/lib/api";
import { PageHeader, CardSection, EmptyState, GraphImage } from "@/components/app/page";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Input } from "@/components/ui/input";
import { t } from "@/i18n";

const PERIODS = [["day", "Day"], ["week", "Week"], ["month", "Month"], ["year", "Year"]] as const; // labels are translated via t()
const CATEGORIES = [["bits", "Bits"], ["pkts", "Packets"]] as const;

export function StatisticsPage() {
  const [scope, setScope] = useState("ixp");
  const [period, setPeriod] = useState("week");
  const [category, setCategory] = useState("bits");
  const { data: infras } = useQuery<any[]>({ queryKey: ["infrastructures"], queryFn: () => get<any[]>("/api/v4/ui/infrastructures") });
  const { data: vlans } = useQuery<any[]>({ queryKey: ["vlans"], queryFn: () => get<any[]>("/api/v4/ui/vlans") });
  const { data: switches } = useQuery<any[]>({ queryKey: ["switches", "all"], queryFn: () => get<any[]>("/api/v4/ui/switches") });
  const { data: locations } = useQuery<any[]>({ queryKey: ["locations"], queryFn: () => get<any[]>("/api/v4/ui/locations") });
  const [infra, setInfra] = useState("");
  const [vlan, setVlan] = useState("");
  const [switchId, setSwitchId] = useState("");
  const [location, setLocation] = useState("");

  const src = (() => {
    const base = { period, category };
    switch (scope) {
      case "infrastructure": return infra ? graphUrl("infrastructure", { id: infra, ...base }) : null;
      case "vlan": return vlan ? graphUrl("vlan", { id: vlan, ...base }) : null;
      case "switch": return switchId ? graphUrl("switch", { id: switchId, ...base }) : null;
      case "location": return location ? graphUrl("location", { id: location, ...base }) : null;
      default: return graphUrl("ixp", base);
    }
  })();

  return (
    <>
      <PageHeader title={t("Statistics")} description={t("Traffic graphs for the IXP, infrastructures, VLANs, facilities and switches.")} />
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <ToggleGroup type="single" value={scope} onValueChange={(v) => v && setScope(v)} variant="outline" size="sm">
          <ToggleGroupItem value="ixp">{t("Overall")}</ToggleGroupItem>
          <ToggleGroupItem value="infrastructure">{t("Infrastructure")}</ToggleGroupItem>
          <ToggleGroupItem value="vlan">{t("VLAN")}</ToggleGroupItem>
          <ToggleGroupItem value="location">{t("Facility")}</ToggleGroupItem>
          <ToggleGroupItem value="switch">{t("Switch")}</ToggleGroupItem>
        </ToggleGroup>
        {scope === "infrastructure" && <EntitySelect items={(infras ?? []).map((i) => ({ id: i.id, label: i.name }))} value={infra} onChange={setInfra} />}
        {scope === "vlan" && <EntitySelect items={(vlans ?? []).map((v) => ({ id: v.id, label: `${v.name} (tag ${v.number})` }))} value={vlan} onChange={setVlan} />}
        {scope === "location" && <EntitySelect items={(locations ?? []).map((l) => ({ id: l.id, label: l.name }))} value={location} onChange={setLocation} />}
        {scope === "switch" && <EntitySelect items={(switches ?? []).map((s) => ({ id: s.id, label: s.name }))} value={switchId} onChange={setSwitchId} />}
        <div className="ml-auto flex items-center gap-2">
          <ToggleGroup type="single" value={period} onValueChange={(v) => v && setPeriod(v)} variant="outline" size="sm">
            {PERIODS.map(([v, l]) => <ToggleGroupItem key={v} value={v}>{t(l)}</ToggleGroupItem>)}
          </ToggleGroup>
          <ToggleGroup type="single" value={category} onValueChange={(v) => v && setCategory(v)} variant="outline" size="sm">
            {CATEGORIES.map(([v, l]) => <ToggleGroupItem key={v} value={v}>{t(l)}</ToggleGroupItem>)}
          </ToggleGroup>
        </div>
      </div>
      <CardSection title={t("Traffic graph")}>
        {src ? <GraphImage key={src} src={src} alt={t("Traffic graph")} className="min-h-48" /> : <EmptyState title={t("Select an entity")} description={t("Choose the infrastructure, VLAN, facility or switch to graph.")} />}
      </CardSection>
    </>
  );
}

function EntitySelect({ items, value, onChange }: { items: { id: number; label: string }[]; value: string; onChange: (v: string) => void }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="h-8 w-64"><SelectValue placeholder={t("Select…")} /></SelectTrigger>
      <SelectContent>{items.map((i) => <SelectItem key={i.id} value={String(i.id)}>{i.label}</SelectItem>)}</SelectContent>
    </Select>
  );
}
