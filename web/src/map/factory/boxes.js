// One crate for each change: { id, label, size, at, mode, lane, repair }. Where it stands and how it travels.
import * as THREE from 'three'

const SPEED = 2.8        // belt travel, world units a second
const QUEUE_GAP = 1.65
const MAX_TRAVEL = 7.4   // seconds on the belt, at most
const PAD = [[-.87, 1.15], [.87, 1.15], [-.87, -.65], [.87, -.65]]
const TOP_EXITS = [4.4, -11.2]   // where the top red belt joins the yellow line
// where a crate sits on its machine: height, and offset to the front
const PERCH = {
  explorer: [1.8, .3], intake: [1.62, 0], preflight: [2.22, 0], propose: [1.62, 0], 'plan-review': [2.22, 0],
  apply: [1.62, 0], ci: [1.72, .2], 'gh-checks': [.92, .65], qa: [1.9, 0], evidence: [1.48, 0],
}

export function createBoxes({ group, models, route, layout }) {
  const { STATIONS, MAIN, ZA, ZT, ZB, ZF, XF } = layout
  const main = route(MAIN)
  /** The distance along the yellow line of the point nearest to (x, z). */
  const near = (x, z) => {
    let best = 0, d = Infinity
    for (let s = 0; s <= main.length; s += .05) {
      const p = main.at(s), q = Math.hypot(p.x - x, p.z - z)
      if (q < d) { d = q; best = s }
    }
    return best
  }
  const AT = Object.fromEntries(Object.entries(STATIONS).filter(([, s]) => s.belt !== undefined).map(([id, s]) => [id, near(s.x, s.belt)]))
  AT.merged = main.length
  const topEnd = near(15.5, ZA), bottomStart = near(-17.5, ZB)
  const backEnd = near(XF, ZB), exits = TOP_EXITS.map(x => ({ x, s: near(x, ZA) }))

  /** The red belt for a crate at distance s that goes back to distance `to`; null when none goes there. */
  const redWay = (s, to) => {
    if (to >= s - .01) return null
    const { x } = main.at(s)
    if (to >= bottomStart) return { line: route([[x, ZB], [x, ZF], [XF, ZF], [XF, ZB]]), end: backEnd, driver: 'back' }
    const exit = exits.find(e => e.s < to)
    if (s > topEnd || !exit) return null
    return { line: route([[x, ZA], [x, ZT], [exit.x, ZT], [exit.x, ZA]]), end: exit.s, driver: 'back-top' }
  }

  let items = new Map(), first = true, queuePlace = new Map(), now = 0
  const goal = it => {
    const b = it.box
    if (b.mode === 'queue' && b.at !== 'merged') return AT[b.at] - 2.4 - Math.min(3, queuePlace.get(b.id) ?? 0) * QUEUE_GAP
    return AT[b.at]
  }
  const crate = box => {
    const c = models.model('crate_' + (['quick', 'large'].includes(box.size) ? box.size : 'normal'), [])
    if (box.repair) c.add(models.model('badge', []))
    return c
  }
  const snap = () => { for (const it of items.values()) { it.s = goal(it); it.red = null; it.due = 0; it.spot = ''; it.off.set(0, 0, 0) } }

  /** The list of all crates. */
  const update = list => {
    const next = new Map(), moved = []
    for (const box of list) {
      if (next.has(box.id)) continue   // one id is one box
      const look = box.size + box.repair
      let it = items.get(box.id)
      if (!it) {
        it = { box, look, s: null, red: null, due: 0, crate: crate(box), off: new THREE.Vector3(), last: new THREE.Vector3(), spot: '', hidden: true, more: 0, need: false, resting: false }
        group.add(it.crate)
      } else {
        if (it.look !== look) { group.remove(it.crate); it.crate = crate(box); it.look = look; group.add(it.crate) }
        if (it.box.at !== box.at) moved.push(it)
        it.box = box
      }
      next.set(box.id, it)
    }
    for (const [id, it] of items) if (!next.has(id)) group.remove(it.crate)
    items = next
    const n = {}
    queuePlace = new Map()
    for (const { box } of items.values()) if (box.mode === 'queue') queuePlace.set(box.id, (n[box.at] = (n[box.at] ?? -1) + 1))
    for (const it of items.values()) it.s ??= goal(it)   // a new crate starts in its place
    for (const it of moved) {
      it.due = Math.min(it.due || Infinity, now + MAX_TRAVEL)
      // back to an earlier station of the same row: take the red belt
      const way = it.red ? null : redWay(it.s, AT[it.box.at])
      if (way) it.red = { ...way, d: 0 }
    }
    if (first || document.hidden) snap()
    first = false
  }

  const travel = (it, dt) => {
    const to = goal(it)
    if (!it.red && Math.abs(to - it.s) < .01) { it.s = to; it.due = 0; return }
    it.due ||= now + MAX_TRAVEL
    if (now >= it.due) { it.s = to; it.red = null; it.due = 0; return }
    const left = it.red ? it.red.line.length - it.red.d + Math.abs(to - it.red.end) : Math.abs(to - it.s)
    let step = Math.max(SPEED, left / (it.due - now)) * dt   // faster when the crate is behind
    if (it.red) {
      const rest = it.red.line.length - it.red.d
      if (step < rest) { it.red.d += step; return }
      step -= rest
      it.s = it.red.end
      it.red = null
    }
    it.s += Math.sign(to - it.s) * Math.min(step, Math.abs(to - it.s))
  }

  /** Moves and places the crates. Returns the set of what works now: station ids, 'back' and 'back-top'. */
  const animate = (time, dt) => {
    now = time
    const busy = new Set(), groups = {}
    for (const it of items.values()) {
      travel(it, dt)
      const b = it.box, to = goal(it), resting = !it.red && Math.abs(to - it.s) < .01
      let x, y, z, spot = 'belt', hidden = false
      it.resting = resting
      it.more = 0
      it.need = b.mode === 'need' || (resting && (b.at === 'hub' || b.at === 'approval'))
      if (it.red) busy.add(it.red.driver)
      if (resting && b.mode === 'work') busy.add(b.at)
      if (!resting) {
        const p = it.red ? it.red.line.at(it.red.d) : main.at(it.s)
        x = p.x; y = .19; z = p.z
        if (!it.red && b.at !== 'merged') y += .6 * Math.max(0, 1 - Math.abs(to - it.s) / 1.6)   // the inserter lifts it
      } else if (b.at === 'merged') {
        hidden = true; x = main.at(main.length).x; y = .19; z = main.at(main.length).z   // it is in the rocket
      } else {
        const s = STATIONS[b.at], pad = b.at === 'hub' || b.at === 'approval', queue = b.mode === 'queue' && !pad
        const lane = b.at === 'hub' ? (b.lane ?? 'answer') : '', two = b.at === 'qa' || b.at === 'apply'
        const cap = pad || queue ? 4 : two ? 2 : 1
        const g = (groups[b.at + (queue ? 'q' : '') + lane] ||= [])
        const i = g.push(it) - 1, n = Math.min(i, cap - 1)
        if (i >= cap) { hidden = true; g[cap - 1].more++ }
        spot = b.at + (queue ? 'q' : '') + lane + n
        if (queue) { const p = main.at(AT[b.at] - 2.4 - n * QUEUE_GAP); x = p.x; y = .19; z = p.z }
        else if (pad) { x = s.x + (lane ? (lane === 'merge' ? 1.9 : -1.9) : 0) + PAD[n][0]; y = .3; z = s.z + PAD[n][1] }
        else { const [h, front] = PERCH[b.at]; x = s.x + (two ? (n ? 1.75 : -1.75) : 0); y = h; z = s.z + front }
      }
      // glide from the old place to the new one, and do not jump
      if (it.spot && it.spot !== spot && !hidden) it.off.copy(it.last).sub(it.crate.position.set(x, y, z))
      it.spot = hidden ? '' : spot
      it.hidden = hidden
      it.off.multiplyScalar(Math.exp(-dt * 9))
      it.crate.position.set(x + it.off.x, y + it.off.y + Math.min(.6, Math.hypot(it.off.x, it.off.z) * .4), z + it.off.z)
      it.last.copy(it.crate.position)
      it.crate.visible = !hidden
    }
    return busy
  }
  const merging = () => [...items.values()].some(it => it.box.at === 'merged' && Math.abs(goal(it) - it.s) >= .01)

  const list = () => [...items.values()]

  return { update, animate, snap, list, merging }
}
