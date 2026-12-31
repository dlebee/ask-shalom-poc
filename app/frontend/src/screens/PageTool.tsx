// A web page beside a session. The page isn't in this one: it is a view of its own that the app lays over the room kept for it
// here, so that nothing in it can reach the app.
import { Browser } from '@wailsio/runtime'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { PageState, PagePlace } from '../api'
import { BackIcon, ForwardIcon, ReloadIcon } from '../icons'
import { errText } from './common'

// Where which page shall be now. Only the last wish counts, and they are told one at a time, in their order.
let want = '', told = '', telling = false
async function tell() {
  if (telling) return
  telling = true
  while (told !== want) {
    const now = want
    const next = now ? JSON.parse(now) as { id: string; at: PagePlace } : null
    try { await (next ? Backend.ShowPage(next.id, next.at) : Backend.HidePages()) } catch { /* it is gone: its tab says so */ }
    told = now
  }
  telling = false
}
const wish = (id: string, at: PagePlace | null) => { want = at ? JSON.stringify({ id, at }) : ''; void tell() }
void Backend.HidePages() // when the window loads anew, one may still be there

// Whether something of the app lies over it: a menu, a question. The page would hide that, so then it steps aside.
function covered(room: HTMLElement, r: DOMRect): boolean {
  for (let i = 0; i < 6; i++) for (let k = 0; k < 6; k++) {
    const e = document.elementFromPoint(r.left + 4 + ((r.width - 8) * i) / 5, r.top + 4 + ((r.height - 8) * k) / 5) // its corners are round
    if (!e || !room.contains(e)) return true
  }
  return false
}

export function PageTool({ id, onName, onGone }: { id: string; onName: (name: string) => void; onGone: () => void }) {
  const [now, setNow] = useState<PageState | null>(null)
  const [typed, setTyped] = useState<string | null>(null) // null: the address of the page
  const [error, setError] = useState('')
  const [aside, setAside] = useState(false)
  const room = useRef<HTMLDivElement>(null), box = useRef<HTMLInputElement>(null)
  useEffect(() => {
    let alive = true, newer = false
    const take = (s: PageState) => { setNow(s); if (s.url && !s.error) setTyped((t) => (document.activeElement === box.current ? t : null)) }
    const off = on<PageState>(EV.Browser, (s) => { if (s.id === id) { newer = true; take(s) } })
    Backend.PageState(id).then((s) => { if (alive && !newer) take(s); if (alive && !s.url) box.current?.focus() }, () => { if (alive) onGone() })
    return () => { alive = false; off() }
  }, [id])
  const title = now?.title || (now?.url ? now.url.replace(/^https?:\/\//, '').split('/')[0] : '')
  useEffect(() => { if (title) onName(title) }, [title])
  const there = !!now?.url
  useEffect(() => {
    if (!there) return
    let frame = 0, n = 0, over = false
    const look = () => {
      frame = requestAnimationFrame(look)
      const el = room.current
      if (!el) return
      const r = el.getBoundingClientRect()
      if (n++ % 4 === 0) { over = r.width > 8 && r.height > 8 && covered(el, r); setAside(over) }
      wish(id, over || r.width <= 8 || r.height <= 8 ? null : { x: r.left, y: r.top, width: r.width, height: r.height, across: innerWidth, down: innerHeight })
    }
    look()
    return () => { cancelAnimationFrame(frame); wish(id, null) }
  }, [id, there])
  const attempt = async (f: () => Promise<unknown>) => { setError(''); try { await f() } catch (e) { setError(errText(e)) } }
  const go = (e: Event) => { e.preventDefault(); const to = box.current!.value; box.current!.blur(); void attempt(() => Backend.PageGo(id, to)) }
  const press = (what: string) => attempt(() => Backend.PageDo(id, what))
  return (
    <>
      <form class="page-bar" onSubmit={go}>
        <button type="button" class="icon-btn" aria-label="Back" title="Back" disabled={!now?.back} onClick={() => press('back')}><BackIcon /></button>
        <button type="button" class="icon-btn" aria-label="Forward" title="Forward" disabled={!now?.forward} onClick={() => press('forward')}><ForwardIcon /></button>
        {now?.loading ? <button type="button" class="icon-btn" aria-label="Stop" title="Stop" onClick={() => press('stop')}>×</button>
          : <button type="button" class="icon-btn" aria-label="Reload" title="Reload" disabled={!there} onClick={() => press('reload')}><ReloadIcon /></button>}
        <input ref={box} aria-label="Address" placeholder="Address, or a port such as 3000" spellcheck={false} autocapitalize="off" autocomplete="off" value={typed ?? now?.url ?? ''}
          onInput={(e) => setTyped(e.currentTarget.value)} onFocus={(e) => e.currentTarget.select()} onKeyDown={(e) => { if (e.key === 'Escape') { setTyped(null); e.currentTarget.blur() } }} />
        {there && <button type="button" class="btn btn-outline btn-sm" title="Open this page in your own browser, with your sign-ins" onClick={() => void Browser.OpenURL(now!.url)}>Open outside</button>}
      </form>
      {(error || now?.error) && <p class="form-error" role="alert">{error || now?.error}</p>}
      <div class={`page-room${now?.loading ? ' loading' : ''}`} ref={room} aria-label={title || 'Page'}>
        {!there ? <p class="note">Type an address above. For a dev server on this Mac its port is enough.<br />It keeps its own cookies, apart from your browser's, until you close Ask Shalom.</p>
          : aside ? <p class="note">The page is back when nothing lies over it.</p> : null}
      </div>
    </>
  )
}
