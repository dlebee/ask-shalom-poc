// The bigger ones of the signs over a robot.
import * as THREE from 'three'

const OLIVE = 0x7f9648, PAPER = 0xfaf7f0, INK = 0x1b2a41
const paint = (color: number, glow = 0) => new THREE.MeshStandardMaterial({ color, roughness: 0.6, emissive: color, emissiveIntensity: glow })
const ease = (k: number) => { const x = Math.min(1, Math.max(0, k)); return x * x * (3 - 2 * x) }
export type Sign = { o: THREE.Object3D; move: (t: number) => void }

// Three boxes that get their tick one after the other.
export function boxes(): Sign {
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

// A face that ponders: one brow up, its eyes wander, a hand at its chin.
export function face(): Sign {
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

const part = (on: THREE.Object3D, g: THREE.BufferGeometry, m: THREE.Material, x = 0, y = 0, z = 0, turn = 0) => { const p = new THREE.Mesh(g, m); p.position.set(x, y, z); p.rotation.z = turn; on.add(p); return p }

// A keyboard under its hands: keys go down and light up under them. From the feet of the robot.
export function keyboard(): Sign {
  const o = new THREE.Group(), keys: { p: THREE.Mesh; m: THREE.MeshStandardMaterial }[] = []
  part(o, new THREE.BoxGeometry(1.36, 0.08, 0.56), paint(INK), 0, 0, 0)
  part(o, new THREE.BoxGeometry(1.42, 0.05, 0.62), paint(PAPER, 0.15), 0, -0.03, 0)
  for (let row = 0; row < 3; row++) for (let i = 0; i < 7; i++) {
    const m = paint(PAPER, 0.15)
    keys.push({ m, p: part(o, new THREE.BoxGeometry(0.145, 0.07, 0.135), m, (i - 3) * 0.185, 0.065, (row - 1) * 0.17) })
  }
  o.position.set(0, 0.5, 0.68)
  o.rotation.x = 0.5
  const sky = new THREE.Color(0x5b9bd0), pale = new THREE.Color(PAPER)
  return { o, move: (t) => {
    const beat = Math.floor(t * 7) // a key for each hand, another one each time
    const down = [(beat * 5) % 3 * 7 + (beat * 3) % 3, ((beat * 4) + 1) % 3 * 7 + 4 + (beat * 5) % 3]
    keys.forEach(({ p, m }, i) => {
      const hit = down.includes(i)
      p.position.y = hit ? 0.03 : 0.065
      m.color.copy(hit ? sky : pale)
      m.emissive.copy(m.color)
      m.emissiveIntensity = hit ? 1 : 0.15
    })
  } }
}

// A console: a command is typed, its output comes line by line, and it starts anew.
export function terminal(): Sign {
  const o = new THREE.Group(), on = new THREE.Group()
  part(o, new THREE.BoxGeometry(1.24, 0.86, 0.08), paint(PAPER, 0.25))
  part(o, new THREE.BoxGeometry(1.14, 0.76, 0.1), paint(0x0b121d))
  part(o, new THREE.BoxGeometry(1.14, 0.12, 0.11), paint(0x3a4a60, 0.3), 0, 0.32)
  ;[0xb5483a, 0xe0a93b, 0x7f9648].forEach((c, i) => part(o, new THREE.BoxGeometry(0.055, 0.055, 0.02), paint(c, 0.8), -0.48 + i * 0.09, 0.32, 0.06))
  on.position.z = 0.06
  o.add(on)
  const gold = paint(0xe0a93b, 0.9)
  part(on, new THREE.BoxGeometry(0.11, 0.035, 0.02), gold, -0.46, 0.185, 0, -0.6)
  part(on, new THREE.BoxGeometry(0.11, 0.035, 0.02), gold, -0.46, 0.125, 0, 0.6)
  const line = (w: number, y: number, x: number, color: number) => { const g = new THREE.BoxGeometry(w, 0.055, 0.02); g.translate(w / 2, 0, 0); return part(on, g, paint(color, 0.7), x, y) }
  const typed = line(0.6, 0.155, -0.36, PAPER), out = [line(0.8, 0.01, -0.5, OLIVE), line(0.5, -0.11, -0.5, 0x5b9bd0), line(0.68, -0.23, -0.5, OLIVE)]
  const cursor = part(on, new THREE.BoxGeometry(0.06, 0.1, 0.02), paint(PAPER, 0.9), 0, 0.155)
  return { o, move: (t) => {
    const k = t % 3.6, n = Math.min(8, Math.floor(k * 8)) / 8 // letter by letter
    typed.scale.x = Math.max(0.001, n)
    typed.visible = n > 0
    out.forEach((l, i) => { l.visible = k > 1.4 + i * 0.4 })
    cursor.position.x = -0.32 + 0.6 * n
    cursor.visible = k < 1 || t * 2 % 1 < 0.5
    o.rotation.y = Math.sin(t * 0.9) * 0.12
  } }
}

// A hammer that drives a nail in, three blows, and then the next one.
export function hammer(): Sign {
  const o = new THREE.Group(), arm = new THREE.Group(), nail = new THREE.Group(), sparks = new THREE.Group(), steel = paint(0xb9c3cf, 0.25)
  part(o, new THREE.BoxGeometry(0.9, 0.16, 0.34), paint(0xb98249, 0.2), -0.08, -0.24)
  part(nail, new THREE.CylinderGeometry(0.03, 0.03, 0.3, 10), steel)
  part(nail, new THREE.CylinderGeometry(0.08, 0.08, 0.04, 14), steel, 0, 0.15)
  nail.position.x = -0.25
  part(arm, new THREE.BoxGeometry(0.72, 0.085, 0.085), paint(0xe0a93b, 0.3), -0.36)
  part(arm, new THREE.BoxGeometry(0.19, 0.42, 0.19), steel, -0.72)
  part(arm, new THREE.BoxGeometry(0.22, 0.09, 0.22), paint(INK, 0.1), -0.72, -0.2)
  arm.position.set(0.47, 0.2, 0)
  for (const [x, y] of [[-0.2, 0.1], [0.2, 0.1], [-0.27, 0], [0.27, 0]]) part(sparks, new THREE.BoxGeometry(0.1, 0.03, 0.03), paint(0xe0a93b, 1), x, y, 0.12, Math.atan2(y, x))
  o.add(arm, nail, sparks)
  return { o, move: (t) => {
    const at = t * 1.5, k = at % 1, hits = Math.floor(at) % 4 // up slowly, down fast; the fourth beat brings a new nail
    const deep = Math.min(3, hits + (hits < 3 && k > 0.72 ? 1 : 0)), rests = hits === 3
    const top = 0.17 - deep * 0.075
    nail.position.y = rests && k > 0.6 ? 0.02 : top - 0.15
    nail.scale.setScalar(rests ? (k > 0.6 ? ease((k - 0.6) / 0.3) || 0.001 : Math.max(0.001, 1 - ease((k - 0.2) / 0.3))) : 1)
    const low = Math.atan2(0.2 - 0.24 - top, 0.72), high = -0.95 // the angle at which it touches the nail
    const swing = rests ? 1 : k < 0.5 ? ease(k / 0.5) : k < 0.72 ? 1 - ((k - 0.5) / 0.22) ** 2 : 0
    arm.rotation.z = -low + (high + low) * swing
    if (rests) arm.rotation.z = -low + (high + low) * ease(k / 0.4) * (k > 0.8 ? 1 - ease((k - 0.8) / 0.2) : 1)
    const f = (k - 0.72) / 0.2
    sparks.visible = !rests && f > 0 && f < 1
    sparks.position.set(-0.25, top, 0)
    sparks.scale.setScalar(0.7 + f)
  } }
}
