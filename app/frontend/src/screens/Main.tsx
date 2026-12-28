import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AgentView, AppInfo, ChatEntry, PaneOutput, PaneRef } from '../api'
import { Brand, Logo, MicIcon, PhoneIcon, SlidersIcon } from '../icons'
import { AgentScreen } from './Agent'
import { SessionChat, useConversation } from './Chat'
import { SignInCard } from './SignIn'
import { Avatar, ModeBadge, StateText, errText } from './common'

type Props = { info: AppInfo; agents: AgentView[]; onSettings: () => void; onNewAgent: () => void }

const same = (a?: PaneRef | null, b?: PaneRef | null) =>
  !!a && !!b && a.target === b.target && a.namespace === b.namespace && a.agent === b.agent && a.session === b.session

export function MainScreen({ info, agents, onSettings, onNewAgent }: Props) {
  const [selected, setSelected] = useState<PaneRef | null>(null) // null = Shalom; no session = the agent's overview
  const [chat, setChat] = useState<ChatEntry[]>([])
  const [focus, setFocus] = useState<PaneRef | null>(null)

  const merge = (entries: ChatEntry[] | null | undefined) =>
    entries && setChat((c) => {
      const byId = new Map(c.map((e) => [e.id, e]))
      entries.forEach((e) => byId.set(e.id, e))
      return [...byId.values()].sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1)))
    })

  useEffect(() => {
    Backend.Chat().then(merge)
    Backend.Focus().then((f) => f && setFocus(f))
    const offs = [
      on<ChatEntry>(EV.Chat, (e) => merge([e])),
      on<PaneRef>(EV.Focus, setFocus),
    ]
    return () => offs.forEach((f) => f())
  }, [])

  const open = selected && !selected.session
    ? agents.find((a) => a.target === selected.target && a.namespace === selected.namespace && a.name === selected.agent)
    : undefined

  return (
    <>
      <header class="topbar">
        <div class="topbar-left"><Brand /><ModeBadge mode={info.mode} /></div>
        <button class="link-btn" onClick={onSettings}><SlidersIcon />Settings</button>
      </header>
      <div class="main">
        <Sidebar agents={agents} selected={selected} onSelect={setSelected} onNewAgent={onNewAgent} />
        {open ? (
          <AgentScreen key={`${open.target}/${open.namespace}/${open.name}`} agent={open} onOpen={setSelected} />
        ) : selected && !selected.session ? (
          <section class="middle"><p class="note">{selected.agent} isn't there any more.</p></section>
        ) : selected ? (
          <Direct agent={agents.find((a) => a.target === selected.target && a.namespace === selected.namespace && a.name === selected.agent)} key={`${selected.target}/${selected.namespace}/${selected.agent}/${selected.session}`} pane={selected} onAgent={() => setSelected({ ...selected, session: '' })} />
        ) : (
          <>
            <ShalomChat info={info} chat={chat} merge={merge} hasAgents={agents.length > 0} onNewAgent={onNewAgent} onAgent={setSelected} />
            <Live focus={focus} />
          </>
        )}
      </div>
    </>
  )
}

