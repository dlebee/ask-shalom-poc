import { OwnerMark, ownerWords } from './Owner'
import { Ask, askLine } from '../ask'
import type { ComponentChildren } from 'preact'
import { lazy, Suspense } from 'preact/compat'
import { useContext, useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { Settings, AgentView, SessionView, AppInfo, ChatEntry, FileAt, PaneOutput, PaneRef, Renamed } from '../api'
import { Brand, ChartIcon, CubeIcon, FolderIcon, Logo, MenuIcon, SlidersIcon, PlusIcon } from '../icons'
import { agentColor } from '../agentColor'
import { FileMenus } from './FileMenu'
import { type Folder, type Group, HOME, byWorkspace, folderKey, sessionsIn, canStart, canStop, forksOf, isComputer, needsYou, recent, shownState, workspaceOf } from '../workspaces'
import { AgentScreen, StartSession, type StartAt } from './Agent'
import { type OpenMenu, type Hand, type SetDone, MoreButton, HandButton, ReachButton, canBeDone, clock, useArchive } from './Archive'
import { Console } from './Console'
import { SessionChat, squash, useConversation } from './Chat'
import { CurrentSession } from './Current'
import { UsageGauge } from './Usage'
import { SessionNumbers, Statistics } from './Statistics'
import { SignInCard } from './SignIn'
import { Avatar, ago, agentOf, ModeBadge, Clock, PaneNote, StateText, Times, errText, modelWords, refName, stateLabel } from './common'
import { SessionAsks, SessionModel, ShalomModel } from './Models'
import { CallStrip, Composer, TalkButton, Voice } from './Composer'
import { said } from './Pictures'
import { Divider, Tiles, useSize } from './Divider'
import { LatelySlider, useLately } from './Lately'
import { letters, Peek, RAIL } from './Rail'
import { FileList, FileViewer, Files, PanePage } from './Files'
import { SpeakerButton, readSession } from './VoiceButtons'
import { Tools, useTools } from './Tools'

const SpaceView = lazy(() => import('./Space')) // three.js comes only when it is wanted

type Props = { info: AppInfo; agents: AgentView[]; onSettings: () => void; onChanged: (s: Settings) => void; onNewAgent: () => void }

const same = (a?: PaneRef | null, b?: PaneRef | null) =>
  !!a && !!b && a.target === b.target && a.namespace === b.namespace && a.agent === b.agent && a.session === b.session

// What was open, for the next start.
type Last = { space: boolean; stats: boolean; selected: PaneRef | null; beside: PaneRef | null }
const lastView = (): Last => {
  const none = { space: false, stats: false, selected: null, beside: null }
  try { return { ...none, ...JSON.parse(localStorage.getItem('last.view') ?? '{}') } } catch { return none }
}

export function MainScreen({ info, agents: everything, onSettings, onChanged, onNewAgent }: Props) {
  const [last] = useState(lastView)
  const [selected, select] = useState<PaneRef | null>(last.selected) // null = Shalom; no session = the agent's overview
  const [page, setPage] = useState(last.space ? 'space' : last.stats ? 'stats' : '') // the 3D view or the statistics, in place of that
  const space = page === 'space', stats = page === 'stats'
  const setSpace = (on: boolean) => setPage(on ? 'space' : '')
  const [beside, setBeside] = useState<PaneRef | null>(last.beside) // the session open next to the 3D view
  // The session you open yourself is the one Shalom means from then on.
  const mean = (p: PaneRef | null) => { if (p?.session) void Backend.SetCurrent(p) }
  const setSelected = (p: PaneRef | null) => { setSpace(false); select(p); mean(p) }
  const [opened, setOpened] = useState(0) // how often you opened one there: each time you can type at once
  const [withFile, setWithFile] = useState('') // a file to open with it
  const openBeside = (p: PaneRef, path = '') => { setWithFile(path); setBeside(p); mean(p); setOpened((n) => n + 1) }
  useEffect(() => localStorage.setItem('last.view', JSON.stringify({ space, stats, selected, beside })), [page, selected, beside])
  // After a start the agents come one by one. What was open waits for its own, and goes if that never comes.
  const [early, setEarly] = useState(true)
  const found = (p: PaneRef | null) => !!p && everything.some((a) => a.target === p.target && a.namespace === p.namespace && a.name === p.agent && (!p.session || a.sessions?.some((s) => s.name === p.session && !s.archived)))
  const comes = (p: PaneRef | null) => early && (same(p, last.selected) || same(p, last.beside)) && !found(p)
  useEffect(() => { const t = setTimeout(() => setEarly(false), 15_000); return () => clearTimeout(t) }, [])
  useEffect(() => {
    if (early) return
    if (same(selected, last.selected) && !found(selected)) select(null)
    if (same(beside, last.beside) && !found(beside)) setBeside(null)
  }, [early])
  // Archived sessions are nowhere but in their own list in the menu.
  const agents = everything.map((a) => ({ ...a, sessions: (a.sessions ?? []).filter((s) => !s.archived) }))
  const away = everything.flatMap((a) => (a.sessions ?? []).filter((s) => s.archived).map((s) => ({ a, s })))
  const time = useLately(), lately = time.words, busyOnly = !!lately
  // What the slider leaves, in the menu and in 3D: at work or used in the last hours, the one you have open, and the
  // parents of those. What you are done with for now goes. What waits for you since longer is in its own list.
  const stays = (a: AgentView, s: SessionView): boolean => !s.snoozed && !busyOnly || !s.snoozed && !s.done && (!!s.waitsOn?.length || !!s.unseen || Date.now() - s.active < time.hours * 3600_000 || same(space ? beside : selected, inAgent(a, s))) || forksOf(a, s).some((f) => stays(a, f))
  const { openMenu, openModel, setDone, hand, reach, bringBack, ui } = useArchive(agents, (p) => (space ? openBeside(p) : setSelected(p)), (p) => { if (same(p, selected)) select(null); if (same(p, beside)) setBeside(null) })
  const [chat, setChat] = useState<ChatEntry[]>([])
  const [focus, setFocus] = useState<PaneRef | null>(null)
  const [file, setFile] = useState<FileAt | null>(null) // the one open in the pane next to Shalom

  const merge = (entries: ChatEntry[] | null | undefined) =>
    entries && setChat((c) => {
      const byId = new Map(c.map((e) => [e.id, e]))
      entries.forEach((e) => byId.set(e.id, e))
      return [...byId.values()].sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1)))
    })

  // What Shalom was asked to open or close. A session opens next to the 3D view, or in place of the one that is open;
  // on Shalom's own screen it is the one beside the chat (focus).
  const seen = useRef({ space, stats, selected })
  seen.current = { space, stats, selected }
  const openAsked = (p: PaneRef) => { if (seen.current.space) setBeside(p); else if (seen.current.stats) setSelected(p); else if (seen.current.selected) select(p) }
  const screenAsked = (what: string) => {
    if (what === '3d_on') return setSpace(true)
    if (what === '3d_off') return setSpace(false)
    if (seen.current.stats) return setPage('')
    if (seen.current.space) { setBeside(null); setRoomy(false) } else { select(null); setFile(null) }
  }

  useEffect(() => {
    Backend.Chat().then(merge)
    Backend.Focus().then((f) => f && setFocus(f))
    const offs = [
      on<ChatEntry>(EV.Chat, (e) => merge([e])),
      on<PaneRef>(EV.Focus, setFocus),
      on<PaneRef>(EV.Open, openAsked),
      on<string>(EV.Screen, screenAsked),
      on<Renamed>(EV.Renamed, ({ from, to }) => {
        select((p) => (same(p, from) ? to : p))
        setBeside((p) => (same(p, from) ? to : p))
        setFocus((p) => (same(p, from) ? to : p))
      }),
      on<Settings>(EV.Settings, onChanged),
      on<FileAt>(EV.File, (f) => { setFile(f); setSelected(null) }),
    ]
    return () => offs.forEach((f) => f())
  }, [])

  // How the menu is grouped, and the 3D view with it.
  const [view, setView] = useState(() => localStorage.getItem('menu.view') === 'recent' ? 'recent' : 'agents')
  const show = (v: string) => { setView(v); localStorage.setItem('menu.view', v) }
  const [startIn, setStartIn] = useState<{ workspace: string } | null>(null) // asked for in the menu, for the overview's form
  const [starting, setStarting] = useState<StartAt | null>(null)
  const width = useSize('menu', 184) // px
  const rail = width.size < 120 // too small for words: a picture for each session
  const side = { ...width, size: rail ? RAIL : width.size, set: (n: number) => width.set(n < 120 ? RAIL : n) }
  const [roomy, setRoomy] = useState(false) // a file is open in it
  const talkOnly = useSize('beside', 440), talkAndFile = useSize('beside-file', Math.min(880, innerWidth * 0.58)) // px, next to the 3D view
  const talkSide = roomy ? talkAndFile : talkOnly
  const half = useSize('shalom', 50, 100) // Shalom's share of the rest, in %

  const open = selected && !selected.session
    ? agents.find((a) => a.target === selected.target && a.namespace === selected.namespace && a.name === selected.agent)
    : undefined

  return (
    <>
      <header class="topbar">
        <div class="topbar-left"><Brand /><ModeBadge mode={info.mode} /></div>
        <div class="topbar-right"><UsageGauge /><CurrentSession agents={agents} /><TalkButton info={info} /><button class="link-btn" onClick={onSettings}><SlidersIcon />Settings</button></div>
      </header>
      <CallStrip />
      <div class="main" style={{ '--side': `${side.size}px`, '--shalom': half.size, '--agent': 100 - half.size }}>
        <Sidebar rail={rail} onWiden={side.reset} view={view} show={show} lately={lately} busyOnly={busyOnly} time={time} stays={stays} agents={agents} away={away} selected={space ? beside ?? undefined : stats ? undefined : selected} inSpace={space} onSpace={() => setSpace(!space)} inStats={stats} onStats={agents.some((a) => a.counts) ? () => setPage(stats ? '' : 'stats') : undefined} onMenu={openMenu} onBack={bringBack} onNewAgent={onNewAgent} onNewSession={(at) => setStarting(at ?? {})}
          onSelect={(p) => { setStartIn(null); if (space && p?.session) openBeside(p); else setSelected(p) }} onStartIn={(p, w) => { setStartIn({ workspace: w }); setSelected(p) }} />
        <Divider label="Menu width" of={side} step={rail ? 100 : 16} at={(x, row) => x - row.left} />
        {space ? (
          <Suspense fallback={<section class="middle"><p class="note">Opening…</p></section>}><SpaceView onNew={(at) => setStarting(at ?? {})} info={info} byFolder={view === 'recent'} agents={agents.map((a) => ({ ...a, sessions: a.sessions.filter((s) => stays(a, s)) }))} time={time} picked={beside} onOpen={openBeside} onPick={mean} onMenu={openMenu} onModel={openModel} setDone={setDone} />
            {beside && !comes(beside) && <>
              <Divider label="Conversation width" of={talkSide} step={-16} at={(x, row) => row.left + row.width - x} />
              <aside class="beside" style={{ '--w': `${talkSide.size}px` }} aria-label="Conversation">
                <Direct setDone={setDone} hand={hand} reach={reach} onMenu={openMenu} key={`${beside.target}/${beside.namespace}/${beside.agent}/${beside.session}`} info={info} typing={opened} wants={withFile} pane={beside} workspace={workspaceOf(agents, beside)} agent={agents.find((a) => a.target === beside.target && a.namespace === beside.namespace && a.name === beside.agent)}
                  onAgent={() => setSelected({ ...beside, session: '' })} onFull={() => setSelected(beside)} onClose={() => { setBeside(null); setRoomy(false) }} onRight={setRoomy} />
              </aside>
            </>}
          </Suspense>
        ) : stats ? (
          <Statistics agents={agents} onOpen={setSelected} />
        ) : comes(selected) ? (
          <section class="middle"><p class="note">Opening {selected!.session || selected!.agent}…</p></section>
        ) : open ? (
          <AgentScreen key={`${open.target}/${open.namespace}/${open.name}`} info={info} agent={open} startIn={startIn} onOpen={setSelected} />
        ) : selected && !selected.session ? (
          <section class="middle"><p class="note">{selected.agent} isn't there any more.</p></section>
        ) : selected ? (
          <Direct setDone={setDone} hand={hand} reach={reach} onMenu={openMenu} info={info} workspace={workspaceOf(agents, selected)} agent={agents.find((a) => a.target === selected.target && a.namespace === selected.namespace && a.name === selected.agent)} key={`${selected.target}/${selected.namespace}/${selected.agent}/${selected.session}`} pane={selected} onAgent={() => setSelected({ ...selected, session: '' })} />
        ) : (
          <>
            <ShalomChat info={info} onChanged={onChanged} chat={chat} merge={merge} hasAgents={agents.length > 0} onNewAgent={onNewAgent} onAgent={setSelected} />
            <Divider label="Shalom and agent width" of={half} step={3} at={(x, _, from, to) => ((x - from - 24) / (to - from - 45)) * 100 /* less what is empty at their sides */} />
            <Live agents={agents} focus={focus} file={file} onFile={setFile} onOpen={setSelected} />
          </>
        )}
      </div>
      {ui}
      <FileMenus />
      {starting && <StartSession at={starting} agents={agents} onNewAgent={onNewAgent} onClose={() => setStarting(null)} onStarted={(p) => { if (space) openBeside(p); else setSelected(p) }} />}
    </>
  )
}

