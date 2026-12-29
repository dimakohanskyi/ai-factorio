// The factory as one three.js group: no renderer, camera, lights or data of its own, so another scene can hold it.
// All art is original: model.py makes the meshes, and the textures are drawn here.
import * as THREE from 'three'
import MESHES from './meshes.js'
import { createBoxes } from './boxes.js'

/** Seeded, so that the factory looks the same at each load. */
const seeded = (seed = 11) => () => (seed = (seed * 16807) % 2147483647) / 2147483647
const SIZE_COLOR = { quick: '#e2402e', normal: '#2e9be6', large: '#a64de0' }
const canvas = (w, h) => Object.assign(document.createElement('canvas'), { width: w, height: h })
const texture = c => { const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 8; return t }

/* ---------- the layout ---------- */
const ZA = -4.9, ZT = -3, ZR = -1.6, ZB = 6, ZF = 7.9, XE = 15.5, XW = -17.5, XF = -16, XM = 24.2
export const LANE_Z = 5.42
const P1 = '#4d8fd6', P2 = '#e0701a', P3 = '#5eb648', P4 = '#ffc53d'
// x, z: centre of the building; belt: z of its belt; w, d: half size of the click area
const top = (name, role, x, color = P1) => ({ name, role, x, z: -8.1, belt: ZA, color, w: 1.7, d: 2 })
const low = (name, role, x, color, w = 1.7) => ({ name, role, x, z: 3, belt: ZB, color, w, d: 2 })
export const STATIONS = {
  explorer: top('Explorer', 'Writes the ticket', -14.5),
  intake: top('Intake', 'Checks the ticket', -9),
  preflight: top('Preflight', 'Builds main first', -3.6),
  approval: top('Your approval', 'You say yes or no', 1.5, P4),
  propose: top('Propose', 'Writes the plan', 6.6),
  'plan-review': top('Plan review', 'Checks large plans', 12),
  apply: low('Apply', 'Writes the code', -12.2, P2, 3.3),
  ci: low('CI', 'Build, lint, all tests', -6.3, P3),
  'gh-checks': low('GitHub checks', 'Waits for the PR', -1.4, P3),
  qa: low('QA', 'Runs the program', 4.8, P3, 3.3),
  evidence: low('Evidence', 'Reports on the PR', 10.7, P3),
  hub: { name: 'Hub', role: 'Work that waits for you', x: 19.3, z: 2.4, belt: ZB, color: P4, w: 3.85, d: 2.4 },
  merged: { name: 'Merged', role: 'Work is on main', x: 21.4, z: -5.2, color: P3, w: 3.2, d: 3.4 },
  // their own platforms: no belt, because no ticket goes there
  lab: { name: 'Lab', role: 'Tries new skills', x: 30.2, z: -.6, color: '#2fb5a5', w: 3, d: 3.6 },
  control: { name: 'Control room', role: 'Cost, time, quality', x: 30.2, z: 8, color: '#53b8ff', w: 3, d: 2.4 },
}
const TWICE = ['apply', 'qa']   // two machines side by side
const MAIN = [[-14.5, ZA], [XE, ZA], [XE, ZR], [XW, ZR], [XW, ZB], [XM, ZB], [XM, -1.9]]
const RED = [
  [[12.6, ZT], [-11.2, ZT], [-11.2, ZA + .5]],
  [[4.4, ZT], [4.4, ZA + .5]],
  [[19.9, ZF], [XF, ZF], [XF, ZB + .5]],
]

/** The wear on the metal: blotches, scratches and rust, drawn once. */
function grime() {
  const R = seeded(), c = canvas(512, 512), g = c.getContext('2d')
  g.fillStyle = '#e6e2da'; g.fillRect(0, 0, 512, 512)
  for (let i = 0; i < 2600; i++) { g.fillStyle = R() < .5 ? '#ffffff14' : '#00000012'; g.fillRect(R() * 512, R() * 512, 2 + R() * 14, 2 + R() * 14) }
  for (let i = 0; i < 120; i++) {
    g.strokeStyle = R() < .5 ? '#fff6' : '#0004'; g.lineWidth = .5 + R()
    const x = R() * 512, y = R() * 512
    g.beginPath(); g.moveTo(x, y); g.lineTo(x + R() * 80 - 40, y + R() * 28 - 14); g.stroke()
  }
  for (let i = 0; i < 30; i++) {
    const x = R() * 512, y = R() * 512, r = 8 + R() * 38, q = g.createRadialGradient(x, y, 0, x, y, r)
    q.addColorStop(0, '#7a431c77'); q.addColorStop(1, '#7a431c00'); g.fillStyle = q; g.fillRect(x - r, y - r, 2 * r, 2 * r)
  }
  const t = texture(c)
  t.wrapS = t.wrapT = THREE.RepeatWrapping
  return t
}

