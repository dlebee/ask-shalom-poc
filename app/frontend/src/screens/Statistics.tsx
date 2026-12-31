// What was used: by day, by folder and by session, from the numbers Go reads out of the programs' own files.
import { useEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { Backend, EV, on } from '../api'
import type { AgentView, CallStats, PaneRef, StatsBar, StatsProgram, StatsRow, StatsView, Used } from '../api'
import { ChartIcon, FolderIcon } from '../icons'
import { HOME } from '../workspaces'
import { ago, modelWords } from './common'
import { Popover } from './Models'

const periods = [{ days: 1, name: 'Today' }, { days: 7, name: '7 days' }, { days: 30, name: '30 days' }, { days: 90, name: '90 days' }, { days: 0, name: 'All' }]

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })
const count = (n: number) => n < 10_000 ? n.toLocaleString('en') : compact.format(n)
export const span = (ms: number) => {
  const min = Math.round(ms / 60_000), h = Math.floor(min / 60)
  return h >= 10 ? `${Math.round(min / 60).toLocaleString('en')} h` : h ? `${h} h${min % 60 ? ` ${min % 60} min` : ''}` : `${min} min`
}
type T = { input: number; output: number; written: number; read: number }
const allOf = (t: T) => t.input + t.output + t.written + t.read
const tokens = (u?: Used) => {
  const s: T = { input: 0, output: 0, written: 0, read: 0 }
  for (const t of Object.values(u?.models ?? {})) if (t) { s.input += t.input; s.output += t.output; s.written += t.written; s.read += t.read }
  return s
}

// What can be looked at: one at a time, on one axis. Those of models are split by model.
const measures = {
  output: { name: 'Tokens written', says: count, model: (t: T) => t.output, of: (r: StatsRow) => r.output, used: (u: Used) => tokens(u).output },
  tokens: { name: 'All tokens', says: count, model: allOf, of: (r: StatsRow) => r.tokens, used: (u: Used) => allOf(tokens(u)) },
  work: { name: 'Time at work', says: span, model: null, of: (r: StatsRow) => r.work, used: (u: Used) => u.work ?? 0 },
  messages: { name: 'Your messages', says: count, model: null, of: (r: StatsRow) => r.messages, used: (u: Used) => u.messages ?? 0 },
}
type Measure = keyof typeof measures
const order = Object.keys(measures) as Measure[]

const colored = 5 // models with a color of their own; the others share one
const colorOf = (i: number) => i >= 0 && i < colored ? `var(--series-${i + 1})` : 'var(--series-rest)'
const toolName = (n: string) => { const m = /^mcp__(.+?)__(.+)$/.exec(n); return m ? `${m[2]} (${m[1].replaceAll('_', ' ')})` : n }
const date = (d: string) => { const [y, m, n] = d.split('-').map(Number); return new Date(y, m - 1, n) }
const dayName = (b: { day: string; days: number }, long = false) => {
  const s = date(b.day).toLocaleDateString('en', long && b.days === 1 ? { weekday: 'short', month: 'short', day: 'numeric' } : { month: 'short', day: 'numeric' })
  return long && b.days > 1 ? `Week of ${s}` : s
}

// useStats asks again when the reading behind it goes on or is done, and now and then while it is looked at.
function useStats<V extends { progress: { reading: boolean; done: number; total: number } }>(ask: () => Promise<V>, by: unknown[]) {
  const [v, setV] = useState<V | null>(null)
  const [old, setOld] = useState(false) // what is shown is of the choice before
  useEffect(() => {
    let live = true
    const look = () => { if (!document.hidden) ask().then((x) => { if (live) { setV(x); setOld(false) } }, () => {}) }
    setOld(true)
    look()
    const t = setInterval(look, 30_000)
    const off = on<V['progress']>(EV.Stats, (p) => { if (p.reading) setV((x) => x && { ...x, progress: p }); else look() })
    return () => { live = false; clearInterval(t); off() }
  }, by)
  return { v, old }
}

