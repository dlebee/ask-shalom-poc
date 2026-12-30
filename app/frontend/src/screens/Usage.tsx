// How much of the user's plans is used, in the top bar: the fullest limit of each, and all of them on a click.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import { errText } from './common'

type View = Awaited<ReturnType<typeof Backend.Usage>>
const level = (p: number) => (p >= 90 ? 'full' : p >= 75 ? 'high' : 'ok')
const when = (ms: number) => {
  const d = new Date(ms), days = (ms - Date.now()) / 864e5
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString([], days < 6 ? { weekday: 'short' } : { month: 'short', day: 'numeric' })} ${time}`
}
const Bar = ({ of }: { of: number }) => <span class={`use-bar use-${level(of)}`}><i style={{ width: `${Math.min(100, of)}%` }} /></span>

type Plan = { name: string; top: number; known: boolean }

// One circle for all plans: each has an equal part of it, which fills as the plan does.
function Ring({ all }: { all: Plan[] }) {
  const r = 8, round = 2 * Math.PI * r, part = round / all.length, gap = all.length > 1 ? 3.5 : 0
  const arc = (i: number, long: number) => ({ 'stroke-dasharray': `${long} ${round}`, 'stroke-dashoffset': -(i * part + gap / 2) })
  return (
    <svg class="use-ring" viewBox="0 0 22 22" aria-hidden="true">
      <g transform="rotate(-90 11 11)" fill="none" stroke-width="4">
        {all.map((x, i) => <circle key={x.name} cx="11" cy="11" r={r} class="use-rest" {...arc(i, part - gap)} />)}
        {all.map((x, i) => x.top > 0 && <circle key={x.name} cx="11" cy="11" r={r} class={`use-${level(x.top)}`} {...arc(i, Math.max(1.2, (part - gap) * Math.min(1, x.top / 100)))} />)}
      </g>
    </svg>
  )
}

export function UsageGauge() {
  const [v, setV] = useState<View | null>(null)
  const [open, setOpen] = useState('') // the name of a plan, or "all"
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const look = () => { if (!document.hidden) Backend.Usage(false).then(setV, () => {}) }
    look()
    const t = setInterval(look, 60_000) // the app asks anew every 5 minutes at most
    const off = on(EV.Terminals, look) // a sign-in may be over
    return () => { clearInterval(t); off() }
  }, [])
  useEffect(() => {
    if (!open) return
    setBusy(true)
    Backend.Usage(true).then(setV, () => {}).finally(() => setBusy(false))
    const out = (e: Event) => { if (!box.current?.contains(e.target as Node)) setOpen('') }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen('') }
    addEventListener('pointerdown', out)
    addEventListener('keydown', key)
    return () => { removeEventListener('pointerdown', out); removeEventListener('keydown', key) }
  }, [open])
  const all = (v?.accounts ?? []).map((a) => { const limits = a.limits ?? []; return { ...a, limits, known: limits.length > 0, top: Math.max(0, ...limits.map((l) => l.percent)) } })
  if (!all.length) return null
  const known = all.filter((a) => a.known)
  const signIn = async (name: string) => { setProblem(''); try { await Backend.SignInHere(name); setOpen('') } catch (e) { setProblem(errText(e)) } }
  const turn = (what: string) => setOpen(open === what ? '' : what)
  const listed = open === 'all' ? all : all.filter((a) => a.name === open)
  return (
    <div class="current usage" ref={box}>
      <div class="use-btns" role="group" aria-label="Usage of your plans">
        {all.map((a) => (
          <button key={a.name} type="button" class="use-one" aria-haspopup="dialog" aria-expanded={open === a.name} title={`How much of ${a.name} is used`} onClick={() => turn(a.name)}>
            <span class="muted">{a.name}</span>{a.known ? <><Bar of={a.top} /><b>{Math.round(a.top)}%</b></> : <b>{a.signIn ? 'Sign in' : '?'}</b>}
          </button>
        ))}
        {known.length > 1 && <button type="button" class="use-one" aria-haspopup="dialog" aria-expanded={open === 'all'} aria-label="Usage of all your plans" title={`All plans: ${all.map((a) => `${a.name} ${a.known ? `${Math.round(a.top)}%` : 'not known'}`).join(', ')}`} onClick={() => turn('all')}><Ring all={known} /></button>}
      </div>
      {listed.length > 0 && (
        <div class="current-list use-list" role="dialog" aria-label={open === 'all' ? 'Usage of your plans' : `Usage of ${open}`}>
          {listed.map((a) => (
            <section key={a.name}>
              <h3>{a.name}{a.plan && <span class="muted"> {a.plan}</span>}</h3>
              {a.limits.map((l) => (
                <div key={l.name} class="use-row"><span>{l.name}</span><b>{Math.round(l.percent)}%</b><Bar of={l.percent} />{l.resets > 0 && <span class="muted small">Resets {when(l.resets)}</span>}</div>
              ))}
              {a.signIn && <>
                <p class="note">Its own program isn’t signed in on this Mac, even if you use Grok in Cursor. If the page offers a choice, Cursor is the account you have there.</p>
                <button type="button" class="btn btn-hi" onClick={() => void signIn(a.name)}>Sign in…</button>
                {problem && <p class="form-error" role="alert">{problem}</p>}
              </>}
              {a.add && <>
                <p class="note">It is signed in. Its sessions aren’t shown here yet.</p>
                <button type="button" class="btn btn-hi" onClick={() => { Backend.AddHere('grok').then(() => setOpen(''), (e) => setProblem(errText(e))) }}>Show my Grok sessions</button>
                {problem && <p class="form-error" role="alert">{problem}</p>}
              </>}
              {a.error && <p class="note">{a.known ? 'An earlier reading: ' : ''}{a.error}</p>}
            </section>
          ))}
          <span class="muted small">{busy ? 'Asking…' : v && `As of ${when(v.at)}`}</span>
        </div>
      )}
    </div>
  )
}
