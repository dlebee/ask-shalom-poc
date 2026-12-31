import { useEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { Backend } from '../api'
import type { ConfigFile, ModelServer, Settings, TargetView } from '../api'
import { StarIcon } from '../icons'
import { Scrim, errText } from './common'
import { LinkSetup } from './LinkSetup'

const line = { fill: 'none', stroke: 'currentColor', 'stroke-width': 1.8, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' } as const
const Svg = ({ children }: { children: ComponentChildren }) => <svg viewBox="0 0 24 24" width="30" height="30" aria-hidden="true" {...line}>{children}</svg>

type Kind = { id: string; name: string; what: string; icon: ComponentChildren; soon?: string }
// Plain drawings, not the makers' logos.
const here: Kind[] = [
  { id: 'claude', name: 'Claude', what: 'Your own Claude Code sessions', icon: <StarIcon size={28} /> },
  { id: 'grok', name: 'Grok Build', what: 'Your own Grok sessions', icon: <Svg><circle cx="12" cy="12" r="7.500" /><path d="M5 21 20 3" /></Svg> },
  { id: 'codex', name: 'ChatGPT', what: 'Your own Codex sessions', icon: <Svg><path d="m5 8 4 4-4 4M12 17h7" /></Svg> },
  { id: 'cursor', name: 'Cursor', what: 'Sessions started here', icon: <Svg><path d="M5 4l14 7-6 2-2 6z" /></Svg> },
  { id: 'opencode', name: 'Open models', what: 'OpenCode, with your own server', icon: <Svg><rect x="4" y="4" width="16" height="6.500" rx="1.500" /><rect x="4" y="13.500" width="16" height="6.500" rx="1.500" /><path d="M7.500 7.250h.01M7.500 16.750h.01" /></Svg> },
]
const clusters: Kind[] = [
  { id: 'kevaso', name: 'Kevaso', what: 'Agents in silos', icon: <Svg><path d="M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9" /></Svg> },
  { id: 'kubernetes', name: 'Kubernetes', what: 'Agents in pods', icon: <Svg><circle cx="12" cy="12" r="6.500" /><circle cx="12" cy="12" r="1.500" /><path d="M12 2.500v8M12 13.500v8M2.500 12h8M13.500 12h8M5.300 5.300l5.600 5.600M13.100 13.100l5.600 5.600M18.700 5.300l-5.600 5.600M10.900 13.100l-5.600 5.600" /></Svg> },
]
const usual: Record<string, string> = { kevaso: '~/.kevaso/config.yaml and ~/.kevaso/config.d', kubernetes: '~/.kube/config' }

// The programs of this Mac that are shown, by the context of its target.
export const shows = (context: string, kind: string) => (context || 'claude').split(',').includes(kind)
export const names = (context: string) => here.filter((k) => shows(context, k.id)).map((k) => k.name).join(' and ')

type Props = {
  targets: TargetView[]; link: string; setLink: (s: string) => void
  onSettings: (s: Settings) => void; onChange: () => Promise<unknown>; onClose: () => void
}

// AddTarget: first what kind, then only what that kind needs.
export function AddTarget({ targets, link, setLink, onSettings, onChange, onClose }: Props) {
  const [kind, setKind] = useState<Kind | null>(null)
  const [done, setDone] = useState('') // the target added
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { box.current?.focus() }, [kind, done])
  const run = async (how: () => Promise<unknown>) => {
    setError('')
    setBusy(true)
    try { await how() } catch (e) { setError(errText(e)) }
    setBusy(false)
  }
  const mac = targets.find((t) => t.ref.platform === 'local')
  const has = (kind: string) => !!mac && shows(mac.ref.context, kind)
  const hasMac = has('claude')
  const show = (kind: string, on: boolean) => run(async () => { onSettings(await Backend.ShowProgram(kind, on)); await onChange() })
  const others = (kind: string) => here.some((k) => k.id !== kind && has(k.id))
  const addGrok = async () => {
    onSettings(await Backend.ShowProgram('grok', true))
    await onChange()
    const u = await Backend.Usage(true)
    if (u.accounts?.some((a) => a.name === 'Grok Build' && a.signIn)) {
      await Backend.SignInHere('Grok Build')
      onClose() // its terminal is behind this
    }
  }
  const tile = (k: Kind) => (
    <button type="button" key={k.id} class="kind" disabled={!!k.soon} onClick={() => { setError(''); setKind(k) }}>
      {k.icon}<b>{k.name}</b><span>{k.what}</span>
      {k.soon ? <em>{k.soon}</em> : has(k.id) && <em class="ok">Added</em>}
    </button>
  )
  const added = targets.find((t) => t.ref.name === done)
  return (
    <Scrim onClose={onClose}>
      <div class="dialog add-target" role="dialog" aria-modal="true" aria-label="Add a target" tabIndex={-1} ref={box} onKeyDown={(e) => { if (e.key === 'Escape') onClose() }}>
        <h1>{done ? `${done} is added` : kind ? kind.name : 'Add a target'}</h1>
        {!kind && <>
          <h2>On this Mac</h2>
          <div class="kinds">{here.map(tile)}</div>
          <h2>On a cluster</h2>
          <div class="kinds">{clusters.map(tile)}</div>
        </>}
        {kind?.id === 'claude' && <>
          {!hasMac ? <>
            <p>See your recent Claude sessions on this Mac, by folder, and talk to them through Shalom. They stay the same conversations, also when Claude is closed.</p>
            <p class="note">Ask Shalom reads what is said in one only when you open it or ask about it, and in the 3D view the last step of those at work. Shalom's model does see the names of the sessions and folders.</p>
            <button class="btn btn-primary" disabled={busy} onClick={() => run(async () => { onSettings(await Backend.AddComputer()); await onChange() })}>Add my Claude sessions</button>
          </> : <>
            <p>Your Claude sessions are added. The extension is optional:</p>
            <LinkSetup link={link} setLink={setLink} />
          </>}
        </>}
        {kind?.id === 'codex' && <>
          {!has('codex') ? <>
            <p>See your recent ChatGPT coding sessions on this Mac, by folder, also those of the ChatGPT app. Go on with them here, or start new ones. They use your ChatGPT plan.</p>
            <p class="note">One that is open in the ChatGPT app can be read here, not written to. What a session may do is up to your own Codex settings, and what it asks comes to you. Ask Shalom reads what is said in one only when you open it or ask about it, or to tell how far it is. Shalom's model does see the names of the sessions and folders.</p>
            <button class="btn btn-primary" disabled={busy} onClick={() => show('codex', true)}>Add my ChatGPT sessions</button>
          </> : <>
            <p>Your ChatGPT sessions are added, as “chatgpt” on this Mac.</p>
            {hasMac && <button class="btn btn-outline" disabled={busy} onClick={() => show('codex', false)}>Stop showing them</button>}
          </>}
        </>}
        {kind?.id === 'grok' && (!has('grok') ? <>
          <p>Go on with your Grok Build sessions on this Mac, or start new ones. They use the account you sign in with there.</p>
          <p class="note">Your older Cursor sessions aren't among them. If it isn't signed in yet, that comes first: in a terminal below and in your browser. A session checks its steps itself and rarely asks; you can have one ask for everything, at its top. Shalom's model does see the names of the sessions and folders.</p>
          <button class="btn btn-primary" disabled={busy} onClick={() => run(addGrok)}>Add my Grok Build sessions</button>
        </> : <>
          <p>Your Grok Build sessions are added, as “grok-build” on this Mac.</p>
          {others('grok') && <button class="btn btn-outline" disabled={busy} onClick={() => show('grok', false)}>Stop showing them</button>}
        </>)}
        {kind?.id === 'cursor' && (!has('cursor') ? <>
          <p>Start Cursor sessions from here, and go on with those. They use the account of Cursor's command on this Mac.</p>
          <p class="note">Sessions from Cursor's app or its terminal can't be shown: Cursor doesn't let other programs see them. In a new folder, Cursor first wants your yes, in its own command. What a session asks comes to you.</p>
          <button class="btn btn-primary" disabled={busy} onClick={() => show('cursor', true)}>Add Cursor</button>
        </> : <>
          <p>Cursor is added, as “cursor” on this Mac. Open it in the menu to start a session.</p>
          {others('cursor') && <button class="btn btn-outline" disabled={busy} onClick={() => show('cursor', false)}>Stop showing it</button>}
        </>)}
        {kind?.id === 'opencode' && <>
          <p>Sessions of OpenCode on this Mac, with open models such as gpt-oss or Qwen. The model can run on another machine.</p>
          <p class="note">What a session reads and what you write goes to the server of the model you pick. It asks you before it changes a file or runs a command. Shalom's model does see the names of the sessions and folders.</p>
          <ModelServers onAdded={async () => { if (!has('opencode')) { onSettings(await Backend.ShowProgram('opencode', true)); await onChange() } }} />
          {!has('opencode')
            ? <button class="btn btn-outline" disabled={busy} onClick={() => show('opencode', true)}>Add OpenCode</button>
            : <>
              <p class="ok">OpenCode is added, as “opencode” on this Mac. Open it in the menu to start a session.</p>
              {others('opencode') && <button class="btn btn-outline" disabled={busy} onClick={() => show('opencode', false)}>Stop showing it</button>}
            </>}
        </>}
        {kind && kind.id in usual && !done && <Clusters platform={kind.id} name={kind.name} targets={targets} busy={busy}
          onAdd={(f, c) => run(async () => {
            const s = await Backend.AddTarget(f, c)
            onSettings(s)
            await onChange()
            setDone(s.targets?.find((t) => t.config === f.path && t.context === c)?.name ?? c)
          })} />}
        {done && <>
          {!added ? <p class="note">Connecting…</p>
            : added.vault ? <>
              <p>Its access is in credential-vault, which is closed.</p>
              <button class="btn btn-primary" disabled={busy} onClick={() => run(async () => { await Backend.OpenVault(added.vault!, done); await onChange() })}>{busy ? 'Waiting for your yes…' : `Open vault ${added.vault}`}</button>
            </> : added.error && !added.health.reachable ? <>
              <p class="err">It can't be reached: {added.error}</p>
              <button class="btn btn-outline" disabled={busy} onClick={() => run(onChange)}>Try again</button>
            </> : !added.health.definitionInstalled ? <>
              <p>Connected. To run agents there, the cluster needs Ask Shalom's agent definition and controller.</p>
              <button class="btn btn-primary" disabled={busy} onClick={() => run(async () => { await Backend.InstallDefinition(done); await onChange() })}>{busy ? 'Installing…' : 'Install them'}</button>
            </> : <p class="ok">Connected and ready · {added.agents} {added.agents === 1 ? 'agent' : 'agents'}</p>}
        </>}
        {error && <p class="form-error" role="alert">{error}</p>}
        <div class="add-foot">
          {kind && !done && <button class="btn btn-outline" onClick={() => { setKind(null); setError('') }}>Back</button>}
          <button class="btn btn-outline" onClick={onClose}>{done || (kind && has(kind.id)) ? 'Done' : 'Cancel'}</button>
        </div>
      </div>
    </Scrim>
  )
}

// ModelServers are where open models run: each an address and mostly a key.
function ModelServers({ onAdded }: { onAdded: () => Promise<unknown> }) {
  const [servers, setServers] = useState<ModelServer[]>([])
  const [name, setName] = useState('')
  const [at, setAt] = useState('')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState('')
  const [bad, setBad] = useState('')
  const load = () => Backend.ModelServers().then((l) => setServers(l ?? []), (e) => setBad(errText(e)))
  useEffect(() => { void load() }, [])
  const run = async (what: string, how: () => Promise<unknown>) => {
    setBad('')
    setBusy(what)
    try { await how() } catch (e) { setBad(errText(e)) }
    await load()
    setBusy('')
  }
  const add = (e: Event) => {
    e.preventDefault()
    void run('add', async () => {
      await Backend.AddModelServer(name, at, key.trim())
      setName(''); setAt(''); setKey('')
      await onAdded()
    })
  }
  return <>
    {servers.map((s) => (
      <div class="found" key={s.url}>
        <div class="server-row">
          <b>{s.name}</b>
          <button type="button" class="link-btn" disabled={!!busy} aria-label={`Remove ${s.name}`} onClick={() => run(s.url, () => Backend.RemoveModelServer(s.url))}>Remove</button>
        </div>
        <span class="note">{(s.models ?? []).slice(0, 4).join(', ')}{(s.models ?? []).length > 4 && ` and ${s.models!.length - 4} more`}</span>
        <span class="note mono">{s.url}</span>
      </div>
    ))}
    <form class="server-form" onSubmit={add}>
      <h2>{servers.length ? 'Another model server' : 'Your model server'}</h2>
      <input class="input" aria-label="Its address" placeholder="Address, such as https://models.example.com" value={at} spellcheck={false} autocomplete="off" autocapitalize="off" onInput={(e) => setAt(e.currentTarget.value)} />
      <input class="input" type="password" aria-label="Its key" placeholder="Key, if it wants one" value={key} autocomplete="off" onInput={(e) => setKey(e.currentTarget.value)} />
      <input class="input" aria-label="What to call it" placeholder="What to call it (optional)" value={name} autocomplete="off" onInput={(e) => setName(e.currentTarget.value)} />
      <button class="btn btn-primary" disabled={!!busy || !at.trim()}>{busy === 'add' ? 'Asking it for its models…' : 'Add this server'}</button>
      <p class="note small">Ollama, vLLM, LM Studio and llama.cpp work, and services such as Hugging Face (https://router.huggingface.co/v1). The key goes in this Mac's keychain.</p>
    </form>
    {bad && <p class="form-error" role="alert">{bad}</p>}
  </>
}

// Clusters are the ones found in the usual places; another file only when asked for.
function Clusters({ platform, name, targets, busy, onAdd }: { platform: string; name: string; targets: TargetView[]; busy: boolean; onAdd: (f: ConfigFile, ctx: string) => void }) {
  const [files, setFiles] = useState<ConfigFile[] | null>(null)
  const [other, setOther] = useState(false)
  const [path, setPath] = useState('')
  const [bad, setBad] = useState('')
  useEffect(() => { Backend.ConfigFiles().then((f) => setFiles(f ?? []), (e) => { setFiles([]); setBad(errText(e)) }) }, [])
  const mine = (files ?? []).filter((f) => f.platform === platform || (f.error && f.path.includes(platform === 'kevaso' ? 'kevaso' : 'kube')))
  const show = (l: ConfigFile[]) => {
    const fit = l.filter((f) => f.platform === platform)
    if (l.length && !fit.length) { setBad(`That is a config of ${platform === 'kevaso' ? 'Kubernetes' : 'Kevaso'}, not ${name}. Go back and choose that one.`); return }
    setFiles((fs) => [...fit, ...(fs ?? []).filter((x) => !fit.some((y) => y.path === x.path))])
    setPath('')
  }
  const look = async (how: () => Promise<ConfigFile[]>) => { setBad(''); try { show(await how()) } catch (e) { setBad(errText(e)) } }
  return <>
    {files && !mine.length && <p>No {name} cluster found in {usual[platform]}.</p>}
    {mine.length > 0 && <p>Which cluster?</p>}
    {mine.map((f) => (
      <div class="found" key={f.path}>
        {f.error && <p class="err small">{f.error}</p>}
        {(f.contexts ?? []).map((c) => {
          const has = targets.some((t) => t.ref.config === f.path && t.ref.context === c)
          return <button type="button" class="found-row" key={c} disabled={busy || has} onClick={() => onAdd(f, c)}><b>{c}</b><span class={has ? 'ok' : ''}>{has ? 'Added' : 'Add'}</span></button>
        })}
        <span class="note mono">{f.path}</span>
      </div>
    ))}
    {!other && files && mine.length > 0 && <button type="button" class="link-btn" onClick={() => setOther(true)}>It's in another file…</button>}
    {(other || (files && !mine.length)) && <form class="path-row" onSubmit={(e) => { e.preventDefault(); void look(async () => (await Backend.ConfigsAt(path)) ?? []) }}>
      <input class="input mono" aria-label="Path of a config file, or of a folder with some" placeholder="Path of a file or folder" value={path} spellcheck={false} autocomplete="off" autocapitalize="off" onInput={(e) => setPath(e.currentTarget.value)} />
      <button class="btn btn-primary" disabled={!path.trim()}>Read</button>
      <button type="button" class="btn btn-outline" onClick={() => look(async () => { const f = await Backend.PickConfigFile(); return f?.path ? [f] : [] })}>Browse…</button>
    </form>}
    {bad && <p class="form-error" role="alert">{bad}</p>}
  </>
}
