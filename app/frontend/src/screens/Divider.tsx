import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'

// useSize is how big a part of the window is. It's remembered on this computer. Any size will do, also none: the edge
// stays there to pull it back.
export function useSize(name: string, start: number, max = Infinity) {
  const key = `size.${name}`, clamp = (n: number) => Math.min(max, Math.max(0, n))
  const [size, setSize] = useState(() => {
    const had = localStorage.getItem(key), n = Number(had)
    return had !== null && Number.isFinite(n) ? clamp(n) : start
  })
  const set = (n: number) => { const v = clamp(n); setSize(v); localStorage.setItem(key, String(v)) }
  return { size, set, reset: () => { setSize(start); localStorage.removeItem(key) } }
}

function Edge({ label, lying, now, onMove, onStep, onReset }: {
  label: string; lying?: boolean; now: number; onMove: (at: { x: number; y: number }, edge: HTMLElement) => void; onStep: (way: number, edge: HTMLElement) => void; onReset: () => void
}) {
  const [on, setOn] = useState(false)
  const down = useRef(false) // moves can come before the next render
  const off = useRef({ x: 0, y: 0 }) // from its middle to where you took it, so that it doesn't jump there
  const end = () => { down.current = false; setOn(false) }
  return (
    <div class={`resizer${lying ? ' lying' : ''}${on ? ' on' : ''}`} role="separator" aria-orientation={lying ? 'horizontal' : 'vertical'} aria-label={label} tabIndex={0}
      aria-valuenow={Math.round(now)} title="Drag to resize, double-click to reset"
      onPointerDown={(e) => { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); const r = e.currentTarget.getBoundingClientRect(); off.current = { x: e.clientX - r.left - r.width / 2, y: e.clientY - r.top - r.height / 2 }; down.current = true; setOn(true) }}
      onPointerMove={(e) => { if (down.current) onMove({ x: e.clientX - off.current.x, y: e.clientY - off.current.y }, e.currentTarget) }}
      onPointerUp={end} onPointerCancel={end} onLostPointerCapture={end}
      onDblClick={onReset}
      onKeyDown={(e) => {
        const way = e.key === (lying ? 'ArrowUp' : 'ArrowLeft') ? -1 : e.key === (lying ? 'ArrowDown' : 'ArrowRight') ? 1 : 0
        if (way) { e.preventDefault(); onStep(way, e.currentTarget) }
      }} />
  )
}

// at turns the pointer's place into the size: from the row, or from the first and last pixel of the two it stands between.
export function Divider({ label, of, step, at }: {
  label: string; of: ReturnType<typeof useSize>; step: number; at: (x: number, row: DOMRect, from: number, to: number) => number
}) {
  return <Edge label={label} now={of.size} onReset={of.reset} onStep={(way) => of.set(of.size + way * step)}
    onMove={(p, edge) => of.set(at(p.x, edge.parentElement!.getBoundingClientRect(), edge.previousElementSibling!.getBoundingClientRect().left, edge.nextElementSibling!.getBoundingClientRect().right))} />
}

const store = 'size.tiles'
const shares = (): Record<string, number> => { try { return JSON.parse(localStorage.getItem(store) ?? '{}') ?? {} } catch { return {} } }

// Tiles puts panes in rows, with an edge between any two that moves both.
export function Tiles({ items }: { items: { key: string; view: ComponentChildren }[] }) {
  const [of, setOf] = useState(shares)
  const box = useRef<HTMLDivElement>(null)
  const [fit, setFit] = useState(2)
  useEffect(() => {
    const o = new ResizeObserver(([e]) => setFit(Math.max(1, Math.floor(e.contentRect.width / 300))))
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])
  const cols = Math.min(fit, Math.ceil(Math.sqrt(items.length)))
  const rows = Array.from({ length: Math.ceil(items.length / Math.max(1, cols)) }, (_, i) => items.slice(i * cols, (i + 1) * cols))
  const share = (k: string) => of[k] ?? 1
  const put = (next: Record<string, number>) => { setOf((had) => { const all = { ...had, ...next }; localStorage.setItem(store, JSON.stringify(all)); return all }) }
  const between = (a: string, b: string, lying: boolean) => {
    const sides = (edge: HTMLElement) => [edge.previousElementSibling!, edge.nextElementSibling!].map((x) => x.getBoundingClientRect())
    const give = (first: number) => { const both = share(a) + share(b), f = Math.min(1, Math.max(0, first)); put({ [a]: both * f, [b]: both * (1 - f) }) }
    return <Edge key={`${a}|${b}`} label={lying ? 'Row height' : 'Pane width'} lying={lying} now={(share(a) / (share(a) + share(b))) * 100} onReset={() => put({ [a]: 1, [b]: 1 })}
      onStep={(way) => give(share(a) / (share(a) + share(b)) + way * 0.05)}
      onMove={(to, edge) => { const [p, n] = sides(edge); give(lying ? (to.y - p.top) / (n.bottom - p.top) : (to.x - p.left) / (n.right - p.left)) }} />
  }
  return (
    <div class="many" ref={box}>
      <div class="many-in" style={{ minHeight: `${rows.length * 130}px`, height: 0 }}>
      {rows.flatMap((row, i) => [
        i > 0 && between(`row ${i - 1}`, `row ${i}`, true),
        <div key={`row ${i}`} class="many-row" style={{ flexGrow: share(`row ${i}`) }}>
          {row.flatMap((x, k) => [k > 0 && between(row[k - 1].key, x.key, false), <div key={x.key} class="many-pane" style={{ flexGrow: share(x.key) }}>{x.view}</div>])}
        </div>,
      ])}
      </div>
    </div>
  )
}
