// The sound of a call with GPT Live: what the app hears goes out over WebRTC, the answer is played. The Go
// side decides when there is a call (VoiceState.ring, on).
import { Backend } from './api'
import type { VoiceState } from './api'

let sound: AudioContext | null = null
let phone: { pc: RTCPeerConnection; ring: number; audio?: HTMLAudioElement } | null = null
let rung = 0

// Only a click may turn sound on, so the call button does it, before anything else.
export function openSound() {
  void sound?.close()
  sound = new AudioContext()
  void sound.resume()
  rung = 0
}

export function follow(v: VoiceState) {
  if (phone && (!v.on || v.ring !== phone.ring)) hangUp()
  if (v.mode === '' && sound) { void sound.close(); sound = null }
  if (v.on && v.ring > rung && sound) {
    rung = v.ring
    ring(sound, v.ring).catch((e) => { hangUp(); Backend.LiveFailed(e instanceof Error ? e.message : String(e)) })
  }
}

function hangUp() {
  const p = phone
  phone = null
  p?.pc.close()
  if (p?.audio) p.audio.srcObject = null
}

const pause = (ms: number) => new Promise((ok) => setTimeout(ok, ms))
const db = (x: Float32Array) => 10 * Math.log10(x.reduce((n, s) => n + s * s, 0) / x.length + 1e-9)

async function ring(ac: AudioContext, n: number) {
  for (let i = 0; ac.state !== 'running'; i++) {
    if (i > 40) throw new Error('the sound is off')
    await pause(50)
  }
  const pc = new RTCPeerConnection(), out = ac.createMediaStreamDestination(), voice = ac.createAnalyser(), wave = new Float32Array(voice.fftSize)
  const here: typeof phone = { pc, ring: n }
  phone = here
  pc.addTrack(out.stream.getAudioTracks()[0], out.stream)
  pc.createDataChannel('oai-events')
  pc.ontrack = (e) => {
    const s = e.streams[0] ?? new MediaStream([e.track]), a = new Audio() // it is only decoded for an element
    a.muted = true
    a.srcObject = s
    a.play().catch(() => {})
    here.audio = a
    const src = ac.createMediaStreamSource(s)
    src.connect(voice)
    src.connect(ac.destination)
  }
  await pc.setLocalDescription(await pc.createOffer())
  await new Promise<void>((ok) => {
    const see = () => { if (pc.iceGatheringState === 'complete') ok() }
    pc.onicegatheringstatechange = see
    see()
    setTimeout(ok, 1500)
  })
  const sdp = await Backend.LiveConnect(pc.localDescription!.sdp)
  if (phone !== here) return
  await pc.setRemoteDescription({ type: 'answer', sdp })
  for (const until = Date.now() + 20000; pc.connectionState !== 'connected';) {
    if (phone !== here) return
    if (Date.now() > until || pc.connectionState === 'failed') throw new Error('no connection to OpenAI')
    await pause(50)
  }
  let from = -1, at = 0, still = 0
  let spoke = -1, usual = 0, open = 0 // when GPT was last heard, how loud you are, until when you break in
  while (phone === here) {
    const b = await Backend.LiveSound(from, spoke >= 0 && ac.currentTime - spoke < 0.3)
    from = b.next
    if (!b.pcm) { if ((pc.connectionState as string) === 'failed') throw new Error('the connection to OpenAI broke'); continue }
    const raw = atob(b.pcm), x = new Float32Array(raw.length / 2), now = ac.currentTime
    for (let i = 0; i < x.length; i++) x[i] = ((raw.charCodeAt(2 * i) | raw.charCodeAt(2 * i + 1) << 8) << 16 >> 16) / 32768
    // GPT's own voice comes back faintly from the speakers: while it talks, only your usual loudness gets through.
    voice.getFloatTimeDomainData(wave)
    if (db(wave) > -50) spoke = now
    const l = db(x)
    if (spoke >= 0 && now - spoke < 0.5) {
      if (l > (usual || -26) - 10) open = now + 0.5
      if (now > open) x.fill(0)
    } else if (l > -40) usual = usual ? usual + (l - usual) * 0.05 : l
    const y = at - now > 0.2 ? shorter(x) : x
    // What it hears late is caught up with in the pauses too: these are cut to a tenth of a second.
    still = l < -50 ? still + 1 : 0
    if (at - now > 0.2 && still > 1) continue
    const buf = ac.createBuffer(1, y.length, 16000), node = ac.createBufferSource()
    buf.copyToChannel(y, 0)
    node.buffer = buf
    node.connect(out)
    if (at < now) at = now + 0.06
    node.start(at)
    at += buf.duration
  }
}

// The same speech about 1.4 times as fast, as high as before: leaves out waves that repeat.
function shorter(x: Float32Array<ArrayBuffer>): Float32Array<ArrayBuffer> {
  for (const p of [0, 640]) {
    const w = 320
    if (x.length < p + 2 * w) break
    let best = -Infinity, skip = 0
    for (let l = 160; l <= 320; l += 2) {
      let ab = 0, bb = 1e-6
      for (let i = p; i < p + w; i += 2) { ab += x[i] * x[i + l]; bb += x[i + l] * x[i + l] }
      if (ab / Math.sqrt(bb) > best) { best = ab / Math.sqrt(bb); skip = l }
    }
    const y = new Float32Array(x.length - skip)
    y.set(x.subarray(0, p))
    y.set(x.subarray(p + w + skip), p + w)
    for (let i = 0; i < w; i++) y[p + i] = x[p + i] * (1 - i / w) + x[p + i + skip] * (i / w)
    x = y
  }
  return x
}
