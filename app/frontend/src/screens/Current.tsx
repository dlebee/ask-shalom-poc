// The session Shalom takes "it" for, in the top bar. It is the last one you wrote to or asked Shalom about, until you pick another here or ask Shalom to switch.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AgentView, PaneRef } from '../api'
import { shownState } from '../workspaces'
import { agentOf, Avatar, refName } from './common'
import { OwnerMark } from './Owner'

const same = (a: PaneRef, b: PaneRef) => a.target === b.target && a.namespace === b.namespace && a.agent === b.agent && a.session === b.session

export function CurrentSession({ agents }: { agents: AgentView[] }) {
  const [p, setP] = useState<PaneRef | null>(null)
  const [open, setOpen] = useState(false)
  const [find, setFind] = useState('')
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { Backend.Current().then(setP); return on<PaneRef>(EV.Current, setP) }, [])
  useEffect(() => {
    if (!open) return
    setFind('')
    box.current?.querySelector('input')?.focus()
    const out = (e: Event) => { if (!box.current?.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    addEventListener('pointerdown', out)
    addEventListener('keydown', key)
    return () => { removeEventListener('pointerdown', out); removeEventListener('keydown', key) }
  }, [open])
  const all = agents.flatMap((a) => (a.sessions ?? []).filter((s) => !s.archived).map((s) => ({ s, p: { target: a.target, namespace: a.namespace, agent: a.name, session: s.name } })))
  const now = p?.session ? all.find((x) => same(x.p, p)) : undefined
  const words = find.toLowerCase().split(/\s+/).filter(Boolean)
  const rows = all.filter((x) => words.every((w) => refName(x.p).toLowerCase().includes(w))).sort((a, b) => b.s.active - a.s.active).slice(0, 12)
  const pick = (to: PaneRef) => { setOpen(false); void Backend.SetCurrent(to) }
  return (
    <div class="current" ref={box}>
      <button type="button" class="current-btn" aria-haspopup="dialog" aria-expanded={open} title="The session Shalom thinks you mean when you don't name one. It is the last one you wrote to or asked about, or the one you pick here" onClick={() => setOpen(!open)}>
        <span class="muted">About</span>
        {now ? <><span class={`dot dot-${shownState(now.s)}`} /><b>{refName(now.p)}</b></> : <b>{p?.session ? `${p.session} (not there now)` : 'no session'}</b>}
        <span aria-hidden="true">▾</span>
      </button>
      {open && (
        <div class="current-list" role="dialog" aria-label="Which session Shalom means">
          <input class="input" placeholder="Find a session" aria-label="Find a session" value={find} onInput={(e) => setFind(e.currentTarget.value)} onKeyDown={(e) => { if (e.key === 'Enter' && !e.isComposing && rows[0]) pick(rows[0].p) }} />
          {rows.map((x) => (
            <button key={`${x.p.target}/${x.p.namespace}/${x.p.agent}/${x.p.session}`} type="button" aria-current={now === x} onClick={() => pick(x.p)}>
              <span class={`dot dot-${shownState(x.s)}`} /><Avatar of={agentOf(x.p)} small /><span class="session-name">{refName(x.p)}</span><OwnerMark of={x.s.owner} />
            </button>
          ))}
          {!rows.length && <span class="muted small">No session is called that.</span>}
          {!words.length && <button type="button" aria-current={!p?.session} onClick={() => pick({ target: '', namespace: '', agent: '', session: '' })}>None: I say which one each time</button>}
        </div>
      )}
    </div>
  )
}
