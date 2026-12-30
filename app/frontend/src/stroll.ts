// Where the robots walk, whom they bump into and what comes of it. Only numbers here: space.ts draws them.
// Who has nothing to do strolls about; who thinks or reads paces a bit; who types, builds or waits for you stays at its
// place, so that you find it there, and so does who sleeps.
// Nobody leaves its folder: each folder has one path, along the inside of its rim, and only those next to it use it.
// When one with nothing to do goes for a walk, its forks with nothing to do fall in behind it, one after the other.
import { banter } from './banter'
import type { Kind } from './doing'

export type Actor = { key: string; x: number; z: number; size: number; kind: Kind; name: string; model: string; from: string; pinned: boolean; home: string } // x, z: its place. home: its folder. from: whom it was forked from
export type Path = { at: { x: number; z: number }[]; on: (x: number, z: number, edge: number) => boolean } // points STEP apart; on: is that on the folder, so far from its rim
export const STEP = 0.4
export type Act = '' | 'hop' | 'spin' | 'dance' | 'stretch' | 'look' | 'wave'
export type Walker = {
  a: Actor; x: number; z: number
  h: number // where it looks: 0 is to the front
  v: number; step: number // how fast it goes, and how far it has come: its feet go by that
  goal: { way: { x: number; z: number }[]; to?: string; by: number; tx: number; tz: number } | null // tx, tz: where the one it goes to was
  wait: number // until then it stands
  block: number // until then somebody is in its way
  act: Act; began: number; ends: number
  jolt: number; kx: number; kz: number // of a bump
  say: string
  back: boolean // it is called back to its place
  now: number // the clock began and ends go by
}
type Talk = { who: [string, string]; lines: string[]; i: number; next: number }

const LONG: Record<Exclude<Act, ''>, number> = { hop: 1.3, spin: 1.1, dance: 3.2, stretch: 2, look: 2.4, wave: 1.8 }
const NEAR = 1.42 // they touch
const APART = 4 // points of the path between two that walk in a line
const OUT = 3.4 // no further from the path, or it would have to walk between the others
const free = (k: Kind) => k === 'idle' || k === 'news'
const paces = (k: Kind) => k === 'think' || k === 'read' || k === 'web' || k === 'work'

export class Stroll {
  readonly all = new Map<string, Walker>()
  still = false // everybody goes to their place and stays there
  held = new Set<string>() // these stop where they are: you are about to click one
  private talk: Talk | null = null
  private quiet = 0 // no bump before that
  private t = 0
  private paths = new Map<string, Path>()
  private lines = new Map<string, { by: number; who: string[] }>() // behind whom, which way along the path, and who, the first right behind it
  private readonly roll: () => number

  constructor(roll = Math.random) { this.roll = roll; this.quiet = 5 }

  private some(from: number, to: number) { return from + this.roll() * (to - from) }

