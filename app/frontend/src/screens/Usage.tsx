// How much of the user's plans is used, in the top bar: the fullest limit of each, and all of them on a click.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'

type View = Awaited<ReturnType<typeof Backend.Usage>>
const level = (p: number) => (p >= 90 ? 'full' : p >= 75 ? 'high' : 'ok')
const when = (ms: number) => {
  const d = new Date(ms), days = (ms - Date.now()) / 864e5
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString([], days < 6 ? { weekday: 'short' } : { month: 'short', day: 'numeric' })} ${time}`
}
const Bar = ({ of }: { of: number }) => <span class={`use-bar use-${level(of)}`}><i style={{ width: `${Math.min(100, of)}%` }} /></span>

export function UsageGauge() {
  const [v, setV] = useState<View | null>(null)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const look = () => { if (!document.hidden) Backend.Usage(false).then(setV, () => {}) }
    look()
    const t = setInterval(look, 60_000) // the app asks anew every 5 minutes at most
    return () => clearInterval(t)
  }, [])
  useEffect(() => {
    if (!open) return
    setBusy(true)
    Backend.Usage(true).then(setV, () => {}).finally(() => setBusy(false))
    const out = (e: Event) => { if (!box.current?.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    addEventListener('pointerdown', out)
    addEventListener('keydown', key)
    return () => { removeEventListener('pointerdown', out); removeEventListener('keydown', key) }
  }, [open])
  const all = (v?.accounts ?? []).map((x) => ({ ...x, limits: x.limits ?? [] })).map((a) => ({ a, top: Math.max(0, ...a.limits.map((l) => l.percent)) }))
  const shown = all.filter((x) => x.a.limits.length)
  if (!all.length) return null
  return (
    <div class="current usage" ref={box}>
      <button type="button" class="current-btn" aria-haspopup="dialog" aria-expanded={open} title="How much of your plans is used" onClick={() => setOpen(!open)}>
        {shown.length ? shown.map((x) => <span key={x.a.name} class="use-one"><span class="muted">{x.a.name}</span><Bar of={x.top} /><b>{Math.round(x.top)}%</b></span>) : <span class="muted">Usage</span>}
      </button>
      {open && (
        <div class="current-list use-list" role="dialog" aria-label="Usage of your plans">
          {all.map(({ a }) => (
            <section key={a.name}>
              <h3>{a.name}{a.plan && <span class="muted"> {a.plan}</span>}</h3>
              {a.limits.map((l) => (
                <div key={l.name} class="use-row"><span>{l.name}</span><b>{Math.round(l.percent)}%</b><Bar of={l.percent} />{l.resets > 0 && <span class="muted small">Resets {when(l.resets)}</span>}</div>
              ))}
              {a.error && <p class="note">{a.limits.length ? 'An earlier reading: ' : ''}{a.error}</p>}
            </section>
          ))}
          <span class="muted small">{busy ? 'Asking…' : v && `As of ${when(v.at)}`}</span>
        </div>
      )}
    </div>
  )
}
