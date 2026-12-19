<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import Icon from './components/Icon.vue'
import TrafficChart from './components/TrafficChart.vue'
import { backend, closeWindow, minimiseWindow, preview } from './services/backend'
import { blankProfile, bytes, duration, phases } from './services/types'
import type { Profile, Settings, Snapshot } from './services/types'

type Page = 'overview' | 'profiles' | 'network' | 'logs' | 'settings'
const navigation: { id: Page; title: string; icon: string }[] = [
  { id: 'overview', title: '连接概览', icon: 'grid' },
  { id: 'profiles', title: '代理配置', icon: 'server' },
  { id: 'network', title: '网络设置', icon: 'network' },
  { id: 'logs', title: '日志与诊断', icon: 'logs' },
  { id: 'settings', title: '应用设置', icon: 'settings' },
]
const themes: { value: Settings['theme']; label: string; icon: string }[] = [
  { value: 'system', label: '跟随系统', icon: 'monitor' },
  { value: 'light', label: '浅色', icon: 'sun' },
  { value: 'dark', label: '深色', icon: 'moon' },
]
const closeModes: { value: Settings['closeBehavior']; label: string; icon: string }[] = [
  { value: 'hide', label: '最小化到托盘', icon: 'tray' },
  { value: 'quit', label: '退出', icon: 'power' },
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

const phase = computed(() => snapshot.value?.status.phase ?? 'idle')
const connected = computed(() => phase.value === 'connected')
const restoring = computed(() => phase.value === 'restoring')
const disconnecting = computed(() => busy.value === 'disconnect' || phase.value === 'stopping' || restoring.value)
const unavailableStack = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!connected.value || !stack || stack.ipv4 === stack.ipv6) return ''
  return stack.ipv4 ? (stack.ipv6Disabled ? '' : 'IPv6') : 'IPv4'
})
const stackLabel = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!connected.value || !stack) return 'IPv4/6'
  const families = [stack.ipv4 ? 'IPv4' : '', stack.ipv6 ? 'IPv6' : ''].filter(Boolean).join(' + ')
  return `${families}${stack.ipv6Disabled ? ' · IPv6 未启用' : ''} ${stack.check === 'tcp' ? 'TCP 已建连' : 'HTTPS 通过'}`
})
const stackWarning = computed(() => {
  const stack = snapshot.value?.status.stack
  if (!stack || !unavailableStack.value) return ''
  const reason = unavailableStack.value === 'IPv6' ? stack.ipv6Error : stack.ipv4Error
  const check = stack.check === 'tcp' ? 'TCP 检查' : 'HTTPS 检查'
  const summary = reason ? `${unavailableStack.value} ${reason}` : `${unavailableStack.value} ${check}未通过`
  return stack.dnsFiltered ? `${summary}（多个站点复核后已降级）` : summary
})
const running = computed(() => !!snapshot.value && !['idle', 'failed', 'recoveryRequired'].includes(snapshot.value.status.phase))
const connectionBlocked = computed(() => !preview && !!snapshot.value?.config.profiles.length && !running.value && snapshot.value.status.phase !== 'recoveryRequired' && (!snapshot.value.coreReady || !snapshot.value.helperReady))
const selected = computed(() => snapshot.value?.config.profiles.find(profile => profile.id === selectedId.value))
const stateTitle = computed(() => phases[disconnecting.value && !restoring.value ? 'stopping' : phase.value] ?? '更新中')
const activeProfile = computed(() => snapshot.value?.config.profiles.find(profile => profile.id === snapshot.value?.status.profileId))
const connectLabel = computed(() => {
  if (disconnecting.value) return stateTitle.value
  if (running.value) return connected.value ? '断开' : '取消连接'
  if (phase.value === 'recoveryRequired') return '恢复网络'
  return connectionBlocked.value ? '暂不可连接' : '连接隧道'
})
const connectIcon = computed(() => {
  if (restoring.value || phase.value === 'recoveryRequired') return 'refresh'
  if (running.value || disconnecting.value) return 'stop'
  return 'power'
})
const statusEyebrow = computed(() => {
  if (connected.value) return '隧道运行中'
  if (phase.value === 'recoveryRequired') return '需要恢复网络'
  if (running.value || disconnecting.value) return stateTitle.value
  return '隧道待机'
})
const visibleLogs = computed(() => (snapshot.value?.logs ?? []).filter(entry =>
  (logLevel.value === 'all' || entry.level === logLevel.value) && entry.message.toLowerCase().includes(logSearch.value.toLowerCase()),
).slice().reverse())
const currentTitle = computed(() => navigation.find(item => item.id === page.value)?.title ?? 'DeskTun')

