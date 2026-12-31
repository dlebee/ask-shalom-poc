// The simulated iPhones and Androids of this Mac: a list, and the screen of the one you pick, live.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { Device, DeviceList } from '../api'
import { errText } from './common'

const rest = (ms: number) => new Promise((r) => setTimeout(r, ms))

function useDevices() {
  const [list, setList] = useState<DeviceList | null>(null)
  const [turn, setTurn] = useState(0) // looked again at once, after you did something
  useEffect(() => {
    let alive = true
    void (async () => {
      while (alive) {
        if (document.visibilityState !== 'hidden') { const l = await Backend.Devices().catch(() => null); if (alive && l) setList(l) }
        await rest(4000)
      }
    })()
    return () => { alive = false }
  }, [turn])
  return { list, again: () => setTurn((n) => n + 1) }
}

export function DeviceTool({ id, onPick }: { id: string; onPick: (id: string) => void }) {
  const { list, again } = useDevices()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const attempt = async (f: () => Promise<unknown>) => { setError(''); try { await f() } catch (e) { setError(errText(e)) } }
  const all = list?.devices ?? [], d = all.find((x) => x.id === id)
  const seen = useRef('') // the one that was on here: when it is off now, someone else did that
  if (d && d.state !== 'off') seen.current = d.id
  const gone = d?.state === 'off' && seen.current === d.id && busy !== d.id
  const start = (x: Device) => attempt(async () => {
    setBusy(x.id)
    seen.current = ''
    try { await Backend.DeviceOn(x.id); onPick(x.id) } finally { setBusy(''); again() }
  })
  const problem = error && <p class="form-error" role="alert">{error}</p>
  if (d && d.state !== 'off') return <>{problem}<Screen key={d.id} d={d} attempt={attempt} onBack={() => onPick('')} onOff={() => attempt(async () => { await Backend.DeviceOff(d.id); onPick(''); again() })} /></>
  return (
    <>
      {problem}
      {gone && <p class="note" role="status">{d.name} was turned off outside of Ask Shalom.{d.kind === 'ios' && " Closing Apple's Simulator window can do that."} Start it again below.</p>}
      {!list && <p class="note">Looking for simulators…</p>}
      <div class="device-list">
        {all.map((x) => (
          <div key={x.id} class="device-row">
            <span title={x.name}>{x.name}<small>{x.system}</small></span>
            {x.state === 'off' ? <button class="btn btn-outline btn-sm" disabled={!!busy} onClick={() => start(x)}>{busy === x.id ? 'Starting…' : 'Start'}</button>
              : <button class="btn btn-outline btn-sm" onClick={() => { setError(''); onPick(x.id) }}>{x.state === 'on' ? 'Show' : 'Starting…'}</button>}
          </div>
        ))}
        {[list?.ios, list?.android].map((why) => why && <p key={why} class="note">{why}</p>)}
      </div>
    </>
  )
}

// What you do goes to the device one after the other. While one is on its way, letters gather, and of a moving finger only the
// last place counts.
type Deed = { move?: boolean; text?: string; run: (text: string) => Promise<unknown> }
function useDeeds(attempt: (f: () => Promise<unknown>) => Promise<void>) {
  const state = useRef({ line: [] as Deed[], busy: false })
  return (d: Deed) => {
    const { line } = state.current, last = line[line.length - 1]
    if (last && d.move && last.move) line[line.length - 1] = d
    else if (last && d.text && last.text) last.text += d.text
    else line.push(d)
    if (state.current.busy) return
    state.current.busy = true
    void (async () => {
      for (let n; (n = line.shift());) { const now = n; await attempt(() => now.run(now.text ?? '')) }
      state.current.busy = false
    })()
  }
}

