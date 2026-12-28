// Small pieces shared by the screens.

export function ModeBadge({ mode }: { mode: string }) {
  if (mode === 'real') return null
  return <span class="mode-badge" title="ASKSHALOM_DATA: fake targets, model and voice">{mode} data</span>
}

export const stateLabel: Record<string, string> = {
  running: 'running', idle: 'waiting', 'needs-you': 'needs you', done: 'done', failed: 'failed',
}

export function StateText({ state }: { state: string }) {
  return <span class={`state state-${state}`}>{stateLabel[state] ?? state}</span>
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
