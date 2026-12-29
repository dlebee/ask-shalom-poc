// Something Claude's auto mode stopped by itself, and the rules that let it through from now on.
import { useEffect, useState } from 'preact/hooks'
import { Backend } from '../api'
import type { Message, PaneRef } from '../api'
import { Shell } from '../shell'
import { errText } from './common'

type Blocked = NonNullable<Message['blocked']>

// "gh pr merge" of Bash(gh pr merge *)
const short = (rule: string) => rule.replace(/^Bash\((.*?)(?: \*)?\)$/, '$1')

export function Stopped({ pane, id, what, open }: { pane: PaneRef; id: string; what: Blocked; open: boolean }) {
  const [shown, setShown] = useState(open)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => setShown(open), [open])
  const allow = async (alike: boolean) => {
    setBusy(true)
    setError('')
    try { await Backend.Allow(pane, id, alike) } catch (e) { setError(errText(e)) }
    setBusy(false)
  }
  const only = what.only ?? [], like = what.alike ?? []
  const rules = [...new Set([...only, ...like])]
  return (
    <div class="stopped">
      <button type="button" class="stopped-head" aria-expanded={shown} onClick={() => setShown(!shown)}>
        <b>{what.allowed ? 'Allowed now' : 'Stopped by auto mode'}</b>
        {!(shown && what.command) && <span>{(what.command || what.tool).split('\n')[0]}</span>}
      </button>
      {shown && <>
        {what.command && <pre class="ask-code"><code><Shell text={what.command} /></code></pre>}
        {what.reason && <span class="muted">Claude's reason: {what.reason}</span>}
        {!what.allowed && rules.length === 0 && <span>This one can't be put in a rule. Approve it in Claude, by naming what it may do.</span>}
        {!what.allowed && rules.length > 0 && <>
          <div class="ask-actions">
            {only.length > 0 && <button class="btn btn-dawn" disabled={busy} title={only.join('\n')} onClick={() => allow(false)}>Allow this command</button>}
            {like.length > 0 && <button class="btn btn-outline" disabled={busy} title={like.join('\n')} onClick={() => allow(true)}>Allow any <code>{like.map(short).join(', ')}</code></button>}
          </div>
          <span class="muted">Adds a rule to this project's Claude settings and tells the session to try again. From then on, auto mode no longer checks it, in any session of this project.{like.length > 0 && ' “Any” covers every option it can take, also ones like --force.'}</span>
        </>}
        {error && <span class="err" role="alert">{error}</span>}
      </>}
    </div>
  )
}
