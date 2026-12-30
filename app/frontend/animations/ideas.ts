// Signs that aren't in the app: ideas to look at first.
import * as THREE from 'three'

const GOLD = 0xe0a93b, OLIVE = 0x7f9648, PAPER = 0xfaf7f0, INK = 0x1b2a41
const paint = (color: number, glow = 0) => new THREE.MeshStandardMaterial({ color, roughness: 0.6, emissive: color, emissiveIntensity: glow })
const ease = (k: number) => { const x = Math.min(1, Math.max(0, k)); return x * x * (3 - 2 * x) }
type Sign = { o: THREE.Object3D; move: (t: number) => void }

// Three boxes that get their tick one after the other.
function boxes(): Sign {
  const o = new THREE.Group()
  const all = [0, 1, 2].map((i) => {
    const g = new THREE.Group(), fill = new THREE.Mesh(new THREE.BoxGeometry(0.3, 0.3, 0.06), paint(OLIVE, 0.45)), tick = new THREE.Group()
    g.add(new THREE.Mesh(new THREE.BoxGeometry(0.38, 0.38, 0.08), paint(PAPER, 0.25)), new THREE.Mesh(new THREE.BoxGeometry(0.3, 0.3, 0.09), paint(INK)))
    fill.position.z = 0.03
    const short = new THREE.Mesh(new THREE.BoxGeometry(0.05, 0.13, 0.04), paint(PAPER, 0.7)), long = new THREE.Mesh(new THREE.BoxGeometry(0.05, 0.23, 0.04), paint(PAPER, 0.7))
    short.position.set(-0.07, -0.03, 0); short.rotation.z = Math.PI / 4
    long.position.set(0.035, 0.005, 0); long.rotation.z = -Math.PI / 4
    tick.add(short, long)
    tick.position.z = 0.08
    g.add(fill, tick)
    g.position.x = (i - 1) * 0.48
    o.add(g)
    return { g, fill, tick }
  })
  return { o, move: (t) => all.forEach(({ g, fill, tick }, i) => {
    const at = (t % 4) - i * 0.9 - 0.3, gone = t % 4 > 3.7 ? 0 : 1, k = ease(at / 0.35) * gone
    fill.scale.setScalar(Math.max(0.001, k))
    tick.scale.setScalar(Math.max(0.001, ease((at - 0.2) / 0.25) * gone))
    g.scale.setScalar(1 + Math.sin(Math.min(1, Math.max(0, at / 0.5)) * Math.PI) * 0.18 * gone)
  }) }
}

// A light bulb: it flickers, then the idea is there.
function bulb(): Sign {
  const o = new THREE.Group(), glass = paint(GOLD, 0.1), rays = new THREE.Group()
  const ball = new THREE.Mesh(new THREE.SphereGeometry(0.24, 24, 18), glass), neck = new THREE.Mesh(new THREE.CylinderGeometry(0.17, 0.1, 0.16, 20), glass)
  ball.position.y = 0.12
  neck.position.y = -0.1
  o.add(ball, neck)
  for (const [y, r] of [[-0.21, 0.105], [-0.27, 0.095], [-0.33, 0.07]]) { const c = new THREE.Mesh(new THREE.CylinderGeometry(r, r, 0.045, 18), paint(PAPER, 0.15)); c.position.y = y; o.add(c) }
  for (let i = 0; i < 7; i++) {
    const a = ((i - 3) / 3) * 1.75, r = new THREE.Mesh(new THREE.BoxGeometry(0.045, 0.14, 0.045), paint(GOLD, 0.9))
    r.position.set(Math.sin(a) * 0.42, 0.12 + Math.cos(a) * 0.42, 0)
    r.rotation.z = -a
    rays.add(r)
  }
  o.add(rays)
  return { o, move: (t) => {
    const k = t % 3.2, flicker = k > 0.8 && k < 1.2 && Math.sin(k * 60) > 0 ? 0.6 : 0, lit = k > 3 ? 0 : ease((k - 1.3) / 0.2)
    glass.emissiveIntensity = 0.08 + Math.max(flicker, lit)
    rays.visible = lit > 0.02
    rays.children.forEach((r) => r.scale.setScalar(Math.max(0.01, lit)))
    o.rotation.z = Math.sin(t * 1.6) * 0.08
  } }
}

// A face that ponders: one brow up, its eyes wander, a hand at its chin.
function face(): Sign {
  const o = new THREE.Group(), skin = paint(0xf3c545, 0.3), dark = paint(0x4a3212), hand = paint(0xe39a2d, 0.25)
  const put = (g: THREE.BufferGeometry, m: THREE.Material, x: number, y: number, z: number, turn = 0) => { const p = new THREE.Mesh(g, m); p.position.set(x, y, z); p.rotation.z = turn; o.add(p); return p }
  put(new THREE.SphereGeometry(0.4, 32, 24), skin, 0, 0.1, 0)
  const eyes = [-0.13, 0.13].map((x) => put(new THREE.SphereGeometry(0.05, 14, 10), dark, x, 0.17, 0.365))
  put(new THREE.BoxGeometry(0.16, 0.035, 0.03), dark, -0.14, 0.275, 0.355, -0.1)
  const brow = put(new THREE.BoxGeometry(0.16, 0.035, 0.03), dark, 0.14, 0.31, 0.345, 0.3)
  put(new THREE.BoxGeometry(0.17, 0.035, 0.03), dark, 0.03, -0.02, 0.385, 0.12)
  const palm = new THREE.Group(), fist = new THREE.Mesh(new THREE.SphereGeometry(0.11, 18, 14), hand), finger = new THREE.Mesh(new THREE.CapsuleGeometry(0.04, 0.17, 6, 12), hand)
  finger.position.set(0.12, 0.08, 0.03)
  finger.rotation.z = -1.15
  palm.add(fist, finger)
  palm.position.set(-0.13, -0.2, 0.36)
  o.add(palm)
  return { o, move: (t) => {
    const look = Math.sin(t * 1.1)
    eyes.forEach((e, i) => e.position.set((i ? 0.13 : -0.13) + look * 0.035, 0.18 + Math.abs(look) * 0.02, 0.365))
    brow.position.y = 0.31 + Math.max(0, Math.sin(t * 2.2)) * 0.035
    palm.position.y = -0.2 + Math.sin(t * 3) * 0.012
    o.rotation.z = Math.sin(t * 1.1) * 0.12
  } }
}
export const ideas: Record<string, () => Sign> = { boxes, bulb, face }
