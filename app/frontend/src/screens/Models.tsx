import { useEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { Backend } from '../api'
import type { Model, ModelPick, PaneRef, Settings, VoiceSettings } from '../api'
import { ModelUse, errText, modelName, modelWords, useText } from './common'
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
    <div class="scrim" onClick={(e) => e.target === e.currentTarget && onClose()}>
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
    </div>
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

// The model of a session on this computer. It is changed in Claude.
export function ModelShown({ model, context }: { model?: string; context?: Use | null }) {
  if (!model) return null
  return <span class="use model-shown" title={[modelWords(model), useText(context), 'The model of its last answer. Change it in Claude.'].filter(Boolean).join('\n')}><ModelUse model={model} context={context} /></span>
}

// The model a session uses now; press it to change it, for that session only.
export function SessionModel({ pane, model, context }: { pane: PaneRef; model?: string; context?: Use | null }) {
  const max = context?.max
  const [open, setOpen] = useState(false)
  // From what the program shows, such as "Grok 4.7 (high)" with a 256k context.
  const now = (ms: Model[]): ModelPick => {
    const [, name, effort] = /^(.*?)(?: \((.+)\))?$/.exec(model ?? '') ?? []
    const m = ms.find((x) => x.name === name || x.id === name)
    if (!m) return { model: '' }
    return { model: m.id, window: m.windows?.find((w) => tokens(w.size) === max)?.size, effort: m.efforts?.find((e) => e === effort) }
  }
  return (
    <>
      <ModelButton model={model} context={context} what="this session's model" onClick={() => setOpen(true)} />
      {open && <ModelDialog title={`Model for ${pane.session}`} context={context} note="Only this session changes. It keeps its conversation." load={() => Backend.AgentModels(pane)} now={now}
        save={(p) => Backend.SetSessionModel(pane, p)} onClose={() => setOpen(false)} />}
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
