// API types (subset the SPA uses). Shapes mirror the Go JSON encoders, which
// in turn mirror Eloquent's serialisation (dates as ISO-8601, nullable as null).

export type Nullable<T> = T | null;

export interface SessionCustomer {
  id: number;
  name: string;
  shortname: string;
  asn: number;
  privs: number;
  current: boolean;
}

export interface SessionUser {
  id: number;
  username: string;
  email: string;
  name: string;
  privs: number;
  privs_text: string;
  is_superuser: boolean;
  customer_id: number;
  customer_name: string;
  customer_shortname: string;
  customer_asn: number;
  two_factor_enabled: boolean;
  two_factor_configured: boolean;
  two_factor_pending: boolean;
  two_factor_required: boolean;
  switched_from?: number;
  customers: SessionCustomer[];
}

export interface SessionResponse {
  authenticated: boolean;
  user: SessionUser | null;
}

export const PRIVS = { PUBLIC: 0, CUSTUSER: 1, CUSTADMIN: 2, SUPERUSER: 3 } as const;

export interface Customer {
  id: number;
  name: string;
  shortname: string;
  abbreviatedName: string;
  autsys: Nullable<number>;
  type: Nullable<number>;
  status: Nullable<number>;
  maxprefixes: Nullable<number>;
  maxprefixesv6: Nullable<number>;
  peeringemail: Nullable<string>;
  peeringpolicy: Nullable<string>;
  peeringmacro: Nullable<string>;
  peeringmacrov6: Nullable<string>;
  nocphone: Nullable<string>;
  noc24hphone: Nullable<string>;
  nocemail: Nullable<string>;
  nochours: Nullable<string>;
  nocwww: Nullable<string>;
  corpwww: Nullable<string>;
  irrdb: Nullable<number>;
  datejoin: Nullable<string>;
  dateleave: Nullable<string>;
  reseller: Nullable<number>;
  isReseller: boolean;
  in_manrs: boolean;
  in_peeringdb: boolean;
  MD5Support: Nullable<string>;
  created_at: Nullable<string>;
  updated_at: Nullable<string>;
}

export interface CustomerListRow extends Customer {
  formatted_name: string;
  status_text: string;
  type_text: string;
  reseller_name: string;
  virtual_interfaces: number;
  physical_interfaces: number;
  vlan_interfaces: number;
  users: number;
  rs_client: boolean;
  irrdb_filtered: boolean;
}

export interface SwitchPort {
  id: number;
  name: Nullable<string>;
  ifName: Nullable<string>;
  type: Nullable<number>;
  ifHighSpeed: Nullable<number>;
  ifOperStatus: Nullable<number>;
  active: boolean;
}

export interface PhysicalInterface {
  id: number;
  status: Nullable<number>;
  speed: Nullable<number>;
  duplex: Nullable<string>;
  rate_limit: Nullable<number>;
  autoneg: boolean;
  notes: Nullable<string>;
  fanout_physical_interface_id: Nullable<number>;
  SwitchPort: SwitchPort | null;
  Switcher: { id: number; name: string; hostname: string } | null;
  Cabinet: { id: number; name: string } | null;
  Location: { id: number; name: string; shortname: string } | null;
}

export interface IPv4Address {
  id: number;
  address: string;
}
export interface IPv6Address {
  id: number;
  address: string;
}
export interface Layer2Address {
  id: number;
  mac: string;
}

export interface VlanInterface {
  id: number;
  vlanid: Nullable<number>;
  ipv4enabled: Nullable<boolean>;
  ipv6enabled: Nullable<boolean>;
  ipv4hostname: Nullable<string>;
  ipv6hostname: Nullable<string>;
  rsclient: Nullable<boolean>;
  irrdbfilter: Nullable<boolean>;
  rsmorespecifics: boolean;
  as112client: Nullable<boolean>;
  busyhost: Nullable<boolean>;
  mcastenabled: Nullable<boolean>;
  ipv4maxbgpprefix: Nullable<number>;
  ipv6maxbgpprefix: Nullable<number>;
  ipv4canping: Nullable<boolean>;
  ipv6canping: Nullable<boolean>;
  ipv4monitorrcbgp: Nullable<boolean>;
  ipv6monitorrcbgp: Nullable<boolean>;
  bgpmd5secret: Nullable<string>;
  ipv4bgpmd5secret: Nullable<string>;
  ipv6bgpmd5secret: Nullable<string>;
  notes: Nullable<string>;
  Vlan: { id: number; name: string; number: number; private: boolean } | null;
  IPv4Address: IPv4Address | null;
  IPv6Address: IPv6Address | null;
  Layer2Addresses: Layer2Address[];
}

export interface VirtualInterface {
  id: number;
  name: Nullable<string>;
  description: Nullable<string>;
  mtu: Nullable<number>;
  trunk: Nullable<boolean>;
  channelgroup: Nullable<number>;
  lag_framing: boolean;
  fastlacp: boolean;
  PhysicalInterfaces: PhysicalInterface[];
  VlanInterfaces: VlanInterface[];
}

