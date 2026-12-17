export interface RegionInfo {
  code: string
  flag: string
  name_zh: string
  name_en: string
}

export interface ProberStatus {
  mode: 'proxy_http' | 'unavailable'
  mihomo_available: boolean
  mihomo_path?: string
  mihomo_version?: string
  os?: string
  arch?: string
}

export interface SubscriptionUserinfo {
  upload: number
  download: number
  total: number
  remaining?: number
  expire: number
}

export interface Subscription {
  id: number
  name: string
  url: string
  name_prefix: string
  user_agent: string
  fetch_proxy: string
  sync_interval_min: number
  enabled: boolean
  status: 'idle' | 'ok' | 'error' | 'syncing'
  last_error: string
  last_synced_at?: string | null
  userinfo?: SubscriptionUserinfo | null
  node_count: number
}

export interface CanonicalNodeConfig {
  uuid?: string
  password?: string
  username?: string
  method?: string
  alter_id?: number
  flow?: string
  encryption?: string
  network?: string
  path?: string
  host?: string
  service_name?: string
  headers?: Record<string, string>
  tls?: boolean
  sni?: string
  alpn?: string[]
  fingerprint?: string
  skip_cert_verify?: boolean
  reality_public_key?: string
  reality_short_id?: string
  udp?: boolean
  up_mbps?: number
  down_mbps?: number
  obfs?: string
  obfs_password?: string
  ports?: string
  congestion_control?: string
  udp_relay_mode?: string
  plugin?: string
}

export interface ProxyNode {
  id: number
  subscription_id?: number | null
  subscription_name?: string
  subscription_prefix?: string
  display_name?: string
  fingerprint: string
  name: string
  protocol: string
  server: string
  port: number
  auto_region: string
  region_override: string
  effective_region: string
  config: CanonicalNodeConfig
  last_latency_ms?: number | null
  last_speed_mbps?: number | null
  last_probe_mode?: string
  last_probe_error?: string
  last_probed_at?: string | null
  enabled: boolean
  sort_order?: number
  updated_at: string
}

export interface GroupMatchRules {
  match_all?: boolean
  regions?: string[]
  subscription_ids?: number[]
  include_manual?: boolean | null
  include_regex?: string
  exclude_regex?: string
  protocols?: string[]
}

export interface NodeGroup {
  id: number
  name: string
  strategy: 'url-test' | 'select' | 'fallback' | 'load-balance'
  region_hint: string
  match_rules: GroupMatchRules
  nested_group_ids: number[]
  included_node_ids: number[]
  excluded_node_ids: number[]
  test_url: string
  test_interval: number
  tolerance: number
  lb_strategy: string
  sort_order: number
  matched_node_count: number
  matched_node_ids?: number[]
}

export interface UserBaseTemplate {
  enable_mixed: boolean
  mixed_port: number
  allow_lan: boolean
  enable_tun: boolean
  enable_dns: boolean
  default_target_type: 'direct' | 'reject' | 'group' | 'node'
  default_target_id: number
  group_order?: number[]
  extra_group_ids?: number[]
  extra_node_ids?: number[]
  node_nicknames?: Record<string, string>
  group_nicknames?: Record<string, string>
  custom_rules: string[]
  raw_mihomo_override: string
  raw_singbox_override: string
}

export interface ListenerConfig {
  uuid?: string
  transport_type?: '' | 'ws'
  transport_path?: string
  obfs_password?: string
  tls_enabled?: boolean
  cert_path?: string
  key_path?: string
  masquerade_url?: string
}

export interface UserListener {
  id: number
  user_id: number
  name: string
  protocol: 'mixed' | 'vless' | 'hysteria2'
  listen_addr: string
  port: number
  username: string
  password: string
  config?: ListenerConfig
  target_type: 'group' | 'node' | 'direct' | 'reject'
  target_id: number
  target_name?: string
  enabled: boolean
  sort_order: number
}

export interface User {
  id: number
  name: string
  short_id: string
  enabled: boolean
  dedup_enabled: boolean
  tree_shake_enabled: boolean
  sort_order?: number
  base_template: UserBaseTemplate
  listeners?: UserListener[]
  listener_count: number
  updated_at: string
}

export interface CompileResult {
  format: string
  content: string
  node_count: number
  group_count: number
  listener_count: number
  dedup_removed_count: number
  warnings: string[]
}

export interface PullLog {
  id: number
  user_id: number
  user_name?: string
  short_id?: string
  target_format: string
  client_ip: string
  user_agent: string
  node_count: number
  created_at: string
}

export type SystemLogCategory = 'all' | 'user_pull' | 'sub_sync' | 'node_probe'

export interface SystemLog {
  id: number
  category: Exclude<SystemLogCategory, 'all'>
  success: boolean
  summary: string
  detail: string
  meta?: Record<string, any>
  created_at: string
}

export interface DashboardData {
  stats: {
    total_nodes: number
    enabled_nodes: number
    total_subs: number
    active_subs: number
    total_groups: number
    total_users: number
    active_users: number
    active_listeners: number
  }
  region_distribution: Array<{
    code: string
    flag: string
    name_zh: string
    count: number
  }>
  recent_pull_logs: PullLog[]
  recent_logs?: SystemLog[]
  prober_status: ProberStatus
}

export interface AppSettings {
  default_listen_addr: string
  probe_test_url: string
  probe_download_url: string
  probe_timeout_ms: number
  probe_download_timeout_ms: number
  probe_concurrency: number
  probe_download_concurrency: number
  public_base_url: string
}

export interface ProbeEvent {
  type: 'start' | 'result' | 'done' | 'error'
  job_id: string
  mode: string
  total: number
  completed: number
  node_id?: number
  latency_ms?: number
  speed_mbps?: number
  probe_mode?: string
  error?: string
  message?: string
  probed_at?: string
}