/* ---------- the platform: dirt, a concrete floor, painted zones ---------- */
const GROUND = { x0: -21, z0: -12.5, w: 56, h: 24.5 }
function ground() {
  const { x0, z0, w, h } = GROUND, U = 36, R = seeded(5), c = canvas(w * U, h * U), g = c.getContext('2d')
  const blot = (n, x, y, a, b, colors, size) => { for (let i = 0; i < n; i++) { g.fillStyle = colors[i % colors.length]; g.beginPath(); g.ellipse(x + R() * a, y + R() * b, size * (.3 + R()), size * (.2 + R() * .7), R() * 3, 0, 7); g.fill() } }
  g.fillStyle = '#7d6040'; g.fillRect(0, 0, c.width, c.height)
  blot(550, 0, 0, c.width, c.height, ['#5c452c22', '#9a7b5422', '#4c522a1c'], 60)
  blot(9000, 0, 0, c.width, c.height, ['#0003', '#c9a87844', '#3a2a1855', '#8c714b77', '#4c522a77'], 3)
  const px = x => (x - x0) * U, pz = z => (z - z0) * U
  const rect = (x, z, a, b) => [px(x), pz(z), a * U, b * U]
  g.fillStyle = '#827d72'; g.fillRect(...rect(-19.5, -11.3, 46, 20.7))
  blot(2500, px(-19.5), pz(-11.3), 46 * U, 20.7 * U, ['#0000000d', '#ffffff0a', '#4a3a2a12'], 16)
  for (let i = -19.5; i < 26.5; i += 2) for (let j = -11.3; j < 9.4; j += 2) {
    g.strokeStyle = '#0004'; g.lineWidth = 2; g.strokeRect(px(i), pz(j), 2 * U, Math.min(2, 9.4 - j) * U)
  }
  for (const [x, z, a, b, col] of [[-17.2, -10.1, 16, 4.4, '#4d8fd6'], [4.3, -10.1, 10.2, 4.4, '#4d8fd6'], [-15.9, 1.1, 7.4, 4.1, '#e0701a'], [-8.2, 1.1, 20.9, 4.1, '#5eb648'], [15.2, 0, 8.2, 4.85, '#ffc53d']]) {
    g.globalAlpha = .18; g.fillStyle = col; g.fillRect(...rect(x, z, a, b))
    g.globalAlpha = .75; g.strokeStyle = col; g.lineWidth = 4; g.strokeRect(...rect(x, z, a, b)); g.globalAlpha = 1
  }
  for (let i = 0; i < 40; i++) {
    const x = R() * c.width, y = R() * c.height, r = 12 + R() * 40, q = g.createRadialGradient(x, y, 0, x, y, r)
    q.addColorStop(0, '#17110b77'); q.addColorStop(1, '#17110b00'); g.fillStyle = q; g.fillRect(x - r, y - r, 2 * r, 2 * r)
  }
  const top = new THREE.MeshStandardMaterial({ map: texture(c), roughness: .95 })
  const side = new THREE.MeshStandardMaterial({ color: '#3a2c1e', roughness: 1 })
  const slab = new THREE.Mesh(new THREE.BoxGeometry(w, 1.2, h), [side, side, top, side, side, side])
  slab.position.set(x0 + w / 2, -.6, z0 + h / 2)
  slab.receiveShadow = true
  return slab
}

const decode = (text, Type) => new Type(Uint8Array.from(atob(text), ch => ch.charCodeAt(0)).buffer)