function choice<S extends string>(key: string, all: readonly S[], first: S) {
  const had = localStorage.getItem(key) as S | null
  return had !== null && all.includes(had) ? had : first
}

export function Statistics({ agents, onOpen }: { agents: AgentView[]; onOpen: (p: PaneRef) => void }) {
  const [days, setDays] = useState(() => Number(choice('stats.days', periods.map((p) => String(p.days)), '30')))
  const [measure, setMeasure] = useState(() => choice('stats.measure', order, 'output'))
  const [only, setOnly] = useState(() => localStorage.getItem('stats.only') ?? '')
  const { v, old } = useStats<StatsView>(() => Backend.Statistics(days, only), [days, only])
  const pick = (m: Measure) => { setMeasure(m); localStorage.setItem('stats.measure', m) }
  const first = v && !v.at && v.progress.reading // nothing to show yet
  const p = v?.progress
  const programs = v?.programs ?? [], called = (x: StatsProgram) => programs.some((y) => y !== x && y.label === x.label) ? `${x.label} (${x.key.split('/').pop()})` : x.label
  const gpt = programs.find((x) => x.kind === 'codex')
  return (
    <section class="middle stats" aria-label="Statistics">
      <div class="agent-head">
        <div class="middle-head"><h1>Statistics</h1>
          {p?.reading && <span role="status">{p.total > 20 ? `Reading: ${p.done.toLocaleString('en')} of ${p.total.toLocaleString('en')} files` : 'Reading…'}</span>}
        </div>
        <div class="head-tools stats-choices">{programs.length > 1 && <div class="seg" role="group" aria-label="Program">
          {[{ key: '', name: 'All' }, ...programs.map((x) => ({ key: x.key, name: called(x) }))].map((x) => <button key={x.key} aria-pressed={v!.only === x.key} onClick={() => { setOnly(x.key); localStorage.setItem('stats.only', x.key) }}>{x.name}</button>)}
        </div>}<div class="seg" role="group" aria-label="Period">
          {periods.map((x) => <button key={x.days} aria-pressed={days === x.days} onClick={() => { setDays(x.days); localStorage.setItem('stats.days', String(x.days)) }}>{x.name}</button>)}
        </div></div>
      </div>
      {p?.error && <p class="form-error" role="alert">{p.error}</p>}
      {!v ? null : first ? <p class="note">The files of your sessions are read for the first time. That takes a few seconds, or a minute when there are very many. You can go on meanwhile.</p>
        : !v.sessions?.length ? <div class={`stats-body${old ? ' old' : ''}`}><p class="note">{agents.some((a) => a.counts) ? 'Nothing was used in this period.' : 'There are statistics for Claude Code, ChatGPT and Grok Build on this Mac, and none of them is among your agents.'}</p>
          {gpt && (!v.only || v.only === gpt.key) && <Calls c={v.calls} />}</div>
        : <div class={`stats-body${old ? ' old' : ''}`}>
          <Tiles v={v} measure={measure} onPick={pick} />
          {days !== 1 && <Bars v={v} measure={measure} />}
          <Ranking v={v} measure={measure} onPick={pick} onOpen={onOpen} />
          {gpt && (!v.only || v.only === gpt.key) && <Calls c={v.calls} />}
          <div class="stats-pair"><ModelsUsed v={v} /><ToolsUsed used={v.total} /></div>
          <p class="note small">Counted from the files the programs keep on this Mac, each answer once. Time at work goes from your message to the end of the answer, and a step of more than 10 minutes counts as 10; sessions at work at the same time each count. Sessions in temporary folders are left out.{programs.some((x) => x.kind === 'grok') && (!v.only || programs.find((x) => x.key === v.only)?.kind === 'grok') && ' Grok Build doesn’t tell which tools it used, and its time is that of whole turns.'} This isn’t what your plans count: for that see their bars at the top.</p>
        </div>}
    </section>
  )
}

