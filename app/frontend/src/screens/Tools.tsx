// The tools beside a session of this computer, as tabs: its files, terminals in its folder, web pages and simulators.
import type { ComponentChildren } from 'preact'
import { Suspense, lazy } from 'preact/compat'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { PaneRef, Renamed } from '../api'
import { DeviceIcon, FolderIcon, GlobeIcon, TerminalIcon } from '../icons'
import { errText } from './common'
import { FilesTool } from './FileTree'
import { DeviceTool } from './DeviceTool'
import { PageTool } from './PageTool'

const RunTerm = lazy(() => import('./RunTerm'))

type Kind = 'files' | 'term' | 'page' | 'device'
type Tab = { id: string; kind: Kind; name: string }
type State = { device?: string; open: boolean; tabs: Tab[]; at: string; file: string; tree: boolean; dirs: string[] }

// What is open beside each session. It stays while the app is open, also when its window loads anew.
const store = 'tools'
const none: State = { open: false, tabs: [], at: '', file: '', tree: true, dirs: [] }
const all = new Map<string, State>((() => { try { return Object.entries(JSON.parse(sessionStorage.getItem(store) ?? '{}')) as [string, State][] } catch { return [] } })())
const heard = new Set<() => void>()
const put = (key: string, s: State) => {
  all.set(key, s)
  sessionStorage.setItem(store, JSON.stringify(Object.fromEntries(all)))
  heard.forEach((f) => f())
}
const keyOf = (p: PaneRef) => `${p.target}/${p.namespace}/${p.agent}/${p.session}`

on<Renamed>(EV.Renamed, ({ from, to }) => { // it is the same session
  const had = all.get(keyOf(from))
  if (!had) return
  all.delete(keyOf(from))
  put(keyOf(to), had)
})

const files: Tab = { id: 'files', kind: 'files', name: 'Files' }, devices: Tab = { id: 'device', kind: 'device', name: 'Simulator' }

export type ToolsOf = ReturnType<typeof useTools>

export function useTools(pane: PaneRef) {
  const key = keyOf(pane)
  const [, again] = useState(0)
  useEffect(() => {
    const f = () => again((n) => n + 1)
    heard.add(f)
    return () => { heard.delete(f) }
  }, [])
  const now = () => all.get(key) ?? none
  const set = (s: Partial<State>) => put(key, { ...now(), ...s })
  const add = (t: Tab) => { const s = now(); set({ open: true, at: t.id, tabs: s.tabs.some((x) => x.id === t.id) ? s.tabs : [...s.tabs, t] }) }
  return {
    ...now(), set, add,
    turn: () => { const s = now(); s.open || s.tabs.length ? set({ open: !s.open }) : add(files) },
    // From the conversation it is the file you want, not the list.
    show: (path: string) => { if (!now().tabs.some((t) => t.kind === 'files')) set({ tree: false }); set({ file: path }); if (path) add(files) },
    name: (id: string, name: string) => set({ tabs: now().tabs.map((t) => (t.id === id ? { ...t, name } : t)) }),
    drop: (id: string) => {
      const s = now(), i = s.tabs.findIndex((t) => t.id === id), tabs = s.tabs.filter((t) => t.id !== id)
      if (i >= 0) set({ tabs, open: s.open && tabs.length > 0, at: s.at === id ? (tabs[Math.min(i, tabs.length - 1)]?.id ?? '') : s.at, ...(id === 'files' ? { file: '', tree: true } : {}) })
    },
  }
}

const icons: Record<Kind, () => ComponentChildren> = { files: FolderIcon, term: TerminalIcon, page: GlobeIcon, device: DeviceIcon }

