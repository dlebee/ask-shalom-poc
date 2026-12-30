// A PDF, page under page. Its own file: pdf.js is only loaded once you open one.
// The window allows no frames or plugins, so the pages are drawn here. pdf.js draws and never runs what a PDF carries.
import { getDocument, PasswordResponses, PDFWorker, TextLayer } from 'pdfjs-dist/legacy/build/pdf.mjs'
import type { PDFDocumentLoadingTask, PDFDocumentProxy, PDFPageProxy } from 'pdfjs-dist'
import Worker from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?worker'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'

// Fonts, letters and picture kinds that a PDF may need and not have in it (see vite.config.ts).
const parts = new URL(import.meta.env.DEV ? '/node_modules/pdfjs-dist/' : '/pdf/', location.href).href
let shared: PDFWorker | undefined
const worker = () => (shared ??= PDFWorker.create({ port: new Worker() }))

const gap = 12, most = 16e6 // between pages; pixels in one picture, more makes WebKit give up
const steps = [0.5, 0.67, 0.8, 1, 1.25, 1.5, 2, 3, 4]
type Size = { w: number; h: number }
type Loaded = { doc: PDFDocumentProxy; sizes: Size[] }

const bytes = (data: string) => Uint8Array.from(atob(data.slice(data.indexOf(',') + 1)), (c) => c.charCodeAt(0))
const size = (p: PDFPageProxy): Size => { const v = p.getViewport({ scale: 1 }); return { w: v.width, h: v.height } }