export interface Contact {
  id: number;
  name: string;
  email: Nullable<string>;
  phone: Nullable<string>;
  mobile: Nullable<string>;
  position: Nullable<string>;
  notes: Nullable<string>;
}

export interface CustomerNote {
  id: number;
  title: string;
  note: string;
  private: boolean;
  created_at: Nullable<string>;
  updated_at: Nullable<string>;
}

export interface CustomerUser {
  id: number;
  privs: number;
  privs_text: string;
  last_login_date: Nullable<string>;
  last_login_from: Nullable<string>;
  user: {
    id: number;
    username: string;
    email: string;
    name: string;
    disabled: number;
    created_at: Nullable<string>;
  };
}

export interface CustomerTag {
  id: number;
  tag: string;
  display_as: string;
  description: Nullable<string>;
  internal_only: boolean;
}

export interface CustomerDetail extends Customer {
  formatted_name: string;
  status_text: string;
  type_text: string;
  billing: Record<string, unknown> | null;
  registered: Record<string, unknown> | null;
  reseller_customer: Customer | null;
  resold: Customer[];
  irrdb_config: { id: number; host: string; source: string } | null;
  tags: CustomerTag[];
  contacts: Contact[];
  notes: CustomerNote[];
  users: CustomerUser[];
  interfaces: VirtualInterface[] | null;
  equipment: { id: number; name: string; descr: string; cabinetid: number }[];
  console_connections: unknown[];
  peers: unknown[];
  route_server_filters: unknown[];
  logo: { id: number; type: string; stored_name: string } | null;
  rs_client: boolean;
  irrdb_filtered: boolean;
  fully_irrdb_filtered: boolean;
  as112_client: boolean;
  ipv4_enabled: boolean;
  ipv6_enabled: boolean;
  private_vlans: Record<string, Customer[]>;
  billing_details_id: number;
  registered_detail_id: number;
}

export interface UserListRow {
  id: number;
  name: string;
  username: string;
  email: string;
  customers: string;
  privs: string;
  disabled: boolean;
}

export interface RouterRow {
  id: number;
  handle: string;
  protocol: number;
  type: number;
  name: string;
  shortname: string;
  peering_ip: string;
  asn: number;
  software: Nullable<string>;
  api_type: number;
  api: Nullable<string>;
  lg_access: Nullable<number>;
  quarantine: boolean;
  bgp_lc: boolean;
  rpki: boolean;
  pause_updates: boolean;
  last_updated: Nullable<string>;
  last_update_started: Nullable<string>;
  template: string;
  vlan_id: number;
  vlan_name: string;
  vlan_tag: number;
  type_text: string;
  software_text: string;
  protocol_text: string;
  updating: boolean | null;
  router_id: string;
  mgmt_host: string;
  software_version: Nullable<string>;
  operating_system: Nullable<string>;
  operating_system_version: Nullable<string>;
  rfc1997_passthru: boolean;
  skip_md5: boolean;
}

export interface SwitchRow {
  id: number;
  name: string;
  hostname: string;
  ipv4addr: Nullable<string>;
  snmppasswd: Nullable<string>;
  model: Nullable<string>;
  os: Nullable<string>;
  osVersion: Nullable<string>;
  serialNumber: Nullable<string>;
  active: boolean;
  poll: boolean;
  lastPolled: Nullable<string>;
  asn: Nullable<number>;
  loopback_ip: Nullable<string>;
  vendor_name: string;
  cabinet_name: string;
  location_name: string;
  infrastructure_id: number;
  infrastructure_name: string;
  ports: number;
  active_ports: number;
}

export interface VlanRow {
  id: number;
  name: string;
  number: number;
  private: boolean;
  config_name: Nullable<string>;
  export_to_ixf: boolean;
  peering_matrix: boolean;
  peering_manager: boolean;
  infrastructureid: number;
  infrastructure_name: string;
  interfaces: number;
  ipv4_used: number;
  ipv6_used: number;
}

export interface AdminDashboard {
  customers: number;
  trafficking: number;
  connected: number;
  switches: number;
  vlans: number;
  users: number;
  routers: number;
  routers_stale: number;
  notes: number;
  switches_never_polled: number;
  switches_stale: number;
  customers_by_type: Record<string, number>;
  customers_by_status: Record<string, number>;
  recent_customers: Customer[];
}

export interface CustomerDashboard {
  customer: Customer;
  interfaces: VirtualInterface[] | null;
  unread_notes: number;
  rs_client: boolean;
}

export interface Dashboard {
  admin?: AdminDashboard;
  customer?: CustomerDashboard;
  version: string;
  generated_at: number;
}

export interface ApiKeyRow {
  id: number;
  api_key: Nullable<string>;
  token_identifier: Nullable<string>;
  expires: string;
  last_seen_at: Nullable<string>;
  last_seen_from: Nullable<string>;
  description: Nullable<string>;
  created_at: string;
}
