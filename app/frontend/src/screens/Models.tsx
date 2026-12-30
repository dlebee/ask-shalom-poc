import { useEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { Backend } from '../api'
import type { Model, ModelPick, PaneRef, SessionView, Settings, VoiceSettings } from '../api'
import type { Hand } from './Archive'
import { ModelUse, errText, modelName, modelWords, useText, Scrim } from './common'
import type { Use } from './common'

const own = 'standard'

// Which model, how much context, how much effort. An empty pick is the program's own choice.
export function ModelFields({ id, models, pick, onPick, none }: { id: string; models: Model[]; pick: ModelPick; onPick: (p: ModelPick) => void; none?: string }) {
  const m = models.find((x) => x.id === pick.model)
  const windows = m?.windows ?? []
  const efforts = m?.efforts ?? []
  return (
    <>
      <div class="field">
        <label for={`${id}-model`}>Model</label>
        <select id={`${id}-model`} class="select" value={pick.model} onChange={(e) => onPick({ model: e.currentTarget.value })}>
          {none !== undefined && <option value="">{none}</option>}
          {none === undefined && !m && <option value="">Pick a model</option>}
          {models.map((x) => <option value={x.id} key={x.id}>{x.name}{x.default ? ' · default' : ''}</option>)}
        </select>
      </div>
      {windows.length > 0 && (
        <div class="field">
          <label for={`${id}-window`}>Context size</label>
          <select id={`${id}-window`} class="select" value={pick.window || windows[0].size} onChange={(e) => onPick({ ...pick, window: e.currentTarget.value })}>
            {[...windows].sort((a, b) => tokens(a.size) - tokens(b.size)).map((w) => <option value={w.size} key={w.size}>{w.size}{w === windows[0] ? ` · ${own}` : ''}{w.costly ? ' · uses more of your plan' : ''}</option>)}
          </select>
        </div>
      )}
      {efforts.length > 0 && (
        <div class="field">
          <label for={`${id}-effort`}>Effort</label>
          <select id={`${id}-effort`} class="select" value={pick.effort ?? ''} onChange={(e) => onPick({ ...pick, effort: e.currentTarget.value })}>
            <option value="">{own}</option>
            {efforts.map((x) => <option value={x} key={x}>{x}</option>)}
          </select>
        </div>
      )}
    </>
  )
}

function ModelDialog({ title, note, context, load, now, save, onClose, children }: {
  children?: ComponentChildren
  title: string; note: string; context?: Use | null; load: () => Promise<Model[] | null>; now: (ms: Model[]) => ModelPick; save: (p: ModelPick) => Promise<void>; onClose: () => void
}) {
  const [models, setModels] = useState<Model[] | null>(null)
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    load().then((ms) => { setModels(ms ?? []); setPick(now(ms ?? [])) }).catch((e) => { setModels([]); setError(errText(e)) })
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [])
  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try { await save(pick); onClose() } catch (err) { setError(errText(err)); setBusy(false) }
  }
  return (
    <Scrim onClose={onClose}>
      <div class="dialog" role="dialog" aria-modal="true" aria-label={title}>
        <form class="stack-2" style={{ gap: '14px' }} onSubmit={submit}>
          <h1>{title}</h1>
          <p class="note">{note}</p>
          {useText(context) && <p class="note">Context: {useText(context)}.</p>}
          {!models ? <p class="note">Reading the models…</p>
            : models.length > 0 ? <ModelFields id="md" models={models} pick={pick} onPick={setPick} />
            : !error && <p class="note">It lists no models. Is it signed in?</p>}
          {children}
          {error && <p class="form-error" role="alert">{error}</p>}
          <div class="actions">
            <button type="button" class="btn btn-outline" onClick={onClose}>Cancel</button>
            <button type="submit" class="btn btn-primary" disabled={busy || !pick.model}>{busy ? 'Switching…' : children ? 'Save' : 'Use this model'}</button>
          </div>
        </form>
      </div>
    </Scrim>
  )
}

const tokens = (size: string) => parseFloat(size) * (/m$/i.test(size) ? 1e6 : 1e3)

function ModelButton({ model, context, what, gpt, onClick }: { model?: string; context?: Use | null; what: string; gpt?: boolean; onClick: () => void }) {
  const about = [gpt && `GPT Live hears you and speaks. ${modelName(model).name || 'Shalom\'s model'} picks the agent for what it hands over.`, model, useText(context), `Press to change ${what}`].filter(Boolean).join('\n')
  return (
    <button type="button" class="model-btn" title={about} aria-label={about.replaceAll('\n', '. ')} onClick={onClick}>
      {gpt && <span class="use-name">GPT Live →</span>}
      <ModelUse model={model || 'Model'} context={context} />
      <svg class="model-more" viewBox="0 0 10 6" aria-hidden="true"><path d="M1 1l4 4 4-4" /></svg>
    </button>
  )
}

