// The agent overview: every session of one agent at a glance.
import { OwnerMark } from './Owner'
import { Ask } from '../ask'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AgentOverview, AgentView, AppInfo, PaneRef, SessionCard, Model, ModelPick, Workspace } from '../api'
import { HOME, canStart, shownState } from '../workspaces'
import { FolderIcon } from '../icons'
import { Markdown } from '../markdown'
import { SignInCard } from './SignIn'
import { Avatar, ModelUse, OpenThere, PaneNote, StateText, ago, errText, stateLabel, useText, Scrim } from './common'
import { ModelFields } from './Models'
import { ResizeForm, sizeText } from './Size'
import { Composer } from './Composer'

const order = ['needs-you', 'failed', 'unseen', 'running', 'idle', 'done']
const rank = (s: string) => { const i = order.indexOf(s); return i < 0 ? order.length : i }

function summary(cards: SessionCard[]): string {
  const n = new Map<string, number>()
  for (const c of [...cards].sort((a, b) => rank(shownState(a)) - rank(shownState(b)))) {
    const l = stateLabel[shownState(c)] ?? c.state
    n.set(l, (n.get(l) ?? 0) + 1)
  }
  return [...n].map(([l, k]) => `${k} ${l === 'needs you' && k > 1 ? 'need you' : l}`).join(' · ')
}

