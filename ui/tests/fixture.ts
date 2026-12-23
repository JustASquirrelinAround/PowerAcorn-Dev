import { test as base, expect, type Locator, type Page } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { readFile } from 'node:fs/promises'
import { createInterface } from 'node:readline'
import { connect } from 'node:tls'
import { fileURLToPath } from 'node:url'

export const test = base.extend<{ signIn: (page: Page) => Promise<void> }>({
  page: async ({ page }, use) => {
    const violations: string[] = []
    page.on('console', message => {
      if (/content security policy/i.test(message.text())) violations.push(message.text())
    })
    await use(page)
    expect(violations, 'Content security policy violations').toEqual([])
  },
  signIn: async ({}, use) => {
    const demo = spawn(fileURLToPath(new URL('../../bin/poweracorn', import.meta.url)), ['demo', '-scenario', 'cycle'])
    const exited = once(demo, 'exit')
    const lines = createInterface({ input: demo.stdout })
    try {
      let fingerprint = ''
      let codeFile = ''
      for await (const line of lines) {
        if (line.startsWith('Certificate SHA-256 ')) fingerprint = line.slice('Certificate SHA-256 '.length)
        if (line.startsWith('One-time access code file ')) {
          codeFile = line.slice('One-time access code file '.length)
          break
        }
      }
      if (!codeFile || !fingerprint) throw new Error('PowerAcorn demo did not start. Run make build and check port 8443.')
      const actualFingerprint = await new Promise<string>((resolve, reject) => {
        const socket = connect({ host: '127.0.0.1', port: 8443, rejectUnauthorized: false })
        socket.once('error', reject)
        socket.once('secureConnect', () => {
          resolve(socket.getPeerCertificate().fingerprint256.replaceAll(':', ''))
          socket.end()
        })
      })
      expect(actualFingerprint).toBe(fingerprint)
      const code = (await readFile(codeFile, 'utf8')).trim()
      await use(async page => {
        await page.goto('/')
        await expect(page.getByRole('heading', { name: 'Sign in to PowerAcorn' })).toBeVisible()
        await page.keyboard.press('Tab')
        const input = page.getByLabel('Access code')
        await expect(input).toBeFocused()
        await input.fill(code)
        await page.keyboard.press('Enter')
        await expect(page.getByRole('heading', { name: 'UPS monitor' })).toBeVisible()
      })
    } finally {
      lines.close()
      demo.kill('SIGTERM')
      await exited
    }
  },
})
export { expect }

export async function choose(trigger: Locator, value: string) {
  await trigger.click()
  const list = trigger.page().getByRole('listbox')
  await list.locator('[role=option][data-value=' + JSON.stringify(value) + ']').click()
  await expect(list).toBeHidden()
}
