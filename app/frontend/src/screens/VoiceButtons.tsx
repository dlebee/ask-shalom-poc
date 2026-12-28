// Talking and listening, for any composer: Shalom's (to = null), an agent's (no session) or a session's.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AppInfo, PaneRef, VoiceSetup } from '../api'
import { MicIcon, PhoneIcon, SpeakerIcon, StopIcon } from '../icons'
import { errText } from './common'

export const whoName = (to: PaneRef | null | undefined) => (!to ? 'Shalom' : to.session ? `${to.agent} · ${to.session}` : to.agent)

export function VoiceButtons({ info, to }: { info: AppInfo; to: PaneRef | null }) {
  const [held, setHeld] = useState(false)
  const [setup, setSetup] = useState<VoiceSetup | null>(null)
  const [error, setError] = useState('')
  const who = whoName(to)
  const { pushToTalk, liveCall } = info.settings.voice

  // begin says whether it is listening now; if not, a dialog or a line says why.
  const begin = async (mode: 'ptt' | 'call') => {
    setError('')
    try {
      const s = await Backend.VoiceSetup()
      if (!s.ready) { setSetup(s); return false }
      await Backend.StartListening(mode, to)
      return true
    } catch (e) { setError(errText(e)); return false }
  }

  const press = async () => {
    if (!pushToTalk) return
    // Watch for the release first: a short press ends before listening has begun.
    const released = new Promise<void>((done) => {
      const up = () => { removeEventListener('pointerup', up); removeEventListener('pointercancel', up); setHeld(false); done() }
      addEventListener('pointerup', up)
      addEventListener('pointercancel', up)
    })
    setHeld(true)
    if (!(await begin('ptt'))) return
    await released
    try { await Backend.StopListening() } catch (e) { setError(errText(e)) }
  }

  return (
    <>
      {error && <span class="voice-error" role="alert">{error} <button type="button" class="icon-btn" aria-label="Dismiss" onClick={() => setError('')}>×</button></span>}
      {liveCall && (
        <button type="button" class="call-btn" aria-label={`Start a live call with ${who}`} title={`Call ${who}`} onClick={() => begin('call')}><PhoneIcon /></button>
      )}
      <button type="button" class={`mic${held ? ' held' : ''}`} aria-label={`Hold to talk to ${who}`} title={pushToTalk ? `Hold to talk to ${who}` : 'Push to talk is off in Settings › Voice'}
        disabled={!pushToTalk} onPointerDown={press}><MicIcon /></button>
      {setup && <VoiceSetupDialog setup={setup} onClose={() => setSetup(null)} />}
    </>
  )
}

// VoiceSetupBody says what listening still needs, and downloads what it can.
export function VoiceSetupBody({ setup, onReady }: { setup: VoiceSetup; onReady?: () => void }) {
  const [s, setS] = useState(setup)
  const [error, setError] = useState('')
  useEffect(() => on<VoiceSetup>(EV.VoiceSetup, setS), [])
  const install = async () => {
    setError('')
    setS({ ...s, percent: 0 })
    try {
      const now = await Backend.InstallVoice()
      setS(now)
      if (now.ready) onReady?.()
    } catch (e) { setError(errText(e)); setS(await Backend.VoiceSetup()) }
  }
  const loading = s.percent >= 0
  return (
    <>
      {(s.missing ?? []).map((m) => <p class="note selectable" key={m}>{m}</p>)}
      {s.downloadMB > 0 && (
        <p class="note">Ask Shalom turns what you say into text on this Mac, so nothing you say is sent anywhere to be heard. That needs a speech model, downloaded once.</p>
      )}
      {loading && (
        <div class="progress" role="progressbar" aria-label="Downloading the speech model" aria-valuemin={0} aria-valuemax={100} aria-valuenow={s.percent}>
          <div style={{ width: `${s.percent}%` }} />
        </div>
      )}
      {error && <p class="form-error" role="alert">{error}</p>}
      {s.downloadMB > 0 && (
        <button type="button" class="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={loading} onClick={install}>
          {loading ? `Downloading… ${s.percent}%` : `Download it (${s.downloadMB} MB)`}
        </button>
      )}
      {s.ready && <p class="note ok">Ready. Hold the mic, or start a call.</p>}
    </>
  )
}

function VoiceSetupDialog({ setup, onClose }: { setup: VoiceSetup; onClose: () => void }) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [])
  return (
    <div class="scrim">
      <div class="dialog" role="dialog" aria-label="Set up voice">
        <h1>Set up voice</h1>
        <VoiceSetupBody setup={setup} />
        <div class="actions"><button type="button" class="btn btn-outline" onClick={onClose}>Close</button></div>
      </div>
    </div>
  )
}

// SpeakerButton reads an answer aloud, and stops it. id is unique per answer.
export function SpeakerButton({ id, read }: { id: string; read: () => Promise<unknown> }) {
  const [speaking, setSpeaking] = useState(false)
  const [error, setError] = useState('')
  const live = useRef(true)
  useEffect(() => {
    live.current = true
    const off = on<string>(EV.Speaking, (k) => setSpeaking(k === id))
    return () => { live.current = false; off() }
  }, [id])
  const toggle = async () => {
    setError('')
    if (speaking) return Backend.StopSpeaking()
    try { await read() } catch (e) { if (live.current) setError(errText(e)) }
  }
  return (
    <span class="speaker">
      <button type="button" class="icon-btn" aria-label={speaking ? 'Stop reading' : 'Read this answer aloud'} title={speaking ? 'Stop reading' : 'Read aloud'} aria-pressed={speaking} onClick={toggle}>
        {speaking ? <StopIcon /> : <SpeakerIcon />}
      </button>
      {error && <span class="small muted" role="alert">{error}</span>}
    </span>
  )
}

export const readSession = (p: PaneRef) => ({ id: `${p.target}/${p.namespace}/${p.agent}/${p.session}`, read: () => Backend.ReadAnswer(p) })
