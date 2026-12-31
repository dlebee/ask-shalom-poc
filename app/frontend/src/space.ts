// The 3D scene, one area inside the other: an agent, its folders, and in those a robot for each session, with the
// robots of its forks next to it. Its helpers fly over it. Above a robot is what it is doing.
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { RoundedBoxGeometry } from 'three/addons/geometries/RoundedBoxGeometry.js'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import glb from './shalom-robot.glb?url&inline'
import type { Kind } from './doing'
import { Stroll, type Actor, type Walker, type Path, STEP } from './stroll'
import { boxes, face, finished, hammering, keyboard, plaque, terminal } from './signs'

export type Bot = { key: string; name: string; color: string; kind: Kind; model: string; forks: Bot[]; helpers: string[] } // helpers: a key for each, FLY at most
export type Folder = { key: string; name: string; bots: Bot[] }
export type Area = { key: string; name: string; color: string; flat?: boolean; shares?: Share[]; folders: Folder[] }
export type Share = { color: string; n: number } // of a floor: the robots of that color there
// An area that is flat is one folder by itself.
// Where a robot is in the window, in pixels: its label belongs at x, y; body is what shouldn't be covered.
export type Spot = { key: string; x: number; y: number; far: number; room: number; body: Box; say?: string } // say: what it tells another robot
// The place on a folder's floor for its add button, next to the name: size is how high the name is, wide the floor, in pixels.
export type Door = { key: string; x: number; y: number; size: number; wide: number; far: number; name: boolean } // name: it stands after one
export type Box = { l: number; t: number; r: number; b: number }

const GOLD = 0xe0a93b, SKY = 0x5b9bd0, OLIVE = 0x7f9648, EMBER = 0xb5483a, PAPER = 0xfaf7f0, INK = 0x1b2a41
const WIDE = 3, DEEP = 3.5 // the room of a robot
const SMALL = 0.82 // a fork, next to the one it came from
const PERCH = [[1.12, 1.75], [-1.12, 1.75], [0.62, 2.75], [-0.62, 2.75], [1.6, 2.75], [-1.6, 2.75]] // where helpers fly, from the feet of their robot
export const FLY = PERCH.length
const moving = !matchMedia('(prefers-reduced-motion: reduce)').matches
const FRAME = 1000 / 30

const paint = (color: THREE.ColorRepresentation, glow = 0) => new THREE.MeshStandardMaterial({ color, roughness: 0.65, emissive: color, emissiveIntensity: glow })
function mesh(shape: THREE.BufferGeometry, m: THREE.Material, x = 0, y = 0, z = 0) {
  const o = new THREE.Mesh(shape, m)
  o.position.set(x, y, z)
  o.castShadow = o.receiveShadow = true
  return o
}
const rounded = (w: number, h: number, d: number, r: number, m: THREE.Material, x = 0, y = 0, z = 0) => mesh(new RoundedBoxGeometry(w, h, d, 3, r), m, x, y, z)
const box = (w: number, h: number, d: number, m: THREE.Material, x = 0, y = 0, z = 0) => mesh(new THREE.BoxGeometry(w, h, d), m, x, y, z)

type Move = (t: number) => void
type Pose = (t: number, w?: Walker) => void

// What floats above the robot or lies in its hands, and how it moves. t is in seconds.
function sign(kind: Kind): { o: THREE.Object3D; move: Move } {
  const o = new THREE.Group()
  switch (kind) {
    case 'write': return keyboard()
    case 'run': return terminal()
    case 'work': { // a gear
      const g = new THREE.Group()
      g.add(mesh(new THREE.TorusGeometry(0.2, 0.08, 10, 28), paint(SKY, 0.35)))
      for (let i = 0; i < 8; i++) {
        const a = (i / 8) * Math.PI * 2, tooth = box(0.12, 0.12, 0.12, paint(SKY, 0.35), Math.cos(a) * 0.32, Math.sin(a) * 0.32)
        tooth.rotation.z = a
        g.add(tooth)
      }
      o.add(g)
      return { o, move: (t) => { g.rotation.z = -t * 1.6 } }
    }
    case 'read': { // a magnifying glass
      const g = new THREE.Group()
      g.add(mesh(new THREE.TorusGeometry(0.22, 0.05, 12, 32), paint(SKY, 0.4)))
      const grip = mesh(new THREE.CylinderGeometry(0.04, 0.04, 0.32, 10), paint(PAPER, 0.2), 0.27, -0.27)
      grip.rotation.z = Math.PI / 4
      g.add(grip)
      o.add(g)
      return { o, move: (t) => g.position.set(Math.sin(t * 1.4) * 0.35, Math.sin(t * 2.8) * 0.1, 0) }
    }
    case 'test': return boxes()
    case 'push': { // a parcel that takes off
      const p = new THREE.Group()
      p.add(box(0.34, 0.3, 0.34, paint(GOLD, 0.25)), box(0.36, 0.06, 0.36, paint(PAPER, 0.2)))
      o.add(p)
      return { o, move: (t) => { const k = (t * 0.5) % 1; p.position.y = k * k * 2.2 - 0.2; p.rotation.y = t; p.scale.setScalar(1 - k * 0.7) } }
    }
    case 'web': { // a globe
      const g = new THREE.Group()
      g.add(mesh(new THREE.SphereGeometry(0.28, 24, 16), paint(SKY, 0.2)))
      const wire = new THREE.LineSegments(new THREE.WireframeGeometry(new THREE.SphereGeometry(0.29, 10, 6)), new THREE.LineBasicMaterial({ color: PAPER, transparent: true, opacity: 0.6 }))
      g.add(wire)
      o.add(g)
      return { o, move: (t) => { g.rotation.y = t * 0.8 } }
    }
    case 'think': return face()
    case 'news': return finished()
    case 'wait': { // an exclamation mark
      o.add(mesh(new THREE.CylinderGeometry(0.1, 0.05, 0.42, 16), paint(GOLD, 0.7), 0, 0.16), mesh(new THREE.SphereGeometry(0.075, 16, 12), paint(GOLD, 0.7), 0, -0.2))
      return { o, move: (t) => { o.children.forEach((c, i) => { c.position.y = (i ? -0.2 : 0.16) + Math.abs(Math.sin(t * 2.4)) * 0.18 }) } }
    }
    case 'failed': {
      for (const a of [1, -1]) { const b = box(0.5, 0.1, 0.1, paint(EMBER, 0.5)); b.rotation.z = (a * Math.PI) / 4; o.add(b) }
      return { o, move: () => {} }
    }
  }
  return { o, move: () => {} }
}

// Shalom as a robot, made in Blender (app/art/shalom-robot.blend): the logo's bubble is its head, the shin its smile.
let model: THREE.Object3D | null = null
const modelled = (async () => {
  const bytes = Uint8Array.from(atob(glb.slice(glb.indexOf(',') + 1)), (c) => c.charCodeAt(0))
  model = (await new GLTFLoader().parseAsync(bytes.buffer, '')).scene
})()