type Away = { a: AgentView; s: SessionView }

// selected is null for Shalom, and undefined while the 3D view is there.
function Sidebar({ rail, onWiden, view, show, lately, busyOnly, time, stays, agents, away, selected, inSpace, onSpace, inStats, onStats, onMenu, onBack, onSelect, onStartIn, onNewAgent, onNewSession }: {
  rail: boolean; onWiden: () => void; view: string; show: (v: string) => void; lately: string; busyOnly: boolean; time: ReturnType<typeof useLately>; stays: (a: AgentView, s: SessionView) => boolean; away: Away[]; inSpace: boolean; onSpace: () => void; inStats: boolean; onStats?: () => void; onMenu: OpenMenu; onBack: (p: PaneRef, id: string, name: string) => void
  agents: AgentView[]; selected: PaneRef | null | undefined; onSelect: (p: PaneRef | null) => void
  onStartIn: (p: PaneRef, workspace: string) => void; onNewAgent: () => void; onNewSession: (at?: StartAt) => void
}) {
  const [peek, setPeek] = useState('') // whose panel is there, in the small menu
  const [showAway, setShowAway] = useState(false)
  const [showSnoozed, setShowSnoozed] = useState(false)
  const asnooze = agents.flatMap((a) => (a.sessions ?? []).filter((s) => s.snoozed).map((s) => ({ a, s }))).sort((x, y) => x.s.snoozed! - y.s.snoozed!)
  const [waiting, setWaiting] = useState(false) // only those that need you
  const folders = (a: AgentView) => byWorkspace(a).map((g) => ({ ...g, sessions: g.sessions.filter((s) => stays(a, s)) })).filter((g) => !busyOnly || g.sessions.length > 0 || g.state)
  const mixed = recent(agents, stays)
  const targets = new Set(agents.map((a) => a.target))
  const need = agents.flatMap((a) => (a.sessions ?? []).filter((s) => needsYou(s) && !s.snoozed).map((s) => ({ a, s }))).sort((x, y) => y.s.active - x.s.active)
  const only = waiting && need.length > 0
  const place = (a: AgentView) => ({ target: a.target, namespace: a.namespace, agent: a.name, session: '' })
  const rowOf = (a: AgentView, s: SessionView, who?: boolean) => <SessionRow key={`${a.target}/${a.namespace}/${a.name}/${s.name}`} agent={a} s={s} who={who} selected={selected} onSelect={onSelect} onMenu={onMenu} shows={(f) => stays(a, f)} />
  const rows = (a: AgentView, g: Group) => g.sessions.map((s) => rowOf(a, s))
  const rowsIn = (f: Folder) => sessionsIn(f).map(({ a, s }) => rowOf(a, s, f.parts.length > 1))
  const many = (a: AgentView) => byWorkspace(a).length > 1 // else its folder needs no name
  const about = (g: Group) => g.state === 'failed' ? `Not cloned: ${g.message}` : g.name === HOME ? 'Sessions in no workspace' : `Workspace ${g.name}`
  const waitList = need.map(({ a, s }) => (
    <button key={`${a.target}/${a.namespace}/${a.name}/${s.name}`} class="waiting-item" aria-current={same(selected, inAgent(a, s))} onClick={() => onSelect(inAgent(a, s))} onContextMenu={(e) => onMenu(e, inAgent(a, s), s)}>
      <span class="workspace-row"><b class="session-name" title={s.name}>{s.name}</b><span class="of-agent" title={`On ${a.target}`}><Avatar of={a} small /><span>{a.name}</span></span></span>
      {(s.waiting || s.ask) && <span class="waits-for">{s.waiting || askLine(s.ask ?? '')}</span>}
    </button>
  ))
  const all = (
    <>
      <button class="shalom-item" aria-current={selected === null} onClick={() => onSelect(null)}>
        <Logo size={28} label="" />
        <b>Shalom</b>
      </button>
      <button class="space-item" aria-pressed={inSpace} title="See all your sessions at work, in 3D" onClick={onSpace}><CubeIcon />3D view</button>
      {onStats && <button class="space-item" aria-pressed={inStats} title="What your sessions used, by folder and by session" onClick={() => { setPeek(''); onStats() }}><ChartIcon />Statistics</button>}
      <button class="space-item" title="Start a session, on this Mac or in an agent" onClick={() => onNewSession()}><PlusIcon />New session</button>
      <div class="side-label">
        <div class="seg" role="group" aria-label="Order of the menu">
          <button aria-pressed={!only && view === 'agents'} title="Each agent with its folders" onClick={() => { setWaiting(false); show('agents') }}>By agent</button>
          <button aria-pressed={!only && view === 'recent'} title="The folders of all agents, last used first" onClick={() => { setWaiting(false); show('recent') }}>Recent</button>
        </div>
        <button class="icon-btn" aria-label="New agent" title="New agent" onClick={onNewAgent}>+</button>
      </div>
      {agents.length > 0 && <LatelySlider of={time} />}
      {need.length > 0 && <button class="waiting-row" aria-pressed={only} title={only ? 'Show all again' : 'Show only these'} onClick={() => setWaiting(!only)}>
        <span class="dot dot-needs-you" />{need.length} waiting for you
      </button>}
      {agents.length === 0 && <div class="side-empty">No agents yet.</div>}
      {!only && view === 'recent' && agents.length > 0 && mixed.length === 0 && <div class="side-empty">{agents.some((a) => a.sessions?.length) ? `Nothing was used in ${lately}.` : 'No sessions yet.'}</div>}
      {only ? waitList : view === 'recent' ? mixed.map((f) => (
        <div key={f.key} class="sessions in-workspace recent" role="group" aria-label={`${f.name}, ${f.parts.map((p) => p.agent.name).join(' and ')}`}>
          <div class="workspace-row">
            <FolderIcon /><span class="session-name" title={about(f.parts[0].group)}>{f.name}</span>
            <span class="of-agents">{f.parts.map(({ agent: a }) => <button key={`${a.target}/${a.namespace}/${a.name}`} class="of-agent" aria-label={a.name} title={`See all of ${a.name}'s sessions, on ${a.target}`} onClick={() => onSelect(place(a))}><Avatar of={a} small />{f.parts.length === 1 && <span>{a.name}</span>}</button>)}</span>
          </div>
          {rowsIn(f)}
        </div>
      )) : agents.map((a) => (
        <div key={`${a.target}/${a.namespace}/${a.name}`}>
          <button class="agent-row" title={`See all of ${a.name}'s sessions`} aria-current={same(selected, place(a))} onClick={() => onSelect(place(a))}>
            <Avatar of={a} />
            <span class="agent-name">
              <b>{a.name}</b>
              <span>{a.programLabel}{targets.size > 1 ? ` · ${a.target}` : ''}{a.phase !== 'Ready' ? ` · ${a.phase === 'Pending' ? 'starting…' : a.phase.toLowerCase()}` : ''}</span>
            </span>
          </button>
          {folders(a).map((g) => (
            <div key={g.name} class={`sessions${many(a) ? ' in-workspace' : ''}`} role="group" aria-label={many(a) ? `${a.name}, ${g.name}` : a.name}>
              {many(a) && (g.name !== HOME || g.sessions.length > 0) && (
                <div class="workspace-row" title={about(g)}>
                  <FolderIcon /><span class="session-name">{g.name}</span>
                  {g.state ? <span class={g.state === 'failed' ? 'err' : 'muted'}>{g.state === 'failed' ? 'failed' : 'cloning…'}</span>
                    : canStart(a) && <button class="icon-btn" aria-label={`New session in ${g.name}`} title={`New session in ${g.name}`}
                        onClick={() => onStartIn(place(a), g.name)}>+</button>}
                </div>
              )}
              {rows(a, g)}
            </div>
          ))}
        </div>
      ))}
      {!only && asnooze.length > 0 && <Fold open={showSnoozed} onTurn={() => setShowSnoozed(!showSnoozed)}>{asnooze.length} snoozed</Fold>}
      {!only && showSnoozed && asnooze.map(({ a, s }) => (
        <div key={`${a.target}/${a.namespace}/${a.name}/${s.name}`} class="away" onContextMenu={(e) => onMenu(e, inAgent(a, s), s)}>
          <button class="snoozed" title={`${s.name}, on ${a.name}`} onClick={() => onSelect(inAgent(a, s))}><span class="session-name">{s.name}</span><span class="muted">until {clock(s.snoozed!)}</span></button>
          <button class="btn btn-outline btn-sm" onClick={() => void Backend.Snooze(inAgent(a, s), 0)}>Wake</button>
        </div>
      ))}
      {!only && away.length > 0 && <Fold open={showAway} onTurn={() => setShowAway(!showAway)}>{away.length} archived here</Fold>}
      {!only && showAway && away.map(({ a, s }) => (
        <div key={`${a.target}/${a.namespace}/${a.name}/${s.name}`} class="away" onContextMenu={(e) => onMenu(e, inAgent(a, s), s)}>
          <Avatar of={a} small /><span class="session-name" title={`${s.name}, on ${a.name}`}>{s.name}</span>
          <button class="btn btn-outline btn-sm" onClick={() => onBack(inAgent(a, s), '', s.name)}>Bring back</button>
        </div>
      ))}
    </>
  )
  if (!rail) return <nav class="sidebar" aria-label="Shalom and your agents">{all}</nav>

  const groups: Folder[] = view === 'recent' ? mixed : agents.flatMap((agent) => {
    const with_ = folders(agent).filter((g) => g.sessions.length > 0)
    return (with_.length ? with_ : [{ name: HOME, state: '', message: '', sessions: [] }]).map((group) => ({ key: `${agent.name} ${folderKey(agent, group)}`, name: group.name, parts: [{ agent, group }] }))
  })
  const at = { open: peek, setOpen: setPeek }
  // What is under a session shows on it too: a fork that needs you, or works.
  const family = (a: AgentView, s: SessionView): SessionView[] => [s, ...forksOf(a, s).flatMap((f) => family(a, f))]
  const states = ['needs-you', 'failed', 'running', 'unseen']
  const stateOf = (a: AgentView, s: SessionView) => { const l = family(a, s).map(shownState); return states.find((x) => l.includes(x)) ?? shownState(s) }
  return (
    <nav class="sidebar rail" aria-label="Shalom and your agents" onScroll={() => setPeek('')}>
      <button type="button" class="rail-btn" aria-label="Shalom" title="Shalom" aria-current={selected === null} onClick={() => onSelect(null)}><Logo size={28} label="" /></button>
      <button type="button" class="rail-btn" aria-label="3D view" title="3D view" aria-pressed={inSpace} onClick={onSpace}><CubeIcon /></button>
      {onStats && <button type="button" class="rail-btn" aria-label="Statistics" title="Statistics" aria-pressed={inStats} onClick={onStats}><ChartIcon /></button>}
      <button type="button" class="rail-btn" aria-label="New session" title="New session" onClick={() => onNewSession()}><PlusIcon /></button>
      <Peek {...at} id="all" label="The whole menu" icon={<MenuIcon />}>{all}</Peek>
      {need.length > 0 && <Peek {...at} id="need" label={`${need.length} waiting for you`} icon={<span class="rail-count">{need.length}</span>}><b class="peek-title">Waiting for you</b>{waitList}</Peek>}
      {groups.map((f) => {
        const { key, parts } = f, { agent: a, group: g } = parts[0], who = parts.map((p) => p.agent.name).join(' and ')
        const named = g.name !== HOME || parts.length > 1 || many(a), starts = parts.find((p) => canStart(p.agent)), all = sessionsIn(f)
        const panel = <>
          {named && <div class="peek-folder" title={about(g)}><FolderIcon /><b>{g.name}</b></div>}
          {parts.map(({ agent: a }) => <button key={`${a.target}/${a.namespace}/${a.name}`} class="agent-row" title={`See all of ${a.name}'s sessions`} aria-current={same(selected, place(a))} onClick={() => onSelect(place(a))}>
            <Avatar of={a} /><span class="agent-name"><b>{a.name}</b><span>{a.target}</span></span>
          </button>)}
          {starts && <button class="space-item" onClick={() => { setPeek(''); onNewSession({ agent: `${starts.agent.target}/${starts.agent.namespace}/${starts.agent.name}`, workspace: starts.group.name }) }}><PlusIcon />New session here</button>}
          {all.length ? <div class="sessions recent">{rowsIn(f)}</div> : <div class="side-empty">No sessions here{busyOnly ? ` in ${lately}` : ''}.</div>}
        </>
        // The picture is one session, so its panel is about that one. What was forked from it has no picture of its own.
        const card = (a: AgentView, s: SessionView) => {
          const forks = forksOf(a, s).filter((f) => stays(a, f)), helpers = s.helpers ?? []
          return <>
            <button class="peek-session" title="Open it" onClick={() => { setPeek(''); onSelect(inAgent(a, s)) }}>
              <b>{s.name}</b>
              <span>{g.name !== HOME ? `${g.name} · ` : ''}{a.name}</span>
              <span class="peek-state"><span class={`dot dot-${shownState(s)}`} />{[stateLabel[shownState(s)] ?? s.state, ownerWords(s.owner), s.active ? ago(new Date(s.active).toISOString(), Date.now()) : ''].filter(Boolean).join(' · ')}</span>
              {s.model && <span>{modelWords(s.model)}</span>}
              {(s.waiting || s.ask) ? <span class="waits-for">{s.waiting || askLine(s.ask ?? '')}</span> : s.waitsOn?.length ? <span>Waits for {s.waitsOn.join(', ')}</span> : null}
              {helpers.length > 0 && <span>Sub-agents at work: {helpers.map((h) => h.task).join(', ')}</span>}
            </button>
            {forks.length > 0 && <><span class="peek-label">Forked from it</span><div class="sessions recent">{forks.map((f) => <SessionRow key={f.name} agent={a} s={f} selected={selected} onSelect={onSelect} onMenu={onMenu} shows={(x) => stays(a, x)} />)}</div></>}
          </>
        }
        return (
          <div key={key} class="rail-group" role="group" aria-label={`${who}, ${g.name}`}>
            <Peek {...at} id={key} label={named ? `Folder ${g.name}, ${who}` : a.name} current={!named && same(selected, place(a))} onClick={named ? undefined : () => onSelect(place(a))}
              icon={named ? <span class="rail-folder" style={{ color: agentColor(a) }}><FolderIcon /><span>{g.name}</span>{parts.length > 1 && <i style={{ background: shares(parts.map((p) => [agentColor(p.agent), p.group.sessions.length])) }} />}</span> : <Avatar of={a} />}>{panel}</Peek>
            {all.map(({ a, s }) => (
              <Peek key={`${a.name}/${s.name}`} {...at} id={`${key}/${a.name}/${s.name}`} label={[s.name, stateLabel[stateOf(a, s)] ?? s.state, ownerWords(s.owner).toLowerCase()].filter(Boolean).join(', ')} current={family(a, s).some((x) => same(selected, inAgent(a, x)))}
                onClick={() => onSelect(inAgent(a, s))} onMenu={(e) => { setPeek(''); onMenu(e, inAgent(a, s), s) }}
                icon={<span class={`rail-session${s.state === 'asleep' ? ' asleep' : ''}`} style={{ background: agentColor(a) }}>{letters(s.name)}<OwnerMark of={s.owner} size={10} /><span class={`dot dot-${stateOf(a, s)}`} /></span>}>{card(a, s)}</Peek>
            ))}
          </div>
        )
      })}
      <button type="button" class="rail-btn rail-wide" aria-label="Make the menu wide" title="Make the menu wide" onClick={onWiden}>»</button>
    </nav>
  )
}

