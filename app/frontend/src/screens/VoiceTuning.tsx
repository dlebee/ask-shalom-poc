// Settings › Voice: teaching the app your voice, and choosing Shalom's.
import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { Settings, VoiceExtras, VoiceLoad, VoiceSettings } from '../api'
import { errText } from './common'

type Props = { v: VoiceSettings; save: (patch: Partial<VoiceSettings>) => void; onSettings: (s: Settings) => void }

const lesson = "The quick morning train left the station a little late, but nobody seemed to mind. Outside, the hills were green, and the river ran high after a week of rain. I like to plan my day before breakfast, with a cup of coffee and a short list of things that matter. Then I look at what broke overnight, fix the small things first, and leave the hard ones for later. When everything works, I go for a walk."

function useExtra(id: string, onDone: (x: VoiceExtras) => void) {
  const [percent, setPercent] = useState(-1)
  const [error, setError] = useState('')
  useEffect(() => on<VoiceLoad>(EV.VoiceLoad, (l) => { if (l.id === id) setPercent(l.percent) }), [])
  const install = async () => {
    setError('')
    setPercent(0)
    try { onDone(await Backend.InstallVoiceExtra(id)) } catch (e) { setError(errText(e)) }
    setPercent(-1)
  }
  return { percent, error, install }
}

