import { fixtureStream, snapshot } from './stream'
import { readFile } from 'node:fs/promises'
import type { Page, TestInfo } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { test, expect, choose } from './fixture'

async function nextStep(page: Page) {
  await page.getByRole('dialog').getByRole('button', { name: 'Next', exact: true }).click()
}

const loginOK = { result: 'authenticated', fingerprint: 'SHA256:' + 'A'.repeat(43), loginCheck: 'fixture-receipt' }

async function confirmSSH(page: Page, password: string) {
  await page.getByLabel('Confirm SSH password').fill(password)
  await nextStep(page)
  await expect(page.getByRole('dialog')).toContainText('Password login verified')
  await nextStep(page)
}

const repositoryURL = 'https://github.com/JustASquirrelinAround/PowerAcorn'

async function checkRepositoryLink(page: Page) {
  const link = page.getByRole('link', { name: /PowerAcorn GitHub repository/ })
  await expect(link).toHaveText('JustASquirrelinAround')
  await expect(link).toHaveAccessibleName(/^JustASquirrelinAround.*PowerAcorn GitHub repository/)
  await expect(link.locator('svg')).toBeVisible()
  const fits = await link.evaluate(anchor => {
    const text = document.createRange()
    text.selectNodeContents(anchor.firstChild!)
    const bounds = anchor.closest('.build-credit')!.getBoundingClientRect()
    return text.getClientRects().length === 1 && anchor.getBoundingClientRect().right <= bounds.right
  })
  expect(fits).toBe(true)
  await expect(link).toHaveAttribute('href', repositoryURL)
  await expect(link).toHaveAttribute('target', '_blank')
  await expect(link).toHaveAttribute('rel', 'noopener noreferrer')
}

async function checkFooterAlignment(page: Page) {
  const offset = await page.getByRole('contentinfo').locator('.copyright').evaluate(credit => {
    // Measure the text itself, since the link has a taller click target.
    function textCenter(element: Element) {
      const range = document.createRange()
      range.selectNodeContents(element.firstChild!)
      const { top, height } = range.getBoundingClientRect()
      return top + height / 2
    }
    return Math.abs(textCenter(credit) - textCenter(credit.querySelector('a')!))
  })
  expect(offset).toBeLessThanOrEqual(0.5)
}

async function primaryPage(page: Page, name: string) {
  const nav = page.getByRole('navigation', { name: 'PowerAcorn sections' })
  const select = nav.getByLabel('Go to')
  if (await select.isVisible()) await choose(select, name)
  else await nav.getByRole('button', { name, exact: true }).click()
}

async function openSettings(page: Page, name: string) {
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name, exact: true }).click()
}

async function setupViewport(page: Page, width: number) {
  await page.setViewportSize({ width, height: 900 })
  await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0)
}

async function captureSetup(page: Page, info: TestInfo, name: string, fullPage = true) {
  for (const width of [360, 768, 1280]) {
    await setupViewport(page, width)
    const file = name === 'first-ups-setup' && width === 1280 ? name : name + '-' + width
    await page.screenshot({ path: info.outputPath(file + '.png'), animations: 'disabled', fullPage })
  }
}

async function upsAction(page: Page, name: string | RegExp, action: string) {
  await page.getByRole('button', { name }).click()
  await page.getByRole('menuitem', { name: action, exact: true }).click()
}

async function openDeviceFlow(page: Page, name: string) {
  await primaryPage(page, 'UPS devices')
  if (name === 'Remember these UPS devices') {
    await expect(page.getByRole('button', { name })).toHaveCount(0)
    await page.getByRole('button', { name: 'Add a UPS', exact: true }).click()
  }
  await page.getByRole('button', { name, exact: true }).click()
}

async function openShutdown(page: Page, name: string) {
  if (!await page.getByRole('tablist', { name: 'Shutdown' }).isVisible()) await primaryPage(page, 'Shutdown')
  const tab = page.getByRole('tab', { name: new RegExp('^' + name) })
  await tab.click()
  await expect(tab).toHaveAttribute('aria-selected', 'true')
}

async function installedProfile(page: Page, names: Record<string, string>, version?: string) {
  await dashboardMode(page, 'installed', version)
  await page.route('**/api/v1/integration-token', route => route.fulfill({ json: { active: false } }))
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings: {
    batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [],
  } } }))
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: {} }))
  await page.route('**/api/v1/protected-devices/ssh-key', route => {
    const body = route.request().postDataJSON()
    expect(body.action).toBe('status')
    return route.fulfill({ json: body.purpose === 'password' ? { result: 'password-ready', revision: 'a'.repeat(32) } : { result: 'key-missing' } })
  })
  await page.route('**/api/v1/notifications/mail', route => route.fulfill({ json: { state: 'disabled' } }))
  await page.route('**/api/v1/access/activity', route => route.fulfill({ json: [] }))
  await page.route('**/api/v1/ups-names', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: names })
    const body = new URLSearchParams(route.request().postData() ?? '')
    const id = body.get('id')
    expect(id).toBe('poweracorn')
    names.poweracorn = body.get('name') ?? ''
    await route.fulfill({ status: 204 })
  })
  await page.route('**/api/v1/ups-inventory', route => route.fulfill({ json: [] }))
  await page.route('**/api/v1/access/sessions', route => route.fulfill({ json: [] }))
  await page.route('**/api/v1/system/http-monitor', route => route.fulfill({ json: { address: '', state: 'off', revision: 0 } }))
  await page.route('**/api/v1/system/monitor-access', route => route.fulfill({ json: { requireSignIn: false, revision: 0 } }))
  await page.route('**/api/v1/system/update-status', route => route.fulfill({ json: { automatic: true, beta: true } }))
  await page.route('**/api/v1/system/build', route => route.fulfill({ json: {
    version: '0.1.0-preview.24+0123456789ab', architecture: 'linux/amd64', toolchain: 'go1.27.4', sha256: 'ac'.repeat(32),
  } }))
  await page.route('**/api/v1/ups-setup/recover', route => route.fulfill({ json: { ready: true, health: { setup: 'clear' } } }))
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    automation: 'reachable', history: 'recording', setup: { setup: 'clear', server: 'active', monitor: 'inactive' },
  } }))
}

async function dashboardMode(page: Page, mode: 'installed' | 'guest', version = '0.1.0-preview.24+0123456789ab') {
  await fixtureStream(page)
  await page.route('**/assets/index-*.js', async route => {
    const response = await route.fetch()
    await route.fulfill({ response, body: `document.body.dataset.mode = '${mode}'; document.body.dataset.version = ${JSON.stringify(version)};\n${await response.text()}` })
  })
}

test('guest monitor uses the read-only stream and offers sign-in', async ({ page, signIn }, info) => {
  const privateRequests: string[] = []
  page.on('request', request => {
    if (request.url().includes('/protected-devices/shutdown')) privateRequests.push(request.url())
  })
  await dashboardMode(page, 'guest')
  await signIn(page)
  await page.goto('/#/automation')
  await expect(page.getByRole('heading', { name: 'UPS monitor' })).toBeVisible()
  await expect(page.getByRole('tablist')).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(page.locator('body')).toHaveAttribute('data-fixture-stream', '/api/v1/monitor/events')
  await snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'UPS 1', state: 'online', flags: 'OL', charge: 87, runtimeSeconds: 1200,
      readings: { 'output.voltage': 119.2, 'output.current': 2.2, 'battery.current': -1.4, 'ups.temperature': 33.1 } }],
  })
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  await expect(readings.getByRole('heading', { name: 'UPS 1' })).toBeVisible()
  await expect(readings.getByText('87%')).toBeVisible()
  await expect(readings.getByRole('progressbar', { name: 'Battery charge' })).toHaveAttribute('aria-valuenow', '87')
  await expect(readings.getByRole('progressbar', { name: 'Output load' })).toHaveCount(0)
  await expect(readings.getByRole('progressbar', { name: 'Estimated runtime' })).toHaveAttribute('aria-valuetext', '20 min')
  await expect(readings.getByRole('progressbar', { name: 'Estimated runtime' })).toHaveAccessibleDescription('')
  await expect(readings.locator('.gauge-label')).toHaveCount(0)
  expect(privateRequests).toEqual([])
  const help = readings.getByRole('button', { name: 'About estimated runtime' })
  await help.focus()
  await page.keyboard.press('Enter')
  const tip = page.getByRole('dialog', { name: 'Estimated runtime' })
  await expect(tip).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('Escape')
  await expect(help).toBeFocused()
  await expect(readings.getByText('119.2 V', { exact: true })).toBeVisible()
  await expect(readings.getByText('2.2 A', { exact: true })).toBeVisible()
  await expect(readings.getByText('-1.4 A', { exact: true })).toBeVisible()
  await expect(readings.getByText('33.1 °C', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/sign-in')
  await expect(page.getByRole('button', { name: 'Settings' })).toHaveCount(0)
  await expect(page.getByText('Device details', { exact: true })).toHaveCount(0)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  const credit = page.getByRole('contentinfo')
  await expect(credit).toContainText('© 2026 JustASquirrelinAround')
  await expect(credit).toContainText('v0.1.0-preview.24')
  await expect(credit).toContainText('Ref 0123456789ab')
  await checkRepositoryLink(page)
  await checkFooterAlignment(page)
  await captureSetup(page, info, 'guest-credit')
  await checkFooterAlignment(page)
  await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
  await expect(page.locator('.last-power').filter({ hasText: /UPS 1.*Online/ })).toBeVisible()
  await expect(page.getByText('119.2 V', { exact: true })).toHaveCount(0)
  await page.route('**/api/v1/monitor/snapshot', route => route.fulfill({ status: 401 }))
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('fixture-disconnect', { detail: { closed: true } })))
  await expect(page.getByRole('heading', { name: 'UPS readings are restricted' })).toBeVisible()
  await expect(page.getByText(/Last known power/)).toHaveCount(0)
  await expect(page.locator('.last-power')).toHaveCount(0)
})

test('runtime reference survives reloading during an outage and resets on utility power', async ({ page, signIn }, info) => {
  await dashboardMode(page, 'guest')
  await signIn(page)
  const feed = async (flags: 'OL' | 'OB', runtimeSeconds: number, runtimeReferenceSeconds?: number) => {
    await expect(page.locator('body')).toHaveAttribute('data-fixture-stream', '/api/v1/monitor/events')
    await snapshot(page, {
      source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
      devices: [{ id: 'UPS 1', state: flags === 'OL' ? 'online' : 'on battery', flags, runtimeSeconds, runtimeReferenceSeconds, charge: 85, loadPercent: 34 }],
    })
  }
  const bar = page.getByRole('progressbar', { name: 'Estimated runtime' })
  const marker = page.locator('.gauge-scale')
  const barOffsets = () => page.locator('.metrics').evaluate(metrics =>
    Array.from(metrics.querySelectorAll('.gauge'), gauge => gauge.getBoundingClientRect().top - metrics.getBoundingClientRect().top))
  for (const width of [1280, 768, 440, 360]) {
    await setupViewport(page, width)
    await feed('OL', 1620, 1620)
    await expect(bar).toHaveAttribute('aria-valuetext', '27 min')
    await expect(bar).toHaveAccessibleDescription('')
    await expect(marker).toHaveCount(0)
    const online = await barOffsets()
    if (width === 1280) await page.locator('.detail').screenshot({ path: info.outputPath('runtime-online.png') })
    await feed('OB', 1080, 1620)
    await expect(bar).toHaveAttribute('aria-valuetext', '18 min')
    await expect(marker).toHaveText('27 min before outage')
    await expect(marker).toBeVisible()
    expect(await barOffsets()).toEqual(online)
    const reading = (await page.getByText('18 min', { exact: true }).boundingBox())!
    expect((await marker.boundingBox())!.y).toBeGreaterThanOrEqual(reading.y + reading.height)
    if (width === 440) await page.locator('.detail').screenshot({ path: info.outputPath('runtime-narrow.png') })
  }
  await expect(bar).toHaveAttribute('aria-valuemax', '1620')
  await page.reload()
  await feed('OB', 1020, 1620)
  await expect(bar).toHaveAccessibleDescription('27 min before outage')
  await expect(bar).toHaveAttribute('aria-valuetext', '17 min')
  await page.getByRole('button', { name: 'About estimated runtime' }).click()
  await expect(page.getByRole('dialog', { name: 'Estimated runtime' })).toContainText('just before the power went out')
  await page.keyboard.press('Escape')
  await feed('OB', 2220, 1620)
  await expect(bar).toHaveAttribute('aria-valuemax', '2220')
  await feed('OL', 420, 420)
  await expect(marker).toHaveCount(0)
  await expect(bar).toHaveAccessibleDescription('')
  await expect(bar).toHaveAttribute('aria-valuemax', '420')
  await feed('OB', 720)
  await expect(bar).toHaveAccessibleDescription('Scale ends at 15 min')
})

test('shutdown markers follow active devices on the selected UPS', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Office UPS' })
  const plan = (trigger: string, limit: number, ups = 'rack') => ({ enabled: true, ups, threshold: { trigger, limit } })
  const states = {
    NAS: plan('runtime', 5), Gateway: plan('runtime', 4), Storage: plan('charge', 35),
    Workstation: plan('time-on-battery', 3), Switch: plan('low-battery', 0),
    Printer: { ...plan('charge', 50), enabled: false }, Desktop: plan('runtime', 90, 'desk'),
  }
  let available = true
  await page.route('**/api/v1/protected-devices/shutdown', route => {
    expect(route.request().method()).toBe('GET')
    return route.fulfill(available ? { json: states } : { status: 503 })
  })
  await signIn(page)
  const sample = (runtimeSeconds?: number, charge?: number) => snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
      { id: 'rack', state: 'on battery', flags: 'OB', runtimeReferenceSeconds: 1620, runtimeSeconds, charge, loadPercent: 34, inputVolts: 0 },
      { id: 'desk', state: 'online', flags: 'OL', runtimeSeconds: 3600, charge: 100 },
    ],
  })
  await sample(1080, 82)
  const key = page.getByRole('region', { name: 'Automatic shutdown' })
  const runtime = page.getByRole('progressbar', { name: 'Estimated runtime' })
  const selected = page.getByRole('region', { name: 'Selected UPS readings' })
  await expect(key.getByRole('listitem')).toHaveText([
    'Workstation · Shuts down after 3 min on battery', 'Switch · Shuts down when the UPS reports low battery',
  ])
  await expect(runtime).toHaveAttribute('aria-valuemax', '1620')
  await expect(runtime).toHaveAttribute('aria-valuetext', '18 min')
  await expect(key.getByRole('heading')).toHaveText('Automatic shutdown · 5 devices total')
  await expect(runtime).toHaveAccessibleDescription('27 min before outage Automatic shutdown on battery. NAS 5 min Gateway 4 min')
  await expect(page.getByRole('progressbar', { name: 'Battery charge' })).toHaveAccessibleDescription('Automatic shutdown on battery. Storage 35%')
  const captions = selected.locator('.gauge-label')
  const scale = selected.locator('.gauge-scale')
  const ticks = (label: string) => page.locator('.gauge').filter({ has: page.getByRole('progressbar', { name: label }) }).locator('i')
  await expect(ticks('Battery charge')).toHaveCount(1)
  await expect(ticks('Output load')).toHaveCount(0)
  // Keep simulated readings current while slow runners take each screenshot.
  const right = (box: { x: number; width: number }) => box.x + box.width
  for (const width of [1280, 768, 360]) {
    await setupViewport(page, width)
    await sample(1080, 82)
    await expect(ticks('Estimated runtime')).toHaveCount(1)
    await expect(captions.locator('.gauge-caption > span')).toHaveText(['Storage 35%', 'NAS 5 min', 'Gateway 4 min'])
    await expect(captions.last().locator('.visually-hidden')).toHaveCount(0)
    await expect(scale).toContainText('27 min')
    // Each device in a shared band has its own line and unit.
    const caption = captions.last().locator('.gauge-caption')
    const entries = caption.locator('bdi')
    await expect(entries).toHaveCount(2)
    const connector = captions.last().locator('.gauge-elbow')
    await expect(connector).toHaveCount(1)
    expect(await connector.evaluate(node => parseFloat(getComputedStyle(node).borderLeftWidth))).toBeGreaterThanOrEqual(1.5)
    expect(await caption.evaluate(label => label.scrollWidth <= label.clientWidth)).toBe(true)
    for (const entry of await entries.all()) {
      const onOneLine = await entry.evaluate(name => {
        const range = document.createRange()
        range.selectNodeContents(name.parentElement!)
        return range.getBoundingClientRect().height <= Math.ceil(parseFloat(getComputedStyle(name).lineHeight))
      })
      expect(onOneLine).toBe(true)
    }
    const line = (await scale.locator('.scale-line').boundingBox())!
    expect(line.width).toBeGreaterThanOrEqual(2)
    const bar = (await runtime.boundingBox())!
    expect(Math.abs(line.x + line.width / 2 - right(bar))).toBeLessThan(1)
    expect(Math.abs(line.y + line.height - bar.y)).toBeLessThan(1)
    expect((await caption.boundingBox())!.y).toBeGreaterThan(bar.y + bar.height)
    await page.screenshot({ path: info.outputPath('markers-' + width + '.png'), fullPage: true })
  }
  expect((await new AxeBuilder({ page }).include('.detail').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  states.Storage.threshold.limit = 80
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(captions.first()).toHaveText('Storage 80%')
  const storage = captions.first().locator('.gauge-caption')
  const chargeTick = ticks('Battery charge')
  const chargeBar = selected.getByRole('progressbar', { name: 'Battery charge' })
  for (const width of [1280, 768, 360]) {
    await setupViewport(page, width)
    await sample(1080, 82)
    const label = (await storage.boundingBox())!
    const tick = (await chargeTick.boundingBox())!
    expect(label.x).toBeLessThan(tick.x)
    expect(right(label)).toBeGreaterThan(tick.x)
    expect(right(label)).toBeLessThanOrEqual(right((await chargeBar.boundingBox())!))
    await selected.screenshot({ path: info.outputPath('charge-80-' + width + '.png') })
  }
  states.Storage.threshold.limit = 35
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(captions.first()).toHaveText('Storage 35%')
  await sample(301, 25)
  await expect(runtime).toHaveAttribute('aria-valuetext', '>5 min')
  await sample(300, 25)
  await expect(runtime).toHaveAttribute('aria-valuetext', '5 min')
  await sample(240, 20)
  await expect(runtime).toHaveAttribute('aria-valuenow', '240')
  await expect(runtime).toHaveAttribute('aria-valuemax', '1620')
  const marker = ticks('Estimated runtime').first()
  expect(await marker.evaluate(tick => parseFloat(tick.style.left))).toBeCloseTo(100 * 4.5 / 27)
  await sample(2160, 20)
  await expect(runtime).toHaveAttribute('aria-valuemax', '2160')
  await expect(runtime).toHaveAttribute('aria-valuetext', '36 min')
  await expect(scale).toContainText('27 min')
  await expect(scale.locator('.scale-line')).toHaveAttribute('style', /left: 75%/)
  await selected.screenshot({ path: info.outputPath('runtime-expanded.png') })
  await sample(1500, 19)
  await expect(runtime).toHaveAttribute('aria-valuemax', '2160')
  await expect(scale).toContainText('27 min')
  await sample()
  await expect(selected.getByRole('progressbar')).toHaveCount(1)
  await expect(selected.locator('.gauge i')).toHaveCount(0)
  await expect(scale).toHaveCount(0)
  await expect(key.getByRole('listitem')).toHaveText([
    'NAS · Shuts down at 5 min remaining', 'Gateway · Shuts down at 4 min remaining', 'Storage · Shuts down at 35% charge',
    'Workstation · Shuts down after 3 min on battery', 'Switch · Shuts down when the UPS reports low battery',
  ])
  await page.getByRole('button', { name: /Office UPS/ }).click()
  await expect(captions).toHaveText(['Desktop 90 min'])
  await expect(scale).toHaveCount(0)
  await expect(runtime).toHaveAccessibleDescription('Automatic shutdown on battery. Desktop 90 min')
  await expect(runtime).toHaveAttribute('aria-valuemax', '7200')
  await expect(ticks('Estimated runtime')).toHaveAttribute('style', /left: 75%/)
  states.Gateway.threshold.limit = 5
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await page.getByRole('button', { name: /Server rack UPS/ }).click()
  await sample(60, 10)
  await expect(scale).toContainText('27 min')
  await expect(ticks('Estimated runtime')).toHaveCount(1)
  await expect(captions.locator('.gauge-caption > span')).toHaveText(['Storage 35%', 'Gateway 5 min', 'NAS 5 min'])
  states.Gateway.threshold.limit = 10
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(ticks('Estimated runtime')).toHaveCount(2)
  await expect(captions).toHaveText(['Storage 35%', 'Gateway 10 min', 'NAS 5 min'])
  Object.assign(states.Storage.threshold, { secondaryTrigger: 'runtime', secondaryLimit: 15 })
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(captions).toHaveText(['Storage 35%', 'Storage 15 min', 'Gateway 10 min', 'NAS 5 min'])
  await expect(key.getByRole('listitem').filter({ hasText: 'Storage' })).toHaveText(['Storage · Shuts down at 35% charge or at 15 min remaining'])
  await expect(key.getByRole('heading')).toContainText('5 devices')
  available = false
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(selected.getByText('Shutdown settings unavailable.')).toBeVisible()
  await expect(selected.locator('.gauge i')).toHaveCount(0)
  await expect(key).toHaveCount(0)
  await expect(runtime).toBeVisible()
})

test('shutdown markers connect the 51-minute example to the right devices', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const at = (limit: number) => ({ enabled: true, ups: 'rack', threshold: { trigger: 'runtime', limit } })
  const plans: Record<string, ReturnType<typeof at>> = { 'Dream Machine': at(5), 'UniFi NAS': at(8) }
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: plans }))
  await signIn(page)
  const refresh = () => snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL', runtimeSeconds: 3060, runtimeReferenceSeconds: 3060, charge: 100, loadPercent: 18 }],
  })
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  const runtime = readings.getByRole('progressbar', { name: 'Estimated runtime' })
  const labels = readings.locator('.gauge-label')
  const marks = readings.locator('.gauge i')
  for (const width of [1440, 1280, 768, 440, 360, 320]) {
    await refresh()
    await setupViewport(page, width)
    await expect(runtime).toHaveAttribute('aria-valuemax', '3060')
    await expect(labels).toHaveText(['UniFi NAS 8 min', 'Dream Machine 5 min'])
    await expect(marks).toHaveCount(2)
    await expect(readings.getByRole('region', { name: 'Automatic shutdown' })).toHaveCount(0)
    await expect(runtime).toHaveAccessibleDescription('Automatic shutdown on battery. UniFi NAS 8 min Dream Machine 5 min')
    const bar = (await runtime.boundingBox())!
    for (const [row, minutes] of [8, 5].entries()) {
      const mark = (await marks.nth(row).boundingBox())!
      const elbow = (await labels.nth(row).locator('.gauge-elbow').boundingBox())!
      // The connector points at the first line of a name, even if the
      // host's system font wraps it onto a second line.
      const name = await labels.nth(row).locator('bdi').evaluate(node => {
        const { x, y, height } = node.getClientRects()[0]
        return { x, y, height }
      })
      const center = mark.x + mark.width / 2
      expect(Math.abs(center - (bar.x + bar.width * minutes / 51))).toBeLessThan(1)
      expect(Math.abs(elbow.x + 1 - center)).toBeLessThan(1)
      expect(name.x - (elbow.x + elbow.width)).toBeGreaterThan(0)
      expect(name.x - (elbow.x + elbow.width)).toBeLessThan(8)
      expect(Math.abs(elbow.y + elbow.height - (name.y + name.height / 2))).toBeLessThan(3)
    }
    const stem = (await readings.locator('.gauge-stem').boundingBox())!
    const lower = (await labels.last().locator('.gauge-elbow').boundingBox())!
    expect(Math.abs(stem.y + stem.height - lower.y)).toBeLessThan(1)
    expect(Math.abs(stem.x - lower.x)).toBeLessThan(1)
    await readings.screenshot({ path: info.outputPath('shutdown-lines-' + width + '.png') })
  }
  await refresh()
  plans['UniFi NAS'] = at(45)
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(labels.first()).toHaveText('UniFi NAS 45 min')
  await expect(readings.locator('.gauge-leaders path')).toHaveCount(2)
  await readings.screenshot({ path: info.outputPath('spread.png') })
  plans['Long device name spanning more than one line'] = at(27)
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(labels).toHaveCount(3)
  for (const width of [768, 360]) {
    await refresh()
    await setupViewport(page, width)
    const middle = (await labels.nth(1).boundingBox())!
    const last = (await labels.last().boundingBox())!
    expect(middle.height).toBeGreaterThan(last.height)
    expect(last.y).toBeGreaterThanOrEqual(middle.y + middle.height - 1)
    const stem = (await readings.locator('.gauge-stem').last().boundingBox())!
    expect(Math.abs(stem.y + stem.height - last.y)).toBeLessThan(1)
    await readings.screenshot({ path: info.outputPath('dense-' + width + '.png') })
  }
  expect((await new AxeBuilder({ page }).include('.detail').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
})

test('shutdown markers wrap at spaces and keep long device names readable', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const at = (limit: number, trigger = 'runtime') => ({ enabled: true, ups: 'rack', threshold: { trigger, limit } })
  const plans: Record<string, ReturnType<typeof at>> = {
    'Office Workstation': at(45), 'Server Room Infrastructure': at(27), 'Dream Machine': at(5),
  }
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: plans }))
  await signIn(page)
  await snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL', runtimeSeconds: 3060, runtimeReferenceSeconds: 3060, charge: 100, loadPercent: 18 }],
  })
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  const captions = readings.locator('.gauge-caption')
  await expect(captions).toHaveCount(3)
  for (const width of [768, 720, 1024, 1280, 1440, 360, 320]) {
    await setupViewport(page, width)
    await readings.screenshot({ path: info.outputPath('long-' + width + '.png') })
    const split = await captions.locator('bdi, strong').evaluateAll(nodes => nodes.flatMap(node => {
      const text = node.firstChild!
      const range = document.createRange()
      return Array.from(text.textContent!.matchAll(/[^ ]+/g)).filter(match => {
        range.setStart(text, match.index)
        range.setEnd(text, match.index + match[0].length)
        return range.getClientRects().length > 1
      }).map(match => match[0])
    }))
    expect.soft(split, 'Broken words at ' + width).toEqual([])
    await expect(captions.first()).toBeVisible()
  }

  const network = 'NetworkStorageArray01'
  delete plans['Server Room Infrastructure']
  plans[network] = at(27)
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await setupViewport(page, 720)
  await refresh()
  const section = readings.getByRole('region', { name: 'Automatic shutdown' })
  const runtime = readings.getByRole('progressbar', { name: 'Estimated runtime' })
  await expect(section.getByRole('listitem')).toHaveText([
    'Office Workstation · Shuts down at 45 min remaining', network + ' · Shuts down at 27 min remaining', 'Dream Machine · Shuts down at 5 min remaining',
  ])
  await expect(runtime).toHaveAccessibleDescription('Automatic shutdown on battery. 3 devices · 5 to 45 min')
  await expect(captions.first()).toBeHidden()
  await readings.screenshot({ path: info.outputPath('unbroken-720.png') })

  // Stacking the metrics on a phone gives each name more room.
  await setupViewport(page, 440)
  await expect(section).toHaveCount(0)
  await expect(captions.nth(1)).toBeVisible()
  await expect(captions.nth(1)).toHaveText(network + ' 27 min')
  await setupViewport(page, 720)
  await expect(section).toBeVisible()
  delete plans[network]
  plans.Storage = at(27)
  await refresh()
  await expect(section).toHaveCount(0)
  await expect(captions.nth(1)).toHaveText('Storage 27 min')

  // A single oversized charge label should leave runtime labels alone.
  // Use a name wider than the whole charge column, even with the narrower Nunito Sans glyphs.
  const controller = 'ServerRoomNetworkStorageArrayController01'
  plans[controller] = at(80, 'charge')
  await refresh()
  await expect(section.getByRole('listitem')).toHaveText([controller + ' · Shuts down at 80% charge'])
  await expect(readings.getByRole('progressbar', { name: 'Battery charge' }))
    .toHaveAccessibleDescription('Automatic shutdown on battery. 1 device · 80%')
  await expect(captions.filter({ visible: true })).toHaveCount(3)
})

test('shutdown markers summarize crowded bars and list their exact settings', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const at = (trigger: 'charge' | 'runtime', limit: number) => ({ enabled: true, ups: 'rack', threshold: { trigger, limit } })
  const settings: Record<string, ReturnType<typeof at>> = {
    Storage: at('runtime', 8), Server: at('runtime', 6), Gateway: at('runtime', 3),
    Office: at('charge', 50), Desk: at('charge', 30),
  }
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: settings }))
  await signIn(page)
  const sample = (runtimeSeconds?: number) => snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'on battery', flags: 'OB', runtimeSeconds, runtimeReferenceSeconds: 1800, charge: 80, loadPercent: 18 }],
  })
  const refresh = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await sample(900)
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  const runtime = readings.getByRole('progressbar', { name: 'Estimated runtime' })
  const charge = readings.getByRole('progressbar', { name: 'Battery charge' })
  const section = readings.getByRole('region', { name: 'Automatic shutdown' })
  const details = section.getByRole('listitem')
  const summaries = readings.locator('.gauge-summary')
  await expect(readings.locator('.gauge-caption bdi')).toHaveCount(5)
  await expect(section).toHaveCount(0)
  settings.Backup = at('runtime', 8)
  await refresh()
  const list = ['Backup · Shuts down at 8 min remaining', 'Storage · Shuts down at 8 min remaining', 'Server · Shuts down at 6 min remaining', 'Gateway · Shuts down at 3 min remaining']
  await expect(details).toHaveText(list)
  await expect(section.getByRole('heading')).toHaveText('Automatic shutdown · 6 devices total')
  await expect(runtime).toHaveAccessibleDescription('30 min before outage Automatic shutdown on battery. 4 devices · 3 to 8 min')
  await expect(readings.locator('.gauge-caption bdi')).toHaveText(['Office', 'Desk'])
  await expect(summaries).toHaveCount(1)
  for (const width of [1440, 768, 440, 360, 320]) {
    await setupViewport(page, width)
    await expect(summaries).toContainText('4 devices · 3 to 8 min')
    const heading = section.getByRole('heading')
    expect(await heading.evaluate(node => node.clientHeight < 2 * parseFloat(getComputedStyle(node).lineHeight))).toBe(true)
    expect(await summaries.evaluate(node => node.clientHeight < 2 * parseFloat(getComputedStyle(node).lineHeight))).toBe(true)
    expect(await runtime.evaluate(node => node.clientWidth)).toBeGreaterThan(170)
    await readings.screenshot({ path: info.outputPath('summary-' + width + '.png') })
  }
  settings.Lab = at('charge', 20)
  settings.Camera = at('charge', 40)
  await refresh()
  await expect(charge).toHaveAccessibleDescription('Automatic shutdown on battery. 4 devices · 20% to 50%')
  await expect(details).toHaveText([...list, 'Office · Shuts down at 50% charge', 'Camera · Shuts down at 40% charge', 'Desk · Shuts down at 30% charge', 'Lab · Shuts down at 20% charge'])
  await expect(readings.locator('.gauge-elbow')).toHaveCount(0)
  for (const device of Object.values(settings)) {
    if (device.threshold.trigger === 'runtime') device.threshold.limit = 5
  }
  await refresh()
  await expect(summaries.last()).toContainText('4 devices · 5 min')
  await expect(details).toHaveCount(8)
  await sample()
  await expect(runtime).toHaveCount(0)
  await expect(summaries).toHaveCount(1)
  await expect(details).toHaveCount(8)
  expect((await new AxeBuilder({ page }).include('.detail').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
})

