// The 3D map of the factory. It shows the boxes that it gets; it knows nothing about the server.
import * as THREE from 'three'
import { createCamera } from './camera'
import { createFactory, LANE_Z, STATIONS } from './factory/factory.js'
import './map.css'

export type Station = 'explorer'|'intake'|'preflight'|'approval'|'propose'|'plan-review'|'apply'|'ci'|'gh-checks'|'qa'|'evidence'|'hub'|'merged'
  |'lab'|'control'   // places to click; no box goes there
export type Box = { id: string; label: string; size: 'quick'|'normal'|'large'; at: Station
  mode: 'work'|'queue'|'need'|'ready'; lane?: 'answer'|'merge'; repair: boolean }
export type Pick = { box: string } | { station: Station }

const NO_WEBGL = 'The map needs WebGL. Turn on hardware acceleration in the browser, then reload.'
const MODE_TEXT = { work: 'in work', queue: 'waits in a queue', need: 'needs you', ready: 'ready to start' }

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
  root.append(gl, vignette, tags)
  el.append(root)

  const abort = new AbortController(), signal = abort.signal
  const reduced = matchMedia('(prefers-reduced-motion: reduce)')
  const still = () => reduced.matches
  const camera = createCamera(root, gl, signal, still)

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

  // dirt goes on past the factory, into a haze: a turned camera sees no edge
  scene.background = new THREE.Color('#4a3a28')
  scene.fog = new THREE.Fog('#4a3a28', 120, 260)
  const land = new THREE.Mesh(new THREE.PlaneGeometry(900, 900).rotateX(-Math.PI / 2), new THREE.MeshStandardMaterial({ color: '#76593a', roughness: 1 }))
  land.position.y = -.05
  scene.add(land)
  const factory = createFactory()
  scene.add(factory.group)
  let labOn = false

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
    const all = factory.crates()
    for (const [id, s] of Object.entries(STATIONS) as [Station, (typeof STATIONS)[Station]][]) {
      const n = id === 'merged' ? 0 : all.filter(it => it.box.at === id).length
      const text = id === 'lab' && labOn ? `${s.name} · in use` : n ? `${s.name} · ${n}` : s.name
      tag('s-' + id, { station: id }, text, s.role, `${text}. ${s.role}.`, 'fmap-station', s.x, id === 'merged' ? 4.6 : id === 'hub' ? 1.2 : 3.4, id === 'hub' ? s.z - 2 : s.z - 1.5).style.setProperty('--c', s.color)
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
      const [y, z] = onPad ? [0, p.z + .5] : [p.y + 1.15 + (onBelt && Number(it.spot.slice(-1)) % 2 ? .9 : 0), p.z]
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
  const ground = new THREE.Plane(new THREE.Vector3(0, 1, 0), -.6), point = new THREE.Vector3()
  const hit = (X: number, Y: number): Pick | null => {
    const ray = camera.ray(X, Y)
    let near = Infinity, box: string | null = null
    for (const it of factory.crates()) {
      if (it.hidden) continue
      const d = ray.intersectObject(it.crate)[0]?.distance ?? Infinity
      if (d < near) { near = d; box = it.box.id }
    }
    if (box) return { box }
    if (!ray.ray.intersectPlane(ground, point)) return null
    for (const [id, s] of Object.entries(STATIONS)) if (Math.abs(s.x - point.x) < s.w && Math.abs(s.z - point.z) < s.d) return { station: id as Station }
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
  document.addEventListener('visibilitychange', () => { if (!document.hidden) factory.snap() }, { signal })

  let last = 0, frameId = 0
  const tick = (t: number) => {
    const dt = Math.min(.05, (t - last) / 1000 || 0)
    last = t
    factory.animate(t / 1000, still())
    camera.glide(dt)
    ren.render(scene, camera.cam3)
    label()
    frameId = requestAnimationFrame(tick)
  }
  frameId = requestAnimationFrame(tick)

  return {
    update: boxes => factory.update(boxes),
    launch() { if (!still() && !document.hidden) factory.launch() },
    setLab(on) { labOn = on; factory.setLab(on) },
    setActive: on => camera.setActive(on),
    destroy() {
      cancelAnimationFrame(frameId)
      observer.disconnect()
      abort.abort()
      factory.dispose()
      land.geometry.dispose()
      land.material.dispose()
      environment.dispose()
      sun.shadow.dispose()
      ren.dispose()
      ren.forceContextLoss()   // a browser allows only a few WebGL contexts
      root.remove()
    },
  }
}
