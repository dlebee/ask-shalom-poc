import { useEffect, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AgentView, AppInfo, Settings, TargetView, VaultState, VoiceSettings, VoiceSetup } from '../api'
import { VoiceSetupBody } from './VoiceButtons'
import { VoiceTuning } from './VoiceTuning'
import type { Route } from '../app'
import { Brand } from '../icons'
import { ModeBadge, ago, errText } from './common'
import { AddTarget, here, shows } from './AddTarget'
import { LinkSetup } from './LinkSetup'
import { CallStrip } from './Composer'
import { BackgroundModelFields, ShalomModelFields } from './Models'

// RemoveRow stands in the target's place until the owner has said yes or no.
function RemoveRow({ t, onRemove, onCancel }: { t: TargetView; onRemove: () => void; onCancel: () => void }) {
  return (
    <tr>
      <td colSpan={7}>
        <div class="stack-2" role="group" aria-label={`Remove ${t.ref.name}?`}>
          <b>Remove {t.ref.name} from Ask Shalom?</b>
          <span class="small">Its agents leave the menu. They keep running there, nothing on the cluster is deleted. You can add it again any time.</span>
          <span class="ask-actions">
            <button class="btn btn-hi" onClick={onRemove}>Remove</button>
            <button class="btn btn-outline" onClick={onCancel}>Cancel</button>
          </span>
        </div>
      </td>
    </tr>
  )
}

type Props = {
  page: 'targets' | 'voice' | 'integrations'
  info: AppInfo
  onPage: (r: Route) => void
  onSettings: (s: Settings) => void
  onDone: () => void
}

export function SettingsScreen({ page, info, onPage, onSettings, onDone }: Props) {
  const theme = info.settings.theme || 'system'
  return (
    <>
      <header class="topbar">
        <div class="topbar-left">
          <Brand />
          <span class="divider" />
          <span class="topbar-title">Settings</span>
          <nav class="tabs" aria-label="Settings">
            <button class="tab" aria-current={page === 'targets' ? 'page' : undefined} onClick={() => onPage('targets')}>Targets</button>
            <button class="tab" aria-current={page === 'voice' ? 'page' : undefined} onClick={() => onPage('voice')}>Voice</button>
            <button class="tab" aria-current={page === 'integrations' ? 'page' : undefined} onClick={() => onPage('integrations')}>Integrations</button>
          </nav>
          <ModeBadge mode={info.mode} />
        </div>
        <div class="topbar-left">
          <div class="seg" role="group" aria-label="Theme">
            {['system', 'light', 'dark'].map((t) => (
              <button aria-pressed={theme === t} onClick={() => Backend.SetTheme(t).then(onSettings)}>
                {t[0].toUpperCase() + t.slice(1)}
              </button>
            ))}
          </div>
          <button class="btn btn-primary" onClick={onDone}>Done</button>
        </div>
      </header>
      <CallStrip />
      {page === 'targets' ? <Targets onSettings={onSettings} /> : page === 'integrations' ? <Integrations /> : <Voice info={info} onSettings={onSettings} />}
    </>
  )
}

const platformLabel = (p: string) => (p === 'kubernetes' ? 'Kubernetes' : p === 'kevaso' ? 'Kevaso' : p)

