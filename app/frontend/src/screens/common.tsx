// Small pieces shared by the screens.
import type { ComponentChildren } from 'preact'
import { createPortal } from 'preact/compat'
import { useState } from 'preact/hooks'
import { agentColor } from '../agentColor'
import { Backend } from '../api'
import type { PaneRef, Timing } from '../api'

// Scrim lies over the whole window, wherever what opens it is, with a dialog in its middle.
export function Scrim({ onClose, children }: { onClose?: () => void; children: ComponentChildren }) {
  return createPortal(<div class="scrim" onClick={(e) => { if (e.target === e.currentTarget) onClose?.() }}>{children}</div>, document.body)
}

export function ModeBadge({ mode }: { mode: string }) {
  if (mode === 'real') return null
  return <span class="mode-badge" title="ASKSHALOM_DATA: fake targets, model and voice">{mode} data</span>
}

export const stateLabel: Record<string, string> = {
  running: 'running', idle: 'ready', 'needs-you': 'needs you', done: 'ready', failed: 'failed', unseen: 'finished, not seen yet',
}

export function StateText({ state }: { state: string }) {
  return <span class={`state state-${state}`}>{stateLabel[state] ?? state}</span>
}

// The status line an agent wrote on its pane.
export function PaneNote({ note, progress, count }: { note?: string; progress?: number | null; count?: { done: number; total: number } | null }) {
  if (!note && progress == null) return null
  return (
    <div class="pane-note">
      {note && <span>{note}</span>}
      {progress != null && <span class="pane-bar" role="progressbar" aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}><i style={{ width: `${progress}%` }} /></span>}
      {progress != null && <span>{count ? `${count.done}/${count.total}` : `${progress}%`}</span>}
    </div>
  )
}

// The agent's letter in its color: big in the menu, small before its name everywhere else.
export function Avatar({ of, small }: { of: { target: string; namespace: string; name: string }; small?: boolean }) {
  return <span class={`avatar${small ? ' small' : ''}`} style={{ background: agentColor(of) }} aria-hidden="true">{of.name.slice(0, 1).toUpperCase()}</span>
}

export const agentOf = (p: { target: string; namespace: string; agent: string }) => ({ target: p.target, namespace: p.namespace, name: p.agent })

export function ago(iso: string, now: number): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return `${s} s ago`
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  if (s < 86400) return `${Math.round(s / 3600)} h ago`
  return `${Math.round(s / 86400)} d ago`
}

