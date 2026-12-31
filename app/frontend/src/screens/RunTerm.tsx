// The terminal a command runs in, under the command. Its own file: it is only loaded once something runs.
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import type { ITheme } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useEffect, useRef } from 'preact/hooks'
import { Backend } from '../api'

export type Ran = { over: boolean; code: number; text: () => string }

const few = 6, many = 24 // rows: it starts small and grows with what it says

function theme(el: HTMLElement): ITheme {
  const v = (n: string) => getComputedStyle(el).getPropertyValue(n).trim()
  return { background: v('--term'), foreground: v('--term-fg'), cursor: v('--term-fg'), cursorAccent: v('--term'), selectionBackground: `${v('--sky')}66` }
}

// All of it as it stands there, without colors.
function words(t: Terminal): string {
  const b = t.buffer.normal, out: string[] = []
  for (let i = 0; i < b.length; i++) {
    const l = b.getLine(i)
    if (!l) continue
    const s = l.translateToString(true)
    if (l.isWrapped && out.length) out[out.length - 1] += s
    else out.push(s)
  }
  return out.join('\n').trim()
}

// fill: it takes the room there is, instead of growing.
export default function RunTerm({ id, fresh, fill, onState, onGone }: { id: string; fresh: boolean; fill?: boolean; onState: (r: Ran) => void; onGone: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = box.current!
    const t = new Terminal({ rows: few, fontFamily: '"JetBrains Mono", monospace', fontSize: 12, lineHeight: 1.25, scrollback: 5000, minimumContrastRatio: 4.5, theme: theme(el), cursorBlink: true })
    const fit = new FitAddon()
    t.loadAddon(fit)
    t.open(el)
    let alive = true, over = false, rows = few, at = 0, old = true, size = ''
    const resize = () => {
      const room = fit.proposeDimensions(), cols = room?.cols
      if (fill && room?.rows) rows = Math.max(few, room.rows)
      if (!alive || !cols || !el.clientWidth) return
      if (cols !== t.cols || rows !== t.rows) t.resize(cols, rows)
      const now = `${cols}x${rows}`
      if (!over && now !== size) { size = now; Backend.RunSize(id, cols, rows).catch(() => {}) }
    }
    resize()
    const watch = new ResizeObserver(resize)
    watch.observe(el)
    const looks = new MutationObserver(() => { t.options.theme = theme(el) }) // light or dark
    looks.observe(document.documentElement, { attributes: true })
    // What a program asks the terminal itself is answered as if typed, but not once more when it is all shown again.
    // One call at a time, else fast keys can come in another order.
    let keys = '', typing = false
    const type = async () => {
      if (typing) return
      typing = true
      while (keys && !over) { const now = keys; keys = ''; await Backend.RunType(id, now).catch(() => {}) }
      typing = false
    }
    t.onData((k) => { if (!old && !over) { keys += k; void type() } })
    const read = async () => {
      while (alive) {
        const c = await Backend.RunRead(id, at)
        if (!alive) return
        const bytes = Uint8Array.from(atob(c.data ?? ''), (x) => x.charCodeAt(0))
        await new Promise<void>((done) => t.write(bytes, done))
        if (!alive) return
        at = c.at
        old = false
        const b = t.buffer.active
        if (!fill && rows < many && (b.type === 'alternate' || b.baseY > 0)) { rows = many; resize() }
        if (c.over) {
          over = true
          t.options.cursorBlink = false
          // No cursor: there is nothing to type to. Off the empty line it is on, so that one isn't shown instead of the first.
          const n = t.buffer.normal, empty = n.cursorX === 0 && n.cursorY > 0
          await new Promise<void>((done) => t.write(`\x1b[?25l${empty ? '\x1b[A' : ''}`, done))
          if (!alive) return
          if (!fill) rows = Math.max(1, Math.min(many, n.baseY + n.cursorY + 1))
          resize()
          t.scrollToBottom()
        }
        onState({ over: c.over, code: c.code, text: () => words(t) })
        if (c.over) return
      }
    }
    read().catch(() => { if (alive) onGone() })
    if (fresh) t.focus()
    return () => { alive = false; watch.disconnect(); looks.disconnect(); t.dispose() }
  }, [id])
  // The keys are the command's, also those that do something in the app.
  return <div class={`run-term${fill ? ' fill' : ''}`} ref={box} aria-label="Terminal" onKeyDown={(e) => e.stopPropagation()} />
}