// Programs are those of this Mac whose sessions are shown, each an agent in the menu.
function Programs({ mac, link, setLink, onAdd, onSettings, onChange }: { mac?: TargetView; link: string; setLink: (s: string) => void; onAdd: (kind: string) => void; onSettings: (s: Settings) => void; onChange: () => Promise<unknown> }) {
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [removing, setRemoving] = useState('')
  const [error, setError] = useState('')
  const context = mac?.ref.context
  useEffect(() => {
    let live = true
    const look = () => Backend.Agents().then((a) => { if (live) setAgents((a ?? []).filter((x) => x.computer)) }, () => {})
    void look()
    const t = setInterval(look, 20000)
    return () => { live = false; clearInterval(t) }
  }, [context])
  const shown = here.filter((k) => mac && shows(mac.ref.context, k.id)), rest = here.filter((k) => !shown.includes(k))
  const remove = async (kind: string) => {
    setRemoving('')
    setError('')
    try {
      onSettings(shown.length > 1 ? await Backend.ShowProgram(kind, false) : await Backend.RemoveTarget(mac!.ref.name))
      await onChange()
    } catch (e) { setError(errText(e)) }
  }
  return <>
    {mac?.error && <p class="form-error" role="alert">{mac.error}</p>}
    {error && <p class="form-error" role="alert">{error}</p>}
    {shown.length === 0 ? <p class="note">None yet. Add the programs whose sessions you want to see here.</p> : (
      <table class="table">
        <thead><tr>
          <th scope="col" style={{ width: '22%' }}>Program</th>
          <th scope="col" style={{ width: '15%' }}>In the menu</th>
          <th scope="col" style={{ width: '18%' }}>Sessions</th>
          <th scope="col" style={{ width: '11%' }}>State</th>
          <th scope="col" style={{ width: '30%' }}>Extension</th>
          <th scope="col" style={{ width: '4%' }}><span class="sr-only">Remove</span></th>
        </tr></thead>
        <tbody>{shown.map((k) => {
          if (removing === k.id) return (
            <tr key={k.id}><td colSpan={6}><div class="stack-2" role="group" aria-label={`Stop showing ${k.name}?`}>
              <b>Stop showing {k.name} in Ask Shalom?</b>
              <span class="small">Its sessions leave the menu. In {k.name} itself they stay as they are{k.id === 'claude' && link !== 'missing' ? ', and the Claude Code extension stays too' : ''}. You can add it again any time.</span>
              <span class="ask-actions"><button class="btn btn-hi" onClick={() => remove(k.id)}>Stop showing it</button><button class="btn btn-outline" onClick={() => setRemoving('')}>Cancel</button></span>
            </div></td></tr>
          )
          const a = agents?.find((x) => x.program === k.id), all = a?.sessions ?? [], away = all.filter((x) => x.archived).length
          return (
            <tr key={k.id}>
              <th scope="row"><span class="program">{k.icon}{k.name}</span></th>
              <td>{a?.name ?? '…'}</td>
              <td class="nowrap">{!a ? '…' : a.error ? '—' : <>{all.length - away}{away > 0 && <span class="muted"> · {away} archived</span>}</>}</td>
              <td>{a?.error ? <span class="err small">{a.error}</span> : <span class="ok">Added</span>}</td>
              <td class={k.id === 'claude' ? 'program-link' : 'muted'}>{k.id === 'claude' ? <LinkSetup link={link} setLink={setLink} /> : '—'}</td>
              <td><button class="icon-btn" aria-label={`Stop showing ${k.name}`} title="Stop showing it. Your sessions stay as they are" onClick={() => setRemoving(k.id)}>×</button></td>
            </tr>
          )
        })}</tbody>
      </table>
    )}
    {rest.length > 0 && <div class="program-more"><span class="muted">{shown.length ? 'Not added:' : 'Add:'}</span>{rest.map((k) => <button key={k.id} class="btn btn-outline btn-sm" onClick={() => onAdd(k.id)}>{k.name}…</button>)}</div>}
  </>
}

