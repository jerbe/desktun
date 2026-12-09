<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import Icon from './components/Icon.vue'
import TrafficChart from './components/TrafficChart.vue'
import { backend, preview } from './services/backend'
import { blankProfile, bytes, duration, phases } from './services/types'
import type { Profile, Settings, Snapshot } from './services/types'

type Page = 'overview' | 'profiles' | 'network' | 'logs' | 'settings'
const navigation: { id: Page; title: string; icon: string }[] = [
  { id: 'overview', title: '连接概览', icon: 'grid' }, { id: 'profiles', title: '代理配置', icon: 'server' },
  { id: 'network', title: '网络设置', icon: 'network' }, { id: 'logs', title: '日志与诊断', icon: 'logs' },
  { id: 'settings', title: '应用设置', icon: 'settings' },
]
const page = ref<Page>('overview')
const snapshot = ref<Snapshot>()
const selectedId = ref('')
const busy = ref('')
const loadError = ref('')
const toast = ref<{ message: string; error: boolean }>()
const now = ref(Date.now())
const profileDraft = ref<Profile>()
const bypassDraft = ref('')
const formError = ref('')
const deleteTarget = ref<Profile>()
const settingsDraft = ref<Settings>()
const networkBypassDraft = ref('')
const samples = ref<{ rx: number; tx: number }[]>([])
const logSearch = ref('')
const logLevel = ref('all')
const importInput = ref<HTMLInputElement>()
const modal = ref<HTMLElement>()
const testResults = reactive<Record<string, string>>({})
const connected = computed(() => snapshot.value?.status.phase === 'connected')
const unavailableStack = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!connected.value || !stack || stack.ipv4 === stack.ipv6) return ''
  return stack.ipv4 ? 'IPv6' : 'IPv4'
})
const stackLabel = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!connected.value || !stack) return 'IPv4 + IPv6'
  const families = [stack.ipv4 ? 'IPv4' : '', stack.ipv6 ? 'IPv6' : ''].filter(Boolean).join(' + ')
  return `${families} ${stack.check === 'tcp' ? 'TCP 已建连' : 'HTTPS 通过'}`
})
const stackWarning = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!stack || !unavailableStack.value) return ''
  const reason = unavailableStack.value === 'IPv6' ? stack.ipv6Error : stack.ipv4Error
  const check = stack.check === 'tcp' ? 'TCP 检查' : 'HTTPS 检查'
  const summary = reason ? `${unavailableStack.value} ${reason}` : `${unavailableStack.value} ${check}未通过`
  return stack.dnsFiltered ? `${summary}。多个站点复核后已启用代理 DNS 降级。` : `${summary}。`
})
const running = computed(() => !!snapshot.value && !['idle', 'failed', 'recoveryRequired'].includes(snapshot.value.status.phase))
const connectionBlocked = computed(() => !preview && !!snapshot.value?.config.profiles.length && !running.value && snapshot.value.status.phase !== 'recoveryRequired' && (!snapshot.value.coreReady || !snapshot.value.helperReady))
const selected = computed(() => snapshot.value?.config.profiles.find(profile => profile.id === selectedId.value))
const stateTitle = computed(() => phases[snapshot.value?.status.phase ?? 'idle'] ?? '状态更新中')
const activeProfile = computed(() => snapshot.value?.config.profiles.find(profile => profile.id === snapshot.value?.status.profileId))
const visibleLogs = computed(() => (snapshot.value?.logs ?? []).filter(entry =>
  (logLevel.value === 'all' || entry.level === logLevel.value) && entry.message.toLowerCase().includes(logSearch.value.toLowerCase()),
).slice().reverse())
const subtitle: Record<Page, string> = {
  overview: '连接你的代理，让网络尽在掌握。', profiles: '管理代理连接，为不同网络做好准备。',
  network: '设置流量路径、出口与域名解析方式。', logs: '追踪连接过程，快速定位网络问题。', settings: '按你的习惯，调整 DeskTun。',
}
let pollTimer: ReturnType<typeof setTimeout> | undefined
let toastTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false
const systemTheme = matchMedia('(prefers-color-scheme: dark)')
const copy = <Value,>(value: Value): Value => JSON.parse(JSON.stringify(value)) as Value