function Sidebar({ agents, selected, onSelect, onNewAgent }: {
  agents: AgentView[]; selected: PaneRef | null; onSelect: (p: PaneRef | null) => void; onNewAgent: () => void
}) {
  const targets = new Set(agents.map((a) => a.target))
  return (
    <nav class="sidebar" aria-label="Shalom and your agents">
      <button class="shalom-item" aria-current={selected === null} onClick={() => onSelect(null)}>
        <Logo size={36} label="" />
        <span><b>Shalom</b><span>Talks to all your agents</span></span>
      </button>
      <div class="side-label">
        <span>Or talk to one directly</span>
        <button class="icon-btn" aria-label="New agent" title="New agent" onClick={onNewAgent}>+</button>
      </div>
      {agents.length === 0 && <div class="side-empty">No agents yet.</div>}
      {agents.map((a, i) => (
        <div key={`${a.target}/${a.namespace}/${a.name}`}>
          <button class="agent-row" title={`See all of ${a.name}'s sessions`}
            aria-current={same(selected, { target: a.target, namespace: a.namespace, agent: a.name, session: '' })}
            onClick={() => onSelect({ target: a.target, namespace: a.namespace, agent: a.name, session: '' })}>
            <Avatar name={a.name} index={i} />
            <span class="agent-name">
              <b>{a.name}</b>
              <span>{a.programLabel}{targets.size > 1 ? ` · ${a.target}` : ''}{a.phase !== 'Ready' ? ` · ${a.phase === 'Pending' ? 'starting…' : a.phase.toLowerCase()}` : ''}</span>
            </span>
          </button>
          <div class="sessions">
            {(a.sessions ?? []).map((s) => {
              const p = { target: a.target, namespace: a.namespace, agent: a.name, session: s.name }
              return (
                <button key={s.name} class={`session-btn${s.state === 'needs-you' ? ' needs' : ''}`} aria-current={same(selected, p)} onClick={() => onSelect(p)} title={s.title}>
                  <span>{s.name}</span><StateText state={s.state} />
                </button>
              )
            })}
          </div>
        </div>
      ))}
    </nav>
  )
}