test('a disconnected driver leaves the other UPS readings current', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Desk UPS' })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await signIn(page)
  const fresh = { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'on battery', flags: 'OB', charge: 78, runtimeSeconds: 960, inputVolts: 120.3, loadPercent: 20 },
    { id: 'desk', state: 'online', flags: 'OL', charge: 65, runtimeSeconds: 480, inputVolts: 119.4, loadPercent: 18 },
  ] }
  const someUnavailable = { ...fresh, devices: [fresh.devices[0], { ...fresh.devices[1], quality: 'driver-disconnected' }] }
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  const devices = page.getByRole('region', { name: 'Device selection' })
  await snapshot(page, fresh)
  await expect(devices.getByRole('button', { name: /Desk UPS/ })).toBeVisible()
  await expect(page).toHaveTitle('UPS monitor · PowerAcorn')
  await devices.getByRole('button', { name: /Desk UPS/ }).click()
  await expect(readings.getByText('65%')).toBeVisible()
  await snapshot(page, someUnavailable)
  await expect(page.getByRole('status')).toHaveText('Some UPS readings unavailable')
  await expect(readings.getByText('Driver disconnected')).toBeVisible()
  await expect(readings.locator('.last-power').filter({ hasText: /Desk UPS.*Online/ })).toBeVisible()
  await expect(readings.getByText('65%')).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-one-driver-unavailable.png') })
  await devices.getByRole('button', { name: /Server rack UPS/ }).click()
  await expect(readings.getByText('78%')).toBeVisible()
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.screenshot({ path: info.outputPath('desktop-one-driver-unavailable.png') })
  await snapshot(page, fresh)
  await devices.getByRole('button', { name: /Desk UPS/ }).click()
  await expect(readings.getByText('65%')).toBeVisible()
  expect(errors).toEqual([])
})

test('the HTTP monitor renders live readings without a sign-in action', async ({ page }, info) => {
  const origin = 'http://192.168.1.42'
  const assets = new URL('../../internal/web/dist/', import.meta.url)
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await fixtureStream(page)
  await page.route(`${origin}/`, async route => {
    const html = await readFile(new URL('index.html', assets), 'utf8')
    await route.fulfill({ contentType: 'text/html', body: html.replace('<body>', '<body data-mode="http-monitor" data-version="0.1.0-dev">') })
  })
  await page.route(origin + '/{theme.js,assets/*.js,assets/*.css}', async route => {
    const path = new URL(route.request().url()).pathname.slice(1)
    await route.fulfill({ contentType: path.endsWith('.css') ? 'text/css' : 'text/javascript', body: await readFile(new URL(path, assets)) })
  })
  await page.route(`${origin}/favicon.png`, async route => {
    await route.fulfill({ contentType: 'image/png', body: await readFile(new URL('favicon.png', assets)) })
  })
  await page.route(`${origin}/nunito-sans-latin.woff2`, async route => {
    await route.fulfill({ contentType: 'font/woff2', body: await readFile(new URL('nunito-sans-latin.woff2', assets)) })
  })
  await page.route(`${origin}/signin.css`, async route => {
    await route.fulfill({ contentType: 'text/css', body: await readFile(new URL('signin.css', assets)) })
  })

  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto(origin)
  await expect(page).toHaveURL(`${origin}/`)
  await expect(page.getByRole('contentinfo')).toContainText('v0.1.0-dev')
  await expect(page.getByRole('contentinfo')).not.toContainText('Ref')
  await checkRepositoryLink(page)
  await checkFooterAlignment(page)
  await expect(page).toHaveTitle('UPS monitor · PowerAcorn')
  await expect(page.getByRole('banner')).toHaveCSS('border-bottom-width', '2px')
  await expect(page.locator('body')).toHaveAttribute('data-fixture-stream', '/api/v1/monitor/events')
  await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
  await expect(page.getByText('Use the HTTPS dashboard to set up a UPS or check the connection.')).toBeVisible()
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'UPS 1', state: 'online', flags: 'OL', charge: 87, runtimeSeconds: 1200, loadPercent: 18, inputVolts: 119.2 },
      { id: 'UPS 2', state: 'online', flags: 'OL', charge: 65, runtimeSeconds: 960, loadPercent: 25, inputVolts: 120.5 }] })
  await expect(page.getByRole('heading', { name: 'UPS 1' })).toBeVisible()
  await page.getByRole('button', { name: /UPS 2/ }).click()
  await expect(page.getByRole('heading', { name: 'UPS 2' })).toBeVisible()
  await expect(page.getByText('65%')).toBeVisible()
  await expect(page.getByText('120.5 V', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: /sign in/i })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Settings' })).toHaveCount(0)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-http-monitor.png') })
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(page.getByRole('heading', { name: 'UPS 2' })).toBeVisible()
  await checkFooterAlignment(page)
  await page.screenshot({ path: info.outputPath('desktop-http-monitor.png') })
  expect(errors).toEqual([])
})

test('Sharing and access enables and disables the HTTP monitor and reports a port conflict', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1',
    settings: { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] } } }))
  let address = ''
  let revision = 0
  let portBusy = true
  await page.route('**/api/v1/system/http-monitor', route => {
    if (route.request().method() === 'POST') {
      const submitted = route.request().postDataJSON()
      expect(submitted.revision).toBe(revision)
      if (portBusy) {
        portBusy = false
        return route.fulfill({ status: 409, contentType: 'text/plain', headers: { 'X-PowerAcorn-Error': '1' },
          body: 'Another service is using TCP port 80 on that address.' })
      }
      address = submitted.address
      revision++
    }
    return route.fulfill({ json: { address, state: address ? 'listening' : 'off', revision } })
  })

  await signIn(page)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Sharing and access', exact: true }).click()
  await expect(page).toHaveTitle('Sharing and access · PowerAcorn')
  const panel = page.getByRole('region', { name: 'HTTP monitor', exact: true })
  await expect(panel.getByText('Off', { exact: true })).toBeVisible()
  const refresh = panel.getByRole('button', { name: 'Refresh status' })
  await expect(refresh.locator('svg')).toBeVisible()
  await Promise.all([page.waitForResponse('**/api/v1/system/http-monitor'), refresh.click()])
  await expect(refresh).toBeEnabled()
  const configure = panel.getByRole('button', { name: 'Configure HTTP monitor' })
  await configure.click()
  const dialog = page.getByRole('dialog', { name: 'Configure HTTP monitor' })
  const enable = dialog.getByLabel('Enable read-only HTTP monitor')
  const addressInput = dialog.getByLabel('Server IPv4 address')
  const save = dialog.getByRole('button', { name: 'Save HTTP monitor settings' })
  await enable.check()
  await addressInput.fill('192.168.1.42')
  await save.click()
  await expect(dialog.getByRole('alert')).toHaveText('Another service is using TCP port 80 on that address.')
  await expect(addressInput).toHaveValue('192.168.1.42')
  await page.setViewportSize({ width: 360, height: 850 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-http-monitor-settings.png') })
  await save.click()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('HTTP monitor enabled.')
  await expect(panel.getByRole('link', { name: 'http://192.168.1.42/' })).toHaveAttribute('href', 'http://192.168.1.42/')
  await expect(configure).toBeFocused()
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.screenshot({ path: info.outputPath('desktop-http-monitor-settings.png') })
  await configure.click()
  await expect(enable).toBeChecked()
  await enable.uncheck()
  await save.click()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('HTTP monitor disabled.')
  await expect(panel.getByRole('link')).toHaveCount(0)
})

test('Sharing and access saves monitor privacy and shows the running build', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1',
    settings: { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] } } }))
  await page.route('**/api/v1/system/http-monitor', route => route.fulfill({ json: { address: '192.168.1.42', state: 'listening', revision: 0 } }))
  let settings = { requireSignIn: false, showNames: false, revision: 0 }
  await page.route('**/api/v1/system/monitor-access', route => {
    if (route.request().method() === 'POST') {
      const submitted = route.request().postDataJSON()
      expect(submitted.revision).toBe(settings.revision)
      settings = { requireSignIn: submitted.requireSignIn, showNames: submitted.showNames, revision: settings.revision + 1 }
    }
    return route.fulfill({ json: settings })
  })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await signIn(page)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Sharing and access', exact: true }).click()
  await expect(page).toHaveTitle('Sharing and access · PowerAcorn')
  const privacy = page.getByRole('region', { name: 'Monitor access' })
  const requireSignIn = privacy.getByRole('switch', { name: 'Require sign-in for UPS readings' })
  const save = privacy.getByRole('button', { name: 'Save monitor access' })
  await expect(requireSignIn).not.toBeChecked()
  await expect(save).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'http://192.168.1.42/' })).toBeVisible()
  const share = privacy.getByLabel('Show UPS names without sign-in')
  await expect(share).not.toBeChecked()
  await share.click()
  await expect(share).toBeChecked()
  expect(settings.showNames).toBe(true)
  await requireSignIn.click()
  await expect(share).toHaveCount(0)
  expect(settings.showNames).toBe(false)
  await expect(page.locator('[data-sonner-toast][data-removed=false]').last()).toHaveText('Monitor access saved.')
  await expect(page.getByText('Blocked by monitor access')).toBeVisible()
  await expect(page.getByRole('link', { name: 'http://192.168.1.42/' })).toHaveCount(0)
  const build = page.getByRole('region', { name: 'Installed build' })
  await openSettings(page, 'About')
  await expect(build.getByText('linux/amd64')).toBeVisible()
  await expect(build.getByText('ac'.repeat(32))).toBeHidden()
  await build.getByRole('button', { name: 'Technical build details' }).click()
  await expect(build.getByText('ac'.repeat(32))).toBeVisible()
  await page.emulateMedia({ colorScheme: 'light' })
  await openSettings(page, 'Sharing and access')
  await page.screenshot({ path: info.outputPath('desktop-monitor-access.png'), fullPage: true })
  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-monitor-access.png'), fullPage: true })
  expect(settings.showNames).toBe(false)
  await requireSignIn.click()
  await expect(requireSignIn).not.toBeChecked()
  await expect(page.getByRole('link', { name: 'http://192.168.1.42/' })).toBeVisible()
  expect(errors).toEqual([])
})

test('bookmarked workspaces support Back and Forward and can sign out another browser', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  const current = { id: 'current', address: '192.168.1.50', created: '2026-12-01T16:30:00Z', active: '2026-12-01T17:02:00Z', current: true }
  const phone = { id: 'phone', address: '192.168.1.51', created: '2026-12-01T16:45:00Z', active: '2026-12-01T16:50:00Z', current: false }
  let sessions = [current, phone]
  await page.route('**/api/v1/access/sessions', route => {
    if (route.request().method() === 'POST') {
      expect(route.request().postDataJSON()).toEqual({ id: 'phone' })
      sessions = [current]
    }
    return route.fulfill({ json: sessions })
  })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await signIn(page)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Password and sign-ins', exact: true }).click()
  await expect(page).toHaveURL(/#\/settings\/password$/)
  const browsers = page.getByRole('table', { name: 'Signed-in browsers' })
  await expect(browsers.getByRole('button', { name: 'Sign out this browser' })).toBeVisible()
  await page.getByRole('button', { name: 'UPS monitor', exact: true }).click()
  await page.goBack()
  await expect(browsers).toBeVisible()
  await page.goForward()
  await expect(page.getByRole('heading', { name: 'UPS monitor' })).toBeVisible()
  await page.goto('/#/access-security')
  await page.reload()
  await expect(page).toHaveTitle('Password and sign-ins · PowerAcorn')
  await expect(page.getByText('Password confirmations')).toHaveCount(0)
  const refresh = page.getByRole('button', { name: 'Refresh sessions' })
  await expect(refresh.locator('svg')).toBeVisible()
  await refresh.click()
  await expect(refresh).toBeEnabled()
  await expect(browsers.getByText('192.168.1.51')).toBeVisible()
  await page.emulateMedia({ colorScheme: 'light' })
  await page.screenshot({ path: info.outputPath('desktop-administrator-sessions.png'), fullPage: true })
  await page.setViewportSize({ width: 360, height: 850 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-administrator-sessions.png'), fullPage: true })
  await browsers.getByRole('button', { name: /Sign out browser at 192\.168\.1\.51/ }).click()
  const dialog = page.getByRole('alertdialog', { name: 'Sign out browser' })
  await expect(dialog.getByText('192.168.1.51')).toBeVisible()
  await dialog.getByRole('button', { name: 'Confirm sign-out' }).click()
  await expect(page.getByText('The selected browser was signed out.')).toBeVisible()
  await expect(browsers.getByText('192.168.1.51')).toHaveCount(0)
  await expect(browsers.getByText('192.168.1.50')).toBeVisible()
  expect(errors).toEqual([])
})

test('administrator can change the password and is sent back to sign-in', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  let submitted = 0
  await page.route('**/api/v1/access/password', async route => {
    submitted++
    expect(route.request().postDataJSON()).toEqual({
      current: 'old test passphrase', next: 'new test passphrase', confirmation: 'new test passphrase',
    })
    if (submitted === 1) return route.fulfill({
      status: 401, contentType: 'text/plain', headers: { 'X-PowerAcorn-Error': '1' },
      body: 'The administrator password was incorrect.',
    })
    return route.fulfill({ status: 204 })
  })
  await page.route('**/sign-in', route => route.fulfill({ contentType: 'text/html', body: '<h1>Sign in to PowerAcorn</h1>' }))
  await signIn(page)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Password and sign-ins', exact: true }).click()
  await expect(page.getByLabel('Current password', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Change password', exact: true }).click()
  await expect(page.getByRole('dialog', { name: 'Change password' })).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop-password-change.png'), animations: 'disabled' })
  await expect(page.locator('form[action="/api/v1/access/password"]')).toHaveAttribute('method', 'post')
  await expect(page.getByLabel('Current password', { exact: true })).toHaveAttribute('autocomplete', 'current-password')
  await page.getByLabel('Current password', { exact: true }).fill('old test passphrase')
  await page.getByLabel('New password', { exact: true }).fill('new test passphrase')
  await page.getByLabel('Confirm new password', { exact: true }).fill('different test passphrase')
  await page.getByRole('button', { name: 'Save new password', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('don’t match')
  await expect(page.getByLabel('Confirm new password', { exact: true })).toBeFocused()
  expect(submitted).toBe(0)
  await page.getByLabel('Confirm new password', { exact: true }).fill('new test passphrase')
  await page.getByRole('button', { name: 'Save new password', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('administrator password was incorrect')
  await page.getByRole('button', { name: 'Save new password', exact: true }).click()
  await expect(page).toHaveURL(/\/sign-in$/)
  await expect(page.getByRole('heading', { name: 'Sign in to PowerAcorn' })).toBeVisible()
})

test('installed workspaces save service records, device mappings and recent alert filters', async ({ page, signIn }, info) => {
  let settings = { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  let revision = 1
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/operations-settings', async route => {
    if (route.request().method() === 'POST') {
      const submitted = route.request().postDataJSON()
      expect(submitted.revision).toBe(String(revision))
      settings = submitted.settings
      revision++
    }
    await route.fulfill({ json: { revision: String(revision), settings } })
  })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { id: 1, at: '2026-12-01T07:31:00Z', device: 'rack', kind: 'on_battery' },
    { id: 2, at: '2026-12-01T07:38:00Z', kind: 'communication_lost' },
  ] }))
  await signIn(page)
  const live = { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 85, runtimeSeconds: 120, details: { 'ups.test.result': 'Passed' } },
  ] }
  await snapshot(page, live)
  const nav = page.getByRole('navigation', { name: 'PowerAcorn sections' })
  const open = (name: string) => nav.getByRole('button', { name, exact: true }).click()
  await open('UPS devices')
  await expect(page.getByText('Passed', { exact: true })).toBeVisible()
  await upsAction(page, 'Edit Server rack UPS (rack)', 'Edit dates')
  await expect(page.getByLabel('Replace battery by')).toHaveAccessibleDescription(/show “Review due”/)
  await page.getByLabel('Installation date').fill('2026-11-01')
  await page.getByLabel('Replace battery by').fill('2027-11-01')
  await snapshot(page, { ...live, quality: 'offline' })
  await expect(page.getByText('Passed', { exact: true })).toHaveCount(0)
  await expect(page.getByLabel('Installation date')).toHaveValue('2026-11-01')
  await snapshot(page, live)
  await page.getByRole('button', { name: 'Save service record' }).click()
  await expect(page.getByText('Battery dates saved for Server rack UPS.')).toBeVisible()

  await openShutdown(page, 'Other devices')
  const addDevice = page.getByRole('button', { name: 'Add device' })
  await addDevice.click()
  await expect(page.getByRole('dialog', { name: 'Add device' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(addDevice).toBeFocused()
  await addDevice.click()
  const method = page.getByLabel('Connection method')
  await expect(method).toHaveAttribute('data-value', 'ssh')
  await method.click()
  await expect(page.getByRole('option')).toHaveText(['SSH', 'NUT – Device shuts itself down'])
  await page.getByRole('option', { name: /Device shuts itself down/ }).click()
  await expect(page.getByRole('dialog')).toContainText('Saving here only records which UPS powers it')
  await expect(page.getByLabel('Device guide')).toHaveCount(0)
  await page.getByLabel('Device name').fill('Storage host')
  await page.getByLabel('Host name or IP address').fill('storage.lan')
  await page.getByRole('button', { name: 'Save device' }).click()
  await expect(page.getByText('Device saved for Storage host.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Edit Storage host' })).toBeVisible()

  await page.getByRole('button', { name: 'Edit Storage host' }).click()
  await expect(method).toHaveAttribute('data-value', 'native-nut')
  await expect(page.getByLabel('Host name or IP address')).toHaveValue('storage.lan')
  await expect(page.getByLabel('Which UPS powers this device?')).toBeEnabled()
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect(await page.getByRole('dialog').evaluate(dialog => dialog.scrollWidth <= dialog.clientWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-mapping-editor.png') })
  await page.getByLabel('Device name').fill('Storage server')
  await page.getByLabel('Host name or IP address').fill('storage-new.lan')
  await page.getByRole('button', { name: 'Save device' }).click()
  await expect(page.getByRole('button', { name: 'Edit Storage server' })).toBeVisible()
  await page.getByRole('button', { name: 'Add device' }).click()
  await page.getByLabel('Device name').fill('Storage server')
  await choose(method, 'native-nut')
  await page.getByLabel('Host name or IP address').fill('other.lan')
  await page.getByRole('button', { name: 'Save device' }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('already uses this name')
  await page.keyboard.press('Escape')
  expect(settings.devices).toMatchObject({ 'Storage server': { address: 'storage-new.lan' } })
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })

  await open('Alerts')
  await page.getByRole('button', { name: 'Choose events' }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.getByRole('checkbox', { name: 'Switched to battery' }).check()
  await expect(page.getByRole('dialog')).toContainText('Email delivery and History are unchanged')
  await captureSetup(page, info, 'alert-filters', false)
  await page.getByRole('button', { name: 'Save filters' }).click()
  await expect(page.getByText('Recent alert filters saved.')).toBeInViewport()
  await expect(page.locator('ol').getByText(/Switched to battery/)).toBeVisible()
  await expect(page.locator('ol').getByText(/NUT communication lost/)).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(page.getByText(/^(Alert filters and email|Email setup)$/)).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-operations-inbox.png'), fullPage: true })
})

test('Backup and restore reviews settings and Sharing and access issues a token once', async ({ page, signIn }, info) => {
  const settings = { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  const revision = 'fixture-revision'
  await installedProfile(page, {})
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision, settings } }))
  await page.route('**/api/v1/operations-settings/restore', async route => {
    expect(route.request().postDataJSON()).toEqual({ backup: { version: 1, settings }, revision, password: 'fixture-password' })
    await route.fulfill({ json: { revision, settings } })
  })
  let tokenStatusAvailable = false
  await page.route('**/api/v1/integration-token', async route => {
    if (route.request().method() === 'GET') {
      return tokenStatusAvailable ? route.fulfill({ json: { active: false } }) :
        route.fulfill({ status: 503, contentType: 'text/html', body: '<h1>Upstream server diagnostic</h1>' })
    }
    const input = route.request().postDataJSON()
    expect(input.password).toBe('fixture-password')
    return route.fulfill({ json: input.action === 'rotate' ? { active: true, token: 'fixture-api-token', expires: '2027-03-01T00:00:00Z' } : { active: false } })
  })
  await signIn(page)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menu', { name: 'Settings' }).getByRole('menuitem', { name: 'Backup and restore', exact: true }).click()
  await page.getByRole('button', { name: 'Restore from a backup' }).click()
  await expect(page.getByRole('dialog', { name: 'Restore from a backup' })).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop-backup-help.png'), animations: 'disabled' })
  await page.getByLabel('Choose a backup to review').setInputFiles({
    name: 'invalid.json', mimeType: 'application/json', buffer: Buffer.from('{"invalid":'),
  })
  await expect(page.getByRole('alert')).toHaveText('Could not read this backup. Choose a PowerAcorn operations settings JSON file.')
  await expect(page.getByRole('button', { name: 'Restore operations settings' })).toHaveCount(0)
  await page.getByLabel('Choose a backup to review').setInputFiles({
    name: 'partial.json', mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify({ version: 1, settings: { ...settings, batteries: null } })),
  })
  await expect(page.getByRole('alert')).toContainText('doesn’t match the current backup format')
  await expect(page.getByRole('button', { name: 'Restore operations settings' })).toHaveCount(0)
  await page.getByLabel('Choose a backup to review').setInputFiles({
    name: 'operations.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify({ version: 1, settings })),
  })
  await expect(page.getByText(/Restoring replaces the current operations settings.*Restored devices start with shutdown off/)).toBeVisible()
  await page.getByLabel('Administrator password').fill('fixture-password')
  await page.getByRole('button', { name: 'Restore operations settings' }).click()
  await expect(page.getByText('Operations settings restored.')).toBeVisible()

  await expect(page.getByRole('heading', { name: 'After restoring' })).toBeVisible()
  await openSettings(page, 'Sharing and access')
  await expect(page.getByRole('alert')).toHaveText('Could not check the API token. Select Retry token status.')
  await expect(page.getByText('Upstream server diagnostic')).toHaveCount(0)
  tokenStatusAvailable = true
  await page.getByRole('button', { name: 'Retry token status' }).click()
  await page.getByText('Connect a monitoring tool', { exact: true }).click()
  await expect(page.getByText('Bearer <token>', { exact: true })).toBeVisible()
  await expect(page.getByLabel('Administrator password')).toHaveCount(0)
  await page.getByRole('button', { name: 'Set up API access' }).click()
  await page.getByLabel('Administrator password').fill('fixture-password')
  await page.getByRole('button', { name: 'Create API token' }).click()
  await expect(page.getByLabel('API token', { exact: true })).toHaveValue('fixture-api-token')
  await page.getByRole('button', { name: 'Manage API token' }).click()
  await page.getByLabel('Administrator password').fill('fixture-password')
  await page.getByRole('button', { name: 'Revoke API token' }).click()
  await expect(page.getByText(/API token revoked/)).toBeVisible()
  await expect(page.getByLabel('API token', { exact: true })).toHaveCount(0)
})

test('installed History filters recorded power events and exports the matching rows', async ({ page, signIn }, info) => {
  await installedProfile(page, { '-rack': 'Server rack UPS' })
  const data = [
    { id: 5, at: '2026-12-01T07:50:00Z', device: '-rack', kind: 'forced_shutdown_reported' },
    { id: 4, at: '2026-12-01T07:45:00Z', device: '-rack', kind: 'utility_restored', charge: 63, runtimeSeconds: 1800 },
    { id: 3, at: '2026-12-01T07:40:00Z', kind: 'communication_restored' },
    { id: 2, at: '2026-12-01T07:38:00Z', kind: 'communication_lost' },
    { id: 1, at: '2026-12-01T07:31:00Z', device: '-rack', kind: 'on_battery', charge: 100, runtimeSeconds: 2400 },
  ]
  let fail = true
  await page.route('**/api/v1/history', route => fail ? route.fulfill({ status: 503 }) : route.fulfill({ json: data }))
  await signIn(page)
  await page.getByRole('button', { name: 'View saved history' }).click()
  await expect(page.getByRole('heading', { name: 'History', level: 1 })).toBeVisible()
  await expect(page.getByRole('alert')).toHaveText('Could not load power events. Select Refresh to retry now, or wait for the next automatic refresh.')
  fail = false
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  const table = page.getByRole('table', { name: 'Power events' })
  await expect(table.getByRole('row')).toHaveCount(6)
  await expect(table.getByRole('cell', { name: '40 min' })).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop-power-history.png') })

  const ups = page.getByRole('combobox', { name: 'Source', exact: true })
  await expect(ups).toContainText('All sources')
  const type = page.getByRole('combobox', { name: 'Event type', exact: true })
  await choose(ups, '@nut')
  await expect(table.getByRole('rowheader', { name: 'Local NUT server' })).toHaveCount(2)
  await choose(type, 'low_battery')
  await expect(page.getByRole('status')).toContainText('No events match these filters.')
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveCount(0)
  await choose(ups, '-rack')
  await choose(type, 'forced_shutdown_reported')
  await expect(table.getByRole('cell', { name: 'NUT signaled forced shutdown' })).toBeVisible()
  await choose(type, 'on_battery')
  await expect(table.getByRole('row')).toHaveCount(2)
  const downloaded = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Export CSV' }).click()
  const file = await downloaded
  expect(file.suggestedFilename()).toBe('poweracorn-history.csv')
  const stream = await file.createReadStream()
  let csv = ''
  for await (const chunk of stream) csv += chunk
  expect(csv).toContain('"2026-12-01T07:31:00Z","Server rack UPS","\'-rack","Switched to battery","100","2400"')
  expect(csv).not.toContain('Utility power restored')

  await choose(ups, '@all')
  await choose(type, '@all')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.setViewportSize({ width: 360, height: 900 })
  const eventList = page.getByRole('list', { name: 'Power event results' })
  await expect(eventList.getByRole('listitem')).toHaveCount(5)
  await expect(eventList).toContainText('Utility power restored')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-power-history.png'), fullPage: true })
})

test('History separates automatic shutdown attempts and results around low battery', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const at = (time: string) => '2026-12-01T08:' + time + 'Z'
  const start = { device: 'rack', outage: { id: 'one' } }
  const command = { device: 'rack', kind: 'shutdown_completed', target: 'Storage', at: at('02:46.728') }
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { ...start, id: 1, kind: 'on_battery', at: at('00:00') },
    { ...command, id: 2, target: 'Manual', detail: 'Manual test · Shutdown command completed.' },
    { ...command, id: 3, device: 'desk', target: 'Different UPS' },
    { ...command, id: 4, timing: { observed: at('02:43'), dispatch: at('02:45') } },
    { ...command, id: 5, target: 'Gateway', kind: 'shutdown_uncertain', at: at('02:54.509') },
    { ...start, id: 6, kind: 'low_battery', at: at('03:00') },
    { ...command, id: 7, target: 'Workstation', kind: 'shutdown_failed', at: at('03:02') },
    { ...start, id: 8, kind: 'utility_restored', at: at('10:00'), outage: { id: 'one', interrupted: true } },
    { ...command, id: 9, target: 'Outside', at: at('11:00') },
    { ...start, id: 10, kind: 'on_battery', at: at('12:00'), outage: { id: 'two' } },
    { ...command, id: 11, target: 'Later', at: at('13:00') },
  ].reverse() }))
  await signIn(page)
  await primaryPage(page, 'History')
  await page.getByRole('tab', { name: 'Outages' }).click()
  const buttons = page.getByRole('button', { name: 'Shutdown timing' })
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme })
    await expect(page.locator('#app > .radix-themes')).toHaveClass(new RegExp(colorScheme))
    const refresh = page.getByRole('button', { name: 'Refresh', exact: true })
    await expect(refresh).toBeEnabled()
    for (const prop of ['border-color', 'color', 'background-color']) {
      await expect(buttons.first()).toHaveCSS(prop, await refresh.evaluate((el, p) => getComputedStyle(el).getPropertyValue(p), prop))
    }
  }
  await buttons.first().click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('No low-battery signal')
  await expect(dialog).toContainText('Later')
  await page.keyboard.press('Escape')
  await buttons.last().click()
  await expect(dialog.getByRole('row')).toHaveCount(4)
  expect(await dialog.getByRole('table').evaluate(table => table.clientWidth / table.parentElement!.clientWidth)).toBeGreaterThan(.95)
  const storage = dialog.getByRole('row').filter({ hasText: 'Storage' })
  await expect(storage).toContainText('15.0 s before')
  await expect(storage).toContainText('13.3 s before')
  await expect(dialog.getByRole('row').filter({ hasText: 'Gateway' })).toContainText('Not recorded')
  await expect(dialog).toContainText('5.5 s before')
  await expect(dialog).toContainText('2.0 s after')
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 880 })
    await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
    expect(await dialog.evaluate(d => d.scrollWidth - d.clientWidth)).toBe(0)
    await page.screenshot({ path: info.outputPath('outage-timing-' + width + '.png') })
  }
})