function notify(message: string, error = false) {
  toast.value = { message, error }
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { toast.value = undefined }, error ? 7500 : 4000)
}

async function refresh(resetSettings = false) {
  const value = await backend.snapshot()
  snapshot.value = value
  loadError.value = ''
  if (!value.config.profiles.some(profile => profile.id === selectedId.value)) selectedId.value = value.config.selectedId || value.config.profiles[0]?.id || ''
  if (!settingsDraft.value || resetSettings) {
    settingsDraft.value = copy(value.config.settings)
    networkBypassDraft.value = value.config.settings.bypassCIDRs.join('\n')
  }
  now.value = Date.now()
  samples.value = [...samples.value, { rx: value.status.rxRate, tx: value.status.txRate }].slice(-60)
}

async function poll() {
  try { await refresh() } catch { loadError.value = '无法连接桌面服务。请确认从 DeskTun 应用打开此界面。' }
  if (!disposed) pollTimer = setTimeout(poll, 1000)
}

async function run(key: string, action: () => Promise<unknown>, success = '') {
  if (busy.value) return false
  busy.value = key
  try { await action(); await refresh(); if (success) notify(success); return true }
  catch (error) { notify(error instanceof Error ? error.message : String(error), true); return false }
  finally { busy.value = '' }
}

async function toggleConnection() {
  if (running.value) { await run('connect', () => backend.disconnect()); return }
  if (snapshot.value?.status.phase === 'recoveryRequired') { await recover(); return }
  if (!snapshot.value?.config.profiles.length) { editProfile(); return }
  if (connectionBlocked.value) { notify(snapshot.value.helperError || snapshot.value.coreError, true); return }
  await run('connect', () => backend.connect(selectedId.value))
}

function editProfile(profile?: Profile, duplicate = false) {
  profileDraft.value = profile ? copy(profile) : blankProfile()
  if (duplicate) { profileDraft.value.id = ''; profileDraft.value.name += ' 副本'; profileDraft.value.hasPassword = false; profileDraft.value.credentialId = undefined }
  profileDraft.value.password = ''
  bypassDraft.value = profileDraft.value.upstreamBypass.join('\n')
  formError.value = ''
  nextTick(() => modal.value?.querySelector<HTMLInputElement>('input')?.focus())
}

const splitLines = (value: string) => value.split(/[\s,;]+/).map(item => item.trim()).filter(Boolean)

async function saveProfile() {
  if (!profileDraft.value || busy.value) return
  if (!profileDraft.value.name.trim() || !profileDraft.value.host.trim() || !Number.isInteger(profileDraft.value.port) || profileDraft.value.port < 1 || profileDraft.value.port > 65535) { formError.value = '请填写名称、代理地址与有效端口（1–65535）。'; return }
  profileDraft.value.upstreamBypass = splitLines(bypassDraft.value)
  busy.value = 'saveProfile'
  try { const saved = await backend.saveProfile(copy(profileDraft.value)); selectedId.value = saved.id; profileDraft.value = undefined; await refresh(); notify('代理配置已保存') }
  catch (error) { formError.value = error instanceof Error ? error.message : String(error) }
  finally { busy.value = '' }
}

async function removeProfile() {
  const profile = deleteTarget.value
  if (profile && await run('delete', () => backend.deleteProfile(profile.id), '配置已删除')) deleteTarget.value = undefined
}

async function testProxy(profile: Profile) {
  await run(`test-${profile.id}`, async () => {
    const result = await backend.testProxy(profile.id)
    testResults[profile.id] = `${result.latencyMs} ms · UDP ${result.udp ? '可用' : '未启用'}`
    notify(testResults[profile.id])
  })
}