export function AgentScreen({ info, agent, startIn, onOpen }: { info: AppInfo; agent: AgentView; startIn: { workspace: string } | null; onOpen: (p: PaneRef) => void }) {
  const ref: PaneRef = { target: agent.target, namespace: agent.namespace, agent: agent.name, session: '' }
  const [view, setView] = useState<AgentOverview | null>(null)
  const [adding, setAdding] = useState(false)
  const [all, setAll] = useState(false) // also those asleep
  useEffect(() => { if (startIn) { setAdding(true); setSizing(false) } }, [startIn])
  const [sizing, setSizing] = useState(false)
  const [error, setError] = useState('')
  const [text, setText] = useState('')
  const [says, setSays] = useState('')

  useEffect(() => {
    let alive = true
    let timer = 0
    // The next read starts after the last one ends, so a slow target never piles them up.
    const tick = async () => {
      const v = await Backend.Overview(ref).catch((e) => ({ sessions: [], error: errText(e) }) as AgentOverview)
      if (!alive) return
      setView(v)
      timer = window.setTimeout(tick, 2000)
    }
    tick()
    return () => { alive = false; clearTimeout(timer) }
  }, [])

  const answer = async (session: string, approve: boolean) => {
    setError('')
    try {
      await Backend.AnswerSession({ ...ref, session }, approve)
      setView(await Backend.Overview(ref))
    } catch (e) { setError(errText(e)) }
  }

  // Claude asks for each; Shalom tells how it went.
  const takeAll = async () => {
    setError('')
    try { setSays(await Backend.TakeOverAll(ref)) } catch (e) { setError(errText(e)) }
  }

  // It goes to the session that fits, and that session opens.
  const send = async (t: string) => {
    setError('')
    setText('')
    try { onOpen(await Backend.SendToAgent(ref, t)) } catch (e) { setError(errText(e)); setText(t) }
  }

  const cards = [...(view?.sessions ?? [])].sort((a, b) =>
    rank(shownState(a)) - rank(shownState(b)) || (b.started ?? '').localeCompare(a.started ?? ''))
  const asleep = cards.filter((c) => shownState(c) === 'asleep').length
  const ready = agent.phase === 'Ready'

  return (
    <section class="middle" aria-label={`${agent.name}: sessions`}>
      <div class="agent-head">
        <div class="middle-head">
          <Avatar of={agent} /><h1>{agent.name}</h1>
          <span>{agent.computer ? `Your own ${agent.program === 'claude' ? 'Claude' : agent.programLabel} sessions` : `${agent.programLabel} · ${sizeText(agent.size)}`}{cards.length > 0 && ` · ${summary(cards)}`}</span>
        </div>
        {agent.computer && (agent.sessions ?? []).some((x) => x.owner === 'desktop' && !x.archived) && <div class="agent-actions"><button class="btn btn-outline" title="Claude asks you for each, one after another" onClick={takeAll}>Take over all</button></div>}
        {asleep > 0 && <div class="agent-actions"><button class="btn btn-outline" aria-expanded={all} onClick={() => setAll(!all)}>{all ? 'Hide' : 'Show'} {asleep} asleep</button></div>}
        {(!agent.computer || agent.starts) && <div class="agent-actions">
          {!agent.computer && !sizing && <button class="btn btn-outline" title={`${sizeText(agent.size)}. Change its size`} onClick={() => { setSizing(true); setAdding(false) }}>Resize</button>}
          {ready && !adding && <button class="btn btn-outline" onClick={() => { setAdding(true); setSizing(false) }}>New session</button>}
        </div>}
      </div>
      {ready && !agent.computer && <SignInCard agent={agent} />}
      {sizing && <ResizeForm agent={agent} agentRef={ref} working={cards.filter((c) => c.state === 'running').map((c) => c.name)} onClose={() => setSizing(false)} />}
      {adding && canStart(agent) && <NewSession key={startIn?.workspace ?? ''} here={agent.computer} agentRef={ref} workspaces={agent.workspaces ?? []} startIn={startIn?.workspace ?? HOME} onCancel={() => setAdding(false)} onStarted={onOpen} />}
      {says && <p class="note" role="status">{says}</p>}
      {error && <p class="form-error" role="alert">{error}</p>}
      {view?.error && ready && <p class="form-error" role="alert">Can't read its sessions: {view.error}</p>}
      {agent.computer && agent.program === 'grok' && view?.error?.includes("isn't signed in") && <button class="btn btn-hi" onClick={() => { setError(''); Backend.SignInHere('Grok Build').catch((e) => setError(errText(e))) }}>Sign in…</button>}
      <div class="overview">
        {!ready && <p class="note">{agent.phase === 'Failed' ? `This agent failed to start. ${agent.message ?? ''}` : `This agent is starting. ${agent.message ?? ''}`}</p>}
        {ready && !view && <p class="note">Reading its sessions…</p>}
        {ready && view && !view.error && cards.length === 0 && <p class="note">{agent.computer ? `No ${agent.program === 'claude' ? 'Claude' : agent.programLabel} session was used on this computer lately.` : `No sessions yet. Start one here, or ask Shalom to give ${agent.name} something to do.`}</p>}
        {cards.filter((c) => all || shownState(c) !== 'asleep').map((c) => (
          <article key={c.name} class={`session-card${shownState(c) === 'needs-you' ? ' needs' : ''}`}>
            <button class="session-open" onClick={() => onOpen({ ...ref, session: c.name })} aria-label={`Open ${c.name}`}>
              <span class="session-top">
                <b>{c.name}</b>
                <StateText state={shownState(c)} />
              </span>
              <span class="session-sub">
                <OwnerMark of={c.owner} words />
                {c.workspace && c.workspace !== HOME && <span class="in-folder" title={`Workspace ${c.workspace}`}><FolderIcon /> {c.workspace}</span>}
                {c.title && c.title !== c.name && <span class="session-title">{c.title}</span>}
                {c.started && <span>{c.state === 'asleep' ? 'last used' : 'started'} {ago(c.started, Date.now())}</span>}
                {(c.model || c.context) && <span class="use" title={[c.model, useText(c.context)].filter(Boolean).join('\n')}><ModelUse model={c.model} context={c.context} /></span>}
              </span>
              {c.waiting && <span>{c.waiting}</span>}
              <PaneNote note={c.note} progress={c.progress} />
              {agent.computer ? null : c.said ? <div class="session-said"><Markdown text={c.said} /></div> : <span class="session-preview">
                {c.error ? <span class="err">{c.error}</span> : c.lines?.length ? c.lines.join('\n') : 'Nothing on its screen yet.'}
              </span>}
            </button>
            {c.state === 'needs-you' && !c.ask?.startsWith('sign in:') && (c.askThere ? <div class="session-ask"><span>{c.ask}</span><OpenThere pane={{ ...ref, session: c.name }} /></div> : (
              <div class="session-ask">
                <Ask text={c.ask || 'It is waiting for your answer.'} />
                <div class="ask-actions">
                  <button class="btn btn-dawn" onClick={() => answer(c.name, true)}>Approve</button>
                  <button class="btn btn-outline" onClick={() => answer(c.name, false)}>Not yet</button>
                </div>
              </div>
            ))}
          </article>
        ))}
      </div>
      {ready && !agent.computer && <Composer info={info} to={ref} placeholder={`Message ${agent.name}`} text={text} setText={setText} onSend={send} />}
    </section>
  )
}

const NEW = '\n' // no name: a workspace that is to be added

// here: on this computer, where any folder will do.
// StartSession is for the menu and the 3D view: first where, then the same form as an agent's own page.
export type StartAt = { agent?: string; workspace?: string } // the agent as target/namespace/name

export function StartSession({ at: asked, agents, onStarted, onNewAgent, onClose }: { at: StartAt; agents: AgentView[]; onStarted: (p: PaneRef) => void; onNewAgent: () => void; onClose: () => void }) {
  const all = agents.filter(canStart), id = (a: AgentView) => `${a.target}/${a.namespace}/${a.name}`
  const [at, setAt] = useState(() => asked.agent ?? localStorage.getItem('start.agent') ?? '')
  const a = all.find((x) => id(x) === at) ?? all[0]
  const from = all.find((x) => id(x) === asked.agent)
  const startIn = asked.workspace && a && (a === from || a.computer && from?.computer) ? asked.workspace : HOME // the programs of this computer share its folders
  const path = a !== from && startIn !== HOME ? from?.workspaces?.find((w) => w.name === startIn)?.path : '' // the other program may not know it by its name
  return (
    <Scrim onClose={onClose}>
      <div class="dialog start-session" role="dialog" aria-modal="true" aria-label="New session" onKeyDown={(e) => { if (e.key === 'Escape') onClose() }}>
        <h1>New session</h1>
        {all.length > 1 && <div class="pills" role="group" aria-label="With">{all.map((x) => <button type="button" key={id(x)} class="pill" aria-pressed={x === a} onClick={() => { setAt(id(x)); localStorage.setItem('start.agent', id(x)) }}><Avatar of={x} small /> {x.computer ? `${x.program === 'claude' ? 'Claude' : x.programLabel} on this Mac` : x.name}</button>)}</div>}
        {a ? <NewSession key={id(a)} here={a.computer} agentRef={{ target: a.target, namespace: a.namespace, agent: a.name, session: '' }} workspaces={a.workspaces ?? []} startIn={startIn} path={path} onCancel={onClose} onStarted={(p) => { onClose(); onStarted(p) }} />
          : <><p>Nothing here can start a session yet. Add a target in Settings first.</p><button type="button" class="btn btn-outline" onClick={onClose}>Close</button></>}
        {!!onNewAgent && agents.some((x) => !x.computer) && <button type="button" class="link-btn" onClick={() => { onClose(); onNewAgent() }}>Create a new agent instead…</button>}
      </div>
    </Scrim>
  )
}

function NewSession({ here, agentRef, workspaces, startIn, path, onCancel, onStarted }: {
  here?: boolean; agentRef: PaneRef; workspaces: Workspace[]; startIn: string; path?: string; onCancel: () => void; onStarted: (p: PaneRef) => void
}) {
  const [work, setWork] = useState(startIn)
  const [repo, setRepo] = useState('')
  const [folder, setFolder] = useState('')
  const [added, setAdded] = useState<string[]>([]) // here, before the menu knows
  const [name, setName] = useState('')
  const [prompt, setPrompt] = useState('')
  const [models, setModels] = useState<Model[]>([])
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => { Backend.AgentModels(agentRef).then((m) => setModels(m ?? [])).catch(() => {}) }, [])
  const first = useRef<HTMLInputElement>(null)
  useEffect(() => first.current?.focus(), [])
  const ok = (!!name.trim() || !!here) && (work !== NEW || !!repo.trim() || !!folder.trim()) && (!here || !!prompt.trim())
  const names = [...new Set([HOME, ...workspaces.filter((w) => w.state !== 'failed').map((w) => w.name), ...added, ...(work === NEW ? [] : [work])])]
  const inFinder = async () => {
    setError('')
    try {
      const to = await Backend.ChooseFolder(work.startsWith('/') ? work : workspaces.find((w) => w.name === work)?.path ?? '')
      if (!to) return
      const known = workspaces.find((w) => w.path === to)?.name ?? to
      if (known === to) setAdded((l) => [...l, to])
      setWork(known)
    } catch (err) { setError(errText(err)) }
  }
  const start = async (e: Event) => {
    e.preventDefault()
    if (!ok || busy) return
    setBusy(true)
    setError('')
    try {
      let to = path && work === startIn ? path : work
      if (work === NEW) {
        const w = await Backend.AddWorkspace(agentRef, { name: folder.trim(), repo: repo.trim() })
        if (w.state === 'failed') throw new Error(`${w.name} could not be cloned: ${w.message}`)
        setAdded((a) => [...a, w.name])
        setWork(to = w.name) // so that trying again doesn't add it again
      }
      onStarted(await Backend.StartSession({ ...agentRef, session: name.trim() }, prompt.trim(), to === HOME ? '' : to, pick.model ? pick : null))
    }
    catch (err) { setError(errText(err)); setBusy(false) }
  }
  return (
    <form class="new-session" onSubmit={start}>
      <div class="field">
        <label for="ns-name">Session name</label>
        <input id="ns-name" ref={here ? undefined : first} class="input" value={name} onInput={(e) => setName(e.currentTarget.value)} placeholder={here ? 'From its task' : 'docs'} autoComplete="off" />
      </div>
      <div class="field grow">
        <label for="ns-prompt">{here ? 'First task' : 'First task (optional)'}</label>
        <input id="ns-prompt" ref={here ? first : undefined} class="input" value={prompt} onInput={(e) => setPrompt(e.currentTarget.value)} placeholder="Run the tests and fix what fails" autoComplete="off" />
      </div>
      <div class="field">
        <label for="ns-work">{here ? 'Folder' : 'Workspace'}</label>
        <div class="folder-pick">
        <select id="ns-work" class="select" value={work} onChange={(e) => { const to = e.currentTarget.value; if (here && to === NEW) { e.currentTarget.value = work; void inFinder() } else setWork(to) }}>
          {names.map((n) => <option key={n} value={n} title={n}>{here && n.startsWith('/') ? n.split('/').pop() : n}</option>)}
          <option value={NEW}>{here ? 'Choose in Finder…' : 'Add one…'}</option>
        </select>
        {here && <button type="button" class="btn btn-outline in-finder" title="Choose or make a folder in Finder" onClick={() => void inFinder()}><FolderIcon />Finder…</button>}
        </div>
      </div>
      {work === NEW && !here && <div class="new-workspace">
        <div class="field grow">
          <label for="ns-repo">Public git repo <span class="muted">· empty for a new folder</span></label>
          <input id="ns-repo" class="input" type="url" value={repo} onInput={(e) => setRepo(e.currentTarget.value)} placeholder="https://github.com/you/project" autoComplete="off" spellcheck={false} />
        </div>
        <div class="field">
          <label for="ns-folder">Workspace name{repo.trim() && <span class="muted"> · optional</span>}</label>
          <input id="ns-folder" class="input" value={folder} onInput={(e) => setFolder(e.currentTarget.value.replace(/\s/g, '-'))} placeholder="project" autoComplete="off" />
        </div>
      </div>}
      {models.length > 0 && <ModelFields id="ns" models={models} pick={pick} onPick={setPick} none={here ? 'As in its settings' : "The agent's own"} />}
      <button class="btn btn-primary" disabled={!ok || busy}>{busy ? 'Starting…' : 'Start'}</button>
      <button type="button" class="btn btn-outline" onClick={onCancel}>Cancel</button>
      {error && <p class="form-error" role="alert">{error}</p>}
    </form>
  )
}