test('History reports recorded outages and withholds durations across reading gaps', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Desk UPS' })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { id: 8, at: '2026-12-01T09:01:00Z', device: 'desk', kind: 'utility_restored', outage: { id: 'other-recorder' } },
    { id: 7, at: '2026-12-01T08:55:00Z', device: 'desk', kind: 'on_battery', outage: { id: 'open', minCharge: 90 } },
    { id: 6, at: '2026-12-01T08:15:00Z', device: 'rack', kind: 'utility_restored',
      outage: { id: 'complete', minCharge: 42, minRuntimeSeconds: 215 } },
    { id: 5, at: '2026-12-01T08:00:00Z', device: 'rack', kind: 'on_battery', outage: { id: 'complete', minCharge: 98 } },
    { id: 4, at: '2026-12-01T07:45:00Z', device: 'rack', kind: 'utility_restored',
      outage: { id: 'gap', interrupted: true, minCharge: 61, minRuntimeSeconds: 540 } },
    { id: 3, at: '2026-12-01T07:31:00Z', beforeGap: '2026-12-01T07:28:00Z', device: 'rack', kind: 'on_battery',
      outage: { id: 'gap', interrupted: true, minCharge: 92 } },
    { id: 2, at: '2026-12-01T07:28:00Z', kind: 'communication_lost' },
    { id: 1, at: '2026-12-01T06:30:00Z', device: 'rack', kind: 'on_battery' },
  ] }))
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await signIn(page)
  await page.getByRole('button', { name: 'View saved history' }).click()
  await expect(page).toHaveURL(/#\/history$/)
  await expect(page).toHaveTitle('History · PowerAcorn')
  await expect(page.getByText(/Detected after a reading gap/)).toBeVisible()
  await page.getByRole('tab', { name: 'Outages' }).click()
  await expect(page).toHaveURL(/#\/history\/outages$/)
  await expect(page.getByRole('combobox', { name: 'Event type' })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveAttribute('download', 'poweracorn-outages.csv')
  const reports = page.getByRole('table', { name: 'Outage reports' })
  await expect(reports.getByRole('row')).toHaveCount(4)
  await expect(reports.getByText('15 min', { exact: true })).toBeVisible()
  await expect(reports.getByText('3 min 35 s runtime')).toBeVisible()
  await expect(reports.getByText('Reading gap', { exact: true })).toBeVisible()
  await expect(reports.getByText('No restoration recorded')).toBeVisible()
  const ups = page.getByRole('combobox', { name: 'UPS', exact: true })
  await choose(ups, 'rack')
  await expect(reports.getByRole('row')).toHaveCount(3)
  await expect(reports.getByText('Desk UPS')).toHaveCount(0)
  const chart = page.locator('.outage-chart')
  await expect(chart.getByRole('listitem')).toHaveCount(1)
  await expect(chart.getByText('42%')).toBeVisible()
  await choose(chart.getByLabel('Compare completed outages'), 'runtime')
  await expect(chart.getByText('3 min 35 s')).toBeVisible()
  const reportCSV = decodeURIComponent((await page.getByRole('link', { name: 'Export CSV' }).getAttribute('href'))!)
  expect(reportCSV).toContain('"2026-12-01T08:00:00Z","2026-12-01T08:15:00Z","900","42","215"')
  expect(reportCSV).toContain('"2026-12-01T07:31:00Z","2026-12-01T07:45:00Z","","61","540","Yes"')
  await page.goBack()
  await expect(page.getByRole('tab', { name: 'Events' })).toHaveAttribute('aria-selected', 'true')
  const source = page.getByRole('combobox', { name: 'Source', exact: true })
  await expect(source).toHaveAttribute('data-value', 'rack')
  const eventCSV = decodeURIComponent((await page.getByRole('link', { name: 'Export CSV', exact: true }).getAttribute('href'))!)
  expect(eventCSV).toContain('"Last verified before reading gap (UTC)"')
  expect(eventCSV).toContain('"2026-12-01T07:28:00Z"')
  await choose(source, '@nut')
  await page.goForward()
  await expect(ups).toHaveAttribute('data-value', '@all')
  await expect(reports.getByRole('row')).toHaveCount(4)
  await choose(ups, 'rack')
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.screenshot({ path: info.outputPath('desktop-outage-reports.png') })
  await captureSetup(page, info, 'history-outages')
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-outage-reports.png') })
  expect(errors).toEqual([])
})

test('History tabs support keyboard navigation, empty states and direct links', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const errors: string[] = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('console', e => { if (e.type() === 'error') errors.push(e.text()) })
  let samples = 0
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  await page.route('**/api/v1/history/samples?*', route => {
    samples++
    return route.fulfill({ json: { retentionDays: 1, days: 1, device: '', devices: [], readings: [] } })
  })
  await signIn(page)
  await primaryPage(page, 'History')
  const tabs = page.getByRole('tablist', { name: 'History' })
  await expect(tabs.getByRole('tab')).toHaveText(['Events', 'Outages', 'Readings', 'Shutdowns'])
  await expect(page.getByText('No power events recorded yet.')).toBeVisible()
  await expect(page.locator('main .report, main .context-help')).toHaveCount(0)
  await tabs.getByRole('tab', { name: 'Events' }).press('ArrowRight')
  const outages = tabs.getByRole('tab', { name: 'Outages' })
  await expect(outages).toBeFocused()
  await expect(outages).toHaveAttribute('aria-selected', 'false')
  await page.keyboard.press('Enter')
  await expect(page.getByText(/No outages recorded yet/)).toBeVisible()
  await expect(page.getByRole('navigation').getByRole('button', { name: 'History' })).toHaveAttribute('aria-current', 'page')
  expect(samples).toBe(0)
  await tabs.getByRole('tab', { name: 'Readings' }).click()
  await expect(page).toHaveURL(/#\/history\/readings$/)
  await expect(page.getByText(/No readings recorded yet/)).toBeVisible()
  await page.reload()
  await expect(page.getByText(/No readings recorded yet/)).toBeVisible()
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveCount(0)
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  await captureSetup(page, info, 'empty-readings')
  const change = page.getByRole('button', { name: 'Change how long to keep readings' })
  for (const width of [360, 320]) {
    await page.setViewportSize({ width, height: 740 })
    expect(await change.evaluate(button => {
      const text = document.createRange()
      text.selectNodeContents(button)
      return text.getClientRects().length
    })).toBe(1)
  }
  await page.goBack()
  await expect(page.getByText(/No outages recorded yet/)).toBeVisible()
  await expect(page.getByLabel('Go to', { exact: true })).toHaveAttribute('data-value', 'History')
  expect(errors).toEqual([])
})

test.describe('Reading chart', () => {
  test.use({ hasTouch: true, timezoneId: 'UTC' })

  test('inspect saved points with a mouse, keyboard or touch', async ({ page, signIn }, info) => {
    await installedProfile(page, { rack: 'Server rack UPS' })
    await page.addInitScript(() => localStorage.setItem('poweracorn.dateTime', JSON.stringify({ date: 'YYYY-MM-DD', clock: '24' })))
    await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
    const readings = [100, 98, 97, 92, 90, 88, 84, 81, 78, 82, 90, 95, 100].map((charge, i) => ({
      at: new Date(Date.UTC(2026, 11, 1, 8, (i < 5 ? i : i + 3) * 5)).toISOString(),
      charge, inputVolts: 119.25, runtimeSeconds: i === 0 ? 125 : undefined,
    }))
    await page.route('**/api/v1/history/samples?*', route => route.fulfill({ json: {
      device: 'rack', devices: ['rack'], days: 1, retentionDays: 1, readings,
    } }))
    await signIn(page)
    await primaryPage(page, 'History')
    await page.getByRole('tab', { name: 'Readings' }).click()
    const credit = page.getByRole('navigation').locator('.build-credit')
    await expect(credit).toContainText('JustASquirrelinAround')
    await expect(credit).toContainText('Ref 0123456789ab')
    await expect(page.locator('.build-credit:visible')).toHaveCount(1)
    const legend = page.locator('.trend-legend')
    await expect(legend).toContainText('Battery charge (%)')
    await expect(legend).toContainText('Sample')
    const chart = page.getByRole('slider', { name: /Inspect/ })
    const tip = page.locator('.trend-tip')
    await expect(chart).toBeVisible()
    const plot = (await chart.boundingBox())!
    await page.mouse.move(plot.x + 1, plot.y + plot.height * .08)
    await expect(tip).toContainText('100%')
    await expect(tip).toContainText('2026-12-01 08:00:00')
    await expect(tip).toBeInViewport({ ratio: 1 })
    await page.mouse.move(plot.x + plot.width * .4, plot.y + plot.height / 2)
    await expect(tip).toHaveCount(0)
    await page.mouse.move(plot.x + plot.width + 1, plot.y + plot.height * .08)
    await expect(tip).toContainText('09:15:00')
    await expect(tip).toBeInViewport({ ratio: 1 })
    await page.mouse.move(0, 0)
    await chart.focus()
    await chart.press('Home')
    await chart.press('ArrowRight')
    await expect(chart).toHaveAttribute('aria-valuetext', '2026-12-01 08:05:00, 98%')
    await chart.press('End')
    await chart.press('ArrowLeft')
    await expect(tip).toContainText('95%')
    await chart.press('Escape')
    await expect(tip).toHaveCount(0)
    await page.mouse.click(0, 0)
    for (const width of [1280, 768, 360, 320]) {
      await page.setViewportSize({ width, height: 900 })
      await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
      await chart.scrollIntoViewIfNeeded()
      const box = (await chart.boundingBox())!
      await page.touchscreen.tap(box.x + box.width * 11 / 15, box.y + box.height * .92)
      await expect(tip).toContainText('78%')
      await expect(tip).toBeInViewport({ ratio: 1 })
      await expect(page.locator('.build-credit:visible')).toHaveCount(1)
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
      await page.screenshot({ path: info.outputPath('inspect-' + width + '.png'), fullPage: true })
    }
    await expect(page.getByRole('contentinfo')).toContainText('Ref 0123456789ab')
    await checkRepositoryLink(page)
    const measurement = page.getByRole('combobox', { name: 'Measurement' })
    await choose(measurement, 'inputVolts')
    await expect(legend).toContainText('Input voltage (V)')
    await expect(tip).toHaveCount(0)
    await expect(page.locator('.trend-axis span')).toHaveText(['119.25 V'])
    await choose(measurement, 'runtimeSeconds')
    await expect(chart).toHaveAttribute('aria-valuemax', '1')
    await page.mouse.move(0, 0)
    await chart.press('Home')
    await expect(tip).toContainText('125 s')
    await choose(measurement, 'loadPercent')
    await expect(chart).toHaveCount(0)
    await expect(page.getByText(/No readings for this measurement/)).toBeVisible()
  })
})

test('History tabs isolate failed sample requests and keep the device and measurement on retry', async ({ page, signIn }) => {
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Office UPS' })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  let fail = false
  await page.route('**/api/v1/history/samples?*', route => {
    if (fail) return route.fulfill({ status: 503, json: {} })
    const device = new URL(route.request().url()).searchParams.get('device') || 'rack'
    return route.fulfill({ json: { device, devices: ['rack', 'desk'], days: 1, retentionDays: 1,
      readings: [{ at: '2026-12-01T08:00:00Z', charge: 90, inputVolts: device === 'desk' ? 116 : 120 }] } })
  })
  await signIn(page)
  await primaryPage(page, 'History')
  const readings = page.getByRole('tab', { name: 'Readings' })
  const csv = page.getByRole('link', { name: 'Export CSV' })
  await readings.click()
  await choose(page.getByRole('combobox', { name: 'UPS', exact: true }), 'desk')
  await choose(page.getByRole('combobox', { name: 'Measurement' }), 'inputVolts')
  await expect(page.getByText('Last reading 116 V')).toBeVisible()
  fail = true
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Could not load readings')
  await expect(csv).toHaveCount(0)
  await page.getByRole('tab', { name: 'Events' }).click()
  await expect(page.getByText('No power events recorded yet.')).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
  fail = false
  await readings.click()
  await expect(page.getByText('Last reading 116 V')).toBeVisible()
  await expect(csv).toHaveAttribute('href', /desk/)
})

test('History limits rendered pages and exports all filtered results at both layouts', async ({ page, signIn }) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const events = Array.from({ length: 512 }, (_, index) => ({
    id: index + 1, at: new Date(Date.UTC(2026, 11, 1, 0, index)).toISOString(), device: 'rack',
    kind: index < 65 ? 'on_battery' : 'utility_restored',
  }))
  await page.route('**/api/v1/history', route => route.fulfill({ json: events }))
  await signIn(page)
  await page.getByRole('button', { name: 'View saved history' }).click()
  const table = page.getByRole('table', { name: 'Power events' })
  await expect(table.getByRole('row')).toHaveCount(51)
  await expect(page.locator('ol.history-compact')).toHaveCount(0)
  await expect(page.getByRole('status')).toHaveText('1–50 of 512 events')
  await page.getByRole('button', { name: 'Next page' }).click()
  await expect(page.getByRole('status')).toHaveText('51–100 of 512 events')
  await choose(page.getByLabel('Event type'), 'on_battery')
  await expect(page.getByRole('status')).toHaveText('1–50 of 65 events')
  await page.getByRole('button', { name: 'Next page' }).click()

  await page.setViewportSize({ width: 320, height: 800 })
  const list = page.getByRole('list', { name: 'Power event results' })
  await expect(list.getByRole('listitem')).toHaveCount(15)
  await expect(page.locator('.history-wide')).toHaveCount(0)
  await expect(page.getByRole('status')).toHaveText('51–65 of 65 events')
  const href = await page.getByRole('link', { name: 'Export CSV' }).getAttribute('href')
  expect(decodeURIComponent(href!).split('\r\n')).toHaveLength(66)
})

test('imports selected local NUT devices after review and retains their inventory during an outage', async ({ page, signIn }, info) => {
  const rack = { id: 'rack', model: 'Rack UPS 1500', driver: 'usbhid-ups' }
  const network = { id: 'network', model: 'Network UPS', driver: 'snmp-ups' }
  let saved: (typeof rack)[] = []
  let scans = 0
  let saves = 0
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/ups-inventory', route => route.fulfill({ json: saved }))
  await page.route('**/api/v1/nut-import', async route => {
    if (route.request().method() === 'GET') {
      scans++
      return route.fulfill({ json: { devices: [network, rack], review: `review-${scans}` } })
    }
    saves++
    const body = new URLSearchParams(route.request().postData() ?? '')
    expect(body.getAll('id')).toEqual(['rack'])
    expect(body.get('review')).toBe(`review-${scans}`)
    if (saves === 1) return route.fulfill({ status: 409, body: 'The local NUT inventory changed. Scan again before importing.' })
    saved = [rack]
    await route.fulfill({ json: saved })
  })
  await signIn(page)

  await openDeviceFlow(page, 'Remember these UPS devices')
  await expect(page.getByRole('heading', { name: 'Remember these UPS devices', exact: true })).toBeVisible()
  const save = page.getByRole('button', { name: 'Save selected devices' })
  await expect(save).toBeDisabled()
  await page.getByRole('checkbox', { name: /Server rack UPS/ }).check()
  await expect(page.getByRole('checkbox', { name: /Network UPS/ })).not.toBeChecked()
  const checks = () => new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect((await checks()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('desktop-nut-import.png') })
  await save.click()
  await expect(page.getByRole('alert')).toContainText('Scan again before importing')
  await expect(save).toHaveCount(0)
  await page.getByRole('button', { name: 'Scan again' }).click()
  await page.getByRole('checkbox', { name: /Server rack UPS/ }).check()
  await save.click()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('1 UPS saved to inventory.')
  await page.getByRole('button', { name: 'View UPS devices' }).click()
  await openDeviceFlow(page, 'Remember these UPS devices')
  await expect(page.getByText('Already saved')).toBeVisible()
  await expect(page.getByLabel('Date format', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Back to UPS devices' }).click()

  const current = { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online' }, { id: 'network', state: 'on battery' },
  ] }
  await snapshot(page, current)
  const table = page.getByRole('table', { name: 'Power and battery health' })
  await expect(table.getByRole('cell', { name: 'Online', exact: true })).toBeVisible()
  await expect(table.getByRole('cell', { name: 'On battery', exact: true })).toBeVisible()
  await snapshot(page, { ...current, quality: 'offline' })
  await expect(table.getByRole('rowheader', { name: /Server rack UPS.*Rack UPS 1500/ })).toBeVisible()
  await expect(table.getByRole('row').filter({ hasText: 'Rack UPS 1500' })).toContainText('Readings unavailable')
  await expect(table.getByRole('row').filter({ hasText: 'network' })).toContainText('Only visible while connected')
  await expect(page.getByRole('heading', { name: 'Edit display name' })).toBeHidden()
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.setViewportSize({ width: 360, height: 900 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await checks()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-saved-inventory.png'), fullPage: true })
})

test('live monitor handles waiting, low battery, stale, malformed, delayed and recovered readings', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await fixtureStream(page)
  await signIn(page)
  await expect(page.getByRole('heading', { name: 'Waiting for readings' })).toBeVisible()
  const time = '2026-11-29T19:45:00Z'
  const battery = {
    source: 'nut', quality: 'fresh', sampledAt: time,
    devices: [{ id: 'rack', state: 'on battery', flags: 'OB LB', charge: 12, runtimeSeconds: 180 }],
  }
  await snapshot(page, battery)
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  await expect(readings.getByText('On battery', { exact: true })).toBeVisible()
  await expect(readings.getByRole('list', { name: 'UPS alerts' })).toContainText('Battery charge is low')
  await expect(readings.getByText('Unknown', { exact: true })).toHaveCount(2)
  await expect(page.getByText('Simulation', { exact: true })).toBeHidden()
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.setViewportSize({ width: 768, height: 900 })
  await page.screenshot({ path: info.outputPath('tablet-low-battery.png') })

  await snapshot(page, { ...battery, quality: 'stale' })
  await expect(page.getByRole('status')).toHaveText('Readings out of date')
  await expect(readings).toBeHidden()
  await expect(page.getByText('Last successful check')).toBeVisible()
  await page.screenshot({ path: info.outputPath('tablet-stale.png') })

  await snapshot(page, '{broken')
  await expect(page.getByRole('status')).toHaveText('Readings unavailable')
  await expect(readings).toBeHidden()

  await page.clock.install()
  await snapshot(page, battery)
  await expect(readings).toBeVisible()
  await page.clock.fastForward(10_001)
  await expect(page.getByRole('status')).toHaveText('Updates delayed')
  await expect(readings).toBeHidden()

  await snapshot(page, { ...battery, devices: [{ id: 'rack', state: 'online', flags: 'OL CHRG', charge: 13 }] })
  await expect(readings.getByText('Battery is charging on utility power.')).toBeVisible()
  await expect(page.getByText('UPS communication restored').first()).toBeVisible()
  expect(errors).toEqual([])
})

test('a closed live stream can recover while the signed-in session remains valid', async ({ page, signIn }) => {
  await fixtureStream(page)
  await page.route('**/api/v1/snapshot', route => route.fulfill({ status: 200, json: {} }))
  await signIn(page)
  const fresh = {
    source: 'simulation', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL' }],
  }
  await snapshot(page, fresh)
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  await expect(readings).toBeVisible()
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('fixture-disconnect', { detail: { closed: true } })))
  await expect(page.getByText('Connection lost', { exact: true })).toBeVisible()
  await expect(readings).toBeHidden()
  await expect(async () => {
    await snapshot(page, fresh)
    await expect(readings).toBeVisible({ timeout: 250 })
  }).toPass({ timeout: 6000 })
})

test('monitor explains NUT codes and shows only available extended readings', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  await signIn(page)
  const current = {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{
      id: 'rack', state: 'online', flags: 'OL CHRG', charge: 98, runtimeSeconds: 1500, loadPercent: 22, inputVolts: 119.6,
      readings: { 'input.frequency': 59.9, 'input.transfer.low': 90, 'output.voltage': 120.1, 'ups.realpower': 220,
        'ups.realpower.nominal': 900, 'ups.power': 235, 'battery.voltage': 26.8, 'battery.temperature': -4.2,
        'battery.runtime.low': 120, 'output.frequency': -1, 'battery.charge.low': 101 },
      details: { 'ups.model': 'UPS 1500', 'ups.mfr': 'UPS manufacturer', 'driver.name': 'usbhid-ups',
        'ups.test.result': 'Done and passed', 'ups.firmware': 'invalid\nvalue', 'driver.parameter.password': 'fixture-secret' },
    }],
  }
  await snapshot(page, current)
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  await expect(readings.getByRole('heading', { name: 'Server rack UPS' })).toBeVisible()
  await expect(readings.getByText('Online', { exact: true })).toBeVisible()
  await expect(readings.getByText('Battery is charging on utility power.')).toBeVisible()
  for (const text of ['UPS 1500', '59.9 Hz', '120.1 V', 'Rated real power', '900 W', '220 W', '235 VA', '26.8 V', '-4.2 °C', '2 min']) {
    await expect(readings.getByText(text, { exact: true })).toBeVisible()
  }
  await expect(readings.getByText('Low charge threshold', { exact: true })).toHaveCount(0)
  await expect(readings.getByText('Output frequency', { exact: true })).toHaveCount(0)
  await expect(readings.getByText('OL', { exact: true })).toBeHidden()
  await readings.getByText('NUT status details', { exact: true }).click()
  await expect(readings.getByText('OL', { exact: true })).toBeVisible()
  await expect(readings.getByText('Utility power is available', { exact: true })).toBeVisible()
  await readings.getByText('Device details', { exact: true }).click()
  await expect(readings.getByText('Done and passed', { exact: true })).toBeVisible()
  await expect(readings.getByText('Firmware', { exact: true })).toHaveCount(0)
  await expect(page.getByText('fixture-secret', { exact: true })).toHaveCount(0)
  for (const [name, width, colorScheme] of [['desktop', 1280, 'light'], ['tablet', 768, 'light'], ['phone', 360, 'dark']] as const) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath(`${name}-expanded-monitor.png`), fullPage: true })
  }

  await snapshot(page, { ...current, devices: [{ ...current.devices[0], state: 'on battery', flags: 'OB LB FSD XYZ', charge: 8, runtimeSeconds: 120 }] })
  await expect(readings.getByText('Forced shutdown', { exact: true })).toBeVisible()
  await expect(readings.getByRole('heading', { name: 'Server rack UPS' })).toBeVisible()
  await expect(readings.getByRole('list', { name: 'UPS alerts' })).toContainText('Battery charge is low')
  const unfamiliarCode = readings.getByText('XYZ', { exact: true })
  if (!await unfamiliarCode.isVisible()) await readings.getByText('NUT status details', { exact: true }).click()
  await expect(unfamiliarCode).toBeVisible()
  await expect(readings.getByText('Unrecognized NUT status code')).toBeVisible()
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-forced-shutdown.png'), fullPage: true })
  await snapshot(page, { ...current, devices: [{ ...current.devices[0], state: 'unknown', flags: 'OFF', loadPercent: 0,
    readings: { ...current.devices[0].readings, 'output.voltage': 0, 'ups.realpower': 0, 'ups.power': 0 } }] })
  await expect(readings.getByText('UPS output off', { exact: true })).toBeVisible()
  await expect(readings.getByRole('heading', { name: 'Server rack UPS' })).toBeVisible()
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: info.outputPath('desktop-ups-output-off.png') })
  await snapshot(page, { ...current, quality: 'stale' })
  await expect(readings).toBeHidden()
  await expect(page.getByText('Last successful check')).toBeVisible()
})

for (const status of [401, 403]) {
  test(`telemetry withdraws readings after HTTP ${status}`, async ({ page, signIn }) => {
    await fixtureStream(page)
    await signIn(page)
    await snapshot(page, {
      source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'rack', state: 'online' }],
    })
    await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeVisible()
    await page.route('**/api/v1/snapshot', route => route.fulfill({ status }))
    await page.evaluate(() => window.dispatchEvent(new Event('fixture-disconnect')))
    await expect(page.getByRole('status')).toHaveText(status === 401 ? 'Session expired' : 'Access denied')
    await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeHidden()
    await expect(page.getByText('Last successful check')).toBeHidden()
    if (status === 401) await expect(page.getByRole('link', { name: 'Return to sign in' })).toBeVisible()
    else await expect(page.getByText('Ask your PowerAcorn administrator for monitor access.')).toBeVisible()
  })
}

test('first USB setup handles no devices, refusal, confirmation, failure and successful retry', async ({ page, signIn }, info) => {
  const names: Record<string, string> = {}
  const identifier = 'cedar-river-12345678'
  await installedProfile(page, names)
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
  await expect(page.getByRole('heading', { name: 'Connect your first UPS' })).toBeVisible()
  await expect(page.getByRole('status')).toHaveText('Waiting for UPS')
  await page.getByText('Check the connection', { exact: true }).click()
  await expect(page.getByText('upsc -l 127.0.0.1')).toBeHidden()
  await page.getByRole('button', { name: 'Advanced connection check' }).click()
  await expect(page.getByText('upsc -l 127.0.0.1')).toBeVisible()
  await page.getByRole('button', { name: 'Advanced connection check' }).click()
  const advanced = page.getByRole('button', { name: 'Advanced connection check' })
  await expect(advanced).toHaveAttribute('aria-expanded', 'false')
  await expect(advanced.locator('svg')).toHaveCSS('transform', 'none')
  await captureSetup(page, info, 'first-ups-setup')

  let requests = 0
  let writes = 0
  await page.route('**/api/v1/ups-setup', async route => {
    if (route.request().method() === 'GET') {
      requests++
      if (requests === 1) return route.fulfill({ json: { ready: true, devices: [] } })
      if (requests === 2) return route.fulfill({ status: 403 })
      return route.fulfill({ json: { ready: true, devices: [{ id: '0764:0601', label: 'CyberPower USB UPS (0764:0601)' }] } })
    }
    writes++
    const body = new URLSearchParams(route.request().postData() ?? '')
    expect(body.get('device')).toBe('0764:0601')
    expect(body.get('name')).toBe('Server rack UPS')
    expect(body.has('password')).toBe(false)
    if (writes === 1) {
      return route.fulfill({ json: { ready: false, issue: 'driver-start', message: 'NUT could not start the USB HID driver. The previous settings were restored.' } })
    }
    names[identifier] = 'Server rack UPS'
    await route.fulfill({ json: { ready: true, identifier, message: 'UPS connected. PowerAcorn is receiving readings.' } })
  })

  await page.getByRole('button', { name: 'Add a UPS' }).click()
  const setup = page.getByRole('region', { name: 'Set up your USB UPS' })
  await expect(setup.getByRole('status')).toContainText('No supported USB UPS found')
  await setup.getByRole('button', { name: 'Scan again' }).click()
  await expect(setup.getByRole('alert')).toContainText('PowerAcorn could not verify this request')
  await setup.getByRole('button', { name: 'Scan again' }).click()
  await expect(setup.getByLabel('USB device')).toHaveAttribute('data-value', '0764:0601')
  await setup.getByText('Fix USB permissions', { exact: true }).click()
  await expect(setup.getByText(/Unplug and reconnect just the USB data cable/)).toBeVisible()
  await setup.getByText('Fix USB permissions', { exact: true }).click()
  await setup.getByLabel('UPS display name').fill('Server rack UPS')
  await setup.getByRole('button', { name: 'Review setup' }).click()
  await expect(setup.getByText('Server rack UPS', { exact: true })).toBeVisible()
  await expect(setup.getByText('USB HID (usbhid-ups)', { exact: true })).toBeVisible()
  await expect(setup.getByText(/attempts to restore the backup/)).toBeVisible()
  await expect(setup.getByLabel('Administrator password')).toHaveCount(0)
  expect(writes).toBe(0)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('browser-ups-setup.png') })
  await setup.getByRole('button', { name: 'Apply setup' }).click()
  await expect(setup.getByRole('alert')).toContainText('previous settings were restored')
  await expect(setup.getByText(/--attr-match=idVendor=0764[\s\S]*--attr-match=idProduct=0601/)).toBeVisible()
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.setViewportSize({ width: 360, height: 900 })
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-setup-usb-permissions.png'), fullPage: true })
  await setup.getByRole('button', { name: 'Apply setup' }).click()
  await expect(setup.getByRole('status')).toContainText('UPS connected')
  await expect(setup.getByText(identifier, { exact: true })).toBeVisible()
  await expect(setup.getByRole('button', { name: /Next step.*Turn on server protection/ })).toBeVisible()
  await setup.getByRole('button', { name: 'View UPS monitor' }).click()
  await snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: identifier, state: 'online' }],
  })
  await expect(page.getByRole('region', { name: 'Selected UPS readings' }).getByRole('heading', { name: 'Server rack UPS' })).toBeVisible()
})

test('Start over reviews the legacy UPS, checks the administrator password and opens first setup again', async ({ page, signIn }, info) => {
  await installedProfile(page, { poweracorn: 'Office UPS' })
  let previews = 0
  let resets = 0
  await page.route('**/api/v1/ups-setup/reset', async route => {
    if (route.request().method() === 'GET') {
      previews++
      return route.fulfill({ json: previews === 1 ?
        { ready: false, message: 'Start over requires current readings showing normal utility power.' } :
        { ready: true, identifier: 'poweracorn' } })
    }
    const body = new URLSearchParams(route.request().postData() ?? '')
    expect(body.get('identifier')).toBe('poweracorn')
    resets++
    if (body.get('password') !== 'fixture-password') return route.fulfill({ status: 401, headers: { 'X-PowerAcorn-Error': '1' }, contentType: 'text/plain', body: 'The administrator password was incorrect. Use the password you sign in with and try again.' })
    await route.fulfill({ json: { ready: true, identifier: 'poweracorn', message: 'Original NUT settings restored. Set up your USB UPS again.' } })
  })
  await page.route('**/api/v1/ups-setup', route => route.fulfill({ json: {
    ready: true, devices: [{ id: '0764:0601', label: 'CyberPower USB UPS (0764:0601)' }],
  } }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'poweracorn', state: 'online' }] })
  await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeVisible()

  await openDeviceFlow(page, 'Add a UPS')
  await page.getByRole('button', { name: 'Reset USB setup', exact: true }).click()
  await page.getByRole('button', { name: 'Start over', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('normal utility power')
  await expect(page.getByRole('button', { name: 'Restore and start over' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Back to UPS setup' }).click()
  await page.getByRole('button', { name: 'Reset USB setup', exact: true }).click()
  await page.getByRole('button', { name: 'Start over', exact: true }).click()
  const review = page.getByRole('region', { name: 'Start over with UPS setup' })
  await expect(review.getByText('poweracorn', { exact: true })).toBeVisible()
  await expect(review.getByText(/Update any clients that use the old identifier/)).toBeVisible()
  expect(resets).toBe(0)
  for (const [width, colorScheme] of [[1280, 'light'], [360, 'dark']] as const) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath(`ups-start-over-${colorScheme}.png`) })
  }
  await review.getByLabel('Administrator password').fill('wrong-password')
  await review.getByRole('button', { name: 'Restore and start over' }).click()
  await expect(review.getByRole('alert')).toContainText('The administrator password was incorrect.')
  await expect(review.getByLabel('Administrator password')).toHaveValue('')
  await review.getByLabel('Administrator password').fill('fixture-password')
  await review.getByRole('button', { name: 'Restore and start over' }).click()
  await expect(page.getByText('Original NUT settings restored. Set up your USB UPS again.')).toBeVisible()
  await expect(page.getByLabel('USB device')).toHaveAttribute('data-value', '0764:0601')
  expect(resets).toBe(2)
})

