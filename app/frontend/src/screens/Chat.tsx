// A session as a chat: messages, the tools used, and the question it is waiting on.
import { Ask } from '../ask'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { Backend } from '../api'
import type { Conversation, File, Message, PaneRef } from '../api'
import { Markdown } from '../markdown'
import { FileCard } from './Files'
import { Stopped } from './Stopped'
import { RunIn } from './Run'
import { said } from './Pictures'
import { Clock, OpenThere, errText, took } from './common'

export function useConversation(p: PaneRef, every = 1000): Conversation | null {
  const [talk, setTalk] = useState<Conversation | null>(null)
  useEffect(() => {
    let alive = true
    let timer = 0
    const tick = async () => {
      let c: Conversation | null = null
      try { c = await Backend.Conversation(p) } catch (e) { c = { available: false, messages: [], files: [], state: '', error: errText(e) } }
      if (!alive) return
      // A failed read keeps what was there and says so.
      setTalk((old) => (c!.error && old ? { ...old, error: c!.error } : c))
      timer = window.setTimeout(tick, every)
    }
    tick()
    return () => { alive = false; clearTimeout(timer) }
  }, [])
  return talk
}

export const squash = (s: string) => s.replace(/\s+/g, ' ').trim()

export function SessionChat({ pane, own, talk, agent, sent, late, onSeen, onAnswer, onNow }: {
  pane: PaneRef; own: boolean; talk: Conversation | null; agent: string; onNow?: (text: string) => void; sent: string[]; late?: string[]
  onSeen: (update: (s: string[]) => string[]) => void; onAnswer: (approve: boolean) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const known = useRef(-1) // your messages in the transcript, last time
  const msgs = talk?.messages ?? []

  // Each new message of yours in the transcript stands for the oldest one still marked as sending.
  const mine = msgs.filter((m) => m.role === 'you')
  useEffect(() => {
    if (!talk) return
    const fresh = (known.current < 0 ? (sent.length ? mine.slice(-sent.length) : []) : mine.slice(known.current)).map((m) => squash(m.text))
    known.current = mine.length
    if (fresh.length) onSeen((s) => s.filter((x) => {
      const i = fresh.indexOf(squash(x))
      if (i >= 0) fresh.splice(i, 1)
      return i < 0
    }))
  }, [mine.length, !talk])

  const last = msgs[msgs.length - 1]
  useLayoutEffect(() => {
    if (stick.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [msgs.length, last?.text, sent.length, talk?.state, talk?.ask])
  // What you send always shows, wherever you had scrolled.
  useLayoutEffect(() => {
    if (sent.length && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [sent.length])

  return (
    <div class="talklog selectable" ref={box} aria-live="polite"
      onScroll={(e) => { const b = e.currentTarget; stick.current = b.scrollHeight - b.scrollTop - b.clientHeight < 40 }}>
      {!talk && <span class="muted">Reading the conversation…</span>}
      {talk && msgs.length === 0 && sent.length === 0 && !talk.error && talk.state !== 'needs-you' &&
        <span class="muted">Nothing said yet. Send {agent} its first message.</span>}
      {rows(pane, own, msgs, talk?.files ?? [], talk?.state !== 'running')}
      {sent.map((t, i) => <div key={`s${i}`} class="bubble-me sending">{said(pane, t, (x) => x)}{own && talk?.state === 'running' && <span class="when">{late?.includes(t) ? 'Waits until it’s done' : 'It reads this at its next step'}</span>}{onNow && own && talk?.state === 'running' && late?.includes(t) && <button class="btn btn-outline btn-sm send-now" title="It reads this at its next step, without waiting" onClick={() => onNow(t)}>Send now</button>}</div>)}
      {talk?.state === 'running' && <Working since={begun(last)} />}
      {talk?.state === 'needs-you' && !talk.ask?.startsWith('sign in:') && (
        <div class="ask-card">
          <Ask text={talk.ask || `${agent} is waiting for your answer.`} />
          {talk.askThere ? <OpenThere pane={pane} /> : <div class="ask-actions">
            <button class="btn btn-dawn" onClick={() => onAnswer(true)}>Approve</button>
            <button class="btn btn-outline" onClick={() => onAnswer(false)}>Not yet</button>
          </div>}
        </div>
      )}
      {talk?.state === 'failed' && <span class="err">{talk.ask || 'This session failed.'}</span>}
      {talk?.error && <span class="err">Can't read it right now: {talk.error}</span>}
    </div>
  )
}

// The files to look at that a message names; the newest message that names one has its card.
function cards(msgs: Message[], files: File[]): Map<string, File[]> {
  const at = new Map<string, File[]>()
  for (const f of files) {
    if (!f.listed) continue
    const m = [...msgs].reverse().find((x) => x.role === 'agent' && (x.text.includes(f.path) || x.text.includes(f.name)))
    if (m) at.set(m.id, [...(at.get(m.id) ?? []), f])
  }
  return at
}

// When the agent was given what it is working on; 0 when that isn't known.
const begun = (m?: Message) => (m?.at ? Date.parse(m.at) - (m.role === 'you' ? 0 : m.took ?? 0) : 0)

function Working({ since }: { since: number }) {
  const [now, setNow] = useState(Date.now())
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(t) }, [])
  return <span class="working">Working…{since > 0 && now - since >= 1000 && ` ${took(Math.floor((now - since) / 1000) * 1000).replace('.0', '')}`}</span>
}

// The last message of an answer says how long it took: you speak next, it was given something new, or it is over.
const isLast = (msgs: Message[], i: number, over: boolean) => {
  const m = msgs[i], next = msgs[i + 1]
  return !!m.took && (next ? next.role === 'you' || next.role === 'note' || (next.took ?? 0) < m.took : over)
}

// A note of the Claude app that was sent along with your words is shown as one, not in full.
const yours = (text: string) => text.split(/<(?:side-sessions|ci-monitor)-event>[\s\S]*?<\/(?:side-sessions|ci-monitor)-event>/)
  .flatMap((t, i) => i ? [<span key={i} class="app-note inline">a note from the Claude app</span>, t] : [t])

function rows(pane: PaneRef, own: boolean, msgs: Message[], files: File[], over: boolean): ComponentChildren[] {
  const show = cards(msgs, files)
  const out: ComponentChildren[] = []
  // The last one stopped is open until you've gone on to other things.
  const fresh = msgs.map((m, i) => (m.role === 'you' ? i : -1)).filter((i) => i >= 0).slice(-2)[0] ?? 0
  const stopped = msgs.reduce((at, m, i) => (m.blocked && i > fresh ? i : at), -1)
  for (let i = 0; i < msgs.length; i++) {
    const m = msgs[i]
    if (m.role === 'tool') {
      const from = i
      while (msgs[i + 1]?.role === 'tool') i++
      out.push(<Tools key={msgs[from].id} used={msgs.slice(from, i + 1)} />)
    } else if (m.blocked) out.push(<Stopped key={m.id} pane={pane} id={m.id} what={m.blocked} open={i === stopped} />)
    else if (m.role === 'note') out.push(<div key={m.id} class="app-note">{m.text}<Clock at={m.at} /></div>)
    else if (m.role === 'you') out.push(<div key={m.id} class="bubble-me">{said(pane, m.text, yours)}<Clock at={m.at} /></div>)
    else {
      out.push(<RunIn.Provider key={m.id} value={own ? { pane, id: m.id } : null}><Markdown text={m.text} /></RunIn.Provider>)
      for (const f of (show.get(m.id) ?? []).slice(0, 4)) out.push(<FileCard key={`${m.id}-${f.path}`} file={f} />)
    }
    if (isLast(msgs, i, over)) out.push(<span key={`${msgs[i].id}-t`} class="times"><Clock at={msgs[i].at} /> · Took {took(msgs[i].took!)}</span>)
  }
  return out
}

function Tools({ used }: { used: Message[] }) {
  const ran = used.filter((m) => /^(Execute|Shell|Bash)\b/.test(m.text)).length
  const other = used.length - ran
  const n = (k: number, one: string) => `${k} ${one}${k > 1 ? 's' : ''}`
  const label = [ran && `Ran ${n(ran, 'command')}`, other && `${ran ? 'used' : 'Used'} ${n(other, 'tool')}`].filter(Boolean).join(', ')
  return (
    <details class="tools-used">
      <summary>{label}</summary>
      <ul>{used.map((m) => <li key={m.id}>{m.text}</li>)}</ul>
    </details>
  )
}