// shares are colors next to each other, each as long as its number says.
function shares(l: [string, number][]) {
  const sum = l.reduce((n, x) => n + x[1], 0)
  let at = 0
  return `linear-gradient(90deg, ${l.map(([c, n]) => { const from = at; at += (n / sum) * 100; return `${c} ${from.toFixed(1)}% ${at.toFixed(1)}%` }).join(', ')})`
}

const inAgent = (a: AgentView, s: SessionView) => ({ target: a.target, namespace: a.namespace, agent: a.name, session: s.name })

// Fold is a line that shows or hides what is asleep; it stays above that.
function Fold({ open, onTurn, children }: { open: boolean; onTurn: () => void; children: ComponentChildren }) {
  return <button class="more-forks" aria-expanded={open} onClick={onTurn}><span aria-hidden="true">{open ? '▾' : '▸'}</span> {children}</button>
}

// A session, and its forks under it. Those asleep are folded away; the one you have open never is.
function SessionRow({ agent: a, s, who, selected, onSelect, onMenu, shows }: { agent: AgentView; s: SessionView; who?: boolean; onMenu: OpenMenu; shows: (f: SessionView) => boolean; selected: PaneRef | null | undefined; onSelect: (p: PaneRef) => void }) {
  const [open, setOpen] = useState(false)
  const at = (x: SessionView) => inAgent(a, x)
  const row = (x: SessionView) => (
    <div key={x.name} class="session-line">
    <button class={`session-btn${needsYou(x) ? ' needs' : shownState(x) === 'unseen' ? ' unseen' : x.state === 'asleep' ? ' asleep' : ''}`} aria-current={same(selected, at(x))} onClick={() => onSelect(at(x))} onContextMenu={(e) => onMenu(e, at(x), x)} title={[x.title || x.name, x.waiting].filter(Boolean).join('\n')}>
      <span class={`dot dot-${shownState(x)}`} title={stateLabel[shownState(x)] ?? x.state} /><span class="session-name">{x.name}</span>
      <span class="sr-only">{stateLabel[shownState(x)] ?? x.state}</span>{who && <Avatar of={a} small />}<OwnerMark of={x.owner} onClick={(e) => { e.stopPropagation(); onMenu(e, at(x), x) }} />
    </button>
    <MoreButton p={at(x)} s={x} onMenu={onMenu} />
    </div>
  )
  const forks = forksOf(a, s).filter(shows)
  const asleep = forks.filter((x) => shownState(x) === 'asleep')
  return (
    <>
      {row(s)}
      {forks.length > 0 && (
        <div class="forks" role="group" aria-label={`Forks of ${s.name}`}>
          {forks.filter((x) => !asleep.includes(x)).map(row)}
          {asleep.length > 0 && <Fold open={open} onTurn={() => setOpen(!open)}>{asleep.length} asleep</Fold>}
          {asleep.filter((x) => open || same(selected, at(x))).map(row)}
        </div>
      )}
    </>
  )
}

