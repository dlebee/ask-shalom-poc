// The menu on a session, and archiving: in Claude Desktop too for its sessions, for others in this app only.
import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AgentView, PaneRef, SessionView } from '../api'
import { forksOf, isComputer } from '../workspaces'
import { DotsIcon } from '../icons'
import { OwnerMark } from './Owner'
import { SessionModelPicker } from './Models'
import { errText, Scrim } from './common'
import { takeGiven } from './Pictures'

export type OpenMenu = (e: MouseEvent, p: PaneRef, s: SessionView, snooze?: boolean) => void
export type SetDone = (p: PaneRef, s: SessionView, done: boolean) => void
export type Hand = (p: PaneRef, s: SessionView) => void

// HandButton takes a session over from Claude Desktop, or gives it back.
export function HandButton({ p, s, hand }: { p: PaneRef; s: SessionView; hand: Hand }) {
  if (!s.handover) return null
  const here = s.handover === 'here', busy = s.state === 'running' || s.state === 'needs-you'
  return <button class="btn btn-outline btn-sm" disabled={busy} title={busy ? 'It is still at work' : s.owner === 'terminal' ? 'Go on with it here. Claude ends in its terminal window; nothing that was said is lost' : here ? 'Ask Shalom has it. Give it back to go on in Claude' : 'Go on with it here. Claude asks you first'} onClick={() => hand(p, s)}>{here ? 'Give back to Claude' : 'Take over'}</button>
}

export const canBeDone = (s: SessionView) => !s.done && s.state !== 'running' && s.state !== 'needs-you'

// MoreButton opens the menu of a session, as a right-click does.
export function MoreButton({ p, s, onMenu }: { p: PaneRef; s: SessionView; onMenu: OpenMenu }) {
  return <button class="more-btn" aria-haspopup="menu" aria-label={`What to do with ${s.name}`} title="What you can do with it" onClick={(e) => { e.stopPropagation(); onMenu(e, p, s) }}><DotsIcon /></button>
}

const canReach = (s: SessionView) => !s.archived && !!s.remote && (!s.owner || s.owner === 'shalom')

// ReachButton connects a session to those on the user's other computers, or ends that.
export function ReachButton({ p, s, reach }: { p: PaneRef; s: SessionView; reach: Hand }) {
  if (!canReach(s)) return null
  const on = s.remote === 'on'
  return <button class="btn btn-outline btn-sm" aria-pressed={on} title={s.remoteWhy ? `It couldn't connect: ${s.remoteWhy}` : on ? 'It can write to your Claude sessions on other computers, and they to it. Click to stop that' : 'Let it write to your Claude sessions on other computers'} onClick={() => reach(p, s)}>Other computers{s.remoteWhy ? ' !' : ''}</button>
}

// Until when a session can be put off, from now.
export function snoozes(now = new Date()): { label: string; at: number }[] {
  const later = (label: string, minutes: number) => ({ label, at: now.getTime() + minutes * 60_000 })
  const morning = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 9)
  return [later('5 minutes', 5), later('15 minutes', 15), later('1 hour', 60), later('3 hours', 180), { label: 'Until tomorrow, 9:00', at: morning.getTime() }]
}

export function clock(ms: number): string {
  const d = new Date(ms), time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? time : `${d.toLocaleDateString([], { weekday: 'long' })}, ${time}`
}

type Says = { text: string; bad?: boolean; passing?: boolean; undo?: () => void }

