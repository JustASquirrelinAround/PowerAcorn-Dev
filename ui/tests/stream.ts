import type { Page } from '@playwright/test'

export async function fixtureStream(page: Page) {
  await page.addInitScript(() => {
    class FixtureStream {
      static CLOSED = 2
      readyState = 1
      onmessage: ((event: { data: string }) => void) | null = null
      onerror: (() => void) | null = null
      private message = (event: Event) => this.onmessage?.({ data: (event as CustomEvent<string>).detail })
      private failure = (event: Event) => {
        if ((event as CustomEvent<{ closed: boolean }>).detail?.closed) {
          this.readyState = FixtureStream.CLOSED
          this.close()
        }
        this.onerror?.()
      }
      constructor(path: string) {
        document.body.dataset.fixtureStream = path
        window.addEventListener('fixture-snapshot', this.message)
        window.addEventListener('fixture-disconnect', this.failure)
      }
      close() {
        window.removeEventListener('fixture-snapshot', this.message)
        window.removeEventListener('fixture-disconnect', this.failure)
      }
    }
    Object.defineProperty(window, 'EventSource', { value: FixtureStream })
  })
}

export async function snapshot(page: Page, data: object | string) {
  await page.evaluate(data => {
    window.dispatchEvent(new CustomEvent('fixture-snapshot', { detail: typeof data === 'string' ? data : JSON.stringify(data) }))
  }, data)
}
