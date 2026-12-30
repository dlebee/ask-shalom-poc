import preact from '@preact/preset-vite'
import wails from '@wailsio/runtime/plugins/vite'
import { readdirSync, readFileSync } from 'node:fs'
import { defineConfig } from 'vite'
import type { Plugin } from 'vite'

// What pdf.js fetches when a PDF needs it. The parts that would run a PDF's own scripts stay out.
const pdfParts = (): Plugin => ({
  name: 'pdf-parts',
  apply: 'build',
  generateBundle() {
    for (const dir of ['cmaps', 'standard_fonts', 'wasm', 'iccs']) {
      const from = `node_modules/pdfjs-dist/${dir}/`
      for (const f of readdirSync(from)) {
        if (!/quickjs/i.test(f)) this.emitFile({ type: 'asset', fileName: `pdf/${dir}/${f}`, source: readFileSync(from + f) })
      }
    }
  },
})

// https://vite.dev/config/
export default defineConfig({
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [preact(), wails('./bindings'), pdfParts()],
  worker: { format: 'es' },
})