test('installed Settings and inventory work with live readings and settings stay reachable during outages', async ({ page, signIn }, info) => {
  const names: Record<string, string> = {}
  await installedProfile(page, names)
  await signIn(page)
  const settings = page.getByRole('button', { name: 'Settings', exact: true })
  await expect(settings).toBeVisible()

  const current = { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'poweracorn', state: 'online', charge: 98 }] }
  await snapshot(page, current)
  await expect(page.getByRole('region', { name: 'Selected UPS readings' }).getByRole('heading', { name: 'poweracorn' })).toBeVisible()

  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByText('Connected devices')).toBeVisible()
  await page.getByRole('button', { name: 'Back to UPS devices' }).click()
  await upsAction(page, 'Edit poweracorn', 'Edit display name')
  await page.getByLabel('UPS display name').fill('Office UPS')
  await page.getByRole('button', { name: 'Save display name' }).click()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('Display name saved.')
  const inventory = page.getByRole('table', { name: 'Power and battery health' })
  await expect(inventory.getByRole('rowheader', { name: 'Office UPS' })).toBeVisible()
  await expect(inventory.getByText('poweracorn', { exact: true })).toBeVisible()
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('installed-ups-devices.png') })
  await upsAction(page, /^Edit Office UPS/, 'Edit display name')
  const input = page.getByLabel('UPS display name')
  await input.fill('Office UPS draft')
  await snapshot(page, { ...current, quality: 'offline' })
  await expect(page.getByRole('button', { name: 'Save display name' })).toBeDisabled()
  await expect(input).toHaveValue('Office UPS draft')
  await snapshot(page, current)
  await expect(page.getByRole('button', { name: 'Save display name' })).toBeEnabled()
  await expect(input).toHaveValue('Office UPS draft')
  await page.keyboard.press('Escape')
  const nav = page.getByRole('navigation', { name: 'PowerAcorn sections' })
  await nav.getByRole('button', { name: 'UPS monitor' }).click()
  await expect(page.getByRole('region', { name: 'Selected UPS readings' }).getByRole('heading', { name: 'Office UPS' })).toBeVisible()
  await nav.getByRole('button', { name: 'Troubleshooting' }).click()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  const nutHealth = page.getByRole('region', { name: 'Local NUT monitoring' })
  await expect(nutHealth.getByRole('status')).toHaveText('Readings current')
  await snapshot(page, { ...current, quality: 'offline' })
  await expect(nutHealth.getByRole('status')).toHaveText('Communication lost')
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await settings.click()
  await page.screenshot({ path: info.outputPath('phone-installed-settings.png') })
  const axe = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(axe.violations).toEqual([])
  await page.getByRole('menu', { name: 'Settings' }).getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page.getByRole('heading', { name: 'Sign in to PowerAcorn' })).toBeVisible()
})

test('one device save pins the fingerprint, stores the password and restores the guide on Edit', async ({ page, signIn }, info) => {
  const pin = 'SHA256:' + 'A'.repeat(43)
  let revision = 1
  let settings = { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  await installedProfile(page, { rack: 'Server rack UPS' })
  let logins = 0
  await page.route('**/api/v1/protected-devices/ssh-login', route => {
    const req = route.request().postDataJSON()
    expect(req).toMatchObject({ user: 'upsops', ip: '192.168.1.20', port: 2222, revision: String(revision),
      sshPassword: revision === 1 ? ' fixture ' : 'new fixture' })
    expect(req).not.toHaveProperty('shutdown')
    expect(Object.values(req).filter(value => value === req.sshPassword)).toHaveLength(1)
    if (req.command) {
      expect(req).toMatchObject({ command: 'sudo -S /usr/syno/sbin/synopoweroff', fingerprint: pin, loginCheck: loginOK.loginCheck })
      return route.fulfill({ json: { result: 'authenticated', permission: 'allowed' } })
    }
    logins++
    if (logins === 2) expect(req.fingerprint).toBe(pin)
    return route.fulfill({ json: logins === 1 ? { result: 'password-interrupted', fingerprint: pin } : loginOK })
  })
  const extra: string[] = []
  page.on('request', r => { if (/ssh-identity|ssh-approval/.test(r.url())) extra.push(r.url()) })
  await page.route('**/api/v1/operations-settings', route => {
    if (route.request().method() === 'POST') {
      const update = route.request().postDataJSON()
      expect(update.revision).toBe(String(revision))
      expect(update.edit).toEqual(revision === 1 ? { from: '', to: 'Storage', loginCheck: loginOK.loginCheck, sshPassword: ' fixture ' } :
        { from: 'Storage', to: 'Storage', loginCheck: loginOK.loginCheck, sshPassword: 'new fixture', expected: 'a'.repeat(32) })
      expect(update.settings.devices.Storage.address).toBe(revision === 1 ? '192.168.1.20' : 'storage.lan')
      expect(update.settings.devices.Storage.ssh).toEqual({
        ip: '192.168.1.20', port: 2222, user: 'upsops', fingerprint: pin,
        shutdown: 'sudo -S /usr/syno/sbin/synopoweroff',
      })
      expect(update.settings.devices.Storage.threshold).toEqual({
        trigger: 'charge', limit: 60, secondaryTrigger: 'runtime', secondaryLimit: 15,
      })
      // A previous installation may have stored a different display address.
      update.settings.devices.Storage.address = 'storage.lan'
      update.settings.devices.Storage.ssh.fingerprint = pin
      settings = update.settings
      revision++
    }
    return route.fulfill({ json: { revision: String(revision), settings } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', readings: { 'battery.charge.warning': 35, 'battery.runtime.low': 300 } },
  ] })
  await openShutdown(page, 'Other devices')
  await page.getByRole('button', { name: 'Add device' }).click()
  await page.getByLabel('Device name').fill('Storage')
  const ip = page.getByLabel('Device IP address')
  for (const invalid of ['storage.lan', '192.168.1.256', '8.8.8.8']) {
    await ip.fill(invalid)
    await expect(page.getByRole('button', { name: 'Next', exact: true })).toBeDisabled()
  }
  await ip.fill('192.168.1.20')
  await expect(page.getByLabel('Connection method')).toHaveAttribute('data-value', 'ssh')
  const guide = page.getByLabel('Device guide')
  await choose(guide, 'Synology NAS · DSM')
  await nextStep(page)
  const setupHelp = page.getByRole('button', { name: 'Set up SSH on Synology NAS · DSM' })
  await expect(setupHelp).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByText(/Terminal & SNMP/)).toBeVisible()
  await setupHelp.click()
  await expect(page.getByText(/Terminal & SNMP/)).toBeHidden()
  await expect(page.getByText('Device IP address · 192.168.1.20')).toBeVisible()
  await expect(page.getByLabel('SSH IP address')).toHaveCount(0)
  await page.getByLabel('SSH port').fill('2222')
  await page.getByLabel('SSH username').fill('upsops')
  const password = page.getByLabel('Device SSH password')
  await expect(password).toHaveAttribute('required', '')
  const confirm = page.getByLabel('Confirm SSH password')
  const reveal = page.getByRole('checkbox', { name: 'Show passwords' })
  const feedback = page.locator('#ssh-match')
  const next = page.getByRole('dialog').getByRole('button', { name: 'Next', exact: true })
  await expect(next).toBeDisabled()
  await expect(feedback).toBeEmpty()
  await expect(reveal).not.toBeChecked()
  await password.fill(' fixture ')
  await expect(feedback).toBeEmpty()
  await expect(next).toBeDisabled()
  await confirm.fill('fixture')
  await expect(feedback).toHaveText('Passwords don’t match')
  await expect(password).toHaveAttribute('type', 'password')
  await expect(confirm).toHaveAttribute('type', 'password')
  await reveal.check()
  for (const field of [password, confirm]) {
    await expect(field).toHaveAttribute('type', 'text')
    await expect(field).toHaveAttribute('spellcheck', 'false')
  }
  await expect(password).toHaveValue(' fixture ')
  await expect(confirm).toHaveValue('fixture')
  await reveal.uncheck()
  await expect(password).toHaveAttribute('type', 'password')
  await expect(confirm).toHaveAttribute('type', 'password')
  await expect(next).toBeDisabled()
  await expect(confirm).toHaveAttribute('aria-invalid', 'true')
  expect(await confirm.evaluate((el: HTMLInputElement) => el.validationMessage)).toBe('')
  await confirm.press('Enter')
  await expect(page.getByRole('dialog')).toContainText('Step 2 of 5')
  await captureSetup(page, info, 'ssh-mismatch', false)
  await expect(feedback).toHaveCSS('color', 'rgb(166, 57, 49)')
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(feedback).toHaveCSS('color', 'rgb(243, 146, 137)')
  await page.emulateMedia({ colorScheme: 'light' })
  expect(logins).toBe(0)
  await confirm.fill(' fixture ')
  await expect(feedback).toHaveText('Passwords match')
  await expect(next).toBeEnabled()
  await expect(confirm).toHaveAttribute('aria-invalid', 'false')
  await password.fill('fixture')
  await expect(feedback).toHaveText('Passwords don’t match')
  await expect(next).toBeDisabled()
  await password.fill(' fixture ')
  await expect(feedback).toHaveText('Passwords match')
  await captureSetup(page, info, 'ssh-login', false)
  await reveal.check()
  await page.getByRole('button', { name: 'Back', exact: true }).click()
  await nextStep(page)
  await expect(reveal).not.toBeChecked()
  await expect(password).toHaveAttribute('type', 'password')
  await expect(confirm).toHaveAttribute('type', 'password')
  await expect(feedback).toHaveText('Passwords match')
  expect(logins).toBe(0)
  await reveal.check()
  await nextStep(page)
  await expect(reveal).toBeHidden()
  await expect(password).toHaveAttribute('type', 'password')
  await expect(confirm).toHaveAttribute('type', 'password')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Step 3 of 5')
  await expect(dialog).toContainText('Login not confirmed')
  await expect(dialog.getByRole('button', { name: 'Next' })).toBeDisabled()
  await expect(dialog).not.toContainText(' fixture ')
  expect(revision).toBe(1)
  await dialog.screenshot({ path: info.outputPath('login-failed.png') })
  await dialog.getByRole('button', { name: 'Try again' }).click()
  await expect(dialog).toContainText('Password login verified')
  await expect(dialog).toContainText(pin)
  await nextStep(page)
  const sudo = page.getByLabel('Use the saved SSH password for sudo')
  await expect(sudo).toBeChecked()
  await sudo.click()
  await expect(dialog.getByLabel('Shutdown command', { exact: true })).toHaveValue('sudo -n /usr/syno/sbin/synopoweroff')
  await sudo.click()
  await expect(page.getByRole('dialog')).toContainText('Shutdown command and timing')
  await expect(page.getByLabel('Charge remaining (%)')).toHaveValue('60')
  await page.getByText('Add another shutdown condition').click()
  await expect(page.getByLabel('Minutes remaining')).toHaveValue('15')
  await expect(dialog).not.toContainText('NUT may shut down the PowerAcorn server first')
  await page.getByLabel('Minutes remaining').fill('8')
  await expect(dialog).toContainText('NUT may shut down the PowerAcorn server first')
  await page.getByLabel('Minutes remaining').fill('15')
  await page.getByText('Remove second condition').click()
  await expect(page.getByLabel('Minutes remaining')).toHaveCount(0)
  await page.getByText('Add another shutdown condition').click()
  await page.getByLabel('This device provides the network').check()
  await expect(page.getByLabel('Charge remaining (%)')).toHaveValue('50')
  await expect(page.getByLabel('Minutes remaining')).toHaveValue('10')
  await expect(dialog).not.toContainText('NUT may shut down the PowerAcorn server first')
  await page.getByLabel('This device provides the network').uncheck()
  await expect(page.getByLabel('Charge remaining (%)')).toHaveValue('60')
  await expect(page.getByLabel('Minutes remaining')).toHaveValue('15')
  await page.getByText('Remove second condition').scrollIntoViewIfNeeded()
  await captureSetup(page, info, 'second-condition', false)
  await nextStep(page)
  await expect(page.getByRole('dialog')).toContainText('Review and save')
  await expect(dialog).toContainText('Login and shutdown permission verified')
  const save = page.getByRole('button', { name: /^Save / })
  await expect(save).toHaveCount(1)
  await save.click()
  await expect(page.getByText('Saved SSH fingerprint for Storage', { exact: false })).toContainText(pin)
  await expect(page.getByRole('button', { name: 'SSH access' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Edit Storage' }).click()
  await expect(ip).toHaveValue('192.168.1.20')
  await expect(dialog).toContainText('Previously listed as storage.lan')
  await nextStep(page)
  await expect(setupHelp).toHaveAttribute('aria-expanded', 'false')
  await expect(password).toHaveValue('')
  await expect(password).not.toHaveAttribute('required', '')
  await expect(reveal).toHaveCount(0)
  await expect(next).toBeEnabled()
  await password.fill('temporary')
  await expect(next).toBeDisabled()
  await confirm.fill('temporary')
  await reveal.check()
  await password.clear()
  await expect(password).toHaveAttribute('type', 'password')
  await expect(confirm).toHaveCount(0)
  await expect(reveal).toHaveCount(0)
  await expect(next).toBeEnabled()
  await password.fill('new fixture')
  await confirm.fill('wrong')
  await expect(next).toBeDisabled()
  await confirm.clear()
  await expect(reveal).not.toBeChecked()
  await expect(feedback).toBeEmpty()
  await confirmSSH(page, 'new fixture')
  expect(logins).toBe(3)
  await expect(page.getByLabel('Minutes remaining')).toHaveValue('15')
  await expect(guide).toContainText('Synology NAS')
  await save.click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(revision).toBe(3)
  expect(extra).toEqual([])
})

test('key-only login and a changed host key explain why password shutdown is blocked', async ({ page, signIn }) => {
  await installedProfile(page, {})
  const ssh = { guide: 'QNAP NAS · QTS', ip: '192.168.1.2', port: 22, user: 'root', fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' }
  const settings = { batteries: {}, shutdown: {}, recovery: {}, notifications: [], devices: { Gateway: { address: ssh.ip, ups: 'rack', adapter: 'ssh', ssh } } }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings } }))
  let result = 'public-key-only'
  let removed = false
  await page.route('**/api/v1/protected-devices/ssh-key', route => {
    const q = route.request().postDataJSON()
    if (q.action === 'remove') {
      expect(q.expected).toBe(ssh.fingerprint)
      removed = true
      return route.fulfill({ json: { result: 'key-removed' } })
    }
    if (q.purpose === '') return route.fulfill({ json: { result: 'key-ready', fingerprint: ssh.fingerprint } })
    return route.fulfill({ json: q.action === 'status' ? { result: 'password-ready', revision: 'a'.repeat(32) } : { result } })
  })
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const check = page.getByRole('button', { name: 'Test connection' })
  await check.click()
  await expect(page.getByRole('alert')).toContainText('PowerAcorn needs password login for shutdown.')
  await page.keyboard.press('Escape')
  result = 'host-key-mismatch'
  await check.click()
  await expect(page.getByRole('alert')).toContainText('No password sent')
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Edit Gateway' }).click()
  await nextStep(page)
  await page.getByRole('button', { name: 'Remove old SSH key' }).click()
  await page.getByRole('button', { name: 'Remove SSH key', exact: true }).click()
  await expect(page.getByText('SSH key removed from PowerAcorn.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Remove old SSH key' })).toHaveCount(0)
  expect(removed).toBe(true)
  await nextStep(page)
  await expect(page.getByLabel('Device guide')).toContainText('QNAP NAS')
  await expect(page.locator('input[name=ssh-guide]')).toHaveValue('QNAP NAS · QTS')
  await page.getByLabel('Shutdown command', { exact: true }).fill('/sbin/shutdown -p now')
  await expect(page.locator('input[name=ssh-guide]')).toHaveCount(0)
})

test('interrupted setup recovery requires review and rescans after an exact restore', async ({ page, signIn }, info) => {
  const identifier = 'cedar-river-12345678'
  let restored = false
  await installedProfile(page, {})
  await page.route('**/api/v1/ups-setup', route => route.fulfill({ json: restored ?
    { ready: true, devices: [{ id: '0764:0601', label: 'CyberPower USB UPS' }] } :
    { ready: false, issue: 'setup-interrupted', message: 'The previous UPS setup was interrupted.' } }))
  await page.route('**/api/v1/ups-setup/recover', async route => {
    if (route.request().method() === 'GET') {
      await route.fulfill({ json: { ready: true, identifier, health: { setup: 'interrupted' } } })
      return
    }
    const fields = new URLSearchParams(route.request().postData() ?? '')
    expect(fields.get('identifier')).toBe(identifier)
    expect(fields.get('password')).toBe('fixture password')
    restored = true
    await route.fulfill({ json: { ready: true, issue: 'setup-restored', message: 'The pre-setup NUT settings were restored.' } })
  })
  await signIn(page)

  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByRole('heading', { name: 'Previous setup was interrupted' })).toBeVisible()
  expect(restored).toBe(false)
  await page.getByRole('button', { name: 'Review recovery' }).click()
  const dialog = page.getByRole('alertdialog', { name: 'Recover interrupted setup' })
  await expect(dialog.getByText(/restores the original NUT files/)).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop-setup-recovery.png') })
  await dialog.getByLabel('Administrator password').fill('fixture password')
  await dialog.getByRole('button', { name: 'Recover setup' }).click()
  await expect(page.getByText('The pre-setup NUT settings were restored.')).toBeVisible()
  await expect(page.getByLabel('USB device')).toHaveAttribute('data-value', '0764:0601')
  await expect(page.getByRole('heading', { name: 'Previous setup was interrupted' })).toHaveCount(0)
})

test('diagnostics shows a history failure independently of current UPS readings', async ({ page, signIn }, info) => {
  let history = 'unavailable'
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    automation: 'reachable', history, setup: { setup: 'interrupted', server: 'active', monitor: 'inactive' },
    certificateExpires: '2028-01-01T10:00:00Z',
  } }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
  await expect(page.getByRole('heading', { name: 'USB setup didn’t finish.' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Connect your first UPS' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Resume UPS setup' })).toBeVisible()
  await page.getByRole('button', { name: 'Troubleshooting', exact: true }).click()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText('Waiting for UPS', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Resume UPS setup' }).click()
  await expect(page.getByRole('heading', { name: 'Add a UPS', exact: true })).toBeVisible()
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL' },
  ] })
  await page.getByRole('button', { name: 'Troubleshooting', exact: true }).click()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText('Readings current', { exact: true })).toBeVisible()
  await expect(page.getByText('Check the connection', { exact: true })).toHaveCount(0)
  await expect(page.getByText('Unavailable, retrying', { exact: true })).toBeVisible()
  await expect(page.getByText('Recovery needed', { exact: true })).toBeVisible()
  await expect(page.getByText(/Native NUT shutdown monitoring is inactive/)).toBeVisible()
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.getByRole('heading', { name: 'Service health', exact: true }).scrollIntoViewIfNeeded()
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-service-health.png'), fullPage: true })
  history = 'recording'
  await page.getByRole('button', { name: 'Refresh service status' }).click()
  await expect(page.getByText('Recording', { exact: true })).toBeVisible()
  await expect(page.getByText('Unavailable, retrying', { exact: true })).toHaveCount(0)
})

test('multi-UPS battery records and mappings retain the selected UPS across list changes', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (['error', 'warning'].includes(message.type())) errors.push(message.text()) })
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Office UPS', lab: 'Lab UPS' })
  let settings = {
    batteries: { rack: { installed: '2022-01-07', review: '2025-01-07' }, lab: { installed: '2026-03-05', review: '2030-03-05' } },
    devices: {}, shutdown: {}, recovery: {}, notifications: [],
  }
  await page.route('**/api/v1/operations-settings', async route => {
    if (route.request().method() === 'POST') settings = route.request().postDataJSON().settings
    await route.fulfill({ json: { revision: '1', settings } })
  })
  await signIn(page)
  const desk = { id: 'desk', state: 'online', charge: 93, flags: 'OL', details: { 'ups.test.result': 'Passed' } }
  const rack = { id: 'rack', state: 'online', charge: 84, flags: 'OL RB', details: { 'ups.test.result': 'Failed' } }
  const live = { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [desk, rack] }
  await snapshot(page, live)
  await page.getByRole('button', { name: 'UPS devices' }).click()
  await expect(page).toHaveURL('https://localhost:8443/#/ups-devices')
  await expect(page).toHaveTitle('UPS devices · PowerAcorn')
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  const table = page.getByRole('table', { name: 'Power and battery health' })
  await expect(table.getByRole('row')).toHaveCount(4)
  await expect(table.getByText('Review due')).toBeVisible()
  await expect(table.getByText('UPS reports battery replacement needed')).toBeVisible()
  for (const [width, theme] of [[1280, 'light'], [768, 'dark'], [360, 'dark'], [320, 'light']] as const) {
    await page.setViewportSize({ width, height: 860 })
    await page.emulateMedia({ colorScheme: theme })
    await snapshot(page, live)
    await expect(table.getByText('93%')).toBeVisible()
    if (width === 768) {
      const warning = table.locator('.replace-battery')
      expect(await warning.evaluate(node => {
        const word = document.createRange()
        const start = node.textContent!.indexOf('replacement')
        word.setStart(node.firstChild!, start)
        word.setEnd(node.firstChild!, start + 'replacement'.length)
        return word.getClientRects().length === 1 && node.scrollWidth <= node.clientWidth
      })).toBe(true)
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    if (width === 1280 || width === 360) {
      expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    }
    await page.screenshot({ fullPage: true, path: info.outputPath(width + '-battery-records.png') })
  }
  await upsAction(page, /^Edit Office UPS/, 'Edit dates')
  await page.getByLabel('Installation date').fill('2025-12-07')
  await snapshot(page, { ...live, devices: [rack] })
  await expect(page.getByRole('dialog')).toContainText('Office UPS')
  await expect(page.getByRole('dialog')).toContainText('Current readings are unavailable')
  await page.getByRole('button', { name: 'Save service record' }).click()
  await expect(page.getByText('Battery dates saved for Office UPS.')).toBeVisible()
  expect(settings.batteries).toMatchObject({ desk: { installed: '2025-12-07' }, rack: { installed: '2022-01-07' } })

  const extra = { ...desk, id: 'spare' }
  await snapshot(page, { ...live, devices: [rack, extra] })
  await openShutdown(page, 'Other devices')
  await page.getByRole('button', { name: 'Add device' }).click()
  await choose(page.getByLabel('Connection method'), 'native-nut')
  const select = page.getByLabel('Which UPS powers this device?')
  await choose(select, 'spare')
  await snapshot(page, { ...live, devices: [rack] })
  await expect(select).toHaveAttribute('data-value', 'spare')
  await expect(select).toContainText('last seen')
  await page.getByLabel('Device name').fill('Storage')
  await page.getByLabel('Host name or IP address').fill('storage.lan')
  await page.getByRole('button', { name: 'Save device' }).click()
  await expect(page.getByText('Device saved for Storage.')).toBeVisible()
  expect(settings.devices).toMatchObject({ Storage: { ups: 'spare' } })
  expect(errors).toEqual([])
})

test('diagnostics and setup identify changed NUT files without offering to overwrite them', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  const health = { setup: 'clear', monitor: 'failed', server: 'active', configuration: 'changed', changedFiles: ['ups.conf'] }
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    automation: 'reachable', history: 'recording', setup: health, certificateExpires: '2028-01-01T10:00:00Z',
  } }))
  await page.route('**/api/v1/ups-setup/recover', route => {
    expect(route.request().method()).toBe('GET')
    return route.fulfill({ json: { ready: true, health } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL' },
  ] })
  await page.getByRole('button', { name: 'Troubleshooting', exact: true }).click()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  const warning = page.getByText(/NUT settings changed after USB setup/)
  await expect(warning).toContainText('ups.conf')
  await expect(page.getByText(/could not confirm that the native NUT shutdown monitor is running/)).toBeVisible()
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ fullPage: true, path: info.outputPath('desktop-configuration-changes.png') })
  await page.setViewportSize({ width: 360, height: 850 })
  await page.emulateMedia({ colorScheme: 'dark' })

  await openDeviceFlow(page, 'Add a UPS')
  await expect(warning).toContainText('ups.conf')
  await expect(page.getByRole('button', { name: 'Start over' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Apply setup' })).toHaveCount(0)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ fullPage: true, path: info.outputPath('phone-configuration-changes.png') })
})

test('inventory review, security activity, native protection and relay delivery', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (['error', 'warning'].includes(message.type())) errors.push(message.text()) })
  await installedProfile(page, { rack: 'Server rack UPS' })
  const saved = { id: 'rack', model: 'Rack 1500', driver: 'usbhid-ups' }
  let removed = false
  await page.route('**/api/v1/ups-inventory', route => {
    if (route.request().method() === 'POST') {
      expect(route.request().postDataJSON()).toEqual({ device: saved, password: 'fixture only' })
      removed = true
    }
    return route.fulfill({ json: removed ? [] : [saved] })
  })
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    automation: 'reachable', history: 'recording', certificateExpires: '2027-06-01T00:00:00Z',
    setup: { server: 'active', setup: 'clear', monitor: 'active', monitorBoot: 'disabled', primary: 'partial', serverBoot: 'enabled', drivers: [{ id: 'rack', state: 'active', boot: 'generated' }] },
  } }))
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1',
    settings: { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: ['on_battery'] } } }))
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { id: 1, at: '2026-12-01T07:31:00Z', device: 'rack', kind: 'on_battery' },
  ] }))
  const at = '2026-12-01T09:45:00Z'
  await page.route('**/api/v1/access/sessions', route => route.fulfill({ json: [
    { id: 'current', current: true, address: '192.168.1.42', created: '2026-12-01T08:00:00Z', active: at },
  ] }))
  await page.route('**/api/v1/access/activity', route => route.fulfill({ json: [
    { action: 'password-reset', address: '', actor: 'root', success: true, at },
    { action: 'device-on', address: '192.168.1.42', actor: 'administrator', success: true, at },
    { action: 'forget-ups', address: '192.168.1.42', actor: 'administrator', success: true, at },
    { action: 'sign-in', address: '192.168.1.45', actor: 'anonymous', success: false, at: '2026-12-01T07:15:00Z' },
  ] }))
  let sent = false
  await page.route('**/api/v1/notifications/mail', route => {
    const test = route.request().method() === 'POST'
    if (test) {
      expect(route.request().postDataJSON()).toEqual({ action: 'test' })
      sent = true
    }
    return route.fulfill({ json: { state: 'configured', deliveries: [
      ...sent ? [{ id: 2, kind: 'test', at, attempts: test ? 0 : 1, status: test ? 'queued' : 'accepted' }] : [],
      { id: 1, kind: 'on_battery', at: '2026-12-01T07:31:00Z', device: 'rack', attempts: 3, status: 'failed' },
    ] } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 98, runtimeSeconds: 540 },
  ] })
  const open = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Device selection' })).toHaveCount(0)
  await expect(page.getByText(/readings alone|^Host shutdown|shutdown protection/i)).toHaveCount(0)
  await page.screenshot({ path: info.outputPath('desktop-single-ups.png'), fullPage: true })
  await open('Troubleshooting')
  await expect(page).toHaveTitle('Troubleshooting · PowerAcorn')
  await open('UPS devices')
  await upsAction(page, /^Edit Server rack UPS/, 'Remove saved details')
  const dialog = page.getByRole('alertdialog', { name: 'Remove saved UPS' })
  await expect(dialog.getByText(/NUT continues monitoring/)).toBeVisible()
  await page.keyboard.press('Escape')
  expect(removed).toBe(false)
  await upsAction(page, /^Edit Server rack UPS/, 'Remove saved details')
  await dialog.getByLabel('Administrator password').fill('fixture only')
  await open('Remove from inventory')
  await expect(page.getByText('Only visible while connected')).toBeVisible()
  await open('Troubleshooting')
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText('Start rack at boot').locator('+ dd')).toHaveText('Generated by systemd')
  const protection = page.getByRole('region', { name: 'Server protection' })
  await expect(protection.getByText('Some local UPS entries matched')).toBeVisible()
  await expect(page.getByText(/The monitor is running. Review/)).toBeVisible()
  await open('Shutdown')
  await open('Verify server protection')
  await expect(page.getByText(/Server protection depends on the NUT shutdown monitor/)).toBeVisible()
  await open('Verify server protection')

  await page.screenshot({ path: info.outputPath('desktop-native-evidence.png'), fullPage: true })
  await open('Settings')
  await page.getByRole('menuitem', { name: 'Password and sign-ins' }).click()
  await page.getByText('Security activity', { exact: true }).click()
  await expect(page.getByText('192.168.1.45')).toBeVisible()
  await expect(page.getByText('Turn on device shutdown')).toBeVisible()
  const resetEvent = page.getByRole('row').filter({ hasText: 'Reset administrator password' })
  await expect(resetEvent).toContainText('Linux root')
  await expect(resetEvent).toContainText('Host terminal')
  await expect(page.getByRole('button', { name: 'Refresh activity' }).locator('svg')).toBeVisible()
  await open('Refresh activity')
  await expect(page.getByRole('table', { name: 'Security activity' }).getByText('Remove saved UPS')).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop-security-activity.png'), fullPage: true })
  await open('Alerts')
  await expect(page).toHaveTitle('Alerts · PowerAcorn')
  await expect(page).toHaveURL(/#\/alerts$/)
  await open('Send test email')
  await expect(page.getByText(/Test email queued/)).toBeVisible()
  await expect(page.getByRole('button', { name: /^Refresh/ })).toHaveCount(1)
  await Promise.all([
    page.waitForResponse('**/api/v1/notifications/mail'),
    page.waitForResponse('**/api/v1/history'),
    open('Refresh'),
  ])
  await expect(page.getByText('Accepted by email server', { exact: true })).toBeVisible()
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme: width === 360 ? 'dark' : 'light' })
    await expect(page.locator('vite-error-overlay')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath('mail-' + width + '.png'), fullPage: true })
  }
  expect(errors).toEqual([])
})

