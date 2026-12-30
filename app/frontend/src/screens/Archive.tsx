// The menu on a session, and archiving: in Claude Desktop too for its sessions, for others in this app only.
import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AgentView, PaneRef, SessionView } from '../api'
import { forksOf, isComputer } from '../workspaces'
import { errText } from './common'

export type OpenMenu = (e: MouseEvent, p: PaneRef, s: SessionView) => void
export type SetDone = (p: PaneRef, s: SessionView, done: boolean) => void
export type Hand = (p: PaneRef, s: SessionView) => void

// HandButton takes a session over from Claude Desktop, or gives it back.
export function HandButton({ p, s, hand }: { p: PaneRef; s: SessionView; hand: Hand }) {
  if (!s.handover) return null
  const here = s.handover === 'here', busy = s.state === 'running' || s.state === 'needs-you'
  return <button class="btn btn-outline btn-sm" disabled={busy} title={busy ? 'It is still at work' : here ? 'Ask Shalom has it. Give it back to go on in Claude' : 'Go on with it here. Claude asks you first'} onClick={() => hand(p, s)}>{here ? 'Give back to Claude' : 'Take over'}</button>
}

export const canBeDone = (s: SessionView) => !s.done && s.state !== 'running' && s.state !== 'needs-you'

// DoneButton: you are done with it for now. It comes back by itself.
export function DoneButton({ p, s, setDone }: { p: PaneRef; s: SessionView; setDone: SetDone }) {
  if (!canBeDone(s)) return null
  return <button class="done-btn" aria-label={`Done with ${s.name} for now`} title="Done for now. It comes back when something happens in it" onClick={(e) => { e.stopPropagation(); setDone(p, s, true) }}>✓</button>
}

type Says = { text: string; bad?: boolean; passing?: boolean; undo?: () => void }

export function useArchive(agents: AgentView[], onOpen: (p: PaneRef) => void, onGone: (p: PaneRef) => void): { openMenu: OpenMenu; setDone: SetDone; hand: Hand; bringBack: (p: PaneRef, id: string, name: string) => void; ui: ComponentChildren } {
  const [menu, setMenu] = useState<{ x: number; y: number; p: PaneRef; s: SessionView } | null>(null)
  const [asking, setAsking] = useState<{ p: PaneRef; s: SessionView; more: string[] } | null>(null)
  const [says, setSays] = useState<Says | null>(null)
  const first = useRef<HTMLButtonElement>(null)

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
  const hand: Hand = async (p, s) => {
    const back = s.handover === 'here'
    setSays({ text: back ? `Giving ${s.name} back…` : `Say yes in Claude, and ${s.name} goes on here.` })
    try {
      await (back ? Backend.GiveBack(p) : Backend.TakeOver(p))
      setSays({ text: back ? `${s.name} is Claude's again. What was said here is in it.` : `${s.name} is with you here now. It stays in Claude's list.`, passing: true })
    } catch (e) { setSays({ text: errText(e), bad: true }) }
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
    openMenu: (e, p, s) => { e.preventDefault(); setMenu({ x: Math.min(e.clientX, innerWidth - 190), y: Math.min(e.clientY, innerHeight - (s.handover ? 160 : 125)), p, s }) },
    bringBack, setDone, hand,
    ui: <>
      {menu && (
        <div class="context-menu" role="menu" aria-label={menu.s.name} style={{ left: `${menu.x}px`, top: `${menu.y}px` }} onPointerDown={(e) => e.stopPropagation()}>
          <button role="menuitem" ref={first} onClick={() => { onOpen(menu.p); setMenu(null) }}>Open</button>
          {!menu.s.archived && <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : 'It comes back when something happens in it'} onClick={() => { setDone(menu.p, menu.s, !menu.s.done); setMenu(null) }}>{menu.s.done ? 'Active again' : 'Done for now'}</button>}
          {!menu.s.archived && menu.s.handover && <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : undefined} onClick={() => { hand(menu.p, menu.s); setMenu(null) }}>{menu.s.handover === 'here' ? 'Give back to Claude' : 'Take over from Claude'}</button>}
          {menu.s.archived
            ? <button role="menuitem" onClick={() => { bringBack(menu.p, '', menu.s.name); setMenu(null) }}>Bring back</button>
            : <button role="menuitem" disabled={!!busy} title={busy ? 'It is still at work' : undefined} onClick={() => choose(menu.p, menu.s)}>Archive</button>}
        </div>
      )}
      {asking && (
        <div class="scrim" onClick={() => setAsking(null)}>
          <div class="dialog archive-ask" role="dialog" aria-modal="true" aria-label={`Archive ${asking.s.name}?`} onClick={(e) => e.stopPropagation()}>
            <b>Archive “{asking.s.name}” in Claude too?</b>
            {asking.more.map((m) => <span key={m} class="small">{m}</span>)}
            <span class="ask-actions">
              <button class="btn btn-hi" onClick={() => archive(asking.p, asking.s)}>Archive</button>
              <button class="btn btn-outline" onClick={() => setAsking(null)}>Cancel</button>
            </span>
          </div>
        </div>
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