export default function Pdf({ data, name }: { data: string; name: string }) {
  const [now, setNow] = useState<Loaded | null>(null)
  const [error, setError] = useState('')
  const [ask, setAsk] = useState<{ wrong: boolean; give: (password: string) => void } | null>(null)
  const [zoom, setZoom] = useState(0) // 0 fits the width
  const [width, setWidth] = useState(0)
  const [page, setPage] = useState(1)
  const box = useRef<HTMLDivElement>(null)
  const place = useRef(0) // how far down, as a part of all of it
  const password = useRef('')
  const open = useRef<PDFDocumentLoadingTask | null>(null)

  // When the file changes, the old pages stay until the new ones are there. A file that is just being written may not open;
  // then the old ones stay too, and the finished file comes next.
  useEffect(() => {
    let alive = true
    const task = getDocument({
      data: bytes(data), worker: worker(), useWorkerFetch: false,
      cMapUrl: parts + 'cmaps/', standardFontDataUrl: parts + 'standard_fonts/', wasmUrl: parts + 'wasm/', iccUrl: parts + 'iccs/',
    })
    let tried = false
    task.onPassword = (give: (p: string) => void, why: number) => {
      if (!alive) return
      if (password.current && !tried) { tried = true; give(password.current); return }
      setAsk({ wrong: why === PasswordResponses.INCORRECT_PASSWORD, give: (p) => { tried = true; password.current = p; setAsk(null); give(p) } })
    }
    const load = async () => {
      const doc = await task.promise
      const first = size(await doc.getPage(1))
      if (!alive) return
      const before = open.current
      open.current = task
      setError('')
      setNow({ doc, sizes: Array(doc.numPages).fill(first) })
      void before?.destroy()
      const sizes: Size[] = [] // most have pages of one size; the others get theirs now
      for (let n = 1; n <= doc.numPages && alive; n++) sizes.push(size(await doc.getPage(n)))
      if (alive && sizes.some((s) => s.w !== first.w || s.h !== first.h)) setNow({ doc, sizes })
    }
    load().catch(() => { if (alive && !open.current) setError("This PDF can't be shown here: it may be damaged or not finished. Try it in the browser, or save it.") })
    return () => { alive = false; setAsk(null); if (open.current !== task) void task.destroy() }
  }, [data])
  useEffect(() => () => { void open.current?.destroy() }, [])

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const see = new ResizeObserver(() => { if (el.clientWidth) setWidth(el.clientWidth) })
    see.observe(el)
    return () => see.disconnect()
  }, [])

  const widest = Math.max(1, ...(now?.sizes ?? []).map((s) => s.w))
  const fit = Math.min(2, Math.max(0.1, (width - 2 * gap) / widest))
  const scale = zoom || fit
  useLayoutEffect(() => { const el = box.current; if (el) el.scrollTop = place.current * el.scrollHeight }, [scale, now])

  const sheets = () => [...(box.current?.querySelectorAll<HTMLElement>('.pdf-page') ?? [])]
  const scrolled = () => {
    const el = box.current
    if (!el) return
    place.current = el.scrollTop / Math.max(1, el.scrollHeight)
    const middle = el.scrollTop + el.clientHeight / 2
    const at = el.scrollTop + el.clientHeight >= el.scrollHeight - 2 ? -1 : sheets().findIndex((s) => s.offsetTop + s.offsetHeight + gap > middle)
    setPage(at < 0 ? now?.doc.numPages ?? 1 : at + 1)
  }
  const go = (n: number, down = 0) => {
    const s = sheets()[n - 1]
    if (s) box.current?.scrollTo({ top: s.offsetTop - gap + down })
  }
  // A link within the PDF.
  const follow = async (dest: unknown) => {
    if (!now) return
    const to = typeof dest === 'string' ? await now.doc.getDestination(dest) : dest
    if (!Array.isArray(to)) return
    const n = typeof to[0] === 'number' ? to[0] : await now.doc.getPageIndex(to[0])
    const y = to[1]?.name === 'XYZ' && typeof to[3] === 'number' ? (await now.doc.getPage(n + 1)).getViewport({ scale }).convertToViewportPoint(0, to[3])[1] : 0
    go(n + 1, y)
  }

  const count = now?.doc.numPages ?? 0
  const less = steps.filter((s) => s < scale - 0.01).pop(), more = steps.find((s) => s > scale + 0.01)
  return (
    <div class="pdf">
      {error && <p class="form-error" role="alert">{error}</p>}
      {!now && !error && !ask && <p class="note">Opening…</p>}
      {ask && (
        <form class="pdf-ask" onSubmit={(e) => { e.preventDefault(); ask.give(String(new FormData(e.currentTarget).get('p') ?? '')) }}>
          <label for="pdf-password">{ask.wrong ? "That password didn't open it. Try again." : 'This PDF has a password.'}</label>
          <input id="pdf-password" name="p" type="password" autocomplete="off" autoFocus />
          <button class="btn btn-outline btn-sm">Open</button>
        </form>
      )}
      {now && (
        <div class="pdf-tools" role="toolbar" aria-label="PDF">
          <label>Page <input key={page} aria-label="Page" inputMode="numeric" defaultValue={String(page)} size={Math.max(2, String(count).length)}
            onFocus={(e) => e.currentTarget.select()}
            onKeyDown={(e) => { if (e.key === 'Enter') e.currentTarget.blur() }}
            onBlur={(e) => { const n = Math.round(Number(e.currentTarget.value)); if (n >= 1 && n <= count) { if (n !== page) go(n) } else e.currentTarget.value = String(page) }} /> of {count}</label>
          <span class="grow" />
          <button class="icon-btn" aria-label="Smaller" title="Smaller" disabled={!less} onClick={() => less && setZoom(less)}>−</button>
          <span class="pdf-zoom">{Math.round(scale * 100)}%</span>
          <button class="icon-btn" aria-label="Larger" title="Larger" disabled={!more} onClick={() => more && setZoom(more)}>+</button>
          <button class="btn btn-outline btn-sm" aria-pressed={zoom === 0} onClick={() => setZoom(0)}>Fit width</button>
        </div>
      )}
      <div class="pdf-pages" ref={box} tabIndex={0} role="document" aria-label={name} hidden={!now} onScroll={scrolled}>
        {now && width > 0 && now.sizes.map((s, i) => <Sheet key={i} doc={now.doc} n={i + 1} size={s} scale={scale} root={box.current} onDest={follow} />)}
      </div>
    </div>
  )
}