// What calls with GPT Live took. OpenAI doesn't tell it apart from the rest of the plan, so this says what is measured.
function Calls({ c }: { c: CallStats }) {
  return (
    <div class="stats-card">
      <div class="stats-card-head"><h2>Calls with GPT Live</h2></div>
      {!c.count ? <p class="note small">None in this period. Each call is measured since Dec 31, 2026.</p> : <>
        <table class="stats-table stats-calls"><tbody>
          <tr><th scope="row">On calls</th><td class="n">{c.time < 60_000 ? 'under 1 min' : span(c.time)}</td><td class="muted">in {count(c.count)} call{c.count === 1 ? '' : 's'}</td></tr>
          <tr><th scope="row">By OpenAI’s price list</th><td class="n">${c.dollars.toFixed(2)}</td><td class="muted">of what your ChatGPT plan includes, not an extra bill</td></tr>
          {c.measured > 0 && <tr><th scope="row">Your ChatGPT plan moved</th><td class="n">{c.points ? `${count(c.points)} point${c.points === 1 ? '' : 's'}` : 'under 1 point'}</td><td class="muted">of the week’s 100, during {c.measured < 60_000 ? 'under 1 min' : span(c.measured)} of calls</td></tr>}
        </tbody></table>
        {c.measured > 0 && <p class="note small">OpenAI gives the percentage in whole numbers, and whatever else used ChatGPT during a call is in it. Over many calls it gets closer.</p>}
      </>}
    </div>
  )
}

// The four numbers of the period. The one pressed is what the rest of the page shows.
function Tiles({ v, measure, onPick }: { v: StatsView; measure: Measure; onPick: (m: Measure) => void }) {
  const t = tokens(v.total), all = allOf(t), helpers = allOf(tokens(v.helpers))
  const part = (n: number) => { const p = all ? n / all * 100 : 0; return p > 0 && p < 1 ? 'under 1%' : `${Math.round(p)}%` }
  const more: Record<Measure, string> = {
    output: `in ${count(v.total.answers ?? 0)} steps`,
    tokens: `${part(t.read)} from the cache${helpers ? `, ${part(helpers)} by sub-agents` : ''}`,
    work: `in ${count(v.sessions!.length)} session${v.sessions!.length === 1 ? '' : 's'}`,
    messages: `in ${count(new Set(v.sessions!.map(folderOf)).size)} folder${new Set(v.sessions!.map(folderOf)).size === 1 ? '' : 's'}`,
  }
  return (
    <div class="stats-tiles" role="group" aria-label="What to show">
      {order.map((m) => <button key={m} aria-pressed={m === measure} onClick={() => onPick(m)}>
        <span>{measures[m].name}</span><b>{measures[m].says(measures[m].used(v.total))}</b><small>{more[m]}</small>
      </button>)}
    </div>
  )
}

// A round number at or above the highest bar, and the lines up to it.
function scale(top: number, time: boolean) {
  const unit = time ? 3600_000 : 1
  const x = Math.max(top / unit, time ? 1 / 6 : 1) / 3, ten = 10 ** Math.floor(Math.log10(x))
  let step = [1, 2, 2.5, 5, 10].map((n) => n * ten).find((n) => n >= x)!
  if (time && x < 1) step = [1 / 12, 1 / 6, .25, .5, 1].find((n) => n >= x)!
  if (!time) step = Math.max(1, Math.ceil(step))
  const n = Math.max(1, Math.ceil(top / unit / step))
  return Array.from({ length: n + 1 }, (_, i) => i * step * unit)
}

