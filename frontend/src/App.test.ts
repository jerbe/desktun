import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.vue'
import { backend } from './services/backend'
import type { Snapshot } from './services/types'

vi.mock('./services/backend', () => ({ preview: false, backend: { snapshot: vi.fn(), saveProfile: vi.fn(), saveSettings: vi.fn(), connect: vi.fn(), disconnect: vi.fn(), recover: vi.fn() } }))
let wrapper: ReturnType<typeof mount> | undefined
let value: Snapshot

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
  value = {
    distribution: 'installed', dataDirectory: '',
    version: '0.1.0', platform: 'test', coreReady: true, helperReady: true, coreError: '', helperError: '', logs: [], interfaces: [],
    status: { phase: 'idle', sessionId: '', profileId: '', interface: '', tunName: '', since: '', error: '', rxBytes: 0, txBytes: 0, rxRate: 0, txRate: 0, udp: false },
    config: { schemaVersion: 1, selectedId: '', profiles: [], settings: { proxyIPv6: false, interface: '', mtu: 1500, ipv4CIDR: '198.18.0.1/30', ipv6CIDR: 'fd00:da7a::1/126', bypassLAN: true, bypassCIDRs: [], dnsMode: 'proxy', dohURL: 'https://resolver.test/dns-query', dohBootstrap: '192.0.2.1', healthTarget: 'example.com:443', theme: 'system', closeBehavior: 'hide' } },
  }
  vi.mocked(backend.snapshot).mockImplementation(async () => structuredClone(value))
})
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.unstubAllGlobals() })

