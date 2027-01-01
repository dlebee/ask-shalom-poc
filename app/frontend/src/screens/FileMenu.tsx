// The menu of a file on this computer, by a right click wherever one is shown. There is one for the whole window.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { PaneRef } from '../api'
import { errText } from './common'

type Asked = { x: number; y: number; pane: PaneRef; path: string; open?: () => void; gone?: boolean }
let show: (a: Asked) => void = () => {}

// path is as the session names it, or from its folder; "" is that folder.
export function fileMenu(e: MouseEvent, pane: PaneRef, path: string, open?: () => void, gone = false) {
  e.preventDefault()
  e.stopPropagation()
  show({ x: Math.min(e.clientX, innerWidth - 190), y: Math.min(e.clientY, innerHeight - 80), pane, path, open, gone })
}

export function FileMenus() {
  const [menu, setMenu] = useState<Asked | null>(null)
  const [error, setError] = useState('')
  const first = useRef<HTMLDivElement>(null)
  useEffect(() => { show = (a) => { setError(''); setMenu(a) }; return () => { show = () => {} } }, [])
  useEffect(() => {
    if (!menu) return
    const back = document.activeElement as HTMLElement | null
    first.current?.querySelector<HTMLElement>('button:not(:disabled)')?.focus()
    const close = () => setMenu(null)
    const key = (e: KeyboardEvent) => {
      const all = [...(first.current?.querySelectorAll<HTMLElement>('button:not(:disabled)') ?? [])], i = all.indexOf(document.activeElement as HTMLElement)
      if (e.key === 'Escape') { close(); back?.focus() }
      else if (e.key === 'ArrowDown') all[(i + 1) % all.length]?.focus()
      else if (e.key === 'ArrowUp') all[(i - 1 + all.length) % all.length]?.focus()
      else return
      e.preventDefault()
      e.stopPropagation()
    }
    addEventListener('pointerdown', close)
    addEventListener('keydown', key, true)
    addEventListener('blur', close)
    return () => { removeEventListener('pointerdown', close); removeEventListener('keydown', key, true); removeEventListener('blur', close) }
  }, [menu])
  useEffect(() => {
    if (!error) return
    const t = setTimeout(() => setError(''), 10000)
    return () => clearTimeout(t)
  }, [error])
  return <>
    {menu && <div class="context-menu" role="menu" aria-label={menu.path || 'The folder'} ref={first} style={{ left: `${menu.x}px`, top: `${menu.y}px` }} onPointerDown={(e) => e.stopPropagation()} onContextMenu={(e) => e.preventDefault()}>
      {menu.open && <button role="menuitem" onClick={() => { const { open } = menu; setMenu(null); open!() }}>Open</button>}
      <button role="menuitem" disabled={menu.gone} title={menu.gone ? 'It is deleted' : undefined} onClick={() => { const { pane, path } = menu; setMenu(null); Backend.ShowInFinder(pane, path).catch((e) => setError(errText(e))) }}>Show in Finder</button>
    </div>}
    {error && <div class="toast" role="alert"><span class="err">It can't be shown in the Finder: {error}</span><button class="icon-btn" aria-label="Dismiss" onClick={() => setError('')}>×</button></div>}
  </>
}
