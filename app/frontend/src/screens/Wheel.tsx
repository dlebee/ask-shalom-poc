// What you can do with a robot in 3D, in a ring around it, once you click it.
import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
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

// How big you like the small window. It gets less where the view has no room for that.
const usual = { w: 460, h: 430 }, least = { w: 320, h: 200 }
let liked = usual
try { liked = { ...usual, ...JSON.parse(localStorage.getItem('wheel.size') ?? '{}') } } catch { /* the usual one */ }
const pins = new WeakMap<HTMLElement, { l: number; t: number }>() // once you size it: where its top left corner stays

const keep = (at: number, from: number, to: number) => Math.max(from, Math.min(Math.max(from, to), at))

// followRobot keeps the ring around its robot with the session's small window beside it, or under it without the room for
// that, and all of it in the view. It gives how far off the robot that is.
export function followRobot(el: HTMLElement, { body: b }: Spot, wide: number, high: number) {
  const half = Math.min(90, Math.hypot(b.r - b.l, b.b - b.t) / 2), r = Math.max(80, half + 38), side = r + 44
  const mx = (b.l + b.r) / 2, my = (b.t + b.b) / 2, pin = pins.get(el), room = wide - 2 * side - 16
  const spare = (w: number) => Math.min(260, Math.max(0, room - w)) // left free on the right, to make it wider
  // Where it was put it stays: the robot moves a little while you read.
  if (room < usual.w && !pin) el.dataset.at = 'under'
  else if (!el.dataset.at || el.dataset.at === 'under' && !pin) {
    const w = Math.min(liked.w, room), grow = spare(w)
    el.dataset.at = Math.abs(keep(mx, side, wide - side - w - 8 - grow) - mx) <= Math.abs(keep(mx, side + w + 8, wide - side - grow) - mx) ? 'right' : 'left'
  }
  const at = el.dataset.at, under = at === 'under'
  let w = keep(liked.w, least.w, under ? wide - 16 : room), h = keep(liked.h, least.h, under ? high - 2 * side - 16 : high - 24)
  if (pin) {
    w = keep(liked.w, least.w, wide - pin.l - 8 - (at === 'left' ? 2 * side : 0))
    h = keep(liked.h, least.h, high - pin.t - 12)
  }
  let x = at === 'right' ? keep(mx, side, wide - side - w - 8 - spare(w)) : at === 'left' ? keep(mx, side + w + 8, wide - side - spare(w)) : keep(mx, side, wide - side)
  const y = keep(my, r + 40, high - (under ? side + (pin ? least.h : h) + 8 : r + 40))
  if (pin && !under) x = at === 'right' ? pin.l - side : pin.l + w + side // the ring makes room, or stays
  const wx = pin ? pin.l - x : at === 'right' ? side : at === 'left' ? -side - w : keep(-w / 2, 8 - x, wide - w - 8 - x)
  const wy = pin ? pin.t - y : under ? side : keep(-h / 2, 8 - y, high - h - 12 - y)
  el.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`
  for (const [k, v] of Object.entries({ r, w, h, wx, wy })) el.style.setProperty(`--${k}`, `${v.toFixed(0)}px`)
  el.style.visibility = 'visible'
  return { x: x - mx, y: y - my }
}

// Corner makes the small window bigger or smaller, by its bottom right corner.
function Corner({ of }: { of: { current: HTMLDivElement | null } }) {
  const from = useRef<{ x: number; y: number; w: number; h: number } | null>(null)
  const win = () => of.current!.querySelector<HTMLElement>('.wheel-win')!
  const hold = () => {
    const a = win().getBoundingClientRect(), b = of.current!.parentElement!.getBoundingClientRect()
    if (!pins.has(of.current!)) pins.set(of.current!, { l: a.left - b.left, t: a.top - b.top })
    return a
  }
  const size = (w: number, h: number) => { liked = { w: Math.round(Math.max(least.w, w)), h: Math.round(Math.max(least.h, h)) }; of.current!.dataset.size = `${liked.w} ${liked.h}` }
  const save = () => { // what fitted, not how far the mouse went
    const a = win()
    size(a.offsetWidth, a.offsetHeight)
    localStorage.setItem('wheel.size', JSON.stringify(liked))
  }
  const keys: Record<string, [number, number]> = { ArrowLeft: [-20, 0], ArrowRight: [20, 0], ArrowUp: [0, -20], ArrowDown: [0, 20] }
  return (
    <button type="button" class="wheel-corner" aria-label="Size of this window: drag, or use the arrow keys" title="Drag to make it bigger or smaller. Double-click for the usual size"
      onPointerDown={(e) => { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); const a = hold(); from.current = { x: e.clientX, y: e.clientY, w: a.width, h: a.height } }}
      onPointerMove={(e) => { const f = from.current; if (f) size(f.w + e.clientX - f.x, f.h + e.clientY - f.y) }}
      onPointerUp={() => { if (from.current) save(); from.current = null }}
      onPointerCancel={() => { from.current = null }}
      onDblClick={() => { pins.delete(of.current!); size(usual.w, usual.h); localStorage.removeItem('wheel.size') }}
      onKeyDown={(e) => { const k = keys[e.key]; if (!k) return; e.preventDefault(); const a = hold(); size(a.width + k[0], a.height + k[1]); localStorage.setItem('wheel.size', JSON.stringify(liked)) }}>
      <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M9 1 1 9M9 5.5 5.5 9" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
    </button>
  )
}

const drafts = new Map<string, string>() // what you were writing to a session when its window went away

export function Wheel({ of, info, pane, own, stops, s, doing, forks, forksOpen, onForks, onOpen, onDone, onMore, onSnooze, onModel, onClose }: {
  of: { current: HTMLDivElement | null }; info: AppInfo; pane: PaneRef; own: boolean; stops: boolean; s: SessionView; doing: string; forks: number; forksOpen: boolean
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
          : <Files.Provider value={{ files: talk?.files ?? [], open: (path) => { onClose(); onOpen(path) }, here: own ? pane : undefined }}><SessionChat pane={pane} own={own} talk={talk} agent={pane.agent} sent={[...sent, ...kept.map((x) => x.text)]} late={[...late, ...kept.filter((x) => x.later).map((x) => x.text)]} onSeen={setSent}
              onNow={(t) => { tried(Backend.SendNow(pane, t)).then(() => setLate((l) => l.filter((x) => x !== t)), () => {}) }} onAnswer={(yes) => { tried(Backend.AnswerSession(pane, yes)).catch(() => {}) }} /></Files.Provider>}
        {!says && <span class="wheel-wait">Thinking of replies…</span>}
        {!!says?.replies?.length && !sent.length && <div class="wheel-replies" role="group" aria-label="Suggested replies">{says.replies.map((r) => <button key={r} title="Send this. Suggested by the model on this Mac" onClick={() => send(r)}>{r}</button>)}</div>}
        {error && <p class="form-error" role="alert">{error}</p>}
        <Composer key={talks} info={info} to={pane} typing={typing} placeholder={`Message ${s.name}`} text={text} setText={setText} onSend={(t) => send(t)} listen={talks > 0}
          onLater={own && talk?.state === 'running' ? (t) => send(t, true) : undefined} onStop={stops ? () => Backend.StopSession(pane) : undefined} />
        <Corner of={of} />
      </section>
    </div>
  )
}
