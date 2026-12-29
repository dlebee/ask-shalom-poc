// The 3D view: who is doing what right now. It reads the last step of the sessions at work, while it is open.
import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import type { AgentView, PaneRef, SessionView } from '../api'
import { agentColor } from '../agentColor'
import { type Doing, doing } from '../doing'
import { type Bot, Space } from '../space'
import { HOME, byWorkspace, madeFrom, shownState } from '../workspaces'
import { useConversation } from './Chat'
import { Avatar } from './common'

const WATCHED = 12

type One = { key: string; pane: PaneRef; s: SessionView; doing: Doing; forks: One[]; more: number }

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

// agents have only the sessions that the menu shows too.
export default function SpaceView({ agents, filter, picked, onOpen, onMenu }: {
  agents: AgentView[]; filter: string; picked: PaneRef | null; onOpen: (p: PaneRef) => void; onMenu: (e: MouseEvent, p: PaneRef, s: SessionView) => void
}) {
  const host = useRef<HTMLDivElement>(null)
  const space = useRef<Space | null>(null)
  const labels = useRef(new Map<string, HTMLElement>())
  const [steps, setSteps] = useState<Record<string, Doing>>({})
  const [error, setError] = useState('')
  const down = useRef({ x: 0, y: 0 })

  const [open, setOpen] = useState<Record<string, boolean>>({}) // robots that show the forks of forks too
  const turn = (key: string) => setOpen((o) => ({ ...o, [key]: !o[key] }))
  const areas = agents.map((a) => {
    const key = `${a.target}/${a.namespace}/${a.name}`
    // The first layer of forks always shows, what is under those once it is clicked.
    const one = (s: SessionView, deep = 0, up: string[] = []): One => {
      const k = `${key}/${s.name}`, forks = up.includes(s.name) ? [] : madeFrom(a, s), shows = deep === 0 || open[k]
      return { key: k, s, pane: { target: a.target, namespace: a.namespace, agent: a.name, session: s.name }, doing: (shownState(s) === 'running' && steps[k]) || calm(s), forks: shows ? forks.map((f) => one(f, deep + 1, [...up, s.name])) : [], more: deep === 0 ? 0 : forks.length }
    }
    // In the order of names, so that nobody jumps around while you look.
    const folders = byWorkspace(a).filter((g) => g.sessions.length > 0).sort((x, y) => x.name.localeCompare(y.name))
      .map((g) => ({ key: `${key}//${g.name}`, name: g.name === HOME ? '' : g.name, ones: g.sessions.map((s) => one(s)).sort((x, y) => x.s.name.localeCompare(y.s.name)) }))
    return { key, a, folders }
  }).filter((x) => x.folders.length > 0)
  const flat = (o: One): One[] => [o, ...o.forks.flatMap(flat)]
  const all = areas.flatMap((x) => x.folders.flatMap((f) => f.ones.flatMap(flat)))
  const small = new Set(all.flatMap((o) => o.forks.map((f) => f.key)))
  const running = all.filter((x) => shownState(x.s) === 'running').slice(0, WATCHED)
  const bot = (o: One): Bot => ({ key: o.key, kind: o.doing.kind, forks: o.forks.map(bot) })

  useEffect(() => {
    try {
      space.current = new Space(host.current!, (key, x, y, far, room) => {
        const l = labels.current.get(key)
        if (!l) return
        l.style.display = far === Infinity ? 'none' : ''
        l.style.transform = `translate(-50%, 0) translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`
        l.classList.toggle('tight', room < 74)
        l.style.setProperty('--room', `${Math.max(48, Math.min(260, room)).toFixed(0)}px`)
        l.style.zIndex = String(Math.max(1, 1000 - Math.round(far * 8)))
      })
    } catch { setError('This computer can’t show 3D here.') }
    return () => { space.current?.end(); space.current = null }
  }, [])
  useEffect(() => {
    space.current?.show(areas.map((x) => ({ key: x.key, color: agentColor(x.a), folders: x.folders.map((f) => ({ key: f.key, bots: f.ones.map(bot) })) })))
  })

  const label = useCallback((key: string) => (el: HTMLElement | null) => { if (el) labels.current.set(key, el); else labels.current.delete(key) }, [])
  const under = (e: MouseEvent) => { const k = space.current?.at(e.clientX, e.clientY); return k ? all.find((x) => x.key === k) : undefined }

  return (
    <section class="space" aria-label="3D view">
      {running.map((x) => <Watch key={x.key} pane={x.pane} onStep={(d) => setSteps((s) => ({ ...s, [x.key]: d }))} />)}
      <div class="space-host" ref={host}
        onPointerDown={(e) => { down.current = { x: e.clientX, y: e.clientY } }}
        onClick={(e) => {
          if (e.target !== host.current?.querySelector('canvas') || Math.hypot(e.clientX - down.current.x, e.clientY - down.current.y) > 4) return // turned, not clicked
          const s = under(e)
          if (s?.more) turn(s.key)
          else if (s) onOpen(s.pane)
        }}
        onContextMenu={(e) => { if (!(e.target instanceof HTMLCanvasElement)) return; e.preventDefault(); const s = under(e); if (s) onMenu(e, s.pane, s.s) }}>
        <div class="space-labels">
          {areas.flatMap((x) => [
            <div key={x.key} class="area-name" ref={label(x.key)}><Avatar of={x.a} small /> {x.a.name}</div>,
            ...x.folders.map((f) => <div key={f.key} class="folder-name" ref={label(f.key)}>{f.name}</div>),
          ])}
          {all.map((x) => (
            <div key={x.key} class="bot-label" ref={label(x.key)}>
            <button aria-current={!!picked && picked.session === x.pane.session && picked.agent === x.pane.agent && picked.namespace === x.pane.namespace && picked.target === x.pane.target} class={`bot-name kind-${x.doing.kind}${small.has(x.key) ? ' fork' : ''}`} title={`${x.s.name}\n${x.doing.text}`} onClick={() => onOpen(x.pane)} onContextMenu={(e) => { e.preventDefault(); onMenu(e, x.pane, x.s) }}>
              <b>{x.s.name}</b><span>{x.doing.text}</span>
            </button>
            {x.more > 0 && <button class="bot-more" aria-expanded={!!open[x.key]} title={open[x.key] ? 'Hide what was forked from it' : 'Show what was forked from it'} onClick={() => turn(x.key)}>{open[x.key] ? '−' : `+${x.more}`}</button>}
            </div>
          ))}
        </div>
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {!all.length && <p class="note space-empty">{filter ? `Nothing was used in ${filter}. Turn off “Active only” in the menu to see all.` : 'No sessions yet.'}</p>}
      <div class="space-foot"><span class="muted small">Drag to turn, scroll to zoom, click a robot to talk to it{filter && ` · Only ${filter}`}</span><button class="btn btn-outline btn-sm" onClick={() => space.current?.reset()}>Show all</button></div>
    </section>
  )
}
