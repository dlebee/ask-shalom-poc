// The 3D scene, one area inside the other: an agent, its folders, and in those a robot for each session, with the
// smaller robots of its forks flying over it. Above a robot is what it is doing.
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { RoundedBoxGeometry } from 'three/addons/geometries/RoundedBoxGeometry.js'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import glb from './shalom-robot.glb?url&inline'
import type { Kind } from './doing'

export type Bot = { key: string; color: string; kind: Kind; forks: Bot[] }
export type Folder = { key: string; name: string; bots: Bot[] }
export type Area = { key: string; name: string; color: string; flat?: boolean; folders: Folder[] }
// An area that is flat is one folder by itself.
// Where a robot is in the window, in pixels: its label belongs at x, y; body is what shouldn't be covered.
export type Spot = { key: string; x: number; y: number; far: number; room: number; body: Box }
export type Box = { l: number; t: number; r: number; b: number }

const GOLD = 0xe0a93b, SKY = 0x5b9bd0, OLIVE = 0x7f9648, EMBER = 0xb5483a, PAPER = 0xfaf7f0, INK = 0x1b2a41
const WIDE = 3, DEEP = 3.5 // the room of a robot
const SMALL = 0.52 // a fork, next to the one it came from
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

// What floats above the desk, and how it moves. t is in seconds.
function sign(kind: Kind): { o: THREE.Object3D; move: Move } {
  const o = new THREE.Group()
  const dots = (color: number, n = 3) => Array.from({ length: n }, (_, i) => {
    const d = mesh(new THREE.SphereGeometry(0.09, 16, 12), paint(color, 0.5), (i - (n - 1) / 2) * 0.3)
    o.add(d)
    return d
  })
  switch (kind) {
    case 'write': { // lines that fill up
      const lines = [0, 1, 2].map((i) => {
        const shape = new THREE.BoxGeometry(0.9, 0.09, 0.05)
        shape.translate(0.45, 0, 0)
        const l = mesh(shape, paint(i === 1 ? SKY : PAPER, 0.4), -0.45, 0.2 - i * 0.2)
        o.add(l)
        return l
      })
      return { o, move: (t) => lines.forEach((l, i) => { l.scale.x = Math.max(0.03, Math.min(1, ((t * 0.8) % 4) - i)) }) }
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
    case 'run': { // a gear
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
    case 'test': { // checks that light up one by one
      const cubes = [0, 1, 2, 3].map((i) => { const c = box(0.18, 0.18, 0.18, paint(OLIVE, 0.1), (i - 1.5) * 0.27); o.add(c); return c })
      return { o, move: (t) => cubes.forEach((c, i) => { (c.material as THREE.MeshStandardMaterial).emissiveIntensity = (t * 2) % 5 > i ? 0.9 : 0.05 }) }
    }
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
    case 'think': {
      const d = dots(SKY)
      return { o, move: (t) => d.forEach((x, i) => { x.position.y = Math.max(0, Math.sin(t * 3 - i * 0.7)) * 0.2 }) }
    }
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
function robot(kind: Kind, color: string, at: number): { o: THREE.Group; move: Move } {
  const o = new THREE.Group(), own = model!.clone()
  const asleep = kind === 'asleep', off = asleep || kind === 'idle'
  const shell = paint(asleep ? new THREE.Color(color).lerp(new THREE.Color(0x8a8f98), 0.65) : color)
  shell.metalness = 0.15
  shell.roughness = 0.4
  const eye = kind === 'wait' ? GOLD : kind === 'failed' ? EMBER : off ? OLIVE : SKY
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
  o.add(own)
  const above = sign(kind)
  above.o.position.set(0, 2.3, 0)
  o.add(above.o)
  if (kind === 'wait') arms[1].scale.setScalar(1.45) // to be seen beside that head
  if (asleep) { head.rotation.x = 0.3; head.position.y -= 0.06; for (const e of eyes) e.scale.y = open * 0.12 }
  return {
    o, move: (t) => {
      t += at * 1.7 // not all in step
      above.move(t)
      if (asleep) { body.position.y = -0.06 + Math.sin(t * 1.1) * 0.012; return }
      body.position.y = 0.06 + Math.sin(t * 2) * 0.035
      const blink = t % 4.3 < 0.12 ? 0.1 : 1
      for (const e of eyes) e.scale.y = open * blink
      if (kind === 'idle') { head.rotation.y = Math.sin(t * 0.6) * 0.3; return }
      if (kind === 'wait') { arms[1].rotation.z = 1.35 + Math.sin(t * 6) * 0.25; return }
      if (kind === 'failed') { head.rotation.z = 0.16; return }
      arms.forEach((a, i) => { a.rotation.x = -1.1 + Math.sin(t * 7 + i * Math.PI) * 0.25 })
      head.rotation.y = Math.sin(t * 1.3) * 0.14
      chest.scale.setScalar(0.75 + Math.abs(Math.sin(t * 2.2)) * 0.35)
    },
  }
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
  private bots = new Map<string, { o: THREE.Object3D; move: Move; room: number }>()
  private had = ''
  private frame = 0
  private last = 0
  private checked = 0
  private moved = false // by the user: then the view isn't changed any more
  private readonly host: HTMLElement
  private readonly place: (spots: Spot[]) => void

  // place is told where the robots are, whenever that changes.
  constructor(host: HTMLElement, place: (spots: Spot[]) => void) {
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
    const plan = (all: Area[]) => JSON.stringify(all, (k, v) => (k === 'kind' ? undefined : v))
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
    for (const b of this.bots.values()) this.edge.push(b.o.localToWorld(new THREE.Vector3(0, b.o.scale.x < 1 ? 3.4 : 2.55, 0)))
    this.bounds.setFromObject(this.world).expandByVector(new THREE.Vector3(4, 0, 4)) // those that fly are seen over the floor behind them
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

  private disc(text: string, most: number, ink: string, on: Disc[], gap: number, edge: number, high: number, m: THREE.Material, deeper = 1): Disc {
    const c = cluster(on.map((x) => x.r), gap, 1, deeper), o = new THREE.Group()
    const tall = Math.min(most, Math.max(0.36, c.r * 0.22)), name = text ? tall + 0.1 : 0 // small on a small one
    const r = Math.max(c.r, 1.2) + edge + name / 2
    o.add(mesh(new THREE.CylinderGeometry(r, r, high, 72), m, 0, high / 2))
    on.forEach((x, i) => { x.o.position.set(c.at[i].x, high, c.at[i].z - name / 2); o.add(x.o) })
    const at = r - tall / 2 - 0.12, w = writing(text, tall, at * 2, ink)
    if (w) { bend(w, at); w.position.y = high + 0.012; o.add(w) }
    return { o, r }
  }

  private roundArea(a: Area): Disc {
    const base = new THREE.Color(a.color)
    const folders = a.folders.map((f) => this.disc(a.flat ? a.name : f.name, a.flat ? 0.72 : 0.62, '#1B2A41', f.bots.map((b) => this.family(b, b.color)), 0.05, 0.12, a.flat ? 0.3 : 0.16, paint(base.clone().lerp(new THREE.Color(PAPER), 0.62)), BEHIND))
    return a.flat ? folders[0] : this.disc(a.name, 0.8, '#FFFFFF', folders, 0.15, 0.2, 0.3, paint(base.clone().lerp(new THREE.Color(INK), 0.15)))
  }

  // A robot, and flying over it like drones those that were forked from it, with theirs further out. They have no
  // floor of their own: that would look like another section.
  private family(b: Bot, color: string): { o: THREE.Object3D; size: Size; r: number } {
    const o = new THREE.Group(), z = -0.45 // its label is before it
    const put = (b: Bot, x: number, y: number, z: number, scale: number, room: number) => {
      const spot = new THREE.Group(), n = this.bots.size, r = robot(b.kind, color, n), flies = y > 1
      let blades: THREE.Object3D | null = null
      if (flies) { // a rotor on its head, and what it is doing over that
        blades = new THREE.Group()
        const m = paint(PAPER, 0.15)
        blades.add(rounded(1.5, 0.04, 0.17, 0.018, m), rounded(0.17, 0.04, 1.5, 0.018, m))
        blades.position.y = 2.1
        r.o.add(mesh(new THREE.CylinderGeometry(0.05, 0.05, 0.4, 10), paint(INK), 0, 1.92), blades)
        r.o.children[1].position.y += 0.75
      }
      spot.position.set(x, y, z)
      spot.scale.setScalar(scale)
      spot.userData.key = b.key
      spot.add(r.o)
      o.add(spot)
      // Only the robot sways, not the spot, or its label would too.
      this.bots.set(b.key, { o: spot, room, move: (t) => {
        r.move(t)
        if (!blades) return
        blades.rotation.y = t * (b.kind === 'asleep' ? 1.5 : 14)
        r.o.position.set(Math.sin(t * 0.8 + n) * 0.16, Math.sin(t * 1.5 + n * 2) * 0.12, 0)
        r.o.rotation.z = Math.cos(t * 0.8 + n) * -0.06
      } })
      return new THREE.Vector3(x, y, z)
    }
    const all: { b: Bot; of: number; deep: number }[] = []
    const add = (b: Bot, of: number, deep: number) => b.forks.forEach((f) => { all.push({ b: f, of, deep }); add(f, all.length - 1, deep + 1) })
    add(b, -1, 0)
    const home = put(b, 0, 0.04, z, 1, 2.75), at: THREE.Vector3[] = []
    all.forEach((f, i) => {
      // Over its right shoulder, its left, then further out; every four fly higher.
      const side = i % 2 ? -1 : 1, col = Math.floor(i / 2) % 2, row = Math.floor(i / 4)
      const me = put(f.b, side * (1.5 + col * 1.75), 2.6 - col * 0.5 + row * 1.9, z - 0.2, f.deep ? 0.44 : SMALL, 1.75)
      at.push(me)
      const from = (at[f.of] ?? home).clone().setY(f.of < 0 ? 1.5 : at[f.of].y + 0.4), to = me.clone().setY(me.y + 0.4), way = to.clone().sub(from), long = way.length()
      const thread = new THREE.Mesh(new THREE.CylinderGeometry(0.025, 0.025, long, 8), new THREE.MeshBasicMaterial({ color, transparent: true, opacity: 0.55 }))
      thread.position.copy(from).addScaledVector(way, 0.5)
      thread.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), way.normalize())
      thread.raycast = () => {} // it isn't clicked
      o.add(thread)
    })
    const far = 0.95, right = Math.max(WIDE / 2, ...at.map((p) => p.x + far)), left = Math.max(WIDE / 2, ...at.map((p) => far - p.x)), front = Math.max(0, ...at.map((p) => p.z - z))
    const x = (right - left) / 2, mid = front / 2
    for (const c of o.children) { c.position.x -= x; c.position.z -= mid }
    const r = Math.max(Math.hypot(x, mid) + ROOM, ...at.map((p) => Math.hypot(p.x - x, p.z - z - mid) + far))
    return { o, size: { w: left + right, d: DEEP + front }, r: at.length ? r : ROOM }
  }

  // A plate with things on it, and its name at the front.
  private plate(text: string, most: number, ink: string, on: { o: THREE.Object3D; size: Size }[], gap: number, edge: number, high: number, m: THREE.Material, ratio: number) {
    const p = pack(on.map((x) => x.size), gap, ratio), o = new THREE.Group()
    const tall = Math.min(most, Math.max(0.38, p.w * 0.12)) // small on a small one
    const size = { w: Math.max(p.w, 2.4) + edge * 2, d: Math.max(p.d, 1) + edge * 2 + (text ? tall + 0.25 : 0) } // the name's room
    o.add(rounded(size.w, high, size.d, Math.min(0.12, high / 2.2), m, 0, high / 2))
    on.forEach((x, i) => { x.o.position.set(p.at[i].x, high, p.at[i].z - (text ? (tall + 0.25) / 2 : 0)); o.add(x.o) })
    const name = writing(text, tall, size.w - 0.4, ink)
    name?.position.set(0, high + 0.012, size.d / 2 - tall / 2 - 0.16)
    if (name) o.add(name)
    return { o, size }
  }

  private area(a: Area) {
    const base = new THREE.Color(a.color)
    const ratio = Math.min(2, this.shape())
    const folders = a.folders.map((f) => this.plate(a.flat ? a.name : f.name, a.flat ? 0.72 : 0.62, '#1B2A41', f.bots.map((b) => this.family(b, b.color)), 0.2, a.flat ? 0.35 : 0.25, a.flat ? 0.3 : 0.16, paint(base.clone().lerp(new THREE.Color(PAPER), 0.62)), ratio))
    if (a.flat) return folders[0]
    return this.plate(a.name, 0.8, '#FFFFFF', folders, 0.4, 0.4, 0.3, paint(base.clone().lerp(new THREE.Color(INK), 0.15)), ratio)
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

  // seen is the place on the floor that is in the same spot of the picture as a robot, which may fly.
  private seen(b: { o: THREE.Object3D }) {
    const p = b.o.getWorldPosition(new THREE.Vector3()), d = this.look.target.clone().sub(this.camera.position)
    return p.addScaledVector(d, p.y / Math.max(0.1, -d.y)).setY(0)
  }

  // visit goes to a robot.
  visit(key: string) {
    const b = this.bots.get(key)
    if (b) this.go(this.seen(b), Math.min(22, this.look.getDistance()))
  }

  private before: { at: THREE.Vector3; far: number; moved: boolean } | null = null // where it looked from before lean

  // lean goes up to a robot, with room around it and more below. leave goes back to where it was, unless the
  // view was moved by hand in between.
  lean(key: string) {
    const b = this.bots.get(key)
    if (!b) return
    this.before ??= { at: this.goal?.at.clone() ?? this.look.target.clone(), far: this.goal?.far ?? this.look.getDistance(), moved: this.moved }
    const up = b.o.getWorldPosition(new THREE.Vector3()).y / Math.max(0.3, Math.cos(this.look.getPolarAngle())) // one that flies is that much nearer than the floor
    const far = Math.min(this.before.far, 14 * b.o.getWorldScale(new THREE.Vector3()).x + up)
    const down = new THREE.Vector3(0, 0, far * 0.1).applyAxisAngle(new THREE.Vector3(0, 1, 0), this.look.getAzimuthalAngle())
    this.go(this.seen(b).add(down), far)
  }

  leave() {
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
    for (const b of this.bots.values()) b.move(moving ? t : 1.3)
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
      spots.push({ key, x, y, far: v.z > 1 ? Infinity : far, room: (tall / far) * b.room, body: { l: Math.min(x, mid) - half, r: Math.max(x, mid) + half, t: ((1 - top.y) / 2) * h, b: y - 3 } })
    }
    this.place(spots)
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
    this.dropArcs()
  }
}