function Bars({ v, measure }: { v: StatsView; measure: Measure }) {
  const m = measures[measure], bars = v.bars ?? [], models = v.models ?? []
  const [at, setAt] = useState(-1)
  const [table, setTable] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(800)
  useEffect(() => {
    if (!box.current) return
    const o = new ResizeObserver(([e]) => setWidth(e.contentRect.width))
    o.observe(box.current)
    return () => o.disconnect()
  }, [table])
  // The parts of a bar, from the bottom up: always in the same order, the others last.
  const parts = (b: StatsBar) => {
    if (!m.model) return [{ name: m.name, color: 'var(--series-none)', n: m.used(b.used) }].filter((p) => p.n > 0)
    const by = models.slice(0, colored).map((id, i) => ({ name: modelWords(id), color: colorOf(i), n: b.used.models?.[id] ? m.model!(b.used.models[id]!) : 0 }))
    const rest = models.slice(colored).reduce((n, id) => n + (b.used.models?.[id] ? m.model!(b.used.models[id]!) : 0), 0)
    return [...by, { name: 'Other models', color: colorOf(-1), n: rest }].filter((p) => p.n > 0)
  }
  const drawn = bars.map(parts)
  const legend = m.model ? [...models.slice(0, colored).map((id, i) => ({ name: modelWords(id), color: colorOf(i) })), { name: 'Other models', color: colorOf(-1) }].filter((l) => drawn.some((d) => d.some((p) => p.name === l.name))) : []
  const lines = scale(Math.max(...bars.map((b) => m.used(b.used))), measure === 'work'), top = lines[lines.length - 1]
  const every = Math.max(1, Math.ceil(bars.length / Math.max(1, Math.floor(width / 64))))
  const shown = at >= 0 && at < bars.length ? bars[at] : null
  const key = (e: KeyboardEvent) => {
    const to = e.key === 'ArrowRight' ? Math.min(bars.length - 1, at + 1) : e.key === 'ArrowLeft' ? Math.max(0, (at < 0 ? bars.length : at) - 1) : e.key === 'Escape' ? -1 : null
    if (to !== null) { e.preventDefault(); setAt(to) }
  }
  return (
    <div class="stats-card">
      <div class="stats-card-head">
        <h2>{m.name}, by {bars[0]?.days > 1 || bars.length > 100 || bars.some((b) => b.days > 1) ? 'week' : 'day'}</h2>
        {legend.length > 1 && !table && <div class="stats-legend">{legend.map((l) => <span key={l.name}><i style={{ background: l.color }} />{l.name}</span>)}</div>}
        <button class="link-btn" aria-pressed={table} onClick={() => { setTable(!table); setAt(-1) }}>{table ? 'As a chart' : 'As a table'}</button>
      </div>
      {table ? (
        <div class="stats-scroll"><table class="stats-table">
          <thead><tr><th>{bars.some((b) => b.days > 1) ? 'Week' : 'Day'}</th>{legend.length > 1 && legend.map((l) => <th key={l.name} class="n">{l.name}</th>)}<th class="n">{legend.length > 1 ? 'Together' : m.name}</th></tr></thead>
          <tbody>{bars.map((b, i) => ({ b, d: drawn[i] })).reverse().map(({ b, d }) => (
            <tr key={b.day}><td>{dayName(b, true)}</td>{legend.length > 1 && legend.map((l) => <td key={l.name} class="n">{m.says(d.find((p) => p.name === l.name)?.n ?? 0)}</td>)}<td class="n">{m.says(m.used(b.used))}</td></tr>
          ))}</tbody>
        </table></div>
      ) : (
        <div class="stats-chart" tabIndex={0} role="group" aria-label={`${m.name}. Arrow keys go through the bars`} onKeyDown={key} onBlur={() => setAt(-1)} onPointerLeave={() => setAt(-1)}>
          <div class="stats-lines" aria-hidden="true">{lines.map((n) => <div key={n} style={{ bottom: `${n / top * 100}%` }}><span>{n ? m.says(n) : '0'}</span></div>)}</div>
          <div class="stats-plot" ref={box}>
            {drawn.map((d, i) => (
              <div key={bars[i].day} class={`stats-bar${i === at ? ' on' : ''}`} onPointerEnter={() => setAt(i)}>
                <div style={{ height: `${m.used(bars[i].used) / top * 100}%` }}>{[...d].reverse().map((p) => <i key={p.name} style={{ flexGrow: p.n, background: p.color }} />)}</div>
                {i % every === 0 && i + every / 2 < bars.length && <span>{dayName(bars[i])}</span>}
              </div>
            ))}
            {shown && <div class="stats-tip" role="status" style={{ left: `${(at + .5) / bars.length * 100}%`, transform: `translateX(${at / bars.length > .7 ? 'calc(-100% - 14px)' : '14px'})` }}>
              <span class="muted">{dayName(shown, true)}</span>
              <b>{m.says(m.used(shown.used))}</b>
              {drawn[at].length > 0 && legend.length > 1 && [...drawn[at]].reverse().map((p) => <span key={p.name} class="stats-tip-row"><i style={{ background: p.color }} /><b>{m.says(p.n)}</b>{p.name}</span>)}
            </div>}
          </div>
        </div>
      )}
    </div>
  )
}