let pollTimer: ReturnType<typeof setTimeout> | undefined
let toastTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false
const systemTheme = matchMedia('(prefers-color-scheme: dark)')
const copy = <Value,>(value: Value): Value => JSON.parse(JSON.stringify(value)) as Value

function notify(message: string, error = false) {
  toast.value = { message, error }
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { toast.value = undefined }, error ? 6500 : 2800)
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
  try { await refresh() } catch { loadError.value = '服务未连接' }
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
  if (disconnecting.value) return
  if (running.value) { await run('disconnect', () => backend.disconnect()); return }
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
  if (!profileDraft.value.name.trim() || !profileDraft.value.host.trim() || !Number.isInteger(profileDraft.value.port) || profileDraft.value.port < 1 || profileDraft.value.port > 65535) { formError.value = '名称、地址或端口无效（1–65535）'; return }
  profileDraft.value.upstreamBypass = splitLines(bypassDraft.value)
  busy.value = 'saveProfile'
  try { const saved = await backend.saveProfile(copy(profileDraft.value)); selectedId.value = saved.id; profileDraft.value = undefined; await refresh(); notify('已保存') }
  catch (error) { formError.value = error instanceof Error ? error.message : String(error) }
  finally { busy.value = '' }
}

async function removeProfile() {
  const profile = deleteTarget.value
  if (profile && await run('delete', () => backend.deleteProfile(profile.id), '已删除')) deleteTarget.value = undefined
}

async function testProxy(profile: Profile) {
  await run(`test-${profile.id}`, async () => {
    const result = await backend.testProxy(profile.id)
    testResults[profile.id] = `${result.latencyMs}ms · UDP ${result.udp ? '✓' : '×'}`
    notify(testResults[profile.id])
  })
}

async function saveSettings() {
  if (!settingsDraft.value) return
  settingsDraft.value.bypassCIDRs = splitLines(networkBypassDraft.value)
  if (await run('settings', () => backend.saveSettings(copy(settingsDraft.value!)), '设置已保存')) await refresh(true)
}

