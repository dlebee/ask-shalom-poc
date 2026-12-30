import { useEffect, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { AppInfo, ConfigFile, Settings, TargetView, VaultState, VoiceSettings, VoiceSetup } from '../api'
import { VoiceSetupBody } from './VoiceButtons'
import { VoiceTuning } from './VoiceTuning'
import type { Route } from '../app'
import { Brand } from '../icons'
import { ModeBadge, ago, errText } from './common'
import { CallStrip } from './Composer'
import { BackgroundModelFields, ShalomModelFields } from './Models'

// LinkSetup is the extension for Claude that takes messages for the sessions open there: for this Mac what the
// controller is for a cluster, only optional.
function LinkSetup({ link, setLink }: { link: string; setLink: (s: string) => void }) {
  const [error, setError] = useState('')
  const [fresh, setFresh] = useState(false) // installed just now
  const [asking, setAsking] = useState(false) // Claude Code itself doesn't ask before it loads one
  const set = async (how: () => Promise<string>, isNew: boolean) => {
    setError('')
    setAsking(false)
    try { setLink(await how()); setFresh(isNew) } catch (e) { setError(errText(e)) }
  }
  if (asking && link === 'installed') return (
    <div class="stack-2" role="group" aria-label="Remove the extension?">
      <b>Remove “Ask Shalom Link” from Claude Code?</b>
      <span class="small">You can't write from here to a session that is open in Claude then, or archive one of Claude Desktop. The others still work.</span>
      <span class="ask-actions">
        <button class="btn btn-hi" onClick={() => set(Backend.RemoveLink, false)}>Remove</button>
        <button class="btn btn-outline" onClick={() => setAsking(false)}>Cancel</button>
      </span>
    </div>
  )
  if (asking) return (
    <div class="stack-2" role="group" aria-label="Install the extension?">
      <b>Add “Ask Shalom Link” to Claude Code?</b>
      <span class="small">Claude loads it into every session it starts, in the terminal and in Claude Desktop's Code tab. It passes on the messages you write in Ask Shalom, and has Claude Desktop archive a session when you choose that here.</span>
      <span class="small muted">No microphone, nothing sent anywhere, and your conversations aren't read. Any program you run on this Mac could leave a message or such a request for it too.</span>
      <span class="ask-actions">
        <button class="btn btn-hi" onClick={() => set(Backend.InstallLink, true)}>Install</button>
        <button class="btn btn-outline" onClick={() => setAsking(false)}>Cancel</button>
      </span>
    </div>
  )
  return (
    <div class="stack-2">
      {link === 'installed'
        ? <button class="btn btn-outline btn-sm" onClick={() => setAsking(true)}>Remove extension…</button>
        : link && <button class="btn btn-hi" onClick={() => setAsking(true)}>{link === 'old' ? 'Update extension…' : 'Install extension…'}</button>}
      {error ? <span class="err small">{error}</span>
        : fresh ? <span class="small muted">Quit and reopen Claude for the sessions open now</span>
        : link === 'missing' && <span class="small muted">Only needed to write to sessions while they are open in Claude, and to archive those of Claude Desktop</span>}
    </div>
  )
}

// RemoveRow stands in the target's place until the owner has said yes or no.
function RemoveRow({ t, onRemove, onCancel }: { t: TargetView; onRemove: () => void; onCancel: () => void }) {
  return (
    <tr>
      <td colSpan={7}>
        <div class="stack-2" role="group" aria-label={`Remove ${t.ref.name}?`}>
          <b>Remove {t.ref.name} from Ask Shalom?</b>
          <span class="small">{t.ref.platform === 'local'
            ? 'Its sessions leave the menu. In Claude they stay as they are, and the Claude Code extension stays too.'
            : 'Its agents leave the menu. They keep running there, nothing on the cluster is deleted.'} You can add it again any time.</span>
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

const platformLabel = (p: string) => (p === 'kubernetes' ? 'Kubernetes' : p === 'kevaso' ? 'Kevaso' : p === 'local' ? 'This Mac' : p)

function Targets({ onSettings }: { onSettings: (s: Settings) => void }) {
  const [targets, setTargets] = useState<TargetView[] | null>(null)
  const [files, setFiles] = useState<ConfigFile[]>([])
  const [installing, setInstalling] = useState<string>('')
  const [error, setError] = useState('')
  const [now, setNow] = useState(Date.now())
  const [link, setLink] = useState('') // Ask Shalom Link: missing, old or installed

  const load = () => Backend.Targets().then((t) => setTargets(t ?? []))
  useEffect(() => {
    load()
    Backend.ConfigFiles().then((f) => setFiles(f ?? []))
    Backend.Link().then(setLink)
    const t = setInterval(() => { setNow(Date.now()) }, 5000)
    const r = setInterval(load, 20000)
    return () => { clearInterval(t); clearInterval(r) }
  }, [])

  const added = (f: ConfigFile, ctx: string) => targets?.some((t) => t.ref.config === f.path && t.ref.context === ctx)

  const add = async (f: ConfigFile, ctx: string) => {
    setError('')
    try {
      onSettings(await Backend.AddTarget(f, ctx))
      await load()
    } catch (e) { setError(errText(e)) }
  }
  const addMac = async () => {
    setError('')
    try {
      onSettings(await Backend.AddComputer())
      await load()
    } catch (e) { setError(errText(e)) }
  }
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
  // What you ask for comes first.
  const show = (l: ConfigFile[]) => setFiles((fs) => [...l, ...fs.filter((x) => !l.some((y) => y.path === x.path))])
  const [path, setPath] = useState('')
  const [badFile, setBadFile] = useState('')
  const pick = async () => {
    setBadFile('')
    try {
      const f = await Backend.PickConfigFile()
      if (f?.path) show([f])
    } catch (e) { setBadFile(errText(e)) }
  }
  const read = async (e: Event) => {
    e.preventDefault()
    setBadFile('')
    try { show((await Backend.ConfigsAt(path)) ?? []); setPath('') } catch (err) { setBadFile(errText(err)) }
  }

  return (
    <main class="page">
      <div class="page-head">
        <h1>Targets</h1>
        <p>Where Ask Shalom finds your agents: clusters, using the access you already have on this Mac, and this Mac itself.</p>
      </div>

      <section class="section">
        <h2>Your targets</h2>
        {targets && targets.length === 0 && <p class="note">None yet. Add this Mac below, or a cluster: pick a config file, then a context.</p>}
        {targets && targets.length > 0 && (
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
              {targets.map((t) => removing === t.ref.name ? (
                <RemoveRow key={t.ref.name} t={t} onRemove={() => remove(t.ref.name)} onCancel={() => setRemoving('')} />
              ) : t.ref.platform === 'local' ? (
                <tr key={t.ref.name}>
                  <th scope="row">{t.ref.name}</th>
                  <td>{platformLabel(t.ref.platform)}</td>
                  <td>Your own Claude sessions</td>
                  <td class={link === 'installed' ? 'ok' : 'muted'}>{link === 'installed' ? 'Claude Code extension installed' : link === 'old' ? 'Claude Code extension, out of date' : 'No extension'}</td>
                  <td>{t.error ? <span class="err small">{t.error}</span> : <LinkSetup link={link} setLink={setLink} />}</td>
                  <td class="muted">—</td>
                  <td><button class="icon-btn" aria-label={`Remove ${t.ref.name}`} title="Stop showing it. Your sessions stay as they are" onClick={() => setRemoving(t.ref.name)}>×</button></td>
                </tr>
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

      {targets && !targets.some((t) => t.ref.platform === 'local') && <section class="section">
        <h2>This Mac</h2>
        <div class="card" style={{ maxWidth: '680px' }}>
          <div class="card-head">
            <b>Your own Claude sessions</b>
            <button class="btn btn-primary btn-sm" onClick={addMac}>Add</button>
          </div>
          <div class="card-row"><span class="note">See your recent Claude sessions on this Mac, by folder, and talk to them through Shalom. Ask Shalom reads what is said in one only when you open it or ask about it, and in the 3D view the last step of those at work. Shalom's model does see the names of the sessions and folders.</span></div>
          <div class="card-row"><span class="note">It goes on with the same conversations, also when Claude is closed.</span></div>
        </div>
      </section>}

      <section class="section">
        <div class="row-between">
          <h2>Add a cluster: pick a config file, then a context</h2>
          <button class="btn btn-outline" onClick={pick}>Choose a file…</button>
        </div>
        <form class="path-row" onSubmit={read}>
          <input class="input mono" aria-label="Path of a config file, or of a folder with some" placeholder="Or type a path: ~/.kevaso/clusters/my-cluster" value={path} spellcheck={false} autocomplete="off" autocapitalize="off" onInput={(e) => setPath(e.currentTarget.value)} />
          <button class="btn btn-primary" disabled={!path.trim()}>Read</button>
        </form>
        <p class="note">A file, or a folder with config files in it.</p>
        {badFile && <p class="form-error" role="alert">{badFile}</p>}
        {error && <p class="form-error" role="alert">{error}</p>}
        <div class="cards">
          {files.map((f) => (
            <div class="card" key={f.path}>
              <div class="card-head">
                <span class="mono">{f.path}</span>
                <span class="muted small">{platformLabel(f.platform)} · {f.contexts?.length ?? 0} contexts</span>
              </div>
              {f.error && <div class="card-row err">{f.error}</div>}
              {(f.contexts ?? []).map((c) => (
                <div class="card-row" key={c}>
                  <span class="mono" style={{ fontSize: '13px' }}>{c}</span>
                  {added(f, c) ? <span class="ok">Added</span>
                    : <button class="btn btn-primary btn-sm" onClick={() => add(f, c)}>Add</button>}
                </div>
              ))}
            </div>
          ))}
          {files.length === 0 && <p class="note">No kvo config or kubeconfig found in the usual places. Choose a file, or type its path.</p>}
        </div>
      </section>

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
