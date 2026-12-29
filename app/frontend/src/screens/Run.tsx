// Run, on a command a session on this computer shows: in the session's folder, with what it says below it.
import { createContext } from 'preact'
import type { ComponentChildren } from 'preact'
import { useContext, useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { PaneRef } from '../api'
import { errText } from './common'

type State = Awaited<ReturnType<typeof Backend.RunState>>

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
  const [now, setNow] = useState<State | null>(null)
  const [error, setError] = useState('')
  const [text, setText] = useState('')
  const [sent, setSent] = useState(false)
  const out = useRef<HTMLPreElement>(null)
  useEffect(() => {
    if (!id) return
    let timer = 0, alive = true
    const tick = async () => {
      try {
        const s = await Backend.RunState(id)
        if (!alive) return
        setNow(s)
        if (!s.over) timer = window.setTimeout(tick, 300)
      } catch { if (alive) { runs.delete(name); setId(''); setNow(null) } }
    }
    void tick()
    return () => { alive = false; clearTimeout(timer) }
  }, [id])
  useEffect(() => { if (out.current) out.current.scrollTop = out.current.scrollHeight }, [now?.output])
  const attempt = async (f: () => Promise<unknown>) => { setError(''); try { await f() } catch (e) { setError(errText(e)) } }
  const start = () => attempt(async () => {
    const next = await Backend.Run(pane, command)
    runs.set(name, next)
    setNow(null)
    setSent(false)
    setId(next)
  })
  const going = !!id && !now?.over
  const send = () => attempt(async () => {
    const end = now!.output.length > 6000 ? `…${now!.output.slice(-6000)}` : now!.output
    await Backend.SendDirect(pane, `I ran this:\n\n${command}\n\nIt ${ended(now!)}, and said:\n\n${end || '(nothing)'}`)
    setSent(true)
  })
  return (
    <div class="runnable">
      {children}
      <div class="run-bar">
        {going ? <button class="btn btn-outline btn-sm" onClick={() => attempt(() => Backend.RunStop(id))}>Stop</button>
          : <button class="btn btn-outline btn-sm" title="Run it on this Mac, in the session's folder" onClick={start}>{now ? 'Run again' : '▶ Run'}</button>}
        {going && <span class="muted">Running…</span>}
        {now?.over && <span class={now.code ? 'err' : 'muted'}>{now.code === 0 ? 'Done' : now.code < 0 ? 'Stopped' : `Failed (exit code ${now.code})`}</span>}
        {now?.over && <button class="btn btn-outline btn-sm" disabled={sent} onClick={send}>{sent ? 'Sent' : 'Send output to the session'}</button>}
        {error && <span class="err" role="alert">{error}</span>}
      </div>
      {now?.output && <pre class="run-out" ref={out} aria-label="Output">{now.output}</pre>}
      {going && now && (
        <form class="run-type" onSubmit={(e) => { e.preventDefault(); const t = text; setText(''); void attempt(() => Backend.RunType(id, t)) }}>
          {now.secret
            ? <input class="input" type="password" autocomplete="off" value={text} placeholder="It asks for something secret" aria-label="Answer the command" onInput={(e) => setText(e.currentTarget.value)} />
            : <input class="input" type="text" autocomplete="off" spellcheck={false} value={text} placeholder="Answer it, if it asks something" aria-label="Answer the command" onInput={(e) => setText(e.currentTarget.value)} />}
          <button class="btn btn-outline btn-sm">Enter</button>
        </form>
      )}
    </div>
  )
}

const ended = (s: State) => (s.code === 0 ? 'worked' : s.code < 0 ? 'was stopped' : `failed with exit code ${s.code}`)
