// The 3D view: who is doing what right now. It reads the last step of the sessions at work, while it is open.
import { layLabels, type Label } from '../labels'
import { askLine } from '../ask'
import { useCallback, useEffect, useRef, useState } from 'preact/hooks'
import { Backend, type AgentView, type AppInfo, type PaneRef, type SessionView } from '../api'
import { agentColor } from '../agentColor'
import { type Doing, doing, doingAll } from '../doing'
import { type Bot, FLY, Space, type Area } from '../space'
import { HOME, byWorkspace, canStart, canStop, isComputer, madeFrom, shownState, folderKey } from '../workspaces'
import type { StartAt } from './Agent'
import { PlusIcon } from '../icons'
import { useConversation } from './Chat'
import { MiniPage } from './Files'
import type { Hand, OpenMenu, SetDone } from './Archive'
import { Avatar, modelName, modelWords } from './common'
import { OwnerMark, ownerWords } from './Owner'
import { LatelySlider, type useLately } from './Lately'
import { Wheel, followRobot } from './Wheel'

const WATCHED = 12

// The small card over a robot: how far it is, or the page the session put there.
const barOf = (s: SessionView) => { const d = s.doing; return shownState(s) === 'running' && d?.total ? { text: d.percent ? `${d.done ?? 0}%` : `${(d.done ?? 0).toLocaleString('en')} / ${d.total.toLocaleString('en')}`, part: ((d.done ?? 0) / d.total) * 100 } : null }
const PAGE = 0.4 // of 320 by 180

type One = { key: string; pane: PaneRef; s: SessionView; doing: Doing; forks: One[]; more: number }

// Watch says what one session does, each time that changes.
function Watch({ pane, helped, onStep }: { pane: PaneRef; helped: boolean; onStep: (d: Doing) => void }) {
  const talk = useConversation(pane, 2500)
  const last = talk?.messages?.[talk.messages.length - 1]
  const steps = talk?.steps ?? [], step = steps.length ? steps.join('\0') : last?.role === 'tool' ? last.text : ''
  const note = talk?.note ?? '' // the agent's own words for it
  const role = last?.role ?? ''
  useEffect(() => {
    if (!talk) return
    const d = steps.length ? doingAll(steps) : step ? doing(step)
      : role === 'you' ? { kind: 'think' as const, text: 'Thinking' } // about what it was told; after its own words it goes on working
        : { kind: 'work' as const, text: helped ? 'Its sub-agents are at work' : 'Working' }
    onStep(note ? { ...d, text: note } : d)
  }, [step, note, role, helped, !talk])
  return null
}

// told puts what the session wrote, or the background model found, in place of its bare last step.
const told = (d: Doing, s: SessionView): Doing => (shownState(s) === 'running' && s.doing?.text ? { ...d, text: s.doing.text } : d)

const calm = (s: SessionView): Doing => {
  switch (shownState(s)) {
    case 'needs-you': return { kind: 'wait', text: s.waiting || askLine(s.ask ?? '') || 'Needs you' }
    case 'unseen': return { kind: 'news', text: 'Finished, not seen yet' }
    case 'failed': return { kind: 'failed', text: 'Failed' }
    case 'asleep': return { kind: 'asleep', text: s.waitsOn?.length ? `Waits for ${s.waitsOn.join(', ')}` : 'Asleep' }
    case 'running': return { kind: 'work', text: 'Working' }
  }
  return { kind: 'idle', text: s.waitsOn?.length ? `Waits for ${s.waitsOn.join(', ')}` : s.helpers?.length ? 'Its sub-agents are at work' : 'Ready' }
}

