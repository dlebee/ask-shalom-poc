// Where the robots walk, whom they bump into and what comes of it. Only numbers here: space.ts draws them.
// Who has nothing to do strolls about; who thinks or reads paces a bit; who types, builds or waits for you stays at its
// place, so that you find it there. Asleep, one walks now and then too, without noticing.
import { banter } from './banter'
import type { Kind } from './doing'

export type Actor = { key: string; x: number; z: number; size: number; kind: Kind; name: string; model: string; from: string; pinned: boolean } // x, z: its place. from: whom it was forked from
export type Act = '' | 'hop' | 'spin' | 'dance' | 'stretch' | 'look' | 'wave'
export type Walker = {
  a: Actor; x: number; z: number
  h: number // where it looks: 0 is to the front
  v: number; step: number // how fast it goes, and how far it has come: its feet go by that
  goal: { x: number; z: number; to?: string; by: number } | null
  wait: number // until then it stands
  act: Act; began: number; ends: number
  jolt: number; kx: number; kz: number // of a bump
  say: string
  now: number // the clock began and ends go by
}
type Talk = { who: [string, string]; lines: string[]; i: number; next: number }

const LONG: Record<Exclude<Act, ''>, number> = { hop: 1.3, spin: 1.1, dance: 3.2, stretch: 2, look: 2.4, wave: 1.8 }
const NEAR = 1.42 // they touch
const free = (k: Kind) => k === 'idle' || k === 'news'
const paces = (k: Kind) => k === 'think' || k === 'read' || k === 'web' || k === 'work'

export class Stroll {
  readonly all = new Map<string, Walker>()
  still = false // everybody goes to their place and stays there
  held = new Set<string>() // these stop where they are: you are about to click one
  private talk: Talk | null = null
  private quiet = 0 // no bump before that
  private t = 0
  private readonly ground: (x: number, z: number, edge: number) => boolean
  private readonly roll: () => number

  constructor(ground: (x: number, z: number, edge: number) => boolean, roll = Math.random) { this.ground = ground; this.roll = roll; this.quiet = 5 }

  private some(from: number, to: number) { return from + this.roll() * (to - from) }

  // set says who is there now. Who was there already goes on from where it is.
  set(actors: Actor[]) {
    const keys = new Set(actors.map((a) => a.key))
    for (const k of this.all.keys()) if (!keys.has(k)) this.all.delete(k)
    for (const a of actors) {
      const w = this.all.get(a.key)
      if (!w) { this.all.set(a.key, { a, x: a.x, z: a.z, h: 0, v: 0, step: 0, goal: null, wait: this.t + this.some(1, 9), act: '', began: 0, ends: 0, jolt: 0, kx: 0, kz: 0, say: '', now: this.t }); continue }
      if (w.a.x !== a.x || w.a.z !== a.z) { w.x += a.x - w.a.x; w.z += a.z - w.a.z; w.goal = null } // the floor was laid anew
      if (w.a.kind !== a.kind) { w.goal = null; w.act = ''; w.wait = this.t + this.some(0.3, 3) }
      w.a = a
      if (!this.ground(w.x, w.z, 0)) { w.x = a.x; w.z = a.z }
    }
    if (this.talk?.who.some((k) => { const w = this.all.get(k); return !w || !this.chats(w) })) this.hush()
  }

  private chats(w: Walker) { return !w.a.pinned && (free(w.a.kind) || paces(w.a.kind) || w.a.kind === 'asleep') }
  private hush() {
    for (const k of this.talk?.who ?? []) { const w = this.all.get(k); if (w) { w.say = ''; w.wait = this.t + this.some(0.3, 1.5) } }
    this.talk = null
    this.quiet = this.t + this.some(9, 24)
  }

  away(w: Walker) { return Math.hypot(w.x - w.a.x, w.z - w.a.z) }

  private act(w: Walker, what: Exclude<Act, ''>) { w.act = what; w.began = this.t; w.ends = this.t + LONG[what]; w.wait = w.ends + this.some(0.8, 5) }
  private walk(w: Walker, x: number, z: number, to?: string) { w.goal = { x, z, to, by: this.t + 16 } }