export function useArchive(agents: AgentView[], onOpen: (p: PaneRef) => void, onGone: (p: PaneRef) => void): { openMenu: OpenMenu; openModel: Hand; reach: Hand; setDone: SetDone; hand: Hand; bringBack: (p: PaneRef, id: string, name: string) => void; ui: ComponentChildren } {
  const [menu, setMenu] = useState<{ x: number; y: number; p: PaneRef; s: SessionView; snooze?: boolean } | null>(null)
  const [asking, setAsking] = useState<{ p: PaneRef; s: SessionView; more: string[] } | null>(null)
  const [says, setSays] = useState<Says | null>(null)
  const [naming, setNaming] = useState<{ p: PaneRef; s: SessionView; to: string } | null>(null)
  const [reaching, setReach] = useState<{ p: PaneRef; s: SessionView } | null>(null)
  const [model, setModel] = useState<{ p: PaneRef; s: SessionView } | null>(null)
  const first = useRef<HTMLButtonElement>(null)
  useEffect(() => takeGiven((text) => setSays({ text, bad: true })), [])

  useEffect(() => {
    if (!menu) return
    first.current?.focus()
    const close = () => setMenu(null)
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') close() }
    addEventListener('pointerdown', close)
    addEventListener('keydown', key)
    addEventListener('blur', close)
    return () => { removeEventListener('pointerdown', close); removeEventListener('keydown', key); removeEventListener('blur', close) }
  }, [menu])
  useEffect(() => {
    if (!says || (!says.undo && !says.bad && !says.passing)) return
    const t = setTimeout(() => setSays(null), says.bad ? 20000 : 10000)
    return () => clearTimeout(t)
  }, [says])

  const bringBack = async (p: PaneRef, id: string, name: string) => {
    setSays({ text: `Bringing back ${name}…` })
    try { await Backend.Unarchive(p, id); setSays(null) } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const archive = async (p: PaneRef, s: SessionView) => {
    setAsking(null)
    setSays({ text: `Archiving ${s.name}… Claude may ask you first.` })
    try {
      const id = await Backend.Archive(p)
      onGone(p)
      setSays({ text: id ? `${s.name} is archived, in Claude too.` : `${s.name} is archived in Ask Shalom.`, undo: () => bringBack(p, id, s.name) })
    } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const setDone: SetDone = async (p, s, done) => {
    try {
      await Backend.SetDone(p, done)
      setSays(done ? { text: `Done with ${s.name} for now. It comes back when something happens in it.`, undo: () => setDone(p, s, false) } : null)
    } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const snooze = async (p: PaneRef, s: SessionView, until: number) => {
    try {
      await Backend.Snooze(p, until)
      setSays(until ? { text: `${s.name} is snoozed until ${clock(until)}.`, undo: () => snooze(p, s, 0) } : null)
    } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const hand: Hand = async (p, s) => {
    const back = s.handover === 'here'
    setSays({ text: back ? `Giving ${s.name} back…` : s.owner === 'terminal' ? `Taking ${s.name} over…` : `Say yes in Claude, and ${s.name} goes on here.` })
    try {
      await (back ? Backend.GiveBack(p) : Backend.TakeOver(p))
      setSays({ text: back ? `${s.name} is Claude's again. What was said here is in it.` : s.owner === 'terminal' ? `${s.name} is with you here now. It has ended in the terminal.` : `${s.name} is with you here now. It stays in Claude's list.`, passing: true })
    } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const setRemote = async (p: PaneRef, s: SessionView, on: boolean) => {
    setReach(null)
    setSays({ text: on ? `Connecting ${s.name}…` : `Disconnecting ${s.name}…` })
    try {
      await Backend.SetSessionRemote(p, on)
      setSays({ text: !on ? `${s.name} is on this Mac only again.` : s.state === 'running' ? `${s.name} is connected.` : `${s.name} connects with your next message to it.`, passing: true })
    } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  const reach: Hand = (p, s) => { if (s.remote === 'on') void setRemote(p, s, false); else setReach({ p, s }) }
  const rename = async () => {
    const { p, s, to } = naming!
    setNaming(null)
    if (!to.trim() || to.trim() === s.name) return
    setSays({ text: `Renaming ${s.name}… Claude may ask you first.` })
    try { const q = await Backend.Rename(p, to.trim()); setSays({ text: `It is called ${q.session} now, in its own program too.`, passing: true }) } catch (e) { setSays({ text: errText(e), bad: true }) }
  }
  // What else goes with it in Claude is said before, not after.
  const choose = (p: PaneRef, s: SessionView) => {
    setMenu(null)
    const a = agents.find((x) => x.target === p.target && x.namespace === p.namespace && x.name === p.agent)
    const more: string[] = []
    if (a && isComputer(a)) {
      if (s.worktree) more.push('It works in a git worktree, which Claude cleans up. Files that git ignores there, such as .env or results, can be deleted for good.')
      if (forksOf(a, s).length) more.push('Finished sessions that were started from it can be archived with it.')
    }
    if (more.length) setAsking({ p, s, more })
    else archive(p, s)
  }
  const busy = menu && (menu.s.state === 'running' || menu.s.state === 'needs-you')
  return {
    openMenu: (e, p, s, snooze) => { e.preventDefault(); setMenu({ x: Math.min(e.clientX, innerWidth - 230), y: Math.min(e.clientY, innerHeight - (s.owner ? 350 : 285)), p, s, snooze }) },
    openModel: (p, s) => setModel({ p, s }),
    bringBack, setDone, hand, reach,
    ui: <>
      {menu && (
        <div class="context-menu" role="menu" aria-label={menu.s.name} style={{ left: `${menu.x}px`, top: `${menu.y}px` }} onPointerDown={(e) => e.stopPropagation()}>
          {menu.snooze ? <>
            <div class="menu-owner">Snooze {menu.s.name}</div>
            {snoozes().map((x, i) => <button key={x.label} role="menuitem" ref={i === 0 ? first : undefined} onClick={() => { void snooze(menu.p, menu.s, x.at); setMenu(null) }}>{x.label}</button>)}
          </> : <>
          {menu.s.owner && <div class="menu-owner"><OwnerMark of={menu.s.owner} words /></div>}
          <button role="menuitem" ref={first} onClick={() => { onOpen(menu.p); setMenu(null) }}>Open</button>
          {!menu.s.archived && <button role="menuitem" title="Shalom means this one when you don't name another" onClick={() => { void Backend.SetCurrent(menu.p); setMenu(null) }}>Talk to Shalom about it</button>}
          {!menu.s.archived && menu.p.target === 'this-mac' && <button role="menuitem" onClick={() => { setNaming({ p: menu.p, s: menu.s, to: menu.s.name }); setMenu(null) }}>Rename…</button>}
          {!menu.s.archived && menu.s.model && <button role="menuitem" onClick={() => { setModel({ p: menu.p, s: menu.s }); setMenu(null) }}>Model and effort…</button>}
          {canReach(menu.s) && <button role="menuitem" title={menu.s.remoteWhy ? `It couldn't connect: ${menu.s.remoteWhy}` : undefined}
            onClick={() => { reach(menu.p, menu.s); setMenu(null) }}>{menu.s.remote === 'on' ? 'Stop reaching other computers' : 'Reach my other computers…'}</button>}
          {!menu.s.archived && <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : 'It comes back when something happens in it'} onClick={() => { setDone(menu.p, menu.s, !menu.s.done); setMenu(null) }}>{menu.s.done ? 'Active again' : 'Done for now'}</button>}
          {!menu.s.archived && (menu.s.snoozed
            ? <button role="menuitem" onClick={() => { void snooze(menu.p, menu.s, 0); setMenu(null) }}>Wake it now</button>
            : <button role="menuitem" title="Out of sight until then, and Shalom tells you when it's back" onClick={() => setMenu({ ...menu, snooze: true })}>Snooze…</button>)}
          {!menu.s.archived && menu.s.handover && <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : undefined} onClick={() => { hand(menu.p, menu.s); setMenu(null) }}>{menu.s.handover === 'here' ? 'Give back to Claude' : menu.s.owner === 'terminal' ? 'Take over from the terminal' : 'Take over from Claude'}</button>}
          {!menu.s.archived && menu.s.owner === 'desktop' && !menu.s.handover && <button role="menuitem" disabled title="It runs with an older version of the extension. Update it in Settings, then quit Claude and open it again">Take over from Claude</button>}
          {menu.s.archived
            ? <button role="menuitem" onClick={() => { bringBack(menu.p, '', menu.s.name); setMenu(null) }}>Bring back</button>
            : <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : undefined} onClick={() => choose(menu.p, menu.s)}>Archive</button>}
          </>}
        </div>
      )}
      {model && <SessionModelPicker pane={model.p} model={model.s.model} context={model.s.context} s={model.p.target === 'this-mac' ? model.s : undefined} hand={hand} onClose={() => setModel(null)} />}
      {naming && (
        <Scrim onClose={() => setNaming(null)}>
          <form class="dialog archive-ask" aria-label={`Rename ${naming.s.name}`} onClick={(e) => e.stopPropagation()} onKeyDown={(e) => { if (e.key === 'Escape') setNaming(null) }} onSubmit={(e) => { e.preventDefault(); void rename() }}>
            <b>Rename the session</b>
            <input class="input" aria-label="Its new name" maxLength={120} value={naming.to} ref={(i) => { if (i && !i.dataset.on) { i.dataset.on = '1'; i.focus(); i.select() } }} onInput={(e) => setNaming({ ...naming, to: e.currentTarget.value })} />
            <span class="small">It gets this name in its own program too.</span>
            <span class="ask-actions">
              <button class="btn btn-hi" disabled={!naming.to.trim()}>Rename</button>
              <button type="button" class="btn btn-outline" onClick={() => setNaming(null)}>Cancel</button>
            </span>
          </form>
        </Scrim>
      )}
      {reaching && (
        <Scrim onClose={() => setReach(null)}>
          <div class="dialog archive-ask" role="dialog" aria-modal="true" aria-label={`Connect ${reaching.s.name} to your other computers`} onClick={(e) => e.stopPropagation()}>
            <b>Let “{reaching.s.name}” reach your other computers?</b>
            <span class="small">It can then find your Claude sessions there, write to them and get their answers. This turns on Claude's Remote Control for this session only.</span>
            <span class="small">It works both ways, through Anthropic's servers: you can also open this session, and tell it what to do, at claude.ai and in the Claude app, wherever you are signed in.</span>
            <span class="small">The session on the other computer needs it too: write /remote-control there.</span>
            <span class="ask-actions">
              <button class="btn btn-hi" onClick={() => setRemote(reaching.p, reaching.s, true)}>Connect it</button>
              <button class="btn btn-outline" onClick={() => setReach(null)}>Cancel</button>
            </span>
          </div>
        </Scrim>
      )}
      {asking && (
        <Scrim onClose={() => setAsking(null)}>
          <div class="dialog archive-ask" role="dialog" aria-modal="true" aria-label={`Archive ${asking.s.name}?`} onClick={(e) => e.stopPropagation()}>
            <b>Archive “{asking.s.name}” in Claude too?</b>
            {asking.more.map((m) => <span key={m} class="small">{m}</span>)}
            <span class="ask-actions">
              <button class="btn btn-hi" onClick={() => archive(asking.p, asking.s)}>Archive</button>
              <button class="btn btn-outline" onClick={() => setAsking(null)}>Cancel</button>
            </span>
          </div>
        </Scrim>
      )}
      {says && (
        <div class="toast" role={says.bad ? 'alert' : 'status'}>
          <span class={says.bad ? 'err' : ''}>{says.text}</span>
          {says.undo && <button class="btn btn-outline btn-sm" onClick={says.undo}>Undo</button>}
          {(says.undo || says.bad) && <button class="icon-btn" aria-label="Close" onClick={() => setSays(null)}>×</button>}
        </div>
      )}
    </>,
  }
}
