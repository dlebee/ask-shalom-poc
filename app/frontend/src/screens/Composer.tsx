// The message box, the same everywhere: type, or click the mic and your words fill it. A call belongs to no
// chat: it has a strip of its own under the top bar (CallStrip).
import { createContext } from 'preact'
import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AppInfo, PaneRef, Transcript, VoiceSetup, VoiceState } from '../api'
import { MicIcon, MicOffIcon, PhoneIcon, SendIcon, StopIcon } from '../icons'
import { openSound } from '../livecall'
import { errText, took } from './common'
import { Chosen, GIVEN, picturesIn, readPicture, withPictures } from './Pictures'
import type { Picture } from './Pictures'
import { VoiceSetupDialog, whoName } from './VoiceButtons'

export const Voice = createContext<VoiceState>({ mode: '', phase: '', to: null, ring: 0, on: false, muted: false })

const join = (a: string, b: string) => (a && b ? `${a.trimEnd()} ${b}` : a || b)

const quiet = 2300 // ms after a sentence without another word: you are done. It comes 0.7 s after its last word, so 3 s

let owner: object | null = null // the message box the words go to: several can be on screen

export function Composer({ info, to, placeholder, text, setText, onSend, listen, onLater, onStop, typing }: {
  onStop?: () => Promise<unknown> // it is at work, and can be stopped
  typing?: number // the cursor goes to the box when this changes, and at the start unless it is 0
  onLater?: (t: string) => void // it is at work: send now, or for when it is done
  listen?: boolean // it starts right away
  info: AppInfo; to: PaneRef | null; placeholder: string; text: string; setText: (t: string) => void; onSend: (t: string) => void
}) {
  const voice = useContext(Voice)
  const [live, setLive] = useState('') // what is being said
  const { begin, setup, setSetup, error, setError } = useBegin(info, to, () => setLive(''))
  const [ending, setEnding] = useState(false)
  const box = useRef<HTMLTextAreaElement>(null)
  const draft = useRef(text)
  draft.current = text
  const { pushToTalk, liveCall, engine } = info.settings.voice
  const who = whoName(to)

  const onCall = voice.mode === 'call'
  const me = useRef({}).current
  const dictating = voice.mode === 'dictate' && owner === me
  const dictate = () => { owner = me; return begin('dictate') }
  const shown = dictating ? join(text, live) : text

  useEffect(() => { if (typing) box.current?.focus({ preventScroll: true }) }, [typing])

  const dropped = useDropped()
  useEffect(() => on<Transcript>(EV.Transcript, (t) => { if (!t.dropped) setLive(t.text) }), [])
  useEffect(() => setLive(''), [voice.mode])
  useEffect(() => {
    if (!dictating) return
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') Backend.StopVoice() }
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [dictating])
  useEffect(() => { if (listen && pushToTalk && !voice.mode) void dictate() }, [])
  // Leaving the page drops a dictation; a call goes on.
  const now = useRef(dictating)
  now.current = dictating
  useEffect(() => () => { if (now.current) Backend.StopVoice() }, [])

  // Grows with the text, up to six lines or so.
  useLayoutEffect(() => {
    const b = box.current
    if (!b) return
    b.style.height = 'auto'
    b.style.height = `${Math.min(b.scrollHeight + 2, 170)}px`
    if (dictating) b.scrollTop = b.scrollHeight
  }, [shown, onCall])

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

  const end = useRef(finish)
  end.current = finish
  useEffect(() => {
    if (!dictating) return
    let t = 0, spoke = false // before your first word it waits for you
    const off = on<Transcript>(EV.Transcript, (x) => {
      if (x.dropped) return // somebody else
      clearTimeout(t)
      spoke ||= !!x.text.trim()
      if (x.final && spoke) t = window.setTimeout(() => end.current(), quiet)
    })
    return () => { clearTimeout(t); off() }
  }, [dictating])

  // Click to start, click again to stop.
  const toggle = () => (dictating ? finish() : dictate())

  const [pics, setPics] = useState<Picture[]>([])
  const [saving, setSaving] = useState(false)
  const add = async (files: File[]) => {
    setError('')
    try { for (const f of files) { const p = await readPicture(f); setPics((l) => [...l, p].slice(-6)) } } catch (e) { setError(errText(e)) }
  }

  // Pictures can be dropped on the whole conversation, not only on the box.
  const root = useRef<HTMLDivElement>(null)
  const drop = useRef(add)
  drop.current = add
  useEffect(() => {
    const area = root.current!.closest<HTMLElement>('.middle, .space') ?? root.current!
    let t = 0
    const off = () => { clearTimeout(t); area.classList.remove('dropping') }
    const over = (e: DragEvent) => {
      if (!e.dataTransfer?.types.includes('Files')) return
      e.preventDefault()
      e.stopPropagation() // Wails, further out, would say that nothing can be dropped here
      e.dataTransfer.dropEffect = 'copy' // else it asks to move it, which a new screenshot refuses
      area.classList.add('dropping')
      clearTimeout(t)
      t = window.setTimeout(off, 500) // it says nothing when the pointer leaves the window
    }
    const dropped = (e: DragEvent) => {
      off()
      if (!e.dataTransfer?.files.length) return
      e.preventDefault()
      e.stopPropagation()
      const l = picturesIn(e.dataTransfer)
      if (l.length) void drop.current(l).then(() => box.current?.focus())
      else setError('Only pictures can be dropped here.')
    }
    const given = (e: Event) => { e.preventDefault(); void drop.current((e as CustomEvent<File[]>).detail).then(() => box.current?.focus()) }
    area.addEventListener(GIVEN, given)
    area.addEventListener('dragover', over)
    area.addEventListener('drop', dropped)
    return () => { off(); area.removeEventListener(GIVEN, given); area.removeEventListener('dragover', over); area.removeEventListener('drop', dropped) }
  }, [])

  const submit = async (later = false) => {
    const go = later && onLater ? onLater : onSend
    if (dictating || saving || !text.trim() && !pics.length) return
    setError('')
    if (!pics.length) return go(text.trim())
    setSaving(true)
    try {
      const all = await withPictures(to, text.trim(), pics)
      setPics([])
      go(all)
    } catch (e) { setError(errText(e)) }
    setSaving(false)
  }

  const [stopping, setStopping] = useState(false)
  useEffect(() => { // it takes a moment until it says so itself
    if (!onStop) return setStopping(false)
    if (!stopping) return
    const t = setTimeout(() => setStopping(false), 8000)
    return () => clearTimeout(t)
  }, [!onStop, stopping])
  const stop = () => { setError(''); setStopping(true); onStop!().catch((e) => { setError(errText(e)); setStopping(false) }) }

  const ready = !dictating && !ending && (!!text.trim() || pics.length > 0)

  return (
    <div class="compose" ref={root}>
      {dictating && <NotYou dropped={dropped} />}
      {!voice.mode && voice.note && <p class="voice-error" role="alert">{voice.note}</p>}
      {error && <p class="voice-error" role="alert">{error} <button type="button" class="icon-btn" aria-label="Dismiss" onClick={() => setError('')}>×</button></p>}
      {saving && <span class="muted small">Sending the picture…</span>}
      <Chosen all={pics} onRemove={(id) => setPics((l) => l.filter((p) => p.id !== id))} />
      <form class="composer" onSubmit={(e) => { e.preventDefault(); void submit() }}>
        <textarea ref={box} rows={1} class={`input${dictating ? ' hearing' : ''}`} aria-label={`Message ${who}`} value={shown} readOnly={dictating || saving}
          onPaste={(e) => { const l = picturesIn(e.clipboardData); if (l.length && !e.clipboardData?.getData('text/plain')) { e.preventDefault(); void add(l) } }}
          placeholder={dictating ? 'Listening… just stop talking when you are done' : placeholder} autoComplete="off"
          onInput={(e) => setText(e.currentTarget.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); void submit(e.altKey) } }} />
        {onStop && !dictating && <button type="button" class="stop-btn" disabled={stopping} aria-label={`Stop what ${who} is doing`} title="End what it is doing. The session stays" onClick={stop}><StopIcon />{stopping ? 'Stopping…' : 'Stop'}</button>}
        {to && !onCall && liveCall && !dictating && (
          <button type="button" class="call-btn" aria-label={`Start a live call with ${who}`} title={engine === 'gpt-live' ? `Call ${who} with GPT Live` : `Call ${who}`} onClick={() => begin('call')}><PhoneIcon /></button>
        )}
        {!onCall && (
          <button type="button" class={`mic${dictating ? ' held' : ready ? ' quiet' : ''}`} disabled={!pushToTalk || ending} onClick={toggle}
            aria-label={dictating ? 'Stop listening' : 'Speak your message'} title={!pushToTalk ? 'Click to talk is off in Settings › Voice' : dictating ? 'Click to stop' : 'Click to talk'}>
            {dictating ? <StopIcon /> : <MicIcon />}
          </button>
        )}
        {ready && onLater && <button type="button" class="btn btn-outline later-btn" disabled={saving} title="It reads this once it is done with what it is doing (⌥ Enter)" onClick={() => void submit(true)}>When it’s done</button>}
        {ready && <button type="submit" class="send-btn" disabled={saving} title={onLater ? 'It reads this at its next step, and goes on (Enter)' : 'Send (Enter)'}><SendIcon />{onLater ? 'Send now' : 'Send'}</button>}
      </form>
      {setup && <VoiceSetupDialog setup={setup} onClose={() => setSetup(null)} />}
    </div>
  )
}