// 800 -> "0.8 s", 12300 -> "12 s", 65000 -> "1 min 5 s"
export function took(ms: number): string {
  if (ms < 9950) return `${(ms / 1000).toFixed(1)} s`
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s} s`
  if (s < 3600) return `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60} s` : ''}`
  return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`
}

// When something was said: the time, with the day when that isn't today.
export function Clock({ at }: { at?: string }) {
  const d = new Date(at ?? '')
  if (isNaN(d.getTime())) return null
  const time = d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  const today = d.toDateString() === new Date().toDateString()
  return <time class="clock" dateTime={at} title={d.toLocaleString()}>{today ? time : `${d.toLocaleDateString([], { weekday: 'short', day: 'numeric', month: 'short' })}, ${time}`}</time>
}

// What the routing time is made of.
function routing(t: Timing, sent: boolean) {
  const parts = [
    t.look && `${took(t.look)} seeing which agents are there`,
    t.think && `${took(t.think)} the model ${sent ? 'deciding who gets it' : 'answering'}`,
    t.pass && `${took(t.pass)} ${sent ? 'passing it on' : 'looking things up'}`,
  ].filter((x) => !!x)
  return parts.length ? parts.join('\n') : sent ? 'Shalom deciding who gets it, and passing it on' : 'Shalom thinking and answering'
}

// What an answer took, part by part: hearing you, deciding and passing it on, and the agent's own work.
export function Times({ t, sent }: { t?: Timing | null; sent: boolean }) {
  if (!t) return null
  const parts = [
    t.heard && { k: t.live ? 'Heard and understood' : 'Heard', ms: t.heard, why: t.live ? 'From when you stopped talking until GPT had worked out what you want' : 'From when you stopped talking until your words were there' },
    t.held && { k: 'held', ms: t.held, why: 'Your words were shown first, so you could take them back' },
    t.route && { k: sent ? 'routed' : 'answered', ms: t.route, why: routing(t, sent) },
    t.agent && { k: 'worked', ms: t.agent, why: 'From when the agent got it until it was done, with any wait for you' },
  ].filter((x) => !!x)
  if (!parts.length) return null
  return <span class="times">{parts.map((p, i) => <span key={p.k} title={p.why}>{i > 0 && ' · '}{i ? p.k : p.k[0].toUpperCase() + p.k.slice(1)} {took(p.ms)}</span>)}</span>
}

export function errText(e: unknown): string {
  if (e instanceof Error) return e.message
  if (typeof e === 'object' && e && 'message' in e) return String((e as { message: unknown }).message)
  return String(e)
}

const short = (n: number) => (n >= 1e6 ? `${+(n / 1e6).toFixed(1)}M` : n >= 1000 ? `${Math.round(n / 1000)}k` : String(n))

export interface Use { used: number; max?: number }

// "claude-sonnet-5-6" is Sonnet 5.6, "cursor:composer-2.5-fast" is Composer 2.5 Fast, "Grok 4.7 (high)"
// is Grok 4.7 at high effort.
export function modelName(raw = ''): { name: string; effort?: string } {
  const [, id, effort] = /^(.*?)(?: \((.+)\))?$/.exec(raw.replace(/^(ollama|cursor|claude):/, '')) ?? []
  if (!id || / /.test(id)) return { name: id ?? '', effort }
  const claude = /^(?:claude-(?=[a-z]+-\d)|(?=opus|sonnet|haiku|fable|mythos))([a-z]+)(?:-(\d+)(?:-(\d{1,2}))?)?(?:-\d{6,})?(?:\[\w+\])?$/.exec(id)
  const words = claude ? [claude[1], [claude[2], claude[3]].filter(Boolean).join('.')] : id.split(/[-:_]/)
  return { name: words.filter(Boolean).map((w) => /^(\d+b|gpt)$/.test(w) ? w.toUpperCase() : w[0].toUpperCase() + w.slice(1)).join(' '), effort }
}

// The same in words: "Opus 5.6, medium effort".
export function modelWords(raw?: string): string {
  const { name, effort } = modelName(raw)
  return [name, effort && `${effort} effort`].filter(Boolean).join(', ')
}

export function useText(c?: Use | null): string {
  if (!c || (!c.used && !c.max)) return ''
  return c.max ? `${c.used.toLocaleString()} of ${c.max.toLocaleString()} tokens used (${Math.round(Math.min(1, c.used / c.max) * 100)}%)` : `${c.used.toLocaleString()} tokens used`
}

// A model and how full its context is, in one line: a ring that fills up, amber when little is left.
export function ModelUse({ model, context }: { model?: string; context?: Use | null }) {
  const { name, effort } = modelName(model)
  const part = context?.max ? Math.min(1, context.used / context.max) : null
  return (
    <>
      {part !== null && (
        <svg class={`ring${part > .8 ? ' full' : ''}`} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="6" />
          {part > 0 && <circle cx="8" cy="8" r="6" class="ring-on" pathLength={100} stroke-dasharray={`${Math.max(4, part * 100)} 100`} />}
        </svg>
      )}
      {name && <span class="use-name">{name}</span>}
      {effort && <span class="use-more">{effort}</span>}
      {!!context?.used && <span class="use-more">{short(context.used)}</span>}
    </>
  )
}

// OpenThere is for what only the user can answer, and only in the program the session is open in.
export function OpenThere({ pane }: { pane: PaneRef }) {
  const [error, setError] = useState('')
  return (
    <div class="ask-actions there">
      <button type="button" class="btn btn-dawn" onClick={() => { setError(''); Backend.OpenThere(pane).catch((e) => setError(errText(e))) }}>Answer in Claude</button>
      <span class="muted small">{error ? <span class="err" role="alert">{error}</span> : 'Claude takes this answer only from you, in its own window.'}</span>
    </div>
  )
}

// refName is what to call a session: one of this Mac goes by its own name.
export const refName = (p: { target: string; agent: string; session?: string }) =>
  !p.session ? p.agent : p.target === 'this-mac' ? p.session : `${p.agent} · ${p.session}`