test('group USB setup keeps matching models distinct through review, live readings and Start over', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (['error', 'warning'].includes(message.type())) errors.push(message.text()) })
  const names: Record<string, string> = {}
  const devices = ['1-2', '1-3'].map((port, index) => ({
    id: '0764:0601:' + String(index + 1).repeat(32), label: 'CyberPower USB UPS (0764:0601) · USB ' + port,
  }))
  const ids = ['cedar-river-12345678', 'olive-field-23456789']
  await installedProfile(page, names)
  let scans = 0
  let applied = false
  let reset = false
  await page.route('**/api/v1/ups-setup', async route => {
    if (route.request().method() === 'GET') {
      if (!scans++) return route.fulfill({ json: { ready: true, issue: 'ambiguous-usb',
        message: 'Some identical USB devices have missing, unsupported or repeated serial numbers.' } })
      return route.fulfill({ json: { ready: true, devices } })
    }
    const data = new URLSearchParams(route.request().postData() ?? '')
    expect(data.getAll('device')).toEqual(devices.map(device => device.id))
    expect(data.getAll('name')).toEqual(['Server rack', 'Network closet'])
    expect(data.has('password')).toBe(false)
    applied = true
    names[ids[0]] = 'Server rack'
    names[ids[1]] = 'Network closet'
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
      devices: ids.map(id => ({ id, state: 'online', flags: 'OL' })) })
    await route.fulfill({ json: { ready: true, identifier: ids[0], additional: ids.slice(1), message: 'Readings verified for both devices.' } })
  })
  await page.route('**/api/v1/ups-setup/reset', async route => {
    if (route.request().method() === 'POST') {
      const data = new URLSearchParams(route.request().postData() ?? '')
      expect(data.getAll('identifier')).toEqual(ids)
      expect(data.get('password')).toBe('fixture only')
      reset = true
    }
    await route.fulfill({ json: { ready: true, identifier: ids[0], additional: ids.slice(1) } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await click('Add a UPS')
  await expect(page.getByRole('alert')).toContainText('repeated serial numbers')
  await expect(page.getByRole('button', { name: 'Review setup' })).toHaveCount(0)
  await click('Scan again')
  await expect(page).toHaveTitle('Add a UPS · PowerAcorn')
  await expect(page).toHaveURL(/#\/ups-devices\/add$/)
  const row = (port: string) => page.getByRole('checkbox', { name: new RegExp(port) })
  await row('1-3').check()
  await page.getByLabel(/UPS display name.*1-3/).fill('Network closet')
  await row('1-2').check()
  await page.getByLabel(/UPS display name.*1-2/).fill('Server rack')
  await row('1-3').uncheck()
  await row('1-3').check()
  await expect(page.getByLabel(/UPS display name.*1-3/)).toHaveValue('Network closet')
  await page.setViewportSize({ width: 1280, height: 960 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.screenshot({ path: info.outputPath('desktop-usb-group.png'), fullPage: true })
  await click('Review setup')
  await expect(page.getByText(/share one setup/)).toBeVisible()
  await click('Back')
  await expect(page.getByLabel(/UPS display name.*1-2/)).toHaveValue('Server rack')
  await click('Review setup')
  expect(applied).toBe(false)
  await page.setViewportSize({ width: 360, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.screenshot({ path: info.outputPath('phone-usb-group.png'), fullPage: true })
  await click('Apply setup')
  await expect(page.getByText('Readings verified for both devices.')).toBeVisible()
  for (const id of ids) await expect(page.getByText(id, { exact: true })).toBeVisible()
  await click('View UPS monitor')

  await openDeviceFlow(page, 'Add a UPS')
  await click('Reset USB setup')
  await click('Start over')
  await expect(page.getByText(/all 2 UPS devices/)).toBeVisible()
  for (const id of ids) await expect(page.getByText(id, { exact: true })).toBeVisible()
  expect(reset).toBe(false)
  await page.getByLabel('Administrator password').fill('fixture only')
  await click('Restore and start over')
  await expect(row('1-3')).toBeVisible()
  expect(reset).toBe(true)
  expect(errors).toEqual([])
})

test('remote SMTP setup, TLS check and disable, sampled history with gaps', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (['error', 'warning'].includes(message.type())) errors.push(message.text()) })
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1',
    settings: { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] } } }))
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  await page.route('**/api/v1/history/samples?*', route => route.fulfill({ json: {
    device: 'rack', devices: ['rack'], days: 1, retentionDays: 1, readings: Array.from({ length: 36 }, (_, index) => ({
      at: new Date(Date.UTC(2026, 11, 1, 10, index * 5)).toISOString(), charge: Math.min(100, 72 + Math.abs(index - 13) * 2),
      ...(index === 20 ? {} : { inputVolts: index < 12 ? 120 : index < 24 ? 122 : 121 }),
    })) } }))
  let saved: object | undefined
  let checked = false
  await page.route('**/api/v1/notifications/mail', route => {
    const req = route.request().method() === 'POST' ? route.request().postDataJSON() : undefined
    if (req?.action === 'save') {
      expect(req.revision).toBe(saved ? 'saved' : 'new')
      expect(req).not.toHaveProperty('password')
      expect(req.route.endpoint.to).toBe(saved ? 'updated@example.org' : 'ups@example.org')
      expect(req.credentials).toEqual({ username: 'sender@example.org', password: 'fixture smtp' })
      expect(req.route).toMatchObject({ endpoint: { host: 'smtp.example.org', port: 465, tls: 'implicit', authenticate: true },
        events: ['low_battery', 'devices_still_unreachable'], devices: ['rack'], cooldown: 60, recoveryMinutes: 12 })
      saved = req.route
    }
    if (req?.action === 'check') {
      expect(req).toEqual({ action: 'check', revision: 'saved' })
      checked = true
    }
    if (req?.action === 'disable') {
      expect(req).toEqual({ action: 'disable', revision: 'saved' })
      saved = undefined
    }
    return route.fulfill({ json: saved ? { state: 'configured', route: saved, revision: 'saved', result: checked ? 'connected' : 'saved' } : { state: 'disabled', revision: 'new' } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 98, runtimeSeconds: 540 },
  ] })
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await click('Alerts')
  await expect(page).toHaveTitle('Alerts · PowerAcorn')
  await click('Set up email alerts')
  const dialog = page.getByRole('dialog')
  expect(new URL(page.url()).origin).toBe('https://localhost:8443')
  await expect(dialog.locator('input[type=password]')).toHaveCount(1)
  await choose(dialog.getByLabel('Provider'), 'Gmail')
  await expect(dialog.getByLabel('SMTP hostname')).toHaveValue('smtp.gmail.com')
  await choose(dialog.getByLabel('Provider'), 'Outlook.com')
  await expect(dialog.getByText(/Microsoft OAuth/)).toBeVisible()
  await choose(dialog.getByLabel('Provider'), 'Fastmail')
  await expect(dialog.getByLabel('SMTP hostname')).toHaveValue('smtp.fastmail.com')
  await expect(dialog.getByRole('combobox', { name: 'Port' })).toBeHidden()
  await page.screenshot({ path: info.outputPath('email-provider.png') })
  await click('Advanced email settings')
  await dialog.getByLabel('SMTP hostname').fill('smtp.example.org')
  await choose(dialog.getByRole('combobox', { name: 'Port' }), '465')
  await nextStep(page)
  await expect(dialog.getByText(/Email rules · 9 events/)).toBeVisible()
  await dialog.getByText(/Email rules ·/).click()
  await expect(dialog.getByLabel('Battery review due')).toBeChecked()
  await expect(dialog.getByLabel('Shutdown failed')).toBeChecked()
  await expect(dialog.getByLabel('Power recovery scheduled')).toBeChecked()
  await expect(dialog.getByLabel('Power recovery needs attention')).toBeChecked()
  await expect(dialog.getByLabel('Shutdown command accepted')).not.toBeChecked()
  await dialog.getByLabel('Server rack UPS').check()
  await click('Clear events')
  await dialog.getByLabel('Low battery', { exact: true }).check()
  const recovery = dialog.getByLabel('Devices still unreachable after power returns')
  await expect(recovery).not.toBeChecked()
  await recovery.check()
  const delay = dialog.getByLabel(/Wait after power returns/)
  await expect(delay).toHaveValue('5')
  await delay.fill('12')
  const cooldown = dialog.getByLabel('Repeat alert cooldown')
  await cooldown.fill('3601')
  await dialog.getByText(/Email rules ·/).click()
  await expect(cooldown).toBeHidden()
  await nextStep(page)
  await expect(cooldown).toBeFocused()
  await expect(cooldown).toHaveValue('3601')
  await cooldown.fill('60')
  await nextStep(page)
  await dialog.getByLabel('SMTP password').fill('fixture')
  await click('Back')
  await click('Back')
  await dialog.getByLabel('SMTP hostname').fill('smtp.other.example.org')
  await dialog.getByLabel('SMTP hostname').fill('smtp.example.org')
  await nextStep(page)
  await nextStep(page)
  await expect(dialog.getByLabel('SMTP password')).toHaveValue('')
  await dialog.getByLabel('Sender email').fill('sender@example.org')
  await dialog.getByLabel('Recipient email').fill('ups@example.org')
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme: width === 360 ? 'dark' : 'light' })
    expect(await dialog.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
    await expect(page.locator('vite-error-overlay')).toHaveCount(0)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a','wcag2aa','wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath('smtp-' + width + '.png') })
  }
  await dialog.getByLabel('SMTP username').fill('sender@example.org')
  await dialog.getByLabel('SMTP password').fill('fixture smtp')
  await expect(dialog.getByLabel(/administrator password/i)).toHaveCount(0)
  await click('Save email server')
  await click('Check connection')
  await expect(page.getByText(/Verified the encrypted connection and SMTP login/)).toBeVisible()
  await click('Edit email alerts')
  await nextStep(page)
  await nextStep(page)
  await expect(dialog.getByLabel('SMTP password')).toHaveValue('')
  await expect(dialog.getByLabel(/administrator password/i)).toHaveCount(0)
  await dialog.getByLabel('Recipient email').fill('updated@example.org')
  await dialog.getByLabel('SMTP username').fill('sender@example.org')
  await dialog.getByLabel('SMTP password').fill('fixture smtp')
  await click('Save email server')
  await expect(page.getByText(/→ updated@example.org/)).toBeVisible()
  await click('Disable email')
  const confirmation = page.getByRole('alertdialog', { name: 'Disable email delivery' })
  await expect(confirmation).toBeVisible()
  await expect(confirmation.locator('input[type=password]')).toHaveCount(0)
  await page.screenshot({ path: info.outputPath('smtp-disable-360.png') })
  await page.keyboard.press('Escape')
  await expect(page.getByText(/→ updated@example.org/)).toBeVisible()
  await click('Disable email')
  await expect(confirmation.getByLabel(/administrator password/i)).toHaveCount(0)
  await click('Remove email server and disable email')
  await expect(page.getByText(/Email disabled/)).toBeVisible()
  await page.setViewportSize({ width: 1280, height: 900 })
  await click('History')
  await page.getByRole('tab', { name: 'Readings' }).click()
  await expect(page.getByText('Minimum 72% · Maximum 100%')).toBeVisible()
  await choose(page.getByRole('combobox', { name: 'Measurement' }), 'inputVolts')
  await expect(page.getByText('Minimum 120 V · Maximum 122 V')).toBeVisible()
  expect((await page.locator('.reading-trends svg[role=img] path').first().getAttribute('d'))?.split('M')).toHaveLength(3)
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveAttribute('href', /input%20voltage/i)
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme: width === 360 ? 'dark' : 'light' })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a','wcag2aa','wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath('trends-' + width + '.png'), fullPage: true })
  }
  expect(errors).toEqual([])
})

test('active native protection explains why USB changes are unavailable', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Rack UPS' })
  await page.route('**/api/v1/ups-setup/recover', route => route.fulfill({ json: {
    ready: true, health: { setup: 'clear', monitor: 'active', supply: 'rack', logins: 1 },
  } }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', devices: [{ id: 'rack', state: 'online' }] })
  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByText(/while NUT is protecting this server/)).toBeVisible()
  await expect(page.getByText(/monitor is running for/)).toContainText('Rack UPS')
  await expect(page.getByRole('button', { name: /Scan for UPS|Reset USB setup/ })).toHaveCount(0)
  await captureSetup(page, info, 'usb-protected')
  await page.getByRole('button', { name: 'Review in Troubleshooting' }).click()
  await expect(page).toHaveTitle('Troubleshooting · PowerAcorn')
  await page.route('**/api/v1/ups-setup/recover', route => route.fulfill({ json: {
    ready: true, health: { setup: 'clear', monitor: 'active' },
  } }))
  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByText(/couldn’t verify which UPS protects/)).toBeVisible()
  await expect(page.getByRole('button', { name: /Scan for UPS|Reset USB setup/ })).toHaveCount(0)
})

test('Server protection can be set up later without resetting an existing UPS', async ({ page, signIn }, info) => {
  await installedProfile(page, { poweracorn: 'Office UPS' })
  let writes = 0
  await page.route('**/api/v1/ups-setup/shutdown', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: {
      ready: true, message: 'Choose the UPS connected to this host’s battery-backed power outlet.',
      devices: [{ id: 'poweracorn', label: 'CyberPower USB UPS (0764:0601) · USB 1-2' }, { id: 'desk', label: 'CyberPower USB UPS (0764:0601) · USB 1-3' }],
    } })
    const data = new URLSearchParams(route.request().postData() ?? '')
    expect(Object.fromEntries(data)).toEqual({ identifier: 'poweracorn', confirm: 'local-primary', password: 'fixture-password' })
    writes++
    await route.fulfill({ json: writes === 1 ? { ready: false, message: 'Could not activate NUT monitoring. The original settings were restored.' } : { ready: true, message: 'NUT’s monitor is running.' } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'poweracorn', state: 'online' }] })
  await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeVisible()
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()

  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByRole('button', { name: 'Scan for UPS' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Server protection' })).toHaveCount(0)
  await openShutdown(page, 'This server')
  await click('Turn on server protection')
  const dialog = page.getByRole('dialog', { name: 'Server protection' })
  await dialog.getByRole('radio', { name: /Office UPS/ }).check()
  await expect(dialog.getByText(/USB 1-3/)).toBeVisible()
  await nextStep(page)
  await expect(dialog.getByText(/cut power to every device/)).toBeVisible()
  await expect(dialog.getByText(/Automatic restart depends/)).toBeVisible()
  await dialog.getByRole('checkbox', { name: /traced/ }).check()
  await dialog.getByRole('checkbox', { name: /All connected/ }).check()
  await dialog.getByLabel('Administrator password').fill('fixture')
  await click('Back')
  await nextStep(page)
  await expect(dialog.getByRole('checkbox', { name: /All connected/ })).not.toBeChecked()
  await expect(dialog.getByLabel('Administrator password')).toHaveValue('')
  expect(await dialog.getByText(/cut power to every device/).evaluate(e => Boolean(e.compareDocumentPosition(e.closest('form')!.querySelector('button[type=submit]')!) & Node.DOCUMENT_POSITION_FOLLOWING))).toBe(true)
  await click('Enable server protection')
  expect(writes).toBe(0)
  await page.keyboard.press('Escape')
  await click('Turn on server protection')
  await dialog.getByRole('radio', { name: /Office UPS/ }).check()
  await nextStep(page)
  for (const [width, colorScheme] of [[1280, 'light'], [360, 'dark']] as const) {
    await page.setViewportSize({ width, height: 940 })
    await page.emulateMedia({ colorScheme })
    expect(await dialog.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath(`system-shutdown-${width}.png`) })
  }
  await dialog.getByRole('checkbox', { name: /traced/ }).check()
  await dialog.getByRole('checkbox', { name: /All connected/ }).check()
  await dialog.getByLabel('Administrator password').fill('fixture-password')
  await click('Enable server protection')
  await expect(dialog.getByRole('alert')).toHaveClass(/setup-failure/)
  await expect(dialog.getByRole('alert')).toContainText('original settings were restored')
  await expect(dialog.getByRole('button', { name: 'Open Troubleshooting' })).toBeVisible()
  await page.screenshot({ path: info.outputPath('shutdown-failed.png') })
  await page.keyboard.press('Escape')
  await click('Turn on server protection')
  await dialog.getByRole('radio', { name: /Office UPS/ }).check()
  await nextStep(page)
  await dialog.getByRole('checkbox', { name: /traced/ }).check()
  await dialog.getByRole('checkbox', { name: /All connected/ }).check()
  await dialog.getByLabel('Administrator password').fill('fixture-password')
  await click('Enable server protection')
  await expect(dialog.getByRole('status')).toHaveClass(/setup-confirmation/)
  await expect(dialog.getByRole('status')).toContainText('monitor is running')
  await page.screenshot({ path: info.outputPath('shutdown-enabled.png') })
  expect(writes).toBe(2)
  await expect(dialog.getByRole('button', { name: 'Open Troubleshooting' })).toHaveCount(0)
  await page.keyboard.press('Escape')
})

test('USB changes preserve existing identifiers and require confirmation to remove a driver', async ({ page, signIn }, info) => {
  await installedProfile(page, { poweracorn: 'Office UPS' })
  const extra = 'cedar-river-12345678'
  let added = false
  await page.route('**/api/v1/ups-setup/devices', async route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, identifier: 'poweracorn',
      additional: added ? [extra] : [], devices: added ? [] : [{ id: '051d:0002', label: 'APC USB UPS' }] } })
    const body = new URLSearchParams(route.request().postData() ?? '')
    expect(body.getAll('identifier')).toEqual(added ? ['poweracorn', extra] : ['poweracorn'])
    if (added) {
      expect(body.get('remove')).toBe(extra)
      expect(body.get('password')).toBe('fixture password')
    } else {
      expect(body.get('device')).toBe('051d:0002')
      expect(body.get('name')).toBe('Rack')
    }
    added = !added
    await route.fulfill({ json: { ready: true, message: added ? 'Added' : 'Removed' } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'poweracorn', state: 'online' }] })
  await expect(page.getByRole('region', { name: 'Selected UPS readings' })).toBeVisible()
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()

  await openDeviceFlow(page, 'Add a UPS')
  await click('Scan for UPS')
  await page.getByLabel('UPS display name (optional)').fill('Rack')
  await page.screenshot({ path: info.outputPath('desktop-usb-change.png') })
  await click('Add USB UPS')
  await expect(page.getByText('Added', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: /Next step.*Turn on server protection/ }).click()
  await expect(page.getByRole('tab', { name: 'This server' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('button', { name: 'Turn on server protection' })).toBeVisible()
  await openDeviceFlow(page, 'Add a UPS')
  await click('Scan for UPS')
  await click('Remove ' + extra)
  await page.getByLabel('Administrator password').fill('fixture password')
  await click('Remove from NUT')
  await expect(page.getByText('Removed', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: /Next step.*Turn on server protection/ })).toHaveCount(0)
})

test('Supported features are read-only and remote UPS readings stay distinct', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Office UPS' })
  let checks = 0
  await page.route('**/api/v1/ups-setup/capabilities?*', route => {
    checks++
    expect(route.request().method()).toBe('GET')
    expect(new URL(route.request().url()).searchParams.get('id')).toBe('rack')
    return route.fulfill({ json: { ready: true, capabilities: {
      commands: ['beeper.mute', 'test.battery.start.quick'], settings: ['input.transfer.high', 'input.transfer.low'],
    } } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL' }, { id: 'remote_storage', remote: true, state: 'online', flags: 'OL' },
  ] })
  const remote = page.getByRole('button', { name: /remote_storage.*Remote NUT/ })
  await remote.click()
  const devices = [{ id: 'rack', state: 'on battery', flags: 'OB LB OVER' }, { id: 'remote_storage', remote: true, state: 'unknown', quality: 'driver-disconnected' }]
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices })
  await expect(page.getByRole('button', { name: /UPS overloaded · on battery · low charge/ })).toBeVisible()
  await page.getByText('Check the remote connection').click()
  await expect(page.getByText(/Both ends must support mutual TLS/)).toBeVisible()
  await expect(page.getByText(/USB readings alone/)).toHaveCount(0)
  await page.screenshot({ path: info.outputPath('remote-offline.png'), fullPage: true })
  await page.getByRole('button', { name: 'UPS devices', exact: true }).click()
  await expect(page.getByText('Remote NUT · Mutual TLS')).toBeVisible()
  await page.getByRole('button', { name: /^Edit remote_storage/ }).click()
  await expect(page.getByRole('menu')).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Supported features' })).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('menu')).toBeHidden()
  const edit = page.getByRole('button', { name: /^Edit Office UPS/ })
  const features = page.getByRole('menuitem', { name: 'Supported features' })
  // Open at each size so a viewport or focus change can't dismiss the menu between captures.
  for (const width of [360, 768, 1280]) {
    await setupViewport(page, width)
    await edit.press('Enter')
    await expect(features).toBeInViewport()
    await page.screenshot({ path: info.outputPath('ups-edit-menu-' + width + '.png'), animations: 'disabled' })
    if (width === 1280) {
      expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    }
    await page.keyboard.press('Escape')
    await expect(features).toBeHidden()
  }
  await edit.click()
  await features.click()
  const dialog = page.getByRole('dialog', { name: 'Supported features' })
  await expect(dialog.getByText('input.transfer.high')).toBeVisible()
  const errors: string[] = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('console', m => { if (['error', 'warning'].includes(m.type())) errors.push(m.text()) })
  await expect(page).toHaveTitle(/PowerAcorn/)
  await expect(page).toHaveURL(/^https:\/\/localhost:8443/)
  for (const [mfr, name] of [['APC', 'APC'], ['Eaton Corporation', 'Eaton'], ['', 'Not reported'], ['CPS', 'CyberPower']]) {
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
      { id: 'rack', state: 'online', flags: 'OL', details: { 'ups.mfr': mfr, 'driver.version': '2.8.1', 'driver.name': 'usbhid-ups',
        'ups.delay.shutdown': '20', 'ups.delay.start': '30' }, readings: { 'battery.charge.warning': 35, 'battery.runtime.low': 300 } },
    ] })
    await expect(dialog.locator('.timing-summary dd').first()).toHaveText(name)
    await expect(dialog.getByText('20 sec', { exact: true })).toBeVisible()
    await expect(dialog.getByText(/round delays/)).toHaveCount(mfr === 'CPS' ? 1 : 0)
  }
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  expect(errors).toEqual([])
  await captureSetup(page, info, 'shutdown-timing', false)
  await expect(dialog.getByRole('button')).toHaveCount(1)
  await page.setViewportSize({ width: 360, height: 850 })
  expect(await dialog.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('phone-driver-capabilities.png') })
  await page.keyboard.press('Escape')
  expect(checks).toBe(1)
})

test('fault labels and every last-known UPS survive a site outage', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('console', msg => { if (msg.type() === 'error') errors.push(msg.text()) })
  await installedProfile(page, { rack: 'Server rack', desk: 'Office', core: 'Network' })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  await signIn(page)
  await expect(page.locator('body')).toHaveAttribute('data-fixture-stream', '/api/v1/events')
  const sampledAt = new Date().toISOString()
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt, devices: [
    { id: 'rack', state: 'online', flags: 'OL OVER RB', charge: 97, runtimeSeconds: 750, loadPercent: 105, inputVolts: 120 },
    { id: 'desk', state: 'on battery', flags: 'OB FSD', charge: 9 },
    { id: 'core', state: 'online', flags: 'OL BYPASS', charge: 92 },
  ] })
  await expect(page.getByRole('button', { name: /Server rack.*UPS overloaded/ })).toBeVisible()
  const load = page.getByRole('progressbar', { name: 'Output load' })
  await expect(load).toHaveAttribute('aria-valuetext', '105%')
  await expect(load).toHaveAttribute('aria-valuenow', '100')
  await expect(page.getByText('105%', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: /Network.*Bypass mode/ })).toBeVisible()
  await expect(page.getByRole('list', { name: 'UPS alerts' })).toContainText('Warning')
  for (const width of [1280, 768, 360]) {
    await page.setViewportSize({ width, height: 940 })
    await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect((await new AxeBuilder({ page }).withTags(['wcag2a','wcag2aa','wcag21aa']).analyze()).violations).toEqual([])
    await page.screenshot({ path: info.outputPath('overload-' + width + '.png'), fullPage: true })
  }
  await snapshot(page, { source: 'nut', quality: 'offline', sampledAt, devices: [] })
  await expect(page.locator('.last-power')).toHaveCount(3)
  await expect(page.locator('.last-power time')).toHaveCount(3)
  await expect(page.getByRole('heading', { name: 'Last known power' })).toBeVisible()
  await expect(page.locator('.last-power').filter({ hasText: /Office.*Forced shutdown/ })).toBeVisible()
  const diagnostics = page.getByRole('button', { name: /shutdown protection in Troubleshooting/ })
  await expect(diagnostics).toBeVisible()
  await expect(page.locator('.metrics')).toHaveCount(0)
  await page.screenshot({ path: info.outputPath('outage-all-360.png'), fullPage: true })
  await diagnostics.click()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText(/Native NUT shutdown monitoring is inactive/)).toBeVisible()
  expect(errors).toEqual([])
})

test('interrupted Start over offers one guarded recovery path', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  const identifier = 'cedar-river-12345678'
  await page.route('**/api/v1/ups-setup', route => route.fulfill({ json: { ready: true, devices: [] } }))
  await page.route('**/api/v1/ups-setup/recover', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, identifier,
      health: { setup: 'interrupted', resetPending: true } } })
    const fields = new URLSearchParams(route.request().postData() ?? '')
    expect(fields.get('identifier')).toBe(identifier)
    expect(fields.get('password')).toBe('fixture password')
    return route.fulfill({ json: { ready: true, identifier, issue: 'setup-restored', message: 'Start over finished.' } })
  })
  await signIn(page)

  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByText('Start over was interrupted')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Scan again' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Review recovery' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('recovery finishes Start over')
  await page.screenshot({ path: info.outputPath('recover-reset.png') })
  await dialog.getByLabel('Administrator password').fill('fixture password')
  await dialog.getByRole('button', { name: 'Recover setup' }).click()
  await expect(page.getByText('Start over finished.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Scan again' })).toBeVisible()
})

test('USB change recovery describes the affected services before confirmation', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  const identifier = 'cedar-river-12345678'
  await page.route('**/api/v1/ups-setup/recover', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, identifier,
      health: { setup: 'interrupted', changePending: 'usb-add' } } })
    const fields = new URLSearchParams(route.request().postData() ?? '')
    expect(fields.get('identifier')).toBe(identifier)
    expect(fields.get('password')).toBe('fixture password')
    return route.fulfill({ json: { ready: true, identifier, issue: 'setup-completed', message: 'The USB change is complete.' } })
  })
  await signIn(page)

  await openDeviceFlow(page, 'Add a UPS')
  await expect(page.getByText('USB change was interrupted')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Scan for UPS' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Review recovery' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('start or stop the affected driver')
  await page.setViewportSize({ width: 768, height: 920 })
  await page.screenshot({ path: info.outputPath('recover-usb-change.png') })
  await dialog.getByLabel('Administrator password').fill('fixture password')
  await dialog.getByRole('button', { name: 'Recover setup' }).click()
  await expect(page.getByText('The USB change is complete.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Scan for UPS' })).toBeVisible()
})

test('sidebar lists six destinations and keeps the current page in compact navigation', async ({ page, signIn }, info) => {
  await installedProfile(page, {})
  await page.setViewportSize({ width: 1041, height: 720 })
  await signIn(page)
  const nav = page.getByRole('navigation', { name: 'PowerAcorn sections' })
  await expect(nav.getByRole('button')).toHaveText(['UPS monitor', 'History', 'Shutdown', 'UPS devices', 'Alerts', 'Troubleshooting'])
  await expect(nav.getByRole('button', { name: 'UPS monitor' })).toHaveAttribute('aria-current', 'page')
  await expect(nav.getByRole('button', { name: 'Troubleshooting' })).toBeInViewport({ ratio: 1 })

  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme })
    const { x, y, width, height } = (await nav.boundingBox())!
    await page.screenshot({ path: info.outputPath('sidebar-' + colorScheme + '.png'), clip: { x: 0, y, width: x + width, height } })
  }
  await checkRepositoryLink(page)
  // Intercept the new tab locally so the test never contacts GitHub.
  await page.context().route('https://github.com/**', route => route.fulfill({ body: 'Repository' }))
  const opened = page.waitForEvent('popup')
  await nav.getByRole('link', { name: /GitHub repository/ }).locator('svg').click()
  const tab = await opened
  await expect(tab).toHaveURL(repositoryURL)
  expect(await tab.evaluate(() => [document.referrer, window.opener])).toEqual(['', null])
  await tab.close()
  const settings = page.getByRole('button', { name: 'Settings', exact: true })
  for (const width of [1041, 360]) {
    await page.setViewportSize({ width, height: 720 })
    await page.emulateMedia({ colorScheme: width === 360 ? 'light' : 'dark' })
    await settings.press('ArrowDown')
    await expect(page.getByRole('menuitem')).toHaveText(['Password and sign-ins', 'Sharing and access', 'Preferences', 'Backup and restore', 'About', 'Sign out'])
    await expect(page.getByRole('menuitem', { name: 'Password and sign-ins' })).toBeFocused()
    await page.screenshot({ path: info.outputPath(width === 360 ? 'settings-menu-phone.png' : 'settings-menu.png') })
    const offsets = await page.getByRole('menuitem').evaluateAll(items => items.map(item => {
      const range = document.createRange()
      range.selectNodeContents(item)
      const text = range.getBoundingClientRect()
      const row = item.getBoundingClientRect()
      return Math.abs((text.top + text.bottom - row.top - row.bottom) / 2)
    }))
    expect(Math.max(...offsets)).toBeLessThanOrEqual(1.5)
    await page.keyboard.press('End')
    await expect(page.getByRole('menuitem', { name: 'Sign out' })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(settings).toBeFocused()
  }
  await page.setViewportSize({ width: 1041, height: 720 })
  await page.emulateMedia({ colorScheme: 'dark' })
  const diagnostics = nav.getByRole('button', { name: 'Troubleshooting' })
  await diagnostics.focus()
  await page.keyboard.press('Enter')
  await expect(diagnostics).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('main')).toBeFocused()
  await page.setViewportSize({ width: 1040, height: 720 })
  await expect(diagnostics).toBeHidden()
  const pages = nav.getByLabel('Go to')
  await expect(pages).toHaveAttribute('data-value', 'Troubleshooting')
  await page.setViewportSize({ width: 360, height: 720 })
  // Select closes on resize. Wait for the phone layout before opening it.
  await expect(pages).toBeInViewport({ ratio: 1 })
  await pages.press('Enter')
  await expect(page.getByRole('option', { name: 'Troubleshooting' })).toBeFocused()
  await expect(page.getByRole('option')).toHaveCount(6)
  await page.keyboard.press('Home')
  await expect(page.getByRole('option', { name: 'UPS monitor' })).toBeFocused()
  await page.keyboard.press('End')
  await expect(page.getByRole('option', { name: 'Troubleshooting' })).toBeFocused()
  const option = page.getByRole('option', { name: 'Troubleshooting' })
  expect(await option.evaluate(row => {
    const { top, bottom } = row.getBoundingClientRect()
    const check = row.querySelector('svg')!.getBoundingClientRect()
    return Math.abs((check.top + check.bottom - top - bottom) / 2)
  })).toBeLessThanOrEqual(1)
  await page.screenshot({ path: info.outputPath('choice-list.png') })
  await page.keyboard.press('Escape')
  await expect(pages).toBeFocused()

  const main = page.getByRole('main')
  for (const [width, colorScheme, destination] of [[1041, 'dark', 'Backup and restore'], [360, 'light', 'About']] as const) {
    await page.setViewportSize({ width, height: 720 })
    await page.emulateMedia({ colorScheme })
    await settings.press('ArrowDown')
    await page.getByRole('menuitem', { name: destination }).press('Enter')
    await expect(main.getByRole('heading', { name: destination, level: 1 })).toBeVisible()
    // The page heading renders before the settings request finishes.
    const firstControl = destination === 'Backup and restore'
      ? main.getByRole('link', { name: 'Download settings backup' })
      : main.getByRole('switch', { name: 'Check GitHub for updates every 24 hours' })
    await expect(firstControl).toBeVisible()
    await expect(firstControl).toBeEnabled()
    await expect(main).toBeFocused()
    await expect(main).toHaveCSS('outline-style', 'none')
    await page.keyboard.press('Tab')
    await expect(firstControl).toBeFocused()
    await expect(main.locator(':focus-visible')).toHaveCSS('outline-style', 'solid')
  }
})