function ShalomChat({ info, onChanged, chat, merge, hasAgents, onNewAgent, onAgent }: {
  onChanged: (s: Settings) => void; info: AppInfo; chat: ChatEntry[]; merge: (e: ChatEntry[] | null) => void; hasAgents: boolean; onNewAgent: () => void; onAgent: (p: PaneRef) => void
}) {
  const voice = useContext(Voice)
  const [text, setText] = useState('')
  const [thinking, setThinking] = useState(false)
  const [context, setContext] = useState<{ used: number; max?: number } | null>(null)
  useEffect(() => {
    Backend.ShalomContext().then(setContext)
    const offs = [on<{ used: number; max?: number }>(EV.Context, setContext), on<boolean>(EV.Thinking, setThinking)]
    return () => offs.forEach((off) => off())
  }, [])
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => { end.current?.scrollIntoView({ block: 'end' }) }, [chat.length, thinking])

  const send = async (t: string) => {
    setText('')
    merge(await Backend.Send(t))
  }

  const answer = async (id: string, approve: boolean) => {
    try { merge([await Backend.Answer(id, approve)]); merge(await Backend.Chat()) } catch (e) { console.warn(errText(e)) }
  }

  // The agent's own page shows how the sign-in is going.
  const signIn = (r: { target: string; namespace: string; agent: string }) => {
    const ref = { target: r.target, namespace: r.namespace, agent: r.agent, session: '' }
    onAgent(ref)
    Backend.SignIn(ref).catch((e) => console.warn(errText(e)))
  }

  const tag = (r: NonNullable<ChatEntry['route']>) => (
    <button key={`${r.agent}/${r.session}`} class="route-chip" title="Show it live" onClick={() => {
      const p = { target: r.target, namespace: r.namespace, agent: r.agent, session: r.session }
      r.session ? Backend.SetFocus(p) : onAgent(p)
    }}>
      {r.dir === 'from' ? '←' : '→'} <Avatar of={agentOf(r)} small /> {refName(r)}
    </button>
  )

  return (
    <section class="middle beside" aria-label="Talking to Shalom">
      <div class="agent-head">
        <div class="middle-head">
          <h1 title="Say or type anything. It goes to the right agent.">Shalom</h1>
        </div>
        <ShalomModel context={context} voice={info.settings.voice} onChanged={onChanged} gpt={voice.mode === 'call' && info.settings.voice.engine === 'gpt-live'} />
      </div>
      <div class="chat selectable" aria-live="polite">
        {chat.length === 0 && (
          <div class="shalom-says">
            <span class="muted">{hasAgents ? 'Shalom is ready.' : 'Targets are ready. Create your first agent.'}</span>
            {!hasAgents && <div><button class="btn btn-primary" onClick={onNewAgent}>Create an agent</button></div>}
          </div>
        )}
        {chat.map((e) => e.role === 'you' ? (
          <div class="bubble-me" key={e.id}>{said(null, e.text, (x) => x)}<Clock at={e.time} /></div>
        ) : (
          <div class="shalom-says" key={e.id}>
            {e.ask ? <Ask text={e.text} /> : <span>{e.text}</span>}
            <div class="said-meta">
              <Clock at={e.time} />
              {e.route && tag(e.route)}
              {(e.also ?? []).map(tag)}
              <Times t={e.timing} sent={e.route?.dir === 'to'} />
              <SpeakerButton id={e.id} read={() => Backend.ReadAloud(e.id, e.text)} />
            </div>
            {e.ask && (e.ask.answered ? (
              <span class="small muted">{e.ask.answered === 'approved' ? 'You approved.' : 'You said not yet.'}</span>
            ) : e.ask.question.startsWith('sign in:') ? (
              <div class="ask-actions">
                <button class="btn btn-dawn" onClick={() => signIn(e.ask!)}>Sign in</button>
              </div>
            ) : (
              <div class="ask-actions">
                <button class="btn btn-dawn" onClick={() => answer(e.id, true)}>Approve</button>
                <button class="btn btn-outline" onClick={() => answer(e.id, false)}>Not yet</button>
              </div>
            ))}
          </div>
        ))}
        {thinking && <Thinking />}
        <div ref={end} />
      </div>
      <Composer info={info} to={null} placeholder="Message Shalom" text={text} setText={setText} onSend={send} />
    </section>
  )
}