function Screen({ d, attempt, onBack, onOff }: { d: Device; attempt: (f: () => Promise<unknown>) => Promise<void>; onBack: () => void; onOff: () => void }) {
  const [picture, setPicture] = useState('')
  const [text, setText] = useState('')
  const [dark, setDark] = useState(false)
  const [can, setCan] = useState(d.kind === 'android') // be touched: with some versions of Xcode an iPhone can't
  const down = useRef<{ x: number; y: number; at: number } | null>(null)
  const android = d.kind === 'android'
  const deed = useDeeds(attempt)
  // One picture after the other, as fast as the tools give them.
  useEffect(() => {
    let alive = true
    void (async () => {
      for (let have = ''; alive;) {
        if (document.visibilityState === 'hidden') { await rest(500); continue }
        try {
          const p = await Backend.DeviceLook(d.id, have)
          if (!alive) return
          if (!p.same) setPicture(p.data ?? '')
          have = p.version
          setCan(!!p.touch)
          await rest(!android && p.touch ? 12 : p.same ? 200 : 30) // that one waits for a change by itself
        } catch { await rest(1000) } // it still starts, or is gone: the list tells
      }
    })()
    return () => { alive = false }
  }, [d.id])
  const place = (e: PointerEvent) => { const r = (e.currentTarget as HTMLElement).getBoundingClientRect(); return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height } }
  const press = (key: string) => deed({ run: () => Backend.DevicePress(d.id, key) })
  const type = (t: string) => deed({ text: t, run: (all) => Backend.DeviceType(d.id, all) })
  const finger = (how: string, e: PointerEvent) => { const p = place(e); deed({ move: how === 'move', run: () => Backend.DeviceFinger(d.id, how, p.x, p.y) }) }
  const link = () => void attempt(async () => { await Backend.DeviceLink(d.id, text); setText('') })
  const send = (e: Event) => {
    e.preventDefault()
    if (!text) return
    if (can) { type(text); setText('') } else link()
  }
  const special: Record<string, string> = { Enter: 'enter', Backspace: 'delete', Tab: 'tab', ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right', Escape: 'back' }
  return (
    <>
      <div class="device-bar">
        <button class="btn btn-outline btn-sm" onClick={onBack}>← Devices</button>
        <b>{d.name}</b>
        <span class="grow" />
        {android && <button class="btn btn-outline btn-sm" onClick={() => press('back')}>Back</button>}
        {can && <button class="btn btn-outline btn-sm" onClick={() => press('home')}>Home</button>}
        {can && (android ? <button class="btn btn-outline btn-sm" onClick={() => press('apps')}>Apps</button> : <button class="btn btn-outline btn-sm" onClick={() => press('lock')}>Lock</button>)}
        <button class="btn btn-outline btn-sm" onClick={() => attempt(async () => { await Backend.DeviceDark(d.id, !dark); setDark(!dark) })}>{dark ? 'Make it light' : 'Make it dark'}</button>
        {!android && <button class="btn btn-outline btn-sm" title={can ? "Show it in Apple's own window too" : 'This version of Xcode lets only its own window tap and type'} onClick={() => attempt(() => Backend.DeviceWindow(d.id))}>{can ? 'Its window' : 'Open its window to tap'}</button>}
        {d.ours && <button class="btn btn-outline btn-sm" onClick={onOff}>Turn off</button>}
      </div>
      <div class={`device-screen${can ? ' can' : ''}`}>
        {picture ? <img src={picture} alt={`The screen of ${d.name}`} draggable={false} tabIndex={can ? 0 : undefined}
          onPointerDown={can ? (e) => { if (e.button) return; e.currentTarget.setPointerCapture(e.pointerId); down.current = { ...place(e), at: performance.now() }; if (!android) finger('down', e) } : undefined}
          onPointerMove={can && !android ? (e) => { if (down.current) finger('move', e) } : undefined}
          onPointerCancel={(e) => { if (down.current && !android) finger('up', e); down.current = null }}
          onPointerUp={can ? (e) => {
            const from = down.current, to = place(e)
            down.current = null
            if (!from) return
            if (!android) return finger('up', e)
            const still = Math.abs(to.x - from.x) < 0.015 && Math.abs(to.y - from.y) < 0.015
            const ms = Math.round(performance.now() - from.at)
            deed({ run: () => Backend.DeviceTouch(d.id, from.x, from.y, still ? from.x : to.x, still ? from.y : to.y, ms) })
          } : undefined}
          onKeyDown={can ? (e) => {
            if (e.metaKey || e.ctrlKey) return
            const k = special[e.key]
            if (!k && [...e.key].length !== 1) return
            e.preventDefault()
            if (k) press(k)
            else type(e.key)
          } : undefined}
          onPaste={can ? (e) => { const t = e.clipboardData?.getData('text/plain'); if (t) { e.preventDefault(); type(t) } } : undefined} />
          : <p class="note">{d.state === 'on' ? 'Getting its picture…' : 'It is starting. That can take a minute or two.'}</p>}
      </div>
      <div class="device-bar">
        <form onSubmit={send}>
          <input aria-label={can ? 'Text to type on it' : 'Address to open on it'} placeholder={can ? 'Type here, or click its screen and just type' : 'Open an address, or a link of your app'} value={text} onInput={(e) => setText(e.currentTarget.value)} />
          <button class="btn btn-outline btn-sm" disabled={!text}>{can ? 'Type' : 'Open'}</button>
          {can && <button type="button" class="btn btn-outline btn-sm" onClick={() => press('enter')}>Enter</button>}
          {can && <button type="button" class="btn btn-outline btn-sm" disabled={!text} title="Open this as an address, or a link of your app" onClick={link}>Open link</button>}
        </form>
      </div>
    </>
  )
}
