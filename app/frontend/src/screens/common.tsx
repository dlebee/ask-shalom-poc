// Small pieces shared by the screens.

export function ModeBadge({ mode }: { mode: string }) {
  if (mode === 'real') return null
  return <span class="mode-badge" title="ASKSHALOM_DATA: fake targets, model and voice">{mode} data</span>
}

export const stateLabel: Record<string, string> = {
  running: 'running', idle: 'ready', 'needs-you': 'needs you', done: 'ready', failed: 'failed',
}

export function StateText({ state }: { state: string }) {
  return <span class={`state state-${state}`}>{stateLabel[state] ?? state}</span>
}

// The status line an agent wrote on its pane.
export function PaneNote({ note, progress }: { note?: string; progress?: number | null }) {
  if (!note && progress == null) return null
  return (
    <div class="pane-note">
      {note && <span>{note}</span>}
      {progress != null && <span class="pane-bar" role="progressbar" aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}><i style={{ width: `${progress}%` }} /></span>}
      {progress != null && <span>{progress}%</span>}
    </div>
  )
}

const avatarColors = [
  { bg: '#3E7CB1', fg: '#FAF7F0' },
  { bg: '#E0A93B', fg: '#1B2A41' },
  { bg: '#6B7F3A', fg: '#FAF7F0' },
  { bg: '#B5483A', fg: '#FAF7F0' },
]

export function Avatar({ name, index }: { name: string; index: number }) {
  const c = avatarColors[index % avatarColors.length]
  return <span class="avatar" style={{ background: c.bg, color: c.fg }} aria-hidden="true">{name.slice(0, 1).toUpperCase()}</span>
}

export function ago(iso: string, now: number): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))
  if (s < 60) return `${s} s ago`
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  if (s < 86400) return `${Math.round(s / 3600)} h ago`
  return `${Math.round(s / 86400)} d ago`
}

export function errText(e: unknown): string {
  if (e instanceof Error) return e.message
  if (typeof e === 'object' && e && 'message' in e) return String((e as { message: unknown }).message)
  return String(e)
}

const short = (n: number) => (n >= 1e6 ? `${+(n / 1e6).toFixed(1)}M` : n >= 1000 ? `${Math.round(n / 1000)}k` : String(n))

// How full a model's context is. It turns amber when little is left.
export function ContextMeter({ context }: { context?: { used: number; max?: number } | null }) {
  if (!context || (!context.used && !context.max)) return null
  const { used, max } = context
  const part = max ? Math.min(1, used / max) : 0
  return (
    <span class="ctx" title={max ? `Context: ${used.toLocaleString()} of ${max.toLocaleString()} tokens (${Math.round(part * 100)}%)` : `Context: ${used.toLocaleString()} tokens`}>
      {!!max && <span class="ctx-bar" aria-hidden="true"><span class={part > .8 ? 'full' : ''} style={{ width: `${Math.max(3, part * 100)}%` }} /></span>}
      <span>{short(used)}{max ? ` / ${short(max)}` : ''}<span class="ctx-word"> context</span></span>
    </span>
  )
}
