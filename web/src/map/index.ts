// The 3D map of the factory. It shows the boxes that it gets; it knows nothing about the server.
import * as THREE from 'three'
import { createCamera } from './camera'
import { createCrates, createKit, createPoints, SIZE_COLOR } from './models'
import { buildWorld, LANE_Z, MAIN, PAD, redWay, stationAt, STATIONS } from './world'
import './map.css'

export type Station = 'explorer'|'intake'|'preflight'|'approval'|'propose'|'plan-review'|'apply'|'ci'|'gh-checks'|'qa'|'evidence'|'hub'|'merged'
  |'lab'|'control'   // places to click; no box goes there
export type Box = { id: string; label: string; size: 'quick'|'normal'|'large'; at: Station
  mode: 'work'|'queue'|'need'|'ready'; lane?: 'answer'|'merge'; repair: boolean }
export type Pick = { box: string } | { station: Station }

const SPEED = 2.8      // belt travel, world units a second
const QUEUE_GAP = 1.65 // between two boxes in a queue
const MAX_TRAVEL = 7400 // ms on the belt; with the short glide at the end a box is in its place within 8 s
const NO_WEBGL = 'The map needs WebGL. Turn on hardware acceleration in the browser, then reload.'
const MODE_TEXT = { work: 'in work', queue: 'waits in a queue', need: 'needs you', ready: 'ready to start' }

type Item = {
  box: Box
  s: number                  // distance along the yellow line
  red: NonNullable<ReturnType<typeof redWay>> & { d: number } | null
  due: number                // while it travels: the time when it must arrive; 0 at rest
  crate: THREE.Group; look: string
  // set by place() in each frame
  x: number; y: number; z: number
  off: THREE.Vector3; last: THREE.Vector3; spot: string   // a short glide when the box changes its place
  hidden: boolean; more: number; need: boolean; resting: boolean
}

/**
 * Draws the map into el, which must have a size. onHover gets the pointer position in pixels from the
 * top left corner of el, and null when the pointer leaves a box. Throws when WebGL does not start.
 */