async function saveSettings() {
  if (!settingsDraft.value) return
  settingsDraft.value.bypassCIDRs = splitLines(networkBypassDraft.value)
  if (await run('settings', () => backend.saveSettings(copy(settingsDraft.value!)), '设置已保存，下次连接时生效')) await refresh(true)
}

function download(name: string, contents: string, type = 'application/json') {
  const address = URL.createObjectURL(new Blob([contents], { type }))
  const anchor = document.createElement('a'); anchor.href = address; anchor.download = name; anchor.click()
  setTimeout(() => URL.revokeObjectURL(address), 1000)
}
async function exportConfig() { await run('export', async () => download('desktun-config.json', await backend.exportConfig()), '已导出配置，文件不包含密码') }
async function importConfig(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) await run('import', async () => { if (file.size > 1024 * 1024) throw new Error('配置文件不能超过 1 MiB'); await backend.importConfig(await file.text()) }, '配置已导入，请补充认证密码')
  input.value = ''
}
async function diagnostics() { await run('diagnostics', async () => download('desktun-diagnostics.json', await backend.diagnostics()), '诊断报告已导出，认证信息已脱敏') }
async function exportLogs() { download('desktun.log', (snapshot.value?.logs ?? []).map(entry => `${entry.time} [${entry.level}] ${entry.message}`).join('\n'), 'text/plain;charset=utf-8') }
async function recover() { await run('recover', () => backend.recover(), '恢复请求已完成，请查看当前状态') }

function applyTheme() {
  const theme = settingsDraft.value?.theme ?? 'system'
  document.documentElement.dataset.theme = theme === 'system' ? (systemTheme.matches ? 'dark' : 'light') : theme
}
watch(() => settingsDraft.value?.theme, applyTheme)
function keydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && !busy.value) { profileDraft.value = undefined; deleteTarget.value = undefined }
  if (event.key === 'Tab' && profileDraft.value && modal.value) {
    const elements = Array.from(modal.value.querySelectorAll<HTMLElement>('input,button,textarea,select')).filter(element => !element.hasAttribute('disabled'))
    const first = elements[0], last = elements.at(-1)
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
  }
}
onMounted(() => { poll(); systemTheme.addEventListener('change', applyTheme); document.addEventListener('keydown', keydown); applyTheme() })
onBeforeUnmount(() => { disposed = true; clearTimeout(pollTimer); clearTimeout(toastTimer); systemTheme.removeEventListener('change', applyTheme); document.removeEventListener('keydown', keydown) })
</script>