// useBegin starts listening, after setting voice up if that is still to do.
function useBegin(info: AppInfo, to: PaneRef | null, clear: () => void) {
  const [setup, setSetup] = useState<VoiceSetup | null>(null)
  const [error, setError] = useState('')
  const begin = async (mode: 'dictate' | 'call') => {
    setError('')
    clear()
    if (mode === 'call' && info.settings.voice.engine === 'gpt-live') openSound()
    try {
      const s = await Backend.VoiceSetup()
      if (!s.ready) return setSetup(s)
      await Backend.StartListening(mode, to)
    } catch (e) { setError(errText(e)) }
  }
  return { begin, setup, setSetup, error, setError }
}

type Dropped = { id: number; text: string }[]

function useDropped(): Dropped { // said by somebody else
  const [dropped, setDropped] = useState<Dropped>([])
  useEffect(() => on<Transcript>(EV.Transcript, (t) => {
    if (!t.dropped) return
    const d = { id: Date.now() + Math.random(), text: t.dropped }
    setDropped((l) => [...l.slice(-2), d])
    setTimeout(() => setDropped((l) => l.filter((x) => x.id !== d.id)), 8000)
  }), [])
  return dropped
}

function NotYou({ dropped }: { dropped: Dropped }) {
  if (!dropped.length) return null
  return (
    <div class="not-you" aria-label="Left out, not your voice">
      <span>Not you</span>
      <div>{dropped.map((d) => <s key={d.id}>{d.text}</s>)}</div>
    </div>
  )
}

