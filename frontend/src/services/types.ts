export interface Profile {
  id: string
  name: string
  host: string
  port: number
  username: string
  password?: string
  hasPassword: boolean
  clearPassword?: boolean
  credentialId?: string
  upstreamBypass: string[]
  upstreamBound: boolean
}

export interface Settings {
  proxyIPv6: boolean
  interface: string
  mtu: number
  ipv4CIDR: string
  ipv6CIDR: string
  bypassLAN: boolean
  bypassCIDRs: string[]
  dnsMode: 'proxy' | 'system'
  dohURL: string
  dohBootstrap: string
  healthTarget: string
  theme: 'system' | 'light' | 'dark'
  closeBehavior: 'hide' | 'quit'
}

export interface Configuration { schemaVersion: number; selectedId: string; profiles: Profile[]; settings: Settings }
export interface Status {
  phase: string
  sessionId: string
  profileId: string
  interface: string
  tunName: string
  since: string
  error: string
  rxBytes: number
  txBytes: number
  rxRate: number
  txRate: number
  udp: boolean
  stack?: { ipv6Disabled?: boolean; ipv4: boolean; ipv6: boolean; check: 'https' | 'tcp'; ipv4Error?: string; ipv6Error?: string; dnsFiltered: boolean }
}
export interface LogEntry { id: number; time: string; level: string; message: string }
export interface Snapshot {
  distribution: 'installed' | 'portable'
  dataDirectory: string
  version: string
  platform: string
  config: Configuration
  status: Status
  logs: LogEntry[]
  interfaces: { name: string; index: number; addresses: string[]; up: boolean }[]
  coreReady: boolean
  helperReady: boolean
  coreError: string
  helperError: string
}
export interface ProxyResult { ok: boolean; latencyMs: number; udp: boolean; message: string }

export const phases: Record<string, string> = {
  idle: '未连接', authorizing: '等待系统授权', validating: '检查代理与环境', preparing: '准备网络',
  starting: '启动隧道', verifying: '验证连接', connected: '已连接', stopping: '正在断开',
  restoring: '恢复网络设置', failed: '连接失败', recoveryRequired: '需要恢复网络',
}

export function bytes(value: number, rate = false): string {
  const safe = Math.max(0, value || 0)
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const index = safe ? Math.min(Math.floor(Math.log(safe) / Math.log(1024)), units.length - 1) : 0
  return `${(safe / 1024 ** index).toFixed(index ? 1 : 0)} ${units[index]}${rate ? '/s' : ''}`
}

export function duration(since: string, now: number): string {
  const start = new Date(since).getTime()
  if (!start || start < 0 || Number.isNaN(start)) return '00:00:00'
  const seconds = Math.max(0, Math.floor((now - start) / 1000))
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60].map(value => `${value}`.padStart(2, '0')).join(':')
}

export const blankProfile = (): Profile => ({ id: '', name: '', host: '127.0.0.1', port: 1080, username: '', password: '', hasPassword: false, upstreamBypass: [], upstreamBound: false })