export function Tools({ pane, of }: { pane: PaneRef; of: ToolsOf }) {
  const box = useRef<HTMLDivElement>(null)
  const [error, setError] = useState('')
  const [asks, setAsks] = useState('') // the terminal that is still at work, when you close it
  const [fresh, setFresh] = useState('') // opened just now: you can type at once
  const at = of.tabs.find((t) => t.id === of.at) ?? of.tabs[0]
  const attempt = async (f: () => Promise<unknown>) => { setError(''); try { await f() } catch (e) { setError(errText(e)) } }
  const pick = (id: string) => { setAsks(''); setFresh(''); of.set({ at: id }) }
  const name = (kind: Kind, word: string) => { // the first number that is free
    const taken = of.tabs.filter((t) => t.kind === kind).map((t) => t.name)
    for (let n = 1; ; n++) { const s = n === 1 ? word : `${word} ${n}`; if (!taken.includes(s)) return s }
  }
  const newTerm = () => attempt(async () => {
    const w = box.current?.clientWidth ?? 600, h = box.current?.clientHeight ?? 480
    const id = await Backend.OpenShell(pane, Math.floor((w - 24) / 7.3), Math.floor((h - 70) / 15))
    setFresh(id)
    of.add({ id, kind: 'term', name: name('term', 'Terminal') })
  })
  const newPage = () => attempt(async () => of.add({ id: await Backend.OpenPage(pane), kind: 'page', name: 'New page' }))
  const close = (t: Tab, sure = false) => attempt(async () => {
    if (t.kind === 'term') {
      if (!sure && await Backend.ShellBusy(t.id)) { of.set({ at: t.id }); setAsks(t.id); return }
      await Backend.RunStop(t.id).catch(() => {}) // it may be gone already
    }
    if (t.kind === 'page') await Backend.ClosePage(t.id)
    setAsks('')
    of.drop(t.id)
  })
  const keys = (e: KeyboardEvent) => {
    const way = e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowRight' ? 1 : 0, i = of.tabs.indexOf(at)
    if (!way || !of.tabs[i + way]) return
    e.preventDefault()
    pick(of.tabs[i + way].id)
    requestAnimationFrame(() => box.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus())
  }
  return (
    <div class="toolbox" ref={box} role="region" aria-label="Tools">
      <div class="tools-bar">
        <div class="tools-tabs" role="tablist" aria-label="Open tools" onKeyDown={keys}>
          {of.tabs.map((t) => {
            const Icon = icons[t.kind]
            return (
              <span key={t.id} class={`tools-tab${t === at ? ' on' : ''}`}>
                <button role="tab" id={`tab-${t.id}`} aria-controls={`tool-${t.id}`} aria-selected={t === at} tabIndex={t === at ? 0 : -1} title={t.name} onClick={() => pick(t.id)}><Icon /><span>{t.name}</span></button>
                <button class="tools-x" aria-label={`Close ${t.name}`} title="Close" onClick={() => close(t)}>×</button>
              </span>
            )
          })}
        </div>
        <div class="tools-new" role="group" aria-label="Open a tool">
          {!of.tabs.some((t) => t.kind === 'files') && <button class="icon-btn" aria-label="Files" title="Files of the session's folder" onClick={() => of.add(files)}><FolderIcon /></button>}
          <button class="icon-btn" aria-label="New terminal" title="New terminal in the session's folder" onClick={newTerm}><TerminalIcon /><sup aria-hidden="true">+</sup></button>
          <button class="icon-btn" aria-label="New page" title="New web page" onClick={newPage}><GlobeIcon /><sup aria-hidden="true">+</sup></button>
          {!of.tabs.some((t) => t.kind === 'device') && <button class="icon-btn" aria-label="Simulator" title="Simulator: iPhones and Androids on this Mac" onClick={() => of.add(devices)}><DeviceIcon /></button>}
        </div>
        <button class="icon-btn" aria-label="Hide the tools" title="Hide. What runs in them goes on" onClick={() => of.set({ open: false })}>×</button>
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      <div class="tools-stack">
      {of.tabs.map((t) => t.kind === 'term' ? (
        // They stay there while another tab is in sight, with what you scrolled to. Not with display: none, where xterm finds
        // no size for its letters.
        <div key={t.id} class={`tool-body${t === at ? '' : ' away'}`} id={`tool-${t.id}`} role="tabpanel" aria-labelledby={`tab-${t.id}`}>
          {asks === t.id && <div class="tools-ask" role="alert"><span>Something still runs in it.</span><button class="btn btn-outline btn-sm" onClick={() => close(t, true)}>End it and close</button><button class="btn btn-outline btn-sm" onClick={() => setAsks('')}>Keep it</button></div>}
          <Shell id={t.id} fresh={fresh === t.id} shown={t === at} onOver={() => of.drop(t.id)} />
        </div>
      ) : t === at ? (
        <div key={t.id} class="tool-body" id={`tool-${t.id}`} role="tabpanel" aria-labelledby={`tab-${t.id}`}>
          {t.kind === 'page' ? <PageTool id={t.id} onName={(name) => of.name(t.id, name)} onGone={() => of.drop(t.id)} />
            : t.kind === 'device' ? <DeviceTool id={of.device ?? ''} onPick={(device) => of.set({ device })} />
            : <FilesTool pane={pane} dirs={of.dirs} setDirs={(dirs) => of.set({ dirs })} file={of.file} tree={of.tree} onTree={() => of.set({ tree: true })} onFile={(file) => of.set(file ? { file } : { file, tree: true })} />}
        </div>
      ) : null)}
      </div>
    </div>
  )
}

// A terminal. When its shell ends, by exit, its tab goes; one that ends at once stays, with what it said.
function Shell({ id, fresh, shown, onOver }: { id: string; fresh: boolean; shown: boolean; onOver: () => void }) {
  const [began] = useState(Date.now())
  const [failed, setFailed] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { if (shown) requestAnimationFrame(() => box.current?.querySelector('textarea')?.focus()) }, [shown])
  return (
    <div class="tool-term" ref={box}>
      {failed && <p class="note" role="status">The shell ended right away.</p>}
      <Suspense fallback={null}><RunTerm id={id} fresh={fresh} fill onGone={onOver} onState={(r) => { if (r.over) fresh && r.code !== 0 && Date.now() - began < 2000 ? setFailed(true) : onOver() }} /></Suspense>
    </div>
  )
}