function createModels() {
  const wear = grime(), materials = new Map(), geometries = new Map()
  const material = (finish, color) => {
    const key = finish + color
    if (!materials.has(key)) materials.set(key,
      finish === 'e' ? new THREE.MeshBasicMaterial({ color, toneMapped: false })
        : finish === 'g' ? new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: .25, transparent: true, opacity: .55, roughness: .08, depthWrite: false })
          : new THREE.MeshStandardMaterial({ color, map: wear, metalness: finish === 'm' ? .34 : .05, roughness: finish === 'm' ? .5 : .85 }))
    return materials.get(key)
  }
  const geometry = mesh => {
    if (!geometries.has(mesh)) {
      const p = Float32Array.from(decode(mesh.p, Int16Array), v => v / 2000)
      const n = Float32Array.from(decode(mesh.n, Int8Array), v => v / 127)
      const uv = new Float32Array(p.length / 3 * 2)   // box projection: the models carry no UVs
      for (let i = 0; i < p.length; i += 3) {
        const ax = Math.abs(n[i]), ay = Math.abs(n[i + 1]), az = Math.abs(n[i + 2])
        const [u, v] = ay >= ax && ay >= az ? [p[i], p[i + 2]] : ax > az ? [p[i + 2], p[i + 1]] : [p[i], p[i + 1]]
        uv[i / 3 * 2] = u * .3; uv[i / 3 * 2 + 1] = v * .3
      }
      const g = new THREE.BufferGeometry()
      g.setAttribute('position', new THREE.BufferAttribute(p, 3))
      g.setAttribute('normal', new THREE.BufferAttribute(n, 3))
      g.setAttribute('uv', new THREE.BufferAttribute(uv, 2))
      g.setIndex(new THREE.BufferAttribute(decode(mesh.i, Uint16Array), 1))
      geometries.set(mesh, g)
    }
    return geometries.get(mesh)
  }
  const shadows = (m, finish) => { m.castShadow = finish === 'm' || finish === 'p'; m.receiveShadow = m.castShadow; return m }
  /** One copy of a model; its moving parts are collected into `moving`. */
  const model = (name, moving) => {
    const out = new THREE.Group()
    for (const [partName, part] of Object.entries(MESHES[name])) {
      const group = new THREE.Group()
      group.name = partName
      if (part.at) { group.position.fromArray(part.at); moving.push({ group, axis: part.axis, speed: part.speed }) }
      for (const mesh of part.meshes) group.add(shadows(new THREE.Mesh(geometry(mesh), material(mesh.finish, mesh.color)), mesh.finish))
      out.add(group)
    }
    return out
  }
  /** One draw call for each material of a still model, however many copies there are. */
  const many = (name, count, parent) => {
    const meshes = Object.values(MESHES[name]).flatMap(part => part.meshes).map(mesh => {
      const m = shadows(new THREE.InstancedMesh(geometry(mesh), material(mesh.finish, mesh.color), count), mesh.finish)
      m.frustumCulled = false
      parent.add(m)
      return m
    })
    return { set(i, matrix) { for (const m of meshes) { m.setMatrixAt(i, matrix); m.instanceMatrix.needsUpdate = true } } }
  }
  return { model, many }
}

/** A belt route with round corners: its length, its pieces and the point at a distance. */
function route(points) {
  const pieces = [], v = ([x, z]) => new THREE.Vector2(x, z)
  let from = v(points[0])
  for (let i = 1; i < points.length; i++) {
    const to = v(points[i]), dir = to.clone().sub(v(points[i - 1])).normalize()
    if (i === points.length - 1) { pieces.push({ from, dir, length: from.distanceTo(to) }); break }
    const next = v(points[i + 1]).sub(to).normalize(), end = to.clone().addScaledVector(dir, -.5)
    pieces.push({ from, dir, length: from.distanceTo(end) })
    pieces.push({ centre: end.clone().addScaledVector(next, .5), a: next.clone().negate(), b: dir, length: Math.PI / 4 })
    from = to.clone().addScaledVector(next, .5)
  }
  const length = pieces.reduce((n, p) => n + p.length, 0)
  const at = s => {
    let p
    for (const [i, piece] of pieces.entries()) { p = piece; if (s <= p.length || i === pieces.length - 1) break; s -= p.length }
    if (!p.centre) return { x: p.from.x + p.dir.x * s, z: p.from.y + p.dir.y * s, angle: Math.atan2(-p.dir.y, p.dir.x) }
    const t = s / .5, c = Math.cos(t), n = Math.sin(t)
    return {
      x: p.centre.x + .5 * (p.a.x * c + p.b.x * n), z: p.centre.y + .5 * (p.a.y * c + p.b.y * n),
      angle: Math.atan2(-(p.b.y * c - p.a.y * n), p.b.x * c - p.a.x * n),
    }
  }
  return { pieces, length, at }
}

