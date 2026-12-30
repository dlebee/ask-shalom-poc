import { useState } from 'preact/hooks'
import { Backend } from '../api'
import { errText } from './common'

// LinkSetup is the extension for Claude that takes messages for the sessions open there: for this Mac what the
// controller is for a cluster, only optional.
export function LinkSetup({ link, setLink }: { link: string; setLink: (s: string) => void }) {
  const [error, setError] = useState('')
  const [fresh, setFresh] = useState(false) // installed just now
  const [asking, setAsking] = useState(false) // Claude Code itself doesn't ask before it loads one
  const set = async (how: () => Promise<string>, isNew: boolean) => {
    setError('')
    setAsking(false)
    try { setLink(await how()); setFresh(isNew) } catch (e) { setError(errText(e)) }
  }
  if (asking && link === 'installed') return (
    <div class="stack-2" role="group" aria-label="Remove the extension?">
      <b>Remove “Ask Shalom Link” from Claude Code?</b>
      <span class="small">You can't write from here to a session that is open in Claude then, or archive one of Claude Desktop. The others still work.</span>
      <span class="ask-actions">
        <button class="btn btn-hi" onClick={() => set(Backend.RemoveLink, false)}>Remove</button>
        <button class="btn btn-outline" onClick={() => setAsking(false)}>Cancel</button>
      </span>
    </div>
  )
  if (asking) return (
    <div class="stack-2" role="group" aria-label="Install the extension?">
      <b>Add “Ask Shalom Link” to Claude Code?</b>
      <span class="small">Claude loads it into every session it starts, in the terminal and in Claude Desktop's Code tab. It passes on the messages you write in Ask Shalom, and has Claude Desktop archive a session when you choose that here.</span>
      <span class="small muted">No microphone, nothing sent anywhere, and your conversations aren't read. Any program you run on this Mac could leave a message or such a request for it too.</span>
      <span class="ask-actions">
        <button class="btn btn-hi" onClick={() => set(Backend.InstallLink, true)}>Install</button>
        <button class="btn btn-outline" onClick={() => setAsking(false)}>Cancel</button>
      </span>
    </div>
  )
  return (
    <div class="stack-2">
      {link === 'installed'
        ? <button class="btn btn-outline btn-sm" onClick={() => setAsking(true)}>Remove extension…</button>
        : link && <button class="btn btn-hi" onClick={() => setAsking(true)}>{link === 'old' ? 'Update extension…' : 'Install extension…'}</button>}
      {error ? <span class="err small">{error}</span>
        : fresh ? <span class="small muted">Quit and reopen Claude for the sessions open now</span>
        : link === 'missing' && <span class="small muted">Only needed to write to sessions while they are open in Claude, and to archive those of Claude Desktop</span>}
    </div>
  )
}