type Link = { left: number; top: number; width: number; height: number; url?: string; dest?: unknown }

// One page. It is drawn when it is near what you see and dropped when it is far, so a long PDF doesn't fill the memory.
function Sheet({ doc, n, size, scale, root, onDest }: { doc: PDFDocumentProxy; n: number; size: Size; scale: number; root: HTMLElement | null; onDest: (dest: unknown) => void }) {
  const [near, setNear] = useState(false)
  const [links, setLinks] = useState<Link[]>([])
  const [bad, setBad] = useState(false)
  const el = useRef<HTMLDivElement>(null)
  const picture = useRef<HTMLDivElement>(null)
  const words = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const see = new IntersectionObserver((e) => setNear(e[e.length - 1].isIntersecting), { root, rootMargin: '100% 0px' })
    see.observe(el.current!)
    return () => see.disconnect()
  }, [root])
  useEffect(() => {
    if (!near) { picture.current?.replaceChildren(); words.current?.replaceChildren(); setLinks([]); return }
    let alive = true
    let stop = () => {}
    const draw = async () => {
      const page = await doc.getPage(n)
      if (!alive) return
      const viewport = page.getViewport({ scale })
      const sharp = Math.min(devicePixelRatio || 1, Math.sqrt(most / (viewport.width * viewport.height)))
      const canvas = document.createElement('canvas')
      canvas.width = Math.floor(viewport.width * sharp)
      canvas.height = Math.floor(viewport.height * sharp)
      const drawing = page.render({ canvas, viewport, transform: [sharp, 0, 0, sharp, 0, 0] })
      stop = () => drawing.cancel()
      await drawing.promise
      if (!alive) return
      picture.current?.replaceChildren(canvas) // till then the old one is stretched
      setBad(false)
      const text = document.createElement('div')
      text.className = 'pdf-words'
      const layer = new TextLayer({ textContentSource: page.streamTextContent(), container: text, viewport })
      stop = () => layer.cancel()
      words.current?.replaceChildren(text)
      await layer.render()
      const end = document.createElement('div') // keeps a selection from jumping to the top between lines
      end.className = 'pdf-end'
      text.append(end)
      const notes = await page.getAnnotations()
      if (!alive) return
      setLinks(notes.filter((a) => a.subtype === 'Link' && (a.url || a.dest)).map((a) => {
        const [x1, y1] = viewport.convertToViewportPoint(a.rect[0], a.rect[1]), [x2, y2] = viewport.convertToViewportPoint(a.rect[2], a.rect[3])
        return { left: Math.min(x1, x2), top: Math.min(y1, y2), width: Math.abs(x2 - x1), height: Math.abs(y2 - y1), url: a.url, dest: a.dest }
      }))
    }
    draw().catch(() => { if (alive) setBad(true) })
    return () => { alive = false; stop() }
  }, [doc, n, near, scale])
  return (
    <div class="pdf-page" ref={el} style={{ width: `${size.w * scale}px`, height: `${size.h * scale}px`, '--total-scale-factor': scale }}
      onPointerDown={(e) => { const at = e.currentTarget; at.classList.add('selecting'); addEventListener('pointerup', () => at.classList.remove('selecting'), { once: true }) }}>
      <div ref={picture} />
      <div ref={words} />
      {links.map((l, i) => (
        <button key={i} class="pdf-link" title={l.url} aria-label={l.url ?? 'Go to that place'} style={{ left: `${l.left}px`, top: `${l.top}px`, width: `${l.width}px`, height: `${l.height}px` }}
          onClick={() => l.url ? postMessage({ shalomLink: l.url }, '*') : onDest(l.dest)} />
      ))}
      {bad && <p class="pdf-bad">Page {n} can't be shown.</p>}
    </div>
  )
}