// A robot: how it stands and what its eyes do say its state from afar.
function robot(kind: Kind, color: string, at: number, runs = ''): { o: THREE.Group; move: Pose } {
  const o = new THREE.Group(), own = model!.clone()
  const asleep = kind === 'asleep', off = asleep || kind === 'idle'
  const shell = paint(asleep ? new THREE.Color(color).lerp(new THREE.Color(0x8a8f98), 0.65) : color)
  shell.metalness = 0.15
  shell.roughness = 0.4
  const eye = kind === 'wait' ? GOLD : kind === 'failed' ? EMBER : off || kind === 'news' ? OLIVE : SKY
  const paints: Record<string, THREE.Material> = {
    Shell: shell, Dark: paint(INK), Light: paint(PAPER), Lit: paint(asleep ? 0x4a5563 : eye, asleep ? 0 : 1.1),
    Gold: paint(asleep ? 0x8a7a55 : GOLD, asleep ? 0 : 0.45), Blush: paint(asleep ? 0x7a6a70 : 0xf08a8a, asleep ? 0 : 0.35), Spark: paint(0xffffff, asleep ? 0 : 0.9),
  }
  own.traverse((x) => {
    if (!(x instanceof THREE.Mesh)) return
    x.material = paints[(x.material as THREE.Material).name] ?? shell
    x.castShadow = x.receiveShadow = true
  })
  const part = (name: string) => own.getObjectByName(name)!
  const body = part('Body'), head = part('Head'), chest = part('Chest'), eyes = [part('EyeL'), part('EyeR')], arms = [part('ArmL'), part('ArmR')]
  const open = eyes[0].scale.y
  const worn = plaque(runs, asleep) // the model it runs on
  if (worn) { body.add(worn); chest.visible = false }
  o.add(own)
  const builds = kind === 'build' ? hammering() : null, above = builds ?? sign(kind)
  if (builds) { arms[1].add(builds.tool); own.rotation.y = builds.o.rotation.y = -0.85 } // from the side its blows are seen
  above.o.position.y += kind === 'write' || builds ? 0 : kind === 'think' || kind === 'run' ? 2.42 : 2.3 // the keyboard is in its hands
  o.add(above.o)
  if (kind === 'news') { arms[1].scale.setScalar(1.9); arms[1].position.x += 0.14; arms[1].position.z += 0.12 }
  if (kind === 'wait') arms[1].scale.setScalar(1.45) // to be seen beside that head
  if (asleep) { head.rotation.x = 0.3; head.position.y -= 0.06; for (const e of eyes) e.scale.y = open * 0.12 }
  // Little feet, to walk with.
  const boots = [-1, 1].map((s) => { const b = rounded(0.23, 0.15, 0.36, 0.06, paint(INK), s * 0.17, 0.075, 0.04); own.add(b); return b })
  const ring = part('Ring')
  ring.visible = false
  const front = own.rotation.y, rests = arms.map((a) => a.rotation.clone()), signs = above.o
  // go puts the walk, and what it does for fun, over how it stands.
  const go = (t: number, w: Walker) => {
    own.rotation.y = front + w.h
    own.position.y = 0
    body.rotation.set(0, 0, 0)
    signs.visible = w.v < 0.25 || kind !== 'write' && !builds // nobody types while running back
    const v = Math.min(1, w.v / 0.8), s = Math.sin(w.step * 5.2)
    boots.forEach((b, i) => { const k = i ? s : -s; b.position.z = 0.04 + k * 0.2 * v; b.position.y = 0.075 + Math.max(0, i ? Math.cos(w.step * 5.2) : -Math.cos(w.step * 5.2)) * 0.13 * v })
    body.rotation.z = s * 0.075 * v
    body.rotation.x = 0.07 * v
    body.position.y += Math.abs(Math.cos(w.step * 5.2)) * 0.07 * v
    if (off) {
      arms.forEach((a, i) => { a.rotation.copy(rests[i]); a.rotation.x += (i ? -s : s) * 0.8 * v })
      if (asleep) { if (v > 0.05) for (const a of arms) a.rotation.x = -1.45 * v } // sleepwalking
      else head.rotation.z = head.rotation.x = 0
    }
    if (w.act && off && !asleep) {
      const k = (t - w.began) / (w.ends - w.began), up = Math.sin(Math.PI * Math.min(1, Math.max(0, k))) // from rest to rest
      const both = (z: number, x = 0) => { arms[0].rotation.z = rests[0].z - z * up; arms[1].rotation.z = rests[1].z + z * up; for (const a of arms) a.rotation.x += x * up }
      if (w.act === 'hop') { own.position.y = Math.abs(Math.sin(k * Math.PI * 3)) * 0.42; both(1.3) }
      if (w.act === 'spin') { own.rotation.y += (k * k * (3 - 2 * k)) * Math.PI * 2; own.position.y = up * 0.15; both(1.1) }
      if (w.act === 'dance') { const b = Math.sin((t - w.began) * 8.5); body.rotation.z = b * 0.16 * up; own.rotation.y += b * 0.35 * up; body.position.y += Math.abs(b) * 0.09 * up; both(1.4 + b * 0.5); head.rotation.z = -b * 0.14 * up }
      if (w.act === 'stretch') { both(2.5); body.rotation.x = -0.14 * up; head.rotation.x = -0.25 * up }
      if (w.act === 'look') head.rotation.y = Math.sin(k * Math.PI * 2) * 0.95
      if (w.act === 'wave') { arms[1].rotation.z = rests[1].z + (1.7 + Math.sin(t * 11) * 0.35) * up; head.rotation.z = -0.1 * up }
    }
    if (w.say && !asleep) { head.rotation.x = Math.sin(t * 13) * 0.05; if (off) arms[1].rotation.x = -0.75 + Math.sin(t * 7) * 0.3 }
    if (w.jolt > 0) { const j = w.jolt * w.jolt; body.rotation.x -= 0.4 * j; body.rotation.z += Math.sin(w.jolt * 28) * 0.13 * j; own.position.y += Math.sin(Math.PI * Math.min(1, (1 - w.jolt) * 3)) * 0.16 }
  }
  const stand: Move = (t) => {
      t += at * 1.7 // not all in step
      above.move(t)
      if (asleep) { body.position.y = -0.06 + Math.sin(t * 1.1) * 0.012; return }
      body.position.y = 0.06 + Math.sin(t * 2) * 0.035
      const blink = t % 4.3 < 0.12 ? 0.1 : 1
      for (const e of eyes) e.scale.y = open * blink
      if (kind === 'idle') { head.rotation.y = Math.sin(t * 0.6) * 0.3; return }
      if (kind === 'wait') { arms[1].rotation.z = 1.35 + Math.sin(t * 6) * 0.25; return }
      if (kind === 'failed') { head.rotation.z = 0.16; return }
      if (kind === 'news') { // hello, it's done: it waves a few times, then rests with the hand up
        const wave = Math.max(0, Math.min(1, Math.sin(t * 1.5) * 4 + 1))
        arms[1].rotation.z = 1.62 + Math.sin(t * 9) * 0.36 * wave
        head.rotation.z = Math.sin(t * 4.5) * 0.06 * wave
        return
      }
      if (builds) {
        const up = builds.swing(t)
        body.position.y = 0.06 // it stands firm, or it would miss
        arms[1].rotation.x = -up
        arms[0].rotation.x = -0.7
        head.rotation.x = 0.16 - up * 0.07 // its eyes on the nail
        head.rotation.y = 0.12
        return
      }
      arms.forEach((a, i) => { a.rotation.x = -1.1 + Math.sin(t * 7 + i * Math.PI) * 0.25 })
      head.rotation.y = Math.sin(t * 1.3) * 0.14
      chest.scale.setScalar(0.75 + Math.abs(Math.sin(t * 2.2)) * 0.35)
  }
  return { o, move: (t, w) => { stand(t); if (w) go(w.now, w) } }
}

