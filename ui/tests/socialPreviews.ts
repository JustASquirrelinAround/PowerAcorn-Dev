import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import type { Browser, Page } from '@playwright/test'

const viewport = { width: 1200, height: 630 }

async function save(page: Page, path: string) {
  await page.evaluate(async () => {
    await Promise.all(Array.from(document.images, image => image.decode()))
    await document.fonts.ready
    if (!Array.from(document.fonts).some(f => f.family.includes('Nunito Sans') && f.status === 'loaded')) {
      throw Error('Missing Nunito Sans')
    }
  })
  await page.screenshot({ path, animations: 'disabled' })
  await page.close()
}

// Clip at the divider below Automatic shutdown, even if the labels wrap.
export async function projectPreview(monitor: Page, dist: string, path: string) {
  const card = (await monitor.locator('.detail').boundingBox())!
  const readings = (await monitor.locator('.reading-groups').boundingBox())!
  const png = await monitor.screenshot({ clip: { ...card, height: readings.y - card.y }, animations: 'disabled' })
  const font = readFileSync(join(dist, 'nunito-sans-latin.woff2'))
  const page = await monitor.context().browser()!.newPage({ viewport, offline: true })
  await page.setContent(`<!doctype html><style>
    @font-face { font-family:'Nunito Sans'; src:url(data:font/woff2;base64,${font.toString('base64')}); font-weight:200 1000 }
    body { margin:0; padding:0 50px; height:100vh; display:flex; align-items:center; justify-content:space-between;
      background:radial-gradient(circle,#40776565 1px,transparent 1.5px) 0 0/20px 20px,linear-gradient(115deg,#082722 26%,#104738);
      font:825 46px/1.12 'Nunito Sans'; letter-spacing:-.04em; color:#f0faf6 }
    header { display:flex; gap:12px; align-items:center; color:#8cedc8; font-size:42px; margin-bottom:34px }
    img { width:660px; border:1px solid #467669; border-radius:14px; box-shadow:0 20px 55px #031c18aa }
  </style>
  <div><header><svg width="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6"
    stroke-linecap="round"><path d="M12 2v9m-6-6a9 9 0 1 0 12 0"/></svg>PowerAcorn</header>
    A browser<br>dashboard for<br>Network UPS Tools</div>
  <img src="data:image/png;base64,${png.toString('base64')}">`)
  assert(await page.locator('img').evaluate(el => el.clientWidth === 660 && el.clientHeight < 570))
  await save(page, path)
}

// The personal site is a separate checkout. Substitute the staged monitor so
// its social preview never depends on which PNG is currently deployed.
export async function rackPreview(browser: Browser, site: string, assets: string) {
  if (!existsSync(join(site, 'index.html'))) {
    console.log('Skipping rack social preview. No checkout at', site)
    return
  }
  const page = await browser.newPage({ viewport: { width: 1440, height: 756 }, deviceScaleFactor: 5 / 6,
    reducedMotion: 'reduce', serviceWorkers: 'block' })
  const origin = 'https://rack.test'
  const blocked: string[] = []
  await page.route('**/*', route => {
    const url = new URL(route.request().url())
    if (url.origin !== origin || route.request().method() !== 'GET') {
      blocked.push(url.pathname)
      return route.abort()
    }
    const path = url.pathname === '/assets/poweracorn-monitor.png' ? join(assets, 'poweracorn-monitor.png')
      : join(site, url.pathname === '/' ? 'index.html' : url.pathname)
    return route.fulfill({ path })
  })
  await page.goto(origin)
  await page.locator('[data-project="poweracorn"] .screen img').waitFor()
  await save(page, join(assets, 'og.png'))
  assert.deepEqual(blocked, [])
}
