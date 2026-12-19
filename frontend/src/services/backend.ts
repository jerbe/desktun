import type { Profile, ProxyResult, Settings, Snapshot } from './types'

export const preview = new URLSearchParams(location.search).get('preview') === '1'

let previewSnapshot: Snapshot = {
  distribution: 'installed', dataDirectory: '',
  version: '0.1.0', platform: 'Preview', coreReady: true, helperReady: true,
  coreError: '',
  helperError: '',
  config: { schemaVersion: 1, selectedId: '', profiles: [], settings: {
    proxyIPv6: false, interface: '', mtu: 1500, ipv4CIDR: '198.18.0.1/30', ipv6CIDR: 'fd00:da7a::1/126', bypassLAN: true,
    bypassCIDRs: [], dnsMode: 'proxy', dohURL: 'https://cloudflare-dns.com/dns-query', dohBootstrap: '1.1.1.1',
    healthTarget: 'example.com:443', theme: 'system', closeBehavior: 'hide',
  } },
  status: { phase: 'idle', sessionId: '', profileId: '', interface: '', tunName: '', since: '', error: '', rxBytes: 0, txBytes: 0, rxRate: 0, txRate: 0, udp: false },
  logs: [], interfaces: [],
}

async function invoke<T>(method: string, ...args: unknown[]): Promise<T> {
  if (preview) {
    switch (method) {
      case 'GetSnapshot': return structuredClone(previewSnapshot) as T
      case 'SaveProfile': {
        const profile = structuredClone(args[0] as Profile)
        if (!profile.name.trim() || !profile.host.trim() || profile.port < 1 || profile.port > 65535) throw new Error('请填写有效的名称、地址和端口')
        if (!profile.id) profile.id = crypto.randomUUID().replaceAll('-', '')
        profile.password = ''
        const index = previewSnapshot.config.profiles.findIndex(item => item.id === profile.id)
        if (index < 0) previewSnapshot.config.profiles.push(profile)
        else previewSnapshot.config.profiles[index] = profile
        previewSnapshot.config.selectedId ||= profile.id
        return profile as T
      }
      case 'DeleteProfile': previewSnapshot.config.profiles = previewSnapshot.config.profiles.filter(item => item.id !== args[0]); return undefined as T
      case 'SaveSettings': previewSnapshot.config.settings = structuredClone(args[0] as Settings); return undefined as T
      case 'ExportConfig': return JSON.stringify(previewSnapshot.config, null, 2) as T
      case 'GetDiagnostics': return JSON.stringify(previewSnapshot, null, 2) as T
      default: throw new Error('预览模式不建立隧道或修改系统网络')
    }
  }
  const { Call } = await import('@wailsio/runtime')
  return Call.ByName(`github.com/jerbe/desktun/internal/app.Service.${method}`, ...args) as Promise<T>
}

export const backend = {
  snapshot: () => invoke<Snapshot>('GetSnapshot'),
  saveProfile: (profile: Profile) => invoke<Profile>('SaveProfile', profile),
  deleteProfile: (id: string) => invoke<void>('DeleteProfile', id),
  testProxy: (id: string) => invoke<ProxyResult>('TestProxy', id),
  connect: (id: string) => invoke<void>('Connect', id),
  disconnect: () => invoke<void>('Disconnect'),
  recover: () => invoke<void>('Recover'),
  saveSettings: (settings: Settings) => invoke<void>('SaveSettings', settings),
  exportConfig: () => invoke<string>('ExportConfig'),
  importConfig: (contents: string) => invoke<void>('ImportConfig', contents),
  diagnostics: () => invoke<string>('GetDiagnostics'),
}

export async function minimiseWindow(): Promise<void> {
  if (preview) return
  try {
    const { Window } = await import('@wailsio/runtime')
    await Window.Minimise()
  } catch {}
}

export async function closeWindow(): Promise<void> {
  if (preview) return
  try {
    const { Window } = await import('@wailsio/runtime')
    await Window.Close()
  } catch {}
}