function Install({ mb, x }: { mb: number; x: ReturnType<typeof useExtra> }) {
  return (
    <>
      {x.percent >= 0 && <div class="progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={x.percent}><div style={{ width: `${x.percent}%` }} /></div>}
      {x.error && <p class="form-error" role="alert">{x.error}</p>}
      <button type="button" class="btn btn-outline" style={{ alignSelf: 'flex-start' }} disabled={x.percent >= 0} onClick={x.install}>
        {x.percent >= 100 ? 'Unpacking…' : x.percent >= 0 ? `Installing… ${x.percent}%` : `Install (${mb} MB)`}
      </button>
    </>
  )
}

export function VoiceTuning({ v, save, onSettings }: Props) {
  const [x, setX] = useState<VoiceExtras | null>(null)
  const [teach, setTeach] = useState(false)
  const load = () => Backend.VoiceExtras().then(setX)
  useEffect(() => { load() }, [])
  const mine = useExtra('mine', setX)
  const speakers = useExtra('speakers', (e) => { setX(e); if (!e.speakersMB && !v.speaker) save({ speaker: 'heart' }) })
  const [speed, setSpeed] = useState(v.speed || 1)
  useEffect(() => setSpeed(v.speed || 1), [v.speed])
  const [playing, setPlaying] = useState('')
  const [error, setError] = useState('')
  useEffect(() => on<string>(EV.Speaking, setPlaying), [])
  if (!x || !x.speakers?.length) return null
  const learned = x.learned ? new Date(x.learned).toLocaleDateString(undefined, { day: 'numeric', month: 'long' }) : ''
  const forget = async () => { onSettings(await Backend.ForgetVoice()); load() }
  const hear = (id: string) => {
    setError('')
    if (playing) return Backend.StopSpeaking()
    Backend.TrySpeaker(id).catch((e) => setError(errText(e)))
  }
  return (
    <>
      <section class="tune">
        <h2 class="h2">Only listen to me</h2>
        <p class="note">Shalom learns your voice from about 20 seconds of reading, and then ignores everyone else: family, guests, the TV. It works best when nobody shouts over you. What it keeps is a set of numbers, on this Mac only, not a recording.</p>
        {x.mineMB > 0 ? <Install mb={x.mineMB} x={mine} /> : x.learned ? (
          <>
            <label class="choice small-choice">
              <input type="checkbox" checked={v.onlyMe} onChange={(e) => save({ onlyMe: e.currentTarget.checked })} />
              <span class="choice-text"><b>Only my voice</b><span>Learned on {learned}.</span></span>
            </label>
            <div class="tune-row">
              <button type="button" class="btn btn-outline btn-sm" onClick={() => setTeach(true)}>Learn it again</button>
              <button type="button" class="btn btn-outline btn-sm" onClick={forget}>Forget my voice</button>
            </div>
          </>
        ) : <button type="button" class="btn btn-primary" style={{ alignSelf: 'flex-start' }} onClick={() => setTeach(true)}>Teach it my voice</button>}
      </section>
      <section class="tune">
        <h2 class="h2">Shalom's voice</h2>
        {x.speakersMB > 0 ? (
          <>
            <p class="note">Shalom speaks with your Mac's built-in voice. Install the natural voices for one that sounds like a person. They run on this Mac.</p>
            <Install mb={x.speakersMB} x={speakers} />
          </>
        ) : (
          <div class="speakers" role="radiogroup" aria-label="Shalom's voice">
            {[...x.speakers, { id: '', label: "This Mac's voice" }].map((s) => (
              <div key={s.id} class={`speaker-row${(v.speaker || '') === s.id ? ' on' : ''}`}>
                <label><input type="radio" name="speaker" checked={(v.speaker || '') === s.id} onChange={() => save({ speaker: s.id })} />{s.label}</label>
                <button type="button" class="btn btn-outline btn-sm" onClick={() => hear(s.id)}>{playing === `speaker:${s.id}` ? 'Stop' : 'Listen'}</button>
              </div>
            ))}
          </div>
        )}
        <label class="speed">
          <span><b>Speed</b> {speed === 1 ? 'normal' : `${speed}×`}</span>
          <input type="range" min={0.7} max={1.6} step={0.05} value={speed} aria-label="How fast Shalom speaks" onInput={(e) => setSpeed(Number(e.currentTarget.value))} onChange={(e) => save({ speed: Number(e.currentTarget.value) })} />
        </label>
        <p class="note">You can also say it: “speak faster”, or “use Fenrir's voice”. On a call with GPT Live, GPT speaks with its own voice.</p>
        {error && <p class="form-error" role="alert">{error}</p>}
      </section>
      {teach && <Teach onClose={() => { setTeach(false); load() }} onSettings={onSettings} />}
    </>
  )
}

function Teach({ onClose, onSettings }: { onClose: () => void; onSettings: (s: Settings) => void }) {
  const [state, setState] = useState<'ready' | 'on' | 'done'>('ready')
  const [part, setPart] = useState(0)
  const [error, setError] = useState('')
  useEffect(() => on<number>(EV.VoiceLearn, setPart), [])
  useEffect(() => () => { Backend.StopLearning() }, [])
  const start = async () => {
    setError('')
    setPart(0)
    setState('on')
    try { onSettings(await Backend.LearnVoice()); setState('done') } catch (e) { setError(errText(e)); setState('ready') }
  }
  return (
    <div class="scrim">
      <div class="dialog" role="dialog" aria-label="Teach it my voice">
        <h1>{state === 'done' ? 'Got it' : 'Read this aloud'}</h1>
        {state === 'done' ? <p class="note">From now on Shalom only listens to you. You can turn that off in Settings › Voice.</p> : (
          <>
            <p class="note">Find a quiet moment, press Start and read at your normal pace, until the bar is full. If you finish early, start again from the top.</p>
            <p class={`lesson${state === 'on' ? ' on' : ''}`}>{lesson}</p>
            {state === 'on' && <div class="progress" role="progressbar" aria-label="Heard so far" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(part * 100)}><div style={{ width: `${part * 100}%` }} /></div>}
            {state === 'on' && part >= 1 && <p class="note">Learning…</p>}
            {error && <p class="form-error" role="alert">{error}</p>}
          </>
        )}
        <div class="actions">
          <button type="button" class="btn btn-outline" onClick={onClose}>{state === 'done' ? 'Close' : 'Cancel'}</button>
          {state !== 'done' && <button type="button" class="btn btn-primary" disabled={state === 'on'} onClick={start}>{state === 'on' ? 'Listening…' : 'Start'}</button>}
        </div>
      </div>
    </div>
  )
}
