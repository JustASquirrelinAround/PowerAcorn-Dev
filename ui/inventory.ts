import { readFileSync, writeFileSync } from 'node:fs'
import { relative } from 'node:path'
import type { Plugin } from 'vite'

// Count the modules Rolldown actually ships. The lockfile alone includes the
// test runner, platform-specific tools and unused parts of the Radix barrel.
export function dashboardInventory(): Plugin {
  return {
    name: 'poweracorn-dashboard-inventory',
    apply: 'build',
    generateBundle(_, output) {
      const { packages } = JSON.parse(readFileSync('package-lock.json', 'utf8'))
      // CSS imports get flattened, and generated helpers have virtual IDs.
      const roots = new Set(['@fontsource-variable/nunito-sans', '@radix-ui/themes', '@radix-ui/colors', 'vite', 'rolldown'].map(name => 'node_modules/' + name))
      for (const chunk of Object.values(output)) {
        if (chunk.type !== 'chunk') continue
        for (const [id, mod] of Object.entries(chunk.modules)) {
          if (!mod.renderedLength) continue
          const path = relative(process.cwd(), id.replace(/^\0/, '')).replaceAll('\\', '/')
          const root = path.match(/^(.*node_modules\/(?:@[^/]+\/)?[^/]+)/)?.[1]
          if (root) roots.add(root)
        }
      }
      const entries = [...roots].sort().map(root => {
        const name = root.split('node_modules/').at(-1)!
        const pkg = packages[root]
        if (!pkg?.license || !pkg.version) this.error('Missing dependency metadata for ' + root)
        return { name, version: pkg.version, license: pkg.license }
      })
      const unique = [...new Map(entries.map(item => [item.name + '@' + item.version, item])).values()]
      writeFileSync('../internal/buildinfo/dashboard.json', JSON.stringify(unique, null, 2) + '\n')
    },
  }
}