export function createMap(el: HTMLElement, opts: { onPick(p: Pick): void; onHover?(id: string | null, x: number, y: number): void }):
  { update(boxes: Box[]): void; launch(): void; setLab(on: boolean): void; setActive(on: boolean): void; destroy(): void } {
  let ren: THREE.WebGLRenderer
  try {
    ren = new THREE.WebGLRenderer({ antialias: true, powerPreference: 'high-performance' })
  } catch (e) {
    throw new Error(NO_WEBGL, { cause: e })
  }
  ren.shadowMap.enabled = true
  ren.shadowMap.type = THREE.PCFShadowMap
  ren.toneMapping = THREE.ACESFilmicToneMapping
  ren.toneMappingExposure = 1.08

  const root = document.createElement('div')
  root.className = 'fmap'
  const gl = ren.domElement
  gl.setAttribute('aria-hidden', 'true')
  const vignette = document.createElement('div')
  vignette.className = 'fmap-vig'
  const tags = document.createElement('div')
  tags.className = 'fmap-tags'
  const keys = document.createElement('p')
  keys.className = 'fmap-keys'
  keys.textContent = 'Wheel: zoom. Drag or W A S D: move. 0: full view.'
  root.append(gl, vignette, tags, keys)
  el.append(root)

  const abort = new AbortController(), signal = abort.signal
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const still = () => reduced.matches
  const camera = createCamera(root, signal, still)

  /* ---------- scene and light ---------- */
  const scene = new THREE.Scene()
  const environment = (() => {
    const e = new THREE.Scene()
    e.background = new THREE.Color('#5d6470')
    const all: THREE.Mesh<THREE.BoxGeometry, THREE.MeshBasicMaterial>[] = []
    const cube = (color: THREE.Color, x: number, y: number, z: number, w: number, h = w, d = w) => {
      const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), new THREE.MeshBasicMaterial({ color }))
      m.position.set(x, y, z)
      e.add(m)
      all.push(m)
    }
    cube(new THREE.Color('#ffe2b0').multiplyScalar(5), -12, 14, 8, 9)
    cube(new THREE.Color('#8fa6c8').multiplyScalar(5), 14, 10, -10, 6)
    cube(new THREE.Color('#4a3823'), 0, -6, 0, 60, 1, 60)
    const pmrem = new THREE.PMREMGenerator(ren)
    const target = pmrem.fromScene(e, .035)
    pmrem.dispose()
    for (const m of all) { m.geometry.dispose(); m.material.dispose() }
    return target
  })()
  scene.environment = environment.texture
  const sun = new THREE.DirectionalLight('#ffe0b0', 3.3)
  sun.position.set(-46, 44, 24)
  sun.castShadow = true
  sun.shadow.mapSize.set(4096, 4096)
  Object.assign(sun.shadow.camera, { left: -34, right: 34, top: 25, bottom: -25, near: 1, far: 160 })
  sun.shadow.bias = -.0006
  sun.shadow.normalBias = .03
  scene.add(sun, new THREE.HemisphereLight('#a9b6c9', '#7a5c3a', 1.15))

  const kit = createKit(scene)
  const world = buildWorld(scene, kit)
  const crate = createCrates(kit)
  const smoke = createPoints(scene, 420, false), lights = createPoints(scene, 160, true)
  const dark = new THREE.Color('#2b2723'), lite = new THREE.Color('#8a837a'), needColor = new THREE.Color('#ff5a3a'), fire = new THREE.Color('#ffb050')

  /* ---------- boxes ---------- */
  let items = new Map<string, Item>()   // in the order of the last update
  let first = true
  let queuePlace = new Map<string, number>()

  const goal = (it: Item) => {
    const b = it.box
    if (b.mode === 'queue' && b.at !== 'merged') return stationAt(b.at) - 2.4 - Math.min(3, queuePlace.get(b.id) ?? 0) * QUEUE_GAP
    return stationAt(b.at)
  }
  const queues = () => {
    const n: Record<string, number> = {}
    queuePlace = new Map()
    for (const { box } of items.values()) if (box.mode === 'queue') queuePlace.set(box.id, (n[box.at] = (n[box.at] ?? -1) + 1))
  }
  const snap = () => {
    for (const it of items.values()) { it.s = goal(it); it.red = null; it.due = 0; it.spot = ''; it.off.set(0, 0, 0) }
  }

  const update = (boxes: Box[]) => {
    const next = new Map<string, Item>(), fresh: Item[] = [], moved: Item[] = []
    for (const box of boxes) {
      if (next.has(box.id)) continue   // one id is one box
      let it = items.get(box.id)
      const look = box.size + box.repair
      if (!it) {
        it = {
          box, s: 0, red: null, due: 0, crate: crate(box.size, box.repair), look,
          x: 0, y: 0, z: 0, off: new THREE.Vector3(), last: new THREE.Vector3(), spot: '',
          hidden: true, more: 0, need: false, resting: false,
        }
        scene.add(it.crate)
        fresh.push(it)
      } else {
        if (it.look !== look) { scene.remove(it.crate); it.crate = crate(box.size, box.repair); it.look = look; scene.add(it.crate) }
        if (it.box.at !== box.at) moved.push(it)
        it.box = box
      }
      next.set(box.id, it)
    }
    for (const [id, it] of items) if (!next.has(id)) scene.remove(it.crate)
    items = next
    queues()
    const now = performance.now()
    // a box that appears later starts where the line starts for it: at its station, with no travel
    for (const it of fresh) it.s = goal(it)
    for (const it of moved) {
      it.due = Math.min(it.due || Infinity, now + MAX_TRAVEL)
      // back to an earlier station of the same row: take the red belt
      // (the station counts, not the queue place: a queue can end a little behind the box)
      const way = it.red ? null : redWay(it.s, stationAt(it.box.at))
      if (way) it.red = { ...way, d: 0 }
    }
    if (first || still() || document.hidden) snap()
    first = false
  }

  const travel = (dt: number, now: number) => {
    for (const it of items.values()) {
      const to = goal(it)
      if (!it.red && Math.abs(to - it.s) < .01) { it.s = to; it.due = 0; continue }
      it.due ||= now + MAX_TRAVEL
      if (now >= it.due || still()) { it.s = to; it.red = null; it.due = 0; continue }
      // faster when the box is behind, so that it arrives in time
      const left = it.red ? it.red.line.length - it.red.d + Math.abs(to - it.red.end) : Math.abs(to - it.s)
      let step = Math.max(SPEED, left / ((it.due - now) / 1000)) * dt
      if (it.red) {
        const rest = it.red.line.length - it.red.d
        if (step < rest) { it.red.d += step; continue }
        step -= rest
        it.s = it.red.end
        it.red = null
      }
      it.s += Math.sign(to - it.s) * Math.min(step, Math.abs(to - it.s))
    }
  }

  /** Finds the place of each box: on a belt, on a pad, or at a machine. */
  const place = (dt: number) => {
    const groups: Record<string, Item[]> = {}
    for (const it of items.values()) {
      const b = it.box, to = goal(it)
      it.resting = !it.red && Math.abs(to - it.s) < .01
      it.hidden = false
      it.more = 0
      it.need = b.mode === 'need' || (it.resting && (b.at === 'hub' || b.at === 'approval'))
      let spot = 'belt'
      if (!it.resting) {
        const p = it.red ? it.red.line.point(it.red.d) : MAIN.point(it.s)
        it.x = p.x; it.y = .17; it.z = p.z
        // the inserter lifts the box near the end of the trip
        if (!it.red && b.at !== 'merged') it.y += .6 * Math.max(0, 1 - Math.abs(to - it.s) / 1.6)
      } else if (b.at === 'merged') {
        it.hidden = true   // the box is in the rocket
      } else {
        const s = STATIONS[b.at], pad = b.at === 'hub' || b.at === 'approval'
        const queue = b.mode === 'queue' && !pad
        const lane = b.at === 'hub' ? (b.lane ?? 'answer') : ''
        const two = b.at === 'qa' || b.at === 'apply'
        const cap = pad || queue ? 4 : two ? 2 : 1
        const g = (groups[b.at + (queue ? 'q' : '') + lane] ||= [])
        const i = g.push(it) - 1
        const n = Math.min(i, cap - 1)
        if (i >= cap) { it.hidden = true; g[cap - 1].more++ }
        spot = b.at + (queue ? 'q' : '') + lane + n
        if (queue) {
          const p = MAIN.point(stationAt(b.at) - 2.4 - n * QUEUE_GAP)
          it.x = p.x; it.y = .17; it.z = p.z
        } else if (pad) {
          it.x = s.x + (lane ? (lane === 'merge' ? 1.9 : -1.9) : 0) + PAD[n][0]; it.y = .3; it.z = s.z + PAD[n][1]
        } else {
          it.x = s.x + (two ? (n ? 1.75 : -1.75) : 0); it.y = b.at === 'qa' ? 1.72 : b.at === 'ci' ? 1.7 : 1.42; it.z = s.z + .1
        }
      }
      // glide from the old place to the new one, and do not jump
      if (it.spot && it.spot !== spot && !it.hidden && !still()) it.off.copy(it.last).sub(it.crate.position.set(it.x, it.y, it.z))
      it.spot = it.hidden ? '' : spot
      it.off.multiplyScalar(Math.exp(-dt * 9))
      it.crate.position.set(it.x + it.off.x, it.y + it.off.y + Math.min(.6, Math.hypot(it.off.x, it.off.z) * .4), it.z + it.off.z)
      it.last.copy(it.crate.position)
      it.crate.visible = !it.hidden
    }
  }

  /* ---------- what moves ---------- */
  let time = 0, rocket = -1, launchWaits = false
  const busy = new Set<string>()
  let labOn = false
  type Puff = { x: number; y: number; z: number; age: number; size: number; steam: boolean }
  let puffs: Puff[] = []
  const puff = (x: number, y: number, z: number, size: number, steam = false) => { if (puffs.length < 400) puffs.push({ x, y, z, age: 0, size, steam }) }
  const rand = (a: number, b: number) => a + Math.random() * (b - a)

  const animate = (dt: number) => {
    busy.clear()
    busy.add('always')
    for (const it of items.values()) {
      if (it.resting && it.box.mode === 'work') busy.add(it.box.at)
      if (it.red) busy.add(it.red.driver)
    }
    if (labOn) busy.add('lab')
    const calm = still()
    world.labGlass.emissiveIntensity = labOn ? .85 + (calm ? 0 : .25 * Math.sin(time * 3)) : 0
    if (!calm) time += dt
    for (const p of kit.spin) if (!calm && busy.has(p.driver)) p.obj.rotation[p.axis] += p.speed * dt
    for (const i of kit.inserters) i.obj.rotation.y = !calm && busy.has(i.driver) ? (Math.max(-1, Math.min(1, Math.sin(time * 2.6 + i.phase) * 1.7)) * .5 + .5) * Math.PI : 0
    for (const t of world.beltTextures) t.offset.x = -(time * 1.4) % 1

    // the rocket waits until the merged box is at the silo
    if (launchWaits && ![...items.values()].some(it => it.box.at === 'merged' && !it.resting)) { launchWaits = false; rocket = 0 }
    if (rocket >= 0 && ((rocket += dt) > 8 || calm)) rocket = -1
    const up = rocket > 1.5 ? (rocket - 1.5) ** 2 * 1.5 : 0
    world.ship.visible = up < 45
    world.ship.position.y = .1 + up

    if (calm) puffs = []
    else {
      for (const s of kit.stacks) if (busy.has(s.driver) && Math.random() < dt * 3.6 * s.size) puff(s.x, s.y, s.z, s.size)
      if (rocket > .6 && up < 30) for (let i = 0; i < 4; i++) puff(world.silo.x + rand(-1.6, 1.6), .6 + up * rand(0, .9), world.silo.z + rand(-1.6, 1.6), rand(1.6, 3), true)
      for (const p of puffs) { p.age += dt / (p.steam ? 1.6 : 3.2); p.x += dt * .5; p.y += dt * (p.steam ? .2 : .8); p.z -= dt * .1 }
      puffs = puffs.filter(p => p.age < 1)
    }

    const inQA = [...items.values()].filter(it => it.resting && !it.hidden && it.box.at === 'qa' && it.box.mode === 'work')
    kit.labs.forEach((dome, i) => {
      const it = inQA[i]
      dome.material.emissive.set(it ? SIZE_COLOR[it.box.size] ?? '#223038' : '#223038')
      dome.material.emissiveIntensity = it ? .75 + (calm ? 0 : .4 * Math.sin(time * 6 + i * 2)) : .15
    })

    for (const p of puffs) smoke.add(p.x, p.y, p.z, p.steam ? lite : dark, (.5 + p.age * 2.1) * p.size, .55 * (1 - p.age) * Math.min(1, p.age * 8))
    kit.glow.forEach((g, i) => { if (busy.has(g.driver)) lights.add(g.x, g.y, g.z, g.color, g.size, g.alpha * (g.flicker && !calm ? .75 + .25 * Math.sin(time * 11 + i * 3) : 1) * .7) })
    for (const it of items.values()) if (it.need && it.resting && !it.hidden) lights.add(it.x, it.y + .5, it.z, needColor, 3.4, .12 + (calm ? 0 : .08 * Math.sin(time * 5)))
    if (rocket > .6 && world.ship.visible) lights.add(world.silo.x, world.ship.position.y, world.silo.z, fire, 7, .95)
    smoke.end()
    lights.end()
    smoke.uniforms.k.value = lights.uniforms.k.value = camera.scale * ren.getPixelRatio()
  }

  /* ---------- labels: real buttons, so keyboard and screen reader can use them ---------- */
  type Tag = HTMLButtonElement & { pick?: Pick; boxId?: string; key?: string; seen?: boolean }
  const made = new Map<string, Tag>()
  const tag = (key: string, pick: Pick, text: string, small: string, name: string, cls: string, x: number, y: number, z: number, boxId?: string) => {
    let e = made.get(key)
    if (!e) {
      e = document.createElement('button') as Tag
      e.type = 'button'
      const s = document.createElement('small')
      e.append(document.createElement('span'), s)
      tags.append(e)
      made.set(key, e)
    }
    e.pick = pick
    e.boxId = boxId
    e.seen = true
    const content = text + '\0' + small + '\0' + name
    if (e.key !== content) {   // text only: names come from agents and tickets
      e.key = content
      e.children[0].textContent = text
      e.children[1].textContent = small
      e.setAttribute('aria-label', name)
      e.title = boxId ? name : ''
    }
    if (e.className !== cls) e.className = cls
    const [a, b] = camera.toScreen(x, y, z), k = Math.min(1, camera.scale / 21)
    e.style.transform = `translate(${a.toFixed(1)}px,${b.toFixed(1)}px) translate(-50%,-100%) scale(${k.toFixed(3)})`
    return e
  }

  const label = () => {
    for (const e of made.values()) e.seen = false
    const all = [...items.values()]
    for (const [id, s] of Object.entries(STATIONS) as [Station, (typeof STATIONS)[Station]][]) {
      const n = id === 'merged' ? 0 : all.filter(it => it.box.at === id).length
      const text = id === 'lab' && labOn ? `${s.name} · in use` : n ? `${s.name} · ${n}` : s.name
      tag('s-' + id, { station: id }, text, s.role, `${text}. ${s.role}.`, 'fmap-station', s.x, 0, s.labelZ).style.setProperty('--c', s.color)
    }
    for (const [lane, name, dx, color] of [['answer', 'To answer', -1.9, '#e0701a'], ['merge', 'To merge', 1.9, '#5eb648']] as const) {
      const n = all.filter(it => it.box.at === 'hub' && (it.box.lane ?? 'answer') === lane).length
      tag('lane-' + lane, { station: 'hub' }, `${name} · ${n}`, '', `Hub. ${name}: ${n}`, 'fmap-station fmap-lane', STATIONS.hub.x + dx * 1.1, 0, LANE_Z).style.setProperty('--c', color)
    }
    // a tag on a pad must not be wider than its place
    tags.style.setProperty('--w', Math.round(Math.max(48, camera.scale * 1.72) / Math.min(1, camera.scale / 21)) + 'px')
    for (const it of all) {
      if (it.hidden) continue
      const b = it.box, at = STATIONS[b.at].name, p = it.crate.position
      const onPad = it.resting && (b.at === 'hub' || b.at === 'approval')
      const onBelt = it.resting && b.mode === 'queue' && !onPad
      // every second tag in a queue sits higher, so that neighbours do not cover each other
      // and a tag never goes up into the name of its station (21 is the height of a tag in pixels)
      const roof = it.resting ? (p.z - .1 - STATIONS[b.at].labelZ - 21 / camera.scale) / camera.lift(1) : Infinity
      const [y, z] = onPad ? [0, p.z + .5] : [Math.min(roof, p.y + 1.05 + (onBelt && Number(it.spot.slice(-1)) % 2 ? .9 : 0)), p.z - .1]
      const cls = 'fmap-box' + (it.need ? ' fmap-need' : '') + (onPad || onBelt ? ' fmap-narrow' : '')
      if (it.more && (onPad || onBelt))   // the last place of a pad or a queue shows the counter
        tag('m-' + it.spot, { station: b.at }, '+' + (it.more + 1), '', `${it.more + 1} more boxes at ${at}`, cls, p.x, y, z)
      else {
        tag('b-' + b.id, { box: b.id }, b.label, '', `${b.label}: ${b.size}, ${MODE_TEXT[b.mode]}, ${at}${b.repair ? ', repair' : ''}`, cls, p.x, y, z, b.id)
        if (it.more) tag('m-' + it.spot, { station: b.at }, '+' + it.more, '', `${it.more} more boxes at ${at}`, 'fmap-box', p.x + 1.3, p.y + .2, p.z + .6)
      }
    }
    for (const [key, e] of made) if (!e.seen) { e.remove(); made.delete(key) }
    root.classList.toggle('fmap-small', camera.scale < 24)
  }

  /* ---------- pointer: tags and models ---------- */
  const hit = (X: number, Y: number): Pick | null => {
    const g = camera.toGround(X, Y)
    for (const it of items.values()) {
      const p = it.crate.position
      if (!it.hidden && Math.abs(p.x - g.x) < .75 && Math.abs(p.z - camera.lift(p.y) - .35 - g.z) < .95) return { box: it.box.id }
    }
    for (const [id, s] of Object.entries(STATIONS)) if (Math.abs(s.x - g.x) < s.w && Math.abs(s.z - .4 - g.z) < s.d) return { station: id as Station }
    return null
  }
  let hovered: string | null = null
  const hover = (id: string | null, x: number, y: number) => {
    if (id || hovered) opts.onHover?.(id, x, y)
    hovered = id
  }
  gl.addEventListener('click', e => { const p = hit(...camera.at(e)); if (p) opts.onPick(p) }, { signal })
  tags.addEventListener('click', e => {
    const p = ((e.target as Element).closest('button') as Tag | null)?.pick
    if (p) opts.onPick(p)
  }, { signal })
  root.addEventListener('pointermove', e => {
    const [x, y] = camera.at(e), b = (e.target as Element).closest('button') as Tag | null
    const p = e.target === gl ? hit(x, y) : null
    if (e.target === gl) gl.style.cursor = p ? 'pointer' : ''
    hover(root.classList.contains('fmap-drag') ? null : b?.boxId ?? (p && 'box' in p ? p.box : null), x, y)
  }, { signal })
  root.addEventListener('pointerleave', () => hover(null, 0, 0), { signal })
  tags.addEventListener('focusin', e => {
    const b = e.target as Tag, r = b.getBoundingClientRect(), o = root.getBoundingClientRect()
    if (b.boxId) hover(b.boxId, r.right - o.left, r.top - o.top)
  }, { signal })
  tags.addEventListener('focusout', () => hover(null, 0, 0), { signal })
  // the browser scrolls a focused label into view; the camera moves the labels, so undo that scroll
  for (const e of [root, tags]) e.addEventListener('scroll', () => { e.scrollTop = e.scrollLeft = 0 }, { signal })

  /* ---------- loop ---------- */
  const size = () => {
    const w = Math.max(1, root.clientWidth), h = Math.max(1, root.clientHeight)
    ren.setPixelRatio(Math.min(2, devicePixelRatio || 1))
    ren.setSize(w, h, false)
    camera.resize(w, h)
  }
  const observer = new ResizeObserver(size)
  observer.observe(root)
  size()
  // when the tab is visible again, the boxes are in their real places at once
  document.addEventListener('visibilitychange', () => { if (!document.hidden) { queues(); snap(); rocket = -1; launchWaits = false } }, { signal })

  let last = 0, frameId = 0
  const tick = (t: number) => {
    const dt = Math.min(.05, (t - last) / 1000 || 0)
    last = t
    queues()
    travel(dt, performance.now())
    place(dt)
    animate(dt)
    camera.glide(dt)
    ren.render(scene, camera.cam3)
    label()
    frameId = requestAnimationFrame(tick)
  }
  frameId = requestAnimationFrame(tick)

  return {
    update,
    launch() { if (!still() && !document.hidden) launchWaits = true },
    setLab(on) { labOn = on },
    setActive: on => camera.setActive(on),
    destroy() {
      cancelAnimationFrame(frameId)
      observer.disconnect()
      abort.abort()
      scene.traverse(o => {
        const m = o as THREE.Mesh
        m.geometry?.dispose()
        for (const mat of [m.material ?? []].flat()) mat.dispose()
      })
      for (const m of Object.values(kit.mats)) m.dispose()
      for (const t of kit.textures) t.dispose()
      environment.dispose()
      sun.shadow.dispose()
      ren.dispose()
      ren.forceContextLoss()   // a browser allows only a few WebGL contexts
      root.remove()
    },
  }
}
