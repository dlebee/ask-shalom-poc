// The message box, the same everywhere: type, click the mic and your words fill it, or be on a call.
// Voice never covers the page.
import { createContext } from 'preact'
import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AppInfo, PaneRef, Transcript, VoiceSetup, VoiceState } from '../api'
import { MicIcon, PhoneIcon, StopIcon } from '../icons'
import { openSound } from '../livecall'
import { errText } from './common'
import { VoiceSetupDialog, whoName } from './VoiceButtons'

export const Voice = createContext<VoiceState>({ mode: '', phase: '', to: null, ring: 0, on: false })

const join = (a: string, b: string) => (a && b ? `${a.trimEnd()} ${b}` : a || b)
const key = (p: PaneRef | null | undefined) => (p ? `${p.target}/${p.namespace}/${p.agent}/${p.session}` : '')

export function Composer({ info, to, placeholder, text, setText, onSend }: {
  info: AppInfo; to: PaneRef | null; placeholder: string; text: string; setText: (t: string) => void; onSend: (t: string) => void
}) {
  const voice = useContext(Voice)
  const [live, setLive] = useState('') // what is being said
  const [setup, setSetup] = useState<VoiceSetup | null>(null)
  const [error, setError] = useState('')
  const [ending, setEnding] = useState(false)
  const box = useRef<HTMLTextAreaElement>(null)
  const draft = useRef(text)
  draft.current = text
  const { pushToTalk, liveCall, engine } = info.settings.voice
  const who = whoName(to)

  const onCall = voice.mode === 'call'
  const dictating = voice.mode === 'dictate'
  const hears = dictating || (onCall && key(voice.to) === key(to))
  const holding = onCall && hears && voice.phase === 'holding'
  const shown = !hears ? text : dictating ? join(text, live) : live || voice.text || text

  const [dropped, setDropped] = useState<{ id: number; text: string }[]>([]) // said by somebody else
  useEffect(() => on<Transcript>(EV.Transcript, (t) => {
    if (!t.dropped) return setLive(t.text)
    const d = { id: Date.now() + Math.random(), text: t.dropped }
    setDropped((l) => [...l.slice(-2), d])
    setTimeout(() => setDropped((l) => l.filter((x) => x.id !== d.id)), 8000)
  }), [])
  // On a call the words stay in the box while they are held, and leave it once they are sent.
  useEffect(() => { if (voice.phase !== 'sending' && voice.phase !== 'holding') setLive('') }, [voice.mode, voice.phase])
  useEffect(() => {
    if (!dictating) return
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') Backend.StopVoice() }
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [dictating])
  useEffect(() => {
    if (!holding) return
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') Backend.TakeBack() }
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [holding])
  // Leaving the page drops a dictation; a call goes on.
  const now = useRef(voice.mode)
  now.current = voice.mode
  useEffect(() => () => { if (now.current === 'dictate') Backend.StopVoice() }, [])

  // Grows with the text, up to six lines or so.
  useLayoutEffect(() => {
    const b = box.current
    if (!b) return
    b.style.height = 'auto'
    b.style.height = `${Math.min(b.scrollHeight + 2, 170)}px`
    if (hears) b.scrollTop = b.scrollHeight
  }, [shown, holding, onCall])

  const begin = async (mode: 'dictate' | 'call') => {
    setError('')
    setLive('')
    if (mode === 'call' && engine === 'gpt-live') openSound()
    try {
      const s = await Backend.VoiceSetup()
      if (!s.ready) return setSetup(s)
      await Backend.StartListening(mode, to)
    } catch (e) { setError(errText(e)) }
  }

  // What was said stays in the box, to read over and send.
  const finish = async () => {
    setEnding(true)
    try {
      const said = await Backend.StopListening()
      if (said) setText(join(draft.current, said))
    } catch (e) { setError(errText(e)) }
    setEnding(false)
    const b = box.current
    if (b) requestAnimationFrame(() => { b.focus(); b.setSelectionRange(b.value.length, b.value.length) })
  }

  // Click to start, click again to stop.
  const toggle = () => (dictating ? finish() : begin('dictate'))

  const submit = () => {
    if (hears || !text.trim()) return
    setError('')
    onSend(text.trim())
  }

  return (
    <div class="compose">
      {onCall && <CallBar voice={voice} />}
      {hears && dropped.length > 0 && (
        <div class="not-you" aria-label="Left out, not your voice">
          <span>Not you</span>
          <div>{dropped.map((d) => <s key={d.id}>{d.text}</s>)}</div>
        </div>
      )}
      {!voice.mode && voice.note && <p class="voice-error" role="alert">{voice.note}</p>}
      {error && <p class="voice-error" role="alert">{error} <button type="button" class="icon-btn" aria-label="Dismiss" onClick={() => setError('')}>×</button></p>}
      <form class="composer" onSubmit={(e) => { e.preventDefault(); submit() }}>
        <textarea ref={box} rows={1} class={`input${hears ? ' hearing' : ''}${holding ? ' holding' : ''}`} aria-label={`Message ${who}`} value={shown} readOnly={hears}
          placeholder={dictating ? 'Listening…' : hears && voice.phase === 'waiting' ? 'Say “Shalom” and what you want…' : hears ? 'Just talk…' : placeholder} autoComplete="off"
          onInput={(e) => setText(e.currentTarget.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit() } }} />
        {holding && <button type="button" class="btn btn-outline take-back" onClick={() => Backend.TakeBack()}>Don't send</button>}
        {!onCall && liveCall && !dictating && (
          <button type="button" class="call-btn" aria-label={`Start a live call with ${who}`} title={engine === 'gpt-live' ? `Call ${who} with GPT Live` : `Call ${who}`} onClick={() => begin('call')}><PhoneIcon /></button>
        )}
        {!onCall && (
          <button type="button" class={`mic${dictating ? ' held' : ''}`} disabled={!pushToTalk || ending} onClick={toggle}
            aria-label={dictating ? 'Stop listening' : 'Speak your message'} title={!pushToTalk ? 'Click to talk is off in Settings › Voice' : dictating ? 'Click to stop' : 'Click to talk'}>
            {dictating ? <StopIcon /> : <MicIcon />}
          </button>
        )}
      </form>
      {setup && <VoiceSetupDialog setup={setup} onClose={() => setSetup(null)} />}
    </div>
  )
}

export function CallBar({ voice }: { voice: VoiceState }) {
  const name = voice.to?.agent ?? 'Shalom'
  const doing: Record<string, string> = { opening: 'Getting ready', calling: 'Connecting, just talk', hearing: 'Listening', waiting: 'Hung up. Say “Shalom” to go on', listening: 'Listening', holding: 'About to send', sending: 'Sending', working: `${name} is working`, answering: `${name} is speaking` }
  return (
    <div class="callbar" role="status">
      <span class={`call-dot ${voice.phase}`} aria-hidden="true" />
      <span class="call-text"><b>Call with {whoName(voice.to)}</b> · {doing[voice.phase] ?? ''}{voice.note && <span class="muted"> · {voice.note}</span>}</span>
      <button type="button" class="hangup" onClick={() => Backend.StopVoice()}>Hang up</button>
    </div>
  )
}
