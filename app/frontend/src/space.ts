// The 3D scene: an island for each agent, a desk for each session, and above it what it is doing.
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import type { Kind } from './doing'

export type Desk = { key: string; kind: Kind }
export type Island = { key: string; color: string; desks: Desk[] }

const GOLD = 0xe0a93b, SKY = 0x5b9bd0, OLIVE = 0x7f9648, EMBER = 0xb5483a, PAPER = 0xfaf7f0, INK = 0x1b2a41
const GAP = 3.4, ROW = 4.3 // from desk to desk, and to those behind
const moving = !matchMedia('(prefers-reduced-motion: reduce)').matches
const FRAME = 1000 / 30

const paint = (color: THREE.ColorRepresentation, glow = 0) => new THREE.MeshStandardMaterial({ color, roughness: 0.65, emissive: color, emissiveIntensity: glow })
function mesh(shape: THREE.BufferGeometry, m: THREE.Material, x = 0, y = 0, z = 0) {
  const o = new THREE.Mesh(shape, m)
  o.position.set(x, y, z)
  o.castShadow = o.receiveShadow = true
  return o
}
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

// A desk with a screen, and somebody at it.
function desk(kind: Kind, color: string, at: number): { o: THREE.Group; move: Move } {
  const o = new THREE.Group()
  const off = kind === 'idle' || kind === 'asleep'
  const wood = paint(0xd8c7a3), skin = paint(kind === 'asleep' ? new THREE.Color(color).lerp(new THREE.Color(0x888888), 0.6) : color)
  o.add(box(1.5, 0.08, 0.7, wood, 0, 0.72, 0.1))
  for (const x of [-0.66, 0.66]) o.add(box(0.08, 0.7, 0.6, wood, x, 0.35, 0.1))
  const screen = paint(off ? 0x2a384c : kind === 'wait' ? GOLD : kind === 'failed' ? EMBER : SKY, off ? 0 : 0.55)
  o.add(box(0.78, 0.48, 0.05, paint(INK), 0, 1.06, 0.32), box(0.7, 0.4, 0.02, screen, 0, 1.06, 0.29), box(0.08, 0.14, 0.08, paint(INK), 0, 0.8, 0.32))
  const who = new THREE.Group()
  who.add(mesh(new THREE.CapsuleGeometry(0.24, 0.36, 6, 18), skin, 0, 0.62))
  const head = mesh(new THREE.SphereGeometry(0.21, 24, 18), skin, 0, 1.18)
  const hands = [-0.24, 0.24].map((x) => mesh(new THREE.SphereGeometry(0.075, 14, 10), skin, x, 0.82, 0.42))
  who.add(head, ...hands)
  who.position.z = -0.62
  o.add(who)
  const above = sign(kind)
  above.o.position.set(0, 1.95, -0.2)
  above.o.rotation.y = Math.PI // it faces the front, as the one at the desk has the back to it
  o.add(above.o)
  if (kind === 'asleep') { head.position.set(0, 1.0, 0.2) }
  o.rotation.y = Math.PI
  return {
    o, move: (t) => {
      t += at * 1.7 // not all in step
      above.move(t)
      if (off) { who.scale.y = 1 + Math.sin(t * 1.2) * 0.012; return }
      if (kind !== 'wait' && kind !== 'failed') hands.forEach((h, i) => { h.position.y = 0.82 + Math.max(0, Math.sin(t * 9 + i * Math.PI)) * 0.06 })
      head.rotation.x = 0
      head.position.y = 1.18 + Math.sin(t * 2) * 0.012
    },
  }
}

export class Space {
  private readonly renderer: THREE.WebGLRenderer
  private readonly scene = new THREE.Scene()
  private readonly camera = new THREE.PerspectiveCamera(38, 1, 0.1, 300)
  private readonly look: OrbitControls
  private readonly sizes: ResizeObserver
  private world = new THREE.Group()
  private desks = new Map<string, { o: THREE.Object3D; move: Move }>()
  private heads = new Map<string, THREE.Object3D>() // where the islands' names are
  private had = ''
  private frame = 0
  private last = 0
  private moved = false // by the user: then the view isn't changed any more
  private readonly host: HTMLElement
  private readonly place: (key: string, x: number, y: number, far: number, room: number) => void

  // place is told where each label belongs, in pixels.
  constructor(host: HTMLElement, place: (key: string, x: number, y: number, far: number, room: number) => void) {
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
    Object.assign(sun.shadow.camera, { left: -30, right: 30, top: 30, bottom: -30, far: 80 })
    this.scene.add(sun)
    this.look = new OrbitControls(this.camera, this.renderer.domElement)
    this.look.enableDamping = moving
    this.look.maxPolarAngle = 1.35
    this.look.minDistance = 5
    this.look.maxDistance = 90
    this.look.addEventListener('start', () => { this.moved = true })
    this.sizes = new ResizeObserver(() => this.resize())
    this.sizes.observe(host)
    this.resize()
    this.frame = requestAnimationFrame(this.tick)
  }

