// The console of a session of this computer: its own program in a terminal here, with all its / commands.
import { Suspense, lazy } from 'preact/compat'
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend } from '../api'
import { errText } from './common'
import type { PaneRef, SessionView } from '../api'
import type { Hand } from './Archive'

const RunTerm = lazy(() => import('./RunTerm'))

// One that only another program can go on with has to be taken over first.
export const elsewhere = (s?: SessionView) => !!s && ['desktop', 'terminal', 'codex', 'other'].includes(s.owner ?? '')

export function Console({ pane, s, hand }: { pane: PaneRef; s: SessionView; hand: Hand }) {
  const [id, setId] = useState('')
  const [over, setOver] = useState(false)
  const [error, setError] = useState('')
  const box = useRef<HTMLDivElement>(null)
  const away = elsewhere(s), busy = !s.console && (s.state === 'running' || s.state === 'needs-you')
  const open = async () => {
    setError('')
    const w = box.current?.clientWidth ?? 800, h = box.current?.clientHeight ?? 480
    try { const now = await Backend.Console(pane, Math.floor((w - 24) / 7.3), Math.floor((h - 20) / 15)); setOver(false); setId(now) } catch (e) { setError(errText(e)) }
  }
  useEffect(() => { if (!away && !busy && !id) void open() }, [away, busy])
  return (
    <div class="console" ref={box}>
      {away ? <div class="console-note">
        <p>{s.owner === 'terminal' ? 'It is open in a terminal window. Take it over to have its console here: Claude ends in that window, and nothing that was said is lost.' : s.owner === 'desktop' ? 'It is open in Claude Desktop. Take it over to have its console here.' : 'It is open in another program. Close it there to have its console here.'}</p>
        {s.handover === 'can' && <button class="btn btn-hi" disabled={busy} title={busy ? 'It is still at work' : undefined} onClick={() => hand(pane, s)}>Take over</button>}
      </div>
        : id && !over ? <>
          <Suspense fallback={null}><RunTerm key={id} id={id} fresh fill onState={(r) => setOver(r.over)} onGone={() => setOver(true)} /></Suspense>
          <div class="console-line"><span class="muted">Claude Code itself. Type / for its commands. A message from the chat closes it.</span><button class="btn btn-outline btn-sm" onClick={() => void Backend.RunStop(id)}>Close console</button></div>
        </>
        : busy ? <div class="console-note"><p>It is at work. Its console opens here once it is done.</p></div>
        : error || over ? <div class="console-note"><p role={error ? 'alert' : undefined}>{error || 'The console is closed. The session goes on in the chat.'}</p><button class="btn btn-hi" onClick={() => void open()}>Open the console</button></div>
        : <div class="console-note"><p>Opening…</p></div>}
    </div>
  )
}
