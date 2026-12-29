// The files a session made: a list, paths you can click, and a viewer.
import { createContext } from 'preact'
import { useContext, useEffect, useRef, useState } from 'preact/hooks'
import { Browser } from '@wailsio/runtime'
import { Backend } from '../api'
import type { File, FileView, PaneRef } from '../api'
import { Doc } from '../markdown'
import { errText } from './common'

type Open = { files: File[]; open: (path: string) => void }
export const Files = createContext<Open>({ files: [], open: () => {} })

const kindName: Record<string, string> = { page: 'Page', pdf: 'PDF', image: 'Picture', doc: 'Document', md: 'Page', data: 'Data', code: 'Code' }

// The file a piece of text names: its path, or its name when only one file has it.
export function useFile(text: string): (() => void) | null {
  const { files, open } = useContext(Files)
  const t = text.trim().replace(/:\d+(:\d+)?$/, '')
  if (!t || t.length > 400) return null
  const named = files.filter((f) => f.name === t)
  const f = files.find((x) => x.path === t) ?? (named.length === 1 ? named[0] : undefined)
  return f ? () => open(f.path) : null
}

export function FileCard({ file }: { file: File }) {
  const { open } = useContext(Files)
  return (
    <button class="file-card" onClick={() => open(file.path)} title={file.path}>
      <span class={`file-icon k-${file.kind}`} aria-hidden="true">{(file.name.split('.').pop() ?? '').slice(0, 4)}</span>
      <span class="file-text"><b>{file.name}</b><span>{kindName[/\.md$/i.test(file.name) ? 'md' : file.kind] ?? 'File'}</span></span>
      <span class="file-open">Open</span>
    </button>
  )
}

export function FileList({ files }: { files: File[] }) {
  return (
    <div class="file-list">
      {files.length === 0 && <span class="muted">No files yet. Ask for a report or a page, and it shows up here.</span>}
      {files.map((f) => <FileCard key={f.path} file={f} />)}
    </div>
  )
}

