import AxeBuilder from '@axe-core/playwright'
import type { Page } from '@playwright/test'
import { test, expect, choose } from './fixture'

async function checkLayout(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  const result = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(result.violations).toEqual([])
}

test('sign-in explains an invalid access code and accepts a corrected entry', async ({ page, signIn }) => {
  await page.goto('/')
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute('href', '/favicon.png')
  const favicon = await page.request.get('/favicon.png')
  expect(favicon.ok()).toBe(true)
  expect(favicon.headers()['content-type']).toBe('image/png')
  // The sign-in page must be able to fetch the embedded font before authentication.
  const fonts = await page.evaluate(async () => {
    const faces = await document.fonts.load('825 24px "Nunito Sans"')
    return faces.map(face => face.status)
  })
  expect(fonts).toEqual(['loaded'])
  await page.getByLabel('Access code').fill('wrong')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('alert')).toContainText('The access code is incorrect, expired, or already used')
  await expect(page.getByLabel('Access code')).toBeVisible()
  const codeHelp = page.getByText('Need a new access code?', { exact: true })
  await expect(page.getByText(/expires after 10 minutes/)).toBeHidden()
  await codeHelp.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByText(/expires after 10 minutes/)).toBeVisible()
  await signIn(page)
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute('href', '/favicon.png')
})

test('real demo reads multiple UPS devices and recovers from an outage', async ({ page, signIn }, info) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await signIn(page)
  await expect(page).toHaveTitle('UPS monitor · PowerAcorn')
  await expect(page.getByText('Simulation', { exact: true })).toBeVisible()
  const readings = page.getByRole('region', { name: 'Selected UPS readings' })
  await page.getByRole('button', { name: /^network/ }).click()
  await expect(readings.getByText('60 min', { exact: true })).toBeVisible()
  await expect(readings.getByText('230 V', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: /^rack/ }).click()
  await page.screenshot({ path: info.outputPath('desktop-monitor.png') })
  await expect(page.getByRole('status')).toHaveText('Communication lost', { timeout: 12_000 })
  await expect(readings).toBeHidden()
  await expect(page.getByText('Last successful check')).toBeVisible()
  await expect(readings).toBeVisible({ timeout: 8_000 })
  await expect(page.getByText('UPS communication restored')).toBeVisible()
  expect(errors).toEqual([])
})

test('demo follows installed navigation with session history and no management requests', async ({ page, signIn }) => {
  const requests: string[] = []
  page.on('request', r => { if (/operations-settings|protected-devices|ups-setup|notifications|ups-inventory/.test(r.url())) requests.push(r.url()) })
  await signIn(page)
  const nav = page.getByRole('navigation', { name: 'PowerAcorn sections' })
  for (const name of ['UPS monitor', 'History', 'Shutdown', 'UPS devices', 'Alerts', 'Troubleshooting']) {
    await nav.getByRole('button', { name, exact: true }).press('Enter')
    await expect(page.getByRole('heading', { name, exact: true, level: 1 })).toBeVisible()
    if (name === 'History') {
      await page.getByLabel('Filter events').fill('no-such-event')
      await expect(page.getByText('No matching events.')).toBeVisible()
      await expect(page.getByRole('link', { name: 'Export CSV' })).toHaveAttribute('download', 'poweracorn-session.csv')
    }
    if (name === 'Shutdown') {
      await page.getByRole('tab', { name: 'Other devices' }).click()
      await expect(page.getByText(/never sends commands/)).toBeVisible()
    }
    if (name === 'UPS devices') await expect(page.getByText(/^rack ·/)).toBeVisible()
  }
  await page.getByRole('button', { name: 'Settings' }).click()
  await page.getByRole('menuitem', { name: 'Preferences' }).click()
  await expect(page.getByRole('heading', { name: 'Preferences' })).toBeVisible()
  expect(requests).toEqual([])
})

test('desktop, tablet and phone layouts pass accessibility checks in both themes', async ({ page, signIn }, info) => {
  await signIn(page)
  await expect(page.getByRole('button', { name: 'View session history' })).toBeVisible()
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [name, width] of [['desktop', 1280], ['tablet', 768], ['phone', 360]] as const) {
      await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height: 900 })
      await checkLayout(page)
      await page.screenshot({ path: info.outputPath(`${name}-${colorScheme}.png`) })
      if (width < 1000) {
        await choose(page.getByLabel('Go to', { exact: true }), 'Shutdown')
        await expect(page.getByRole('heading', { name: 'Shutdown', exact: true })).toBeVisible()
        await checkLayout(page)
        await choose(page.getByLabel('Go to', { exact: true }), 'UPS monitor')
      }
    }
  }
})
