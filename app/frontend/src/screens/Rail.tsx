// The menu at its smallest: a picture for each session, and what belongs to it in a panel next to it when you point at it.
import type { ComponentChildren } from 'preact'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'

export const RAIL = 52 // px

// Two letters: of the first two words, or of the one there is.
export const letters = (name: string) => {
  const w = name.split(/[^\p{L}\p{N}]+/u).filter(Boolean)
  return ((w.length > 1 ? w[0].slice(0, 1) + w[1].slice(0, 1) : w[0]?.slice(0, 2)) ?? '?').toUpperCase()
}

// Peek is a button with a panel. The panel comes on pointing at it, or with the keyboard, and stays while you are in it.
export function Peek({ id, open, setOpen, label, current, pressed, onClick, onMenu, icon, children }: {
  id: string; open: string; setOpen: (to: (now: string) => string) => void; label: string; current?: boolean; pressed?: boolean
  onClick?: () => void; onMenu?: (e: MouseEvent) => void; icon: ComponentChildren; children: ComponentChildren
}) {
  const on = open === id
  const box = useRef<HTMLDivElement>(null), panel = useRef<HTMLDivElement>(null)
  const timer = useRef(0)
  const [top, setTop] = useState(0)
  const show = () => setOpen(() => id), hide = () => setOpen((now) => (now === id ? '' : now)) // another one may be there by now
  const soon = (what: () => void, ms: number) => { clearTimeout(timer.current); timer.current = window.setTimeout(what, ms) }
  useEffect(() => () => clearTimeout(timer.current), [])
  useLayoutEffect(() => { // next to its button, and all of it in the window
    if (!on || !panel.current) return
    const place = () => setTop(Math.max(8, Math.min(box.current!.getBoundingClientRect().top - 6, innerHeight - panel.current!.offsetHeight - 8)))
    place()
    const o = new ResizeObserver(place)
    o.observe(panel.current)
    return () => o.disconnect()
  }, [on])
  return (
    <div ref={box} class="peek" onPointerEnter={() => soon(show, open ? 80 : 120)} onPointerLeave={() => soon(hide, 220)}
      onFocusIn={(e) => { if ((e.target as HTMLElement).matches(':focus-visible')) soon(show, 0) }}
      onFocusOut={(e) => { if (!box.current?.contains(e.relatedTarget as Node | null)) soon(hide, 0) }}
      onKeyDown={(e) => { if (e.key === 'Escape' && on) { e.stopPropagation(); hide() } }}>
      <button type="button" class="rail-btn" aria-label={label} aria-current={current} aria-pressed={pressed} aria-expanded={on} onClick={onClick ?? show} onContextMenu={onMenu}>{icon}</button>
      {on && <div ref={panel} class="peek-panel" role="group" aria-label={label} style={{ top }}>{children}</div>}
    </div>
  )
}
