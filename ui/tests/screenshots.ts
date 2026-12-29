// Run with Node 24 from the UI checkout. See docs/TESTING.md.
import assert from 'node:assert/strict'
import { copyFileSync, mkdirSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { chromium, expect, type Page } from '@playwright/test'
import { fixtureStream, snapshot } from './stream.ts'
import { choose } from './fixture.ts'
import { now, responses, sample } from './screenshotData.ts'
import { projectPreview, rackPreview } from './socialPreviews.ts'

const root = resolve(import.meta.dirname, '../..')
const dist = join(root, 'internal/web/dist')
const read = (file: string) => readFileSync(join(root, file), 'utf8').trim()
const revision = read('packaging/preview/source')
const version = '0.1.0-preview.' + read('packaging/sequence') + '+' + revision.slice(0, 12)
const api = responses(version, revision)
const html = read('internal/web/dist/index.html').replace('<body>', '<body data-mode="installed" data-version="' + version + '">')
// Render the installed sign-in page without starting an installer or server.
const link = read('internal/web/monitor_access.go').match(/const monitorReturnLink = `([^`]+)`/)
const form = read('internal/web/install.go').match(/const passwordForm = `([^`]+)` \+ monitorReturnLink \+ `([^`]+)`/)
assert(link && form, 'Check the installed sign-in template')
const signIn = form[1] + link[1] + form[2]
const origin = 'https://dashboard.test'
const errors: string[] = []
const output = resolve(process.argv[2] || join(root, 'bin/screenshots'))
const gallery = join(output, 'PowerAcorn/screenshots')
const review = join(output, 'PowerAcorn-Dev/docs/screenshots/current')
const personal = join(output, 'justasquirrelinaround.com/assets')
for (const dir of [gallery, review, personal, join(output, 'PowerAcorn/site')]) mkdirSync(dir, { recursive: true })

async function prepare(page: Page) {
  page.setDefaultTimeout(6000)
  page.on('pageerror', error => errors.push(error.message))
  await page.clock.setFixedTime(new Date(now))
  await page.route('**/*', async route => {
    const request = route.request()
    const url = new URL(request.url())
    if (url.origin === origin && request.method() === 'GET') {
      if (url.pathname === '/') return route.fulfill({ contentType: 'text/html', body: html })
      if (url.pathname === '/guest') return route.fulfill({ contentType: 'text/html', body: html.replace('data-mode="installed"', 'data-mode="guest"') })
      if (url.pathname === '/sign-in') return route.fulfill({ contentType: 'text/html', body: signIn })
      if (url.pathname.startsWith('/api/v1/')) {
        const key = url.pathname.slice('/api/v1/'.length)
        if (Object.hasOwn(api, key)) return route.fulfill({ json: api[key] })
      } else {
        return route.fulfill({ path: join(dist, url.pathname) })
      }
    }
    errors.push('Unexpected request ' + request.method() + ' ' + url.pathname)
    await route.abort()
  })
  await fixtureStream(page)
  await page.goto(origin)
  await page.locator('body[data-fixture-stream]').waitFor()
  await page.evaluate(() => document.fonts.ready)
}

async function send(page: Page, outage: boolean) {
  await snapshot(page, sample(outage))
  await expect(page.locator('.metrics')).toContainText(outage ? '18 min' : '27 min')
}

async function settle(page: Page) {
  await page.mouse.move(0, 0)
  await page.evaluate(async () => {
    scrollTo(0, 0)
    await document.fonts.ready
    await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
  })
  assert.deepEqual(errors, [])
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), 0, page.url())
  assert(await page.evaluate(() => Array.from(document.fonts).some(f => f.family.includes('Nunito Sans') && f.status === 'loaded')))
  await expect(page.locator('[role=alert]:visible')).toHaveCount(0)
  await expect(page.locator('h1')).toHaveCSS('font-family', /Nunito Sans/)
}

const views = [
  ['device-shutdown', 'shutdown/other-devices', 'Test connection'],
  ['system-shutdown', 'shutdown', 'Turn on server protection'],
  ['battery-health', 'ups-devices', 'Passed'],
  ['history-events', 'history', 'Switched to battery'],
  ['history-outages', 'history/outages', 'Compare completed outages'],
  ['history-shutdowns', 'history/shutdowns', '/sbin/poweroff'],
  ['history-trends', 'history/readings', 'Minimum'],
]
const additional = [
  ['alerts', 'alerts', 'Set up email alerts'],
  ['troubleshooting', 'troubleshooting', 'Server'],
  ['password', 'settings/password', 'Change administrator password'],
  ['sharing', 'settings/sharing', 'HTTP'],
  ['preferences', 'settings/preferences', 'Time'],
  ['backup', 'settings/backup', 'Download'],
  ['about', 'settings/about', 'Debian'],
]
const options = { animations: 'disabled', caret: 'hide' } as const

async function capture(page: Page, width: number, dark: boolean) {
  const desktop = width === 1280
  const suffix = dark ? '-dark.png' : '.png'
  const name = width === 360 ? 'monitor-phone' : width === 768 ? 'monitor-tablet' : 'monitor'
  const monitor = (part = '') => join(gallery, name + part + suffix)
  const dev = (label: string) => join(review, label + '-' + width + '.png')
  const includeReview = desktop ? !dark : dark
  await prepare(page)
  await send(page, true)
  await expect(page.locator('.shutdown-key')).toContainText('Router')
  await expect(page.locator('.gauge-label').first()).toBeVisible()
  await settle(page)
  await page.screenshot({ ...options, path: monitor(), fullPage: !desktop })
  if (includeReview) copyFileSync(monitor(), dev('monitor'))
  if (desktop) {
    const detail = (await page.locator('.detail').boundingBox())!
    assert(detail.y + detail.height <= page.viewportSize()!.height, 'Monitor card extends below the desktop crop')
    if (dark) {
      const heading = (await page.locator('main .heading').boundingBox())!
      const cutoff = (await page.locator('.reading-groups').boundingBox())!.y
      const clip = { x: heading.x - 12, y: heading.y - 12, width: heading.width + 24, height: cutoff - heading.y + 12 }
      await page.screenshot({ ...options, path: join(personal, 'poweracorn-monitor.png'), clip })
      await projectPreview(page, dist, join(output, 'PowerAcorn/site/og.png'))
    }
  }
  if (!desktop) {
    const cuts = await page.evaluate(() => {
      const top = (selector: string) => Math.round(document.querySelector(selector)!.getBoundingClientRect().top)
      return [0, ...(innerWidth === 360 ? [top('.detail') - 8] : []), top('.reading-groups'), document.documentElement.scrollHeight]
    })
    for (let i = 1; i < cuts.length; i++) {
      await page.screenshot({ ...options, path: monitor('-' + i), fullPage: true,
        clip: { x: 0, y: cuts[i - 1], width, height: cuts[i] - cuts[i - 1] } })
    }
  }
  if (!desktop && !includeReview) return
  await send(page, false)
  if (desktop) {
    await page.getByRole('button', { name: 'Setup checklist' }).click()
    await expect(page.locator('.setup-summary')).toContainText('Recorded')
    await settle(page)
    const bottom = await page.locator('.setup-summary').evaluate(el => Math.ceil(el.getBoundingClientRect().bottom))
    await page.screenshot({ ...options, path: join(gallery, 'setup-checklist' + suffix), fullPage: true,
      clip: { x: 0, y: 0, width, height: bottom + 10 } })
    await page.setViewportSize({ width, height: 900 })
  }
  for (const [label, path, ready] of [...views, ...(includeReview ? additional : [])]) {
    console.log(width, suffix, label)
    await page.goto(origin + '/#/' + path)
    if (label === 'history-outages' || label === 'history-shutdowns') {
      await expect(page.locator('main')).toContainText('Server rack UPS')
      await choose(page.getByRole('combobox', { name: 'UPS', exact: true }), 'rack')
    }
    await expect(page.locator('main')).toContainText(ready)
    await settle(page)
    if (label === 'history-trends') {
      const plot = page.getByRole('slider', { name: /Inspect/ })
      const box = (await plot.boundingBox())!
      await plot.hover({ position: { x: box.width * 17 / 31, y: box.height * 0.92 } })
      await expect(page.locator('.trend-tip')).toContainText('14%')
    }
    const file = desktop && views.some(([id]) => id === label) ? join(gallery, label + suffix) : dev(label)
    await page.screenshot({ ...options, path: file, fullPage: true })
    if (includeReview && file !== dev(label)) copyFileSync(file, dev(label))
    if (label === 'history-outages') {
      await page.getByRole('button', { name: 'Shutdown timing' }).click()
      const dialog = page.getByRole('dialog')
      await expect(dialog).toContainText('Low battery reported')
      await expect(dialog).toContainText('before')
      await expect(dialog).not.toContainText('Not recorded')
      await settle(page)
      if (desktop) await page.screenshot({ ...options, path: join(gallery, 'outage-timing' + suffix) })
      if (includeReview) await page.screenshot({ ...options, path: dev('outage-timing') })
      await dialog.getByRole('button', { name: 'Close' }).click()
    }
    if (includeReview && label === 'device-shutdown') {
      await page.getByRole('region', { name: 'Router' }).getByRole('button', { name: /Test shutdown/ }).click()
      const dialog = page.getByRole('alertdialog')
      await expect(dialog.getByLabel('Administrator password')).toBeEmpty()
      await settle(page)
      await page.screenshot({ ...options, path: dev('shutdown-test') })
      await dialog.getByRole('button', { name: 'Close' }).click()
    }
  }
  if (includeReview) {
    await page.goto(origin + '/guest')
    await page.locator('body[data-fixture-stream="/api/v1/monitor/events"]').waitFor()
    await snapshot(page, { ...sample(true), devices: sample(true).devices.map((d, i) => ({ ...d, id: 'UPS ' + (i + 1) })) })
    await expect(page.locator('.metrics')).toContainText('18 min')
    await settle(page)
    await page.screenshot({ ...options, path: dev('guest'), fullPage: true })
    await page.getByRole('link', { name: 'Sign in' }).click()
    await expect(page.locator('input[type=password]')).toBeEmpty()
    await settle(page)
    await page.screenshot({ ...options, path: dev('sign-in') })
  }
}

const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE })
try {
  for (const dark of [false, true]) {
    for (const width of [1280, 768, 360]) {
      const page = await browser.newPage({ viewport: { width, height: width === 1280 ? 932 : 1000 },
        colorScheme: dark ? 'dark' : 'light', locale: 'en-US', timezoneId: 'America/Chicago',
        reducedMotion: 'reduce', serviceWorkers: 'block' })
      await capture(page, width, dark)
      await page.close()
    }
  }
  assert.deepEqual(errors, [])
  await rackPreview(browser, resolve(root, '../justasquirrelinaround.com'), personal)
  console.log('Captured', version, 'in', output)
} finally {
  await browser.close()
}
