// Formatting helpers shared by the SPA.

export function formatBytes(bytes: number | null | undefined, decimals = 2): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return "—";
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const i = Math.min(Math.floor(Math.log(Math.abs(bytes)) / Math.log(1000)), units.length - 1);
  const v = bytes / Math.pow(1000, i);
  return `${v.toFixed(i === 0 ? 0 : decimals)} ${units[i]}`;
}

export function formatBits(bits: number | null | undefined, decimals = 2): string {
  if (bits === null || bits === undefined || Number.isNaN(bits)) return "—";
  if (bits === 0) return "0 bps";
  const units = ["bps", "Kbps", "Mbps", "Gbps", "Tbps"];
  const i = Math.min(Math.floor(Math.log(Math.abs(bits)) / Math.log(1000)), units.length - 1);
  const v = bits / Math.pow(1000, i);
  return `${v.toFixed(i === 0 ? 0 : decimals)} ${units[i]}`;
}

export function formatSpeed(mbps: number | null | undefined): string {
  if (!mbps) return "—";
  if (mbps >= 1000 && mbps % 1000 === 0) return `${mbps / 1000} Gbps`;
  if (mbps >= 1000) return `${(mbps / 1000).toFixed(1)} Gbps`;
  return `${mbps} Mbps`;
}

export function formatDate(iso: string | null | undefined, withTime = false): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const date = d.toISOString().slice(0, 10);
  return withTime ? `${date} ${d.toISOString().slice(11, 19)}` : date;
}

export function formatRelative(iso: string | null | undefined): string {
  if (!iso) return "never";
  const d = new Date(iso).getTime();
  if (Number.isNaN(d)) return iso;
  const diff = Date.now() - d;
  const s = Math.round(diff / 1000);
  if (s < 60) return `${s}s ago`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  const days = Math.round(h / 24);
  if (days < 30) return `${days}d ago`;
  const months = Math.round(days / 30);
  if (months < 12) return `${months}mo ago`;
  return `${Math.round(months / 12)}y ago`;
}

export function formatMac(mac: string | null | undefined): string {
  if (!mac) return "—";
  const m = mac.toLowerCase().replace(/[^a-f0-9]/g, "");
  return m.length === 12 ? m.match(/.{2}/g)!.join(":") : mac;
}

export function formatNumber(n: number | null | undefined): string {
  if (n === null || n === undefined) return "—";
  return new Intl.NumberFormat().format(n);
}

export const PI_STATUS: Record<number, { label: string; tone: "success" | "secondary" | "destructive" | "warning" | "outline" }> = {
  1: { label: "Connected", tone: "success" },
  2: { label: "Disabled", tone: "secondary" },
  3: { label: "Not Connected", tone: "outline" },
  4: { label: "Awaiting X-Connect", tone: "warning" },
  5: { label: "Quarantine", tone: "destructive" },
};

export const CUST_TYPE: Record<number, string> = { 1: "Full", 2: "Associate", 3: "Internal", 4: "Pro-bono" };
export const CUST_STATUS: Record<number, { label: string; tone: "success" | "secondary" | "destructive" }> = {
  1: { label: "Normal", tone: "success" },
  2: { label: "Not Connected", tone: "secondary" },
  3: { label: "Suspended", tone: "destructive" },
};
export const SWITCHPORT_TYPE: Record<number, string> = {
  0: "Unset / Unknown", 1: "Peering", 2: "Monitor", 3: "Core", 4: "Other", 5: "Management", 6: "Fanout", 7: "Reseller",
};
export const ROUTER_TYPE: Record<number, string> = { 1: "Route Server", 2: "Route Collector", 3: "AS112", 99: "Other" };
export const PRIVS_TEXT: Record<number, string> = { 0: "Public", 1: "Customer User", 2: "Customer Administrator", 3: "Superuser" };
export const PRIVS_SHORT: Record<number, string> = { 0: "PU", 1: "CU", 2: "CA", 3: "SU" };