/** The yellow line and the red return lines. */
function belts(models, group) {
  const yellow = beltSet(models, group, [route(MAIN)], '', 0), red = beltSet(models, group, RED.map(route), '_red', .004)
  return time => { yellow(time); red(time) }
}
function beltSet(models, group, lines, colour, lift) {
  const matrix = new THREE.Matrix4(), q = new THREE.Quaternion(), UP = new THREE.Vector3(0, 1, 0)
  const straights = lines.flatMap(l => l.pieces.filter(p => !p.centre))
  const corners = lines.flatMap(l => l.pieces.filter(p => p.centre))
  const place = (x, y, z, angle, sx = 1) => matrix.compose(new THREE.Vector3(x, y, z), q.setFromAxisAngle(UP, angle), new THREE.Vector3(sx, 1, 1))
  const frames = models.many('belt' + colour, straights.reduce((n, p) => n + Math.ceil(p.length), 0), group)
  let i = 0
  for (const p of straights) {
    const n = Math.ceil(p.length), step = p.length / n
    for (let k = 0; k < n; k++) frames.set(i++, place(p.from.x + p.dir.x * step * (k + .5), 0, p.from.y + p.dir.y * step * (k + .5), Math.atan2(-p.dir.y, p.dir.x), step))
  }
  const turns = models.many('turn' + colour, corners.length, group)
  corners.forEach((p, k) => {
    // the model covers the angles 0..90 (Blender x to y, which is three's x to -z)
    const a = Math.atan2(-p.a.y, p.a.x), b = Math.atan2(-p.b.y, p.b.x)
    turns.set(k, place(p.centre.x, 0, p.centre.y, Math.sin(b - a) > 0 ? a : b))
  })
  const counts = lines.map(l => Math.floor(l.length / .25))
  const treads = models.many('tread' + colour, counts.reduce((a, b) => a + b, 0), group)
  return time => {
    let t = 0
    lines.forEach((l, k) => {
      const step = l.length / counts[k]
      for (let j = 0; j < counts[k]; j++) {
        const p = l.at((j * step + time * .6) % l.length)
        treads.set(t++, place(p.x, lift, p.z, p.angle))
      }
    })
  }
}

/* ---------- glows and smoke ---------- */
function puff() {
  const c = canvas(64, 64), g = c.getContext('2d'), q = g.createRadialGradient(32, 32, 0, 32, 32, 32)
  q.addColorStop(0, '#ffff'); q.addColorStop(1, '#fff0'); g.fillStyle = q; g.fillRect(0, 0, 64, 64)
  return texture(c)
}
// station, offset from its centre, size, colour
const GLOWS = [
  ['explorer', 0, 1.1, .9, 2.6, '#53ff8c'], ['ci', 0, .7, 1.5, 2.6, '#ff7a1a'], ['plan-review', 0, 1.25, 0, 3, '#a65cff'],
  ['qa', -1.75, 1.2, 0, 3, '#59d0ff'], ['qa', 1.75, 1.2, 0, 3, '#59d0ff'], ['control', 0, 1.3, 0, 4, '#53b8ff'],
  ['lab', -1.75, 1.6, -1.2, 2.6, '#35e0c0'], ['lab', 0, 1.6, -1.2, 2.6, '#35e0c0'], ['lab', 1.75, 1.6, -1.2, 2.6, '#35e0c0'],
]
const SMOKE = [['intake', 1.04, 2.1, -.95], ['propose', 1.04, 2.1, -.95], ['apply', -.71, 2.1, -.95], ['apply', 2.79, 2.1, -.95], ['preflight', -.9, 2.5, -.95], ['ci', -.55, 3.4, -.5]]

