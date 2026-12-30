// Builds one page that shows everything that moves in the 3D view, with the app's own code:
//   node animations/build.mjs <where to put it>.html
import { readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

const here = (f) => fileURLToPath(new URL(f, import.meta.url))
const out = await build({
  configFile: false, logLevel: 'warn', root: here('.'),
  plugins: [{
    name: 'open-space', enforce: 'pre',
    transform(code, id) {
      if (!/src\/space\.ts$/.test(id)) return
      // The page turns motion off itself, and keeps no view.
      const plain = code.replace(/^const moving = .*$/m, 'const moving = true').replace(/localStorage/g, 'forgets')
      if (!plain.includes('const moving = true')) throw new Error('space.ts has no "const moving" any more')
      return `${plain}\nconst forgets = { getItem: (_: string): string | null => null, setItem: (_: string, __: string) => {} }\nexport { robot, modelled }\n`
    },
  }],
  build: { write: false, lib: { entry: here('./gallery.ts'), formats: ['iife'], name: 'gallery' } },
})
const code = [out].flat()[0].output.find((o) => o.type === 'chunk').code
writeFileSync(process.argv[2], readFileSync(here('./page.html'), 'utf8').replace('/* gallery */', () => code.replace(/<\/script/g, '<\\/script')))
