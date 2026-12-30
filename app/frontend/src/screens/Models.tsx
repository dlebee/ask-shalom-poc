import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { createPortal } from 'preact/compat'
import { Fragment, type ComponentChildren } from 'preact'
import { Backend } from '../api'
import type { Model, ModelPick, PaneRef, SessionView, Settings, VoiceSettings } from '../api'
import type { Hand } from './Archive'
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

// Where something was pressed last: a popover without a button of its own opens there.
let pressed = { left: innerWidth / 2, right: innerWidth / 2, top: innerHeight / 3, bottom: innerHeight / 3 }
addEventListener('pointerdown', (e) => { pressed = { left: e.clientX, right: e.clientX, top: e.clientY, bottom: e.clientY } }, true)

type By = { current: HTMLElement | null }

// Popover stands next to what opened it, all of it in the window. A press beside it, or Escape, closes it.
export function Popover({ label, by, onClose, children }: { label: string; by?: By; onClose: () => void; children: ComponentChildren }) {
  const box = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState<{ left: number; top: number } | null>(null)
  const from = useRef(pressed)
  const close = useRef(onClose)
  close.current = onClose
  useLayoutEffect(() => {
    const place = () => {
      const r = by?.current?.getBoundingClientRect() ?? from.current, w = box.current!.offsetWidth, h = box.current!.offsetHeight
      const below = r.bottom + 6 + h <= innerHeight - 8 || r.top < innerHeight - r.bottom
      setAt({ left: Math.max(8, Math.min(r.left, innerWidth - w - 8)), top: Math.max(8, Math.min(below ? r.bottom + 6 : r.top - 6 - h, innerHeight - h - 8)) })
    }
    place()
    const o = new ResizeObserver(place)
    o.observe(box.current!)
    const out = (e: PointerEvent) => { const t = e.target as Node; if (!box.current?.contains(t) && !by?.current?.contains(t)) close.current() }
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); close.current(); by?.current?.focus() } }
    addEventListener('pointerdown', out, true)
    addEventListener('keydown', esc, true)
    addEventListener('resize', place)
    return () => { o.disconnect(); removeEventListener('pointerdown', out, true); removeEventListener('keydown', esc, true); removeEventListener('resize', place) }
  }, [])
  return createPortal(<div ref={box} class="popover" role="dialog" aria-label={label} style={at ?? { visibility: 'hidden' }}>{children}</div>, document.body)
}

function Choice({ name, all, now, onPick }: { name: string; all: { id: string; label: string; more?: string }[]; now: string; onPick: (id: string) => void }) {
  return (
    <div class="pop-choice" role="group" aria-label={name}>
      <span>{name}</span>
      <div>{all.map((x) => <button type="button" key={x.id} aria-pressed={x.id === now} title={x.more} onClick={() => onPick(x.id)}>{x.label}</button>)}</div>
    </div>
  )
}