// text painted on the floor, no wider than room.
function writing(text: string, high: number, room: number, color: string): THREE.Mesh | null {
  const c = document.createElement('canvas'), px = 72, font = `600 ${px * 0.72}px Rubik, Heebo, system-ui, sans-serif`
  let g = c.getContext('2d')
  if (!g || !text) return null
  g.font = font
  const most = (room / high) * px, wide = (t: string) => g!.measureText(t).width + 8
  let t = text
  while (t.length > 1 && wide(t) > most) t = t.replace(/…$/, '').slice(0, -1).trimEnd() + '…'
  c.width = Math.ceil(wide(t))
  c.height = px
  g = c.getContext('2d')!
  g.font = font
  g.fillStyle = color
  g.textBaseline = 'middle'
  g.fillText(t, 4, px / 2)
  const map = new THREE.CanvasTexture(c)
  map.colorSpace = THREE.SRGBColorSpace
  map.anisotropy = 8
  const o = new THREE.Mesh(new THREE.PlaneGeometry((c.width / px) * high, high), new THREE.MeshBasicMaterial({ map, transparent: true, depthWrite: false }))
  o.rotation.x = -Math.PI / 2
  return o
}

type Size = { w: number; d: number }

// The path for walks in a folder: along its rim, so far inside. It takes no room of its own.
const INSET = 0.74
const on = (f: { x: number; z: number; r?: number; w?: number; d?: number }) => (x: number, z: number, edge: number) =>
  f.r ? Math.hypot(x - f.x, z - f.z) <= f.r - edge : Math.abs(x - f.x) <= f.w! / 2 - edge && Math.abs(z - f.z) <= f.d! / 2 - edge
// Both begin beside the name, go round the back, and end at its other side.
function ringPath(r: number, name: number): [number, number][] {
  const at = r - INSET, from = Math.min(2.4, name + 0.95 / at), n = Math.max(2, Math.round((2 * (Math.PI - from) * at) / STEP))
  return Array.from({ length: n + 1 }, (_, i) => { const a = from + (2 * (Math.PI - from) * i) / n; return [Math.sin(a) * at, Math.cos(a) * at] })
}
function squarePath(s: Size, name: number): [number, number][] {
  const x = s.w / 2 - INSET, back = -s.d / 2 + INSET, front = Math.max(back, s.d / 2 - INSET - name), all: [number, number][] = []
  const line = (ax: number, az: number, bx: number, bz: number) => { const n = Math.max(1, Math.round(Math.hypot(bx - ax, bz - az) / STEP)); for (let i = 0; i < n; i++) all.push([ax + ((bx - ax) * i) / n, az + ((bz - az) * i) / n]) }
  line(x, front, x, back); line(x, back, -x, back); line(-x, back, -x, front)
  return [...all, [-x, front]]
}

// pack puts things in rows, about as wide as ratio asks; x and z are their middles, around 0.
function pack(sizes: Size[], gap: number, ratio: number): Size & { at: { x: number; z: number }[] } {
  const area = sizes.reduce((a, s) => a + (s.w + gap) * (s.d + gap), 0)
  const most = Math.max(Math.sqrt(area * ratio), ...sizes.map((s) => s.w))
  const rows: { w: number; d: number; z: number; of: number[] }[] = []
  sizes.forEach((s, i) => {
    let r = rows[rows.length - 1]
    if (!r || r.w + gap + s.w > most + 0.01) rows.push(r = { w: -gap, d: 0, z: 0, of: [] })
    r.w += gap + s.w
    r.d = Math.max(r.d, s.d)
    r.of.push(i)
  })
  const w = Math.max(0, ...rows.map((r) => r.w))
  let d = -gap
  for (const r of rows) { r.z = d + gap; d += gap + r.d }
  const at: { x: number; z: number }[] = []
  for (const r of rows) {
    let x = -r.w / 2 // each row in the middle
    for (const i of r.of) { at[i] = { x: x + sizes[i].w / 2, z: r.z + sizes[i].d / 2 - d / 2 }; x += sizes[i].w + gap }
  }
  return { w, d: Math.max(0, d), at }
}

const light = (color: string) => new THREE.Color(color).lerp(new THREE.Color(PAPER), 0.62) // a floor in the color of its robots

// slices are the parts of a round floor, like a pie: at is where each begins, from the first, and long how much it is.
function slices(shares: Share[]) {
  const sum = shares.reduce((n, s) => n + s.n, 0)
  let at = 0
  return shares.map((s) => { const long = (s.n / sum) * Math.PI * 2, x = { color: s.color, at, long }; at += long; return x })
}

// settle turns the pie, and has robots with as much room change places, so that they stand on their own color as far as
// that goes. It gives where the first slice begins; at changes. up is how far the name moves them all to the back.
function settle(at: { x: number; z: number }[], rs: number[], up: number, shares: Share[], colors: string[]): number {
  const pie = slices(shares), full = Math.PI * 2
  const fits = (color: string, p: { x: number; z: number }, from: number) => {
    const s = pie.find((x) => x.color === color), z = p.z - up
    if (!s) return 0
    const a = Math.atan2(p.x, z) - from - s.at, turn = ((a % full) + full) % full
    return (turn < s.long ? 1 : 0) + 0.3 * Math.cos(turn - s.long / 2) * Math.min(1, Math.hypot(p.x, z))
  }
  let best = { from: 0, sum: -Infinity, at }
  for (let k = 0; k < 24; k++) {
    const from = (k / 24) * full, now = [...at]
    for (let i = 0; i < now.length; i++) for (let j = i + 1; j < now.length; j++) {
      if (colors[i] === colors[j] || Math.abs(rs[i] - rs[j]) > 0.01) continue
      if (fits(colors[i], now[j], from) + fits(colors[j], now[i], from) > fits(colors[i], now[i], from) + fits(colors[j], now[j], from) + 0.001) [now[i], now[j]] = [now[j], now[i]]
    }
    const sum = now.reduce((n, p, i) => n + fits(colors[i], p, from), 0)
    if (sum > best.sum + 0.001) best = { from, sum, at: now }
  }
  best.at.slice().forEach((p, i) => { at[i] = p })
  return best.from
}

// stripes is the same for a square floor: parts side by side, or one behind the other where more robots stand on their own
// color that way. It gives where each part begins and how much it is, from -0.5 to 0.5; at changes.
function stripes(at: { x: number; z: number }[], sizes: Size[], up: number, floor: Size, shares: Share[], colors: string[]) {
  const sum = shares.reduce((n, s) => n + s.n, 0)
  let from = -0.5
  const parts = shares.map((s) => { const x = { color: s.color, from, long: s.n / sum }; from += x.long; return x })
  const tries = [false, true].map((deep) => {
    const fits = (color: string, p: { x: number; z: number }) => {
      const s = parts.find((x) => x.color === color), v = deep ? (p.z - up) / floor.d : p.x / floor.w
      return s ? (v > s.from && v < s.from + s.long ? 1 : 0) - Math.abs(v - s.from - s.long / 2) : 0
    }
    const now = [...at]
    for (let turn = 0; turn < now.length; turn++) for (let i = 0; i < now.length; i++) for (let j = i + 1; j < now.length; j++) {
      if (colors[i] === colors[j] || Math.abs(sizes[i].w - sizes[j].w) > 0.01 || Math.abs(sizes[i].d - sizes[j].d) > 0.01) continue
      if (fits(colors[i], now[j]) + fits(colors[j], now[i]) > fits(colors[i], now[i]) + fits(colors[j], now[j]) + 0.001) [now[i], now[j]] = [now[j], now[i]]
    }
    return { deep, now, sum: now.reduce((n, p, i) => n + fits(colors[i], p), 0) }
  })
  const best = tries[1].sum > tries[0].sum + 0.001 ? tries[1] : tries[0]
  best.now.forEach((p, i) => { at[i] = p })
  return { deep: best.deep, parts }
}