function ShalomChat({ info, chat, merge, hasAgents, onNewAgent, onAgent }: {
  info: AppInfo; chat: ChatEntry[]; merge: (e: ChatEntry[] | null) => void; hasAgents: boolean; onNewAgent: () => void; onAgent: (p: PaneRef) => void
}) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [held, setHeld] = useState(false)
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => { end.current?.scrollIntoView({ block: 'end' }) }, [chat.length])

  const send = async (e: Event) => {
    e.preventDefault()
    if (!text.trim()) return
    const t = text
    setText('')
    setBusy(true)
    merge(await Backend.Send(t))
    setBusy(false)
  }

  const pressMic = async () => {
    if (!info.settings.voice.pushToTalk) return
    setHeld(true)
    await Backend.StartListening('ptt')
    const up = async () => {
      removeEventListener('pointerup', up)
      setHeld(false)
      merge(await Backend.StopListening())
    }
    addEventListener('pointerup', up)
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
    <button class="route-chip" title="Show it live" onClick={() => Backend.SetFocus({ target: r.target, namespace: r.namespace, agent: r.agent, session: r.session })}>
      {r.dir === 'from' ? '←' : '→'} {r.agent} · {r.session}
    </button>
  )

  return (
    <section class="middle" aria-label="Talking to Shalom">
      <div class="middle-head">
        <h1>Shalom</h1>
        <span>Say or type anything. Shalom sends it to the right agent and tells you what came back.</span>
      </div>
      <div class="chat selectable" aria-live="polite">
        {chat.length === 0 && (
          <div class="shalom-says">
            <span class="muted">{hasAgents ? `Shalom is ready, on ${info.modelName}.` : 'Targets are ready. Create your first agent.'}</span>
            {!hasAgents && <div><button class="btn btn-primary" onClick={onNewAgent}>Create an agent</button></div>}
          </div>
        )}
        {chat.map((e) => e.role === 'you' ? (
          <div class="bubble-me" key={e.id}>{e.text}</div>
        ) : (
          <div class="shalom-says" key={e.id}>
            {e.route && tag(e.route)}
            <span>{e.text}</span>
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
        {busy && <div class="shalom-says"><span class="muted">…</span></div>}
        <div ref={end} />
      </div>
      <form class="composer" onSubmit={send}>
        <label for="sh-msg" class="sr-only">Message Shalom</label>
        <input id="sh-msg" class="input" value={text} onInput={(e) => setText(e.currentTarget.value)} placeholder="Message Shalom, or say “Hey Shalom”" autoComplete="off" />
        {info.settings.voice.liveCall && (
          <button type="button" class="call-btn" aria-label="Start a live call with Shalom" title="Live call" onClick={() => Backend.StartListening('call')}><PhoneIcon /></button>
        )}
        <button type="button" class={`mic${held ? ' held' : ''}`} aria-label="Hold to talk to Shalom" title={info.settings.voice.pushToTalk ? 'Hold to talk' : 'Push to talk is off in Settings › Voice'}
          disabled={!info.settings.voice.pushToTalk} onPointerDown={pressMic}><MicIcon /></button>
      </form>
    </section>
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

function Term({ out, empty }: { out: PaneOutput | null; empty: string }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => { if (ref.current) ref.current.scrollTop = ref.current.scrollHeight }, [out?.lines?.length])
  return (
    <div class="term selectable" ref={ref}>
      {!out && <span class="term-empty">{empty}</span>}
      {out?.error && <span class="err">{out.error}</span>}
      {(out?.lines ?? []).map((l, i) => <div key={i} class={lineClass(l)}>{l || ' '}</div>)}
    </div>
  )
}

function Live({ focus }: { focus: PaneRef | null }) {
  const out = usePane(focus, 60)
  return (
    <aside class="live" aria-label="Live pane">
      <span class="live-label">{focus ? `Live · ${focus.agent} / ${focus.session}` : 'Live'}</span>
      <Term out={out} empty="Nothing live yet. Whatever Shalom sends shows here." />
      <span class="live-note">Whatever Shalom just sent shows here, live. Ask for any pane (“show me builder's test output”) and Shalom brings it here.</span>
    </aside>
  )
}

function Direct({ pane, agent, onAgent }: { pane: PaneRef; agent?: AgentView; onAgent: () => void }) {
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [sent, setSent] = useState<string[]>([]) // sent, not in the transcript yet
  const [choice, setChoice] = useState<'chat' | 'term' | null>(null)
  const talk = useConversation(pane)
  // A session the program keeps no record of only has its terminal.
  const noChat = !!talk && !talk.error && !talk.available
  const view = noChat ? 'term' : choice ?? 'chat'
  const send = async (e: Event) => {
    e.preventDefault()
    const t = text.trim()
    if (!t) return
    setError('')
    setText('')
    if (!t.startsWith('/')) setSent((s) => [...s, t]) // the program's own commands aren't part of the chat
    try { await Backend.SendDirect(pane, t) } catch (err) {
      setError(errText(err))
      setText(t)
      setSent((s) => s.filter((x) => x !== t))
    }
  }
  const answer = async (approve: boolean) => {
    setError('')
    try { await Backend.AnswerSession(pane, approve) } catch (err) { setError(errText(err)) }
  }
  return (
    <section class="middle" aria-label={`${pane.agent} · ${pane.session}`}>
      <div class="agent-head">
        <div class="middle-head">
          <button class="back-btn" onClick={onAgent}>← All of {pane.agent}'s sessions</button>
          <h1>{pane.agent} · {pane.session} {talk?.state && <StateText state={talk.state} />}</h1>
          <span>Straight to this session, without Shalom.</span>
        </div>
        <div class="seg" role="group" aria-label="View">
          <button aria-pressed={view === 'chat'} disabled={noChat} title={noChat ? 'This session keeps no conversation to show' : undefined} onClick={() => setChoice('chat')}>Chat</button>
          <button aria-pressed={view === 'term'} onClick={() => setChoice('term')}>Terminal</button>
        </div>
      </div>
      {agent && <SignInCard agent={agent} />}
      {view === 'chat'
        ? <SessionChat talk={talk} agent={pane.agent} sent={sent} onSeen={setSent} onAnswer={answer} />
        : <DirectTerm pane={pane} />}
      {error && <p class="form-error" role="alert">{error}</p>}
      <form class="composer" onSubmit={send}>
        <label for="direct-msg" class="sr-only">Message {pane.agent}</label>
        <input id="direct-msg" class="input" value={text} onInput={(e) => setText(e.currentTarget.value)} placeholder={`Message ${pane.agent} · ${pane.session}`} autoComplete="off" />
      </form>
    </section>
  )
}

function DirectTerm({ pane }: { pane: PaneRef }) {
  const out = usePane(pane, 200)
  return <div class="direct"><Term out={out} empty="Connecting…" /></div>
}