  // A place near it with nobody on it, nor anybody's place.
  private spot(w: Walker, most: number) {
    for (let i = 0; i < 10; i++) {
      const a = this.roll() * Math.PI * 2, r = this.some(1, most), x = w.a.x + Math.sin(a) * r, z = w.a.z + Math.cos(a) * r
      if (this.ground(x, z, 0.75) && ![...this.all.values()].some((o) => o !== w && (Math.hypot(o.x - x, o.z - z) < 1.5 || Math.hypot(o.a.x - x, o.a.z - z) < 1.35))) return { x, z }
    }
    return null
  }

  private choose(w: Walker) {
    const k = w.a.kind, dice = this.roll()
    if (k === 'asleep') {
      if (this.away(w) > 0.1) { w.wait = this.t + this.some(14, 50); return this.walk(w, w.a.x, w.a.z) } // back to bed
      w.wait = this.t + this.some(14, 50)
      const p = dice < 0.6 ? this.spot(w, 2.4) : null
      if (p) this.walk(w, p.x, p.z)
      return
    }
    if (paces(k)) {
      w.wait = this.t + this.some(3, 9)
      const p = dice < 0.7 ? this.spot(w, 1.25) : null
      if (p) this.walk(w, p.x, p.z)
      return
    }
    if (dice < 0.3) return this.act(w, (['hop', 'spin', 'dance', 'stretch', 'look', 'wave'] as const)[Math.floor(this.roll() * 6)])
    if (dice < 0.62 && this.t > this.quiet && !this.talk) { // it goes to see somebody
      const near = [...this.all.values()].filter((o) => o !== w && this.chats(o) && Math.hypot(o.x - w.x, o.z - w.z) < 11)
      const o = near[Math.floor(this.roll() * near.length)]
      if (o) return this.walk(w, o.x, o.z, o.a.key)
    }
    if (dice > 0.86 && this.away(w) > 0.1) return this.walk(w, w.a.x, w.a.z)
    const p = this.spot(w, 4.2)
    if (p) this.walk(w, p.x, p.z)
    w.wait = this.t + this.some(1, 6)
  }

  private bump(a: Walker, b: Walker) {
    const dx = b.x - a.x, dz = b.z - a.z, d = Math.hypot(dx, dz) || 1, hard = 1.9
    a.kx = (-dx / d) * hard; a.kz = (-dz / d) * hard
    b.kx = (dx / d) * hard * 0.6; b.kz = (dz / d) * hard * 0.6
    a.jolt = b.jolt = 1
    a.goal = b.goal = null
    a.act = b.act = ''
    const who = (w: Walker, o: Walker) => ({ name: w.a.name, model: w.a.model, asleep: w.a.kind === 'asleep', busy: paces(w.a.kind), kin: w.a.from === o.a.key || o.a.from === w.a.key })
    // Who sleeps doesn't start.
    const [first, second] = a.a.kind === 'asleep' && b.a.kind !== 'asleep' ? [b, a] : [a, b]
    this.talk = { who: [first.a.key, second.a.key], lines: banter(who(first, second), who(second, first), this.roll), i: -1, next: this.t + 0.9 }
  }

  private converse() {
    const k = this.talk
    if (!k || this.t < k.next) return
    const [a, b] = k.who.map((x) => this.all.get(x)!)
    if (++k.i >= k.lines.length) return this.hush()
    const says = k.i % 2 ? b : a
    a.say = b.say = ''
    says.say = k.lines[k.i]
    k.next = this.t + 1.5 + says.say.length * 0.045
  }

