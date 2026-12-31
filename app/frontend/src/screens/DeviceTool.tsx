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
  const start = (x: Device) => attempt(async () => {
    setBusy(x.id)
    try { await Backend.DeviceOn(x.id); onPick(x.id) } finally { setBusy(''); again() }
  })
  const problem = error && <p class="form-error" role="alert">{error}</p>
  if (d && d.state !== 'off') return <>{problem}<Screen key={d.id} d={d} attempt={attempt} onBack={() => onPick('')} onOff={() => attempt(async () => { await Backend.DeviceOff(d.id); onPick(''); again() })} /></>
  return (
    <>
      {problem}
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

function Screen({ d, attempt, onBack, onOff }: { d: Device; attempt: (f: () => Promise<unknown>) => Promise<void>; onBack: () => void; onOff: () => void }) {
  const [picture, setPicture] = useState('')
  const [text, setText] = useState('')
  const [dark, setDark] = useState(false)
  const down = useRef<{ x: number; y: number; at: number } | null>(null)
  const android = d.kind === 'android'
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
          await rest(p.same ? 200 : 30)
        } catch { await rest(1000) } // it still starts, or is gone: the list tells
      }
    })()
    return () => { alive = false }
  }, [d.id])
  const place = (e: PointerEvent) => { const r = (e.currentTarget as HTMLElement).getBoundingClientRect(); return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height } }
  const press = (key: string) => attempt(() => Backend.DevicePress(d.id, key))
  const send = (e: Event) => {
    e.preventDefault()
    if (text) void attempt(async () => { await (android ? Backend.DeviceType(d.id, text) : Backend.DeviceLink(d.id, text)); setText('') })
  }
  const special: Record<string, string> = { Enter: 'enter', Backspace: 'delete', Tab: 'tab', ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right', Escape: 'back' }
  return (
    <>
      <div class="device-bar">
        <button class="btn btn-outline btn-sm" onClick={onBack}>← Devices</button>
        <b>{d.name}</b>
        <span class="grow" />
        {android && <><button class="btn btn-outline btn-sm" onClick={() => press('back')}>Back</button><button class="btn btn-outline btn-sm" onClick={() => press('home')}>Home</button><button class="btn btn-outline btn-sm" onClick={() => press('apps')}>Apps</button></>}
        <button class="btn btn-outline btn-sm" onClick={() => attempt(async () => { await Backend.DeviceDark(d.id, !dark); setDark(!dark) })}>{dark ? 'Make it light' : 'Make it dark'}</button>
        {!android && <button class="btn btn-outline btn-sm" title="Apple lets only its own window tap and type on an iPhone" onClick={() => attempt(() => Backend.DeviceWindow(d.id))}>Open its window to tap</button>}
        {d.ours && <button class="btn btn-outline btn-sm" onClick={onOff}>Turn off</button>}
      </div>
      <div class={`device-screen${android ? ' can' : ''}`}>
        {picture ? <img src={picture} alt={`The screen of ${d.name}`} draggable={false} tabIndex={android ? 0 : undefined}
          onPointerDown={android ? (e) => { e.currentTarget.setPointerCapture(e.pointerId); down.current = { ...place(e), at: performance.now() } } : undefined}
          onPointerCancel={() => { down.current = null }}
          onPointerUp={android ? (e) => {
            const from = down.current, to = place(e)
            down.current = null
            if (!from) return
            const still = Math.abs(to.x - from.x) < 0.015 && Math.abs(to.y - from.y) < 0.015
            void attempt(() => Backend.DeviceTouch(d.id, from.x, from.y, still ? from.x : to.x, still ? from.y : to.y, Math.round(performance.now() - from.at)))
          } : undefined}
          onKeyDown={android ? (e) => { const k = special[e.key]; if (k && !e.metaKey) { e.preventDefault(); void press(k) } } : undefined} />
          : <p class="note">{d.state === 'on' ? 'Getting its picture…' : 'It is starting. That can take a minute or two.'}</p>}
      </div>
      <div class="device-bar">
        <form onSubmit={send}>
          <input aria-label={android ? 'Text to type on it' : 'Address to open on it'} placeholder={android ? 'Type here, into the field you tapped' : 'Open an address, or a link of your app'} value={text} onInput={(e) => setText(e.currentTarget.value)} />
          <button class="btn btn-outline btn-sm" disabled={!text}>{android ? 'Type' : 'Open'}</button>
          {android && <button type="button" class="btn btn-outline btn-sm" onClick={() => press('enter')}>Enter</button>}
          {android && <button type="button" class="btn btn-outline btn-sm" disabled={!text} title="Open this as an address, or a link of your app" onClick={() => void attempt(async () => { await Backend.DeviceLink(d.id, text); setText('') })}>Open link</button>}
        </form>
      </div>
    </>
  )
}
