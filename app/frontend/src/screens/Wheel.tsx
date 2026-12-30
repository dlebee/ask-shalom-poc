// What you can do with a robot in 3D, in a ring around it, once you click it.
import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AppInfo, PaneRef, SessionView } from '../api'
import { ChatIcon, CheckIcon, DotsIcon, ForkIcon, MicIcon, PenIcon, SnoozeIcon } from '../icons'
import type { Spot } from '../space'
import { shownState } from '../workspaces'
import { askLine } from '../ask'
import { canBeDone } from './Archive'
import { useConversation } from './Chat'
import { OwnerMark } from './Owner'
import { Composer } from './Composer'
import { errText, modelWords } from './common'

type Option = { key: string; label: string; icon: ComponentChildren; act: (e: MouseEvent) => void; hi?: boolean; off?: string }

// The words of a message without its Markdown, for a line or two of it.
const plain = (t: string) => t.replace(/\[picture, open it to see it: [^\]]*\]/g, '(a picture)').replace(/```[\s\S]*?(```|$)/g, ' ').replace(/<[^>]*>/g, ' ').replace(/!?\[([^\]\n]*)\]\([^)]*\)/g, '$1').replace(/^\s*(#{1,6}|>|[-*•]|\d+[.)])\s+/gm, '').replace(/[*`|]+/g, '').replace(/\s+/g, ' ').trim()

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

// followRobot keeps the ring around its robot, and all of it in the window. It gives how far off the robot that is.
export function followRobot(el: HTMLElement, { body: b }: Spot, wide: number, high: number) {
  const half = Math.min(90, Math.hypot(b.r - b.l, b.b - b.t) / 2), r = Math.max(80, half + 38)
  const card = el.dataset.saying === 'yes', side = card ? 180 : r + 44, below = card ? half + 180 : r + 210
  const keep = (at: number, from: number, to: number) => Math.max(from, Math.min(Math.max(from, to), at))
  const mx = (b.l + b.r) / 2, my = (b.t + b.b) / 2, x = keep(mx, side, wide - side), y = keep(my, card ? half + 8 : r + 40, high - below)
  el.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`
  el.style.setProperty('--r', `${r.toFixed(0)}px`)
  el.style.setProperty('--half', `${half.toFixed(0)}px`)
  el.style.visibility = 'visible'
  return { x: x - mx, y: y - my }
}

export function Wheel({ of, info, pane, s, doing, forks, forksOpen, onForks, onOpen, onDone, onMore, onSnooze, onModel, onClose }: {
  of: { current: HTMLDivElement | null }; info: AppInfo; pane: PaneRef; s: SessionView; doing: string; forks: number; forksOpen: boolean
  onForks: () => void; onOpen: () => void; onDone: () => void; onMore: (e: MouseEvent) => void; onSnooze: (e: MouseEvent) => void; onModel: () => void; onClose: () => void
}) {
  const [saying, setSaying] = useState<'' | 'talk' | 'write'>('')
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const first = useRef<HTMLButtonElement>(null)
  const alive = useRef(true)
  useEffect(() => { first.current?.focus({ preventScroll: true }); return () => { alive.current = false } }, [])
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [onClose])
  useEffect(() => { if (saying === 'write') of.current?.querySelector('textarea')?.focus() }, [saying])

  const send = async (t: string) => {
    if (busy) return
    setBusy(true)
    setError('')
    try { await Backend.SendDirect(pane, t); if (alive.current) onClose() } catch (e) { if (alive.current) { setError(errText(e)); setBusy(false) } }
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
  const talk = useConversation(pane, 1500)
  const raw = (role: string) => [...(talk?.messages ?? [])].reverse().find((m) => m.role === role)?.text ?? ''
  const last = (role: string) => plain(raw(role)).slice(0, 400)
  const is = verdict(s, raw('agent'))
  const said = asks && talk?.ask ? plain(askLine(talk.ask)) : last('agent'), asked = last('you')
  const options: Option[] = [
    { key: 'talk', label: 'Talk', icon: <MicIcon />, act: () => setSaying('talk'), off: info.settings.voice.pushToTalk ? undefined : 'Click to talk is off in Settings › Voice' },
    { key: 'open', label: asks ? 'Answer' : 'Open', icon: <ChatIcon />, act: () => { onClose(); onOpen() }, hi: asks },
    ...(forks > 0 ? [{ key: 'forks', label: forksOpen ? 'Hide forks' : `${forks} ${forks === 1 ? 'fork' : 'forks'}`, icon: <ForkIcon />, act: () => { onClose(); onForks() } }] : []),
    { key: 'more', label: 'More', icon: <DotsIcon />, act: (e) => { onClose(); onMore(e) } },
    ...(canBeDone(s) ? [{ key: 'done', label: 'Done', icon: <CheckIcon />, act: () => { onClose(); onDone() } }] : []),
    { key: 'snooze', label: 'Snooze', icon: <SnoozeIcon />, act: (e) => { onClose(); onSnooze(e) } },
    { key: 'write', label: 'Write', icon: <PenIcon />, act: () => setSaying('write') },
  ]
  return (
    <div class="wheel" ref={of} data-saying={saying ? 'yes' : 'no'} style={{ visibility: 'hidden' }}>
      {!saying ? (
        <div role="menu" aria-label={`${s.name}: what to do`}>
          <div class="wheel-ring" />
          {options.map((o, i) => {
            const a = (i / options.length) * 2 * Math.PI
            return (
              <button key={o.key} ref={i === 0 ? first : undefined} role="menuitem" class={`wheel-btn${o.hi ? ' hi' : ''}`} disabled={!!o.off} title={o.off} onClick={o.act}
                style={{ '--x': Math.sin(a).toFixed(4), '--y': (-Math.cos(a)).toFixed(4) }}>{o.icon}<span>{o.label}</span></button>
            )
          })}
          <div class="wheel-name"><b><OwnerMark of={s.owner} />{s.name}</b>
            <div class={`wheel-now is-${is.how}`} aria-live="polite">
              <span class="wheel-is">{is.text}</span>
              {!['Ready', 'Asleep', 'Failed', s.waiting ? '' : null].includes(now) && !(asks && talk?.ask) && <span class="wheel-doing">{s.state === 'running' ? `Now: ${now}` : now}</span>}
              {s.model && <button type="button" class="wheel-model" title="Change its model or effort" onClick={() => { onClose(); onModel() }}>{modelWords(s.model)} ▾</button>}
              {!talk && <span class="muted">Reading the conversation…</span>}
              {said && <p title={said}>{asks ? <b>Asks: </b> : <b>Last said: </b>}{said}</p>}
              {asked && <p class="muted one" title={asked}><b>You: </b>{asked}</p>}
            </div>
            {!says && <span class="wheel-wait">Thinking of replies…</span>}
            {!!says?.replies?.length && <div class="wheel-replies" role="group" aria-label="Suggested replies">{says.replies.map((r) => <button key={r} disabled={busy} title="Send this. Suggested by the model on this Mac" onClick={() => send(r)}>{r}</button>)}</div>}
            {error && <span class="err" role="alert">{error}</span>}
          </div>
        </div>
      ) : (
        <div class="wheel-card" role="dialog" aria-label={`Message ${s.name}`}>
          <div class="wheel-to"><span>To <b>{s.name}</b></span><button class="icon-btn" aria-label="Close" title="Close" onClick={onClose}>×</button></div>
          <Composer key={saying} info={info} to={pane} placeholder="What should it do?" text={text} setText={setText} onSend={send} listen={saying === 'talk'} noCall />
          {error && <p class="form-error" role="alert">{error}</p>}
          {text.trim() && <button class="btn btn-hi" disabled={busy} onClick={() => send(text.trim())}>{busy ? 'Sending…' : 'Send'}</button>}
        </div>
      )}
    </div>
  )
}