// A link pressed in a page: shown first, opened only when you say so.
function useLinkAsk() {
  const [link, setLink] = useState('')
  useEffect(() => {
    const got = (e: MessageEvent) => {
      const u = e.data?.shalomLink
      if (typeof u === 'string' && /^https?:\/\//i.test(u) && u.length < 2000) setLink(u)
    }
    addEventListener('message', got)
    return () => removeEventListener('message', got)
  }, [])
  return link && (
    <p class="link-ask">
      <span class="selectable">{link}</span>
      <button class="btn btn-outline btn-sm" onClick={() => { void Browser.OpenURL(link); setLink('') }}>Open link</button>
      <button class="icon-btn" aria-label="Dismiss" onClick={() => setLink('')}>×</button>
    </p>
  )
}

// With beside it stands next to the conversation, not in its place.
export function FileViewer({ pane, path, beside, onClose }: { pane: PaneRef; path: string; beside?: boolean; onClose: () => void }) {
  const [view, setView] = useState<FileView | null>(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const link = useLinkAsk()
  // It follows the file: what the agent changes shows up here. A big one is looked at less often.
  useEffect(() => {
    let alive = true
    let timer = 0
    let have: FileView | null = null
    const look = async () => {
      try {
        const v = await Backend.OpenFile(pane, path)
        if (!alive) return
        if (!have) setError('')
        if (!have || have.size !== v.size || have.text !== v.text || have.data !== v.data) setView(v)
        have = v
      } catch (e) {
        if (alive && !have) setError(errText(e)) // else what is shown stays
      }
      if (alive) timer = window.setTimeout(look, (have?.size ?? 0) > 1e6 ? 20000 : 3000)
    }
    look()
    return () => { alive = false; clearTimeout(timer) }
  }, [path])
  const name = path.split('/').pop()
  const run = (f: () => Promise<unknown>) => { setNote(''); setError(''); f().catch((e) => setError(errText(e))) }
  return (
    <div class="viewer" role="region" aria-label={name}>
      <div class="viewer-head">
        {!beside && <button class="back-btn" onClick={onClose}>← Back</button>}
        <b title={`${path}\nIt follows the file: what the agent changes shows up here`}>{name}</b>
        <span class="grow" />
        {view?.browser && <button class="btn btn-outline btn-sm" onClick={() => run(() => Backend.OpenFileOutside(pane, path))}>Open in browser</button>}
        <button class="btn btn-outline btn-sm" onClick={() => run(async () => { const to = await Backend.SaveFile(pane, path); if (to) setNote(`Saved to ${to}`) })}>Save</button>
        {beside && <button class="icon-btn" aria-label="Close the file" title="Close" onClick={onClose}>×</button>}
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {note && <p class="note selectable">{note}</p>}
      {link}
      {view?.web && <p class="note">Parts of this page come from the web or from other files, which aren't loaded here. Open it in the browser to see everything.</p>}
      {!view && !error && <p class="note">Getting it from {pane.agent}…</p>}
      {view && <Body view={view} />}
    </div>
  )
}

// An agent wrote the page, and this window can control agents. So it runs in a frame of its own that
// can't reach the app (sandbox, without allow-same-origin) or any network (its own policy, put
// before anything in it).
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; form-action 'none'; base-uri 'none'"
// Links within the page scroll; others are only reported, and the viewer offers to open them.
const links = `addEventListener('click',e=>{const a=e.target.closest&&e.target.closest('a[href]');if(!a)return;const h=a.getAttribute('href');e.preventDefault();if(h[0]==='#'){const id=decodeURIComponent(h.slice(1));const t=id?document.getElementById(id)||document.getElementsByName(id)[0]:document.documentElement;t&&t.scrollIntoView()}else parent.postMessage({shalomLink:h},'*')},true)`
// A page is loaded anew when its file changes: it says how far it is scrolled, and the new one goes there. A new page
// may not have its size yet and drop back to the top, so it holds on for a moment, unless you scroll. The timer is there
// because scroll events can come late.
const scroll = (y: number) => `{let at=-1,want=null,until=0;
const tell=()=>{if(want===null&&scrollY!==at)parent.postMessage({shalomScroll:at=scrollY},'*')};
const go=y=>{want=y;until=Date.now()+1200;scrollTo(0,y)};
const free=()=>{want=null};
setInterval(()=>{if(want!==null){scrollTo(0,want);if(Date.now()>until)want=null}else tell()},100);
addEventListener('scroll',tell,{passive:true});
for(const e of ['wheel','pointerdown','keydown'])addEventListener(e,free,{passive:true,capture:true});
addEventListener('message',e=>{if(e.source===parent&&e.data&&typeof e.data.shalomGo==='number')go(e.data.shalomGo)});
addEventListener('load',()=>{if(${Math.round(y)}>0)go(${Math.round(y)})})}`
const sealed = (html: string, y: number) => `<!doctype html><meta http-equiv="Content-Security-Policy" content="${policy}"><script>${links}${';' + scroll(y)}</script>${html}`

// Frames shows a page. When its text changes, the old one stays in sight until the new one has loaded.
function Frames({ html, name }: { html: string; name: string }) {
  const [shown, setShown] = useState<{ id: number; html: string }[]>([])
  const y = useRef(0)
  const id = useRef(0)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const got = (e: MessageEvent) => {
      const now = box.current?.querySelector('iframe') // the one in sight comes first
      if (now && e.source === now.contentWindow && typeof e.data?.shalomScroll === 'number') y.current = e.data.shalomScroll
    }
    addEventListener('message', got)
    return () => removeEventListener('message', got)
  }, [])
  useEffect(() => setShown((s) => [...s.slice(0, 1), { id: ++id.current, html: sealed(html, y.current) }]), [html])
  return (
    <div class="live-page" ref={box}>
      {shown.map((f, i) => (
        <iframe key={f.id} class={`viewer-page ${i > 0 ? 'coming' : ''}`} title={name} sandbox="allow-scripts" referrerpolicy="no-referrer"
          srcdoc={f.html} onLoad={(e) => { if (i > 0 && y.current > 0) e.currentTarget.contentWindow?.postMessage({ shalomGo: y.current }, '*'); setShown((s) => { const at = s.findIndex((x) => x.id === f.id); return at > 0 ? s.slice(at) : s }) }} />
      ))}
    </div>
  )
}

// The page an agent has on its pane.
export function LivePage({ pane, page, onClose }: { onClose?: () => void; pane: PaneRef; page: { path: string; version?: string } }) {
  const [html, setHtml] = useState<string | null>(null)
  const [web, setWeb] = useState(false)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const link = useLinkAsk()
  useEffect(() => {
    let alive = true
    Backend.OpenFile(pane, page.path).then((v) => {
      if (!alive) return
      setError('')
      setWeb(!!v.web)
      setHtml(v.text ?? '')
    }, (e) => alive && setError(errText(e)))
    return () => { alive = false }
  }, [page.path, page.version])
  const name = page.path.split('/').pop()
  const run = (f: () => Promise<unknown>) => { setNote(''); setError(''); f().catch((e) => setError(errText(e))) }
  return (
    <div class="viewer" role="region" aria-label={name}>
      <div class="viewer-head">
        <span class="live-mark" title="It follows the file: what the agent changes shows up here">Live</span>
        <b title={page.path}>{name}</b>
        <span class="grow" />
        <button class="btn btn-outline btn-sm" onClick={() => run(() => Backend.OpenFileOutside(pane, page.path))}>Open in browser</button>
        <button class="btn btn-outline btn-sm" onClick={() => run(async () => { const to = await Backend.SaveFile(pane, page.path); if (to) setNote(`Saved to ${to}`) })}>Save</button>
        {onClose && <button class="icon-btn" aria-label="Close the page" title="Close" onClick={onClose}>×</button>}
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {note && <p class="note selectable">{note}</p>}
      {link}
      {web && <p class="note">Parts of this page come from the web or from other files, which aren't loaded here.</p>}
      {html === null && !error && <p class="note">Getting it from {pane.agent}…</p>}
      {html !== null && <Frames html={html} name={name ?? ''} />}
    </div>
  )
}

function Body({ view }: { view: FileView }) {
  if (view.kind === 'page') return <Frames html={view.text ?? ''} name={view.name} />
  if (view.kind === 'image') return <div class="viewer-image"><img src={view.data} alt={view.name} /></div>
  if (view.kind === 'pdf') return <p class="note">A PDF opens in the browser, or save it.</p>
  if (/\.md$/i.test(view.name)) return <div class="viewer-doc"><Doc text={view.text ?? ''} /></div>
  return <pre class="viewer-text selectable">{view.text}</pre>
}
