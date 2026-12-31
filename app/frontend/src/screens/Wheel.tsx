// What you can do with a robot in 3D, in a ring around it, once you click it.
import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AppInfo, PaneRef, SessionView } from '../api'
import { ChatIcon, CheckIcon, DotsIcon, ForkIcon, MicIcon, PenIcon, SnoozeIcon } from '../icons'
import type { Spot } from '../space'
import { shownState } from '../workspaces'
import { canBeDone } from './Archive'
import { SessionChat, squash, useConversation } from './Chat'
import { Files } from './Files'
import { OwnerMark } from './Owner'
import { Composer } from './Composer'
import { errText, modelWords } from './common'

type Option = { key: string; label: string; icon: ComponentChildren; act: (e: MouseEvent) => void; hi?: boolean; off?: string }

// What it means for you, before anything else: does it need you or not.
function verdict(s: SessionView, last: string): { how: 'you' | 'busy' | 'calm' | 'bad'; text: string } {
  if (s.state === 'needs-you') return { how: 'you', text: 'Needs your answer' }
  if (s.waiting) return { how: 'you', text: 'Waiting for you' }
  if (s.unseen) return { how: 'calm', text: 'Finished. You haven’t seen its answer yet' }
  if (s.state === 'running') return { how: 'busy', text: 'Working, nothing needed from you' }
  if (s.state === 'failed') return { how: 'bad', text: 'Failed' }
  if (s.waitsOn?.length) return { how: 'busy', text: 'Waiting for another session, not for you' }
  if (s.helpers?.length) return { how: 'busy', text: 'Waiting for its sub-agents, not for you' }
  const end = last.trim().split(/\n\s*\n/).pop() ?? ''
  if (/\?[\s*_"”)]*$/.test(end)) return { how: 'you', text: 'Stopped with a question for you' }
  return { how: 'calm', text: 'Stopped, nothing needed from you' }
}

// followRobot keeps the ring around its robot with the session's small window beside it, or under it without the room for
// that, and all of it in the view. It gives how far off the robot that is.
export function followRobot(el: HTMLElement, { body: b }: Spot, wide: number, high: number) {
  const half = Math.min(90, Math.hypot(b.r - b.l, b.b - b.t) / 2), r = Math.max(80, half + 38), side = r + 44
  const keep = (at: number, from: number, to: number) => Math.max(from, Math.min(Math.max(from, to), at))
  const mx = (b.l + b.r) / 2, my = (b.t + b.b) / 2, w = Math.min(460, wide - 16)
  const right = keep(mx, side, wide - side - w - 8), left = keep(mx, side + w + 8, wide - side), beside = wide >= 2 * side + w + 8
  // Where it was put it stays: the robot moves a little while you read.
  if (!beside) el.dataset.at = 'under'
  else if (!el.dataset.at || el.dataset.at === 'under') el.dataset.at = Math.abs(right - mx) <= Math.abs(left - mx) ? 'right' : 'left'
  const at = el.dataset.at, h = at === 'under' ? keep(high - 2 * side - 16, 190, 340) : keep(high - 24, 190, 430)
  const x = at === 'right' ? right : at === 'left' ? left : keep(mx, side, wide - side)
  const y = keep(my, r + 40, high - (at === 'under' ? side + h + 8 : r + 40))
  const wx = at === 'right' ? side : at === 'left' ? -side - w : keep(-w / 2, 8 - x, wide - w - 8 - x), wy = at === 'under' ? side : keep(-h / 2, 8 - y, high - h - 12 - y)
  el.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`
  for (const [k, v] of Object.entries({ r, w, h, wx, wy })) el.style.setProperty(`--${k}`, `${v.toFixed(0)}px`)
  el.style.visibility = 'visible'
  return { x: x - mx, y: y - my }
}

const drafts = new Map<string, string>() // what you were writing to a session when its window went away

export function Wheel({ of, info, pane, own, s, doing, forks, forksOpen, onForks, onOpen, onDone, onMore, onSnooze, onModel, onClose }: {
  of: { current: HTMLDivElement | null }; info: AppInfo; pane: PaneRef; own: boolean; s: SessionView; doing: string; forks: number; forksOpen: boolean
  onForks: () => void; onOpen: (file?: string) => void; onDone: () => void; onMore: (e: MouseEvent) => void; onSnooze: (e: MouseEvent) => void; onModel: () => void; onClose: () => void
}) {
  const id = `${pane.target}/${pane.namespace}/${pane.agent}/${pane.session}`
  const [talks, setTalks] = useState(0) // each time you pressed Talk
  const [typing, setTyping] = useState(1)
  const [text, write] = useState(drafts.get(id) ?? '')
  const setText = (t: string) => { drafts.set(id, t); write(t) }
  const [error, setError] = useState('')
  const [sent, setSent] = useState<string[]>([]) // not in the conversation yet
  const [late, setLate] = useState<string[]>([]) // of those, the ones for when it is done
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [onClose])

  const tried = (p: Promise<unknown>) => { setError(''); return p.catch((e) => { setError(errText(e)); throw e }) }
  const send = (t: string, later = false) => {
    setText('')
    setLate((l) => (later ? [...l, t] : l.filter((x) => x !== t)))
    if (!t.startsWith('/')) setSent((l) => [...l, t]) // the program's own commands aren't part of the chat
    tried(later ? Backend.SendLater(pane, t) : Backend.SendDirect(pane, t)).catch(() => { setText(t); setSent((l) => l.filter((x) => x !== t)) })
  }
  const asks = shownState(s) === 'needs-you'
  // Where it stands and what you could answer, by a model on this Mac. Without one there is just what we know.
  const [says, setSays] = useState<{ status?: string; replies?: string[] | null } | null>(null)
  useEffect(() => {
    setSays(null)
    if (s.state === 'running' || s.state === 'needs-you') return setSays({})
    let on = true
    Backend.Suggest(pane).then((x) => { if (on) setSays(x) }, () => { if (on) setSays({}) })
    return () => { on = false }
  }, [s.state])
  const now = s.waitsOn?.length ? doing : says?.status || doing
  const talk = useConversation(pane, 1000)
  useEffect(() => { if (s.unseen && talk && document.hasFocus()) void Backend.Seen(pane) }, [s.unseen, !talk])
  const is = verdict(s, [...(talk?.messages ?? [])].reverse().find((m) => m.role === 'agent')?.text ?? '')
  const kept = (talk?.sent ?? []).filter((x) => !sent.some((t) => squash(t) === squash(x.text)))
  const noChat = !own && !!talk && !talk.error && !talk.available
  const options: Option[] = [
    { key: 'talk', label: 'Talk', icon: <MicIcon />, act: () => setTalks((n) => n + 1), off: info.settings.voice.pushToTalk ? undefined : 'Click to talk is off in Settings › Voice' },
    { key: 'open', label: asks ? 'Answer' : 'Open', icon: <ChatIcon />, act: () => { onClose(); onOpen() }, hi: asks },
    ...(forks > 0 ? [{ key: 'forks', label: forksOpen ? 'Hide forks' : `${forks} ${forks === 1 ? 'fork' : 'forks'}`, icon: <ForkIcon />, act: () => { onClose(); onForks() } }] : []),
    { key: 'more', label: 'More', icon: <DotsIcon />, act: (e) => { onClose(); onMore(e) } },
    ...(canBeDone(s) ? [{ key: 'done', label: 'Done', icon: <CheckIcon />, act: () => { onClose(); onDone() } }] : []),
    { key: 'snooze', label: 'Snooze', icon: <SnoozeIcon />, act: (e) => { onClose(); onSnooze(e) } },
    { key: 'write', label: 'Write', icon: <PenIcon />, act: () => setTyping((n) => n + 1) },
  ]
  return (
    <div class="wheel" ref={of} style={{ visibility: 'hidden' }}>
      <div role="menu" aria-label={`${s.name}: what to do`}>
        <div class="wheel-ring" />
        {options.map((o, i) => {
          const a = (i / options.length) * 2 * Math.PI
          return (
            <button key={o.key} role="menuitem" class={`wheel-btn${o.hi ? ' hi' : ''}`} disabled={!!o.off} title={o.off} onClick={o.act}
              style={{ '--x': Math.sin(a).toFixed(4), '--y': (-Math.cos(a)).toFixed(4) }}>{o.icon}<span>{o.label}</span></button>
          )
        })}
      </div>
      <section class={`wheel-win is-${is.how}`} aria-label={`Conversation with ${s.name}`}>
        <header>
          <b title={s.name}><OwnerMark of={s.owner} />{s.name}</b>
          {s.model && <button type="button" class="wheel-model" title="Change its model or effort" onClick={() => { onClose(); onModel() }}>{modelWords(s.model)} ▾</button>}
          <button class="icon-btn" aria-label="Close" title="Close" onClick={onClose}>×</button>
        </header>
        <div class="wheel-is" aria-live="polite"><span>{is.text}</span>
          {!['Ready', 'Asleep', 'Failed', s.waiting ? '' : null].includes(now) && !asks && <span class="wheel-doing" title={now}>{now}</span>}</div>
        {noChat ? <p class="muted">This session keeps no conversation. Open it to see its terminal.</p>
          : <Files.Provider value={{ files: talk?.files ?? [], open: (path) => { onClose(); onOpen(path) } }}><SessionChat pane={pane} own={own} talk={talk} agent={pane.agent} sent={[...sent, ...kept.map((x) => x.text)]} late={[...late, ...kept.filter((x) => x.later).map((x) => x.text)]} onSeen={setSent}
              onNow={(t) => { tried(Backend.SendNow(pane, t)).then(() => setLate((l) => l.filter((x) => x !== t)), () => {}) }} onAnswer={(yes) => { tried(Backend.AnswerSession(pane, yes)).catch(() => {}) }} /></Files.Provider>}
        {!says && <span class="wheel-wait">Thinking of replies…</span>}
        {!!says?.replies?.length && !sent.length && <div class="wheel-replies" role="group" aria-label="Suggested replies">{says.replies.map((r) => <button key={r} title="Send this. Suggested by the model on this Mac" onClick={() => send(r)}>{r}</button>)}</div>}
        {error && <p class="form-error" role="alert">{error}</p>}
        <Composer key={talks} info={info} to={pane} typing={typing} placeholder={`Message ${s.name}`} text={text} setText={setText} onSend={(t) => send(t)} listen={talks > 0}
          onLater={own && talk?.state === 'running' ? (t) => send(t, true) : undefined} />
      </section>
    </div>
  )
}