function download(name: string, contents: string, type = 'application/json') {
  const address = URL.createObjectURL(new Blob([contents], { type }))
  const anchor = document.createElement('a'); anchor.href = address; anchor.download = name; anchor.click()
  setTimeout(() => URL.revokeObjectURL(address), 1000)
}
async function exportConfig() { await run('export', async () => download('desktun-config.json', await backend.exportConfig()), '已导出') }
async function importConfig(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) await run('import', async () => { if (file.size > 1024 * 1024) throw new Error('超过 1 MiB'); await backend.importConfig(await file.text()) }, '已导入')
  input.value = ''
}
async function diagnostics() { await run('diagnostics', async () => download('desktun-diagnostics.json', await backend.diagnostics()), '已导出诊断') }
async function exportLogs() { download('desktun.log', (snapshot.value?.logs ?? []).map(entry => `${entry.time} [${entry.level}] ${entry.message}`).join('\n'), 'text/plain;charset=utf-8') }
async function recover() { await run('recover', () => backend.recover(), '已恢复') }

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
      <a class="brand" href="#" title="DeskTun" aria-label="DeskTun" @click.prevent="page = 'overview'">
        <span class="brand-badge">
          <span class="brand-mark"><span></span><span></span><span></span></span>
        </span>
        <span class="brand-copy">
          <strong>DeskTun</strong>
          <small class="mono">TUN · SOCKS5</small>
        </span>
      </a>

      <nav aria-label="主导航">
        <button
          v-for="item in navigation"
          :key="item.id"
          :class="['nav-item', { active: page === item.id }]"
          :title="item.title"
          :aria-label="item.title"
          :aria-current="page === item.id ? 'page' : undefined"
          @click="page = item.id"
        >
          <Icon :name="item.icon" :size="15"/>
          <span class="nav-label">{{ item.title }}</span>
          <span v-if="item.id === 'profiles' && snapshot?.config.profiles.length" class="nav-count">{{ snapshot.config.profiles.length }}</span>
        </button>
      </nav>

      <div class="sidebar-bottom">
        <div :class="['rail-status', { live: connected, warn: phase === 'recoveryRequired', busy: running && !connected }]">
          <span :class="['dot', { live: connected, warn: phase === 'recoveryRequired' }]" />
          <span class="rail-status-text">{{ stateTitle }}</span>
        </div>
      </div>
    </aside>

    <div class="main-shell">
      <header class="topbar">
        <div class="topbar-head">
          <h1 class="topbar-title">{{ currentTitle }}</h1>
          <span v-if="(running && !connected) || disconnecting || phase === 'recoveryRequired'" class="status-dot-tag busy">
            <span class="dot"/>{{ stateTitle }}
          </span>
        </div>
        <div class="topbar-actions">
          <button
            v-if="page === 'overview' || page === 'profiles'"
            class="icon-button primary-icon"
            title="添加代理"
            aria-label="添加代理"
            :disabled="running || !!busy"
            @click="editProfile()"
          ><Icon name="plus" :size="15"/></button>
          <button
            v-if="page === 'profiles'"
            class="icon-button"
            title="导入"
            aria-label="导入"
            :disabled="running || !!busy"
            @click="importInput?.click()"
          ><Icon name="up" :size="14"/></button>
          <button
            v-if="page === 'profiles'"
            class="icon-button"
            title="导出"
            aria-label="导出"
            :disabled="!!busy"
            @click="exportConfig"
          ><Icon name="down" :size="14"/></button>
          <button
            v-if="page === 'network'"
            class="icon-button primary-icon"
            type="submit"
            form="network-form"
            :title="running ? '断开后可保存' : '保存网络设置'"
            aria-label="保存网络设置"
            :disabled="running || !!busy"
          ><Icon name="save" :size="14"/></button>
          <button
            v-if="page === 'settings'"
            class="icon-button primary-icon"
            type="submit"
            form="settings-form"
            :title="running ? '断开后可保存' : '保存应用设置'"
            aria-label="保存应用设置"
            :disabled="running || !!busy"
          ><Icon name="save" :size="14"/></button>
          <button
            v-if="page === 'logs'"
            class="icon-button"
            title="导出日志"
            aria-label="导出日志"
            @click="exportLogs"
          ><Icon name="down" :size="14"/></button>
          <button
            v-if="page === 'logs'"
            class="icon-button"
            title="导出诊断报告"
            aria-label="导出诊断报告"
            :disabled="!!busy"
            @click="diagnostics"
          ><Icon name="diagnostic" :size="14"/></button>
          <button
            v-if="page === 'logs'"
            class="icon-button"
            title="恢复网络设置"
            aria-label="恢复网络设置"
            :disabled="running || !!busy"
            @click="recover"
          ><Icon name="refresh" :size="14"/></button>
          <span class="topbar-divider" aria-hidden="true" />
          <div class="window-controls" role="group" aria-label="窗口控制">
            <button
              type="button"
              class="win-btn"
              title="最小化"
              aria-label="最小化窗口"
              @click="minimiseWindow"
            ><Icon name="minus" :size="13"/></button>
            <button
              type="button"
              class="win-btn win-close"
              title="关闭"
              aria-label="关闭应用"
              @click="closeWindow"
            ><Icon name="close" :size="13"/></button>
          </div>
        </div>
      </header>

      <main :class="['stage', `stage-${page}`]">
        <div v-if="loadError" class="notice error" role="alert"><Icon name="info" :size="14"/><span>{{ loadError }}</span><button class="icon-button tiny" title="重试" aria-label="重试" @click="poll"><Icon name="refresh" :size="13"/></button></div>
        <div v-if="snapshot?.status.error" class="notice error" role="alert"><Icon name="info" :size="14"/><span>{{ snapshot.status.error }}</span><button v-if="snapshot.status.phase === 'recoveryRequired'" class="icon-button tiny" title="恢复网络" aria-label="恢复网络" :disabled="!!busy" @click="recover"><Icon name="refresh" :size="13"/></button></div>

        <template v-if="snapshot">
          <template v-if="page === 'overview'">
            <div v-if="!snapshot.helperReady && !preview" class="notice" role="alert"><Icon name="info" :size="14"/><span>{{ snapshot.helperError || '权限助手未就绪' }}</span></div>
            <div v-if="!snapshot.coreReady && !preview" class="notice"><Icon name="info" :size="14"/><span>{{ snapshot.coreError }}</span></div>
            <div v-if="stackWarning" class="notice amber-notice" role="status"><Icon name="info" :size="14"/><span>{{ stackWarning }}</span></div>

            <section :class="['connection-card', { connected, recovering: phase === 'recoveryRequired' }]">
              <div class="connection-body">
                <div class="connection-main">
                  <div class="connection-eyebrow">
                    <span :class="['dot', { live: connected, warn: phase === 'recoveryRequired' }]" />
                    <span>{{ statusEyebrow }}</span>
                  </div>
                  <div class="connection-meta">
                    <h2>{{ restoring ? '正在还原系统网络' : disconnecting ? '正在断开' : connected ? (activeProfile?.name ?? 'SOCKS5') : running ? stateTitle : (selected?.name ?? '无代理') }}</h2>
                    <p v-if="connected" class="mono">{{ snapshot.status.interface }} → {{ snapshot.status.tunName }}</p>
                    <p v-else-if="selected" class="mono">{{ selected.host }}:{{ selected.port }}</p>
                    <p v-else>点击右侧开关添加 SOCKS5 节点</p>
                  </div>
                  <div class="connection-controls">
                    <label class="visually-hidden" for="active-profile">选择代理配置</label>
                    <select id="active-profile" v-model="selectedId" :disabled="running || !!busy">
                      <option value="" disabled>未选择节点</option>
                      <option v-for="profile in snapshot.config.profiles" :key="profile.id" :value="profile.id">{{ profile.name }}</option>
                    </select>
                    <button
                      v-if="selected && !running"
                      class="icon-button subtle-btn"
                      title="编辑当前代理"
                      aria-label="编辑当前代理"
                      :disabled="!!busy"
                      @click="editProfile(selected)"
                    ><Icon name="edit" :size="14"/></button>
                  </div>
                </div>

                <div class="connection-action">
                  <button
                    :class="['connect-button', { disconnect: running || disconnecting, recover: phase === 'recoveryRequired', live: connected }]"
                    :disabled="!!busy || disconnecting || connectionBlocked"
                    :title="connectionBlocked ? (snapshot.helperError || snapshot.coreError || connectLabel) : connectLabel"
                    :aria-label="connectLabel"
                    @click="toggleConnection"
                  ><Icon :name="connectIcon" :size="20"/></button>
                </div>
              </div>

              <div class="connection-footer">
                <div class="footer-group">
                  <span class="meta-chip">{{ stackLabel }}</span>
                  <span class="meta-chip">{{ snapshot.config.settings.dnsMode === 'proxy' ? 'DoH' : '系统 DNS' }}</span>
                </div>
                <div class="footer-group">
                  <span class="meta-chip mono">{{ snapshot.status.interface || snapshot.config.settings.interface || '自动网卡' }}</span>
                  <span class="meta-chip">{{ snapshot.config.settings.bypassLAN ? 'LAN 直连' : '全局路由' }}</span>
                </div>
              </div>
            </section>

            <div class="stat-grid">
              <section class="stat-card stat-rx" title="接收速率 / 累计">
                <div class="stat-top">
                  <span class="stat-label">下行 RX</span>
                  <span class="stat-icon mint"><Icon name="down" :size="12"/></span>
                </div>
                <div class="stat-body">
                  <strong class="mono">{{ bytes(snapshot.status.rxRate, true) }}</strong>
                  <small class="mono">累计 {{ bytes(snapshot.status.rxBytes) }}</small>
                </div>
              </section>
              <section class="stat-card stat-tx" title="发送速率 / 累计">
                <div class="stat-top">
                  <span class="stat-label">上行 TX</span>
                  <span class="stat-icon blue"><Icon name="up" :size="12"/></span>
                </div>
                <div class="stat-body">
                  <strong class="mono">{{ bytes(snapshot.status.txRate, true) }}</strong>
                  <small class="mono">累计 {{ bytes(snapshot.status.txBytes) }}</small>
                </div>
              </section>
              <section class="stat-card stat-time" title="连接时长">
                <div class="stat-top">
                  <span class="stat-label">会话时长</span>
                  <span class="stat-icon neutral"><Icon name="clock" :size="12"/></span>
                </div>
                <div class="stat-body">
                  <strong class="mono">{{ connected ? duration(snapshot.status.since, now) : '00:00:00' }}</strong>
                  <small class="mono">{{ connected ? (snapshot.status.udp ? 'TCP + UDP' : 'TCP 模式') : '未建立会话' }}</small>
                </div>
              </section>
            </div>

            <section class="panel chart-panel">
              <TrafficChart :samples="samples"/>
            </section>
          </template>

          <template v-if="page === 'profiles'">
            <section v-if="!snapshot.config.profiles.length" class="panel empty-state">
              <span class="empty-icon"><Icon name="server" :size="22"/></span>
              <h2>暂无代理配置</h2>
              <p>添加一个 SOCKS5 节点即可接管系统全局流量</p>
              <button class="icon-button primary-icon" title="添加代理配置" aria-label="添加代理配置" @click="editProfile()"><Icon name="plus" :size="15"/></button>
            </section>
            <section v-else class="panel profile-list">
              <article
                v-for="profile in snapshot.config.profiles"
                :key="profile.id"
                :class="['profile-row', { selected: selectedId === profile.id }]"
                @click="!running && (selectedId = profile.id)"
              >
                <span :class="['profile-radio', { checked: selectedId === profile.id }]" aria-hidden="true" />
                <div class="profile-info">
                  <h3>
                    <span v-if="connected && snapshot.status.profileId === profile.id" class="dot live" title="使用中"/>
                    <span>{{ profile.name }}</span>
                    <Icon v-if="profile.username" name="lock" :size="12" title="已启用认证"/>
                  </h3>
                  <p class="mono">
                    {{ profile.host }}:{{ profile.port }}
                    <span v-if="testResults[profile.id]" class="test-result"> · {{ testResults[profile.id] }}</span>
                  </p>
                </div>
                <div class="profile-actions" @click.stop>
                  <button class="icon-button" title="测试连接" aria-label="测试连接" :disabled="!!busy" @click="testProxy(profile)"><Icon name="zap" :size="14"/></button>
                  <button class="icon-button" title="复制配置" aria-label="复制配置" :disabled="running || !!busy" @click="editProfile(profile, true)"><Icon name="copy" :size="14"/></button>
                  <button class="icon-button" title="编辑配置" aria-label="编辑配置" :disabled="running || !!busy" @click="editProfile(profile)"><Icon name="edit" :size="14"/></button>
                  <button class="icon-button danger" title="删除配置" aria-label="删除配置" :disabled="running || !!busy" @click="deleteTarget = profile"><Icon name="trash" :size="14"/></button>
                </div>
              </article>
            </section>
          </template>

          <template v-if="page === 'network' && settingsDraft">
            <form id="network-form" class="settings-form" @submit.prevent="saveSettings">
              <section class="panel form-panel">
                <div class="section-caption">虚拟网卡与地址</div>
                <label class="toggle-chip"><input v-model="settingsDraft.proxyIPv6" type="checkbox" class="switch"/>代理 IPv6</label>
                <p>默认只代理 IPv4；关闭时 IPv6 保持系统直连，修改后下次连接生效。</p>
                <div class="form-grid">
                  <label>网卡<select v-model="settingsDraft.interface"><option value="">自动</option><option v-for="adapter in snapshot.interfaces.filter(item => item.up)" :key="adapter.index" :value="adapter.name">{{ adapter.name }}</option></select></label>
                  <label>MTU<input v-model.number="settingsDraft.mtu" type="number" min="1280" max="9000" required/></label>
                  <label>TUN IPv4<input v-model.trim="settingsDraft.ipv4CIDR" class="mono" required placeholder="198.18.0.1/30"/></label>
                  <label>TUN IPv6<input :disabled="!settingsDraft.proxyIPv6" v-model.trim="settingsDraft.ipv6CIDR" class="mono" required placeholder="fd00:da7a::1/126"/></label>
                </div>
              </section>

              <section class="panel form-panel">
                <div class="section-caption">DNS 与分流策略</div>
                <div class="inline-bar">
                  <div class="seg-group" role="radiogroup" aria-label="DNS 模式">
                    <button
                      type="button"
                      :class="['seg-btn', { active: settingsDraft.dnsMode === 'proxy' }]"
                      title="代理 DNS (DoH)"
                      aria-label="代理 DNS (DoH)"
                      :aria-pressed="settingsDraft.dnsMode === 'proxy'"
                      @click="settingsDraft.dnsMode = 'proxy'"
                    ><Icon name="shield" :size="13"/><span>DoH</span></button>
                    <button
                      type="button"
                      :class="['seg-btn', { active: settingsDraft.dnsMode === 'system' }]"
                      title="系统 DNS"
                      aria-label="系统 DNS"
                      :aria-pressed="settingsDraft.dnsMode === 'system'"
                      @click="settingsDraft.dnsMode = 'system'"
                    ><Icon name="globe" :size="13"/><span>系统</span></button>
                  </div>
                  <label class="toggle-chip" title="局域网直连">
                    <input v-model="settingsDraft.bypassLAN" type="checkbox" class="switch"/>
                    <span>LAN 直连</span>
                  </label>
                  <label class="grow-field" aria-label="连通性检查"><input v-model.trim="settingsDraft.healthTarget" class="mono" required placeholder="example.com:443" title="连通性检查"/></label>
                </div>
                <div v-if="settingsDraft.dnsMode === 'proxy'" class="form-grid">
                  <label>DoH<input v-model.trim="settingsDraft.dohURL" class="mono" type="url" required/></label>
                  <label>Bootstrap<input v-model.trim="settingsDraft.dohBootstrap" class="mono" required/></label>
                </div>
                <label>绕过 CIDR<textarea v-model="networkBypassDraft" class="mono" rows="2" placeholder="10.0.0.0/8"/></label>
              </section>
            </form>
          </template>

          <template v-if="page === 'logs'">
            <section class="panel log-panel">
              <div class="log-toolbar">
                <label class="search-field"><Icon name="search" :size="14"/><input v-model="logSearch" placeholder="按关键字过滤运行日志…" aria-label="搜索日志"/></label>
                <button v-if="logSearch" class="icon-button tiny" title="清除" aria-label="清除" @click="logSearch = ''"><Icon name="close" :size="12"/></button>
                <select v-model="logLevel" aria-label="日志级别"><option value="all">ALL</option><option value="info">INFO</option><option value="warn">WARN</option><option value="error">ERR</option></select>
              </div>
              <div class="log-list" aria-live="polite">
                <div v-if="!visibleLogs.length" class="empty-logs">暂无匹配日志</div>
                <div v-for="(entry, index) in visibleLogs" :key="`${entry.time}-${entry.id}-${index}`" class="log-line">
                  <time>{{ new Date(entry.time).toLocaleTimeString('zh-CN', { hour12: false }) }}</time>
                  <span :class="['log-level', entry.level]">{{ entry.level.toUpperCase() }}</span>
                  <span>{{ entry.message }}</span>
                </div>
              </div>
            </section>
          </template>

          <template v-if="page === 'settings' && settingsDraft">
            <form id="settings-form" class="settings-form" @submit.prevent="saveSettings">
              <section class="panel form-panel">
                <div class="section-caption">外观与行为</div>
                <div class="pref-stack">
                  <div class="pref-row">
                    <div class="pref-label">
                      <strong>界面主题</strong>
                      <small>切换浅色、深色或自动适配系统</small>
                    </div>
                    <div class="seg-group" role="radiogroup" aria-label="界面主题">
                      <button
                        v-for="item in themes"
                        :key="item.value"
                        type="button"
                        :class="['seg-btn', { active: settingsDraft.theme === item.value }]"
                        :title="item.label"
                        :aria-label="item.label"
                        :aria-pressed="settingsDraft.theme === item.value"
                        @click="settingsDraft.theme = item.value"
                      ><Icon :name="item.icon" :size="13"/><span>{{ item.label }}</span></button>
                    </div>
                  </div>
                  <div class="pref-row">
                    <div class="pref-label">
                      <strong>关闭窗口</strong>
                      <small>决定点击关闭按钮时的应用动作</small>
                    </div>
                    <div class="seg-group" role="radiogroup" aria-label="关闭窗口">
                      <button
                        v-for="item in closeModes"
                        :key="item.value"
                        type="button"
                        :class="['seg-btn', { active: settingsDraft.closeBehavior === item.value }]"
                        :title="item.label"
                        :aria-label="item.label"
                        :aria-pressed="settingsDraft.closeBehavior === item.value"
                        @click="settingsDraft.closeBehavior = item.value"
                      ><Icon :name="item.icon" :size="13"/><span>{{ item.label }}</span></button>
                    </div>
                  </div>
                </div>
              </section>

              <section class="panel form-panel">
                <div class="section-caption">运行环境</div>
                <div class="detail-list">
                  <div><span>应用版本</span><strong class="mono">v{{ snapshot.version }}</strong></div>
                  <div><span>运行平台</span><strong class="mono">{{ snapshot.platform }}</strong></div>
                  <div><span>隧道核心</span><strong><i :class="['dot', { live: snapshot.coreReady }]"/> tun2socks</strong></div>
                  <div><span>权限助手</span><strong><i :class="['dot', { live: snapshot.helperReady }]"/> helper</strong></div>
                  <div v-if="snapshot.distribution === 'portable'" class="span-all" :title="snapshot.dataDirectory">
                    <span><Icon name="folder" :size="12"/> 便携目录</span>
                    <strong class="mono truncate">{{ snapshot.dataDirectory }}</strong>
                  </div>
                </div>
              </section>
            </form>
          </template>
        </template>
        <div v-else-if="!loadError" class="loading-state"><span class="loading-spinner"/></div>
      </main>
    </div>

    <input ref="importInput" class="visually-hidden" type="file" accept=".json,application/json" @change="importConfig"/>
    <Transition name="toast"><div v-if="toast" :class="['toast-message', { error: toast.error }]" role="status"><Icon :name="toast.error ? 'info' : 'check'" :size="14"/><span>{{ toast.message }}</span><button class="icon-button" aria-label="关闭通知" @click="toast = undefined"><Icon name="close" :size="12"/></button></div></Transition>

    <div v-if="profileDraft" class="modal-backdrop" @click.self="!busy && (profileDraft = undefined)">
      <section ref="modal" class="modal" role="dialog" aria-modal="true" aria-labelledby="profile-title">
        <div class="modal-heading">
          <h2 id="profile-title">{{ profileDraft.id ? '编辑代理' : '添加代理' }}</h2>
          <button class="icon-button" title="关闭" aria-label="关闭" :disabled="!!busy" @click="profileDraft = undefined"><Icon name="close" :size="15"/></button>
        </div>
        <form @submit.prevent="saveProfile">
          <div class="modal-body">
            <label>配置名称<input v-model="profileDraft.name" maxlength="100" required/></label>
            <div class="form-grid address-grid">
              <label>代理地址<input v-model.trim="profileDraft.host" class="mono" placeholder="127.0.0.1" required/></label>
              <label>端口<input v-model.number="profileDraft.port" class="mono" type="number" min="1" max="65535" required/></label>
            </div>
            <div class="form-grid">
              <label>用户名<input v-model="profileDraft.username" autocomplete="off"/></label>
              <label>
                密码
                <div class="input-action">
                  <input v-model="profileDraft.password" type="password" autocomplete="new-password" :placeholder="profileDraft.hasPassword ? '••••••' : ''"/>
                  <button
                    v-if="profileDraft.hasPassword"
                    type="button"
                    :class="['icon-button tiny', { danger: profileDraft.clearPassword, active: profileDraft.clearPassword }]"
                    title="清除已保存密码"
                    aria-label="清除密码"
                    :aria-pressed="!!profileDraft.clearPassword"
                    @click="profileDraft.clearPassword = !profileDraft.clearPassword"
                  ><Icon name="trash" :size="13"/></button>
                </div>
              </label>
            </div>
            <details class="advanced">
              <summary>绕过与绑定</summary>
              <label>上游绕过 CIDR<textarea v-model="bypassDraft" class="mono" rows="2" placeholder="10.0.0.0/8"/></label>
              <label class="checkbox-row"><input v-model="profileDraft.upstreamBound" type="checkbox"/>上游已绑定物理网卡</label>
            </details>
            <div v-if="formError" class="notice error" role="alert">{{ formError }}</div>
          </div>
          <div class="modal-footer">
            <button type="button" class="icon-button" title="取消" aria-label="取消" :disabled="!!busy" @click="profileDraft = undefined"><Icon name="close" :size="15"/></button>
            <button type="submit" class="icon-button primary-icon" title="保存配置" aria-label="保存配置" :disabled="!!busy"><Icon name="check" :size="15"/></button>
          </div>
        </form>
      </section>
    </div>

    <div v-if="deleteTarget" class="modal-backdrop" @click.self="!busy && (deleteTarget = undefined)">
      <section class="modal confirm-modal" role="dialog" aria-modal="true" aria-labelledby="delete-title">
        <div class="modal-body">
          <h2 id="delete-title">{{ deleteTarget.name }}</h2>
          <p class="confirm-hint">删除后无法恢复，确认移除该代理配置？</p>
        </div>
        <div class="modal-footer">
          <button class="icon-button" title="取消" aria-label="取消" @click="deleteTarget = undefined"><Icon name="close" :size="15"/></button>
          <button class="icon-button danger-solid" title="确认删除" aria-label="确认删除" :disabled="!!busy" @click="removeProfile"><Icon name="trash" :size="15"/></button>
        </div>
      </section>
    </div>
  </div>
</template>
