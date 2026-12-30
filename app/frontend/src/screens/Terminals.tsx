// The terminals that sessions of this computer opened: in a corner of the app, whatever else you look at.
import { Suspense, lazy } from 'preact/compat'
import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { Terminal } from '../api'
import type { Ran } from './RunTerm'

const RunTerm = lazy(() => import('./RunTerm'))

export function Terminals() {
  const [all, setAll] = useState<Terminal[]>([])
  const [small, setSmall] = useState(false)
  useEffect(() => {
    let known = 0
    const take = (l: Terminal[] | null) => { const now = l ?? []; if (now.length > known) setSmall(false); known = now.length; setAll(now) }
    Backend.Terminals().then(take)
    return on<Terminal[]>(EV.Terminals, take)
  }, [])
  if (!all.length) return null
  return (
    <section class="terminals" aria-label="Terminals of your sessions" data-small={small ? 'yes' : 'no'}>
      <button class="terminals-head" aria-expanded={!small} onClick={() => setSmall(!small)}><b>{all.length === 1 ? 'Terminal' : `${all.length} terminals`}</b><span aria-hidden="true">{small ? '▴' : '▾'}</span></button>
      <div class="terminals-all" hidden={small}>{all.map((t) => <One key={t.id} t={t} />)}</div>
    </section>
  )
}

function One({ t }: { t: Terminal }) {
  const [now, setNow] = useState<Ran | null>(null)
  const close = () => void Backend.CloseTerminal(t.id)
  useEffect(() => { // what went well goes by itself
    if (!now?.over || now.code !== 0) return
    const wait = setTimeout(close, 4000)
    return () => clearTimeout(wait)
  }, [now?.over])
  return (
    <div class="terminal">
      <div class="run-bar">
        <b>{t.session}</b>
        <span class={now?.over && now.code ? 'err' : 'muted'}>{!now?.over ? 'Running. Click in it to type' : now.code === 0 ? 'Done' : now.code < 0 ? 'Stopped' : `Failed (exit code ${now.code})`}</span>
        <span class="grow" />
        <button class="btn btn-outline btn-sm" onClick={close}>{now?.over ? 'Close' : 'Stop'}</button>
      </div>
      <details class="terminal-what"><summary><code>{t.command.trim().split('\n')[0]}</code></summary><pre>{t.command}</pre></details>
      <Suspense fallback={null}><RunTerm id={t.id} fresh={false} onState={setNow} onGone={close} /></Suspense>
    </div>
  )
}