  show(islands: Island[]) {
    const now = JSON.stringify(islands)
    if (now === this.had) return
    const layout = islands.map((i) => `${i.key}:${i.desks.length}`).join()
    const before = this.had && (JSON.parse(this.had) as Island[]).map((i) => `${i.key}:${i.desks.length}`).join()
    this.had = now
    this.clear()
    const sizes = islands.map((i) => {
      const cols = Math.max(1, Math.ceil(Math.sqrt(i.desks.length * 1.4)))
      return { cols, w: cols * GAP + 0.8, d: Math.max(1, Math.ceil(i.desks.length / cols)) * ROW + 0.4 }
    })
    // Rows of islands, about as wide as the window's shape asks for.
    const area = sizes.reduce((a, s) => a + (s.w + 2) * (s.d + 2), 0)
    const wide = Math.max(Math.sqrt(area * 1.7), ...sizes.map((s) => s.w))
    let x = 0, z = 0, deep = 0, right = 0
    islands.forEach((island, n) => {
      const { cols, w, d } = sizes[n]
      if (x > 0 && x + w > wide) { x = 0; z += deep + 2; deep = 0 }
      const g = new THREE.Group()
      g.position.set(x + w / 2, 0, z + d / 2)
      const top = new THREE.Color(island.color)
      g.add(box(w, 0.35, d, paint(top.clone().lerp(new THREE.Color(PAPER), 0.4)), 0, -0.2), box(w + 0.25, 0.25, d + 0.25, paint(top), 0, -0.45))
      island.desks.forEach((s, i) => {
        const k = desk(s.kind, island.color, i)
        const row = Math.floor(i / cols), inRow = Math.min(cols, island.desks.length - row * cols)
        k.o.position.set(((i % cols) - (inRow - 1) / 2) * GAP, 0, (row + 0.5) * ROW - d / 2 - 0.1)
        k.o.userData.key = s.key
        g.add(k.o)
        this.desks.set(s.key, k)
      })
      const head = new THREE.Object3D()
      head.position.set(0, -0.2, d / 2 + 0.25)
      g.add(head)
      this.heads.set(island.key, head)
      this.world.add(g)
      x += w + 2
      right = Math.max(right, x - 2)
      deep = Math.max(deep, d)
    })
    this.world.position.set(-right / 2, 0, -(z + deep) / 2)
    if (!this.moved || layout !== before) this.frameAll()
    this.draw(performance.now() / 1000)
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

  // reset shows everything again.
  reset() {
    this.moved = false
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
    b.min.x -= 0.3; b.max.x += 0.3; b.max.z += 1.6 // names
    const { min, max } = b, v = new THREE.Vector3(), mid = b.getCenter(new THREE.Vector3())
    this.look.target.set(mid.x, 0, mid.z)
    const fits = (far: number) => {
      this.camera.position.set(mid.x, far * 0.72, mid.z + far * 0.7)
      this.camera.lookAt(this.look.target)
      this.camera.updateMatrixWorld()
      return [min.x, max.x].every((x) => [min.z, max.z].every((z) => [0, max.y].every((y) => {
        v.set(x, y, z).project(this.camera)
        return v.z < 1 && Math.abs(v.x) < 0.96 && Math.abs(v.y) < 0.88
      })))
    }
    let near = 6, far = 88
    for (let i = 0; i < 12; i++) { const at = (near + far) / 2; if (fits(at)) far = at; else near = at }
    fits(Math.max(far, 11))
    this.look.update()
  }

  private resize() {
    const w = this.host.clientWidth, h = this.host.clientHeight
    if (!w || !h) return
    this.renderer.setSize(w, h)
    this.camera.aspect = w / h
    this.camera.updateProjectionMatrix()
    if (!this.moved) this.frameAll()
    this.draw(performance.now() / 1000)
  }

  private readonly tick = (now: number) => {
    this.frame = requestAnimationFrame(this.tick) // the browser stops these while the window is hidden
    if (now - this.last < FRAME - 2) return
    this.last = now
    this.look.update()
    this.draw(now / 1000)
  }

  private draw(t: number) {
    for (const d of this.desks.values()) d.move(moving ? t : 1.3)
    this.renderer.render(this.scene, this.camera)
    const w = this.host.clientWidth, h = this.host.clientHeight, v = new THREE.Vector3()
    const tall = h / 2 / Math.tan(THREE.MathUtils.degToRad(this.camera.fov / 2)) // pixels of one unit, one unit away
    const tell = (key: string, o: THREE.Object3D, front: number) => {
      o.getWorldPosition(v)
      v.z += front
      const far = v.distanceTo(this.camera.position)
      v.project(this.camera)
      this.place(key, ((v.x + 1) / 2) * w, ((1 - v.y) / 2) * h, v.z > 1 ? Infinity : far, (tall / far) * (GAP - 0.25))
    }
    for (const [key, d] of this.desks) tell(key, d.o, 1.15)
    for (const [key, o] of this.heads) tell(key, o, 0)
  }

  private clear() {
    this.world.traverse((o) => {
      const m = o as THREE.Mesh
      m.geometry?.dispose()
      for (const x of [m.material].flat()) x?.dispose()
    })
    this.scene.remove(this.world)
    this.world = new THREE.Group()
    this.scene.add(this.world)
    this.desks.clear()
    this.heads.clear()
  }
}