  // set says who is there now. Who was there already goes on from where it is.
  set(actors: Actor[], paths: Map<string, Path>) {
    this.paths = paths
    const keys = new Set(actors.map((a) => a.key))
    for (const k of this.all.keys()) if (!keys.has(k)) this.all.delete(k)
    for (const a of actors) {
      const w = this.all.get(a.key)
      if (!w) { this.all.set(a.key, { a, x: a.x, z: a.z, h: 0, v: 0, step: 0, goal: null, wait: this.t + this.some(1, 9), block: 0, act: '', began: 0, ends: 0, jolt: 0, kx: 0, kz: 0, say: '', back: false, now: this.t }); continue }
      if (w.a.x !== a.x || w.a.z !== a.z) { w.x += a.x - w.a.x; w.z += a.z - w.a.z; w.goal = null; w.back = false } // the floor was laid anew
      if (w.a.kind !== a.kind) { w.goal = null; w.back = false; w.act = ''; w.wait = this.t + this.some(0.3, 3) }
      w.a = a
      if (!this.on(w, w.x, w.z, 0)) { w.x = a.x; w.z = a.z }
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
  private on(w: Walker, x: number, z: number, edge: number) { return !!this.paths.get(w.a.home)?.on(x, z, edge) }

  // near is the point of its folder's path closest to x, z, and how far that is.
  private near(w: Walker, x: number, z: number) {
    let i = -1, d = Infinity
    this.paths.get(w.a.home)?.at.forEach((p, k) => { const e = Math.hypot(p.x - x, p.z - z); if (e < d) { d = e; i = k } })
    return { i, d }
  }

  // along is the way from where it is to a point of the path, on the path.
  private along(w: Walker, to: number) {
    const at = this.paths.get(w.a.home)?.at ?? [], way: { x: number; z: number }[] = []
    if (!at.length) return way
    for (let i = this.near(w, w.x, w.z).i, by = to < i ? -1 : 1; ; i += by) { way.push(at[i]); if (i === to) return way }
  }

  private send(w: Walker, way: { x: number; z: number }[], to?: Walker) { w.goal = { way, to: to?.a.key, by: this.t + 24, tx: to?.x ?? 0, tz: to?.z ?? 0 } }
  private home(w: Walker) {
    const bed = { x: w.a.x, z: w.a.z }
    this.send(w, this.away(w) < 0.5 ? [bed] : [...this.along(w, this.near(w, bed.x, bed.z).i), bed])
  }
  private visit(w: Walker, o: Walker) { this.send(w, [...this.along(w, this.near(w, o.x, o.z).i), { x: o.x, z: o.z }], o) }

  // A place on the path with nobody on it, no more than most from its own.
  private spot(w: Walker, most: number) {
    const at = this.paths.get(w.a.home)?.at ?? [], own = this.near(w, w.a.x, w.a.z)
    if (own.d > OUT) return -1
    for (let n = 0; n < 10; n++) {
      const i = own.i + Math.round(this.some(-most, most) / STEP), p = at[i]
      if (p && Math.hypot(p.x - w.x, p.z - w.z) > 0.8 && ![...this.all.values()].some((o) => o !== w && Math.hypot(o.x - p.x, o.z - p.z) < 1.45) && this.clear(w, i)) return i
    }
    return -1
  }

  // clear: nobody stands in the way there. They have no room to go round each other.
  private clear(w: Walker, to: number) {
    const way = this.along(w, to)
    return ![...this.all.values()].some((o) => o !== w && o.a.home === w.a.home && !o.goal && way.some((p) => Math.hypot(o.x - p.x, o.z - p.z) < 1.15))
  }

  // forks are all that came from it, also over others.
  private forks(w: Walker): Walker[] { return [...this.all.values()].filter((o) => o !== w && o.a.from === w.a.key).flatMap((o) => [o, ...this.forks(o)]) }
  private inLine(w: Walker, o: Walker) { return [...this.lines].some(([k, l]) => [w, o].every((x) => x.a.key === k || l.who.includes(x.a.key))) }
  private leave(w: Walker) { for (const l of this.lines.values()) l.who = l.who.filter((k) => k !== w.a.key) }

  // lead has its forks walk behind it. Each falls in once it has passed them, so nobody has to get by anybody.
  private lead(w: Walker) {
    const at = this.paths.get(w.a.home)?.at ?? [], end = w.goal?.way[w.goal.way.length - 1]
    if (!end || !at.length || !free(w.a.kind) || [...this.lines.values()].some((l) => l.who.includes(w.a.key))) return
    const can = (o: Walker) => free(o.a.kind) && !o.a.pinned && o.a.home === w.a.home && !this.held.has(o.a.key) && !this.talk?.who.includes(o.a.key) && this.near(o, o.a.x, o.a.z).d < OUT
    const forks = this.forks(w).filter(can)
    if (!forks.length) { this.lines.delete(w.a.key); return }
    const i = this.near(w, w.x, w.z).i, by = Math.sign(this.near(w, end.x, end.z).i - i), old = this.lines.get(w.a.key)
    const line = old ?? { by, who: [] }
    line.who = line.who.filter((k) => forks.some((f) => f.a.key === k))
    if (by && by !== line.by) { // it turns round: they are in its way, so they go home first
      this.lines.delete(w.a.key)
      if (line.who.length) { for (const f of forks) if (line.who.includes(f.a.key)) this.home(f); w.goal = null; w.wait = this.t + 3; return }
      line.by = by
    }
    if (!line.by) return
    this.lines.set(w.a.key, line)
    const spot = (o: Walker) => line.by * this.near(o, o.x, o.z).i
    const more = forks.filter((f) => !line.who.includes(f.a.key) && line.by * i - spot(f) >= APART - 1)
    if (more.length) { for (const f of more) { f.goal = null; f.act = ''; this.lines.forEach((l, k) => { if (k !== w.a.key) l.who = l.who.filter((x) => x !== f.a.key) }) }
      line.who = [...line.who, ...more.map((f) => f.a.key)].sort((a, b) => spot(this.all.get(b)!) - spot(this.all.get(a)!)) }
    line.who.forEach((k, n) => {
      const f = this.all.get(k)!, to = i - line.by * APART * (n + 1)
      if (this.t < f.block || !at[to] || line.by * to <= spot(f)) return
      if ([...this.all.values()].some((o) => o !== f && Math.hypot(o.x - at[to].x, o.z - at[to].z) < 1.2)) return
      this.send(f, this.along(f, to))
      f.wait = this.t + this.some(2, 5)
    })
  }

  private choose(w: Walker) {
    this.leave(w)
    const k = w.a.kind, dice = this.roll()
    if (paces(k)) {
      w.wait = this.t + this.some(3, 9)
      const i = dice < 0.7 ? this.spot(w, 2.4) : -1
      if (i >= 0) this.send(w, this.along(w, i))
      return
    }
    if (dice < 0.3) return this.act(w, (['hop', 'spin', 'dance', 'stretch', 'look', 'wave'] as const)[Math.floor(this.roll() * 6)])
    if (dice < 0.62 && this.t > this.quiet && !this.talk && this.near(w, w.x, w.z).d < OUT) { // it goes to see somebody
      const near = [...this.all.values()].filter((o) => o !== w && o.a.home === w.a.home && this.chats(o) && Math.hypot(o.x - w.x, o.z - w.z) < 11 && this.near(o, o.x, o.z).d < OUT)
      const o = near[Math.floor(this.roll() * near.length)]
      if (o) return this.visit(w, o)
    }
    if (dice > 0.86 && this.away(w) > 0.1) return this.home(w)
    const i = this.spot(w, 9)
    if (i >= 0) this.send(w, this.along(w, i))
    w.wait = this.t + this.some(1, 6)
  }

  private bump(a: Walker, b: Walker) {
    const dx = b.x - a.x, dz = b.z - a.z, d = Math.hypot(dx, dz) || 1, hard = 1.9
    a.kx = (-dx / d) * hard; a.kz = (-dz / d) * hard
    if (b.a.kind !== 'asleep') { b.kx = (dx / d) * hard * 0.6; b.kz = (dz / d) * hard * 0.6 } // that one isn't moved by anything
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
    if (this.still) this.lines.clear()
    this.converse()
    const all = [...this.all.values()]
    for (const w of all) {
      w.now = t
      w.jolt = Math.max(0, w.jolt - dt * 1.6)
      if (w.act && t > w.ends) w.act = ''
      const slide = Math.hypot(w.kx, w.kz)
      if (slide > 0.05) {
        const x = w.x + w.kx * dt, z = w.z + w.kz * dt
        if (this.on(w, x, z, 0.6)) { w.x = x; w.z = z }
        w.kx *= 1 - 5 * dt; w.kz *= 1 - 5 * dt
      }
      const other = this.talk?.who.includes(w.a.key) ? this.all.get(this.talk.who[this.talk.who[0] === w.a.key ? 1 : 0]) : undefined
      let face = 0, fast = 0
      const roams = !this.still && !w.a.pinned && (free(w.a.kind) || paces(w.a.kind))
      if (other) { // to each other, but never with its back to you
        const a = Math.atan2(other.x - w.x, other.z - w.z)
        face = w.a.kind === 'asleep' ? w.h : Math.max(-1.05, Math.min(1.05, a))
      } else if (this.held.has(w.a.key)) face = 0
      else {
        if (!roams) { if (this.away(w) > 0.03 && !w.back) { this.home(w); w.back = true } w.act = '' } // back to work
        else if (!w.goal && !w.act && t > w.wait) this.choose(w)
        if (roams) { w.back = false; this.lead(w) }
        if (w.goal) {
          const to = w.goal.to ? this.all.get(w.goal.to) : undefined
          if (to && Math.hypot(to.x - w.goal.tx, to.z - w.goal.tz) > 0.6) this.visit(w, to) // that one walks too
          const way = w.goal.way
          while (way.length > 1 && Math.hypot(way[0].x - w.x, way[0].z - w.z) < 0.45) way.shift()
          const dx = way[0].x - w.x, dz = way[0].z - w.z, d = Math.hypot(dx, dz), left = d + (way.length - 1) * STEP
          if (roams && t > w.goal.by) w.goal = null // it can't get there
          else if (left < 0.06) { w.x = way[0].x; w.z = way[0].z; w.goal = null; w.back = false; w.wait = Math.max(w.wait, t + this.some(1, 5)) }
          else {
            face = Math.atan2(dx, dz)
            const top = !roams ? 3.6 : paces(w.a.kind) ? 0.7 : [...this.lines.values()].some((l) => l.who.includes(w.a.key)) ? 1.7 : 1.05 // who is behind catches up
            fast = Math.min(top, left * 3)
            const turn = Math.abs(Math.atan2(Math.sin(face - w.h), Math.cos(face - w.h)))
            const go = Math.min(d, fast * Math.max(0.15, 1 - turn / 1.6) * dt)
            w.x += (dx / d) * go; w.z += (dz / d) * go
            w.step += go
          }
        }
      }
      w.v += (fast - w.v) * Math.min(1, dt * 7)
      const by = Math.atan2(Math.sin(face - w.h), Math.cos(face - w.h))
      w.h += by * Math.min(1, dt * 6)
    }
    // Who touches: a bump, if it is time for one; else the one that walks into the other turns away. Who is called back
    // to its place goes past.
    for (let i = 0; i < all.length; i++) for (let j = i + 1; j < all.length; j++) {
      const a = all[i], b = all[j]
      if (a.a.home !== b.a.home || Math.hypot(b.x - a.x, b.z - a.z) >= NEAR * (a.a.size + b.a.size) / 2) continue
      const into = (w: Walker, o: Walker) => { const p = w.goal?.way[0]; return !!p && w.v > 0.2 && !w.back && (p.x - w.x) * (o.x - w.x) + (p.z - w.z) * (o.z - w.z) > 0 }
      const first = into(a, b) ? a : into(b, a) ? b : null
      if (!first) {
        const dx = b.x - a.x, dz = b.z - a.z, d = Math.hypot(dx, dz) || 1
        if (d < 1.1 && !this.still && !a.goal && !b.goal) for (const [w, k] of [[a, -1], [b, 1]] as const) { // they came to stand in each other: they step apart
          const x = w.x + (dx / d) * k * dt * 0.8, z = w.z + (dz / d) * k * dt * 0.8
          if (free(w.a.kind) && !w.a.pinned && !this.held.has(w.a.key) && this.on(w, x, z, 0.6)) { w.x = x; w.z = z }
        }
        continue
      }
      if (!this.talk && !this.still && t > this.quiet && !this.inLine(a, b) && this.chats(a) && this.chats(b)) { this.bump(first, first === a ? b : a); continue }
      for (const [w, o] of [[a, b], [b, a]]) if (into(w, o)) { w.goal = null; w.wait = t + this.some(0.4, 2); w.block = t + 0.7 }
    }
  }
}
