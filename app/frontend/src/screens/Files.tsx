// The files a session made: a list, paths you can click, and a viewer.
import { createContext } from 'preact'
import { useContext, useEffect, useRef, useState } from 'preact/hooks'
import { Browser } from '@wailsio/runtime'
import { Backend } from '../api'
import type { File, FileView, PaneRef } from '../api'
import { Markdown as DocMarkdown } from '../markdown'
import { errText } from './common'

type Open = { files: File[]; open: (path: string) => void }
export const Files = createContext<Open>({ files: [], open: () => {} })

const kindName: Record<string, string> = { page: 'Page', pdf: 'PDF', image: 'Picture', doc: 'Document', data: 'Data', code: 'Code' }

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
      <span class="file-text"><b>{file.name}</b><span>{kindName[file.kind] ?? 'File'}</span></span>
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

export function FileViewer({ pane, path, onClose }: { pane: PaneRef; path: string; onClose: () => void }) {
  const [view, setView] = useState<FileView | null>(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [turn, setTurn] = useState(0)
  const link = useLinkAsk()
  useEffect(() => {
    let alive = true
    setError('')
    Backend.OpenFile(pane, path).then((v) => alive && setView(v), (e) => alive && setError(errText(e)))
    return () => { alive = false }
  }, [path, turn])
  const name = path.split('/').pop()
  const run = (f: () => Promise<unknown>) => { setNote(''); setError(''); f().catch((e) => setError(errText(e))) }
  return (
    <div class="viewer" role="region" aria-label={name}>
      <div class="viewer-head">
        <button class="back-btn" onClick={onClose}>← Back</button>
        <b title={path}>{name}</b>
        <span class="grow" />
        <button class="btn btn-outline btn-sm" onClick={() => setTurn(turn + 1)}>Reload</button>
        {view?.browser && <button class="btn btn-outline btn-sm" onClick={() => run(() => Backend.OpenFileOutside(pane, path))}>Open in browser</button>}
        <button class="btn btn-outline btn-sm" onClick={() => run(async () => { const to = await Backend.SaveFile(pane, path); if (to) setNote(`Saved to ${to}`) })}>Save</button>
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {note && <p class="note selectable">{note}</p>}
      {link}
      {view?.web && <p class="note">Parts of this page come from the web or from other files, which aren't loaded here. Open it in the browser to see everything.</p>}
      {!view && !error && <p class="note">Getting it from {pane.agent}…</p>}
      {view && <Body key={turn} view={view} />}
    </div>
  )
}

// An agent wrote the page, and this window can control agents. So it runs in a frame of its own that
// can't reach the app (sandbox, without allow-same-origin) or any network (its own policy, put
// before anything in it).
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; form-action 'none'; base-uri 'none'"
// Links within the page scroll; others are only reported, and the viewer offers to open them.
const links = `addEventListener('click',e=>{const a=e.target.closest&&e.target.closest('a[href]');if(!a)return;const h=a.getAttribute('href');e.preventDefault();if(h[0]==='#'){const id=decodeURIComponent(h.slice(1));const t=id?document.getElementById(id)||document.getElementsByName(id)[0]:document.documentElement;t&&t.scrollIntoView()}else parent.postMessage({shalomLink:h},'*')},true)`
// A live page is loaded anew when its file changes: it says how far it is scrolled, and goes on there.
const scroll = (y: number) => `addEventListener('scroll',()=>parent.postMessage({shalomScroll:scrollY},'*'),{passive:true});addEventListener('load',()=>scrollTo(0,${Math.round(y)}))`
const sealed = (html: string, y?: number) => `<!doctype html><meta http-equiv="Content-Security-Policy" content="${policy}"><script>${links}${y === undefined ? '' : ';' + scroll(y)}</script>${html}`

// The page an agent has on its pane. The old one stays in sight until the new one has loaded.
export function LivePage({ pane, page }: { pane: PaneRef; page: { path: string; version?: string } }) {
  const [shown, setShown] = useState<{ id: number; html: string }[]>([])
  const [web, setWeb] = useState(false)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const link = useLinkAsk()
  const y = useRef(0)
  const id = useRef(0)
  const frame = useRef<HTMLIFrameElement | null>(null)
  useEffect(() => {
    const got = (e: MessageEvent) => {
      if (e.source === frame.current?.contentWindow && typeof e.data?.shalomScroll === 'number') y.current = e.data.shalomScroll
    }
    addEventListener('message', got)
    return () => removeEventListener('message', got)
  }, [])
  useEffect(() => {
    let alive = true
    Backend.OpenFile(pane, page.path).then((v) => {
      if (!alive) return
      setError('')
      setWeb(!!v.web)
      setShown((s) => [...s.slice(0, 1), { id: ++id.current, html: sealed(v.text ?? '', y.current) }])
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
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {note && <p class="note selectable">{note}</p>}
      {link}
      {web && <p class="note">Parts of this page come from the web or from other files, which aren't loaded here.</p>}
      {shown.length === 0 && !error && <p class="note">Getting it from {pane.agent}…</p>}
      <div class="live-page">
        {shown.map((f, i) => (
          <iframe key={f.id} ref={i === 0 ? frame : undefined} class={`viewer-page ${i > 0 ? 'coming' : ''}`} title={name} sandbox="allow-scripts" referrerpolicy="no-referrer"
            srcdoc={f.html} onLoad={() => setShown((s) => { const at = s.findIndex((x) => x.id === f.id); return at > 0 ? s.slice(at) : s })} />
        ))}
      </div>
    </div>
  )
}

function Body({ view }: { view: FileView }) {
  if (view.kind === 'page') return <iframe class="viewer-page" title={view.name} sandbox="allow-scripts" referrerpolicy="no-referrer" srcdoc={sealed(view.text ?? '')} />
  if (view.kind === 'image') return <div class="viewer-image"><img src={view.data} alt={view.name} /></div>
  if (view.kind === 'pdf') return <p class="note">A PDF opens in the browser, or save it.</p>
  if (view.name.endsWith('.md')) return <div class="viewer-doc selectable"><DocMarkdown text={view.text ?? ''} /></div>
  return <pre class="viewer-text selectable">{view.text}</pre>
}
