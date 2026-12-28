// Setting voice up, and reading answers aloud. Talking is in Composer.tsx.
import { useEffect, useRef, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { PaneRef, VoiceSetup } from '../api'
import { SpeakerIcon, StopIcon } from '../icons'
import { errText } from './common'

export const whoName = (to: PaneRef | null | undefined) => (!to ? 'Shalom' : to.session ? `${to.agent} · ${to.session}` : to.agent)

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
        <p class="note">Ask Shalom turns what you say into text on this Mac, so nothing you say is sent anywhere to be heard. That needs a speech model, installed once.</p>
      )}
      {loading && (
        <div class="progress" role="progressbar" aria-label="Installing the speech model" aria-valuemin={0} aria-valuemax={100} aria-valuenow={s.percent}>
          <div style={{ width: `${s.percent}%` }} />
        </div>
      )}
      {error && <p class="form-error" role="alert">{error}</p>}
      {s.downloadMB > 0 && (
        <button type="button" class="btn btn-primary" style={{ alignSelf: 'flex-start' }} disabled={loading} onClick={install}>
          {loading ? `Installing… ${s.percent}%` : `Install voice (${s.downloadMB} MB)`}
        </button>
      )}
      {s.ready && <p class="note ok">Ready. Close this, then click the mic or start a call.</p>}
    </>
  )
}

export function VoiceSetupDialog({ setup, onClose }: { setup: VoiceSetup; onClose: () => void }) {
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