type Line = { key: string; name: string; folder?: string; row: StatsRow; inside: StatsRow[] }
const agentKey = (p: PaneRef) => `${p.target}/${p.namespace}/${p.agent}`
const folderOf = (r: StatsRow) => `${agentKey(r.pane)}/${r.path}`
const few = 12

// Folders, each with its sessions in it, or all sessions. A column's name sorts by it.
function Ranking({ v, measure, onPick, onOpen }: { v: StatsView; measure: Measure; onPick: (m: Measure) => void; onOpen: (p: PaneRef) => void }) {
  const [by, setBy] = useState(() => choice('stats.by', ['folder', 'session'] as const, 'folder'))
  const [open, setOpen] = useState<string[]>([])
  const [all, setAll] = useState(false)
  const m = measures[measure], rows = v.sessions ?? []
  const sorted = (l: Line[]) => l.sort((x, y) => m.of(y.row) - m.of(x.row) || y.row.last - x.row.last)
  const line = (r: StatsRow, i: number, folder = true): Line => ({ key: `${folderOf(r)}/${r.pane.session}/${i}`, name: r.pane.session, folder: folder ? r.workspace : undefined, row: r, inside: [] })
  let lines: Line[]
  if (by === 'session') lines = sorted(rows.map((r, i) => line(r, i)))
  else {
    const g = new Map<string, Line>()
    for (const r of rows) {
      const k = folderOf(r), had = g.get(k)
      if (!had) { g.set(k, { key: k, name: r.workspace, row: { ...r }, inside: [r] }); continue }
      const s = had.row
      s.output += r.output; s.tokens += r.tokens; s.helpers += r.helpers; s.messages += r.messages; s.work += r.work; s.last = Math.max(s.last, r.last)
      had.inside.push(r)
    }
    lines = sorted([...g.values()])
  }
  const most = Math.max(1, ...lines.map((l) => m.of(l.row)))
  const several = new Set(rows.map((r) => agentKey(r.pane))).size > 1
  const program = (r: StatsRow) => v.programs?.find((x) => x.key === agentKey(r.pane))?.label ?? r.pane.agent
  const cells = (r: StatsRow) => <>
    <td class="stats-share"><div><i style={{ width: `${m.of(r) / most * 100}%` }} /></div></td>
    {order.map((x) => <td key={x} class={`n c-${x}${x === measure ? ' on' : ''}`}>{measures[x].says(measures[x].of(r))}</td>)}
    <td class="n c-last">{ago(new Date(r.last).toISOString(), Date.now())}</td>
  </>
  const session = (l: Line, under = false) => (
    <tr key={l.key} class={under ? 'under' : ''}>
      <th scope="row">{l.row.listed ? <button class="stats-name" title={`Open ${l.name}`} onClick={() => onOpen(l.row.pane)}>{l.name}</button> : <span class="stats-name gone" title={`${l.name}: it isn’t in your list any more`}>{l.name}</span>}
        {(l.folder && l.folder !== HOME || several && l.folder) && <small>{[l.folder !== HOME && l.folder, several && program(l.row)].filter(Boolean).join(' · ')}</small>}</th>
      {cells(l.row)}
    </tr>
  )
  const shown = all ? lines : lines.slice(0, few)
  return (
    <div class="stats-card">
      <div class="stats-card-head">
        <div class="seg" role="group" aria-label="Group by">
          {(['folder', 'session'] as const).map((x) => <button key={x} aria-pressed={by === x} onClick={() => { setBy(x); setAll(false); localStorage.setItem('stats.by', x) }}>{x === 'folder' ? 'By folder' : 'By session'}</button>)}
        </div>
      </div>
      <table class="stats-table stats-rank">
        <thead><tr><th>{by === 'folder' ? 'Folder' : 'Session'}</th><th class="stats-share" aria-hidden="true" />
          {order.map((x) => <th key={x} class={`n c-${x}`} aria-sort={x === measure ? 'descending' : undefined}><button onClick={() => onPick(x)}>{measures[x].name}{x === measure ? ' ↓' : ''}</button></th>)}
          <th class="n c-last">Last used</th></tr></thead>
        <tbody>{shown.map((l) => by === 'session' ? session(l) : <>
          <tr key={l.key}>
            <th scope="row"><button class="stats-name" aria-expanded={open.includes(l.key)} title={l.row.path} onClick={() => setOpen(open.includes(l.key) ? open.filter((k) => k !== l.key) : [...open, l.key])}>
              <span aria-hidden="true">{open.includes(l.key) ? '▾' : '▸'}</span><FolderIcon />{l.name}</button>
              <small>{l.inside.length} session{l.inside.length === 1 ? '' : 's'}{several ? ` · ${program(l.row)}` : ''}</small></th>
            {cells(l.row)}
          </tr>
          {open.includes(l.key) && <Inside key={`${l.key}/in`} lines={sorted(l.inside.map((r, i) => line(r, i, false)))} row={(x) => session(x, true)} />}
        </>)}</tbody>
      </table>
      {lines.length > few && <button class="link-btn stats-more" onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${lines.length.toLocaleString('en')}`}</button>}
    </div>
  )
}

function Inside({ lines, row }: { lines: Line[]; row: (l: Line) => ComponentChildren }) {
  const [all, setAll] = useState(false)
  return <>
    {(all ? lines : lines.slice(0, few)).map(row)}
    {lines.length > few && <tr class="under"><th colSpan={7}><button class="link-btn" onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${lines.length.toLocaleString('en')} sessions`}</button></th></tr>}
  </>
}