export function createFactory() {
  const models = createModels(), group = new THREE.Group(), moving = [], arms = [], domes = []
  group.add(ground())
  /** A still or moving model; `driver` says whose work moves it. */
  const stand = (name, x, z, driver) => {
    const from = moving.length, m = models.model(name, moving)
    for (const part of moving.slice(from)) part.driver = driver
    m.position.set(x, 0, z)
    group.add(m)
    return m
  }
  let labGlass
  for (const [id, s] of Object.entries(STATIONS)) {
    for (const o of TWICE.includes(id) ? [-1.75, 1.75] : [0]) {
      const m = stand(id, s.x + o, s.z, id === 'control' ? 'always' : id)
      // the glass of QA and of the Lab lights up with its work, so each has its own material
      if (id === 'qa' || id === 'lab') m.traverse(mesh => {
        if (!mesh.material?.transparent) return
        const own = mesh.material = id === 'lab' ? (labGlass ||= mesh.material.clone()) : mesh.material.clone()
        if (id === 'qa') domes.push(own)
      })
      if (s.belt !== undefined) arms.push(['inserter', s.x + o, s.belt - 1.2, id])
    }
  }
  for (const id of ['ci', 'gh-checks', 'qa', 'hub']) arms.push(['inserter_red', STATIONS[id].x, (ZB + ZF) / 2, 'back'])
  for (const id of ['preflight', 'plan-review']) arms.push(['inserter_red', STATIONS[id].x, (ZA + ZT) / 2, 'back-top'])
  for (const arm of arms) stand(...arm)
  const rocket = stand('rocket', STATIONS.merged.x, STATIONS.merged.z)
  rocket.position.y = .1

  const run = belts(models, group), soft = puff()
  const boxes = createBoxes({ group, models, route, layout: { STATIONS, MAIN, ZA, ZT, ZB, ZF, XF } })
  const sprite = (color, additive, opacity) => {
    const s = new THREE.Sprite(new THREE.SpriteMaterial({ map: soft, color, opacity, transparent: true, depthWrite: false, toneMapped: false, blending: additive ? THREE.AdditiveBlending : THREE.NormalBlending }))
    group.add(s)
    return s
  }
  const glows = GLOWS.map(([id, x, y, z, size, color]) => {
    const s = sprite(color, true, .28)
    s.position.set(STATIONS[id].x + x, y, STATIONS[id].z + z)
    s.scale.setScalar(size)
    return { s, driver: id === 'control' ? 'always' : id }
  })
  const smoke = SMOKE.flatMap(([id, x, y, z]) => [0, 1, 2, 3, 4].map(i => ({ s: sprite('#c9c2b6', false, 0), driver: id, x: STATIONS[id].x + x, y, z: STATIONS[id].z + z, phase: i / 5 })))
  const alerts = []
  let last = null, clock = 0, launch = -1, waiting = false, labOn = false

  return {
    group,
    /** The crates to show. */
    update: boxes.update,
    /** Each crate: its box, its mesh, and whether it rests, hides, needs you or stands for more. */
    crates: boxes.list,
    /** The rocket starts when the merged crate is at the silo. */
    launch() { waiting = true },
    setLab(on) { labOn = on },
    /** Puts all crates in their places at once. */
    snap() { boxes.snap(); launch = -1; waiting = false },
    /** Moves everything. `time` is in seconds. With `calm`, nothing moves: for reduced motion. */
    animate(time, calm = false) {
      const dt = last === null ? 0 : Math.min(.05, time - last)
      last = time
      if (calm) { boxes.snap(); launch = -1; waiting = false }
      else clock += dt
      const busy = boxes.animate(time, calm ? 0 : dt).add('always')
      if (labOn) busy.add('lab')
      run(clock)
      for (const m of moving) {
        if (m.axis === 'swing') m.group.rotation.y = !calm && busy.has(m.driver) ? Math.sin(clock * 2.6 + m.group.parent.position.x) * 1.1 : 0
        else if (!calm && busy.has(m.driver)) m.group.rotation[m.axis] += m.speed * dt
      }
      for (const g of glows) g.s.visible = busy.has(g.driver)
      if (labGlass) labGlass.emissiveIntensity = labOn ? .85 + (calm ? 0 : .25 * Math.sin(clock * 3)) : 0
      // each dome of QA takes the colour of the crate that it checks
      const inQA = boxes.list().filter(c => c.resting && !c.hidden && c.box.at === 'qa' && c.box.mode === 'work')
      domes.forEach((dome, i) => {
        const c = inQA[i]
        dome.emissive.set(c ? SIZE_COLOR[c.box.size] ?? SIZE_COLOR.normal : '#223038')
        dome.emissiveIntensity = c ? .75 + (calm ? 0 : .4 * Math.sin(clock * 6 + i * 2)) : .15
      })
      for (const p of smoke) {
        const t = (clock * .35 + p.phase) % 1
        p.s.visible = !calm && busy.has(p.driver)
        p.s.position.set(p.x + t * .7, p.y + t * 2.2, p.z)
        p.s.scale.setScalar(.45 + t * 1.3)
        p.s.material.opacity = .34 * (1 - t) * Math.min(1, t * 6)
      }
      const need = boxes.list().filter(c => c.need && c.resting && !c.hidden)
      while (alerts.length < need.length) alerts.push(sprite('#ff5a3a', true, .2))
      alerts.forEach((a, i) => {
        a.visible = i < need.length
        if (!a.visible) return
        a.position.copy(need[i].crate.position).y += .5
        a.scale.setScalar(2.6)
        a.material.opacity = .16 + (calm ? 0 : .08 * Math.sin(clock * 5))
      })
      if (waiting && !boxes.merging()) { waiting = false; launch = 0 }
      if (launch >= 0 && (launch += dt) > 8) launch = -1
      const up = launch > 1.5 ? (launch - 1.5) ** 2 * 1.5 : 0
      rocket.visible = up < 45
      rocket.position.y = .1 + up
    },
    dispose() {
      group.traverse(o => {
        if (o.isInstancedMesh) o.dispose()
        if (!o.isSprite) o.geometry?.dispose()
        for (const m of [o.material ?? []].flat()) { m.map?.dispose(); m.dispose() }
      })
    },
  }
}