// ModelPopover is the models as a list, with the effort and the context of the one picked under it. Each press counts at once.
function ModelPopover({ title, by, note, context, load, now, save, onClose, children }: {
  children?: ComponentChildren; by?: By
  title: string; note: string; context?: Use | null; load: () => Promise<Model[] | null>; now: (ms: Model[]) => ModelPick; save: (p: ModelPick) => Promise<void>; onClose: () => void
}) {
  const [models, setModels] = useState<Model[] | null>(null)
  const [pick, setPick] = useState<ModelPick>({ model: '' })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const list = useRef<HTMLDivElement>(null)
  const saved = useRef<ModelPick>({ model: '' }), last = useRef(0), line = useRef(Promise.resolve())
  useEffect(() => {
    load().then((ms) => { const p = now(ms ?? []); saved.current = p; setModels(ms ?? []); setPick(p) }).catch((e) => { setModels([]); setError(errText(e)) })
  }, [])
  useEffect(() => { if (models) (list.current?.querySelector<HTMLElement>('[aria-checked="true"]') ?? list.current?.querySelector<HTMLElement>('button'))?.focus() }, [!models])
  const change = (p: ModelPick) => {
    const n = ++last.current
    setPick(p)
    setError('')
    setBusy(true)
    line.current = line.current.then(async () => { // one after the other; of quick presses only the last
      if (n !== last.current) return
      try { await save(p); saved.current = p } catch (e) { if (n === last.current) { setPick(saved.current); setError(errText(e)) } }
      if (n === last.current) setBusy(false)
    })
  }
  const m = models?.find((x) => x.id === pick.model), windows = m?.windows ?? [], efforts = m?.efforts ?? []
  const choose = (x: Model) => { if (x.id !== pick.model) change({ model: x.id, effort: x.efforts?.includes(pick.effort ?? '') ? pick.effort : undefined }) }
  const move = (e: KeyboardEvent) => {
    const by = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (!by) return
    e.preventDefault()
    const all = [...list.current!.querySelectorAll('button')], i = all.indexOf(document.activeElement as HTMLButtonElement)
    all[(i + by + all.length) % all.length]?.focus()
  }
  return (
    <Popover label={title} by={by} onClose={onClose}>
      {!models ? <p class="note">Reading the models…</p>
        : models.length > 0 ? <div class="pop-list" ref={list} role="radiogroup" aria-label="Model" onKeyDown={move}>
          {models.map((x, i) => <Fragment key={x.id}>{x.older && !models[i - 1]?.older && <span class="pop-older">Older</span>}<button type="button" role="radio" aria-checked={x.id === pick.model} onClick={() => choose(x)}><span>{x.name}</span>{x.default && !/default/i.test(x.name) && <small>default</small>}<i aria-hidden="true">✓</i></button></Fragment>)}
        </div>
        : !error && <p class="note">It lists no models. Is it signed in?</p>}
      {efforts.length > 0 && <Choice name="Effort" now={pick.effort ?? ''} all={[{ id: '', label: own }, ...efforts.map((x) => ({ id: x, label: x }))]} onPick={(effort) => change({ ...pick, effort })} />}
      {windows.length > 1 && <Choice name="Context" now={pick.window || windows[0].size} onPick={(window) => change({ ...pick, window })}
        all={[...windows].sort((a, b) => tokens(a.size) - tokens(b.size)).map((w) => ({ id: w.size, label: w.size, more: [w === windows[0] && own, w.costly && 'Uses more of your plan'].filter(Boolean).join('. ') || undefined }))} />}
      {children}
      {error ? <p class="form-error" role="alert">{error}</p> : <p class="note small" aria-live="polite">{busy ? 'Switching…' : note}{!busy && useText(context) ? ` Context: ${useText(context)}.` : ''}</p>}
    </Popover>
  )
}

const tokens = (size: string) => parseFloat(size) * (/m$/i.test(size) ? 1e6 : 1e3)

function ModelButton({ of, open, model, context, what, gpt, onClick }: { of: By; open: boolean; model?: string; context?: Use | null; what: string; gpt?: boolean; onClick: () => void }) {
  const about = [gpt && `GPT Live hears you and speaks. ${modelName(model).name || 'Shalom\'s model'} picks the agent for what it hands over.`, model, useText(context), `Press to change ${what}`].filter(Boolean).join('\n')
  return (
    <button ref={of as never} type="button" class="model-btn" aria-haspopup="dialog" aria-expanded={open} title={about} aria-label={about.replaceAll('\n', '. ')} onClick={onClick}>
      {gpt && <span class="use-name">GPT Live →</span>}
      <ModelUse model={model || 'Model'} context={context} />
      <svg class="model-more" viewBox="0 0 10 6" aria-hidden="true"><path d="M1 1l4 4 4-4" /></svg>
    </button>
  )
}

// On this computer Claude Desktop runs the sessions that are open there, with its own choice.
const elsewhere = (s?: SessionView) => !!s && ['desktop', 'terminal', 'codex'].includes(s.owner ?? '')

