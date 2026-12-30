// Finds room for the robots' labels: none covers another one, nor another robot if it can. Without the room for all it says, a
// label has only the name, then a shorter one, then one above its head, then one
// in front of another robot, and then none until the mouse is on its robot.
import type { Box, Spot } from './space'

export type Label = Spot & { name: string; text: string; fork: boolean; more: boolean; sign: boolean; first: number; card?: boolean } // the highest first
export type Placed = { x: number; y: number; w: number; z: number; how: 'all' | 'name' | 'none'; size: number }

let pen: CanvasRenderingContext2D | null = null
const known = new Map<string, number>()
function width(text: string, bold: boolean): number {
  const k = (bold ? 'b' : ' ') + text
  let w = known.get(k)
  if (w === undefined) {
    pen ??= document.createElement('canvas').getContext('2d')
    if (!pen) return text.length * 6.5
    pen.font = `${bold ? 600 : 400} 11.5px Heebo, Rubik, system-ui, sans-serif`
    if (known.size > 2000) known.clear()
    known.set(k, w = pen.measureText(text).width)
  }
  return w
}

const hits = (a: Box, b: Box) => a.l < b.r && b.l < a.r && a.t < b.b && b.t < a.b

export function layLabels(all: Label[], wide: number, high: number): Map<string, Placed> {
  // A robot out of sight has no label.
  const ls = all.map((l) => l.body.r < 0 || l.body.l > wide || l.body.b < 0 || l.body.t > high ? { ...l, far: Infinity } : l)
  const out = new Map<string, Placed>(), taken: Box[] = []
  const order = ls.filter((l) => l.far !== Infinity).sort((a, b) => b.first - a.first || a.far - b.far)
  for (const l of ls) if (l.far === Infinity) out.set(l.key, { x: 0, y: 0, w: 48, z: 0, how: 'none', size: 1 })
  for (const l of order) {
    // The text is smaller where the robot's place is.
    const size = l.first === 4 ? 1 : Math.max(0.7, Math.min(1, l.room / 125))
    const name = (width(l.name, true) + (l.sign ? 37 : 20)) * size, all = Math.max(name, (width(l.text, false) + 20) * size), room = Math.max(48, Math.min(260, l.room))
    const extra = l.more ? 27 * size : 0
    const tries: [Placed['how'], number][] = [['name', Math.min(name, room)], ['name', Math.min(name, room, 84 * size)], ['name', 56 * size]]
    if (l.text) tries.unshift(['all', Math.min(all, room)])
    const z = Math.max(1, 1000 - Math.round(l.far * 8))
    let got: Placed | null = null
    const fit = (how: Placed['how'], w: number, bodies: boolean, above = false) => {
      const h = (how === 'all' ? 38 : 22) * size, full = w + extra
      const y = above ? l.body.t - h - 4 - (l.text && !l.card ? (l.body.b - l.body.t) * 0.45 : 0) : l.y // what it does floats over its head
      if (y < 2) return false
      for (const shift of [0, -0.25, 0.25]) {
        const x = Math.max(2, Math.min(wide - full - 2, l.x - full / 2 + shift * full))
        const box = { l: x - 2, t: y - 1, r: x + full + 2, b: y + h + 1 }
        if (taken.some((t) => hits(t, box)) || bodies && ls.some((o) => o.key !== l.key && o.far !== Infinity && hits(o.body, box))) continue
        taken.push(box)
        got = { x, y, w, z, how, size }
        return true
      }
      return false
    }
    // Each keeps its name: in front of another robot where nothing else is left, but never over another name.
    if (![false, true].some((above) => tries.some(([how, w]) => fit(how, w, true, above)))) [110, 56 * size].some((w) => [false, true].some((above) => fit('name', Math.min(name, room, w), false, above)))
    out.set(l.key, got ?? { x: l.x - (Math.min(all, 340) + extra) / 2, y: l.y, w: Math.min(all, 340), z, how: l.first === 4 ? 'all' : 'none', size })
  }
  return out
}