const BEHIND = 1.35 // how much further apart robots are from front to back: the name of one is seen over the head of the next

// cluster puts circles close together, the biggest in the middle, and says how big a circle around all is.
function cluster(rs: number[], gap: number, ratio = 1, deeper = 1): { r: number; at: { x: number; z: number }[] } {
  if (!rs.length) return { r: 0, at: [] } // no sessions yet
  const order = rs.map((_, i) => i).sort((a, b) => rs[b] - rs[a] || a - b)
  const put: { x: number; z: number; r: number; i: number }[] = []
  for (const i of order) {
    const r = rs[i]
    if (!put.length) { put.push({ x: 0, z: 0, r, i }); continue }
    const spots: { x: number; z: number }[] = []
    put.forEach((a, n) => {
      const ra = a.r + r + gap
      for (const [x, z] of [[1, 0], [-1, 0], [0, 1], [0, -1], [0.7071, 0.7071], [-0.7071, 0.7071], [0.7071, -0.7071], [-0.7071, -0.7071]]) spots.push({ x: a.x + x * ra, z: a.z + z * ra })
      for (const b of put.slice(n + 1)) { // where it touches both
        const rb = b.r + r + gap, dx = b.x - a.x, dz = b.z - a.z, d = Math.hypot(dx, dz)
        if (d > ra + rb || !d) continue
        const along = (ra * ra - rb * rb + d * d) / (2 * d), side = Math.sqrt(Math.max(0, ra * ra - along * along))
        for (const s of [side, -side]) spots.push({ x: a.x + (dx * along - dz * s) / d, z: a.z + (dz * along + dx * s) / d })
      }
    })
    // Around the middle of what is there, not around the first: else a second and a third stand left and right of it, in a row.
    const all = put.reduce((m, p) => m + p.r * p.r, 0), mx = all ? put.reduce((m, p) => m + p.x * p.r * p.r, 0) / all : 0, mz = all ? put.reduce((m, p) => m + p.z * p.r * p.r, 0) / all : 0
    let best = spots[0], least = Infinity
    for (const s of spots) {
      if (put.some((p) => Math.hypot(p.x - s.x, p.z - s.z) < p.r + r + gap - 1e-6)) continue
      const far = Math.hypot((s.x - mx) / Math.sqrt(ratio), (s.z - mz) * Math.sqrt(ratio)) + r - s.z * 0.002 - s.x * 0.001
      if (far < least) { least = far; best = s }
    }
    put.push({ ...best, r, i })
  }
  for (const p of put) p.z *= deeper
  // The smallest circle around them, near enough: go towards what sticks out most, less and less.
  const c = { x: 0, z: 0 }
  const out = () => put.reduce((m, p) => { const d = Math.hypot(p.x - c.x, p.z - c.z) + p.r; return d > m.d ? { d, p } : m }, { d: 0, p: put[0] })
  for (let k = 0.5; k > 0.0005; k *= 0.97) { const { p } = out(); c.x += (p.x - c.x) * k * 0.3; c.z += (p.z - c.z) * k * 0.3 }
  const at: { x: number; z: number }[] = []
  for (const p of put) at[p.i] = { x: p.x - c.x, z: p.z - c.z }
  return { r: put.length ? out().d : 0, at }
}

// bend lays writing along the front edge of a circle.
function bend(o: THREE.Mesh, r: number) {
  const { width, height } = (o.geometry as THREE.PlaneGeometry).parameters
  o.geometry.dispose()
  o.geometry = new THREE.PlaneGeometry(width, height, 32, 1)
  const p = o.geometry.getAttribute('position')
  for (let i = 0; i < p.count; i++) {
    const a = p.getX(i) / r, far = r - p.getY(i)
    p.setXYZ(i, Math.sin(a) * far, -Math.cos(a) * far, 0)
  }
}

type Disc = { o: THREE.Object3D; r: number }
const ROOM = 1.6 // a robot's circle

type View = { at: number[]; from: number[] }

export class Space {
  private readonly renderer: THREE.WebGLRenderer
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(38, 1, 0.1, 300)
  private readonly look: OrbitControls
  private readonly sizes: ResizeObserver
  private world = new THREE.Group()
  private bots = new Map<string, { o: THREE.Object3D; move: Pose; room: number; over?: string; at?: THREE.Vector3 }>() // over: whom it flies over. at: its place
  private floors: { x: number; z: number; y: number; r?: number; w?: number; d?: number }[] = []
  private readonly crowd = new Stroll()
  private ties: { l: THREE.Object3D; a: THREE.Object3D; b: THREE.Object3D }[] = [] // the lines on the floor from a fork to the one it is from
  hover = '' // the robot the mouse is on stands still, to be clicked
  private had = ''
  private frame = 0
  private last = 0
  private checked = 0
  private moved = false // by the user: then the view isn't changed any more
  private readonly host: HTMLElement
  private readonly place: (spots: Spot[], doors: Door[]) => void

