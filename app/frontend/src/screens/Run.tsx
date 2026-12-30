// Run, on a command a session on this computer shows: in the session's folder, in a terminal below it.
import { createContext } from 'preact'
import { Suspense, lazy } from 'preact/compat'
import type { ComponentChildren } from 'preact'
import { useContext, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { PaneRef } from '../api'
import { errText } from './common'
import type { Ran } from './RunTerm'

const RunTerm = lazy(() => import('./RunTerm'))

// The message a command is in, when it can be run from here.
export const RunIn = createContext<{ pane: PaneRef; id: string } | null>(null)

// What was run stays while the app is open, also when you look at another session in between.
const runs = new Map<string, string>()

export function Runnable({ command, children }: { command: string; children: ComponentChildren }) {
  const at = useContext(RunIn)
  // Typed at a prompt, output is mixed in with it.
  if (!at || !command.trim() || /^\s*[$%>] /m.test(command)) return <>{children}</>
  return <Run pane={at.pane} name={`${at.pane.target}/${at.pane.session}/${at.id}/${command}`} command={command}>{children}</Run>
}

function Run({ pane, name, command, children }: { pane: PaneRef; name: string; command: string; children: ComponentChildren }) {
  const [id, setId] = useState(runs.get(name) ?? '')
  const [now, setNow] = useState<Ran | null>(null)
  const [error, setError] = useState('')
  const [sent, setSent] = useState(false)
  const [fresh, setFresh] = useState(false) // pressed here just now
  const box = useRef<HTMLDivElement>(null)
  const attempt = async (f: () => Promise<unknown>) => { setError(''); try { await f() } catch (e) { setError(errText(e)) } }
  const start = () => attempt(async () => {
    const next = await Backend.Run(pane, command, Math.floor((box.current!.clientWidth - 34) / 7.2), 6)
    runs.set(name, next)
    setNow(null)
    setSent(false)
    setFresh(true)
    setId(next)
  })
  const going = !!id && !now?.over
  const send = () => attempt(async () => {
    const all = now!.text(), end = all.length > 6000 ? `…${all.slice(-6000)}` : all
    await Backend.SendDirect(pane, `I ran this:\n\n${command}\n\nIt ${ended(now!)}, and said:\n\n${end || '(nothing)'}`)
    setSent(true)
  })
  return (
    <div class="runnable" ref={box}>
      {children}
      <div class="run-bar">
        {going ? <button class="btn btn-outline btn-sm" onClick={() => attempt(() => Backend.RunStop(id))}>Stop</button>
          : <button class="btn btn-outline btn-sm" title="Run it here, in the session's folder on this Mac" onClick={start}>{now ? 'Run again' : '▶ Run'}</button>}
        {going && <span class="muted">Running. Click in it to type</span>}
        {now?.over && <span class={now.code ? 'err' : 'muted'}>{now.code === 0 ? 'Done' : now.code < 0 ? 'Stopped' : `Failed (exit code ${now.code})`}</span>}
        {now?.over && <button class="btn btn-outline btn-sm" disabled={sent} onClick={send}>{sent ? 'Sent' : 'Send output to the session'}</button>}
        {error && <span class="err" role="alert">{error}</span>}
      </div>
      {id && <Suspense fallback={null}><RunTerm key={id} id={id} fresh={fresh} onState={setNow} onGone={() => { runs.delete(name); setId(''); setNow(null) }} /></Suspense>}
    </div>
  )
}

const ended = (s: Ran) => (s.code === 0 ? 'worked' : s.code < 0 ? 'was stopped' : `failed with exit code ${s.code}`)
