// How big an agent is: CPUs, memory, disk. For a new agent, and to change one.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AgentView, Host, PaneRef, Size } from '../api'
import { errText } from './common'

const cpus = ['1', '2', '4', '6', '8', '12', '16', '24', '32']
const gigs = ['2Gi', '4Gi', '8Gi', '12Gi', '16Gi', '24Gi', '32Gi', '48Gi', '64Gi', '96Gi', '128Gi']
const disks = ['10Gi', '20Gi', '50Gi', '100Gi', '200Gi', '500Gi']

const gib = (q = '') => parseFloat(q) * (q.endsWith('Ti') ? 1024 : q.endsWith('Mi') ? 1 / 1024 : 1)
const cores = (q = '') => q.endsWith('m') ? parseFloat(q) / 1000 : parseFloat(q)
export const cpuText = (q?: string) => q ? `${cores(q)} CPU${cores(q) === 1 ? '' : 's'}` : 'no CPU limit'
export const gbText = (q?: string) => !q ? 'no limit' : q.endsWith('Mi') ? `${parseFloat(q)} MB` : q.endsWith('Ti') ? `${parseFloat(q)} TB` : `${parseFloat(q)} GB`
export const sizeText = (s: Size) => `${cpuText(s.cpu)} · ${s.memory ? gbText(s.memory) : 'no memory limit'}`

// base is what stands when nothing is picked. An existing agent's disk only grows.
export function SizeFields({ id, base, size, onSize, hosts, existing }: {
  id: string; base: Size; size: Size; onSize: (s: Size) => void; hosts: Host[]; existing?: boolean
}) {
  const maxCPU = Math.max(0, ...hosts.map((h) => h.cpus ?? 0)) || Infinity
  const maxMem = Math.max(0, ...hosts.map((h) => h.memoryGiB ?? 0)) || Infinity
  const field = (key: keyof Size, label: string, all: string[], num: (q?: string) => number, text: (q?: string) => string, ok: (n: number) => boolean) => {
    const own = base[key]
    const list = all.filter((v) => ok(num(v)) && num(v) !== num(own))
    if (own) list.push(own)
    list.sort((a, b) => num(a) - num(b))
    return (
      <div class="field">
        <label for={`${id}-${key}`}>{label}</label>
        <select id={`${id}-${key}`} class="select" value={size[key] || own || ''} onChange={(e) => onSize({ ...size, [key]: e.currentTarget.value === (own ?? '') ? '' : e.currentTarget.value })}>
          {!own && <option value="">No limit</option>}
          {list.map((v) => <option value={v} key={v}>{text(v)}{v === own ? (existing ? ' · now' : ' · default') : ''}</option>)}
        </select>
      </div>
    )
  }
  return (
    <div class="size-fields">
      {field('cpu', 'CPUs', cpus, cores, cpuText, (n) => n <= maxCPU)}
      {field('memory', 'Memory', gigs, gib, gbText, (n) => n <= maxMem)}
      {field('disk', 'Disk', disks, gib, gbText, (n) => !existing || n >= gib(base.disk))}
    </div>
  )
}

export function ResizeForm({ agent, agentRef, working, onClose }: { agent: AgentView; agentRef: PaneRef; working: string[]; onClose: () => void }) {
  const [size, setSize] = useState<Size>({})
  const [hosts, setHosts] = useState<Host[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const box = useRef<HTMLFormElement>(null)
  // The size it had when the form opened: the list of agents refreshes behind it.
  const [base] = useState(agent.size)
  useEffect(() => {
    Backend.Hosts(agent.target).then((h) => setHosts((h ?? []).filter((x) => !agent.host || x.name === agent.host))).catch(() => {})
    box.current?.querySelector('select')?.focus()
  }, [])
  const changed = !!(size.cpu || size.memory || size.disk)
  const save = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try { await Backend.ResizeAgent(agentRef, size); onClose() } catch (err) { setError(errText(err)); setBusy(false) }
  }
  return (
    <form class="new-session" ref={box} onSubmit={save} aria-label={`Size of ${agent.name}`}>
      <SizeFields id="rs" base={base} size={size} onSize={setSize} hosts={hosts} existing />
      <button class="btn btn-primary" disabled={!changed || busy}>{busy ? 'Changing…' : working.length ? 'Interrupt and restart' : 'Restart with this size'}</button>
      <button type="button" class="btn btn-outline" onClick={onClose}>Cancel</button>
      <p class="note size-note">
        {working.length > 0 && <b>{working.join(', ')} {working.length > 1 ? 'are' : 'is'} working and will be interrupted. </b>}
        {agent.name} restarts, which can take a minute or two. Its files, conversations and sign-in stay. System packages it installed itself don't.
      </p>
      {error && <p class="form-error" role="alert">{error}</p>}
    </form>
  )
}