// SessionModelPicker changes the model and effort of one session. s is there for one of this computer. by is its button.
export function SessionModelPicker({ by, pane, model, context, s, hand, onClose }: { by?: By; pane: PaneRef; model?: string; context?: Use | null; s?: SessionView; hand?: Hand; onClose: () => void }) {
  const [, name = '', effort] = /^(.*?)(?: \((.+)\))?$/.exec(model ?? '') ?? []
  const isIt = (x: Model) => x.id === name || x.name === name || (!x.default && x.is === name)
  // From what the program shows, such as "Grok 4.7 (high)" with a 256k context.
  const now = (ms: Model[]): ModelPick => {
    const m = ms.find((x) => isIt(x))
    if (!m) return { model: '' }
    return { model: m.id, window: m.windows?.find((w) => tokens(w.size) === context?.max)?.size, effort: m.efforts?.find((e) => e === effort) }
  }
  // Claude is listed by its latest models; the version a session has now stays there to be kept.
  const load = async () => {
    const ms = (await Backend.AgentModels(pane)) ?? []
    if (!s || !name || ms.some(isIt)) return ms
    const kind = ms.find((x) => name.includes(x.id))
    return [{ id: name, name: `${modelName(name).name} · now`, efforts: kind ? kind.efforts : ms[0]?.efforts }, ...ms.map((x) => ({ ...x, default: false }))] as Model[]
  }
  if (elsewhere(s)) return (
    <Popover label={`Model for ${pane.session}`} by={by} onClose={onClose}>
      <b class="pop-title">{modelWords(model) || 'Its model'}</b>
      <p class="note small">{s!.owner === 'codex' ? 'This session is open in ChatGPT. Change its model there.' : s!.owner === 'terminal' ? 'This session is open in a terminal. Change its model there, with /model.' : `This session is open in Claude Desktop, which runs it. Change its model there${s!.handover ? ', or take it over and change it here' : ''}.`}</p>
      {s!.handover === 'can' && hand && <button class="btn btn-hi btn-sm" disabled={s!.state === 'running' || s!.state === 'needs-you'} onClick={() => { hand(pane, s!); onClose() }}>Take over</button>}
    </Popover>
  )
  return <ModelPopover by={by} title={`Model for ${pane.session}`} context={context} load={load} now={now} save={(p) => Backend.SetSessionModel(pane, p)} onClose={onClose}
    note={!s ? 'Only this session changes. It keeps its conversation.' : `${s.state === 'running' ? 'The model counts from its next step, the effort from your next message' : 'Counts from your next message'}. It keeps its conversation.${(context?.used ?? 0) > 180_000 ? ' That is long: a model with less room sums it up first.' : ''}`} />
}

// The model a session uses now; press it to change it, for that session only.
export function SessionModel({ pane, model, context, s, hand }: { pane: PaneRef; model?: string; context?: Use | null; s?: SessionView; hand?: Hand }) {
  const [open, setOpen] = useState(false)
  const of = useRef<HTMLElement>(null)
  return (
    <>
      <ModelButton of={of} open={open} model={model} context={context} what="this session's model" onClick={() => setOpen(!open)} />
      {open && <SessionModelPicker by={of} pane={pane} model={model} context={context} s={s} hand={hand} onClose={() => setOpen(false)} />}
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
  const of = useRef<HTMLElement>(null)
  const show = () => {
    if (open) return setOpen(false)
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
      <ModelButton of={of} open={open} model={name} context={context} gpt={gpt} what="Shalom's model, or who you talk to on a call" onClick={show} />
      {open && <ModelPopover by={of} title="Shalom's model and call" context={context} note={(gpt ? 'On this call GPT Live hears you and speaks; this model picks the agent. ' : 'It only passes your words on, so a small, quick model does well. ') + "Models on this Mac are private. With the others, what you say to Shalom and what it reads from your agents goes to Anthropic, or to Cursor for the models of your Cursor account."}
        load={() => Backend.ShalomModels()} now={now} onClose={() => setOpen(false)}
        save={async (p) => {
          const i = await Backend.SetShalomModel(p)
          setName(i.modelName)
          setPick(i.settings.shalom)
        }}>
        <div class="field">
          <label for="md-engine">On a call you talk to</label>
          <select id="md-engine" class="select" value={engine} onChange={(e) => { const to = e.currentTarget.value; setEngine(to); setNoGPT(''); Backend.SetVoice({ ...voice, engine: to }).then(onChanged).catch((x) => { setEngine(voice.engine); setNoGPT(errText(x)) }) }}>
            <option value="local-parts">This Mac: private, free, a little slower</option>
            <option value="gpt-live" disabled={!!noGPT && engine !== 'gpt-live'}>GPT Live: quicker, uses your ChatGPT plan</option>
          </select>
          {noGPT ? <p class="note small">GPT Live: {noGPT}</p> : <p class="note small">Counts from the next call.</p>}
        </div>
      </ModelPopover>}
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