// On this computer Claude Desktop runs the sessions that are open there, with its own choice.
const elsewhere = (s?: SessionView) => !!s && ['desktop', 'terminal', 'codex'].includes(s.owner ?? '')

// SessionModelDialog changes the model and effort of one session. s is there for one of this computer.
export function SessionModelDialog({ pane, model, context, s, hand, onClose }: { pane: PaneRef; model?: string; context?: Use | null; s?: SessionView; hand?: Hand; onClose: () => void }) {
  const [, name = '', effort] = /^(.*?)(?: \((.+)\))?$/.exec(model ?? '') ?? []
  // From what the program shows, such as "Grok 4.7 (high)" with a 256k context.
  const now = (ms: Model[]): ModelPick => {
    const m = ms.find((x) => x.name === name || x.id === name)
    if (!m) return { model: '' }
    return { model: m.id, window: m.windows?.find((w) => tokens(w.size) === context?.max)?.size, effort: m.efforts?.find((e) => e === effort) }
  }
  // Claude is listed by its latest models; the version a session has now stays there to be kept.
  const load = async () => {
    const ms = (await Backend.AgentModels(pane)) ?? []
    if (!s || !name || ms.some((x) => x.id === name || x.name === name)) return ms
    const kind = ms.find((x) => name.includes(x.id))
    return [{ id: name, name: `${modelName(name).name} · now`, efforts: kind ? kind.efforts : ms[0]?.efforts }, ...ms.map((x) => ({ ...x, default: false }))] as Model[]
  }
  if (elsewhere(s)) return (
    <Scrim onClose={onClose}>
      <div class="dialog archive-ask" role="dialog" aria-modal="true" aria-label={`Model for ${pane.session}`}>
        <b>{modelWords(model) || 'Its model'}</b>
        <span class="small">{s!.owner === 'codex' ? 'This session is open in ChatGPT. Change its model there.' : s!.owner === 'terminal' ? 'This session is open in a terminal. Change its model there, with /model.' : `This session is open in Claude Desktop, which runs it. Change its model there${s!.handover ? ', or take it over and change it here' : ''}.`}</span>
        <span class="ask-actions">
          {s!.handover === 'can' && hand && <button class="btn btn-hi" disabled={s!.state === 'running' || s!.state === 'needs-you'} onClick={() => { hand(pane, s!); onClose() }}>Take over</button>}
          <button class="btn btn-outline" onClick={onClose}>Close</button>
        </span>
      </div>
    </Scrim>
  )
  return <ModelDialog title={`Model for ${pane.session}`} context={context} load={load} now={now} save={(p) => Backend.SetSessionModel(pane, p)} onClose={onClose}
    note={!s ? 'Only this session changes. It keeps its conversation.' : `Only this session changes, ${s.state === 'running' ? 'the model at its next step, the effort from your next message' : 'from your next message'}. It keeps its conversation.${(context?.used ?? 0) > 180_000 ? ' That is long: a model with less room sums it up first.' : ''}`} />
}

// The model a session uses now; press it to change it, for that session only.
export function SessionModel({ pane, model, context, s, hand }: { pane: PaneRef; model?: string; context?: Use | null; s?: SessionView; hand?: Hand }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <ModelButton model={model} context={context} what="this session's model" onClick={() => setOpen(true)} />
      {open && <SessionModelDialog pane={pane} model={model} context={context} s={s} hand={hand} onClose={() => setOpen(false)} />}
    </>
  )
}

// How much a session asks before it does something. Where it is open in its own program, that decides.
const asksWords: Record<string, [string, string]> = {
  auto: ['Doesn’t ask', 'Claude checks each step itself and stops what looks dangerous'],
  acceptEdits: ['Asks for commands', 'It changes files without asking'],
  manual: ['Asks for everything', 'Commands and changes to files'],
}
const otherAsks: Record<string, string> = { settings: 'Asks as in Claude’s settings', plan: 'Only plans', dontAsk: 'Never asks, skips what isn’t allowed' }
export function SessionAsks({ pane, s }: { pane: PaneRef; s: SessionView }) {
  const [error, setError] = useState('')
  const [picked, setPicked] = useState('') // until the list has it
  useEffect(() => setPicked(''), [s.asks])
  if (!s.asks || elsewhere(s)) return null
  const now = picked || s.asks
  return (
    <>
      <select class="asks-pick" aria-label="How much it asks before it does something" title={asksWords[now]?.[1] ?? 'How much it asks before it does something'} value={now}
        onChange={(e) => { const to = e.currentTarget.value; setPicked(to); setError(''); Backend.SetSessionAsks(pane, to).catch((x) => { setPicked(''); setError(errText(x)) }) }}>
        {otherAsks[now] && <option value={now}>{otherAsks[now]}</option>}
        {Object.entries(asksWords).map(([k, [name, more]]) => <option key={k} value={k} title={more}>{name}</option>)}
      </select>
      {error && <span class="form-error" role="alert">{error}</span>}
    </>
  )
}