function ModelsUsed({ v }: { v: StatsView }) {
  const all = v.models ?? [], here = Object.entries(v.total.models ?? {}).map(([id, t]) => ({ id, t: t as T })).sort((x, y) => y.t.output - x.t.output)
  return (
    <div class="stats-card">
      <div class="stats-card-head"><h2>Models</h2></div>
      <table class="stats-table">
        <thead><tr><th>Model</th><th class="n" title="What it wrote, its thinking included">Written</th><th class="n" title="Read for the first time">Read</th><th class="n" title="The conversation so far, read again from the cache at each step">Read again</th></tr></thead>
        <tbody>{here.map(({ id, t }) => <tr key={id}><th scope="row"><i class="stats-key" style={{ background: colorOf(all.indexOf(id)) }} />{modelWords(id)}</th><td class="n">{count(t.output)}</td><td class="n">{count(t.input + t.written)}</td><td class="n">{count(t.read)}</td></tr>)}</tbody>
      </table>
    </div>
  )
}

function ToolsUsed({ used, most = 8 }: { used: Used; most?: number }) {
  const all = Object.entries(used.tools ?? {}).map(([n, c]) => ({ n: toolName(n), c: c ?? 0 })).sort((x, y) => y.c - x.c)
  const rest = all.slice(most).reduce((n, x) => n + x.c, 0)
  if (!all.length) return null
  return (
    <div class="stats-card">
      <div class="stats-card-head"><h2>Tools, by how often</h2></div>
      <table class="stats-table stats-tools"><tbody>
        {all.slice(0, most).map((x) => <tr key={x.n}><th scope="row" title={x.n}>{x.n}</th><td class="stats-share"><div><i style={{ width: `${x.c / all[0].c * 100}%` }} /></div></td><td class="n">{count(x.c)}</td></tr>)}
        {rest > 0 && <tr><th scope="row" class="muted">{all.length - most} others</th><td /><td class="n">{count(rest)}</td></tr>}
      </tbody></table>
    </div>
  )
}

