// The files of a session of this computer: its folder as a tree, and the one you open next to it.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { FolderEntry, FolderView, PaneRef } from '../api'
import { FolderIcon } from '../icons'
import { errText } from './common'
import { Divider, useSize } from './Divider'
import { fileMenu } from './FileMenu'
import { FileViewer } from './Files'

const often = 4000 // ms between looks: what the agent makes shows up by itself

const last = new Map<string, FolderView>() // what was there, so that it is there at once

function useFolder(pane: PaneRef, dirs: string[]) {
  const key = `${pane.target}/${pane.namespace}/${pane.agent}/${pane.session}`
  const [view, setView] = useState<FolderView | null>(last.get(key) ?? null)
  const [error, setError] = useState('')
  useEffect(() => {
    let alive = true, timer = 0
    const look = async () => {
      if (document.visibilityState !== 'hidden') {
        try {
          const v = await Backend.Folder(pane, ['', ...dirs])
          if (!alive) return
          last.set(key, v)
          setView(v)
          setError('')
        } catch (e) { if (alive) setError(errText(e)) }
      }
      if (alive) timer = window.setTimeout(look, often)
    }
    void look()
    return () => { alive = false; clearTimeout(timer) }
  }, [key, dirs.join('\n')])
  return { view, error }
}

const changeWords: Record<string, string> = { new: 'New', changed: 'Changed', deleted: 'Deleted' }

type Row = { e: FolderEntry; level: number; open?: boolean; note?: string }

