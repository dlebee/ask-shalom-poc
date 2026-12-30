// Pictures pasted or dropped into a message. They are saved where the session runs, and the message names them.
import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { Drop, PaneRef } from '../api'
import { errText } from './common'

export type Picture = { id: number; url: string } // a data: URL

const markRE = /\s*\[picture, open it to see it: ([^\]\n]+)\]/g

// What another program gave (a screenshot dragged as it was made) goes to the message box under the pointer.
export const GIVEN = 'picture-given'

export function takeGiven(problem: (text: string) => void): () => void {
  const take = async (d: Drop) => {
    const at = document.elementFromPoint(d.x, d.y)
    if (d.problem) throw new Error(`That picture didn’t arrive: ${d.problem}`)
    const url = await Backend.TakeDropped(d.id)
    const type = url.slice(5, url.indexOf(';'))
    if (!type.startsWith('image/')) throw new Error('Only pictures can be dropped here.')
    const raw = Uint8Array.from(atob(url.slice(url.indexOf(',') + 1)), (c) => c.charCodeAt(0))
    const taken = !at?.dispatchEvent(new CustomEvent(GIVEN, { bubbles: true, cancelable: true, detail: [new File([raw], 'picture', { type })] }))
    if (!taken) throw new Error('Drop a picture on a conversation, or on the message box of a robot.')
  }
  return on<Drop>(EV.Dropped, (d) => { take(d).catch((e) => problem(errText(e))) })
}

export const picturesIn = (l: DataTransfer | null) => [...(l?.files ?? [])].filter((f) => f.type.startsWith('image/'))

// What is large is made smaller: the models don't see more than this anyway.
const most = 2000, heavy = 4 << 20 // as text, base64: a model takes 5 MB

export async function readPicture(f: File): Promise<Picture> {
  const url = await new Promise<string>((ok, no) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.onerror = () => no(new Error('That picture can’t be read.')); r.readAsDataURL(f) })
  const img = await new Promise<HTMLImageElement>((ok, no) => { const i = new Image(); i.onload = () => ok(i); i.onerror = () => no(new Error('That picture can’t be read.')); i.src = url })
  const by = Math.min(1, most / Math.max(img.naturalWidth, img.naturalHeight, 1))
  const id = Date.now() + Math.random()
  if (by === 1 && f.size * 4 / 3 <= heavy && /^image\/(png|jpeg|gif|webp)$/.test(f.type)) return { id, url }
  const c = document.createElement('canvas')
  c.width = Math.max(1, Math.round(img.naturalWidth * by))
  c.height = Math.max(1, Math.round(img.naturalHeight * by))
  c.getContext('2d')!.drawImage(img, 0, 0, c.width, c.height)
  const png = c.toDataURL('image/png')
  return { id, url: png.length <= heavy ? png : c.toDataURL('image/jpeg', 0.9) }
}

// withPictures saves them and gives the message that names them.
export async function withPictures(to: PaneRef | null, text: string, all: Picture[]): Promise<string> {
  let out = text
  for (const p of all) {
    const at = await Backend.AddPicture(to ?? { target: '', namespace: '', agent: '', session: '' }, p.url.slice(p.url.indexOf(',') + 1))
    seen.set(at, p.url)
    out += `${out ? ' ' : ''}[picture, open it to see it: ${at}]`
  }
  return out
}

const seen = new Map<string, string>() // by path

function Shown({ pane, path }: { pane: PaneRef | null; path: string }) {
  const [url, setUrl] = useState(seen.get(path) ?? '')
  const [gone, setGone] = useState(false)
  useEffect(() => {
    if (url) return
    let on = true
    const data = pane ? Backend.OpenFile(pane, path, '').then((v) => v.data ?? '') : Backend.ShalomPicture(path)
    data.then((d) => { if (d) seen.set(path, d); if (on) { setUrl(d); setGone(!d) } }, () => { if (on) setGone(true) })
    return () => { on = false }
  }, [path])
  const [big, setBig] = useState(false)
  if (!url) return <span class="app-note inline" title={path}>{gone ? 'a picture that is no longer there' : 'a picture…'}</span>
  return <button type="button" class={`said-picture${big ? ' big' : ''}`} title={big ? 'Smaller' : 'Larger'} onClick={() => setBig(!big)}><img src={url} alt="Picture you sent" /></button>
}

// said is a message of yours with its pictures.
export function said(pane: PaneRef | null, text: string, words: (t: string) => ComponentChildren): ComponentChildren {
  const paths = [...text.matchAll(markRE)].map((m) => m[1])
  if (!paths.length) return words(text)
  return <>{words(text.replace(markRE, '').trim())}<span class="said-pictures">{paths.map((p) => <Shown key={p} pane={pane} path={p} />)}</span></>
}

export function Chosen({ all, onRemove }: { all: Picture[]; onRemove: (id: number) => void }) {
  if (!all.length) return null
  return <div class="chosen">{all.map((p) => <span key={p.id}><img src={p.url} alt="Picture to send" /><button type="button" aria-label="Leave this picture out" title="Leave it out" onClick={() => onRemove(p.id)}>×</button></span>)}</div>
}