function Targets({ onSettings }: { onSettings: (s: Settings) => void }) {
  const [targets, setTargets] = useState<TargetView[] | null>(null)
  const [installing, setInstalling] = useState<string>('')
  const [error, setError] = useState('')
  const [now, setNow] = useState(Date.now())
  const [link, setLink] = useState('') // Ask Shalom Link: missing, old or installed

  const load = () => Backend.Targets().then((t) => setTargets(t ?? []))
  useEffect(() => {
    load()
    Backend.Link().then(setLink)
    const t = setInterval(() => { setNow(Date.now()) }, 5000)
    const r = setInterval(load, 20000)
    return () => { clearInterval(t); clearInterval(r) }
  }, [])

  const [adding, setAdding] = useState('') // 'all', or the kind to begin with
  const clusters = targets?.filter((t) => t.ref.platform !== 'local') ?? []
  const [removing, setRemoving] = useState('') // asked for, not confirmed yet
  const remove = async (name: string) => {
    setRemoving('')
    onSettings(await Backend.RemoveTarget(name))
    await load()
  }
  const install = async (name: string) => {
    setInstalling(name)
    setError('')
    try {
      await Backend.InstallDefinition(name)
    } catch (e) { setError(errText(e)) }
    setInstalling('')
    load()
  }
  const unlock = async (t: TargetView) => {
    setInstalling(t.ref.name)
    setError('')
    try { await Backend.OpenVault(t.vault!, t.ref.name) } catch (e) { setError(errText(e)) }
    setInstalling('')
    load()
  }

  return (
    <main class="page">
      <div class="page-head">
        <h1>Targets</h1>
        <p>Where Ask Shalom finds your agents: clusters, using the access you already have on this Mac, and this Mac itself.</p>
      </div>

      <section class="section">
        <div class="row-between">
          <h2>On this Mac</h2>
          <button class="btn btn-primary" onClick={() => setAdding('all')}>Add a target…</button>
        </div>
        {error && <p class="form-error" role="alert">{error}</p>}
        {targets && <Programs mac={targets.find((t) => t.ref.platform === 'local')} link={link} setLink={setLink} onAdd={setAdding} onSettings={onSettings} onChange={load} />}
      </section>

      <section class="section">
        <h2>Clusters</h2>
        {targets && clusters.length === 0 && <p class="note">None yet. Add one your agents run on.</p>}
        {clusters.length > 0 && (
          <table class="table">
            <thead><tr>
              <th scope="col" style={{ width: '13%' }}>Target</th>
              <th scope="col" style={{ width: '11%' }}>Platform</th>
              <th scope="col" style={{ width: '26%' }}>Config file · context</th>
              <th scope="col" style={{ width: '14%' }}>Agent definition</th>
              <th scope="col" style={{ width: '24%' }}>Controller</th>
              <th scope="col" style={{ width: '8%' }}>Agents</th>
              <th scope="col" style={{ width: '4%' }}><span class="sr-only">Remove</span></th>
            </tr></thead>
            <tbody>
              {clusters.map((t) => removing === t.ref.name ? (
                <RemoveRow key={t.ref.name} t={t} onRemove={() => remove(t.ref.name)} onCancel={() => setRemoving('')} />
              ) : (
                <tr key={t.ref.name}>
                  <th scope="row">{t.ref.name}</th>
                  <td>{platformLabel(t.ref.platform)}</td>
                  <td class="mono">{t.ref.config} · {t.ref.context}</td>
                  <td class={t.health.definitionInstalled ? 'ok' : 'muted'}>
                    {t.error && !t.health.reachable ? <span class="err">Unreachable</span>
                      : t.health.definitionInstalled ? `Installed · ${t.health.version || 'v1'}` : 'Not installed'}
                  </td>
                  <td>
                    {t.error && !t.health.reachable ? (t.vault ? (
                      <div class="stack-2">
                        <button class="btn btn-hi" disabled={installing === t.ref.name} onClick={() => unlock(t)}>{installing === t.ref.name ? 'Waiting for your yes…' : `Open vault ${t.vault}`}</button>
                        <span class="small muted">Its access is in credential-vault, which is closed</span>
                      </div>
                    ) : <span class="err small">{t.error}</span>)
                      : !t.health.definitionInstalled ? (
                        <button class="btn btn-hi" disabled={installing === t.ref.name} onClick={() => install(t.ref.name)}>
                          {installing === t.ref.name ? 'Installing…' : 'Install definition + controller'}
                        </button>
                      ) : <Controller t={t} now={now} />}
                  </td>
                  <td class={t.health.definitionInstalled ? '' : 'muted'}>{t.health.definitionInstalled ? t.agents : '—'}</td>
                  <td><button class="icon-btn" aria-label={`Remove ${t.ref.name}`} title="Remove from this Mac" onClick={() => setRemoving(t.ref.name)}>×</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {adding && targets && <AddTarget first={adding} targets={targets} link={link} setLink={setLink} onSettings={onSettings} onChange={load} onClose={() => { setAdding(''); void load() }} />}

      <p class="note">Ask Shalom keeps only which contexts you picked, on this Mac. Your credentials stay in your Kevaso config and kubeconfig. Agents, sessions and health are read live from each target.</p>
    </main>
  )
}

// Integrations are other apps on this Mac that Ask Shalom can use.
function Integrations() {
  const [v, setV] = useState<VaultState | null>(null)
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const load = () => Backend.Vault().then(setV)
  useEffect(() => { load(); const t = setInterval(load, 5000); return () => clearInterval(t) }, [])
  const open = async (name: string) => {
    setBusy(name)
    setError('')
    try { setV(await Backend.OpenVault(name, '')) } catch (e) { setError(errText(e)); load() }
    setBusy('')
  }
  const state = !v ? '' : !v.installed ? 'Not on this Mac' : !v.running ? 'Not running' : v.paired ? 'Connected' : 'Found, not paired yet'
  return (
    <main class="page">
      <div class="page-head">
        <h1>Integrations</h1>
        <p>Other apps on this Mac that Ask Shalom works with. It finds them by itself.</p>
      </div>
      <section class="section">
        <div class="card" style={{ maxWidth: '680px' }}>
          <div class="card-head">
            <b>credential-vault</b>
            <span class={`small ${state === 'Connected' ? 'ok' : 'muted'}`}>{state}{v?.version && ` · ${v.version}`}</span>
          </div>
          <div class="card-row"><span class="note">Keeps the access to your clusters locked away until you allow it with Touch ID. When a target's vault is closed, Ask Shalom offers to open it. It never sees what is inside.</span></div>
          {(v?.vaults ?? []).map((x) => (
            <div class="card-row" key={x.name}>
              <span class="mono" style={{ fontSize: '13px' }}>{x.name}</span>
              {x.open ? <span class="ok">Open</span>
                : v!.paired ? <button class="btn btn-outline btn-sm" disabled={!!busy} onClick={() => open(x.name)}>{busy === x.name ? 'Waiting for your yes…' : 'Open…'}</button>
                : <span class="muted">Closed</span>}
            </div>
          ))}
          {v?.running && !v.paired && (
            <div class="card-row"><span class="note">To let it ask: in credential-vault, open Settings, then MCP. Turn on <b>Let AI apps use credential-vault</b> and add a pairing named <b>Ask Shalom</b>. You don't have to copy the code.</span></div>
          )}
          {error && <p class="form-error" role="alert" style={{ margin: '10px 14px' }}>{error}</p>}
        </div>
      </section>
    </main>
  )
}

function Controller({ t, now }: { t: TargetView; now: number }) {
  const s = t.health.controllerState
  const cls = s === 'healthy' ? 'ok' : s === 'degraded' ? 'warn' : 'err'
  const label = s ? s[0].toUpperCase() + s.slice(1) : 'Unknown'
  return (
    <div class="stack-2">
      <span class={cls}>● {label}</span>
      <span class="small muted">{t.health.message || `in ask-shalom · checked ${ago(t.checked, now)}`}</span>
    </div>
  )
}

const engines = [
  { id: 'local-parts', title: 'On this Mac', text: "Whisper hears you, Shalom's model decides, and the voice you pick below answers. Your voice never leaves this Mac." },
  { id: 'gpt-live', title: 'GPT Live', text: 'GPT talks with you, quicker and more like a phone call, and hands your requests to Shalom. During a call your voice and the answers go to OpenAI, through your ChatGPT sign-in in Codex. It takes about $0.05 a minute of what your plan includes.' },
]

const toolList: [string, string][] = [
  ['list_agents', 'every agent, every target'], ['list_sessions', "an agent's sessions"],
  ['session_status', 'running, done, needs you'], ['read_panes', 'what a session shows'],
  ['send_to_session', 'your words, to one session'], ['ask_session', 'a side question, its work goes on'], ['start_session', 'a new session on an agent'],
  ['show_pane', 'bring a pane into focus'], ['answer', 'approve or decline'], ['set_reminder', 'how often it tells you what waits'],
]

function SpeechModel() {
  const [s, setS] = useState<VoiceSetup | null>(null)
  useEffect(() => { Backend.VoiceSetup().then(setS) }, [])
  if (!s || s.ready) return null
  return <div class="voice-setup" role="status"><b>Voice isn't ready on this Mac yet</b><VoiceSetupBody setup={s} onReady={() => Backend.VoiceSetup().then(setS)} /></div>
}

function Voice({ info, onSettings }: { info: AppInfo; onSettings: (s: Settings) => void }) {
  const [v, setV] = useState<VoiceSettings>(info.settings.voice)
  const [noGPT, setNoGPT] = useState('')
  useEffect(() => { Backend.LiveProblem().then(setNoGPT) }, [])
  const engine = v.engine === 'gpt-live' ? v.engine : 'local-parts'
  const save = (patch: Partial<VoiceSettings>) => {
    const next = { ...v, ...patch }
    setV(next)
    Backend.SetVoice(next).then(onSettings)
  }
  return (
    <main class="page">
      <div class="voice-grid">
        <div>
          <div class="page-head">
            <h1>Voice</h1>
            <p>One voice for all your agents and sessions. It reaches them only through Ask Shalom.</p>
          </div>
          <SpeechModel />
          <fieldset>
            <legend>Who you talk to on a call</legend>
            {engines.map((e) => {
              const no = e.id === 'gpt-live' ? noGPT : ''
              return (
                <label class="choice radio" key={e.id}>
                  <input type="radio" name="engine" checked={engine === e.id} disabled={!!no} onChange={() => save({ engine: e.id })} />
                  <span class="choice-text"><b>{e.title}</b><span>{e.text}{no && ` ${no}`}</span></span>
                </label>
              )
            })}
            {engine !== 'gpt-live' && (
              <label class="choice small-choice">
                <input type="checkbox" checked={v.word} onChange={(e) => save({ word: e.currentTarget.checked })} />
                <span class="choice-text"><b>Only listen after “Hey Shalom” or “Ask Shalom”</b><span>The call stays on, and ignores everything else that is said. Once you have called it, just keep talking.</span></span>
              </label>
            )}
            {engine !== 'gpt-live' && v.word && (
              <label class="choice small-choice">
                <span class="choice-text"><b>Say it again after a silence of</b><span>Counted from your last words, or from the end of its answer.</span></span>
                <select value={String(v.awake || 20)} onChange={(e) => save({ awake: Number(e.currentTarget.value) })}>{[[-1, 'none: every time'], [10, '10 seconds'], [20, '20 seconds'], [60, '1 minute'], [300, '5 minutes']].map(([n, t]) => <option key={n} value={String(n)}>{t}</option>)}</select>
              </label>
            )}
            {engine === 'gpt-live' && (
              <label class="choice small-choice">
                <span class="choice-text"><b>Hang up when nobody speaks for</b><span>A call counts by the minute, also while it is quiet.</span></span>
                <select value={String(v.quiet || 60)} onChange={(e) => save({ quiet: Number(e.currentTarget.value) })}>{[[20, '20 seconds'], [60, '1 minute'], [120, '2 minutes'], [300, '5 minutes']].map(([n, t]) => <option key={n} value={String(n)}>{t}</option>)}</select>
              </label>
            )}
            {engine === 'gpt-live' && (
              <label class="choice small-choice">
                <input type="checkbox" checked={v.wake} onChange={(e) => save({ wake: e.currentTarget.checked })} />
                <span class="choice-text"><b>Then wait for “Shalom”</b><span>GPT hangs up after that silence, or when you say goodbye. Say “Shalom” or press Resume to call it again, until you press Hang up. The waiting is done on this Mac and costs nothing. Off: the call just ends.</span></span>
              </label>
            )}
          </fieldset>
          <section class="tune">
            <h2 class="h2">Shalom's model</h2>
            <p class="note">It reads what you said and passes it to the right agent, {engine === 'gpt-live' ? 'also on a call with GPT' : 'typed or spoken'}. A small, quick one does well.</p>
            <ShalomModelFields />
          </section>
          <section class="tune">
            <h2 class="h2">Background actions model</h2>
            <p class="note">It does small jobs while you do something else, by reading the last answer of a session. The small model on this Mac does them for free, and nothing leaves this Mac. Any other one reads those answers too, and counts on your plan.</p>
            <BackgroundModelFields onSettings={onSettings} />
          </section>
          <VoiceTuning v={v} save={save} onSettings={(s) => { setV(s.voice); onSettings(s) }} />
        </div>
        <div>
          <fieldset style={{ gap: '8px' }}>
            <legend>How you talk to Shalom</legend>
            <label class="choice small-choice">
              <input type="checkbox" checked={v.pushToTalk} onChange={(e) => save({ pushToTalk: e.currentTarget.checked })} />
              <span class="choice-text"><b>Click to talk</b><span>Click the mic and your words fill the message box. Click again to stop, then send.</span></span>
            </label>
            <label class="choice small-choice">
              <input type="checkbox" checked={v.liveCall} onChange={(e) => save({ liveCall: e.currentTarget.checked })} />
              <span class="choice-text"><b>Live call</b><span>Talk back and forth, like a phone call, until you hang up.</span></span>
            </label>
            <label class="choice small-choice">
              <input type="checkbox" checked={v.readAloud} onChange={(e) => save({ readAloud: e.currentTarget.checked })} />
              <span class="choice-text"><b>Read answers aloud</b><span>Also when you type. A call always answers aloud.</span></span>
            </label>
            <label class="choice small-choice">
              <span class="choice-text"><b>Tell me what is waiting for me</b><span>Aloud, also outside a call: who needs you, and what finished that you haven't seen. Not while you are away or the microphone is in use, and only when there is something.</span></span>
              <select value={String(v.remind)} onChange={(e) => save({ remind: Number(e.currentTarget.value) })}>{[...new Set([0, 5, 10, 15, 30, 60, v.remind])].sort((a, b) => a - b).map((n) => <option key={n} value={String(n)}>{n === 0 ? 'Never' : n === 60 ? 'Every hour' : `Every ${n} minutes`}</option>)}</select>
            </label>
          </fieldset>
          <h2 class="h2" style={{ paddingTop: '6px' }}>What the voice can do</h2>
          <p class="note">Whatever you pick, it talks to Ask Shalom through MCP, with the same tools. Any MCP client, such as Claude Code, can use them too:</p>
          <div class="tools">
            {toolList.map(([n, d]) => <div key={n}><span>{n}</span><span>{d}</span></div>)}
          </div>
          <p class="note" style={{ fontSize: '13px' }}>Shalom remembers your conversation with it, on this Mac only, compacted when it gets long. The agents' work stays in their own sessions.</p>
        </div>
      </div>
    </main>
  )
}