test('installed page layout stays aligned at desktop, tablet and phone widths', async ({ page, signIn }, info) => {
  test.setTimeout(90_000)
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await installedProfile(page, { rack: 'Server rack UPS', office: 'Office UPS' })
  const settings = {
    batteries: { rack: { installed: '2026-01-18', review: '2029-01-18' } },
    devices: {
      'File server': { ups: 'rack', adapter: 'ssh', address: '192.168.1.20' },
      'Network controller': { ups: 'rack', adapter: 'native-nut', address: 'controller.lan' },
    },
    shutdown: { rack: { target: 'File server', runtime: 8 } },
    recovery: { rack: { target: 'File server', charge: 75, stability: 5 } },
    notifications: ['on_battery', 'utility_restored'],
  }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings } }))
  await page.route('**/api/v1/integration-token', route => route.fulfill({ json: { active: false } }))
  await page.route('**/api/v1/nut-import', route => route.fulfill({ json: {
    devices: [{ id: 'rack', model: 'UPS 1500', driver: 'usbhid-ups' }], review: 'review',
  } }))
  await page.route('**/api/v1/notifications/mail', route => route.fulfill({ json: { state: 'disabled', revision: '1' } }))
  const now = new Date().toISOString()
  await page.route('**/api/v1/access/sessions', route => route.fulfill({ json: [
    { id: 'current', current: true, address: '192.168.1.10', created: now, active: now },
  ] }))
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { id: 2, at: '2026-12-01T07:38:00Z', device: 'rack', kind: 'utility_restored', charge: 82, runtimeSeconds: 1680 },
    { id: 1, at: '2026-12-01T07:31:00Z', device: 'rack', kind: 'on_battery', charge: 100, runtimeSeconds: 2100 },
  ] }))
  await signIn(page)
  const tabs = ['This server', 'Other devices']
  const flows = ['Add a UPS', 'Remember these UPS devices']
  const primary = ['UPS monitor', 'History', ...tabs, 'UPS devices', ...flows, 'Alerts', 'Troubleshooting']

  const settingsPages = ['Password and sign-ins', 'Sharing and access', 'Preferences', 'Backup and restore', 'About']
  for (const name of [...primary, ...settingsPages]) {
    await page.setViewportSize({ width: 1280, height: 900 })
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: now, devices: [
      { id: 'rack', state: 'online', flags: 'OL', loadPercent: 33, charge: 99, runtimeSeconds: 2040, inputVolts: 120.4,
        readings: { 'input.frequency': 60, 'input.transfer.low': 90, 'output.voltage': 120.1, 'output.current': 2.5,
          'ups.realpower': 285, 'battery.voltage': 26.8, 'battery.temperature': 24, 'battery.runtime.low': 120 },
        details: { 'ups.model': 'UPS 1500', 'ups.test.result': 'Passed' } },
      { id: 'office', state: 'online', flags: 'OL', charge: 90, runtimeSeconds: 840, inputVolts: 120 },
    ] })
    if (settingsPages.includes(name)) await openSettings(page, name)
    else if (tabs.includes(name)) await openShutdown(page, name)
    else if (flows.includes(name)) await openDeviceFlow(page, name)
    else await page.getByRole('navigation').getByRole('button', { name, exact: true }).click()

    await expect(page.getByRole('heading', { name: tabs.includes(name) ? 'Shutdown' : name, level: 1, exact: true })).toBeVisible()
    await expect(page.locator('vite-error-overlay')).toHaveCount(0)
    await expect(page).toHaveTitle(name + ' · PowerAcorn')
    await expect(page.getByRole('switch', { name: 'Remote shutdown' })).toHaveCount(0)
    if (name === 'Alerts') {
      await expect(page.locator('main h2')).toHaveText(['Email alerts', 'Recent alerts'])
      await expect(page.getByRole('button', { name: 'Refresh', exact: true })).toBeEnabled()
    }
    if (name === 'Other devices') {
      await expect(page.getByText('NUT – Device shuts itself down', { exact: true })).toBeVisible()
      await expect(page.getByText(/Turn on when power returns/)).toBeVisible()
    }
    if (name === 'Preferences') await expect(page.getByText(/Changes save automatically/)).toHaveCount(3)
    if (name === 'UPS monitor') {
      await expect(page.getByRole('status').filter({ hasText: 'Live' })).toBeVisible()
      await expect(page.getByText('How to read these values')).toHaveCount(0)
      await expect(page.locator('.reading-details button')).toHaveText(['NUT status details', 'Device details'])
    }
    await expect(page.locator('main').getByText(/^(Loading|Looking for|Checking services)/)).toHaveCount(0)
    await expect(page.getByRole('alert')).toHaveCount(0)
    for (const width of [1280, 768, 360, 320]) {
      await page.setViewportSize({ width, height: 900 })
      const colorScheme = width === 360 || width === 768 ? 'dark' : 'light'
      await page.emulateMedia({ colorScheme })
      await expect(page.locator('#app > .radix-themes')).toHaveClass(new RegExp(colorScheme))
      const layout = await page.evaluate(() => {
        const header = document.querySelector('.mast > div')!.getBoundingClientRect()
        const shell = document.querySelector('.app-shell')!.getBoundingClientRect()
        const panels = Array.from(document.querySelectorAll<HTMLElement>('.diagnostic-panels > *, .system-panels > section'))
        return {
          overflow: document.documentElement.scrollWidth - innerWidth,
          edges: Math.max(Math.abs(header.left - shell.left), Math.abs(header.right - shell.right)),
          offset: panels.length && panels[0].offsetLeft !== panels[1].offsetLeft
            ? Math.abs(panels[0].offsetTop - panels[1].offsetTop) : 0,
        }
      })
      expect(layout, name + ' at ' + width).toEqual({ overflow: 0, edges: 0, offset: 0 })
      const misaligned = await page.locator('main .context-help > button:visible').evaluateAll(buttons =>
        buttons.filter(button => {
          const row = button.getBoundingClientRect()
          const icon = button.querySelector('svg')!.getBoundingClientRect()
          return row.height < 44 || Math.abs(icon.top + icon.bottom - row.top - row.bottom) > 2
        }).map(button => button.textContent))
      expect(misaligned, name + ' at ' + width).toEqual([])
      if (name === 'UPS devices' && width >= 768) {
        await expect(page.getByRole('button', { name: /^Edit Server rack UPS/ })).toBeVisible()
        await expect(page.getByRole('button', { name: 'Remove Server rack UPS from NUT' })).toBeVisible()
        await expect(page.locator('.battery-records .device-tools').first().getByRole('button')).toHaveCount(2)
        const titles = page.getByRole('columnheader', { name: 'Charge', exact: true })
        const badges = page.locator('.battery-records .rt-Badge')
        await expect(badges).toHaveText(['Online', 'Online'])
        const lines = await titles.or(badges).evaluateAll(cells => cells.map(cell => {
          const text = document.createRange()
          text.selectNodeContents(cell)
          return text.getClientRects().length
        }))
        expect(lines).toEqual([1, 1, 1])
      }
      if (name === 'Preferences') {
        const dates = page.locator('.system-panels > .date-preferences')
        await expect(dates).toBeVisible()
        expect(await dates.evaluate(el => el.clientWidth + 2)).toBe(await page.locator('.system-panels').evaluate(el => el.clientWidth))
        const cards = page.locator('.system-panels > section:not(.date-preferences)')
        await expect(cards).toHaveCount(2)
        const bounds = await cards.evaluateAll(nodes => nodes.map(card => {
          const { x, y, width, height } = card.getBoundingClientRect()
          return { x, y, width, height, title: card.querySelector('h2')!.getBoundingClientRect().top }
        }))
        for (let i = 1; i < bounds.length; i++) {
          expect(bounds[i].width).toBeCloseTo(bounds[0].width, 0)
          if (width === 1280 && i % 2 === 1) {
            expect(bounds[i].x).toBeGreaterThan(bounds[i - 1].x)
            expect(bounds[i].y).toBe(bounds[i - 1].y)
            expect(bounds[i].height).toBe(bounds[i - 1].height)
            expect(bounds[i].title).toBeCloseTo(bounds[i - 1].title, 0)
          } else {
            expect(bounds[i].x).toBe(bounds[0].x)
            expect(bounds[i].y).toBeGreaterThan(bounds[i - 1].y + bounds[i - 1].height)
          }
        }
      }
      if (width !== 320) {
        const file = name.toLowerCase().replace(' & ', ' ').replaceAll(' ', '-')
        await page.screenshot({ path: info.outputPath(file + '-' + width + '.png'), fullPage: true })
      }
    }
  }
  expect(errors).toEqual([])
})

test('battery dialog stays centered and reports pending, failed, saved and cleared dates', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server Rack UPS' })
  let settings = { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  let attempts = 0
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/v1/operations-settings', async route => {
    if (route.request().method() === 'POST') {
      attempts++
      if (attempts === 1) {
        await pending
        return route.fulfill({ status: 503 })
      }
      if (attempts === 2) return route.fulfill({ json: {} })
      settings = route.request().postDataJSON().settings
    }
    await route.fulfill({ json: { revision: String(attempts + 1), settings } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL', charge: 100 }] })
  await page.getByRole('button', { name: 'UPS devices' }).click()
  const edit = page.getByRole('button', { name: /^Edit Server Rack UPS/ })
  await edit.click()
  await page.getByRole('menuitem', { name: 'Edit dates', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Edit battery service dates' })
  const date = dialog.getByLabel('Installation date')
  const save = dialog.getByRole('button', { name: 'Save service record' })
  for (const [width, height] of [[1440, 960], [768, 1024], [360, 560], [1280, 800]]) {
    await page.setViewportSize({ width, height })
    await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
    const box = (await dialog.boundingBox())!
    await page.screenshot({ path: info.outputPath('battery-dialog-' + width + '.png') })
    expect(Math.abs(box.x + box.width / 2 - width / 2)).toBeLessThan(1)
    expect(Math.abs(box.y + box.height / 2 - height / 2)).toBeLessThan(1)
    expect(box.y).toBeGreaterThanOrEqual(10)
    expect(await dialog.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
    if (width === 360) {
      await save.scrollIntoViewIfNeeded()
      await expect(save).toBeInViewport()
      await page.keyboard.press('Escape')
      await expect(edit).toBeFocused()
      await edit.click()
      await page.getByRole('menuitem', { name: 'Edit dates', exact: true }).click()
    }
  }
  await date.fill('2026-03-01')
  await expect(dialog.getByText('Unsaved changes')).toBeVisible()
  await page.screenshot({ path: info.outputPath('battery-unsaved.png') })
  await date.fill('')
  await expect(dialog.getByText('Unsaved changes')).toHaveCount(0)
  await date.fill('2026-03-01')
  await save.click()
  try {
    await expect(dialog.getByRole('button', { name: 'Saving…' })).toBeDisabled()
    await expect(date).toBeDisabled()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeVisible()
    await expect(page.getByText(/Battery dates saved/)).toHaveCount(0)
  } finally {
    release()
  }
  await expect(dialog.getByRole('alert')).toContainText('Could not confirm the change')
  await expect(date).toHaveValue('2026-03-01')
  await expect(page.getByRole('alert')).toHaveCount(1)
  await page.screenshot({ path: info.outputPath('battery-retry.png') })
  await save.click()
  await expect.poll(() => attempts).toBe(2)
  await expect(dialog.getByRole('alert')).toContainText('Could not confirm the change')
  await expect(date).toHaveValue('2026-03-01')
  await save.click()
  await expect(dialog).toHaveCount(0)
  await expect(edit).toBeFocused()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('Battery dates saved for Server Rack UPS.')
  const toast = page.locator('[data-sonner-toast]')
  await expect(toast).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath('battery-saved.png'), animations: 'disabled' })
  await edit.click()
  await page.getByRole('menuitem', { name: 'Edit dates', exact: true }).click()
  await expect(page.getByText(/Battery dates saved/)).toHaveCount(0)
  await date.fill('')
  await save.click()
  await expect(page.locator('[data-sonner-toast][data-removed=false]')).toHaveText('Battery dates cleared for Server Rack UPS.')
  expect(settings.batteries).toEqual({})
  await page.setViewportSize({ width: 360, height: 740 })
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'reduce' })
  await expect(page.locator('[data-sonner-toaster]')).toHaveAttribute('data-sonner-theme', 'dark')
  await expect(toast).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath('battery-toast-phone.png'), animations: 'disabled' })
  await page.getByRole('button', { name: 'Dismiss confirmation' }).click()
  await expect(toast).toHaveCount(0)
})

test('theme menu follows the OS and respects a saved preference across pages and tabs', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('console', event => { if (event.type() === 'error') errors.push(event.text()) })
  await installedProfile(page, { rack: 'Server Rack UPS' })
  await page.emulateMedia({ colorScheme: 'light' })
  await signIn(page)
  const trigger = page.getByRole('button', { name: /^Theme:/ })
  const root = page.locator('#app > .radix-themes')
  const menu = page.getByRole('menu', { name: 'Theme' })
  await expect(root).toHaveClass(/light/)
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(root).toHaveClass(/dark/)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 96, runtimeSeconds: 1860, loadPercent: 28, inputVolts: 120.4,
      readings: { 'output.voltage': 120.1, 'output.current': 2.5, 'ups.realpower': 285, 'battery.voltage': 26.8 } },
  ] })
  await trigger.focus()
  await page.keyboard.press('ArrowDown')
  await expect(menu.getByRole('menuitemradio', { name: 'System' })).toBeChecked()
  await expect(menu.getByRole('menuitemradio', { name: 'System' })).toBeFocused()
  await page.screenshot({ path: info.outputPath('theme-desktop.png') })
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(trigger).toBeFocused()
  await expect(root).toHaveClass(/light/)
  await page.reload()
  await expect(root).toHaveClass(/light/)
  await page.setViewportSize({ width: 320, height: 640 })
  await trigger.click()
  await expect(menu.getByRole('menuitemradio', { name: 'Light' })).toBeChecked()
  await expect(menu).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath('theme-phone.png') })
  await menu.getByRole('menuitemradio', { name: 'Dark' }).click()
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(root).toHaveClass(/dark/)
  const other = await page.context().newPage()
  await other.goto('/')
  await expect(other.locator('#app > .radix-themes')).toHaveClass(/dark/)
  await other.getByRole('button', { name: 'Theme: Dark' }).click()
  await other.getByRole('menuitemradio', { name: 'System' }).click()
  await expect(root).toHaveClass(/light/)
  await other.close()
  await trigger.click()
  await menu.getByRole('menuitemradio', { name: 'Dark' }).click()
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page.getByLabel('Access code')).toBeVisible()
  await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark')
  expect(errors).toEqual([])
})

test('guest theme remains usable when storage is disabled', async ({ page, signIn }) => {
  await dashboardMode(page, 'guest')
  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', { get() { throw new DOMException('Storage unavailable', 'SecurityError') } })
  })
  await page.emulateMedia({ colorScheme: 'light' })
  await signIn(page)
  await page.getByRole('button', { name: 'Theme: System' }).click()
  await page.getByRole('menuitemradio', { name: 'Dark' }).click()
  await expect(page.locator('#app > .radix-themes')).toHaveClass(/dark/)
  await expect(page.getByRole('link', { name: 'Sign in' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Settings' })).toHaveCount(0)
})

test('monitor distinguishes shutdown readiness from fresh readings', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const active = { setup: 'clear', monitor: 'active', server: 'active', monitorBoot: 'enabled', primary: 'matched', supply: 'rack', logins: 1 }
  let setup: object | undefined
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: { setup } }))
  await signIn(page)
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL' }] })
  for (const [value, label, message] of [
    [undefined, 'Unknown', 'Couldn’t verify server protection.'],
    [active, 'On', 'This server is set to shut down when Server rack UPS runs low.'],
    [{ ...active, supply: undefined }, 'On', 'Server protection is on. The server’s UPS is unknown.'],
    [{ ...active, nativePending: true }, 'Needs review', ''],
    [{ ...active, logins: 0 }, 'Needs review', 'Server protection needs review. This server uses Server rack UPS.'],
    [{ setup: 'clear', monitor: 'inactive' }, 'Off', 'Server protection is off.'],
  ] as const) {
    setup = value
    await click('Shutdown')
    await expect(page.getByRole('heading', { name: 'Server protection · ' + label, exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Open Troubleshooting' })).toHaveCount(label === 'Unknown' || label === 'Needs review' ? 1 : 0)
    await click('UPS monitor')
    if (value && 'nativePending' in value) {
      await expect(page.getByRole('heading', { name: 'Server protection setup didn’t finish.' })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Review server protection' })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Resume UPS setup' })).toHaveCount(0)
    } else {
      await expect(page.locator('.server-supply')).toHaveText(message)
    }
  }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: {
    revision: '1', settings: { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] },
  } }))
  await click('Setup checklist')
  await expect(page.getByRole('button', { name: 'Email alerts Not set up' })).toBeVisible()
  await expect(page.getByText('1 of 4 complete')).toBeVisible()
  await page.screenshot({ path: info.outputPath('setup-checklist.png') })
  await click('Protect other devices Optional')
  await expect(page.getByRole('tab', { name: 'Other devices' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('button', { name: 'Add device' })).toBeEnabled()
  await primaryPage(page, 'UPS monitor')
  await click('Set up')
  await expect(page.getByRole('button', { name: 'Turn on server protection' })).toBeVisible()
})

test('NUT sharing shows client details once and supports revocation', async ({ page, signIn }, info) => {
  await installedProfile(page, { poweracorn: 'Office UPS' })
  const settings = { batteries: {}, notifications: [], shutdown: {}, recovery: {},
    devices: { NAS: { address: 'nas.lan', ups: 'poweracorn', adapter: 'native-nut' } } }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: 'saved', settings } }))
  let shared = false
  let secret = ''
  await page.route('**/api/v1/ups-setup/secondary*', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, issue: shared ? 'configured' : '',
      share: { logins: 1, address: shared ? '192.168.1.20' : '' }, message: 'Check client settings.' } })
    const fields = new URLSearchParams(route.request().postData()!)
    expect(fields.get('confirm')).toBe(shared ? 'remove' : 'restricted-network')
    if (!shared) {
      secret = fields.get('token')!
      expect(secret).toMatch(/^[a-f0-9]{48}$/)
    } else expect(fields.get('token')).toBe('')
    shared = !shared
    return route.fulfill({ json: { ready: true, message: 'Saved for restart.' } })
  })
  await signIn(page)
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await openShutdown(page, 'Other devices')
  const dialog = page.getByRole('dialog')
  for (const remove of [false, true]) {
    await click('NUT sharing')
    if (!remove) {
      await dialog.getByLabel(/fixed local IPv4/).fill('192.168.1.20')
      await page.screenshot({ path: info.outputPath('nut-secondary.png') })
      await page.setViewportSize({ width: 360, height: 710 })
    } else await expect(dialog).not.toContainText(secret)
    await nextStep(page)
    await dialog.getByRole('checkbox').check()
    await dialog.getByLabel('PowerAcorn administrator password').fill('fixture')
    await click(remove ? 'Remove sharing' : 'Save sharing settings')
    await expect(dialog.getByRole('status')).toContainText('Saved for restart')
    if (!remove) await expect(dialog).toContainText('MONITOR poweracorn@192.168.1.20 1 poweracorn_secondary ' + secret + ' secondary')
    expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    await click('Close')
  }
  expect(shared).toBe(false)
})

test('setup checklist reflects each UPS and can be hidden and restored in Preferences', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', event => { if (event.type() === 'error') errors.push(event.text()) })
  await installedProfile(page, { rack: 'Server rack UPS', office: 'Office UPS' })
  const setup = { setup: 'clear', monitor: 'active', server: 'active', monitorBoot: 'enabled', primary: 'matched', supply: 'rack', logins: 1 }
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: { setup } }))
  let checks = 0
  await page.route('**/api/v1/notifications/mail', route => {
    checks++
    return route.fulfill({ json: { state: 'configured' } })
  })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  const batteries = { rack: { installed: '2025-05-01', review: '' }, office: { review: '2001-01-01' } }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: {
    revision: 'saved', settings: { batteries, devices: {}, shutdown: {}, recovery: {}, notifications: [] },
  } }))
  const readings = () => snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: ['rack', 'office'].map(id => ({ id, state: 'online', flags: 'OL', charge: 98, loadPercent: 30, runtimeSeconds: 950 })) })
  await signIn(page)
  await readings()
  const trigger = page.getByRole('button', { name: 'Setup checklist', exact: true })
  const tasks = page.getByRole('region', { name: 'Setup progress' })
  await expect(trigger).toBeVisible()
  const protection = page.locator('.server-supply')
  const message = 'This server is set to shut down when Server rack UPS runs low.'
  await expect(protection).toHaveText(message)
  await page.screenshot({ path: info.outputPath('monitor-protection.png') })
  expect(checks).toBe(0)
  await trigger.press('Enter')
  await expect(tasks).toContainText('4 of 4 complete')
  await expect(tasks.getByRole('button', { name: 'Protect other devices Optional' })).toBeVisible()
  await expect(tasks.locator('[data-progress=done]')).toHaveCount(4)
  await page.screenshot({ path: info.outputPath('setup-complete.png') })
  await page.getByRole('button', { name: /Office UPS/ }).click()
  await expect(tasks).toContainText('3 of 4 complete')
  await expect(protection).toHaveText(message)
  await expect(tasks).toContainText('Server protection · Server rack UPS')
  await expect(tasks.getByRole('button', { name: 'Battery service dates Review due' })).toBeVisible()
  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('setup-review-360.png') })
  expect((await new AxeBuilder({ page }).include('.setup-summary').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await tasks.getByRole('button', { name: 'Hide checklist' }).press('Space')
  await expect(trigger).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Review', exact: true })).toBeFocused()
  await page.reload()
  await page.waitForFunction(() => Boolean(document.body.dataset.fixtureStream))
  await readings()
  await expect(protection).toHaveText(message)
  await page.screenshot({ path: info.outputPath('monitor-protection-mobile.png') })
  await expect(trigger).toHaveCount(0)
  expect(checks).toBe(1)
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Preferences', exact: true }).click()
  const toggle = page.getByRole('switch', { name: 'Show setup checklist' })
  await expect(toggle).not.toBeChecked()
  await toggle.press('Space')
  await expect(toggle).toBeChecked()
  await page.getByRole('button', { name: 'UPS monitor' }).click()
  await trigger.click()
  await tasks.getByRole('button', { name: 'Email alerts Configured' }).click()
  await expect(page).toHaveTitle('Alerts · PowerAcorn')
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  expect(errors).toEqual([])
})

test('setup checklist stays usable with blocked storage and unavailable records', async ({ page, signIn }) => {
  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', { get() { throw new DOMException('Storage unavailable', 'SecurityError') } })
  })
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/notifications/mail', route => route.fulfill({ json: { state: 'invalid' } }))
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ status: 503 }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL' }] })
  const trigger = page.getByRole('button', { name: 'Setup checklist', exact: true })
  await trigger.click()
  const tasks = page.getByRole('region', { name: 'Setup progress' })
  await expect(tasks).toContainText('1 of 4 complete')
  await expect(tasks.getByRole('button', { name: 'Email alerts Needs review' })).toBeVisible()
  await expect(tasks.getByRole('button', { name: 'Battery service dates Unavailable' })).toBeVisible()
  await tasks.getByRole('button', { name: 'Hide checklist' }).click()
  await expect(trigger).toHaveCount(0)
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Preferences', exact: true }).click()
  await expect(page.getByRole('switch', { name: 'Show setup checklist' })).not.toBeChecked()
  await expect(page.getByText(/This change lasts until you reload/)).toBeVisible()
  await page.getByRole('button', { name: 'Dark', exact: true }).click()
  await expect(page.getByText(/This theme lasts until you reload/)).toBeVisible()
})

test('battery review estimate respects saved dates and calendar anniversaries', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', event => { if (event.type() === 'error') errors.push(event.text()) })
  await installedProfile(page, { rack: 'Server rack UPS' })
  let settings = { batteries: { rack: { installed: '2024-02-29', review: '' } },
    devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  let saves = 0
  await page.route('**/api/v1/operations-settings', route => {
    if (route.request().method() === 'POST') {
      saves++
      settings = route.request().postDataJSON().settings
    }
    return route.fulfill({ json: { revision: String(saves + 1), settings } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL RB', charge: 97 }] })
  await page.getByRole('button', { name: 'UPS devices' }).click()
  const edit = page.getByRole('button', { name: /^Edit Server rack UPS/ })
  const dialog = page.getByRole('dialog')
  const installation = dialog.getByLabel('Installation date')
  const review = dialog.getByLabel('Replace battery by')
  const interval = dialog.getByLabel('Review after')
  const apply = dialog.getByRole('button', { name: 'Use date', exact: true })
  await expect(page.getByText('Suggested · 3 years')).toBeVisible()
  await expect(page.getByText('UPS reports battery replacement needed', { exact: true })).toBeVisible()
  await edit.click()
  await page.getByRole('menuitem', { name: 'Edit dates', exact: true }).click()
  await expect(dialog.getByText('Feb 28, 2027')).toBeVisible()
  await expect(review).toHaveValue('')
  await choose(interval, '4')
  await expect(dialog.getByText('Feb 29, 2028')).toBeVisible()
  await expect(review).toHaveValue('')
  await page.screenshot({ path: info.outputPath('battery-estimate.png') })
  await apply.press('Enter')
  await expect(review).toHaveValue('2028-02-29')
  await expect(review).toBeFocused()
  await expect(dialog.getByText('Unsaved changes')).toBeVisible()
  expect(saves).toBe(0)
  await dialog.getByRole('button', { name: 'Save service record' }).click()
  await expect(dialog).toHaveCount(0)
  expect(settings.batteries.rack).toEqual({ installed: '2024-02-29', review: '2028-02-29' })
  await expect(page.getByText('UPS reports battery replacement needed', { exact: true })).toBeVisible()
  await edit.click()
  await page.getByRole('menuitem', { name: 'Edit dates', exact: true }).click()
  await expect(interval).toHaveText('4 years')
  await installation.fill('2025-06-30')
  await choose(interval, '5')
  await expect(dialog.getByText('Jun 30, 2030')).toBeVisible()
  await expect(review).toHaveValue('2028-02-29')
  await page.setViewportSize({ width: 360, height: 820 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.screenshot({ path: info.outputPath('battery-estimate-phone.png') })
  expect((await new AxeBuilder({ page }).include('.edit-dialog').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await page.setViewportSize({ width: 320, height: 560 })
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await review.fill('2028-02-01')
  await choose(interval, '10')
  await expect(review).toHaveValue('2028-02-01')
  await installation.fill('9999-10-01')
  await expect(dialog.getByText('Out of range')).toBeVisible()
  await expect(apply).toBeDisabled()
  await installation.fill('')
  await expect(interval).toHaveCount(0)
  await expect(review).toHaveValue('2028-02-01')
  await page.keyboard.press('Escape')
  expect(saves).toBe(1)
  expect(errors).toEqual([])
})

test.describe('date and time preferences', () => {
  test.use({ timezoneId: 'America/Los_Angeles', locale: 'en-GB' })

  test('first setup and Preferences share formats without changing calendar days', async ({ page, signIn }, info) => {
    await installedProfile(page, { rack: 'Server rack UPS' })
    await page.route('**/api/v1/ups-setup', route => route.fulfill({ json: {
      ready: true, devices: [{ id: '0764:0601', label: 'CyberPower USB UPS (0764:0601)' }],
    } }))
    await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings: {
      batteries: { rack: { installed: '2024-02-29', review: '2027-02-28' } },
      devices: {}, shutdown: {}, recovery: {}, notifications: [],
    } } }))
    await page.route('**/api/v1/history', route => route.fulfill({ json: [
      { id: 2, at: '2026-12-01T08:00:00Z', device: 'rack', kind: 'utility_restored' },
      { id: 1, at: '2026-12-01T07:31:00Z', device: 'rack', kind: 'on_battery' },
    ] }))
    await signIn(page)
    await snapshot(page, { source: 'nut', quality: 'offline', devices: [] })
    await page.getByRole('button', { name: 'Add a UPS' }).click()
    const date = page.getByLabel('Date format', { exact: true })
    const clock = page.getByLabel('Time format', { exact: true })
    const example = page.locator('.date-example strong')
    await expect(example).toContainText('23 Nov 2026')
    await choose(date, 'DD/MM/YYYY')
    await choose(clock, '24')
    await expect(example).toHaveText('23/11/2026 17:08:09')
    await page.screenshot({ path: info.outputPath('date-setup.png'), fullPage: true })
    await page.setViewportSize({ width: 360, height: 820 })
    await page.emulateMedia({ colorScheme: 'dark' })
    await page.screenshot({ path: info.outputPath('date-setup-phone.png'), fullPage: true })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.reload()
    await page.waitForFunction(() => Boolean(document.body.dataset.fixtureStream))
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
      devices: [{ id: 'rack', state: 'online', flags: 'OL', charge: 97 }] })
    await page.getByRole('button', { name: 'History', exact: true }).click()
    await expect(page.locator('time[datetime="2026-12-01T07:31:00Z"]').first()).toHaveText('30/11/2026 23:31:00')
    await expect(page.locator('time[datetime="2026-12-01T08:00:00Z"]').first()).toHaveText('01/12/2026 00:00:00')
    await page.getByRole('button', { name: 'Settings', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Preferences', exact: true }).click()
    await expect(date).toHaveText('DD/MM/YYYY')
    await expect(clock).toHaveText('24-hour')
    await choose(clock, '12')
    for (const [format, label] of [['YYYY-MM-DD', '2026-11-23'], ['DD.MM.YYYY', '23.11.2026'],
      ['DD-MM-YYYY', '23-11-2026'], ['MM/DD/YYYY', '11/23/2026']]) {
      await choose(date, format)
      await expect(example).toHaveText(new RegExp('^' + label.replaceAll('.', '[.]') + ' 0?5:08:09\\s+pm$', 'i'))
    }
    expect((await new AxeBuilder({ page }).include('.date-preferences').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
    await page.getByRole('button', { name: 'UPS devices' }).click()
    await expect(page.locator('time[datetime="2024-02-29"]')).toHaveText('02/29/2024')
    await expect(page.locator('time[datetime="2027-02-28"]')).toHaveText('02/28/2027')
    const other = await page.context().newPage()
    await other.goto('/sign-in')
    await other.evaluate(() => localStorage.removeItem('poweracorn.dateTime'))
    await expect(page.locator('time[datetime="2024-02-29"]')).toHaveText('29 Feb 2024')
    await other.close()
  })

  test('returning to import skips configured formats but Preferences stays editable', async ({ page, signIn }, info) => {
    await installedProfile(page, {})
    await page.route('**/api/v1/nut-import', route => route.fulfill({ json: {
      devices: [{ id: 'rack', model: 'UPS 1500', driver: 'usbhid-ups' }], review: 'review',
    } }))
    await signIn(page)
    await openDeviceFlow(page, 'Remember these UPS devices')
    const date = page.getByLabel('Date format', { exact: true })
    const clock = page.getByLabel('Time format', { exact: true })
    await choose(date, 'YYYY-MM-DD')
    await choose(clock, '24')
    await openDeviceFlow(page, 'Remember these UPS devices')
    await expect(page.getByRole('checkbox', { name: /rack/ })).toBeVisible()
    await expect(date).toHaveCount(0)
    await captureSetup(page, info, 'returning-import')
    await openSettings(page, 'Preferences')
    await expect(date).toHaveText('YYYY-MM-DD')
    await expect(clock).toHaveText('24-hour')
  })

  test('import handles invalid and blocked storage', async ({ page, signIn }) => {
    await installedProfile(page, {})
    await page.route('**/api/v1/nut-import', route => route.fulfill({ json: { devices: [], review: 'review' } }))
    await page.addInitScript(() => {
      localStorage.setItem('poweracorn.dateTime', '{"date":"invalid","clock":42}')
      const save = Storage.prototype.setItem
      Storage.prototype.setItem = function (key, value) {
        if (key === 'poweracorn.dateTime') throw new Error('blocked')
        save.call(this, key, value)
      }
    })
    await signIn(page)

    await openDeviceFlow(page, 'Remember these UPS devices')
    const date = page.getByLabel('Date format', { exact: true })
    await expect(date).toHaveText('Browser default')
    await expect(page.getByLabel('Time format', { exact: true })).toHaveText('Browser default')
    await choose(date, 'YYYY-MM-DD')
    await expect(page.getByText(/Changes last until you reload/)).toBeVisible()
    await expect(page.locator('.date-example')).toContainText('2026-11-23')
  })
})

test('legacy bookmarks select the right workspace and shutdown tabs keep browser history', async ({ page, signIn }) => {
  await installedProfile(page, {})
  await page.route('**/api/v1/nut-import', route => route.fulfill({ json: { devices: [] } }))
  await page.route('**/api/v1/ups-setup', route => route.fulfill({ json: { ready: true, devices: [] } }))
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  await signIn(page)
  for (const [old, address, title] of [
    ['ups-monitor', 'ups-monitor', 'UPS monitor'],
    ['battery-health', 'ups-devices', 'UPS devices'],
    ['ups-setup', 'ups-devices/add', 'Add a UPS'],
    ['import-nut-devices', 'ups-devices/save', 'Remember these UPS devices'],
    ['notifications', 'alerts', 'Alerts'],
    ['diagnostics', 'troubleshooting', 'Troubleshooting'],
    ['integrations', 'settings/sharing', 'Sharing and access'],
    ['access-security', 'settings/password', 'Password and sign-ins'],
    ['system', 'settings/sharing', 'Sharing and access'],
    ['system-shutdown', 'shutdown', 'This server'],
    ['recovery', 'shutdown/other-devices', 'Other devices'],
    ['automation', 'shutdown/other-devices', 'Other devices'],
    ['protected-devices', 'shutdown/other-devices', 'Other devices'],
  ]) {
    await page.goto('/#/' + old)
    await expect(page).toHaveURL('https://localhost:8443/#/' + address)
    await expect(page).toHaveTitle(title + ' · PowerAcorn')
    if (address.startsWith('shutdown')) {
      await expect(page.getByRole('tab', { selected: true })).toContainText(title)
      await expect(page.getByRole('button', { name: 'Shutdown', exact: true })).toHaveAttribute('aria-current', 'page')
    }
  }
  await page.getByRole('tab', { selected: true }).press('ArrowRight')
  const order = page.getByRole('tab', { name: /This server/ })
  await expect(order).toBeFocused()
  await order.press('Enter')
  await expect(order).toBeFocused()
  await expect(page.getByRole('switch', { name: 'Remote shutdown' })).toHaveCount(0)
  await page.reload()
  await expect(order).toHaveAttribute('aria-selected', 'true')
  await page.goBack()
  await expect(page.getByRole('tab', { selected: true })).toHaveText('Other devices')
  await page.goForward()
  await expect(order).toHaveAttribute('aria-selected', 'true')
  await page.setViewportSize({ width: 360, height: 800 })
  await expect(page.getByLabel('Go to')).toHaveAttribute('data-value', 'Shutdown')
  await expect(page.getByRole('tab', { name: /Preview/ })).toHaveCount(0)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
})

test('troubleshooting distinguishes failed checks, unknown protection and active UPS warnings', async ({ page, signIn }) => {
  await installedProfile(page, { rack: 'Server UPS' })
  const setup = { setup: 'clear', server: 'active', monitor: 'active', monitorBoot: 'enabled', primary: 'matched', logins: 1 }
  let monitor = 'unknown'
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    automation: 'reachable', history: 'recording', setup: { ...setup, monitor },
  } }))
  await signIn(page)
  const sample = (flags: string) => snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags }] })
  await sample('OL')
  await primaryPage(page, 'Troubleshooting')
  await expect(page.getByText('Couldn’t verify server protection on this server.')).toBeVisible()
  await expect(page.getByText('Service health')).toBeHidden()
  const refresh = page.getByRole('button', { name: 'Refresh service status' })
  monitor = 'active'
  await refresh.click()
  const clear = page.getByText('No issues detected in the checks we ran')
  await expect(clear).toBeVisible()
  await sample('OL RB')
  await expect(clear).toHaveCount(0)
  await expect(page.getByText('Server UPS · Replace battery')).toBeVisible()
  monitor = 'failed'
  await refresh.click()
  await expect(page.getByText(/Server protection is off/)).toBeVisible()
  await page.getByRole('button', { name: 'Review server protection' }).click()
  await expect(page.getByRole('tab', { selected: true })).toHaveText('This server')
  await expect(page.getByText('Server protection · Off')).toBeVisible()
})