// agents have only the sessions that the menu shows too.
export default function SpaceView({ onNew, info, agents, byFolder, time, picked, onOpen, onPick, onMenu, onModel, setDone }: { onNew: (at?: StartAt) => void; onModel: Hand; info: AppInfo; setDone: SetDone;
  byFolder: boolean; agents: AgentView[]; time: ReturnType<typeof useLately>; picked: PaneRef | null; onOpen: (p: PaneRef, file?: string) => void; onPick: (p: PaneRef) => void; onMenu: OpenMenu
}) {
  const host = useRef<HTMLDivElement>(null)
  const space = useRef<Space | null>(null)
  const labels = useRef(new Map<string, HTMLElement>()), cards = useRef(new Map<string, HTMLElement>()), pluses = useRef(new Map<string, HTMLElement>())
  useEffect(() => { // it is only found out while somebody looks
    const look = () => { if (!document.hidden) void Backend.Follow() }
    look()
    const t = setInterval(look, 20_000)
    return () => clearInterval(t)
  }, [])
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
      return { key: k, s, pane: { target: a.target, namespace: a.namespace, agent: a.name, session: s.name }, doing: told((shownState(s) === 'running' && steps[k]) || calm(s), s), forks: shows ? forks.map((f) => one(f, deep + 1, [...up, s.name])) : [], more: deep === 0 ? 0 : forks.length }
    }
    // In the order of names, so that nobody jumps around while you look.
    const folders = byWorkspace(a).filter((g) => g.sessions.length > 0).sort((x, y) => x.name.localeCompare(y.name))
      .map((g) => ({ key: byFolder ? folderKey(a, g) : `${key}//${g.name}`, name: g.name === HOME ? '' : g.name, work: g.name, ones: g.sessions.map((s) => one(s)).sort((x, y) => x.s.name.localeCompare(y.s.name)) }))
    return { key, a, folders }
  }).filter((x) => x.folders.length > 0)
  const flat = (o: One): One[] => [o, ...o.forks.flatMap(flat)]
  const all = areas.flatMap((x) => x.folders.flatMap((f) => f.ones.flatMap(flat)))
  const helps = all.flatMap((o) => (o.s.helpers ?? []).slice(0, FLY).map((h) => ({ key: `${o.key}#${h.id}`, task: h.task, of: o }))) // its sub-agents: they fly over it
  const owners = ['desktop', 'codex', 'terminal', 'shalom'].filter((o) => all.some((x) => x.s.owner === o))
  const now = useRef(all)
  now.current = all
  const nowHelps = useRef(helps)
  nowHelps.current = helps
  const over = useRef('') // the robot the mouse is on
  const drawn = useRef('')
  const [wheel, setWheel] = useState('') // the robot whose options are open
  const bubble = useRef<HTMLDivElement | null>(null) // what a robot says to another
  const ring = useRef<HTMLDivElement | null>(null), ringed = useRef(''), nudged = useRef({ what: '', times: 0 })
  ringed.current = wheel
  const inRing = all.find((x) => x.key === wheel)
  const pick = useRef(picked)
  pick.current = picked
  const same = (p: PaneRef) => { const q = pick.current; return !!q && q.session === p.session && q.agent === p.agent && q.namespace === p.namespace && q.target === p.target }
  const small = new Set(all.flatMap((o) => o.forks.map((f) => f.key)))
  const running = all.filter((x) => shownState(x.s) === 'running').slice(0, WATCHED)
  const bot = (o: One, color: string): Bot => ({ key: o.key, name: o.s.name, color, kind: o.doing.kind, model: modelName(o.s.model).name, forks: o.forks.map((f) => bot(f, color)), helpers: helps.filter((h) => h.of === o).map((h) => h.key) })
  // By agent, each with its folders; or the folders of all agents side by side, in their agent's color.
  const scene = (): Area[] => {
    const as = areas.map((x) => { const color = agentColor(x.a); return { key: x.key, name: x.a.name, color, folders: x.folders.map((f) => ({ key: f.key, name: f.name, bots: f.ones.map((o) => bot(o, color)) })) } })
    if (!byFolder) return as
    // A folder that several share is there once, and each has a part of its floor.
    const all = new Map<string, Area>(), size = (b: Bot): number => 1 + b.forks.reduce((n, f) => n + size(f), 0)
    for (const a of as) for (const f of a.folders) {
      const x = all.get(f.key) ?? { key: f.key, name: f.name || HOME, color: a.color, flat: true, shares: [], folders: [{ ...f, bots: [] }] }
      all.set(f.key, x)
      x.shares!.push({ color: a.color, n: f.bots.reduce((n, b) => n + size(b), 0) })
      x.folders[0].bots.push(...f.bots)
    }
    return [...all.values()].sort((x, y) => x.name.localeCompare(y.name))
  }

  useEffect(() => {
    const el = host.current!
    try {
      space.current = new Space(el, (spots, doors) => {
        for (const d of doors) {
          const b = pluses.current.get(d.key)
          if (!b) continue
          const size = Math.max(20, Math.min(34, d.size * 0.85))
          b.style.visibility = d.far === Infinity || d.wide < 70 ? 'hidden' : 'visible' // too small to hit the right one
          b.style.transform = `translate(${(d.x - size / 2 + (d.name ? Math.max(0, size - d.size) * 0.6 : 0)).toFixed(1)}px, ${(d.y - size / 2).toFixed(1)}px)`
          b.style.width = b.style.height = `${size.toFixed(1)}px`
        }
        const mid = ring.current && spots.find((p) => p.key === ringed.current)
        if (mid) {
          const off = followRobot(ring.current!, mid, el.clientWidth, el.clientHeight), what = `${ringed.current} ${ring.current!.dataset.at} ${ring.current!.dataset.size}`
          if (space.current?.still) { // it has come closer
            if (nudged.current.what !== what) nudged.current = { what, times: 0 }
            // The robot comes to its ring. The first step is a little short, or long: how far it goes depends on how deep it stands.
            if (nudged.current.times++ < 5 && Math.hypot(off.x, off.y) > 3) space.current.shift(off.x, off.y)
          }
        } else nudged.current = { what: '', times: 0 }
        if (space.current) space.current.hover = over.current
        const b = bubble.current, talks = spots.find((p) => p.say && p.far !== Infinity)
        if (b) {
          b.style.visibility = talks ? 'visible' : 'hidden'
          if (talks) {
            if (b.firstChild?.textContent !== talks.say) b.firstChild!.textContent = talks.say!
            const high = talks.body.b - talks.body.t, x = (talks.body.l + talks.body.r) / 2, w = b.offsetWidth, l = Math.max(4, Math.min(el.clientWidth - w - 4, x - w / 2))
            b.style.transform = `translate(${l.toFixed(1)}px, ${Math.max(4, talks.body.t - high * 0.12 - b.offsetHeight - 8).toFixed(1)}px)`
            b.style.setProperty('--tip', `${Math.max(14, Math.min(w - 14, x - l)).toFixed(1)}px`)
          }
        }
        const says = new Map(now.current.map((o) => [o.key, o]))
        for (const p of spots) { // the cards stand over what the robots do, and take that room from the labels
          const c = cards.current.get(p.key)
          if (!c) continue
          const tall = p.body.b - p.body.t, k = Math.max(0.45, Math.min(1, p.room / 170)), page = !!c.dataset.page
          const wide = (page ? 320 * PAGE + 6 : 112) * k, high = (page ? 180 * PAGE + (c.dataset.bar ? 30 : 6) : 34) * k, top = p.body.t - tall * (page ? 0.06 : 0.42) - high
          c.style.transform = `translate(${((p.body.l + p.body.r) / 2 - wide / 2).toFixed(1)}px, ${top.toFixed(1)}px) scale(${k.toFixed(3)})`
          c.style.zIndex = p.far === Infinity ? '0' : String(Math.max(1, 1000 - Math.round(p.far * 8)))
          c.style.visibility = p.far === Infinity || p.room < 46 ? 'hidden' : 'visible'
          if (p.far !== Infinity && p.room >= 46) p.body = { l: Math.min(p.body.l, p.x - wide / 2), r: Math.max(p.body.r, p.x + wide / 2), t: top, b: p.body.b }
        }
        const ls: Label[] = spots.map((p) => {
          const o = says.get(p.key), h = o ? undefined : nowHelps.current.find((h) => h.key === p.key)
          if (h) return { ...p, name: h.task, text: '', fork: true, more: false, sign: false, first: h.key === over.current ? 4 : 0 }
          return { ...p, name: o?.s.name ?? '', text: o && !['idle', 'asleep'].includes(o.doing.kind) ? o.doing.text : '', fork: p.body.b - p.body.t < 40, more: !!o?.more, sign: !!o?.s.owner, card: !!cards.current.get(p.key), first: !o ? 0 : o.key === over.current ? 4 : same(o.pane) ? 3 : o.doing.kind === 'wait' ? 2 : shownState(o.s) === 'running' ? 1 : 0 }
        })
        const mark = JSON.stringify(ls)
        if (mark === drawn.current) return
        drawn.current = mark
        for (const [key, at] of layLabels(ls, el.clientWidth, el.clientHeight)) {
          const l = labels.current.get(key)
          if (!l) continue
          l.className = `bot-label how-${at.how}${key === over.current ? ' over' : ''}`
          l.style.transform = `translate(${at.x.toFixed(1)}px, ${at.y.toFixed(1)}px)`
          l.style.setProperty('--room', `${at.w.toFixed(0)}px`)
          l.style.fontSize = `${(11.5 * at.size).toFixed(1)}px`
          l.style.zIndex = key === over.current ? '2000' : String(at.z)
        }
      })
    } catch { setError('This computer can’t show 3D here.') }
    return () => { space.current?.end(); space.current = null }
  }, [])
  useEffect(() => {
    space.current?.show(scene(), areas.flatMap((x) => (x.a.sessions ?? []).flatMap((s) => (s.waitsOn ?? []).map((o): [string, string] => [`${x.key}/${s.name}`, `${x.key}/${o}`]))))
  })

  // It comes closer while you choose, and goes back after.
  const near = inRing?.key ?? ''
  useEffect(() => { if (near) space.current?.lean(near); else space.current?.leave() }, [near])

  // Another grouping is another floor; the session picked in the menu is gone to.
  const grouped = useRef(byFolder)
  useEffect(() => { if (grouped.current !== byFolder) space.current?.reset(); grouped.current = byFolder }, [byFolder])
  const at = picked ? `${picked.target}/${picked.namespace}/${picked.agent}/${picked.session}` : ''
  const clicked = useRef(Space.kept() ? at : '') // here, or open since the last time: it is in sight already
  useEffect(() => {
    if (at && clicked.current !== at) { const t = setTimeout(() => space.current?.visit(at), 250); return () => clearTimeout(t) } // the side bar takes its room first
    clicked.current = ''
  }, [at])
  const choose = (x: One, file?: string) => { clicked.current = x.key; onOpen(x.pane, file) }
  // One click shows what you can do with a robot, two open its session. The first waits for the second, or the view
  // would come closer and move the robot away from under the mouse. A key press (detail 0) has no second.
  const first = useRef<{ key: string; t: ReturnType<typeof setTimeout> } | null>(null)
  useEffect(() => () => clearTimeout(first.current?.t), [])
  const press = (e: MouseEvent, x: One | undefined) => {
    const was = first.current
    clearTimeout(was?.t)
    first.current = null
    if (was && (!x || x.key === was.key)) {
      setWheel('')
      const o = all.find((o) => o.key === was.key)
      if (o) choose(o)
      return
    }
    const show = () => { first.current = null; setWheel((w) => (!x || x.key === w ? '' : x.key)); if (x) onPick(x.pane) }
    if (!x || !e.detail) show()
    else first.current = { key: x.key, t: setTimeout(show, 260) }
  }
  const [strolls, setStrolls] = useState(Space.strolls)
  const [round, setRound] = useState(() => localStorage.getItem('space.round') !== 'no')
  const keys: Record<string, Parameters<Space['step']>[0]> = {
    ArrowLeft: { x: -0.15 }, ArrowRight: { x: 0.15 }, ArrowUp: { z: -0.15 }, ArrowDown: { z: 0.15 }, '+': { nearer: 0.75 }, '=': { nearer: 0.75 }, '-': { nearer: 1.33 }, q: { turn: 0.26 }, e: { turn: -0.26 },
  }

  const label = useCallback((key: string) => (el: HTMLElement | null) => { if (el) labels.current.set(key, el); else labels.current.delete(key) }, [])
  const under = (e: MouseEvent) => { const k = space.current?.at(e.clientX, e.clientY); return k ? all.find((x) => x.key === k) ?? helps.find((x) => x.key === k)?.of : undefined }

  return (
    <section class="space" aria-label="3D view">
      {running.map((x) => <Watch key={x.key} pane={x.pane} helped={!!x.s.helpers?.length} onStep={(d) => setSteps((s) => ({ ...s, [x.key]: d }))} />)}
      <div class="space-host" ref={host} tabIndex={0}
        onKeyDown={(e) => { const k = keys[e.key]; if (!k || e.metaKey || e.ctrlKey || e.altKey) return; e.preventDefault(); space.current?.step(k) }}
        onPointerDown={(e) => { down.current = { x: e.clientX, y: e.clientY } }}
        onClick={(e) => {
          if (e.target !== host.current?.querySelector('canvas') || Math.hypot(e.clientX - down.current.x, e.clientY - down.current.y) > 4) return // turned, not clicked
          press(e, under(e))
        }}
        onPointerMove={(e) => { if (e.target instanceof HTMLCanvasElement) over.current = e.buttons ? '' : space.current?.at(e.clientX, e.clientY) ?? '' }}
        onContextMenu={(e) => { if (!(e.target instanceof HTMLCanvasElement)) return; e.preventDefault(); const s = under(e); if (s) onMenu(e, s.pane, s.s) }}>
        <div class="space-labels">
          <div class="bot-says" ref={bubble} aria-hidden="true"><span>{''}</span></div>
          {areas.filter((x) => canStart(x.a)).flatMap((x) => x.folders.filter((f) => areas.find((y) => canStart(y.a) && y.folders.some((g) => g.key === f.key)) === x).map((f) => { const what = `New session in ${f.work}${areas.length > 1 && areas.filter((y) => y.folders.some((g) => g.key === f.key)).length === 1 ? `, with ${x.a.name}` : ''}`; return (
            <button key={`new ${f.key}`} class="folder-new" aria-label={what} title={what} ref={(el) => { if (el) pluses.current.set(f.key, el); else pluses.current.delete(f.key) }}
              onClick={() => onNew({ agent: x.key, workspace: f.work })}><PlusIcon /></button>
          ) }))}
          {all.map((x) => { const bar = barOf(x.s), page = x.s.page; return (bar || page) && (
            <div key={`card ${x.key}`} class="bot-card" data-page={page ? 'yes' : undefined} data-bar={bar ? 'yes' : undefined} ref={(el) => { if (el) cards.current.set(x.key, el); else cards.current.delete(x.key) }}>
              {page && <MiniPage pane={x.pane} page={page} scale={PAGE} />}
              {bar && <div role="progressbar" aria-label={x.s.name} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(bar.part)}><b>{bar.text}</b><span><i style={{ width: `${bar.part}%` }} /></span></div>}
            </div>
          ) })}
          {all.map((x) => (
            <div key={x.key} ref={label(x.key)} onPointerEnter={() => { over.current = x.key }} onPointerLeave={() => { over.current = '' }}>
            <button aria-current={same(x.pane)} class={`bot-name${x.key === wheel ? ' hushed' : ''} kind-${x.doing.kind}${small.has(x.key) ? ' fork' : ''}`} title={[x.s.name, x.pane.agent, ownerWords(x.s.owner), modelWords(x.s.model), x.doing.text].filter(Boolean).join('\n')} onClick={(e) => press(e, x)} onContextMenu={(e) => { e.preventDefault(); onMenu(e, x.pane, x.s) }}>
              <b><OwnerMark of={x.s.owner} />{x.s.name}</b><span>{x.doing.text}</span>
            </button>
            {x.more > 0 && <button class="bot-more" aria-expanded={!!open[x.key]} title={open[x.key] ? 'Hide what was forked from it' : 'Show what was forked from it'} onClick={() => turn(x.key)}>{open[x.key] ? '−' : `+${x.more}`}</button>}
            </div>
          ))}
          {helps.map((x) => (
            <div key={x.key} ref={label(x.key)} onPointerEnter={() => { over.current = x.key }} onPointerLeave={() => { over.current = '' }}>
              <button class="bot-name helper" title={`${x.task}\nA sub-agent of ${x.of.s.name}`} onClick={(e) => press(e, x.of)} onContextMenu={(e) => { e.preventDefault(); onMenu(e, x.of.pane, x.of.s) }}><b>{x.task}</b></button>
            </div>
          ))}
        </div>
      </div>
      {inRing && <div class="space-wheel"><Wheel key={wheel} of={ring} info={info} pane={inRing.pane} own={areas.some((x) => isComputer(x.a) && wheel.startsWith(`${x.key}/`))} stops={canStop(areas.find((x) => wheel.startsWith(`${x.key}/`))?.a, inRing.s)} s={inRing.s} doing={inRing.doing.text} forks={inRing.more} forksOpen={!!open[wheel]}
        onForks={() => turn(wheel)} onOpen={(file) => choose(inRing, file)} onDone={() => setDone(inRing.pane, inRing.s, true)} onMore={(e) => onMenu(e, inRing.pane, inRing.s)} onSnooze={(e) => onMenu(e, inRing.pane, inRing.s, true)} onModel={() => onModel(inRing.pane, inRing.s)} onClose={() => setWheel('')} /></div>}
      {error && <p class="form-error" role="alert">{error}</p>}
      {!all.length && <p class="note space-empty">{time.words ? `Nothing was used in ${time.words}. Move the slider to see more.` : 'No sessions yet.'}</p>}
      <div class="space-time"><LatelySlider of={time} /></div>
      <div class="space-foot">{byFolder && areas.length > 0 && <span class="space-who">{areas.map((x) => <span key={x.key}><Avatar of={x.a} small /> {x.a.name}</span>)}</span>}{owners.length > 0 && <span class="space-who">{owners.map((o) => <OwnerMark key={o} of={o} words />)}</span>}<span class="muted small">Drag to move, scroll to zoom, right-drag to turn, click a robot for what you can do, double-click to open it</span><div class="space-tools" role="group" aria-label="Move the view">
        {([['Closer', '+', { nearer: 0.7 }], ['Further away', '−', { nearer: 1.43 }], ['Turn left', '↺', { turn: 0.4 }], ['Turn right', '↻', { turn: -0.4 }]] as const).map(([what, sign, by]) => <button key={what} class="icon-btn" aria-label={what} title={what} onClick={() => space.current?.step(by)}>{sign}</button>)}
        <button class="icon-btn" aria-label={round ? 'Square sections' : 'Round sections'} title={round ? 'Square sections' : 'Round sections'} onClick={() => { space.current?.shapes(!round); setRound(!round) }}>{round ? '▢' : '◯'}</button>
        <button class="btn btn-primary btn-sm" onClick={() => onNew()}>New session</button>
        <button class="btn btn-outline btn-sm" aria-pressed={strolls} title={strolls ? 'Everybody back to their place' : 'Let them walk about'} onClick={() => { space.current?.stroll(!strolls); setStrolls(!strolls) }}>{strolls ? 'Stop walking' : 'Let them walk'}</button>
        <button class="btn btn-outline btn-sm" onClick={() => space.current?.reset()}>Show all</button>
      </div></div>
    </section>
  )
}
