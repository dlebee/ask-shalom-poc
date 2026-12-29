import { useEffect, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { Host, Model, ModelPick, ProgramChoice, Size, TargetView } from '../api'
import { errText } from './common'
import { ModelFields } from './Models'
import { SizeFields } from './Size'

const SYSTEM_NS = 'ask-shalom'
const AGENTS_NS = 'ask-shalom-agents' // made with the first agent

export function CreateAgent({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [programs, setPrograms] = useState<ProgramChoice[]>([])
  const [targets, setTargets] = useState<TargetView[]>([])
  const [hosts, setHosts] = useState<Host[]>([])
  const [name, setName] = useState('')
  const [program, setProgram] = useState('')
  const [target, setTarget] = useState('')
  const [placement, setPlacement] = useState('')
  const [ns, setNs] = useState(AGENTS_NS)
  const [models, setModels] = useState<Model[]>([])
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  const [size, setSize] = useState<Size>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    Backend.Programs().then((p) => {
      setPrograms(p ?? [])
      const first = p?.find((x) => x.available)
      if (first) setProgram(first.kind)
    })
    Backend.Targets().then((all) => {
      const t = all?.filter((x) => x.ref.platform !== 'local') // agents aren't made on your own computer
      setTargets(t ?? [])
      const ready = t?.find((x) => x.health.definitionInstalled && x.health.controllerState === 'healthy') ?? t?.find((x) => x.health.definitionInstalled)
      if (ready) setTarget(ready.ref.name)
    })
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [])

  useEffect(() => {
    setPlacement('')
    setSize({})
    if (target) Backend.Hosts(target).then((h) => setHosts(h ?? [])).catch(() => setHosts([]))
  }, [target])

  useEffect(() => {
    setPick({ model: '' })
    setModels([])
    let here = true
    if (program) Backend.ProgramModels(program).then((m) => here && setModels(m ?? [])).catch(() => {})
    return () => { here = false }
  }, [program])

  const labels = Array.from(new Set(hosts.flatMap((h) => Object.entries(h.labels ?? {}).map(([k, v]) => `${k}=${v}`))))
  const nsError = ns.trim() === SYSTEM_NS ? `Not ${SYSTEM_NS}: that one is Ask Shalom's own.` : ''

  const submit = async (e: Event) => {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const [kind, value] = placement.split(':', 2)
      await Backend.CreateAgent({
        target, name, namespace: ns, program,
        pick: pick.model ? pick : undefined,
        size,
        host: kind === 'host' ? value : undefined,
        label: kind === 'label' ? value : undefined,
      })
      onCreated()
    } catch (err) {
      setError(errText(err))
    }
    setBusy(false)
  }

  return (
    <div class="scrim" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div class="dialog" role="dialog" aria-modal="true" aria-label="Create an agent">
      <form class="stack-2" style={{ gap: '14px' }} onSubmit={submit}>
        <h1>Create an agent</h1>

        <div class="field">
          <label for="ca-name">Name</label>
          <input id="ca-name" class="input" value={name} placeholder="builder" autoFocus
            onInput={(e) => setName(e.currentTarget.value.toLowerCase().replace(/[^a-z0-9-]/g, '-'))} />
        </div>

        <div class="field">
          <span class="field-label">Program</span>
          <div class="pills">
            {programs.map((p) => (
              <button type="button" class="pill" key={p.kind} aria-pressed={program === p.kind} disabled={!p.available} onClick={() => setProgram(p.kind)}>{p.label}</button>
            ))}
            {programs.length === 0 && <span class="muted">No agent programs are registered.</span>}
          </div>
        </div>

        {models.length > 0 ? <ModelFields id="ca" models={models} pick={pick} onPick={setPick} none="The program's own" />
          : program && <span class="hint">You can pick its model once it's signed in.</span>}

        <div class="field">
          <span class="field-label">On which target?</span>
          <div class="stack-2" style={{ gap: '8px' }}>
            {targets.map((t) => {
              const ok = t.health.definitionInstalled
              const s = t.health.controllerState
              const plat = t.ref.platform === 'kubernetes' ? 'Kubernetes' : 'Kevaso'
              return (
                <label class={`target-opt${ok ? '' : ' disabled'}`} key={t.ref.name}>
                  <input type="radio" name="ca-target" checked={target === t.ref.name} disabled={!ok} onChange={() => setTarget(t.ref.name)} />
                  <span class="name">{t.ref.name}</span>
                  <span class={`status ${!ok ? '' : s === 'healthy' ? 'ok' : 'warn'}`}>
                    {ok ? `${plat} · controller ${s}` : 'Install the definition first'}
                  </span>
                </label>
              )
            })}
          </div>
        </div>

        {target && <SizeFields id="ca" base={targets.find((t) => t.ref.name === target)?.size ?? {}} size={size} onSize={setSize} hosts={hosts} />}

        <div class="field">
          <label for="ca-host">Host <span class="muted" style={{ fontWeight: 400 }}>· optional, by name or label</span></label>
          <select id="ca-host" class="select" value={placement} onChange={(e) => setPlacement(e.currentTarget.value)}>
            <option value="">Any host · the target places it</option>
            {hosts.map((h) => <option value={`host:${h.name}`} key={h.name}>{h.name}</option>)}
            {labels.map((l) => <option value={`label:${l}`} key={l}>label: {l}</option>)}
          </select>
        </div>

        <div class="field">
          <label for="ca-ns">Namespace</label>
          <input id="ca-ns" class="input mono" value={ns} onInput={(e) => setNs(e.currentTarget.value)} />
          <span class={nsError ? 'form-error' : 'hint'}>{nsError || `${AGENTS_NS} is made for you. Any other has to exist already.`}</span>
        </div>

        {error && <p class="form-error" role="alert">{error}</p>}

        <div class="actions">
          <button type="button" class="btn btn-outline" onClick={onClose}>Cancel</button>
          <button type="submit" class="btn btn-primary" disabled={busy || !name || !program || !target || !ns.trim() || !!nsError}>
            {busy ? 'Creating…' : 'Create agent'}
          </button>
        </div>
      </form>
      </div>
    </div>
  )
}