  // go lets dt seconds pass.
  go(dt: number) {
    dt = Math.min(dt, 0.1)
    const t = (this.t += dt)
    if (this.still && this.talk) this.hush()
    this.converse()
    const all = [...this.all.values()]
    for (const w of all) {
      w.now = t
      w.jolt = Math.max(0, w.jolt - dt * 1.6)
      if (w.act && t > w.ends) w.act = ''
      const slide = Math.hypot(w.kx, w.kz)
      if (slide > 0.05) {
        const x = w.x + w.kx * dt, z = w.z + w.kz * dt
        if (this.ground(x, z, 0.5)) { w.x = x; w.z = z }
        w.kx *= 1 - 5 * dt; w.kz *= 1 - 5 * dt
      }
      const other = this.talk?.who.includes(w.a.key) ? this.all.get(this.talk.who[this.talk.who[0] === w.a.key ? 1 : 0]) : undefined
      let face = 0, fast = 0
      const roams = !this.still && !w.a.pinned && (free(w.a.kind) || paces(w.a.kind) || w.a.kind === 'asleep')
      if (other) { // to each other, but never with its back to you
        const a = Math.atan2(other.x - w.x, other.z - w.z)
        face = w.a.kind === 'asleep' ? w.h : Math.max(-1.05, Math.min(1.05, a))
      } else if (this.held.has(w.a.key)) face = 0
      else {
        if (!roams) { if (this.away(w) > 0.03) w.goal = { x: w.a.x, z: w.a.z, by: w.goal?.by ?? t + 14 }; w.act = '' } // back to work
        else if (!w.goal && !w.act && t > w.wait) this.choose(w)
        if (w.goal) {
          const to = w.goal.to ? this.all.get(w.goal.to) : undefined
          if (to) { w.goal.x = to.x; w.goal.z = to.z }
          const dx = w.goal.x - w.x, dz = w.goal.z - w.z, d = Math.hypot(dx, dz), late = t > w.goal.by
          if (late && w.goal.to || late && roams) { w.goal = { x: w.a.x, z: w.a.z, by: t + 14 }; if (this.away(w) < 0.1) w.goal = null } // it can't get there
          else if (d < 0.06) { w.x = w.goal.x; w.z = w.goal.z; w.goal = null; w.wait = w.a.kind === 'asleep' && this.away(w) > 0.1 ? t + this.some(3, 8) : Math.max(w.wait, t + this.some(1, 5)) }
          else {
            let gx = dx / d, gz = dz / d
            if (!late) for (const o of all) { // around the others
              if (o === w || o === to) continue
              const ox = o.x - w.x, oz = o.z - w.z, od = Math.hypot(ox, oz) || 0.01
              if (od > 2.1 || od > d + 0.6 || (ox * dx + oz * dz) / (od * d) < 0.1) continue
              const side = dx * oz - dz * ox > 0 ? 1 : -1, k = ((2.1 - od) / 0.7) * 1.1
              gx += (dz / d) * side * k - (ox / od) * k * 0.45
              gz += (-dx / d) * side * k - (oz / od) * k * 0.45
            }
            const g = Math.hypot(gx, gz) || 1
            face = Math.atan2(gx, gz)
            const top = !roams ? 1.9 : w.a.kind === 'asleep' ? 0.45 : paces(w.a.kind) ? 0.7 : 1.05
            fast = Math.min(top, d * 3)
            const turn = Math.abs(Math.atan2(Math.sin(face - w.h), Math.cos(face - w.h)))
            const go = Math.min(d, fast * Math.max(0.15, 1 - turn / 1.6) * dt)
            const x = w.x + (gx / g) * go, z = w.z + (gz / g) * go
            w.x = x; w.z = z
            w.step += go
          }
        }
      }
      w.v += (fast - w.v) * Math.min(1, dt * 7)
      const by = Math.atan2(Math.sin(face - w.h), Math.cos(face - w.h))
      w.h += by * Math.min(1, dt * 6)
    }
    // Who touches: a bump, if it is time for one; else they only make room.
    for (let i = 0; i < all.length; i++) for (let j = i + 1; j < all.length; j++) {
      const a = all[i], b = all[j], dx = b.x - a.x, dz = b.z - a.z, d = Math.hypot(dx, dz), touch = NEAR * (a.a.size + b.a.size) / 2
      if (d >= touch) continue
      const goes = a.goal && a.v > 0.2 ? a : b.goal && b.v > 0.2 ? b : null
      if (goes && !this.talk && !this.still && t > this.quiet && this.chats(a) && this.chats(b)) { this.bump(goes, goes === a ? b : a); continue }
      if (goes?.goal?.to) { goes.goal = null; goes.wait = t + 1 } // somebody else was quicker
      if (!goes || t > (goes.goal?.by ?? 0)) continue
      const o = goes === a ? -1 : 1, k = (touch - d) * 0.5 / (d || 1)
      const x = goes.x + dx * k * o, z = goes.z + dz * k * o
      if (this.ground(x, z, 0.3)) { goes.x = x; goes.z = z }
    }
  }
}
