import { expect, test } from '@playwright/test'

test('真实 Go 服务绑定支持配置保存、导出和删除', async ({ page }) => {
  const failures: string[] = []
  page.on('pageerror', error => failures.push(error.message))
  await page.goto(process.env.DESKTUN_NATIVE_SERVER!)
  await expect(page.getByLabel('选择代理配置')).toBeVisible()
  await expect(page.getByRole('alert')).toContainText('权限助手尚未构建或安装')
  await page.getByRole('button', { name: '网络设置', exact: true }).click()
  const toggle = page.getByRole('checkbox', { name: '代理 IPv6', exact: true })
  await expect(toggle).not.toBeChecked()
  for (const enabled of [true, false]) {
    await toggle.setChecked(enabled)
    await page.getByRole('button', { name: '保存网络设置', exact: true }).click()
    await expect(page.getByRole('status')).toContainText('设置已保存')
    await page.reload()
    await page.getByRole('button', { name: '网络设置', exact: true }).click()
    await expect(toggle).toBeChecked({ checked: enabled })
  }
  await page.getByRole('button', { name: '连接概览', exact: true }).click()
  const debug = await page.evaluate(async () => {
    const runtimePath = '/wails/runtime.js'
    const { System } = await import(runtimePath)
    return (await System.Environment()).Debug
  })
  expect(debug).toBe(false)
  await page.getByRole('button', { name: '添加代理', exact: true }).click()
  await page.getByRole('dialog').getByLabel('配置名称').fill('Native bridge test')
  await page.getByRole('dialog').getByRole('button', { name: '保存配置' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByRole('button', { name: '暂不可连接', exact: true })).toBeDisabled()
  await page.getByRole('navigation').getByRole('button', { name: /^代理配置/ }).click()
  await expect(page.getByRole('heading', { name: 'Native bridge test' })).toBeVisible()
  const downloadEvent = page.waitForEvent('download')
  await page.getByRole('button', { name: '导出', exact: true }).click()
  const download = await downloadEvent
  expect(download.suggestedFilename()).toBe('desktun-config.json')
  await page.getByRole('button', { name: '删除配置' }).click()
  await page.getByRole('button', { name: '确认删除' }).click()
  await expect(page.getByRole('heading', { name: '暂无代理配置' })).toBeVisible()
  expect(failures).toEqual([])
})