export function FileTree({ pane, dirs, setDirs, file, onFile }: { pane: PaneRef; dirs: string[]; setDirs: (d: string[]) => void; file: string; onFile: (path: string) => void }) {
  const { view, error } = useFolder(pane, dirs)
  const [onlyChanged, setOnlyChanged] = useState(false)
  const [ignored, setIgnored] = useState(() => localStorage.getItem('files.ignored') === 'on')
  const [at, setAt] = useState('') // where the arrow keys are
  const box = useRef<HTMLDivElement>(null)
  const changes = view?.changes ?? []
  const list = (dir: string, level: number): Row[] => {
    const d = view?.dirs?.find((x) => x.path === dir)
    if (!d) return []
    const note = (text: string): Row => ({ e: { name: '', path: `${dir}\n` }, level, note: text })
    if (d.error) return [note(d.error)]
    const has = d.entries ?? [], seen = has.filter((e) => ignored || !e.ignored)
    return [
      ...seen.flatMap((e): Row[] => {
        const open = !!e.dir && !e.closed && dirs.includes(e.path)
        return [{ e, level, open }, ...(open ? list(e.path, level + 1) : [])]
      }),
      ...(d.more ? [note(`${d.more} more`)] : !seen.length ? [note(has.length ? 'Only files git leaves out' : 'Empty')] : []),
    ]
  }
  const rows: Row[] = onlyChanged ? changes.map((e) => ({ e, level: 1 })) : list('', 1)
  const turn = (e: FolderEntry) => setDirs(dirs.includes(e.path) ? dirs.filter((d) => d !== e.path) : [...dirs, e.path])
  const canOpen = (e: FolderEntry) => !e.closed && e.change !== 'deleted' && !(onlyChanged && e.dir)
  const press = (e: FolderEntry) => { setAt(e.path); if (canOpen(e)) e.dir ? turn(e) : onFile(e.path) }
  const items = rows.filter((r) => !r.note)
  const here = items.find((r) => r.e.path === at) ?? items.find((r) => r.e.path === file) ?? items[0]
  const go = (path?: string) => {
    if (path === undefined) return
    setAt(path)
    box.current?.querySelector<HTMLElement>(`[data-path="${CSS.escape(path)}"]`)?.focus()
  }
  const keys = (ev: KeyboardEvent) => {
    if (!here) return
    const i = items.indexOf(here), e = here.e, up = e.path.slice(0, e.path.lastIndexOf('/'))
    if (ev.key === 'ArrowDown') go(items[i + 1]?.e.path)
    else if (ev.key === 'ArrowUp') go(items[i - 1]?.e.path)
    else if (ev.key === 'Home') go(items[0].e.path)
    else if (ev.key === 'End') go(items[items.length - 1].e.path)
    else if (ev.key === 'ArrowRight' && e.dir && canOpen(e)) here.open ? go(items[i + 1]?.e.path) : turn(e)
    else if (ev.key === 'ArrowLeft') here.open ? turn(e) : items.some((r) => r.e.path === up) && go(up)
    else return
    ev.preventDefault()
  }
  return (
    <div class="tree-side">
      <div class="tree-head">
        {view?.git && <div class="seg" role="group" aria-label="Files to show">
          <button aria-pressed={!onlyChanged} onClick={() => setOnlyChanged(false)}>All</button>
          <button aria-pressed={onlyChanged} title="Since the last commit" onClick={() => setOnlyChanged(true)}>Changed{changes.length ? ` ${changes.length}` : ''}</button>
        </div>}
        {view?.git && !onlyChanged && <label class="tree-ignored" title="Files that git leaves out, such as what is built"><input type="checkbox" checked={ignored} onChange={(e) => { setIgnored(e.currentTarget.checked); localStorage.setItem('files.ignored', e.currentTarget.checked ? 'on' : 'off') }} />Ignored</label>}
      </div>
      {error && <p class="form-error" role="alert">{error}</p>}
      {!view && !error && <p class="note">Opening…</p>}
      {onlyChanged && !changes.length && <p class="note">Nothing changed since the last commit.</p>}
      <div class="tree" role="tree" aria-label={view ? `Files in ${view.root}` : 'Files'} ref={box} onKeyDown={keys} onContextMenu={(e) => fileMenu(e, pane, '')}>
        {rows.map((r) => r.note ? <div key={r.e.path} class="tree-note" style={{ '--level': r.level }}>{r.note}</div> : (
          <button key={r.e.path} data-path={r.e.path} role="treeitem" aria-level={r.level} aria-expanded={r.e.dir && !onlyChanged ? !!r.open : undefined} aria-selected={r.e.path === file} aria-disabled={!canOpen(r.e)}
            tabIndex={r === here ? 0 : -1} style={{ '--level': r.level }} class={[r.e.ignored && 'ignored', r.e.closed && 'closed', r.e.change && `is-${r.e.change}`].filter(Boolean).join(' ')}
            title={r.e.closed ? `${r.e.path}\nIt may hold a sign-in or a key, or leads out of the folder, so it isn't opened here` : [r.e.path, changeWords[r.e.change ?? '']].filter(Boolean).join('\n')} onClick={() => press(r.e)}
            onContextMenu={(e) => { setAt(r.e.path); fileMenu(e, pane, r.e.path, canOpen(r.e) ? () => press(r.e) : undefined, r.e.change === 'deleted') }}>
            <span class="tree-turn" aria-hidden="true">{r.e.dir && !onlyChanged && !r.e.closed ? (r.open ? '▾' : '▸') : ''}</span>
            {r.e.dir && <FolderIcon />}
            <span class="tree-name">{onlyChanged ? <>{r.e.name}<small>{r.e.path.slice(0, -r.e.name.length - 1)}</small></> : r.e.name}</span>
            {r.e.change && (!r.e.dir || onlyChanged) ? <span class="tree-mark"><span aria-hidden="true">{changeWords[r.e.change][0]}</span><span class="sr-only">{changeWords[r.e.change]}</span></span> : r.e.change ? <span class="tree-dot" title="Something in it changed" /> : null}
          </button>
        ))}
      </div>
    </div>
  )
}

// The tree, and beside it the file. Without the room for both the file is in its place.
export function FilesTool({ pane, dirs, setDirs, file, tree, onFile, onTree }: { pane: PaneRef; dirs: string[]; setDirs: (d: string[]) => void; file: string; tree: boolean; onFile: (path: string) => void; onTree: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(true)
  const side = useSize('tree', 220)
  useLayoutEffect(() => {
    const look = () => { const w = box.current?.clientWidth; if (w) setWide(w >= 520) }
    look()
    const o = new ResizeObserver(look)
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])
  const both = wide && tree && !!file
  return (
    <div class="files-tool" ref={box}>
      {(!file || both) && <div class="files-tree" style={file ? { flex: `0 0 ${side.size}px` } : undefined}><FileTree pane={pane} dirs={dirs} setDirs={setDirs} file={file} onFile={onFile} /></div>}
      {both && <Divider label="File list width" of={side} step={16} at={(x, row) => x - row.left} />}
      {file && wide && !tree && <button class="icon-btn" aria-label="Show all files" title="Show all files" onClick={onTree}><FolderIcon /></button>}
      {file && <div class="files-file"><FileViewer key={file} beside={wide} pane={pane} path={file} onClose={() => onFile('')} /></div>}
    </div>
  )
}