// The numbers of one session, from its own page.
export function SessionNumbers({ pane }: { pane: PaneRef }) {
  const [open, setOpen] = useState(false)
  const by = useRef<HTMLButtonElement>(null)
  return <>
    <button ref={by} class="btn btn-outline btn-sm stats-btn" aria-label="Statistics of this session" title="Statistics of this session" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(!open)}><ChartIcon size={14} /></button>
    {open && <Popover label={`Statistics of ${pane.session}`} by={by} onClose={() => setOpen(false)}><Numbers pane={pane} /></Popover>}
  </>
}

function Numbers({ pane }: { pane: PaneRef }) {
  const { v } = useStats(() => Backend.SessionStatistics(pane), [pane.target, pane.namespace, pane.agent, pane.session])
  if (!v) return <p class="note">Reading…</p>
  if (!v.known) return <p class="note">{v.progress.reading ? `Reading the files${v.progress.total > 20 ? `: ${v.progress.done.toLocaleString('en')} of ${v.progress.total.toLocaleString('en')}` : '…'}` : 'Nothing was counted in this session yet.'}</p>
  const line = (name: string, of: (u: Used) => string) => <tr key={name}><th scope="row">{name}</th><td class="n">{of(v.today)}</td><td class="n">{of(v.all)}</td></tr>
  const models = Object.entries(v.all.models ?? {}).map(([id, t]) => ({ id, n: (t as T).output })).sort((x, y) => y.n - x.n)
  const tools = Object.entries(v.all.tools ?? {}).sort((x, y) => (y[1] ?? 0) - (x[1] ?? 0)).slice(0, 5)
  const day = (ms: number) => new Date(ms).toLocaleDateString('en', { month: 'short', day: 'numeric' })
  return <>
    <b class="pop-title">Statistics</b>
    <table class="stats-table stats-small">
      <thead><tr><th /><th class="n">Today</th><th class="n">All</th></tr></thead>
      <tbody>{order.map((m) => line(measures[m].name, (u) => measures[m].says(measures[m].used(u))))}{line('Steps', (u) => count(u.answers ?? 0))}</tbody>
    </table>
    {v.helperCount > 0 && <p class="note small">Besides that {v.helperCount === 1 ? 'a sub-agent' : `${v.helperCount} sub-agents`}: {count(tokens(v.helpers).output)} tokens written, {count(allOf(tokens(v.helpers)))} in all.</p>}
    {models.length > 0 && <p class="note small">Models: {models.map((x) => models.length > 1 ? `${modelWords(x.id)} (${count(x.n)} written)` : modelWords(x.id)).join(', ')}.</p>}
    {tools.length > 0 && <p class="note small">Most used tools: {tools.map(([n, c]) => `${toolName(n)} ${count(c ?? 0)}`).join(', ')}.</p>}
    <p class="note small">{day(v.first) === day(v.last) ? `Used on ${day(v.first)}.` : `From ${day(v.first)} to ${day(v.last)}.`}</p>
  </>
}