<template>
  <div class="workspace">
    <aside class="sidebar">
      <a class="brand" href="#" @click.prevent="page = 'overview'"><span class="brand-mark"><span></span><span></span><span></span></span><span>DeskTun<small>NETWORK WORKSPACE</small></span></a>
      <div class="nav-caption">工作空间</div>
      <nav aria-label="主导航"><button v-for="item in navigation" :key="item.id" :class="['nav-item', { active: page === item.id }]" :aria-current="page === item.id ? 'page' : undefined" @click="page = item.id"><Icon :name="item.icon"/><span>{{ item.title }}</span><span v-if="item.id === 'profiles' && snapshot?.config.profiles.length" class="nav-count">{{ snapshot.config.profiles.length }}</span></button></nav>
      <div class="sidebar-bottom"><div class="engine-status"><span :class="['dot', { live: connected }]"/><span>{{ connected ? '隧道正在运行' : '等待建立连接' }}</span></div><div class="sidebar-version"><span>DESKTUN</span><span>v{{ snapshot?.version ?? '0.1.0' }}</span></div></div>
    </aside>

    <div class="main-shell">
      <header class="topbar"><div class="breadcrumb">工作空间 <Icon name="chevron" :size="13"/><strong>{{ navigation.find(item => item.id === page)?.title }}</strong></div><div class="topbar-right"><span v-if="preview" class="badge amber">界面预览</span><span class="platform-tag">{{ snapshot?.platform ?? '桌面应用' }}</span><span :class="['status-tag', { online: connected }]"><span class="dot"/>{{ stateTitle }}</span></div></header>

      <main>
        <div class="page-heading"><div><span class="eyebrow">YOUR NETWORK, YOUR CONTROL</span><h1>{{ navigation.find(item => item.id === page)?.title }}</h1><p>{{ subtitle[page] }}</p></div><button v-if="page === 'overview' || page === 'profiles'" class="button primary" :disabled="running || !!busy" @click="editProfile()"><Icon name="plus" :size="17"/>添加代理</button><button v-if="page === 'logs'" class="button" :disabled="!!busy" @click="diagnostics"><Icon name="down" :size="16"/>导出诊断报告</button></div>

        <div v-if="loadError" class="notice error" role="alert"><Icon name="info"/><span>{{ loadError }}</span><button class="text-button" @click="poll">重试</button></div>
        <div v-if="snapshot?.status.error" class="notice error" role="alert"><Icon name="info"/><span>{{ snapshot.status.error }}</span><button v-if="snapshot.status.phase === 'recoveryRequired'" class="text-button" :disabled="!!busy" @click="recover">恢复网络</button></div>

        <template v-if="snapshot">
          <div v-if="snapshot.distribution === 'portable'" class="notice"><Icon name="shield" :size="18"/><span>绿色免安装版 · 配置目录：{{ snapshot.dataDirectory }}。连接时授权并自动准备受保护助手，无需运行安装脚本。密码仍保存在当前系统的凭据存储中。</span></div>
          <template v-if="page === 'overview'">
            <div v-if="!snapshot.helperReady && !preview" class="notice" role="alert"><Icon name="info" :size="18"/><span>{{ snapshot.helperError || '权限助手需要受保护的安装目录。请使用安装包安装 DeskTun 后，从开始菜单启动。' }}</span></div>
            <div v-if="!snapshot.coreReady" class="notice"><Icon name="info" :size="18"/><span>{{ snapshot.coreError }}</span></div>
            <div v-if="stackWarning" class="notice amber-notice" role="status">
              <Icon name="info" :size="18"/>
              <span>{{ stackWarning }}</span>
            </div>
            <section :class="['connection-card', { connected }]">
              <div class="connection-main"><div class="connection-icon"><Icon :name="connected ? 'shield' : 'power'" :size="36"/></div><div><div class="connection-label"><span :class="['dot', { live: connected }]"/>{{ stateTitle }}</div><h2>{{ connected ? (snapshot.status.stack?.check === 'tcp' ? '隧道正在运行' : '你的隧道已准备就绪') : running ? '正在准备你的连接' : '从一个可靠的连接开始' }}</h2><p>{{ connected ? `${activeProfile?.name ?? 'SOCKS5'} · ${snapshot.status.interface} → ${snapshot.status.tunName}` : running ? '请稍候，你可以随时取消并恢复网络设置。' : '选择 SOCKS5 代理，一键接管系统流量。' }}</p></div></div>
              <div class="connection-controls"><label class="visually-hidden" for="active-profile">选择代理配置</label><select id="active-profile" v-model="selectedId" :disabled="running || !!busy"><option value="" disabled>{{ snapshot.config.profiles.length ? '选择代理配置' : '尚未添加代理配置' }}</option><option v-for="profile in snapshot.config.profiles" :key="profile.id" :value="profile.id">{{ profile.name }}</option></select><button :class="['button connect-button', { disconnect: running }]" :disabled="!!busy || connectionBlocked" :title="connectionBlocked ? snapshot.helperError || snapshot.coreError : undefined" @click="toggleConnection"><Icon :name="running ? 'close' : 'power'" :size="18"/>{{ running ? (connected ? '断开连接' : '取消连接') : snapshot.status.phase === 'recoveryRequired' ? '恢复网络' : connectionBlocked ? '暂不可连接' : '连接隧道' }}</button></div>
              <div class="connection-footer"><span><Icon name="shield" :size="14"/>断开连接时恢复网络设置</span><span>SOCKS5 <span class="footer-divider">/</span> {{ stackLabel }} <span class="footer-divider">/</span> {{ snapshot.config.settings.dnsMode === 'proxy' ? '代理 DNS' : '系统 DNS' }}</span></div>
            </section>

            <div class="stat-grid"><section class="stat-card"><div class="stat-icon mint"><Icon name="down"/></div><div><span class="label">TUN 接收速率</span><strong>{{ bytes(snapshot.status.rxRate, true) }}</strong><small>累计 {{ bytes(snapshot.status.rxBytes) }}</small></div></section><section class="stat-card"><div class="stat-icon blue"><Icon name="up"/></div><div><span class="label">TUN 发送速率</span><strong>{{ bytes(snapshot.status.txRate, true) }}</strong><small>累计 {{ bytes(snapshot.status.txBytes) }}</small></div></section><section class="stat-card"><div class="stat-icon neutral"><Icon name="clock"/></div><div><span class="label">本次连接时长</span><strong>{{ connected ? duration(snapshot.status.since, now) : '00:00:00' }}</strong><small>{{ connected ? '连接持续运行中' : '建立连接后开始计时' }}</small></div></section></div>

            <section class="panel"><div class="panel-heading"><div><h3>实时流量</h3><p>最近 60 秒 · TUN 网卡统计</p></div><div class="chart-legend"><span><i class="legend-rx"/>接收</span><span><i class="legend-tx"/>发送</span><span class="badge">实时</span></div></div><TrafficChart :samples="samples"/></section>

            <div class="overview-bottom"><section class="panel"><div class="panel-heading"><h3>当前配置</h3><button class="text-button" @click="page = 'network'">网络设置 <Icon name="arrow" :size="15"/></button></div><div class="detail-list"><div><span>代理服务器</span><strong>{{ selected ? `${selected.host}:${selected.port}` : '尚未选择' }}</strong></div><div><span>出口网卡</span><strong>{{ snapshot.status.interface || snapshot.config.settings.interface || '自动选择' }}</strong></div><div><span>域名解析</span><strong>{{ snapshot.config.settings.dnsMode === 'proxy' ? '通过代理 · DoH' : '保留系统设置' }}</strong></div><div><span>局域网访问</span><strong>{{ snapshot.config.settings.bypassLAN ? '直连绕过' : '跟随隧道' }}</strong></div></div></section><section class="panel next-panel"><span class="small-icon"><Icon name="server" :size="22"/></span><h3>{{ snapshot.config.profiles.length ? '为每个网络，准备一个配置' : '添加你的第一个代理' }}</h3><p>保存常用的 SOCKS5 地址与认证信息，在不同连接之间轻松切换。</p><button class="text-button" @click="page = 'profiles'">管理代理配置 <Icon name="arrow" :size="16"/></button></section></div>

          </template>

          <template v-if="page === 'profiles'">
            <div class="toolbar"><span class="muted">{{ snapshot.config.profiles.length }} 个配置 · 同时运行一个隧道</span><div class="button-group"><button class="button small" :disabled="running || !!busy" @click="importInput?.click()"><Icon name="up" :size="15"/>导入</button><button class="button small" :disabled="!!busy" @click="exportConfig"><Icon name="down" :size="15"/>导出</button></div></div>
            <section v-if="!snapshot.config.profiles.length" class="panel empty-state"><span class="empty-icon"><Icon name="server" :size="36"/></span><h2>你的代理，从这里开始</h2><p>添加一个 SOCKS5 代理，保存地址与认证信息。</p><button class="button primary" @click="editProfile()"><Icon name="plus" :size="17"/>添加代理配置</button></section>
            <section v-else class="panel profile-list"><article v-for="profile in snapshot.config.profiles" :key="profile.id" class="profile-row"><div class="profile-avatar"><Icon name="server" :size="22"/></div><div class="profile-info"><h3>{{ profile.name }}<span class="badge">SOCKS5</span><span v-if="connected && snapshot.status.profileId === profile.id" class="badge green">使用中</span></h3><p>{{ profile.host }}:{{ profile.port }} <span>·</span> {{ profile.username ? '密码认证' : '无需认证' }}</p><small v-if="testResults[profile.id]" class="test-result">{{ testResults[profile.id] }}</small></div><div class="profile-actions"><button class="button small" :disabled="!!busy" @click="testProxy(profile)">{{ busy === `test-${profile.id}` ? '测试中…' : '测试连接' }}</button><button class="icon-button" title="复制配置" aria-label="复制配置" :disabled="running || !!busy" @click="editProfile(profile, true)"><Icon name="copy" :size="17"/></button><button class="icon-button" title="编辑配置" aria-label="编辑配置" :disabled="running || !!busy" @click="editProfile(profile)"><Icon name="edit" :size="17"/></button><button class="icon-button danger" title="删除配置" aria-label="删除配置" :disabled="running || !!busy" @click="deleteTarget = profile"><Icon name="trash" :size="17"/></button></div></article></section>
            <div class="notice"><Icon name="shield" :size="18"/><span>密码保存在系统凭据存储中。导出或复制配置时不包含密码；系统存储不可用时，密码仅用于本次会话。</span></div>
          </template>

          <template v-if="page === 'network' && settingsDraft">
            <form class="settings-form" @submit.prevent="saveSettings"><section class="panel form-panel"><div class="section-title"><Icon name="network"/><div><h3>隧道与出口</h3><p>IPv4 与 IPv6 流量同时接管，保护代理本身的出口。</p></div></div><div class="form-grid"><label>出口网卡<select v-model="settingsDraft.interface"><option value="">自动选择默认出口</option><option v-for="adapter in snapshot.interfaces.filter(item => item.up)" :key="adapter.index" :value="adapter.name">{{ adapter.name }}</option></select></label><label>MTU<input v-model.number="settingsDraft.mtu" type="number" min="1280" max="9000" required/><small>建议 1500；IPv6 至少需要 1280。</small></label><label>TUN IPv4 地址<input v-model.trim="settingsDraft.ipv4CIDR" required placeholder="198.18.0.1/30"/></label><label>TUN IPv6 地址<input v-model.trim="settingsDraft.ipv6CIDR" required placeholder="fd00:da7a::1/126"/></label></div></section>
            <section class="panel form-panel"><div class="section-title"><Icon name="globe"/><div><h3>域名解析</h3><p>默认使用经代理的 DoH，不依赖 SOCKS5 UDP 能力。</p></div></div><div class="choice-row"><label :class="['choice', { chosen: settingsDraft.dnsMode === 'proxy' }]"><input v-model="settingsDraft.dnsMode" type="radio" value="proxy"/><span><strong>通过代理解析</strong><small>本地 DNS 转发到 DoH 上游</small></span><span class="badge green">推荐</span></label><label :class="['choice', { chosen: settingsDraft.dnsMode === 'system' }]"><input v-model="settingsDraft.dnsMode" type="radio" value="system"/><span><strong>保留系统 DNS</strong><small>保留当前设置，解析可能直连</small></span></label></div><div v-if="settingsDraft.dnsMode === 'proxy'" class="form-grid"><label>DoH 上游地址<input v-model.trim="settingsDraft.dohURL" type="url" required/></label><label>DoH Bootstrap IP<input v-model.trim="settingsDraft.dohBootstrap" required/><small>经 SOCKS5 连接此 IP，并验证上游 HTTPS 域名。</small></label></div><div v-else class="notice amber-notice"><Icon name="info" :size="17"/>此模式保留系统解析行为，不能保证 DNS 查询经过隧道。</div></section>
            <section class="panel form-panel"><div class="section-title"><Icon name="shield"/><div><h3>绕过与连通性</h3><p>绕过地址直接使用物理出口，不经过代理。</p></div></div><label class="toggle-row"><span><strong>局域网直连</strong><small>保持打印机、NAS 等本地设备可访问</small></span><input v-model="settingsDraft.bypassLAN" type="checkbox" class="switch"/></label><label>自定义绕过 IP / CIDR<textarea v-model="networkBypassDraft" rows="4" placeholder="每行一个，例如 192.0.2.10/32"/><small>代理服务器地址会自动保护。本地代理的远端服务器在代理配置中填写。</small></label><label>连通性检查目标<input v-model.trim="settingsDraft.healthTarget" required placeholder="example.com:443"/><small>443 端口验证 HTTPS 响应。其他端口仅检查隧道内的 TCP 建连。</small></label></section><div class="form-footer"><span>{{ running ? '修改网络设置前请先断开连接。' : '设置将在下次连接时生效。' }}</span><button class="button primary" type="submit" :disabled="running || !!busy">{{ busy === 'settings' ? '保存中…' : '保存网络设置' }}</button></div></form>
          </template>

          <template v-if="page === 'logs'">
            <section class="panel"><div class="log-toolbar"><label class="search-field"><Icon name="search" :size="17"/><input v-model="logSearch" placeholder="搜索日志内容" aria-label="搜索日志"/></label><select v-model="logLevel" aria-label="日志级别"><option value="all">全部级别</option><option value="info">信息</option><option value="warn">警告</option><option value="error">错误</option></select><button class="button small" @click="exportLogs">导出日志</button></div><div class="log-list" aria-live="polite"><div v-if="!visibleLogs.length" class="empty-logs">暂无匹配的日志。</div><div v-for="(entry, index) in visibleLogs" :key="`${entry.time}-${entry.id}-${index}`" class="log-line"><time>{{ new Date(entry.time).toLocaleTimeString('zh-CN', { hour12: false }) }}</time><span :class="['log-level', entry.level]">{{ entry.level.toUpperCase() }}</span><span>{{ entry.message }}</span></div></div><div class="log-footer">保留最近 1000 条 · 认证信息自动脱敏</div></section><section class="panel recovery-card"><div><h3>网络恢复</h3><p>连接异常后，检查并恢复 DeskTun 尚未清理的网络变更。</p></div><button class="button" :disabled="running || !!busy" @click="recover"><Icon name="refresh" :size="17"/>恢复网络设置</button></section>
          </template>

          <template v-if="page === 'settings' && settingsDraft">
            <form class="settings-form" @submit.prevent="saveSettings"><section class="panel form-panel"><div class="section-title"><Icon name="settings"/><div><h3>外观与窗口</h3><p>为你的桌面工作方式做一点调整。</p></div></div><label>界面主题<select v-model="settingsDraft.theme"><option value="system">跟随系统</option><option value="light">浅色</option><option value="dark">深色</option></select></label><label>关闭窗口时<select v-model="settingsDraft.closeBehavior"><option value="hide">隐藏到系统托盘，保持连接</option><option value="quit">断开连接并退出应用</option></select><small>从托盘选择“退出”时，始终先断开并恢复网络。</small></label></section><section class="panel form-panel"><div class="section-title"><Icon name="info"/><div><h3>关于 DeskTun</h3><p>桌面隧道管理工具</p></div></div><div class="detail-list"><div><span>应用版本</span><strong>{{ snapshot.version }}</strong></div><div><span>转发核心</span><strong>tun2socks 2.7.0</strong></div><div><span>运行平台</span><strong>{{ snapshot.platform }}</strong></div><div><span>核心资源</span><strong>{{ snapshot.coreReady ? '已校验' : '未就绪' }}</strong></div><div><span>权限助手</span><strong>{{ snapshot.helperReady ? '已安装' : '需要安装包安装' }}</strong></div></div></section><div class="form-footer"><span>Go + Wails + Vue</span><button class="button primary" type="submit" :disabled="running || !!busy">保存应用设置</button></div></form>
          </template>
        </template>
        <div v-else-if="!loadError" class="loading-state"><span class="loading-spinner"/>正在连接桌面服务…</div>
        <footer class="page-footer"><span>DESKTUN <span class="footer-divider">/</span> 桌面隧道管理</span><span><span class="dot"/> 本地管理 · 凭据保护</span></footer>
      </main>
    </div>

    <input ref="importInput" class="visually-hidden" type="file" accept=".json,application/json" @change="importConfig"/>
    <Transition name="toast"><div v-if="toast" :class="['toast-message', { error: toast.error }]" role="status"><Icon :name="toast.error ? 'info' : 'check'" :size="19"/><span>{{ toast.message }}</span><button class="icon-button" aria-label="关闭通知" @click="toast = undefined"><Icon name="close" :size="15"/></button></div></Transition>

    <div v-if="profileDraft" class="modal-backdrop" @click.self="!busy && (profileDraft = undefined)"><section ref="modal" class="modal" role="dialog" aria-modal="true" aria-labelledby="profile-title"><div class="modal-heading"><div><span class="eyebrow">SOCKS5 PROXY</span><h2 id="profile-title">{{ profileDraft.id ? '编辑代理配置' : '添加代理配置' }}</h2></div><button class="icon-button" aria-label="关闭" :disabled="!!busy" @click="profileDraft = undefined"><Icon name="close"/></button></div><form @submit.prevent="saveProfile"><div class="modal-body"><label>配置名称<input v-model="profileDraft.name" placeholder="例如：日常连接" maxlength="100" required/></label><div class="form-grid address-grid"><label>代理地址<input v-model.trim="profileDraft.host" placeholder="127.0.0.1 或 proxy.example.com" required/></label><label>端口<input v-model.number="profileDraft.port" type="number" min="1" max="65535" required/></label></div><div class="form-grid"><label>用户名 <span class="optional">可选</span><input v-model="profileDraft.username" autocomplete="off"/></label><label>密码 <span class="optional">{{ profileDraft.hasPassword ? '留空保持已保存密码' : '可选' }}</span><input v-model="profileDraft.password" type="password" autocomplete="new-password"/></label></div><label v-if="profileDraft.hasPassword" class="checkbox-row"><input v-model="profileDraft.clearPassword" type="checkbox"/>移除已保存的密码</label><details class="advanced"><summary>本地代理与出口保护</summary><p>连接本机 SOCKS5 时，还需要避免其远端连接进入隧道。</p><label>上游服务器绕过地址<textarea v-model="bypassDraft" rows="3" placeholder="每行一个远端服务器 IP 或 CIDR"/></label><label class="checkbox-row"><input v-model="profileDraft.upstreamBound" type="checkbox"/>我已在上游代理中将出站绑定到物理网卡</label></details><div v-if="formError" class="notice error" role="alert">{{ formError }}</div></div><div class="modal-footer"><button type="button" class="button" :disabled="!!busy" @click="profileDraft = undefined">取消</button><button type="submit" class="button primary" :disabled="!!busy">{{ busy === 'saveProfile' ? '保存中…' : '保存配置' }}</button></div></form></section></div>
    <div v-if="deleteTarget" class="modal-backdrop"><section class="modal confirm-modal" role="dialog" aria-modal="true" aria-labelledby="delete-title"><div class="modal-body"><h2 id="delete-title">删除代理配置？</h2><p>将删除“{{ deleteTarget.name }}”及其已保存的凭据，此操作无法撤销。</p></div><div class="modal-footer"><button class="button" @click="deleteTarget = undefined">取消</button><button class="button danger-solid" :disabled="!!busy" @click="removeProfile">确认删除</button></div></section></div>
  </div>
</template>