test('preferences and header share theme choice and UPS readings survive a battery record error', async ({ page, signIn }) => {
  await installedProfile(page, {})
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ status: 503 }))
  await signIn(page)
  await openSettings(page, 'Preferences')
  await page.getByRole('button', { name: 'Dark', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Theme: Dark' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('button', { name: 'Dark', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'office', state: 'online', flags: 'OL', charge: 93 }] })
  await primaryPage(page, 'UPS devices')
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByRole('cell', { name: '93%' })).toBeVisible()
  await page.getByRole('button', { name: /^Edit / }).click()
  await expect(page.getByRole('menuitem', { name: 'Edit dates' })).toBeDisabled()
  await expect(page.getByRole('menuitem', { name: 'Edit display name' })).toBeEnabled()
})

test('reading history can keep hourly samples and asks before shortening', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Rack UPS' })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [] }))
  let retentionDays = 1
  await page.route('**/api/v1/history/samples?*', route => {
    const days = Number(new URL(route.request().url()).searchParams.get('days'))
    return route.fulfill({ json: { device: 'rack', devices: ['rack'], days, retentionDays,
      readings: Array.from({ length: 96 }, (_, i) => ({ charge: Math.min(100, 77 + Math.abs(i - 41)),
        at: new Date(Date.UTC(2026, 11, 1, 0, (days > 1 ? 60 : 5) * i)).toISOString() })) } })
  })
  await page.route('**/api/v1/history/retention', route => {
    const data = route.request().postDataJSON()
    expect(data.previous).toBe(retentionDays)
    if (data.days < retentionDays) expect(data.password).toBe('fixture')
    retentionDays = data.days
    return route.fulfill({ json: { retentionDays } })
  })
  await signIn(page)
  await primaryPage(page, 'History')
  const click = (name: string) => page.getByRole('button', { name, exact: true }).click()
  await page.getByRole('tab', { name: 'Readings' }).click()
  await click('Change how long to keep readings')
  await choose(page.getByRole('combobox', { name: 'Keep readings for' }), '30')
  await click('Save reading history')
  await choose(page.getByRole('combobox', { name: 'Time range' }), '7')
  await expect(page.getByText(/One observed reading per hour/)).toBeVisible()
  await expect(page.getByRole('link', { name: 'Export CSV' })).toBeVisible()
  await page.getByRole('tab', { name: 'Events' }).click()
  await page.getByRole('tab', { name: 'Readings' }).click()
  await expect(page.getByRole('combobox', { name: 'Time range' })).toHaveAttribute('data-value', '7')
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveAttribute('download', 'poweracorn-readings.csv')
  await captureSetup(page, info, 'hourly-history')
  await page.setViewportSize({ width: 320, height: 740 })
  const [first, last] = await page.locator('.trend-times time').evaluateAll(nodes => nodes.map(node => node.getBoundingClientRect()))
  expect(first.top).toBe(last.top)
  expect(first.right).toBeLessThan(last.left)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await click('Change how long to keep readings')
  await choose(page.getByRole('combobox', { name: 'Keep readings for' }), '1')
  await click('Shorten reading history')
  expect(retentionDays).toBe(30)
  await page.getByLabel('Administrator password').fill('fixture')
  await click('Shorten reading history')
  await expect(page.getByText(/Last 24 hours.*every five seconds on battery/)).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'Time range' })).toHaveCount(0)
})

test('inactive managed primary removal needs confirmation and refreshes status', async ({ page, signIn }, info) => {
  await installedProfile(page, { poweracorn: 'Office UPS' })
  let removed = false
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    setup: { setup: 'clear', server: 'active', monitor: 'inactive', monitorBoot: 'disabled', logins: 0,
      supply: removed ? undefined : 'poweracorn', configuration: 'matching' },
  } }))
  await page.route('**/api/v1/ups-setup/retire', route => {
    expect(Object.fromEntries(new URLSearchParams(route.request().postData() ?? ''))).toEqual({
      confirm: 'retired-primary', identifier: 'poweracorn', password: 'fixture',
    })
    removed = true
    return route.fulfill({ json: { ready: true, message: 'Rule removed.' } })
  })
  await signIn(page)
  await openShutdown(page, 'This server')
  await page.getByRole('button', { name: 'Remove inactive shutdown rule' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog.getByText(/Office UPS/)).toBeVisible()
  const submit = dialog.getByRole('button', { name: 'Remove rule and account' })
  await expect(submit).toBeDisabled()
  await captureSetup(page, info, 'retired-monitor')
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await dialog.getByRole('checkbox').check()
  await dialog.getByLabel('Administrator password').fill('fixture')
  await submit.click()
  await expect(page.getByRole('button', { name: 'Turn on server protection' })).toBeVisible()
  expect(removed).toBe(true)
})

test('manual shutdown needs confirmation for each real command and leaves the switch alone', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const settings = { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices: {
    Gateway: { address: 'router.lan', adapter: 'ssh', ups: 'rack', router: true,
      ssh: { user: 'backup', port: 22, ip: '192.168.1.1', fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' } },
    Desktop: { address: 'desktop.lan', adapter: 'native-nut', ups: 'rack' },
  } }
  const tests: object[] = []
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: 'r1', settings } }))
  await page.route('**/api/v1/protected-devices/shutdown', route => {
    expect(route.request().method()).toBe('GET')
    return route.fulfill({ json: {} })
  })
  await page.route('**/api/v1/protected-devices/shutdown-test', route => {
    const request = route.request()
    expect(request.method()).toBe('POST')
    tests.push(request.postDataJSON())
    if (tests.length === 1) return route.fulfill({ status: 401, contentType: 'text/plain',
      headers: { 'X-PowerAcorn-Error': '1' }, body: 'The administrator password was incorrect.' })
    if (tests.length === 2) return route.fulfill({ json: { kind: 'shutdown_completed', detail: 'Shutdown command completed.' } })
    if (tests.length === 5) return route.fulfill({ status: 502 })
    if (tests.length === 6) return route.fulfill({ json: { kind: 'unknown' } })
    if (tests.length === 3) return route.fulfill({ json: { kind: 'shutdown_uncertain', detail: "Shutdown sent, couldn't confirm" } })
    return route.abort()
  })
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const open = page.getByRole('button', { name: /Test shutdown/ })
  const dialog = page.getByRole('alertdialog')
  const submit = dialog.getByRole('button', { name: 'Shut down now' })
  const password = dialog.getByLabel('Administrator password')
  await expect(open).toHaveCount(1)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'on battery', flags: 'OB', charge: 80 },
  ] })
  await open.click()
  await expect(dialog.getByRole('alert')).toContainText('Wait for a current utility power reading')
  for (const flag of ['BOOST', 'TRIM', 'RB']) {
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
      devices: [{ id: 'rack', state: 'online', flags: 'OL ' + flag, charge: 80 }] })
    await expect(dialog.getByRole('alert')).toContainText(flag === 'RB' ? 'battery needs replacing' : 'correcting the utility voltage')
    await expect(password).toHaveCount(0)
  }
  await expect(password).toHaveCount(0)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL CHRG', charge: 80 },
  ] })
  await expect(dialog).toContainText('Shut down Gateway now?')
  await expect(dialog).toContainText('real shutdown command')
  await expect(dialog).toContainText('backup@192.168.1.1:22')
  await expect(dialog).toContainText('/sbin/poweroff')
  await expect(dialog).toContainText('may disconnect')
  await captureSetup(page, info, 'test-shutdown', false)
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  await submit.click()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  expect(tests).toEqual([])
  await open.click()
  await password.fill('wrong')
  await submit.click()
  await expect(dialog.getByRole('alert')).toContainText('incorrect')
  await expect(password).toHaveValue('')
  await password.fill('fixture')
  await submit.click()
  await expect(dialog.getByRole('status')).toContainText('Check Gateway to confirm it powered off')
  await expect(submit).toHaveCount(0)
  expect(tests).toEqual(['wrong', 'fixture'].map(password => ({ name: 'Gateway', revision: 'r1', password })))
  for (const message of ["Shutdown sent, couldn’t confirm", 'No reply from the shutdown test', 'Couldn’t confirm shutdown', 'Couldn’t confirm shutdown']) {
    await dialog.getByRole('button', { name: 'Close' }).click()
    await open.click()
    await expect(password).toHaveValue('')
    await password.fill('fixture')
    await submit.click()
    await expect(dialog.getByRole('alert')).toContainText(message)
    await expect(dialog.getByRole('alert')).toContainText('won’t retry')
    await expect(submit).toHaveCount(0)
  }
  await page.keyboard.press('Escape')
  await expect(page.getByRole('switch', { name: 'Shutdown for Gateway' })).not.toBeChecked()
  expect(tests).toHaveLength(6)
})

test('per-device shutdown flags saved limits without changing them or hiding outlet delays', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const device = (ip: string, limit: number) => ({
    address: ip, adapter: 'ssh', ups: 'rack', threshold: { trigger: 'runtime', limit },
    ssh: { user: 'backup', port: 22, ip, fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' },
  })
  const devices = {
    Storage: device('192.168.1.20', 8),
    Gateway: { ...device('192.168.1.1', 10), router: true,
      threshold: { trigger: 'runtime', limit: 10, secondaryTrigger: 'charge', secondaryLimit: 50 } },
    Spare: device('192.168.1.30', 7),
  }
  const settings = { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings } }))
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: {
    Storage: { enabled: true }, Gateway: { enabled: true },
  } }))
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const reading = (readings: Record<string, number>) => snapshot(page, {
    source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{
      id: 'rack', state: 'online', flags: 'OL', readings,
      details: { 'ups.mfr': 'CPS', 'driver.name': 'usbhid-ups', 'ups.delay.shutdown': '20' },
    }],
  })
  await reading({ 'battery.charge.warning': 35, 'battery.runtime.low': 300 })
  const storage = page.getByRole('region', { name: 'Storage' })
  const review = page.getByRole('button', { name: 'Review shutdown timing' })
  await expect(review).toHaveCount(1)
  await expect(storage.getByText('Shutdown at 8 min. The UPS low-runtime setting is 5 min.')).toBeVisible()
  const suggestion = storage.getByText(/Consider shutting down at/)
  await expect(suggestion).toHaveText('Consider shutting down at 15 min remaining or 60% charge.')
  await expect(suggestion).toBeVisible()
  await expect(page.getByRole('region', { name: 'Spare' }).locator('.timing-review')).toHaveCount(0)
  await review.click()
  await expect(storage.getByText(/NUT may shut down/)).toBeVisible()
  await expect(storage.getByText(/Consider adding battery charge/)).toBeVisible()
  await expect(storage.getByText('Shuts down at 8 min remaining')).toBeVisible()
  await expect(page.getByText('Shuts down at 10 min remaining or at 50% charge')).toBeVisible()
  await expect(page.getByText('When enabled, shuts down at 7 min remaining')).toBeVisible()
  await page.screenshot({ path: info.outputPath('review-timing.png'), fullPage: true })
  await page.setViewportSize({ width: 360, height: 860 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0)
  const testBox = await storage.getByRole('button', { name: 'Test shutdown…' }).boundingBox()
  const previewBox = await storage.getByRole('button', { name: 'Preview' }).boundingBox()
  expect(testBox!.y).toBeGreaterThan(previewBox!.y + previewBox!.height)
  await page.screenshot({ path: info.outputPath('review-mobile.png'), fullPage: true })
  await page.getByRole('region', { name: 'Gateway' }).getByRole('button', { name: 'Preview' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Some CyberPower models')
  await expect(dialog).not.toContainText('NUT may shut down')
  await expect(dialog).not.toContainText('Consider adding battery charge')
  await page.keyboard.press('Escape')
  await reading({ 'battery.charge.low': 20 })
  await expect(storage.getByText(/low charge limit of 20%.*This plan doesn’t check charge/)).toBeVisible()
  await expect(storage.getByText(/NUT may shut down/)).toHaveCount(0)
  await expect(suggestion).toHaveText('Consider shutting down at 45% charge.')
  const gateway = page.getByRole('region', { name: 'Gateway' })
  await reading({ 'battery.charge.warning': 35, 'battery.charge.low': 46 })
  await expect(gateway.getByText('Very little shutdown time')).toBeVisible()
  await expect(gateway.locator('.timing-review')).toHaveAttribute('data-urgent', 'true')
  await reading({ 'battery.charge.warning': 45 })
  await expect(gateway.getByText('Limited shutdown time')).toBeVisible()
  await reading({ 'battery.charge.warning': 40 })
  await expect(gateway.locator('.timing-review')).toHaveCount(0)
  await reading({ 'battery.runtime.low': 301, 'battery.charge.warning': 41 })
  await expect(page.getByRole('region', { name: 'Gateway' }).getByText(/Consider shutting down at/))
    .toHaveText('Consider shutting down at 11 min remaining or 56% charge.')
  await reading({ 'battery.runtime.low': 7200, 'battery.charge.warning': 95 })
  await expect(storage.getByText(/UPS low-runtime setting is 120 min/)).toBeVisible()
  await expect(suggestion).toHaveCount(0)
  await reading({})
  await expect(review).toHaveCount(0)
})

test('reloading shutdown status shows low-battery alternatives only with fresh limits', async ({ page, signIn }) => {
  await installedProfile(page, { rack: 'Rack UPS' })
  const ip = '192.168.1.20'
  const devices = { Storage: {
    address: ip, adapter: 'ssh', ups: 'rack', threshold: { trigger: 'low-battery', limit: 0 },
    ssh: { user: 'backup', port: 22, ip, fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' },
  } }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: {
    revision: '1', settings: { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices },
  } }))
  let available = false
  await page.route('**/api/v1/protected-devices/shutdown', route => {
    expect(route.request().method()).toBe('GET')
    return route.fulfill(available ? { json: { Storage: { enabled: true } } } : { status: 503 })
  })
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const status = page.getByRole('status').filter({ hasText: 'Shutdown status unavailable' })
  const refresh = status.getByRole('button', { name: 'Refresh' })
  await expect(refresh.locator('svg')).toBeVisible()
  available = true
  await refresh.click()
  await expect(page.getByRole('switch', { name: 'Shutdown for Storage' })).toBeChecked()
  const suggestion = page.getByText(/Consider shutting down at/)
  await expect(suggestion).toHaveCount(0)
  for (const quality of ['fresh', 'stale'] as const) {
    await snapshot(page, { source: 'nut', quality, sampledAt: new Date().toISOString(), devices: [
      { id: 'rack', state: 'online', flags: 'OL', readings: { 'battery.runtime.low': 300 } },
    ] })
    if (quality === 'fresh') await expect(suggestion).toHaveText('Consider shutting down at 15 min remaining.')
    else await expect(suggestion).toHaveCount(0)
  }
})

test('per-device shutdown shows a new completion once and keeps warnings visible', async ({ page, signIn }, info) => {
  await page.clock.install()
  await installedProfile(page, { rack: 'Server rack UPS' })
  const device = (ip: string) => ({
    address: ip, adapter: 'ssh', ups: 'rack', threshold: { trigger: 'runtime', limit: 15 },
    ssh: { user: 'backup', port: 22, ip, fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' },
  })
  const devices = { Storage: device('192.168.1.20'), Gateway: device('192.168.1.1') }
  const settings = { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices }
  const completed = 'Shutdown command completed.'
  const uncertain = "Shutdown sent, couldn't confirm"
  let storage = completed
  let gateway = ''
  let gatewayID = ''
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings } }))
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: {
    Storage: { enabled: true, result: storage }, Gateway: { enabled: true, result: gateway, resultId: gatewayID },
  } }))
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const notice = page.locator('[data-sonner-toast][data-type=success]')
  await expect(page.getByRole('switch', { name: 'Shutdown for Storage' })).toBeChecked()
  await expect(page.getByText(completed, { exact: true })).toHaveCount(0)
  await expect(notice).toHaveCount(0)

  gateway = completed
  gatewayID = 'first'
  storage = uncertain
  await page.clock.fastForward(10_001)
  await expect(notice).toHaveText('Shutdown command accepted by Gateway.')
  const warning = page.getByRole('region', { name: 'Storage' }).getByRole('status')
  await expect(warning).toHaveText('Shutdown sent, couldn’t confirm')
  await expect(warning).toHaveClass(/caution/)
  for (const width of [1280, 360]) {
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ colorScheme: width === 1280 ? 'light' : 'dark' })
    await expect(notice).toBeInViewport()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0)
    await page.screenshot({ path: info.outputPath('shutdown-result-' + width + '.png') })
  }
  await page.clock.fastForward(6_100)
  await expect(notice).toHaveCount(0)
  storage = 'Could not connect. Check the address and SSH login.'
  await page.clock.fastForward(4_000)
  await expect(warning).toHaveText(storage)
  await expect(notice).toHaveCount(0)
  gatewayID = 'second'
  await page.clock.fastForward(10_001)
  await expect(notice).toHaveText('Shutdown command accepted by Gateway.')
  await openShutdown(page, 'This server')
  await openShutdown(page, 'Other devices')
  await expect(warning).toHaveText(storage)
  await expect(page.getByText(/Shutdown command (completed|accepted)/)).toHaveCount(0)
})

test('per-device shutdown controls keep preview local and login separate from enabling', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const changes: object[] = []
  const ssh: string[] = []
  const device = (ip: string, shutdown: string, trigger: string, limit: number) => ({
    address: ip, adapter: 'ssh', ups: 'rack', threshold: { trigger, limit },
    ssh: { user: 'backup', port: 22, ip, fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown },
  })
  const settings = { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices: {
    Storage: device('192.168.1.20', 'sudo -n /usr/syno/sbin/synopoweroff', 'charge', 35),
    Gateway: { ...device('192.168.1.1', '/sbin/poweroff', 'runtime', 4), router: true },
    Workstation: device('192.168.1.30', 'sudo -n /usr/bin/systemctl poweroff', 'time-on-battery', 3),
  } }
  const states: Record<string, { enabled: boolean }> = { Storage: { enabled: true } }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: '1', settings } }))
  await page.route('**/api/v1/protected-devices/shutdown', route => {
    if (route.request().method() === 'POST') {
      const q = route.request().postDataJSON()
      changes.push(q)
      states[q.name] = { enabled: q.enabled }
    }
    return route.fulfill({ json: states })
  })
  await page.route('**/api/v1/protected-devices/ssh-key', route => {
    const body = route.request().postDataJSON()
    expect(['Gateway', 'Storage']).toContain(body.name)
    expect(body.command).toBeUndefined()
    ssh.push(body.action)
    return route.fulfill({ json: body.action === 'status' ? { result: 'password-ready', revision: 'a'.repeat(32) } :
      { result: 'authenticated', permission: body.name === 'Gateway' ? 'allowed' : 'needs-password', keyboardInteractive: true } })
  })
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const gateway = page.getByRole('region', { name: 'Gateway' })
  const toggle = gateway.getByRole('switch')
  await expect(page.getByRole('tab')).toHaveCount(2)
  await expect(page.getByRole('switch', { name: 'Shutdown for Storage' })).toBeChecked()
  await expect(toggle).not.toBeChecked()
  await expect(page.getByText(/rehearsal|test mode|order and tests|power-on plan|maintenance|run all scenarios|check with current readings/i)).toHaveCount(0)
  const storage = page.getByRole('region', { name: 'Storage' })
  await expect(storage.getByText('Automatic shutdown', { exact: true })).toBeVisible()
  await expect(gateway.getByText('Automatic shutdown', { exact: true })).toBeVisible()
  await expect(gateway.locator('.shutdown-indicator')).toHaveCount(0)
  await expect(storage.locator('.shutdown-indicator')).toHaveCount(0)
  for (const width of [320, 360, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    const actions = await storage.locator('.device-tools button').evaluateAll(buttons => buttons.map(button => {
      const style = getComputedStyle(button)
      return style.textDecorationLine === 'none' && style.borderStyle === 'solid' && button.getBoundingClientRect().height >= 44
    }))
    expect(actions).toEqual([true, true, true])
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0)
  }
  await captureSetup(page, info, 'device-switches')
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 100, readings: { 'battery.runtime.low': 180 } },
  ] })
  await gateway.getByRole('button', { name: 'Preview', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('NUT may shut down the PowerAcorn server first')
  await expect(page.getByRole('dialog')).toContainText('Server rack UPS is online.')
  await expect(page.getByRole('alert')).toContainText('could cut network access to Storage')
  await captureSetup(page, info, 'router-order', false)
  await expect(page.getByRole('dialog')).toContainText('estimated runtime falls to 4 min or less')
  await expect(page.getByRole('dialog')).toContainText('/sbin/poweroff')
  await page.keyboard.press('Escape')
  expect(ssh).toEqual([])
  await gateway.getByRole('button', { name: 'Test connection' }).click()
  await expect(page.getByText('Login and shutdown permission verified')).toBeVisible()
  await page.keyboard.press('Escape')
  expect(ssh).toEqual(['status', 'check-command'])
  await storage.getByRole('button', { name: 'Test connection' }).click()
  await expect(page.getByRole('alert')).toHaveClass(/caution/)
  await expect(page.getByRole('alert')).toContainText('Signed in. Sudo needs a password.')
  await expect(page.getByText('Keyboard-interactive · Signed in')).toBeHidden()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText('Keyboard-interactive · Signed in')).toBeVisible()
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await captureSetup(page, info, 'sudo-permission', false)
  await page.keyboard.press('Escape')
  await storage.getByRole('button', { name: 'Edit Storage' }).click()
  await nextStep(page)
  await nextStep(page)
  await page.getByLabel('Charge remaining (%)').fill('34')
  await expect(page.getByLabel('Administrator password')).toHaveCount(0)
  await page.getByLabel('Use the saved SSH password for sudo').click()
  await expect(page.getByLabel('Administrator password')).toBeVisible()
  await captureSetup(page, info, 'sudo-setup', false)
  await page.keyboard.press('Escape')
  await storage.getByRole('button', { name: 'Edit Storage' }).click()
  await page.getByLabel('Device IP address').fill('fd12::20')
  await nextStep(page)
  await expect(page.getByRole('dialog').getByRole('button', { name: 'Next' })).toBeDisabled()
  await page.getByLabel('SSH username').fill('new-login')
  await expect(page.getByRole('dialog').getByRole('button', { name: 'Next' })).toBeDisabled()
  await page.route('**/api/v1/protected-devices/ssh-login', route => route.fulfill({ json: loginOK }))
  await page.getByLabel('Device SSH password').fill('new login fixture')
  await confirmSSH(page, 'new login fixture')
  await expect(page.getByLabel('Administrator password')).toBeVisible()
  await page.keyboard.press('Escape')
  expect(changes).toEqual([])
  await toggle.press('Space')
  await expect(page.getByRole('alertdialog')).toBeVisible()
  await expect(page.getByRole('alertdialog')).toContainText('could cut network access to Storage')
  await expect(page.getByRole('alertdialog').locator('p', { hasText: 'When Server rack UPS' })).toHaveText(
    'When Server rack UPS is on battery and its estimated runtime falls to 4 min or less, PowerAcorn will run /sbin/poweroff.')
  await captureSetup(page, info, 'device-enable', false)
  await page.getByLabel('Administrator password').fill('fixture only')
  await page.getByRole('button', { name: 'Turn on shutdown', exact: true }).click()
  await expect(toggle).toBeChecked()
  await expect(gateway.locator('.shutdown-indicator')).toHaveCount(0)
  await page.reload()
  await expect(toggle).toBeChecked()
  await expect(gateway.locator('.shutdown-indicator')).toHaveCount(0)
  await toggle.click()
  await expect(toggle).not.toBeChecked()
  await expect(gateway.locator('.shutdown-indicator')).toHaveCount(0)
  await expect(page.getByRole('switch', { name: 'Shutdown for Storage' })).toBeChecked()
  expect(changes).toEqual([{ name: 'Gateway', enabled: true, password: 'fixture only', revision: '1' }, { name: 'Gateway', enabled: false, revision: '1' }])
  await page.setViewportSize({ width: 360, height: 900 })
  // Measure contrast after the toast's entrance animation, at full opacity.
  const toast = page.locator('[data-sonner-toast]').filter({ hasText: 'Shutdown turned off for Gateway.' })
  await expect(toast).toHaveCSS('opacity', '1')
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
})