// Shalom's own model. On a call with GPT, that one hears and speaks, and this one still picks the agent.
export function ShalomModel({ context, gpt, voice, onChanged }: { context?: Use | null; gpt?: boolean; voice: VoiceSettings; onChanged: (s: Settings) => void }) {
  const [engine, setEngine] = useState('')
  const [noGPT, setNoGPT] = useState('')
  const show = () => {
    setEngine(voice.engine === 'gpt-live' ? voice.engine : 'local-parts')
    Backend.LiveProblem().then(setNoGPT)
    setOpen(true)
  }
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  useEffect(() => { Backend.Info().then((i) => { setName(i.modelName); setPick(i.settings.shalom) }) }, [])
  const now = (ms: Model[]) => ms.some((m) => m.id === pick.model) ? pick : { model: ms.find((m) => m.id === name)?.id ?? '' }
  return (
    <>
      <ModelButton model={name} context={context} gpt={gpt} what="Shalom's model, or who you talk to on a call" onClick={show} />
      {open && <ModelDialog title="Shalom's model and call" context={context} note={(gpt ? 'On this call GPT Live hears you and speaks. The model you pick here decides which agent gets what you said. ' : '') + "Shalom only passes your words to the right agent, so a small, quick model does well. The one on this Mac is private but gets mixed up more often, and more context takes more memory. Claude follows a conversation better; what you say to Shalom, and what it reads from your agents to answer, then goes to Anthropic, or to Cursor for the models of your Cursor account. Your conversation stays."}
        load={() => Backend.ShalomModels()} now={now} onClose={() => setOpen(false)}
        save={async (p) => {
          if (p.model !== name || p.window !== pick.window || p.effort !== pick.effort) { const i = await Backend.SetShalomModel(p); setName(i.modelName); setPick(i.settings.shalom) }
          if (engine !== voice.engine) onChanged(await Backend.SetVoice({ ...voice, engine }))
        }}>
        <div class="field">
          <label for="md-engine">On a call you talk to</label>
          <select id="md-engine" class="select" value={engine} onChange={(e) => setEngine(e.currentTarget.value)}>
            <option value="local-parts">This Mac: private, free, a little slower</option>
            <option value="gpt-live" disabled={!!noGPT && engine !== 'gpt-live'}>GPT Live: quicker, uses your ChatGPT plan</option>
          </select>
          {noGPT ? <p class="note small">GPT Live: {noGPT}</p> : <p class="note small">Counts from the next call.</p>}
        </div>
      </ModelDialog>}
    </>
  )
}

// The same as plain fields, where each choice counts at once.
export function ShalomModelFields() {
  const [models, setModels] = useState<Model[] | null>(null)
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  const [note, setNote] = useState('')
  const [error, setError] = useState('')
  const [at, setAt] = useState('')
  const last = useRef(0)
  const load = () => Promise.all([Backend.Info(), Backend.ShalomModels()]).then(([i, ms]) => {
      const had = i.settings.shalom
      setModels(ms ?? [])
      setAt(i.settings.ollama ?? '')
      setPick(ms?.some((m) => m.id === had.model) ? had : { model: ms?.find((m) => m.id === i.modelName)?.id ?? '' })
    }).catch((e) => { setModels([]); setError(errText(e)) })
  useEffect(() => { load() }, [])
  const move = async (e: Event) => {
    e.preventDefault()
    setError('')
    setNote('Looking for it…')
    try {
      await Backend.SetOllama(at)
      await load()
      setNote(at.trim() ? 'Saved. Pick one of its models above.' : 'Saved. Local models run on this Mac.')
    } catch (err) { setNote(''); setError(errText(err)) }
  }
  const change = async (p: ModelPick) => {
    if (!p.model) return
    const before = pick, n = ++last.current
    setPick(p)
    setError('')
    setNote('Switching…')
    try {
      await Backend.SetShalomModel(p)
      if (n === last.current) setNote('Saved. Your conversation stays.')
    } catch (e) {
      if (n !== last.current) return
      setPick(before)
      setNote('')
      setError(errText(e))
    }
  }
  if (!models) return <p class="note">Reading the models…</p>
  return (
    <>
      <div class="model-fields"><ModelFields id="vm" models={models} pick={pick} onPick={change} /></div>
      <form class="field" onSubmit={move}>
        <label for="vm-ollama">Ollama address</label>
        <div style={{ display: 'flex', gap: '8px' }}>
          <input id="vm-ollama" class="input" style={{ flex: 1 }} value={at} placeholder="This Mac" spellcheck={false} autoComplete="off" onInput={(e) => setAt(e.currentTarget.value)} />
          <button type="submit" class="btn btn-outline">Use</button>
        </div>
        <p class="note small">To run local models on a stronger machine, such as spark.local or 10.0.0.5:11434. What you say to Shalom then goes to it over your network, unencrypted unless the address starts with https.</p>
      </form>
      {note && <p class="note" role="status">{note}</p>}
      {error && <p class="form-error" role="alert">{error}</p>}
    </>
  )
}

