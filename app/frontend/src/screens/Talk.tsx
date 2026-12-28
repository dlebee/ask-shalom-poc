import { useEffect, useState } from 'preact/hooks'
import { Backend, EV, on } from '../api'
import type { AgentView, AppInfo, Transcript, VoiceState } from '../api'
import { Logo } from '../icons'
import { errText } from './common'
import { whoName } from './VoiceButtons'

const heights = [18, 34, 26, 42, 22, 30, 16]
const delays = [0, .15, .3, .1, .25, .05, .2]

// Where what you are saying will go, as far as the app can tell before Shalom decides.
function destination(text: string, agents: AgentView[]): string {
  const l = text.toLowerCase()
  for (const a of agents) {
    if (new RegExp(`\\b${a.name.toLowerCase()}\\b`).test(l)) {
      const ss = a.sessions ?? []
      const s = ss.find((x) => l.includes(x.name.toLowerCase())) ?? ss.find((x) => x.state === 'needs-you') ?? ss.find((x) => x.state === 'running') ?? ss[0]
      return s ? `${a.name} · ${s.name}` : a.name
    }
  }
  return ''
}

export function Talk({ voice, info, agents }: { voice: VoiceState; info: AppInfo; agents: AgentView[] }) {
  const [heard, setHeard] = useState<Transcript>({ text: '', final: false })
  useEffect(() => {
    const off = on<Transcript>(EV.Transcript, setHeard)
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') Backend.StopVoice() }
    addEventListener('keydown', key)
    return () => { off(); removeEventListener('keydown', key) }
  }, [])

  const call = voice.mode === 'call'
  const switchMode = async (m: 'ptt' | 'call') => {
    if (m === voice.mode) return
    setHeard({ text: '', final: false })
    try { await Backend.StartListening(m, voice.to) } catch (e) { console.warn(errText(e)) }
  }
  const who = whoName(voice.to)
  const direct = !!voice.to?.session
  const dest = direct ? who : voice.to ? voice.to.agent : destination(heard.text, agents)
  const listening = voice.phase === 'listening'
  const steps = [['listening', 'Listening'], ['sending', voice.to ? 'Sending' : 'Shalom is on it'],
    ...(voice.to && call ? [['working', `${voice.to.agent} is working`]] : []),
    ...(call ? [['answering', `${voice.to?.agent ?? 'Shalom'} answers`]] : [])]

  return (
    <div class="talk" role="dialog" aria-label={`Talking to ${who}`}>
      <div class="talk-top">
        <div>
          <div class="seg" role="group" aria-label="Talk mode">
            <button aria-pressed={!call} disabled={!info.settings.voice.pushToTalk} onClick={() => switchMode('ptt')}>Push to talk</button>
            <button aria-pressed={call} disabled={!info.settings.voice.liveCall} onClick={() => switchMode('call')}>Live call</button>
          </div>
          <span class="muted" style={{ fontSize: '14px' }}>{call ? 'On a call with' : 'Talking to'} <b class="talk-who">{who}</b>{!voice.to && ` on ${info.modelName}`}</span>
        </div>
        <div>
          {!call && <button class="btn btn-dawn" onClick={() => Backend.StopListening().catch((e) => console.warn(errText(e)))}>Send it</button>}
          <button class="btn btn-outline" onClick={() => Backend.StopVoice()}>{call ? 'Esc · hang up' : 'Esc · never mind'}</button>
        </div>
      </div>

      <div class="talk-orb">
        <div class="glow" aria-hidden="true" />
        <Logo size={150} label="Shalom" />
      </div>

      <p class="heard" aria-live="polite">{heard.text || ' '}{!heard.final && <span class="dots">…</span>}</p>
      {voice.note && <p class="talk-note" role="status">{voice.note}</p>}

      <div class={`bars${listening ? '' : ' still'}`} aria-hidden="true">
        {heights.map((h, i) => <div key={i} style={{ height: `${h}px`, animationDelay: `${delays[i]}s` }} />)}
      </div>

      <div class="dest">
        <span class="dest-chip">
          {call ? (dest ? <>When you pause, this goes to <b>{dest}</b></> : <>When you pause, Shalom works out where it goes</>)
            : (dest ? <>When you let go, this goes to <b>{dest}</b></> : <>When you let go, Shalom works out where it goes</>)}
        </span>
        <ol class="steps">
          {steps.map(([id, label], i) => <li key={id} class={voice.phase === id ? 'on' : ''}>{i + 1} · {label}</li>)}
        </ol>
        <span class="talk-hint">{voice.to ? (call ? 'Talk over an answer to stop it. Press Esc to hang up.' : 'Press Esc to drop it.') : 'Name another agent to send it somewhere else, or press Esc to drop it.'}</span>
      </div>
    </div>
  )
}