// Shalom is on it: how long already, and a way out.
function Thinking() {
  const [secs, setSecs] = useState(0)
  useEffect(() => { const t = setInterval(() => setSecs((s) => s + 1), 1000); return () => clearInterval(t) }, [])
  return (
    <div class="shalom-says thinking">
      <span class="muted" role="status">{secs < 6 ? 'Thinking…' : 'Still thinking…'}</span>
      {secs >= 3 && <span class="muted small" aria-hidden="true">{secs} s</span>}
      {secs >= 3 && <button class="btn btn-outline btn-sm" onClick={() => Backend.StopShalom()}>Stop</button>}
    </div>
  )
}

function usePane(p: PaneRef | null, lines: number): PaneOutput | null {
  const [out, setOut] = useState<PaneOutput | null>(null)
  useEffect(() => {
    setOut(null)
    if (!p) return
    let alive = true
    const tick = () => Backend.Output(p, lines).then((o) => alive && setOut(o))
    tick()
    const t = setInterval(tick, 1000)
    return () => { alive = false; clearInterval(t) }
  }, [p?.target, p?.namespace, p?.agent, p?.session])
  return out
}

function lineClass(l: string): string {
  if (l.startsWith('$') || l.startsWith('>')) return 'cmd'
  if (l.startsWith('=== RUN') || l.startsWith('?') || l.startsWith('●')) return 'wait'
  if (l.startsWith('✓') || l === 'PASS') return 'good'
  return ''
}

