// Signs that aren't in the app: ideas to look at first.
import * as THREE from 'three'

const GOLD = 0xe0a93b, PAPER = 0xfaf7f0
const paint = (color: number, glow = 0) => new THREE.MeshStandardMaterial({ color, roughness: 0.6, emissive: color, emissiveIntensity: glow })
const ease = (k: number) => { const x = Math.min(1, Math.max(0, k)); return x * x * (3 - 2 * x) }
type Sign = { o: THREE.Object3D; move: (t: number) => void }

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

export const ideas: Record<string, () => Sign> = { bulb }