const jobs = [
  { id: 'waiting', title: 'Is a session waiting for you?', off: 'only its closing question counts' },
  { id: 'replies', title: 'Status and replies around a robot', off: 'none are suggested' },
  { id: 'doing', title: 'What a session at work does, and how far it is', off: 'the 3D view shows its last step' },
  { id: 'news', title: 'Several news in one, on a call', off: 'told one after another' },
]
const SAME = '='

// One model for all small jobs, or one for each.
export function BackgroundModelFields({ onSettings }: { onSettings: (s: Settings) => void }) {
  const [models, setModels] = useState<Model[] | null>(null)
  const [now, setNow] = useState<Settings['background']>({ model: { model: '' }, every: 0, follow: 0 })
  const [each, setEach] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    Promise.all([Backend.Info(), Backend.ShalomModels()]).then(([i, ms]) => {
      setNow(i.settings.background)
      setEach(Object.keys(i.settings.background.each ?? {}).length > 0)
      setModels(ms ?? [])
    }).catch((e) => { setModels([]); setError(errText(e)) })
  }, [])
  const save = async (next: Settings['background']) => {
    const before = now
    setNow(next)
    setError('')
    try { onSettings(await Backend.SetBackground(next)) } catch (e) { setNow(before); setError(errText(e)) }
  }
  if (!models) return <p class="note">Reading the models…</p>
  const choices = (had: string) => (
    <>
      <option value="">The small one on this Mac (free)</option>
      {models.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
      {had && had !== 'off' && !models.some((m) => m.id === had) && <option value={had}>{had} (not there now)</option>}
    </>
  )
  return (
    <>
      <div class="field">
        <label for="bg-all">{each ? 'All others' : 'For all of them'}</label>
        <select class="select" id="bg-all" value={now.model.model} onChange={(e) => void save({ ...now, model: { model: e.currentTarget.value } })}>{choices(now.model.model)}<option value="off">None</option></select>
      </div>
      <label class="choice small-choice">
        <input type="checkbox" checked={each} onChange={(e) => { const on = e.currentTarget.checked; setEach(on); if (!on) void save({ ...now, each: {} }) }} />
        <span class="choice-text"><b>Pick one for each job</b></span>
      </label>
      {each && jobs.map((j) => {
        const own = now.each?.[j.id]?.model
        return (
          <div class="field" key={j.id}>
            <label for={`bg-${j.id}`}>{j.title}</label>
            <select class="select" id={`bg-${j.id}`} value={own ?? SAME} onChange={(e) => {
              const v = e.currentTarget.value, rest = { ...now.each }
              delete rest[j.id]
              void save({ ...now, each: v === SAME ? rest : { ...rest, [j.id]: { model: v } } })
            }}><option value={SAME}>As above</option>{choices(own ?? '')}<option value="off">None: {j.off}</option></select>
          </div>
        )
      })}
      <div class="field">
        <label for="bg-every">Read new answers</label>
        <select class="select" id="bg-every" value={String(now.every)} onChange={(e) => void save({ ...now, every: Number(e.currentTarget.value) })}>
          {[...new Set([0, 10, 30, 60, 300, 900, now.every])].sort((a, b) => a - b).map((n) => <option key={n} value={String(n)}>{n === 0 ? 'As soon as a session stops (default)' : n < 60 ? `Every ${n} seconds` : n === 60 ? 'Every minute' : `Every ${n / 60} minutes`}</option>)}
        </select>
        <p class="note">To find out whether a session waits for you. Each answer is read once, and nothing runs when there is no new one. Until it is read, a session that stopped may show as finished.</p>
      </div>
      <div class="field">
        <label for="bg-follow">Look how far a working session is</label>
        <select class="select" id="bg-follow" value={String(now.follow || 30)} onChange={(e) => void save({ ...now, follow: Number(e.currentTarget.value) })}>
          {[...new Set([10, 30, 60, 300, now.follow || 30])].sort((a, b) => a - b).map((n) => <option key={n} value={String(n)}>{n < 60 ? `Every ${n} seconds` : n === 60 ? 'Every minute' : `Every ${n / 60} minutes`}{n === 30 ? ' (default)' : ''}</option>)}
        </select>
        <p class="note">Only while the 3D view is open, and only when a session did something since. The session isn't asked: it is read from what it says and prints.</p>
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
    </>
  )
}