describe('连接管理界面', () => {
  it('IPv6 主动关闭时显示未启用且不提示故障', async () => {
    value.status.phase = 'connected'
    value.status.stack = { ipv4: true, ipv6: false, ipv6Disabled: true, check: 'https', dnsFiltered: false }
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('.connection-footer').text()).toContain('IPv6 未启用')
    expect(wrapper.text()).not.toContain('IPv6 HTTPS 检查未通过')
  })
  it('IPv6 默认关闭，开启并保存后保留设置', async () => {
    vi.mocked(backend.saveSettings).mockImplementation(async settings => { value.config.settings = structuredClone(settings) })
    wrapper = mount(App); await flushPromises()
    await wrapper.get('[aria-label="网络设置"]').trigger('click')
    const toggle = wrapper.get('input[type="checkbox"]')
    expect((toggle.element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('input[placeholder="fd00:da7a::1/126"]').attributes('disabled')).toBeDefined()
    await toggle.setValue(true)
    expect(wrapper.get('input[placeholder="fd00:da7a::1/126"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('#network-form').trigger('submit'); await flushPromises()
    expect(backend.saveSettings).toHaveBeenCalledWith(expect.objectContaining({ proxyIPv6: true }))
    expect((wrapper.get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('IPv6 未通过检查时显示降级提示并允许断开', async () => {
    value.status.phase = 'connected'
    value.status.stack = { ipv4: true, ipv6: false, check: 'https', ipv6Error: 'TLS 握手失败：超时', dnsFiltered: true }
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('IPv6 TLS 握手失败')
    expect(wrapper.get('[role="status"]').text()).toContain('多个站点复核')
    expect(wrapper.get('.connection-footer').text()).toContain('IPv4 HTTPS 通过')
    await wrapper.get('.connect-button').trigger('click')
    expect(backend.disconnect).toHaveBeenCalledTimes(1)
  })
  it('自定义非 443 端口仅显示 TCP 建连结果', async () => {
    value.status.phase = 'connected'
    value.status.stack = { ipv4: true, ipv6: true, check: 'tcp', dnsFiltered: false }
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('.connection-footer').text()).toContain('IPv4 + IPv6 TCP 已建连')
    expect(wrapper.get('.connection-footer').text()).not.toContain('HTTPS 通过')
  })
  it('取消后立即切换图标按钮状态，恢复期间禁止重复操作', async () => {
    value.status.phase = 'preparing'
    let finish: (() => void) | undefined
    vi.mocked(backend.disconnect).mockImplementation(() => new Promise<void>(resolve => { finish = resolve }))
    wrapper = mount(App)
    await flushPromises()

    const button = wrapper.get('.connect-button')
    expect(button.text()).toBe('')
    expect(button.attributes('aria-label')).toBe('取消连接')
    await button.trigger('click')
    expect(button.attributes('aria-label')).toBe('正在断开')
    expect(button.attributes('disabled')).toBeDefined()

    value.status.phase = 'restoring'
    finish?.()
    await flushPromises()
    expect(wrapper.get('.connection-main h2').text()).toBe('正在还原系统网络')
    expect(button.attributes('aria-label')).toBe('恢复网络设置')
    expect(button.attributes('disabled')).toBeDefined()
    await button.trigger('click')
    expect(backend.disconnect).toHaveBeenCalledTimes(1)
  })
  it('便携版不在概览展示常驻横幅，在设置页展示数据目录并允许连接', async () => {
    value.distribution = 'portable'
    value.dataDirectory = 'D:\\DeskTun\\data'
    value.config.profiles = [{ id: 'a'.repeat(32), name: 'test', host: '127.0.0.1', port: 1080, username: '', hasPassword: false, upstreamBypass: [], upstreamBound: true }]
    wrapper = mount(App); await flushPromises()
    expect(wrapper.text()).not.toContain(value.dataDirectory)
    expect(wrapper.get('.connect-button').attributes('disabled')).toBeUndefined()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(backend.connect).toHaveBeenCalledTimes(1)
    await wrapper.get('[aria-label="应用设置"]').trigger('click')
    expect(wrapper.text()).toContain(value.dataDirectory)
  })
  it('空配置的连接按钮打开配置表单', async () => {
    wrapper = mount(App); await flushPromises()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    expect(backend.connect).not.toHaveBeenCalled()
  })
  it('保存失败保留表单并显示实际错误', async () => {
    vi.mocked(backend.saveProfile).mockRejectedValue(new Error('配置文件不可写'))
    wrapper = mount(App); await flushPromises(); await wrapper.get('.connect-button').trigger('click')
    const inputs = wrapper.findAll('.modal input')
    await inputs[0].setValue('日常连接')
    await wrapper.get('.modal form').trigger('submit'); await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('配置文件不可写')
  })
  it('未安装时提前显示助手的实际错误，且不被核心错误遮盖', async () => {
    value.helperReady = false
    value.helperError = '当前助手：D:\\Program Files\\DeskTop\\desktun-helper.exe；请使用 Setup 安装版或 ZIP 免安装版。'
    value.coreReady = false
    value.coreError = '核心资源尚未就绪'
    value.config.profiles = [{ id: 'a'.repeat(32), name: 'test', host: '127.0.0.1', port: 1080, username: '', hasPassword: false, upstreamBypass: [], upstreamBound: true }]
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain(value.helperError)
    expect(wrapper.text()).toContain(value.coreError)
    expect(wrapper.get('.connect-button').attributes('disabled')).toBeDefined()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(backend.connect).not.toHaveBeenCalled()
  })
  it('未安装时仍可添加代理配置', async () => {
    value.helperReady = false
    value.coreReady = false
    wrapper = mount(App); await flushPromises()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    expect(backend.connect).not.toHaveBeenCalled()
  })
  it.each(['authorizing', 'connected'])('环境未就绪时仍可取消或断开 %s 会话', async phase => {
    value.helperReady = false
    value.coreReady = false
    value.status.phase = phase
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('.connect-button').attributes('disabled')).toBeUndefined()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(backend.disconnect).toHaveBeenCalledTimes(1)
    expect(backend.connect).not.toHaveBeenCalled()
  })
  it('环境未就绪且没有代理配置时仍可请求恢复网络', async () => {
    value.helperReady = false
    value.coreReady = false
    value.status.phase = 'recoveryRequired'
    wrapper = mount(App); await flushPromises()
    expect(wrapper.get('.connect-button').attributes('aria-label')).toBe('恢复网络')
    expect(wrapper.get('.connect-button').attributes('disabled')).toBeUndefined()
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(backend.recover).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })
  it('连接提交期间阻止重复操作', async () => {
    value.config.profiles = [{ id: 'a'.repeat(32), name: 'test', host: '127.0.0.1', port: 1080, username: '', hasPassword: false, upstreamBypass: [], upstreamBound: true }]
    value.config.selectedId = value.config.profiles[0].id
    let finish: (() => void) | undefined
    vi.mocked(backend.connect).mockImplementation(() => new Promise<void>(resolve => { finish = resolve }))
    wrapper = mount(App); await flushPromises()
    await wrapper.get('.connect-button').trigger('click'); await wrapper.get('.connect-button').trigger('click')
    expect(backend.connect).toHaveBeenCalledTimes(1)
    expect(wrapper.get('.connect-button').attributes('disabled')).toBeDefined()
    value.status.phase = 'authorizing'; finish?.(); await flushPromises()
    expect(wrapper.get('.connect-button').attributes('aria-label')).toBe('取消连接')
    await wrapper.get('.connect-button').trigger('click'); await flushPromises()
    expect(backend.disconnect).toHaveBeenCalledTimes(1)
  })
})