test('network role follows saved choices through renames and reloads', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', msg => { if (msg.type() === 'error') errors.push(msg.text()) })
  await installedProfile(page, { rack: 'Server rack UPS' })
  const device = (ip: string) => ({
    address: ip, adapter: 'ssh', ups: 'rack', threshold: { trigger: 'time-on-battery', limit: 10 },
    ssh: { user: 'backup', port: 22, ip, fingerprint: 'SHA256:' + 'A'.repeat(43), shutdown: '/sbin/poweroff' },
  })
  let settings = { batteries: {}, recovery: {}, shutdown: {}, notifications: [], devices: {
    'Office switch': device('192.168.1.1'), Storage: device('192.168.1.20'),
  } }
  let revision = 1
  await page.route('**/api/v1/operations-settings', route => {
    if (route.request().method() === 'POST') {
      const q = route.request().postDataJSON()
      expect(q.revision).toBe(String(revision++))
      expect(q.edit.password).toBeUndefined()
      settings = q.settings
    }
    return route.fulfill({ json: { revision: String(revision), settings } })
  })
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: {
    Storage: { enabled: true }, Core: { enabled: true }, 'Office switch': { enabled: true },
  } }))
  await signIn(page)
  await openShutdown(page, 'Other devices')
  const role = page.getByLabel('This device provides the network')
  const dialog = page.getByRole('dialog')
  async function edit(from: string, to: string) {
    await expect(page.getByRole('switch', { name: 'Shutdown for ' + from })).toBeChecked()
    await page.getByRole('button', { name: 'Edit ' + from }).click()
    await page.getByLabel('Device name').fill(to)
    await nextStep(page)
    await nextStep(page)
    await expect(dialog).toContainText('The timer resets when utility power returns.')
  }
  async function save() {
    await page.getByRole('button', { name: 'Save device', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    await page.reload()
    await openShutdown(page, 'Other devices')
  }
  async function preview(name: string, warning: boolean) {
    await page.getByRole('region', { name, exact: true }).getByRole('button', { name: 'Preview' }).click()
    await expect(dialog).toContainText('10 min')
    await expect(dialog.getByRole('alert')).toHaveCount(warning ? 1 : 0)
    await page.keyboard.press('Escape')
  }
  await preview('Office switch', false)
  await edit('Office switch', 'Core')
  await expect(role).not.toBeChecked()
  await role.click()
  await captureSetup(page, info, 'network-role', false)
  await save()
  await expect(page.getByText(/Provides the network/)).toBeVisible()
  await preview('Core', true)
  await preview('Storage', true)
  await edit('Core', 'Office switch')
  await expect(role).toBeChecked()
  await role.click()
  await save()
  await preview('Office switch', false)
  await edit('Office switch', 'Office switch')
  await choose(page.getByLabel('Device guide'), 'Ubiquiti UniFi OS console')
  await expect(role).not.toBeChecked()
  await expect(page.getByLabel('Minutes on battery')).toHaveValue('10')
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  expect(errors).toEqual([])
})

test('UPS row removal confirms only the selected USB device and rejects a changed list', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Storage UPS', network: 'Network UPS' })
  let ids = ['rack', 'network']
  let writes = 0
  await page.route('**/api/v1/ups-setup/devices', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, identifier: ids[0], additional: ids.slice(1) } })
    const params = new URLSearchParams(route.request().postData() ?? '')
    expect(params.getAll('identifier')).toEqual(ids)
    expect(params.get('remove')).toBe('network')
    expect(params.get('action')).toBe('remove')
    expect(params.get('password')).toBe('fixture')
    writes++
    return route.fulfill({ json: { ready: true, message: 'Network UPS removed.' } })
  })
  await page.route('**/api/v1/ups-setup/reset', route => {
    expect(route.request().method()).toBe('GET')
    return route.fulfill({ json: { ready: true, identifier: 'rack', additional: ['unexpected'] } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: ids.map(id => ({ id, state: 'online', flags: 'OL' })) })
  await primaryPage(page, 'UPS devices')
  const remove = page.getByRole('button', { name: 'Remove Network UPS from NUT' })
  await remove.click()
  await expect(page.getByRole('alertdialog')).toContainText('Remove Network UPS?')
  await captureSetup(page, info, 'remove-usb', false)
  expect(writes).toBe(0)
  await page.getByLabel('Administrator password').fill('fixture')
  await page.getByRole('button', { name: 'Remove from NUT' }).click()
  await expect(page.getByText('Network UPS removed.')).toBeVisible()
  ids = ['rack']
  await remove.click()
  await expect(page.getByRole('alertdialog')).toContainText('isn’t part of the USB setup')
  await expect(page.getByLabel('Administrator password')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Remove Storage UPS from NUT' }).click()
  await expect(page.getByRole('dialog')).toContainText('list of USB devices changed')
  await expect(page.getByLabel('Administrator password')).toHaveCount(0)
  expect(writes).toBe(1)
})

test('failed immediate access changes keep the confirmed switch position', async ({ page, signIn }) => {
  await installedProfile(page, {})
  await page.route('**/api/v1/system/monitor-access', route => route.request().method() === 'GET' ?
    route.fulfill({ json: { requireSignIn: true, revision: 3 } }) : route.fulfill({ status: 503, json: {} }))
  await signIn(page)
  await openSettings(page, 'Sharing and access')
  const toggle = page.getByRole('switch', { name: 'Require sign-in for UPS readings' })
  await expect(toggle).toBeChecked()
  await toggle.click()
  const reload = page.getByRole('button', { name: 'Reload monitor access' })
  await expect(reload.locator('svg')).toBeVisible()
  await expect(toggle).toBeChecked()
  await reload.click()
  await expect(reload).toHaveCount(0)
  await expect(toggle).toBeChecked()
  await expect(page.getByLabel('Show UPS names without sign-in')).toHaveCount(0)
})

test('daily update badge, server command and preference work on desktop and phone', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Rack UPS' })
  const preferences = { automatic: true, beta: true }
  const release = { tag: 'v0.1.0-preview.29', newer: true,
    notes: '## Battery health\n\nThe monitor shows the date of your last battery check.' }
  const status = () => ({ ...preferences, ...(preferences.beta ? release : { newer: false }) })
  await page.route('**/api/v1/system/update-status', route => {
    if (route.request().method() === 'POST') Object.assign(preferences, route.request().postDataJSON())
    return route.fulfill({ json: status() })
  })
  await page.route('**/api/v1/system/updates', route => route.fulfill({ json: status() }))
  await page.context().grantPermissions(['clipboard-read','clipboard-write'])
  await signIn(page)
  const dialog = page.getByRole('dialog', { name: 'Update available' })
  for (const width of [1280, 360]) {
    await setupViewport(page, width)
    const badge = page.getByRole('button', { name: 'Update available' })
    await expect(badge).toBeVisible()
    if (width === 1280) await page.screenshot({ path: info.outputPath('update-badge.png'), fullPage: true })
    await badge.click()
    await expect(dialog).toContainText('v0.1.0-preview.29')
    await expect(dialog).toContainText('last battery check')
    await page.screenshot({ path: info.outputPath('update-dialog-' + width + '.png') })
    await dialog.getByRole('button', { name: 'Copy command' }).click()
    await expect(dialog.getByRole('status')).toHaveText('Copied')
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('sudo poweracorn -up')
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
  }
  await setupViewport(page, 1280)
  await openSettings(page, 'About')
  const daily = page.getByRole('switch', { name: 'Check GitHub for updates every 24 hours' })
  await expect(daily).toBeChecked()
  await daily.click()
  await expect(daily).not.toBeChecked()
  await expect(page.getByText('Daily checks turned off.')).toBeVisible()
  const beta = page.getByRole('switch', { name: 'Include beta versions', exact: true })
  await expect(beta).toBeChecked()
  await page.getByRole('region', { name: 'Installed build' }).screenshot({ path: info.outputPath('beta-desktop.png') })
  await setupViewport(page, 360)
  await beta.focus()
  await page.keyboard.press('Space')
  await expect(beta).not.toBeChecked()
  await expect(page.getByRole('button', { name: 'Update available' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Check for updates' }).click()
  await expect(page.getByText('No stable release is available yet.')).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await page.getByRole('region', { name: 'Installed build' }).screenshot({ path: info.outputPath('beta-mobile.png') })
  await beta.click()
  await expect(beta).toBeChecked()
  await expect(daily).not.toBeChecked()
  await page.getByRole('button', { name: 'Check for updates' }).click()
  await expect(dialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(daily).not.toBeChecked()
})

test('Release tools and shutdown history keep admin data in the installed workspace', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  await page.route('**/api/v1/history', route => route.fulfill({ json: [
    { id: 3, at: '2026-12-01T07:56:00Z', device: 'rack', kind: 'battery_test', detail: 'Passed' },
    { id: 2, at: '2026-12-01T07:55:00Z', device: 'rack', target: 'Gateway', kind: 'shutdown_uncertain', detail: "Manual test · Shutdown sent, couldn't confirm", command: '/sbin/poweroff' },
    { id: 1, at: '2026-12-01T07:49:00Z', device: 'rack', target: 'Storage', kind: 'shutdown_completed', command: 'sudo -n /usr/syno/sbin/synopoweroff',
      timing: { trigger: 'runtime', limit: 8, observed: '2026-12-01T07:48:58Z', dispatch: '2026-12-01T07:48:59Z', charge: 40, runtimeSeconds: 464 } },
  ] }))
  await page.route('**/api/v1/system/updates', route => route.fulfill({ json: route.request().postDataJSON().token ?
    { newer: true, tag: 'v1.0.0' } : { private: true } }))
  await signIn(page)
  await primaryPage(page, 'History')
  await expect(page.getByText('Passed').first()).toBeVisible()
  await page.getByRole('tab', { name: 'Shutdowns' }).click()
  await expect(page.getByText('/sbin/poweroff', { exact: true })).toBeVisible()
  await expect(page.getByText('Storage')).toBeVisible()
  await expect(page.getByText('Passed')).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveAttribute('href', /synopoweroff/)
  await expect(page.locator('.shutdown-log')).toContainText('Manual test · Shutdown sent, couldn’t confirm')
  await expect(page.locator('.shutdown-log')).toContainText('Send attempt at')
  await expect(page.locator('.shutdown-log')).toContainText('Shutdown command accepted')
  await expect(page.getByRole('combobox', { name: 'UPS', exact: true })).toContainText('All UPS devices')
  await expect(page.locator('.shutdown-log')).toContainText('UPS reported 40% charge and 7 min 44 s remaining')
  const exportURL = await page.getByRole('link', { name: 'Export CSV' }).getAttribute('href')
  const csv = decodeURIComponent(exportURL!.split(',', 2)[1])
  expect(csv).toContain('Send attempt (UTC)')
  expect(csv).not.toContain('Dispatch attempt')
  expect(csv).toContain('2026-12-01T07:48:58Z')
  expect(csv).toContain('2026-12-01T07:48:59Z')
  await captureSetup(page, info, 'shutdown-history')
  await openSettings(page, 'About')
  await page.getByRole('button', { name: 'Check for updates' }).click()
  await page.getByLabel('GitHub token').fill('fixture')
  await page.getByRole('button', { name: 'Check private releases' }).click()
  await expect(page.getByRole('dialog', { name: 'Update available' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByLabel('GitHub token')).toHaveCount(0)
  await captureSetup(page, info, 'update-check')
  await primaryPage(page, 'Troubleshooting')
  const report = page.getByRole('link', { name: 'Download diagnostics summary' })
  await expect(report).toHaveAttribute('href', /shutdown_uncertain/)
  const contents = decodeURIComponent((await report.getAttribute('href'))!.split(',', 2)[1])
  expect(JSON.parse(contents).history[1]).toEqual({ device: 'rack', at: '2026-12-01T07:55:00Z', kind: 'shutdown_uncertain' })
  expect(contents).not.toMatch(/Gateway|synopoweroff|fixture-password|Passed/)
})

test('Driver polling and UPS migration use reviewed identifiers', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Office UPS' })
  const settings = { batteries: {}, devices: {}, shutdown: {}, recovery: {}, notifications: [] }
  await page.route('**/api/v1/operations-settings', route => route.fulfill({ json: { revision: 'one', settings: {
    ...settings, devices: { Printer: { address: 'printer.lan', adapter: 'native-nut', ups: 'rack' } },
  } } }))
  await page.route('**/api/v1/ups-setup/devices', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { ready: true, drivers: { rack: { name: 'usbhid-ups', poll: '' } } } })
    const data = new URLSearchParams(route.request().postData()!)
    expect(Object.fromEntries(data)).toEqual({ action: 'tune', identifier: 'rack', previous: '', poll: '3' })
    return route.fulfill({ json: { ready: true, message: 'Driver updated.' } })
  })
  await page.route('**/api/v1/operations-settings/restore', route => {
    const backup = route.request().postDataJSON().backup
    expect(backup.names).toEqual({ rack: 'Old UPS' })
    expect(backup.inventory[0].id).toBe('rack')
    expect(backup.settings.batteries.rack.installed).toBe('2026-01-01')
    expect(backup.settings.devices.Router.ups).toBe('rack')
    return route.fulfill({ json: { revision: 'two', settings: backup.settings } })
  })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [{ id: 'rack', state: 'online', flags: 'OL' }] })
  await primaryPage(page, 'UPS devices')
  await page.getByRole('button', { name: /^Edit Office UPS/ }).click()
  await page.getByRole('menuitem', { name: 'USB driver settings' }).click()
  await choose(page.getByLabel('Check the UPS every'), '3')
  await page.screenshot({ path: info.outputPath('driver-settings.png') })
  await page.getByRole('button', { name: 'Save and restart driver' }).click()
  await expect(page.getByText('Driver updated.').first()).toBeVisible()
  await openSettings(page, 'Backup and restore')
  await page.getByRole('button', { name: 'Restore from a backup' }).click()
  await page.getByLabel('Choose a backup to review').setInputFiles({
    name: 'backup.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify({
      version: 2, names: { old: 'Old UPS' }, inventory: [{ id: 'old' }],
      settings: { ...settings, batteries: { old: { installed: '2026-01-01', review: '' } },
        devices: { Router: { address: 'router.lan', adapter: 'native-nut', ups: 'old' } } },
    })),
  })
  await choose(page.getByRole('dialog').getByRole('combobox'), 'rack')
  await expect(page.getByText('Add Router')).toBeVisible()
  await expect(page.locator('.restore-preview dd.caution')).toHaveText('Printer')
  await expect(page.locator('.restore-preview')).toContainText('Office UPS · rack')
  await expect(page.locator('.restore-preview')).toContainText('Keep local name')
  await expect(page.getByText(/router.lan · /)).toBeVisible()
  await expect(page.locator('.restore-preview time[datetime="2026-01-01"]')).toBeVisible()
  await page.screenshot({ path: info.outputPath('match-ups.png') })
  await page.setViewportSize({ width: 360, height: 800 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.locator('.restore-preview').scrollIntoViewIfNeeded()
  expect(await page.getByRole('dialog').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('restore-phone.png') })
  await page.getByLabel('Administrator password').fill('fixture-password')
  await page.getByRole('button', { name: 'Restore operations settings' }).click()
  await expect(page.getByText('Operations settings restored.')).toBeVisible()
})

test('About shows local system details, searchable software and versioned links', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('console', entry => { if (entry.type() === 'error') errors.push(entry.text()) })
  await installedProfile(page, { rack: 'Server rack UPS' }, '0.1.0-preview.32+abcdef012345')
  const dashboard = JSON.parse(await readFile('../internal/buildinfo/dashboard.json', 'utf8'))
  const revision = 'abcdef0123456789abcd'.repeat(2)
  await page.route('**/api/v1/system/build', route => route.fulfill({ json: {
    version: '0.1.0-preview.32+' + revision.slice(0, 12), revision, architecture: 'linux/amd64',
    toolchain: 'go1.27.5', sha256: 'ac'.repeat(32), distribution: 'Debian GNU/Linux 13 (trixie)', kernel: '6.12.43-amd64',
    components: [
      { group: 'Server', name: 'Go', version: 'go1.27.5', license: 'BSD-3-Clause' },
      { group: 'Server', name: 'SQLite', version: '3.55.0', license: 'Public domain' },
      { group: 'Server', name: 'golang.org/x/crypto', version: 'v0.62.0', license: 'BSD-3-Clause' },
      { group: 'Server', name: 'golang.org/x/sys', version: 'v0.51.0', license: 'BSD-3-Clause' },
      { group: 'Server', name: 'golang.org/x/term', version: 'v0.49.0', license: 'BSD-3-Clause' },
      { group: 'Server', name: 'github.com/ncruces/go-sqlite3', version: 'v0.39.0', license: 'MIT' },
      { group: 'Server', name: 'github.com/ncruces/go-sqlite3-wasm/v6', version: 'v6.8.35500', license: 'MIT-0' },
      { group: 'Server', name: 'github.com/ncruces/julianday', version: 'v1.0.0', license: 'MIT' },
      ...dashboard.map((entry: object) => ({ ...entry, group: 'Dashboard' })),
    ],
  } }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL', details: {
      'driver.name': 'usbhid-ups', 'driver.version': '2.8.1', 'driver.version.internal': '0.53',
    } }] })
  await openSettings(page, 'About')
  await expect(page).toHaveTitle(/About/)
  await expect(page.getByRole('heading', { name: 'About', exact: true })).toBeVisible()
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  await page.getByRole('button', { name: 'System information' }).click()
  await expect(page.getByText('Debian GNU/Linux 13 (trixie)')).toBeVisible()
  await expect(page.getByText('NUT 2.8.1 · usbhid-ups 0.53')).toBeVisible()
  await page.getByRole('button', { name: 'Release files and verification' }).click()
  await expect(page.getByRole('link', { name: 'Download SBOM' })).toHaveAttribute('href', /\/v0\.1\.0-preview\.32\/poweracorn\.cdx\.json$/)
  await expect(page.getByRole('link', { name: 'Source code' })).toHaveAttribute('href', new RegExp('/tree/' + revision + '$'))
  await setupViewport(page, 1280)
  await page.screenshot({ path: info.outputPath('about-system.png'), fullPage: true })
  await page.getByRole('button', { name: 'System information' }).click()
  await page.getByRole('button', { name: 'Software components' }).click()
  const field = page.getByRole('searchbox', { name: 'Search components' })
  await field.fill('nothing-matches')
  await expect(page.getByText('No matching components')).toBeVisible()
  await field.fill('reACT')
  await expect(page.getByRole('link', { name: 'react', exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: 'SQLite', exact: true })).toHaveCount(0)
  await field.fill('BSD-3')
  await expect(page.getByRole('link', { name: 'golang.org/x/crypto' })).toBeVisible()
  for (const width of [1280, 768, 360, 320]) {
    await field.clear()
    await setupViewport(page, width)
    await expect(page.getByRole('table')).toHaveCount(2)
    await field.fill('react-dom')
    await expect(page.getByRole('table')).toHaveCount(1)
    await page.screenshot({ path: info.outputPath('about-components-' + width + '.png'), fullPage: true })
  }
  expect((await new AxeBuilder({ page }).include('.about-panel').withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()).violations).toEqual([])
  expect(errors).toEqual([])
})

test('network replies on the selected UPS stay separate from shutdown outcomes', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Server rack UPS', desk: 'Office UPS' })
  const plan = (state: string, ups = 'rack') => ({
    enabled: true, ups, threshold: { trigger: 'runtime', limit: 5 },
    availability: { state, checked: '2026-12-23T16:46:10Z', lastSeen: '2026-12-23T16:46:00Z' },
  })
  await page.route('**/api/v1/protected-devices/shutdown', route => route.fulfill({ json: {
    NAS: plan('online'), Router: plan('back'), Workstation: plan('offline-after-shutdown'),
    'Windows desktop': plan('unreachable'), 'Mac mini': plan('sent'), Office: plan('online', 'desk'),
    Laptop: { ...plan('last-seen'), availability: { ...plan('last-seen').availability, seenSeconds: 249 } },
    Printer: { ...plan('online'), enabled: false },
  } }))
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(), devices: [
    { id: 'rack', state: 'online', flags: 'OL', charge: 75 },
    { id: 'desk', state: 'online', flags: 'OL', charge: 95 },
  ] })
  const card = page.getByRole('region', { name: 'Protected devices' })
  await expect(card).toContainText('2 of 6 reachable')
  await expect(card).toContainText('Shuts down at 5 min remaining')
  await expect(card.getByRole('listitem').filter({ hasText: 'Laptop' })).toContainText('Last seen 4 min ago')
  await expect(card).toContainText('Last seen')
  await expect(card).not.toContainText('Printer')
  await expect(card).not.toContainText('Office')
  for (const width of [1440, 768, 360]) {
    await setupViewport(page, width)
    await expect(card).toContainText('Offline after shutdown')
    await expect(card).toContainText('Back online')
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    await card.screenshot({ path: info.outputPath('availability-' + width + '.png') })
  }
  await page.getByRole('button', { name: /Office UPS/ }).click()
  await expect(card).toContainText('1 of 1 reachable')
  await expect(card).not.toContainText('Workstation')
})

test('each SSH guide explains how to prepare that device before login', async ({ page, signIn }, info) => {
  await installedProfile(page, { rack: 'Office UPS' })
  await signIn(page)
  await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
    devices: [{ id: 'rack', state: 'online', flags: 'OL' }] })
  await openShutdown(page, 'Other devices')
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByRole('button', { name: 'Add device' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Device name').fill('Office NAS')
  await dialog.getByLabel('Device IP address').fill('192.168.1.20')
  await expect(dialog.getByText(/router’s device list/)).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Next', exact: true })).toBeInViewport({ ratio: 1 })
  await dialog.screenshot({ path: info.outputPath('device-details.png') })
  const guide = dialog.getByLabel('Device guide')
  await guide.click()
  const options = await page.getByRole('option').allTextContents()
  await page.keyboard.press('Escape')
  const instructions: Record<string, string> = {
    'Custom command': 'device manual',
    'Ubiquiti UniFi OS console': 'Dream Machine',
    'Synology NAS · DSM': 'Terminal & SNMP',
    'Linux (including Debian and Ubuntu)': 'OpenSSH Server',
    'Proxmox VE': 'root@pam',
    'TrueNAS SCALE': 'Start Automatically',
    'QNAP NAS · QTS': 'Telnet / SSH',
    'macOS': 'Remote Login',
    'Windows · OpenSSH': 'Windows Hello PIN',
    'pfSense or OPNsense': 'Admin Access',
  }
  expect(options.sort()).toEqual(Object.keys(instructions).sort())
  for (const [name, hint] of Object.entries(instructions)) {
    await choose(guide, name)
    if (name !== 'Custom command') await expect(dialog.getByText(/Commands can vary by model/)).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Next', exact: true })).toBeInViewport({ ratio: 1 })
    await nextStep(page)
    await expect(dialog.getByLabel('SSH username')).toBeVisible()
    const steps = dialog.getByRole('list')
    await expect(steps).toContainText(hint)
    await expect(dialog.getByText(/Use port 22 unless/)).toBeVisible()
    expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    await dialog.screenshot({ path: info.outputPath('guide-' + name + '.png') })
    await dialog.getByRole('button', { name: 'Back', exact: true }).click()
  }
})

for (const [guide, expected, setup] of [
  ['Windows · OpenSSH', 'shutdown.exe /s /f /t 0', 'Windows Hello PIN'],
  ['macOS', 'sudo -S /sbin/shutdown -h now', 'Remote Login'],
]) {
  test('guided setup for ' + guide, async ({ page, signIn }, info) => {
    await installedProfile(page, { rack: 'Server rack UPS' })
    await signIn(page)
    await snapshot(page, { source: 'nut', quality: 'fresh', sampledAt: new Date().toISOString(),
      devices: [{ id: 'rack', state: 'online', flags: 'OL' }] })
    await openShutdown(page, 'Other devices')
    await page.setViewportSize({ width: 390, height: 770 })
    await page.getByRole('button', { name: 'Add device' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Device name').fill('Desktop')
    await dialog.getByLabel('Device IP address').fill('192.168.1.25')
    await expect(dialog.getByLabel('Connection method')).toHaveAttribute('data-value', 'ssh')
    await choose(dialog.getByLabel('Device guide'), guide)
    await nextStep(page)
    await expect(dialog.getByText(new RegExp(setup)).first()).toBeVisible()
    await expect(dialog).toContainText('Step 2 of 5')
    await dialog.screenshot({ path: info.outputPath('prepare.png') })
    await dialog.getByRole('button', { name: 'Set up SSH on ' + guide }).click()
    await dialog.getByLabel('SSH username').fill('desktop')
    let finish!: () => void
    const hold = new Promise<void>(resolve => { finish = resolve })
    await page.route('**/api/v1/protected-devices/ssh-login', async route => {
      await hold
      const req = route.request().postDataJSON()
      if (req.command) expect(req.command).toBe(expected)
      await route.fulfill({ json: req.command ? { result: 'authenticated', permission: 'unconfirmed' } : loginOK })
    })
    await dialog.getByLabel('Device SSH password').fill('fixture-only')
    await dialog.getByLabel('Confirm SSH password').fill('fixture-only')
    await nextStep(page)
    await expect(dialog).toContainText('Step 3 of 5')
    await expect(dialog).toContainText('Checking SSH login')
    await expect(dialog.getByRole('button', { name: 'Next' })).toBeDisabled()
    finish()
    await expect(dialog).toContainText('Password login verified')
    await dialog.screenshot({ path: info.outputPath('verified.png') })
    await nextStep(page)
    const field = dialog.getByLabel('Shutdown command', { exact: true })
    await expect(field).toHaveValue(expected)
    if (guide.startsWith('Windows')) {
      const force = dialog.getByLabel('Force apps to close')
      await expect(force).toBeChecked()
      await expect(dialog.getByText(/Unsaved work will be lost/).first()).toBeVisible()
      await force.click()
      await expect(field).toHaveValue('shutdown.exe /s /t 0')
      await force.click()
    }
    await nextStep(page)
    await expect(dialog).toContainText('Review and save')
    await expect(dialog).toContainText('Step 5 of 5')
    await expect(dialog).toContainText('desktop@192.168.1.25')
    await expect(dialog).toContainText(expected)
    await expect(dialog).not.toContainText('fixture-only')
    await expect(dialog).toContainText('Could not confirm shutdown permission')
    await expect(dialog.getByRole('button', { name: 'Save device' })).toBeEnabled()
    await expect(dialog.getByRole('button', { name: 'Save device' })).toBeInViewport({ ratio: 1 })
    await dialog.screenshot({ path: info.outputPath('review.png') })
    await dialog.getByRole('button', { name: 'Back', exact: true }).click()
    await page.route('**/api/v1/protected-devices/ssh-login', route => route.fulfill({ json: { result: 'host-key-mismatch' } }))
    await nextStep(page)
    await expect(dialog.getByRole('alert')).toContainText('SSH fingerprint changed')
    await expect(dialog.getByRole('button', { name: 'Save device' })).toBeDisabled()
  })
}

test('confirmed removal deletes the selected device and requests credential cleanup', async ({ page, signIn }) => {
  await installedProfile(page, { rack: 'Server rack UPS' })
  const ssh = { ip: '192.168.1.20', user: 'desktop', port: 22, fingerprint: loginOK.fingerprint, shutdown: 'shutdown.exe /s /t 0' }
  const settings = { batteries: {}, devices: { PC: { adapter: 'ssh', ups: 'rack', address: ssh.ip, ssh } },
    shutdown: {}, recovery: {}, notifications: [] }
  let requests = 0
  await page.route('**/api/v1/operations-settings', route => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { revision: '1', settings } })
    expect(route.request().postDataJSON()).toEqual({ revision: '1', settings: { ...settings, devices: {} }, edit: { from: 'PC', remove: true } })
    requests++
    return route.fulfill({ json: { revision: '2', settings: { ...settings, devices: {} } } })
  })
  await signIn(page)
  await openShutdown(page, 'Other devices')
  await page.getByRole('button', { name: 'Edit PC' }).click()
  const dialog = page.getByRole('dialog')
  await nextStep(page)
  await nextStep(page)
  await expect(dialog.getByLabel('Device guide')).toContainText('Windows')
  await expect(dialog.getByLabel('Force apps to close')).not.toBeChecked()
  await dialog.getByRole('button', { name: 'Remove this device' }).click()
  await expect(dialog).toContainText('delete the saved password')
  expect(requests).toBe(0)
  await dialog.getByRole('button', { name: 'Remove device' }).click()
  await expect(dialog).toBeHidden()
  expect(requests).toBe(1)
})

test('automatic power recovery needs verified equipment and allows cancellation', async ({ page, signIn }, info) => {
  const id = 'pine-meadow-62451251'
  await installedProfile(page, { [id]: 'Server rack UPS' })
  let supported = false
  let current = { ups: '', enabled: false, waitMinutes: 0, graceMinutes: 0, phase: 'idle', due: '' }
  const writes: Record<string, unknown>[] = []
  await page.route('**/api/v1/diagnostics/status', route => route.fulfill({ json: {
    history: 'recording', automation: 'reachable', setup: { setup: 'clear', server: 'active',
      monitor: 'active', monitorBoot: 'enabled', primary: 'matched', supply: id, logins: 1,
      configuration: 'matching', powerRecovery: supported }, powerRecovery: current,
  } }))
  await page.route('**/api/v1/power-recovery', route => {
    const body = route.request().postDataJSON()
    writes.push(body)
    current = { ups: id, enabled: body.enabled, waitMinutes: body.waitMinutes, graceMinutes: body.graceMinutes, phase: 'idle', due: '' }
    return route.fulfill({ json: current })
  })
  await signIn(page)
  await openShutdown(page, 'This server')
  const toggle = page.getByRole('switch', { name: 'Automatic power recovery' })
  await expect(page.getByRole('button', { name: 'NUT sharing' })).toBeVisible()
  await expect(toggle).toHaveCount(0)
  supported = true
  await openShutdown(page, 'Other devices')
  await openShutdown(page, 'This server')
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  const dialog = page.getByRole('alertdialog')
  const submit = dialog.getByRole('button', { name: 'Turn on recovery' })
  await expect(submit).toBeDisabled()
  await expect(dialog.getByRole('spinbutton')).toHaveValue('5')
  await dialog.getByRole('spinbutton').fill('7')
  await dialog.getByRole('button', { name: 'Advanced timing' }).click()
  await dialog.getByLabel(/Time for devices/).fill('3')
  await dialog.getByRole('checkbox').click()
  await dialog.getByLabel('Administrator password').fill('fixture')
  await page.screenshot({ path: info.outputPath('return-desktop.png') })
  await submit.click()
  await expect(toggle).toBeChecked()
  expect(writes[0]).toMatchObject({ enabled: true, confirmed: true, waitMinutes: 7, graceMinutes: 3, ups: id })
  await page.getByRole('button', { name: 'Dismiss confirmation' }).click()
  current = { ...current, phase: 'scheduled', due: new Date(Date.now() + 420000).toISOString() }
  await primaryPage(page, 'UPS monitor')
  await expect(page.getByText(/NUT shutdown scheduled for/)).toBeVisible()
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.setViewportSize({ width: 360, height: 760 })
  await openShutdown(page, 'This server')
  await expect(page.getByText(/NUT shutdown scheduled for/)).toBeVisible()
  await toggle.scrollIntoViewIfNeeded()
  await page.screenshot({ path: info.outputPath('return-mobile.png'), fullPage: true })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await toggle.click()
  await expect(toggle).not.toBeChecked()
  expect(writes[1]).toMatchObject({ enabled: false, password: '' })
  await expect(page.getByText(/NUT shutdown scheduled for/)).toHaveCount(0)
})
