// The 3D view: who is doing what right now. It reads the last step of the sessions at work, while it is open.
import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import type { AgentView, PaneRef, SessionView } from '../api'
import { agentColor } from '../agentColor'
import { type Doing, doing } from '../doing'
import { type Desk, type Island, Space } from '../space'
import { shownState } from '../workspaces'
import { useConversation } from './Chat'
import { Avatar } from './common'

const MOST = 9 // desks of one agent
const WATCHED = 12
const LATELY = 24 * 3600_000

type Seat = { key: string; pane: PaneRef; s: SessionView; doing: Doing }

// Watch says what one session does, each time that changes.
function Watch({ pane, onStep }: { pane: PaneRef; onStep: (d: Doing) => void }) {
  const talk = useConversation(pane, 2500)
  const last = talk?.messages?.[talk.messages.length - 1]
  const step = last?.role === 'tool' ? last.text : ''
  const note = talk?.note ?? '' // the agent's own words for it
  const role = last?.role ?? ''
  useEffect(() => {
    if (!talk) return
    const d = step ? doing(step) : { kind: 'think' as const, text: role === 'you' ? 'Reading your message' : 'Thinking' }
    onStep(note ? { ...d, text: note } : d)
  }, [step, note, role, !talk])
  return null
}

const calm = (s: SessionView): Doing => {
  switch (shownState(s)) {
    case 'needs-you': return { kind: 'wait', text: s.waiting || s.ask || 'Needs you' }
    case 'failed': return { kind: 'failed', text: 'Failed' }
    case 'asleep': return { kind: 'asleep', text: 'Asleep' }
    case 'running': return { kind: 'think', text: 'Working' }
  }
  return { kind: 'idle', text: 'Ready' }
}
const rank = (s: SessionView) => ({ 'needs-you': 0, running: 1, failed: 2 })[shownState(s)] ?? 3

export default function SpaceView({ agents, onOpen, onMenu }: {
  agents: AgentView[]; onOpen: (p: PaneRef) => void; onMenu: (e: MouseEvent, p: PaneRef, s: SessionView) => void
}) {
  const host = useRef<HTMLDivElement>(null)
  const space = useRef<Space | null>(null)
  const labels = useRef(new Map<string, HTMLElement>())
  const [steps, setSteps] = useState<Record<string, Doing>>({})
  const [error, setError] = useState('')
  const down = useRef({ x: 0, y: 0 })

  const all = agents.map((a) => {
    const key = `${a.target}/${a.namespace}/${a.name}`
    const now = Date.now()
    const seats = (a.sessions ?? []).filter((s) => rank(s) < 3 || now - s.active < LATELY)
      .sort((x, y) => rank(x) - rank(y) || (rank(x) === 3 ? y.active - x.active : x.name.localeCompare(y.name))).slice(0, MOST)
      .map((s): Seat => {
        const k = `${key}/${s.name}`
        return { key: k, s, pane: { target: a.target, namespace: a.namespace, agent: a.name, session: s.name }, doing: (shownState(s) === 'running' && steps[k]) || calm(s) }
      })
    return { key, a, seats, more: (a.sessions?.length ?? 0) - seats.length }
  })
  const running = all.flatMap((x) => x.seats).filter((x) => shownState(x.s) === 'running').slice(0, WATCHED)

  useEffect(() => {
    try {
      space.current = new Space(host.current!, (key, x, y, far, room) => {
        const l = labels.current.get(key)
        if (!l) return
        l.style.display = far === Infinity ? 'none' : ''
        l.style.transform = `translate(-50%, 0) translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`
        if (l.tagName === 'BUTTON') l.style.setProperty('--room', `${Math.max(56, Math.min(240, room)).toFixed(0)}px`)
        l.style.zIndex = String(Math.max(1, 1000 - Math.round(far * 8)))
      })
    } catch { setError('This computer can’t show 3D here.') }
    return () => { space.current?.end(); space.current = null }
  }, [])
  useEffect(() => {
    space.current?.show(all.map((x): Island => ({ key: x.key, color: agentColor(x.a), desks: x.seats.map((s): Desk => ({ key: s.key, kind: s.doing.kind })) })))
  })

  const label = useCallback((key: string) => (el: HTMLElement | null) => { if (el) labels.current.set(key, el); else labels.current.delete(key) }, [])
  const seatAt = (e: MouseEvent) => { const k = space.current?.at(e.clientX, e.clientY); return k ? all.flatMap((x) => x.seats).find((s) => s.key === k) : undefined }

  return (
    <section class="space" aria-label="3D view">
      {running.map((x) => <Watch key={x.key} pane={x.pane} onStep={(d) => setSteps((s) => ({ ...s, [x.key]: d }))} />)}
      <div class="space-host" ref={host}
        onPointerDown={(e) => { down.current = { x: e.clientX, y: e.clientY } }}
        onClick={(e) => {
          if (e.target !== host.current?.querySelector('canvas') || Math.hypot(e.clientX - down.current.x, e.clientY - down.current.y) > 4) return // turned, not clicked
          const s = seatAt(e)
          if (s) onOpen(s.pane)
        }}
        onContextMenu={(e) => { if (!(e.target instanceof HTMLCanvasElement)) return; e.preventDefault(); const s = seatAt(e); if (s) onMenu(e, s.pane, s.s) }}>
        <div class="space-labels">
          {all.map((x) => (
            <div key={x.key} class="island-name" ref={label(x.key)}><Avatar of={x.a} small /> {x.a.name}{x.more > 0 && <span class="muted"> · {x.more} more in the menu</span>}</div>
          ))}
          {all.flatMap((x) => x.seats).map((x) => (
            <button key={x.key} ref={label(x.key)} class={`desk-name kind-${x.doing.kind}`} title={`${x.s.name}\n${x.doing.text}`} onClick={() => onOpen(x.pane)} onContextMenu={(e) => { e.preventDefault(); onMenu(e, x.pane, x.s) }}>
              <b>{x.s.name}</b><span>{x.doing.text}</span>
            </button>
          ))}
        </div>
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {!agents.length && <p class="note space-empty">No agents yet.</p>}
      <div class="space-foot"><span class="muted small">Drag to turn, scroll to zoom, click a desk to open it</span><button class="btn btn-outline btn-sm" onClick={() => space.current?.reset()}>Show all</button></div>
    </section>
  )
}