// TalkButton calls Shalom, about everything, from the top bar.
export function TalkButton({ info }: { info: AppInfo }) {
  const voice = useContext(Voice)
  const { begin, setup, setSetup, error, setError } = useBegin(info, null, () => {})
  if (!info.settings.voice.liveCall) return null
  return (
    <div class="talk">
      {voice.mode !== 'call' && (
        <button type="button" class="talk-btn" disabled={voice.mode === 'dictate'} title="One call for all your agents" onClick={() => begin('call')}><PhoneIcon />Talk to Shalom</button>
      )}
      {error && <p class="voice-error talk-error" role="alert">{error} <button type="button" class="icon-btn" aria-label="Dismiss" onClick={() => setError('')}>×</button></p>}
      {setup && <VoiceSetupDialog setup={setup} onClose={() => setSetup(null)} />}
    </div>
  )
}

// CallStrip is the call, under the top bar of every screen: who you're talking to, what it hears and does.
export function CallStrip() {
  const voice = useContext(Voice)
  const [live, setLive] = useState('')
  const dropped = useDropped()
  const onCall = voice.mode === 'call'
  const holding = onCall && voice.phase === 'holding'
  useEffect(() => on<Transcript>(EV.Transcript, (t) => { if (!t.dropped) setLive(t.text) }), [])
  // Your words stay while they are held, and leave once they are sent.
  useEffect(() => { if (voice.phase !== 'sending' && voice.phase !== 'holding') setLive('') }, [voice.mode, voice.phase])
  useEffect(() => {
    if (!holding) return
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') Backend.TakeBack() }
    addEventListener('keydown', esc)
    return () => removeEventListener('keydown', esc)
  }, [holding])
  if (!onCall) return null
  const name = voice.to?.agent ?? 'Shalom'
  const doing: Record<string, string> = { opening: 'Getting ready…', calling: 'Connecting, just talk', hearing: 'Listening', waiting: 'Paused. Press Resume or say “Hey Shalom”', listening: 'Listening', holding: 'About to send', sending: 'Sending…', working: `${name} is working…`, answering: `${name} is speaking` }
  const words = live || voice.text
  const deaf = voice.muted && ['listening', 'hearing', 'waiting'].includes(voice.phase)
  return (
    <section class="callstrip" aria-label={`Call with ${whoName(voice.to)}`}>
      <div class="callbar">
        <span class={`call-dot ${deaf ? 'waiting' : voice.phase}`} aria-hidden="true" />
        <span class="call-who"><b>{voice.to ? `On a call with ${whoName(voice.to)}` : 'On a call with Shalom'}</b>{!voice.to && <span class="muted"> · all your agents</span>}</span>
        <span class="call-doing" role="status">{deaf ? 'You’re muted' : doing[voice.phase] ?? ''}</span>
        <span class={`call-text selectable${holding ? ' holding' : ''}`}>{words ? `“${words}”` : voice.note}</span>
        {!!voice.heard && !words && <span class="times" title="From when you stopped talking until your words were there">Heard in {took(voice.heard)}</span>}
        {holding && <button type="button" class="btn btn-outline btn-sm" onClick={() => Backend.TakeBack()}>Don't send</button>}
        {voice.phase === 'waiting' && !voice.muted && <button type="button" class="mute on" title="Go on with the call" onClick={() => void Backend.ResumeCall()}><PhoneIcon />Resume</button>}
        <button type="button" class={`mute${voice.muted ? ' on' : ''}`} aria-pressed={voice.muted} title={voice.muted ? 'It doesn’t hear you. Click to talk again' : 'Stay on the call without being heard'}
          onClick={() => void Backend.Mute(!voice.muted).catch((e) => console.warn(errText(e)))}>{voice.muted ? <MicOffIcon /> : <MicIcon />}{voice.muted ? 'Unmute' : 'Mute'}</button>
        <button type="button" class="hangup" onClick={() => Backend.StopVoice()}>Hang up</button>
      </div>
      <NotYou dropped={dropped} />
    </section>
  )
}