  // place is told where the robots are, whenever that changes.
  constructor(host: HTMLElement, place: (spots: Spot[], doors: Door[]) => void) {
    this.host = host
    this.place = place
    this.renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'low-power' })
    this.renderer.setPixelRatio(Math.min(devicePixelRatio, 2))
    this.renderer.shadowMap.enabled = true
    this.renderer.shadowMap.type = THREE.PCFSoftShadowMap
    host.prepend(this.renderer.domElement)
    this.scene.add(new THREE.HemisphereLight(0xffffff, 0x8a7a5a, 1.7), this.world)
    const sun = new THREE.DirectionalLight(0xfff2d8, 2.2)
    sun.position.set(12, 22, 14)
    sun.castShadow = true
    sun.shadow.mapSize.set(2048, 2048)
    Object.assign(sun.shadow.camera, { left: -26, right: 26, top: 26, bottom: -26, far: 80 })
    this.scene.add(sun)
    this.look = new OrbitControls(this.camera, this.renderer.domElement)
    this.look.enableDamping = moving
    this.look.maxPolarAngle = 1.08 // flatter, and they would stand in front of each other
    // Like a map: dragging moves it, with the right button or a key held it turns.
    this.look.mouseButtons = { LEFT: THREE.MOUSE.PAN, MIDDLE: THREE.MOUSE.DOLLY, RIGHT: THREE.MOUSE.ROTATE }
    this.look.touches = { ONE: THREE.TOUCH.PAN, TWO: THREE.TOUCH.DOLLY_ROTATE }
    this.look.screenSpacePanning = false
    this.look.zoomToCursor = true
    this.look.minDistance = 5
    this.look.maxDistance = 90
    // A click alone moves nothing: it may be the one that ends lean, and then the view goes back.
    const el = this.renderer.domElement, by = { x: 0, y: 0 }
    const moves = () => { this.back = null; this.moved = true; this.goal = null; this.before = null }
    el.addEventListener('pointerdown', (e) => { by.x = e.clientX; by.y = e.clientY })
    el.addEventListener('pointermove', (e) => { if (e.buttons && Math.hypot(e.clientX - by.x, e.clientY - by.y) > 4) moves() })
    el.addEventListener('wheel', moves, { passive: true })
    this.sizes = new ResizeObserver(() => this.resize())
    this.sizes.observe(host)
    this.crowd.still = !Space.strolls()
    this.resize()
    this.frame = requestAnimationFrame(this.tick)
    void document.fonts.load('600 40px Rubik').then(() => { // names are painted once
      if (!this.had || !this.host.contains(this.renderer.domElement)) return
      const areas = JSON.parse(this.had) as Area[]
      this.had = ''
      this.show(areas)
    })
  }

  // waits are pairs of robots: the first goes on once the second is done.
  show(areas: Area[], waits = this.waits) {
    if (!model) { // a moment after the start
      const first = !this.early
      this.early = { areas, waits }
      if (first) void modelled.then(() => { if (this.early && this.host.contains(this.renderer.domElement)) this.show(this.early.areas, this.early.waits) })
      return
    }
    const now = JSON.stringify(areas), others = JSON.stringify(waits) !== JSON.stringify(this.waits)
    this.waits = waits
    if (now === this.had) { if (others) this.arch(); return }
    const plan = (all: Area[]) => JSON.stringify(all, function (this: object, k, v) { return k === 'kind' || k === 'model' || k === 'helpers' || k === 'name' && 'forks' in this ? undefined : v })
    const same = this.had && plan(JSON.parse(this.had) as Area[]) === plan(areas)
    this.had = now
    this.clear()
    this.laid = this.shape()
    this.edge = []
    if (this.round) {
      const discs = areas.map((a) => this.roundArea(a)), rs = discs.map((d) => d.r), shape = this.shape()
      // Of a few ways to lie, the one that fills the window best.
      const need = (c: ReturnType<typeof cluster>) => {
        const side = (of: (p: { x: number; z: number }, r: number) => number) => Math.max(...c.at.map((p, i) => of(p, rs[i])))
        return Math.max((side((p, r) => p.x + r) + side((p, r) => r - p.x)) / shape, side((p, r) => p.z + r) + side((p, r) => r - p.z))
      }
      const c = [0.4, 0.55, 0.7, 0.85, 1, 1.25, 1.6, 2].map((k) => cluster(rs, 0.3, k)).reduce((a, b) => (need(b) < need(a) - 0.01 ? b : a))
      discs.forEach((d, i) => { d.o.position.set(c.at[i].x, 0, c.at[i].z)
        this.world.add(d.o)
        for (let k = 0; k < 12; k++) this.edge.push(new THREE.Vector3(c.at[i].x + Math.sin(k * Math.PI / 6) * d.r, 0, c.at[i].z + Math.cos(k * Math.PI / 6) * d.r))
      })
    } else {
      const shown = areas.map((a) => this.area(a)), p = pack(shown.map((x) => x.size), 1.2, this.shape())
      shown.forEach((x, i) => {
        const { x: mx, z: mz } = p.at[i], { w, d } = x.size
        x.o.position.set(mx, 0, mz)
        this.world.add(x.o)
        for (const [sx, sz] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) this.edge.push(new THREE.Vector3(mx + sx * w / 2, 0, mz + sz * d / 2))
      })
    }
    this.world.updateMatrixWorld(true)
    this.arch()
    this.gather(areas)
    for (const b of this.bots.values()) this.edge.push(b.o.localToWorld(new THREE.Vector3(0, 2.55, 0)))
    this.bounds.setFromObject(this.world)
    if (this.back && this.bots.size) { // as you left it, once those are there that you looked at
      this.camera.position.fromArray(this.back.from)
      this.look.target.fromArray(this.back.at)
      this.look.update()
      this.camera.updateMatrixWorld()
      this.moved = true
    }
    if (!this.moved || !same && !this.inSight()) this.frameAll() // where you went stays
    this.draw(performance.now() / 1000)
  }

  // gather tells the crowd who is there and where it can walk.
  private gather(areas: Area[]) {
    const v = new THREE.Vector3(), actors: Actor[] = [], waits = new Set(this.waits.flat())
    this.floors = []
    const paths = new Map<string, Path>()
    this.world.traverse((o) => { const f = o.userData.floor as { r?: number; w?: number; d?: number; high: number } | undefined; if (f) { o.getWorldPosition(v); this.floors.push({ ...f, x: v.x, z: v.z, y: v.y + f.high }) }
      const p = o.userData.path as { key: string; at: [number, number][] } | undefined
      if (p && f) paths.set(p.key, { at: p.at.map(([x, z]) => ({ x: v.x + x, z: v.z + z })), on: on({ ...f, x: v.x, z: v.z }) }) })
    const add = (b: Bot, from: string, home: string) => {
      const o = this.bots.get(b.key)
      if (o) {
        o.at = o.o.position.clone()
        o.o.getWorldPosition(v)
        actors.push({ key: b.key, x: v.x, z: v.z, size: o.o.scale.x, kind: b.kind, name: b.name, model: b.model, from, home, pinned: waits.has(b.key) }) // a dotted line starts or ends at it
      }
      for (const h of b.helpers) { const d = this.bots.get(h); if (d) { d.over = b.key; d.at = d.o.position.clone() } }
      for (const f of b.forks) add(f, b.key, home)
    }
    for (const a of areas) for (const f of a.folders) for (const b of f.bots) add(b, '', f.key)
    this.crowd.set(actors, paths)
  }

  // floor is how high it is there, null beside everything; edge: that far from its rim.
  private floor(x: number, z: number, edge: number): number | null {
    let y: number | null = null
    for (const f of this.floors) if (on(f)(x, z, edge) && (y === null || f.y > y)) y = f.y
    return y
  }

  // stroll lets them walk about, or keeps them at their places.
  static strolls() { return moving && localStorage.getItem('space.stroll') !== 'no' }
  stroll(on: boolean) { localStorage.setItem('space.stroll', on ? 'yes' : 'no'); this.crowd.still = !on }

  private walked = 0
  private walk(t: number) {
    const dt = this.walked ? t - this.walked : 0
    this.walked = t
    this.crowd.held.clear()
    for (const k of [this.hover, this.leaned]) if (k) this.crowd.held.add(this.bots.get(k)?.over ?? k)
    if (dt > 0) this.crowd.go(dt)
    for (const [key, b] of this.bots) {
      const w = this.crowd.all.get(b.over ?? key)
      if (!w || !b.at) continue
      const x = b.at.x + w.x - w.a.x, z = b.at.z + w.z - w.a.z
      const here = this.floor(w.x, w.z, 0), home = this.floor(w.a.x, w.a.z, 0) ?? 0
      const y = b.at.y + (here ?? home) - home
      b.o.position.set(x, b.o.position.y + (y - b.o.position.y) * (dt ? Math.min(1, dt * 12) : 1), z)
    }
  }

  // tie lays each line between its two robots, wherever they are now.
  private tie() {
    for (const { l, a, b } of this.ties) {
      const dx = b.position.x - a.position.x, dz = b.position.z - a.position.z, long = Math.hypot(dx, dz) - 1.1
      l.visible = long > 0.05
      l.position.set((a.position.x + b.position.x) / 2, 0.03, (a.position.z + b.position.z) / 2)
      l.rotation.y = Math.atan2(dx, dz)
      l.scale.z = Math.max(0.05, long)
    }
  }

  private early: { areas: Area[]; waits: [string, string][] } | null = null
  private waits: [string, string][] = []
  private arcs = new THREE.Group() // apart from the world: they are not clicked, and take no room
  private flow: Move[] = []

  // arch draws a dotted line over everything from who waits to whom it waits for; the dots go that way.
  private arch() {
    this.dropArcs()
    for (const [a, b] of this.waits) {
      const from = this.bots.get(a)?.o, to = this.bots.get(b)?.o
      if (!from || !to) continue
      const p = from.getWorldPosition(new THREE.Vector3()), q = to.getWorldPosition(new THREE.Vector3())
      p.y += 1.5 * from.scale.y
      q.y += 2 * to.scale.y
      const flat = Math.hypot(q.x - p.x, q.z - p.z), mid = p.clone().lerp(q, 0.5)
      mid.y = Math.max(p.y, q.y) + 0.9 + flat * 0.55
      mid.x += (Math.abs(q.z - p.z) / (flat || 1)) * (1.1 + flat * 0.5) // one behind the other: around them, not over their faces
      const way = new THREE.QuadraticBezierCurve3(p, mid, q), long = way.getLength(), n = Math.max(5, Math.round(long / 0.3))
      const m = new THREE.MeshBasicMaterial({ color: SKY, depthTest: false, transparent: true })
      const dots = new THREE.InstancedMesh(new THREE.SphereGeometry(0.075, 12, 8), m, n), tip = new THREE.Mesh(new THREE.ConeGeometry(0.17, 0.34, 16), m)
      const end = way.getTangent(1)
      tip.position.copy(q)
      tip.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), end)
      dots.frustumCulled = false
      dots.renderOrder = tip.renderOrder = 5
      this.arcs.add(dots, tip)
      const at = new THREE.Matrix4(), v = new THREE.Vector3(), last = 1 - 0.3 / long
      this.flow.push((t) => {
        for (let i = 0; i < n; i++) {
          way.getPointAt((((i + t * 0.9) % n) / n) * last, v)
          dots.setMatrixAt(i, at.setPosition(v))
        }
        dots.instanceMatrix.needsUpdate = true
      })
    }
    this.scene.add(this.arcs)
  }

  private dropArcs() {
    for (const o of this.arcs.children as THREE.Mesh[]) { o.geometry.dispose(); (o.material as THREE.Material).dispose(); if (o instanceof THREE.InstancedMesh) o.dispose() }
    this.scene.remove(this.arcs)
    this.arcs = new THREE.Group()
    this.flow = []
  }

  // shape is how much wider than deep things should lie to fill the window, seen from above at an angle.
  // How wide it lies for how deep: a cluster also in a wide window, never a row. Seen from above and ahead, 1.3 looks like 1.8.
  private shape() { return Math.min(1.3, Math.max(0.6, this.camera.aspect * 1.4)) }
  private laid = 0 // for this shape

  private doors = new Map<string, { o: THREE.Object3D; tall: number; wide: number; name: boolean }>()
  private door(key: string, on: THREE.Object3D, x: number, y: number, z: number, tall: number, wide: number, name: boolean) {
    const o = new THREE.Object3D()
    o.position.set(x, y, z)
    on.add(o)
    this.doors.set(key, { o, tall, wide, name })
  }

  private disc(key: string, text: string, most: number, ink: string, on: Disc[], gap: number, edge: number, high: number, m: THREE.Material, deeper = 1, shares: Share[] = [], colors: string[] = []): Disc {
    const c = cluster(on.map((x) => x.r), gap, 1, deeper), o = new THREE.Group()
    const tall = Math.min(most, Math.max(0.36, c.r * 0.22)), name = text ? tall + 0.1 : 0 // small on a small one
    const r = Math.max(c.r, 1.2) + edge + name / 2
    if (shares.length > 1) {
      const from = settle(c.at, on.map((x) => x.r), name / 2, shares, colors)
      for (const s of slices(shares)) o.add(mesh(new THREE.CylinderGeometry(r, r, high, Math.max(6, Math.round(s.long * 12)), 1, false, from + s.at, s.long), paint(light(s.color)), 0, high / 2))
    } else o.add(mesh(new THREE.CylinderGeometry(r, r, high, 72), m, 0, high / 2))
    on.forEach((x, i) => { x.o.position.set(c.at[i].x, high, c.at[i].z - name / 2); o.add(x.o) })
    const at = r - tall / 2 - 0.12, w = writing(text, tall, at * 2, ink)
    const turn = w ? ((w.geometry as THREE.PlaneGeometry).parameters.width / 2 + tall * 0.6) / at : 0 // along the rim, after the name
    if (w) { bend(w, at); w.position.y = high + 0.012; o.add(w) }
    if (key) o.userData.path = { key, at: ringPath(r, turn) }
    if (key) this.door(key, o, Math.sin(turn) * at, high, Math.cos(turn) * at, tall, r * 2, !!text)
    o.userData.floor = { r, high }
    return { o, r }
  }

  private roundArea(a: Area): Disc {
    const base = new THREE.Color(a.color)
    const folders = a.folders.map((f) => this.disc(f.key, a.flat ? a.name : f.name, a.flat ? 0.72 : 0.62, '#1B2A41', f.bots.map((b) => this.family(b, b.color)), 0.05, 0.12, a.flat ? 0.3 : 0.16, paint(light(a.color)), BEHIND, a.shares, f.bots.map((b) => b.color)))
    return a.flat ? folders[0] : this.disc('', a.name, 0.8, '#FFFFFF', folders, 0.15, 0.2, 0.3, paint(base.clone().lerp(new THREE.Color(INK), 0.15)))
  }

  // A robot, and next to it on the same floor those that were forked from it, each with a line to the one it is from:
  // they are sessions like any other, only a bit smaller. What flies over a robot are its helpers.
  private family(b: Bot, color: string): { o: THREE.Object3D; size: Size; r: number } {
    const o = new THREE.Group(), all: { b: Bot; of: number }[] = [{ b, of: -1 }]
    const add = (b: Bot, of: number) => b.forks.forEach((f) => { all.push({ b: f, of }); add(f, all.length - 1) })
    add(b, 0)
    const p = pack(all.map(() => ({ w: WIDE, d: DEEP })), 0, 1.6)
    all.forEach((x, i) => {
      const at = p.at[i], z = at.z - 0.45, scale = i ? SMALL : 1 // its label is before it
      const r = robot(x.b.kind, color, this.bots.size, x.b.model)
      r.o.scale.setScalar(scale)
      r.o.position.set(at.x, 0.04, z)
      r.o.userData.key = x.b.key
      o.add(r.o)
      this.bots.set(x.b.key, { ...r, room: WIDE - 0.25 })
      this.drones(x.b, color, o, r.o.position, scale)
      if (x.of < 0) return
      const l = box(0.07, 0.03, 1, paint(color, 0.35))
      o.add(l)
      this.ties.push({ l, a: this.bots.get(all[x.of].b.key)!.o, b: r.o })
    })
    return { o, size: { w: p.w, d: p.d }, r: all.length > 1 ? Math.max(...p.at.map((a) => Math.hypot(a.x, a.z))) + ROOM : ROOM }
  }

  // The helpers of a robot fly over it like drones, with a rotor on the head. They take no room on the floor, so
  // nothing moves when they come and go.
  private drones(b: Bot, color: string, on: THREE.Object3D, by: THREE.Vector3, scale: number) {
    b.helpers.forEach((key, i) => {
      const spot = new THREE.Group(), n = this.bots.size, r = robot('think', color, n), [x, y] = PERCH[i]
      spot.position.set(by.x + x * scale, by.y + y * scale, by.z - 0.1)
      spot.scale.setScalar(0.36 * scale)
      spot.userData.key = key
      const blades = new THREE.Group(), m = paint(PAPER, 0.15)
      blades.add(rounded(1.7, 0.05, 0.2, 0.02, m), rounded(0.2, 0.05, 1.7, 0.02, m))
      blades.position.y = 2.1
      r.o.children[1].visible = false // the rotor is there instead of what it does
      r.o.add(mesh(new THREE.CylinderGeometry(0.06, 0.06, 0.4, 10), paint(INK), 0, 1.92), blades)
      spot.add(r.o)
      on.add(spot)
      // Only the robot sways, not the spot, or its label would too.
      this.bots.set(key, { o: spot, room: 1.5 * scale, move: (t) => {
        r.move(t)
        blades.rotation.y = t * 14
        r.o.position.set(Math.sin(t * 0.8 + n) * 0.25, Math.sin(t * 1.5 + n * 2) * 0.2, 0)
        r.o.rotation.z = Math.cos(t * 0.8 + n) * -0.08
      } })
    })
  }

  // A plate with things on it, and its name at the front.
  private plate(key: string, text: string, most: number, ink: string, on: { o: THREE.Object3D; size: Size }[], gap: number, edge: number, high: number, m: THREE.Material, ratio: number, shares: Share[] = [], colors: string[] = []) {
    const p = pack(on.map((x) => x.size), gap, ratio), o = new THREE.Group()
    const tall = Math.min(most, Math.max(0.38, p.w * 0.12)) // small on a small one
    const size = { w: Math.max(p.w, 2.4) + edge * 2, d: Math.max(p.d, 1) + edge * 2 + (text ? tall + 0.25 : 0) } // the name's room
    if (shares.length > 1) {
      const { deep, parts } = stripes(p.at, on.map((x) => x.size), text ? (tall + 0.25) / 2 : 0, size, shares, colors)
      for (const s of parts) {
        const mid = s.from + s.long / 2, m = paint(light(s.color))
        o.add(deep ? box(size.w, high, s.long * size.d, m, 0, high / 2, mid * size.d) : box(s.long * size.w, high, size.d, m, mid * size.w, high / 2))
      }
    } else o.add(rounded(size.w, high, size.d, Math.min(0.12, high / 2.2), m, 0, high / 2))
    on.forEach((x, i) => { x.o.position.set(p.at[i].x, high, p.at[i].z - (text ? (tall + 0.25) / 2 : 0)); o.add(x.o) })
    const name = writing(text, tall, size.w - 0.4, ink)
    name?.position.set(0, high + 0.012, size.d / 2 - tall / 2 - 0.16)
    if (name) o.add(name)
    const end = name ? (name.geometry as THREE.PlaneGeometry).parameters.width / 2 + tall * 0.6 : 0
    if (key) o.userData.path = { key, at: squarePath(size, text ? tall : 0) }
    if (key) this.door(key, o, Math.min(end, size.w / 2 - 0.3), high, size.d / 2 - tall / 2 - 0.16, tall, size.w, !!text)
    o.userData.floor = { ...size, high }
    return { o, size }
  }

  private area(a: Area) {
    const base = new THREE.Color(a.color)
    const ratio = Math.min(2, this.shape())
    const folders = a.folders.map((f) => this.plate(f.key, a.flat ? a.name : f.name, a.flat ? 0.72 : 0.62, '#1B2A41', f.bots.map((b) => this.family(b, b.color)), 0.2, a.flat ? 0.35 : 0.25, a.flat ? 0.3 : 0.16, paint(light(a.color)), ratio, a.shares, f.bots.map((b) => b.color)))
    if (a.flat) return folders[0]
    return this.plate('', a.name, 0.8, '#FFFFFF', folders, 0.4, 0.4, 0.3, paint(base.clone().lerp(new THREE.Color(INK), 0.15)), ratio)
  }

  // at is the session under a point of the window.
  at(x: number, y: number): string {
    const r = this.renderer.domElement.getBoundingClientRect(), ray = new THREE.Raycaster()
    ray.setFromCamera(new THREE.Vector2(((x - r.left) / r.width) * 2 - 1, 1 - ((y - r.top) / r.height) * 2), this.camera)
    for (const hit of ray.intersectObject(this.world, true)) {
      for (let o: THREE.Object3D | null = hit.object; o; o = o.parent) if (o.userData.key) return o.userData.key as string
      return ''
    }
    return ''
  }

  private edge: THREE.Vector3[] = [] // what has to be in sight to see everything
  private bounds = new THREE.Box3()
  private round = localStorage.getItem('space.round') !== 'no'

  // shapes makes the sections round, or square.
  shapes(round: boolean) {
    if (round === this.round) return
    this.round = round
    localStorage.setItem('space.round', round ? 'yes' : 'no')
    const areas = JSON.parse(this.had || '[]') as Area[]
    this.had = ''
    this.back = null
    this.moved = false
    this.show(areas)
  }

  private goal: { at: THREE.Vector3; far: number } | null = null // it is on its way there

  // Where you look from is kept for the next time. After a start the robots come bit by bit: until then it isn't kept anew.
  static kept(): View | null { try { return JSON.parse(localStorage.getItem('space.look2') ?? 'null') } catch { return null } }
  private back = Space.kept()
  private wrote = ''
  private readonly born = performance.now()
  private keep() {
    if (this.back) { if (performance.now() - this.born < 15_000) return; this.back = null }
    if (this.goal || this.before || !this.bots.size) return // on its way, or at a robot for a moment
    const round = (v: THREE.Vector3) => v.toArray().map((n) => Math.round(n * 100) / 100)
    const now = JSON.stringify(this.moved ? { at: round(this.look.target), from: round(this.camera.position) } : null)
    if (now !== this.wrote) localStorage.setItem('space.look2', this.wrote = now)
  }

  private inSight() {
    const v = new THREE.Vector3()
    return [...this.bots.values()].some((b) => { b.o.getWorldPosition(v).project(this.camera); return v.z < 1 && Math.abs(v.x) < 0.9 && Math.abs(v.y) < 0.9 })
  }

  private go(at: THREE.Vector3, far: number) {
    this.back = null
    this.moved = true
    this.goal = { at: at.clone().setY(0), far: Math.min(this.look.maxDistance, Math.max(this.look.minDistance, far)) }
  }

  // visit goes to a robot.
  visit(key: string) {
    const b = this.bots.get(key)
    if (b) this.go(b.o.getWorldPosition(new THREE.Vector3()), Math.min(22, this.look.getDistance()))
  }

  private before: { at: THREE.Vector3; far: number; moved: boolean } | null = null // where it looked from before lean

  private leaned = '' // it stands still meanwhile

  // lean goes up to a robot, with room around it and more below. leave goes back to where it was, unless the
  // view was moved by hand in between.
  lean(key: string) {
    const b = this.bots.get(key)
    if (!b) return
    this.leaned = key
    this.before ??= { at: this.goal?.at.clone() ?? this.look.target.clone(), far: this.goal?.far ?? this.look.getDistance(), moved: this.moved }
    const far = Math.min(this.before.far, 14 * b.o.getWorldScale(new THREE.Vector3()).x)
    const down = new THREE.Vector3(0, 0, far * 0.1).applyAxisAngle(new THREE.Vector3(0, 1, 0), this.look.getAzimuthalAngle())
    this.go(b.o.getWorldPosition(new THREE.Vector3()).add(down), far)
  }

  leave() {
    this.leaned = ''
    const b = this.before
    this.before = null
    if (!b) return
    this.go(b.at, b.far)
    this.moved = b.moved
  }

  // still says that it isn't on its way anywhere.
  get still() { return !this.goal }

  // nearer than 1 comes closer; x and z go sideways and ahead, in parts of what is in sight; turn is an angle.
  step(by: { nearer?: number; x?: number; z?: number; turn?: number }) {
    this.before = null
    this.move(by)
  }

  private move({ nearer = 1, x = 0, z = 0, turn = 0 }) {
    const from = this.goal ?? { at: this.look.target, far: this.look.getDistance() }, a = this.look.getAzimuthalAngle()
    const by = new THREE.Vector3(x, 0, z).multiplyScalar(from.far).applyAxisAngle(new THREE.Vector3(0, 1, 0), a)
    if (turn) {
      this.back = null
      this.moved = true
      const off = this.camera.position.clone().sub(this.look.target).applyAxisAngle(new THREE.Vector3(0, 1, 0), turn)
      this.camera.position.copy(this.look.target).add(off)
    } else this.go(from.at.clone().add(by), from.far * nearer)
  }

  // shift moves what is in sight by so many pixels.
  shift(x: number, y: number) {
    const k = (2 * Math.tan((this.camera.fov * Math.PI) / 360)) / this.renderer.domElement.clientHeight
    this.move({ x: -x * k, z: (-y * k) / Math.max(0.3, Math.cos(this.look.getPolarAngle())) })
  }

  // follow takes the camera a bit closer to its goal, and never lets the floor out of sight.
  private follow() {
    const t = this.look.target, was = t.clone()
    if (this.goal) {
      const k = moving ? 0.2 : 1, far = this.look.getDistance()
      t.lerp(this.goal.at, k)
      const off = this.camera.position.clone().sub(was).setLength(far + (this.goal.far - far) * k)
      this.camera.position.copy(t).add(off)
      if (t.distanceTo(this.goal.at) < 0.02 && Math.abs(far - this.goal.far) < 0.05) this.goal = null
    }
    if (this.bounds.isEmpty()) return
    const at = t.clone()
    t.clamp(this.bounds.min, this.bounds.max)
    t.y = 0
    this.camera.position.add(t.clone().sub(at))
  }

  // reset shows everything again.
  reset() {
    this.back = null
    this.moved = false
    this.before = null
    this.frameAll()
  }

  end() {
    cancelAnimationFrame(this.frame)
    this.sizes.disconnect()
    this.look.dispose()
    this.clear()
    this.renderer.dispose()
    this.renderer.forceContextLoss()
    this.renderer.domElement.remove()
  }

  // frameAll goes just so far away that everything fits.
  private frameAll() {
    const b = new THREE.Box3().setFromObject(this.world)
    if (b.isEmpty()) return
    this.goal = null
    const v = new THREE.Vector3(), mid = b.getCenter(new THREE.Vector3())
    const low = -0.84, high = 0.93 // the buttons are below
    const see = (far: number) => {
      this.look.target.set(mid.x, 0, mid.z)
      this.camera.position.set(mid.x, far * 0.72, mid.z + far * 0.7)
      this.camera.lookAt(this.look.target)
      this.camera.updateMatrixWorld()
      return this.edge.map((p) => v.copy(p).project(this.camera).clone())
    }
    let best = 88
    for (let round = 0; round < 4; round++) {
      let near = 6, far = 88
      for (let i = 0; i < 12; i++) { const at = (near + far) / 2; if (see(at).every((p) => p.z < 1 && Math.abs(p.x) < 0.95 && p.y < high && p.y > low)) far = at; else near = at }
      best = Math.max(far, 11)
      // What is near looks bigger, so the middle of the floor isn't the middle of the picture: move there, and it may come closer.
      const ys = see(best).map((p) => p.y), off = (Math.max(...ys) + Math.min(...ys) - high - low) / 2
      if (Math.abs(off) < 0.01) break
      mid.z -= off * best * Math.tan(THREE.MathUtils.degToRad(this.camera.fov / 2)) / 0.72
    }
    see(best)
    this.look.update()
  }

  private resize() {
    const w = this.host.clientWidth, h = this.host.clientHeight
    if (!w || !h) return
    this.renderer.setSize(w, h)
    this.camera.aspect = w / h
    this.camera.updateProjectionMatrix()
    if (this.had && Math.abs(Math.log(this.shape() / this.laid)) > 0.25) { // lay it out anew
      const areas = JSON.parse(this.had) as Area[]
      this.had = ''
      this.show(areas)
      return
    }
    if (!this.moved) this.frameAll()
    this.draw(performance.now() / 1000)
  }

  private readonly tick = (now: number) => {
    this.frame = requestAnimationFrame(this.tick) // the browser stops these while the window is hidden
    if (now - this.last < FRAME - 2) return
    this.last = now
    this.follow()
    this.look.update()
    this.draw(now / 1000)
    if (now - this.checked > 500) { this.checked = now; this.keep() }
  }

  private draw(t: number) {
    if (moving) this.walk(t)
    this.tie()
    for (const [key, b] of this.bots) b.move(moving ? t : 1.3, this.crowd.all.get(key))
    for (const f of this.flow) f(moving ? t : 0)
    this.renderer.render(this.scene, this.camera)
    const w = this.host.clientWidth, h = this.host.clientHeight, v = new THREE.Vector3()
    const tall = h / 2 / Math.tan(THREE.MathUtils.degToRad(this.camera.fov / 2)) // pixels of one unit, one unit away
    const spots: Spot[] = []
    for (const [key, b] of this.bots) {
      const size = b.o.scale.z
      b.o.getWorldPosition(v)
      const top = v.clone().setY(v.y + 1.85 * size).project(this.camera)
      v.z += size * 0.5
      const far = v.distanceTo(this.camera.position)
      v.project(this.camera)
      const x = ((v.x + 1) / 2) * w, y = ((1 - v.y) / 2) * h, half = (tall / far) * 0.68 * size, mid = ((top.x + 1) / 2) * w
      spots.push({ key, x, y, far: v.z > 1 ? Infinity : far, room: (tall / far) * b.room, body: { l: Math.min(x, mid) - half, r: Math.max(x, mid) + half, t: ((1 - top.y) / 2) * h, b: y - 3 }, say: this.crowd.all.get(key)?.say || undefined })
    }
    const doors = [...this.doors].map(([key, d]): Door => {
      d.o.getWorldPosition(v)
      const far = v.distanceTo(this.camera.position)
      v.project(this.camera)
      return { key, x: ((v.x + 1) / 2) * w, y: ((1 - v.y) / 2) * h, size: (tall / far) * d.tall, wide: (tall / far) * d.wide, name: d.name, far: v.z > 1 ? Infinity : far }
    })
    this.place(spots, doors)
  }

  private clear() {
    this.world.traverse((o) => {
      const m = o as THREE.Mesh
      m.geometry?.dispose()
      for (const x of [m.material].flat()) { (x as THREE.MeshBasicMaterial | undefined)?.map?.dispose(); x?.dispose() }
    })
    this.scene.remove(this.world)
    this.world = new THREE.Group()
    this.scene.add(this.world)
    this.bots.clear()
    this.ties = []
    this.doors.clear()
    this.dropArcs()
  }
}