// The font size at which the widest line fits the box, between readable and normal.
function useFit(ref: { current: HTMLDivElement | null }, lines: string[]): number {
  const [width, setWidth] = useState(0)
  const cols = useRef(80) // the widest so far, so the text doesn't jump about
  cols.current = lines.reduce((n, l) => Math.max(n, [...l].length), cols.current)
  useEffect(() => {
    const box = ref.current
    if (!box) return
    const seen = new ResizeObserver(() => setWidth(box.clientWidth - 32)) // less its padding
    seen.observe(box)
    return () => seen.disconnect()
  }, [])
  // JetBrains Mono is 0.6 em wide.
  return width ? Math.max(7, Math.min(13, Math.floor((width / cols.current / 0.6) * 10) / 10)) : 12
}

function Term({ out, empty }: { out: PaneOutput | null; empty: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const size = useFit(ref, out?.lines ?? [])
  useEffect(() => { if (ref.current) ref.current.scrollTop = ref.current.scrollHeight }, [out?.lines?.length, size])
  return (
    <div class="term selectable" ref={ref} style={{ fontSize: `${size}px` }}>
      {!out && <span class="term-empty">{empty}</span>}
      {out?.error && <span class="err">{out.error}</span>}
      {(out?.lines ?? []).map((l, i) => <div key={i} class={lineClass(l)}>{l || ' '}</div>)}
    </div>
  )
}

const refKey = (p: PaneRef) => `${p.target}/${p.namespace}/${p.agent}/${p.session}`

// The other half: the session being worked in. That is the one you picked here or Shalom last used,
// else the one that needs you, is running, or was started last. One on your own computer is private: it shows
// only when you pick it. The tabs switch between them all.
function Live({ agents, focus, file, onFile, onOpen }: {
  agents: AgentView[]; focus: PaneRef | null; file: FileAt | null; onFile: (f: FileAt | null) => void; onOpen: (p: PaneRef) => void
}) {
  const all = agents.flatMap((a) => (a.sessions ?? []).map((s) => ({ s, own: isComputer(a), p: { target: a.target, namespace: a.namespace, agent: a.name, session: s.name } as PaneRef })))
  const open = all.filter((x) => !x.own)
  const at = (state: string) => open.find((x) => x.s.state === state)
  const now = (focus && all.find((x) => same(x.p, focus))) || at('needs-you') || at('running') || open[open.length - 1]
  const [many, setMany] = useState(localStorage.getItem('side-by-side') === 'on')
  const [flipped, setFlipped] = useState<string[]>([]) // left out of it, or for a private one, put in
  const tabs = many ? all.filter((x) => x.s.state !== 'asleep') : all.filter((x) => !x.own || x === now) // the menu has the others
  const shown = many ? all.filter((x) => flipped.includes(refKey(x.p)) === x.own) : []
  const turn = () => { localStorage.setItem('side-by-side', many ? 'off' : 'on'); setMany(!many) }
  const pick = (p: PaneRef) => {
    if (!many) return Backend.SetFocus(p)
    const k = refKey(p)
    setFlipped(flipped.includes(k) ? flipped.filter((x) => x !== k) : [...flipped, k])
  }
  return (
    <aside class="live" aria-label="The agents at work">
      {all.length > 1 && (
        <div class="live-bar">
          <div class="pane-tabs" role="group" aria-label={many ? 'Sessions to show' : 'Session to show'}>
            {tabs.map((x) => (
              <button key={refKey(x.p)} aria-pressed={many ? shown.includes(x) : x === now} class={x.s.state === 'needs-you' ? 'needs' : ''} onClick={() => pick(x.p)}>
                <span class={`dot dot-${x.s.state}`} /><Avatar of={agentOf(x.p)} small />{refName(x.p)}
              </button>
            ))}
          </div>
          <button class="btn btn-outline btn-sm" aria-pressed={many} title={many ? 'Show one session' : 'Show all sessions at once'} onClick={turn}>{many ? 'One' : 'Side by side'}</button>
        </div>
      )}
      {many && all.length > 1 && !file ? (
        shown.length ? <Tiles items={shown.map((x) => ({ key: refKey(x.p), view: <LiveSession small s={x.s} pane={x.p} own={x.own} workspace={workspaceOf(agents, x.p)} file="" onFile={(path) => onFile(path ? { ...x.p, path } : null)} onOpen={() => onOpen(x.p)} /> }))} /> : <span class="muted">Pick the sessions to see above.</span>
      ) : now ? <LiveSession key={refKey(now.p)} s={now.s} own={now.own} workspace={workspaceOf(agents, file ?? now.p)} pane={file ? { target: file.target, namespace: file.namespace, agent: file.agent, session: file.session } : now.p} file={file ? file.path : ''} onFile={(path) => onFile(path ? { ...now.p, path } : null)} onOpen={() => onOpen(now.p)} />
        : <div class="pane pane-empty"><span class="muted">No agent is working yet. Ask Shalom to start something, and you'll see it here.</span></div>}
    </aside>
  )
}

// The conversation, or the terminal for a session that keeps none.
function LiveSession({ s, pane, workspace, own, file, small, onFile, onOpen }: { s: SessionView; pane: PaneRef; workspace: string; own: boolean; file: string; small?: boolean; onFile: (path: string) => void; onOpen: () => void }) {
  const talk = useConversation(pane)
  const [list, setList] = useState(false)
  const page = talk?.page
  const made = (talk?.files ?? []).filter((f) => f.listed)
  return (
    <div class={`pane${small ? ' small-pane' : ''}`}>
      {!file && <div class="pane-head">
        <h2><Avatar of={agentOf(pane)} small /> {!own && <>{pane.agent} · </>}{workspace && <><span class="in-folder">{workspace}</span> · </>}{pane.session}</h2>
        {talk?.state && <StateText state={talk.state} />}
        <span class="grow" />
        {talk && !talk.error && <SessionModel pane={pane} model={talk.model} context={talk.context} s={own ? s : undefined} />}
        {made.length > 0 && !small && <button class="btn btn-outline btn-sm" aria-pressed={list} onClick={() => setList(!list)}>Files {made.length}</button>}
        <button class="btn btn-outline btn-sm" onClick={onOpen}>Open</button>
      </div>}
      {!file && <PaneNote note={talk?.note} progress={talk?.progress} count={talk?.count} />}
      {!file && page && <PanePage pane={pane} page={page} onOpen={() => onFile(page.path)} />}
      <Files.Provider value={{ files: talk?.files ?? [], open: onFile, here: own ? pane : undefined }}>
      {file ? <FileViewer key={file} pane={pane} path={file} onClose={() => onFile('')} />
        : !own && talk && !talk.error && !talk.available ? <LiveTerm pane={pane} />
        : list ? <FileList files={made} />
        : <SessionChat pane={pane} own={own} talk={talk} agent={pane.agent} sent={(talk?.sent ?? []).map((x) => x.text)} late={(talk?.sent ?? []).filter((x) => x.later).map((x) => x.text)} onSeen={() => {}} onNow={(t) => void Backend.SendNow(pane, t).catch(() => {})}
            onAnswer={(yes) => { Backend.AnswerSession(pane, yes).catch((e) => console.warn(errText(e))) }} />}
      </Files.Provider>
    </div>
  )
}

function LiveTerm({ pane }: { pane: PaneRef }) {
  return <Term out={usePane(pane, 60)} empty="Connecting…" />
}

// With onClose it stands beside something else, and onFull gives it the whole window.
function Direct({ typing, wants, setDone: finish, hand, reach, onMenu, info, pane, workspace, agent, onAgent, onFull, onClose, onRight }: { typing?: number; wants?: string; setDone: SetDone; hand: Hand; reach: Hand; onMenu: OpenMenu; onRight?: (open: boolean) => void; onFull?: () => void; onClose?: () => void; info: AppInfo; pane: PaneRef; workspace: string; agent?: AgentView; onAgent: () => void }) {
  const [done, setDone] = useState('') // marked here, not in the list yet
  const it = agent?.sessions?.find((s) => s.name === pane.session), waits = it?.waiting
  useEffect(() => { // you look at its answer
    if (!it?.unseen) return
    const seen = () => { if (document.hasFocus()) void Backend.Seen(pane) }
    seen()
    addEventListener('focus', seen)
    return () => removeEventListener('focus', seen)
  }, [it?.unseen])
  const own = !!agent && isComputer(agent) // its chat and files: the rest is in the program on that computer
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [sent, setSent] = useState<string[]>([]) // sent, not in the transcript yet
  const [choice, setChoice] = useState<'chat' | 'term' | 'files' | 'console' | null>(null)
  const [file, setFile] = useState('')
  useEffect(() => { if (wants) show(wants) }, [wants, typing])
  const talk = useConversation(pane)
  // A session the program keeps no record of only has its terminal.
  const noChat = !own && !!talk && !talk.error && !talk.available
  const page = talk?.page
  const view = noChat ? 'term' : choice ?? 'chat'
  const made = (talk?.files ?? []).filter((f) => f.listed)
  const hasConsole = own && !!it && agent?.program === 'claude'
  const [late, setLate] = useState<string[]>([]) // of those, the ones for when it is done
  const [soon, setSoon] = useState<string[]>([]) // and of those, the ones that shall not wait after all
  const now = async (t: string) => {
    setError('')
    setSoon((l) => [...l, t])
    try { await Backend.SendNow(pane, t) } catch (err) { setError(errText(err)); setSoon((l) => l.filter((x) => x !== t)) }
  }
  const send = async (t: string, later = false) => {
    setError('')
    setText('')
    setSoon((l) => l.filter((x) => x !== t))
    setLate((l) => (later ? [...l, t] : l.filter((x) => x !== t)))
    if (!t.startsWith('/')) setSent((s) => [...s, t]) // the program's own commands aren't part of the chat
    try { await (view === 'term' ? Backend.TypeInTerminal(pane, t) : later ? Backend.SendLater(pane, t) : Backend.SendDirect(pane, t)) } catch (err) {
      setError(errText(err))
      setText(t)
      setSent((s) => s.filter((x) => x !== t))
    }
  }
  const answer = async (approve: boolean) => {
    setError('')
    try { await Backend.AnswerSession(pane, approve) } catch (err) { setError(errText(err)) }
  }
  // A file stands to the right of the conversation. Without the room for both it is in its place.
  // For a session of this computer it is one of the tools there.
  const tools = useTools(pane)
  const right = own && tools.open ? <Tools pane={pane} of={tools} /> : !own && file ? <FileViewer key={file} beside pane={pane} path={file} onClose={() => setFile('')} /> : null
  const shown = own ? (tools.open ? tools.file : '') : file, show = own ? tools.show : setFile
  const share = useSize('viewer', 55, 100) // of the width, in %
  const body = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(true)
  useEffect(() => {
    const o = new ResizeObserver(([e]) => setWide(e.contentRect.width >= 420))
    o.observe(body.current!)
    return () => o.disconnect()
  }, [])
  useEffect(() => { onRight?.(!!right) }, [!right])
  return (
    <section class="middle" aria-label={`${pane.agent} · ${pane.session}`}>
      <div class="agent-head">
        <div class="middle-head">
          {!onClose && <button class="back-btn" title={`All of ${pane.agent}'s sessions`} aria-label={`All of ${pane.agent}'s sessions`} onClick={onAgent}>←</button>}
          <h1 title="Straight to this session, without Shalom"><Avatar of={agentOf(pane)} small /> {!own && <>{pane.agent} · </>}{workspace && <><span class="in-folder">{workspace}</span> · </>}{pane.session} {talk?.state && <StateText state={talk.state} />} {own && it && (it.owner ? <OwnerMark of={it.owner} words /> : <span class="owner chip" title={agent?.starts ? 'Write to it here' : 'Write to it here, or open it in Claude'}>Not open anywhere</span>)} <SpeakerButton {...readSession(pane)} /></h1>
        </div>
        <div class="head-tools">
        {talk && !talk.error && (!own || it) && <SessionModel pane={pane} model={talk.model} context={talk.context} s={own ? it : undefined} hand={hand} />}
        {own && it && <SessionAsks pane={pane} s={it} />}
        {agent?.counts && it && <SessionNumbers pane={pane} />}
        {(!own || made.length > 0 || hasConsole) && <div class="seg" role="group" aria-label="View">
          <button aria-pressed={view === 'chat'} disabled={noChat} title={noChat ? 'This session keeps no conversation to show' : undefined} onClick={() => { setFile(''); setChoice('chat') }}>Chat</button>
          {(!own || made.length > 0) && !noChat && <button aria-pressed={view === 'files'} onClick={() => { setFile(''); setChoice('files') }}>Files{made.length > 0 ? ` ${made.length}` : ''}</button>}
          {hasConsole && <button aria-pressed={view === 'console'} title="Claude Code itself, with its / commands" onClick={() => { setFile(''); setChoice('console') }}>Console</button>}
          {!own && <button aria-pressed={view === 'term'} onClick={() => setChoice('term')}>Terminal</button>}
        </div>}
        {view === 'console' && canStop(agent, it) && <button class="btn btn-outline btn-sm" title="End what it is doing. The session stays" onClick={() => { setError(''); Backend.StopSession(pane).catch((e) => setError(errText(e))) }}>Stop</button>}
        {it && <HandButton p={pane} s={it} hand={hand} />}
        {it && canBeDone(it) && <button class="btn btn-outline btn-sm" title="It comes back when something happens in it" onClick={() => finish(pane, it, true)}>✓ Done for now</button>}
        {it && !it.snoozed && <button class="btn btn-outline btn-sm" aria-haspopup="menu" title="Out of sight for a while. Shalom tells you when it's back" onClick={(e) => { e.stopPropagation(); onMenu(e, pane, it, true) }}>Snooze</button>}
        {it?.snoozed && <button class="btn btn-outline btn-sm" title="Wake it now" onClick={() => void Backend.Snooze(pane, 0)}>Snoozed until {clock(it.snoozed)} ×</button>}
        {it?.done && <button class="btn btn-outline btn-sm" title="You were done with it for now" onClick={() => finish(pane, it, false)}>Active again</button>}
        {own && it && <button class="btn btn-outline btn-sm" aria-pressed={tools.open} title="Its files, terminals, web pages and simulators, beside the conversation" onClick={tools.turn}>Tools</button>}
        {it && <ReachButton p={pane} s={it} reach={reach} />}
        {it && <MoreButton p={pane} s={it} onMenu={onMenu} />}
        {onFull && <button class="btn btn-outline btn-sm" title="Leave the 3D view for this session" onClick={onFull}>Full view</button>}
        {onClose && <button class="icon-btn" aria-label="Close the conversation" title="Close" onClick={onClose}>×</button>}
        </div>
      </div>
      {agent && <SignInCard agent={agent} />}
      <Files.Provider value={{ files: talk?.files ?? [], open: show, here: own ? pane : undefined }}>
      <div class="split" ref={body}>
        {(!right || wide) && <div class="split-talk">
          {(talk?.note || page) && <div class="pane-line"><PaneNote note={talk?.note} progress={talk?.progress} count={talk?.count} />{page && shown !== page.path && <PanePage pane={pane} page={page} onOpen={() => show(page.path)} />}</div>}
      {waits && waits !== done && sent.length === 0 && <div class="waits-line">
        <span class="dot dot-needs-you" />
        <span>It stopped here, waiting for you: <q>{waits}</q></span>
        <button class="btn btn-outline btn-sm" title="Done for now. It comes back when something happens in it" onClick={() => { setDone(waits); finish(pane, it!, true) }}>Done</button>
        <button class="btn btn-outline btn-sm" aria-haspopup="menu" onClick={(e) => { e.stopPropagation(); onMenu(e, pane, it!, true) }}>Snooze</button>
      </div>}
          {view === 'term' ? <DirectTerm pane={pane} />
            : view === 'console' && it ? <Console pane={pane} s={it} hand={hand} />
            : view === 'files' ? <FileList files={made} />
            : <SessionChat pane={pane} own={own} talk={talk} agent={pane.agent} sent={[...sent, ...(talk?.sent ?? []).map((x) => x.text).filter((t) => !sent.some((s) => squash(s) === squash(t)))]} late={[...late, ...(talk?.sent ?? []).filter((x) => x.later).map((x) => x.text)].filter((t) => !soon.includes(t))} onNow={(t) => void now(t)} onSeen={setSent} onAnswer={answer} />}
          {error && <p class="form-error" role="alert">{error}</p>}
          {view !== 'console' && <Composer info={info} to={pane} typing={typing} placeholder={`Message ${refName(pane)}`} text={text} setText={setText} onSend={(t) => void send(t)} onLater={own && talk?.state === 'running' ? (t) => void send(t, true) : undefined} onStop={canStop(agent, it) ? () => Backend.StopSession(pane) : undefined} />}
        </div>}
        {right && wide && <Divider label={own ? 'Tools width' : 'File width'} of={share} step={-3} at={(x, row) => ((row.right - x - 6.5) / row.width) * 100 /* less the gap */} />}
        {right && <div class="split-file" style={wide ? { flex: `0 0 ${share.size}%` } : undefined}>{right}</div>}
      </div>
      </Files.Provider>
    </section>
  )
}

function DirectTerm({ pane }: { pane: PaneRef }) {
  const out = usePane(pane, 200)
  return <div class="direct"><Term out={out} empty="Connecting…" /></div>
}
