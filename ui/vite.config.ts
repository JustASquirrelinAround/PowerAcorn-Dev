import { readFileSync } from 'node:fs'
import { dashboardInventory } from './inventory.ts'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  // Ship Sonner's exported stylesheet through Vite. Our CSP forbids runtime style tags.
  optimizeDeps: { exclude: ['sonner', 'radix-ui', '@radix-ui/themes'] },
  plugins: [react(), dashboardInventory(), {
    name: 'poweracorn-external-css',
    // The standalone sign-in page and the React app share signin.css.
    buildStart() {
      this.emitFile({
        type: 'asset',
        fileName: 'nunito-sans-latin.woff2',
        source: readFileSync('node_modules/@fontsource-variable/nunito-sans/files/nunito-sans-latin-wght-normal.woff2'),
      })
    },
    enforce: 'pre',
    transform(source, id) {
      // Keep Radix's scroll lock counter and event guards. The static stylesheet
      // handles overflow on the body and leaves selection scrollbars visible.
      if (id.endsWith('/react-remove-scroll-bar/dist/es2015/component.js')) {
        const code = source.replace(/return React\.createElement\(Style, .*?\);/, 'return null;')
        if (code === source) this.error('Review Radix scroll locking before upgrading.')
        return { code, map: null }
      }
      if (id.endsWith('/@radix-ui/react-select/dist/index.mjs')) {
        const code = source.replace(/(?:\/\* @__PURE__ \*\/ )?jsx\(\s*"style",\s*\{\s*dangerouslySetInnerHTML:\s*\{\s*__html: `\[data-radix-select-viewport\][^`]*`\s*\},\s*nonce\s*\}\s*\)/, 'null')
        if (code === source) this.error('Review Radix select viewport styles before upgrading.')
        return { code, map: null }
      }
      if (!id.endsWith('/sonner/dist/index.mjs')) return
      const code = source.replace(/^__insertCSS\(".*"\);$/m, "import 'sonner/dist/styles.css';")
      if (code === source) this.error('Review Sonner stylesheet handling before upgrading.')
      return { code, map: null }
    },
  }],
  build: {
    outDir: '../internal/web/dist', emptyOutDir: true,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [{ name: 'react', test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ }],
        },
      },
    },
  },
})
