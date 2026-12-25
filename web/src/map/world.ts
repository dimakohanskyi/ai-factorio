// The ground, the belts and the layout: one building for each step of the pipeline.
import * as THREE from 'three'
import { BRASS, DARK, MID, STEEL, makeCanvas, type Kit } from './models'
import type { Station } from './index'

const ZA = -4.9, ZT = -3, ZR = -1.6, ZB = 6, ZF = 7.9, XE = 15.5, XW = -17.5, XF = -16, XM = 24.2
const P1 = '#4d8fd6', P2 = '#e0701a', P3 = '#5eb648', P4 = '#ffc53d', P5 = '#2fb5a5', P6 = '#53b8ff'

export type StationInfo = {
  name: string; role: string
  x: number; z: number   // centre of the building
  belt: number           // z of the belt that serves it
  color: string
  labelZ: number         // where the name label sits
  w: number; d: number   // half size of the click area
}
const top = (name: string, role: string, x: number, color = P1) => ({ name, role, x, z: -8.1, belt: ZA, color, labelZ: -10.95, w: 1.7, d: 2 })
const low = (name: string, role: string, x: number, color: string, w = 1.7) => ({ name, role, x, z: 3, belt: ZB, color, labelZ: .15, w, d: 2 })

export const STATIONS: Record<Station, StationInfo> = {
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
  hub: { name: 'Hub', role: 'Work that waits for you', x: 19.3, z: 2.4, belt: ZB, color: P4, labelZ: .1, w: 3.85, d: 2.4 },
  merged: { name: 'Merged', role: 'Work is on main', x: 21.4, z: -5.2, belt: -5.2, color: P3, labelZ: -8.75, w: 3.2, d: 3.4 },
  // its own platform: no belt, because no ticket goes through the lab
  lab: { name: 'Lab', role: 'Tries new skills', x: 30.2, z: -.6, belt: NaN, color: P5, labelZ: -4.9, w: 3, d: 3.6 },
  // its own platform too: it shows the data of the factory, it is not a step
  control: { name: 'Control room', role: 'Cost, time, quality', x: 30.2, z: 8, belt: NaN, color: P6, labelZ: 4.85, w: 3, d: 2.4 },
}
export const LANE_Z = 5.42
/** Offsets of the four places of a pad (approval, and each lane of the Hub). */
export const PAD: [number, number][] = [[-.87, 1.15], [.87, 1.15], [-.87, -.65], [.87, -.65]]

/* ---------- the two belt lines ---------- */
type Pt = { x: number; z: number }
const line = (xz: [number, number][]) => {
  const pts = xz.map(([x, z]) => ({ x, z })), at = [0]
  for (let i = 1; i < pts.length; i++) at.push(at[i - 1] + Math.hypot(pts[i].x - pts[i - 1].x, pts[i].z - pts[i - 1].z))
  return {
    length: at[at.length - 1],
    point(s: number): Pt {
      let i = 1
      while (i < pts.length - 1 && s > at[i]) i++
      const a = pts[i - 1], b = pts[i], t = Math.max(0, Math.min(1, (s - at[i - 1]) / (at[i] - at[i - 1] || 1)))
      return { x: a.x + (b.x - a.x) * t, z: a.z + (b.z - a.z) * t }
    },
  }
}
/** The yellow line: Explorer, along the top, back to the left, along the bottom, up to the rocket. */
export const MAIN = line([[-14.5, ZA], [XE, ZA], [XE, ZR], [XW, ZR], [XW, ZB], [XM, ZB], [XM, -2.2]])
const topLength = XE - -14.5, bottomStart = topLength + (ZR - ZA) + (XE - XW) + (ZB - ZR)
/** Distance along the yellow line of a point on its top or bottom row. */
const onTop = (x: number) => x - -14.5
const onBottom = (x: number) => bottomStart + (x - XW)
export const stationAt = (id: Station) => id === 'merged' ? MAIN.length : STATIONS[id].belt === ZA ? onTop(STATIONS[id].x) : onBottom(STATIONS[id].x)
const TOP_EXITS = [4.4, -11.2]   // x where the top red belt joins the yellow line: before Propose, before Intake
/**
 * The red belt for a box at distance s that goes back to the station at distance `to`. It joins the yellow line at `end`.
 * null: the box does not go back, or it goes from the bottom row to the top row, where no red belt goes.
 */
export const redWay = (s: number, to: number) => {
  if (to >= s - .01) return null
  const { x } = MAIN.point(s)
  if (to >= bottomStart) return { line: line([[x, ZB], [x, ZF], [XF, ZF], [XF, ZB]]), end: onBottom(XF), driver: 'back' }
  const exit = TOP_EXITS.find(e => onTop(e) < to)
  if (s > topLength || exit === undefined) return null
  return { line: line([[x, ZA], [x, ZT], [exit, ZT], [exit, ZA]]), end: onTop(exit), driver: 'back-top' }
}

export type World = { ship: THREE.Group; silo: Pt; beltTextures: THREE.Texture[]; labGlass: THREE.MeshStandardMaterial }

export function buildWorld(scene: THREE.Scene, kit: Kit): World {
  const { R, rr, cloud, texture, noise: [N1, N2, N3], add, cylinder, B, C, TOR, TX, part, light } = kit
  const S = STATIONS

  /* ---------- belts, straight and curved ---------- */
  const beltTexture = (chevron: string) => {
    const c = makeCanvas(128, 128), g = c.getContext('2d')!
    g.fillStyle = '#5a5650'; g.fillRect(0, 0, 128, 128)
    cloud(g, 128, 128, [[N2, 128, .3], [N3, 128, .3]])
    for (let x = 0; x < 128; x += 16) { g.fillStyle = '#0006'; g.fillRect(x, 0, 4, 128); g.fillStyle = '#fff1'; g.fillRect(x + 4, 0, 2, 128) }
    g.strokeStyle = chevron; g.lineWidth = 11; g.globalAlpha = .85
    for (const x of [14, 78]) { g.beginPath(); g.moveTo(x, 28); g.lineTo(x + 30, 64); g.lineTo(x, 100); g.stroke() }
    g.globalAlpha = 1; g.fillStyle = '#0008'; g.fillRect(0, 0, 128, 9); g.fillRect(0, 119, 128, 9)
    return texture(c)
  }
  const beltTextures = [beltTexture('#e0a62c'), beltTexture('#f0503a')]
  const beltMats = beltTextures.map(map => new THREE.MeshStandardMaterial({ map, roughness: .75, metalness: .15, side: THREE.DoubleSide }))
  const rail = ['#d09a30', '#c23c26']
  const belt = (x1: number, z1: number, x2: number, z2: number, k: 0 | 1) => {
    const l = Math.hypot(x2 - x1, z2 - z1), h = z1 === z2, g = new THREE.PlaneGeometry(l, .8)
    g.rotateX(-Math.PI / 2)
    const u = g.attributes.uv
    for (let i = 0; i < u.count; i++) u.setX(i, u.getX(i) * l)
    const m = new THREE.Mesh(g, beltMats[k]), cx = (x1 + x2) / 2, cz = (z1 + z2) / 2
    m.position.set(cx, .17, cz)
    m.rotation.y = Math.atan2(-(z2 - z1), x2 - x1)
    m.receiveShadow = true
    scene.add(m)
    for (const s of [-.45, .45]) {
      if (h) B(cx, .02, cz + s, l, .24, .12, rail[k], { b: .03 })
      else B(cx + s, .02, cz, .12, .24, l, rail[k], { b: .03 })
    }
    for (let q = .5; q < l; q++) {
      const x = x1 + (x2 - x1) * q / l, z = z1 + (z2 - z1) * q / l
      if (h) B(x, 0, z, .16, .1, 1.04, DARK, { b: .02 })
      else B(x, 0, z, 1.04, .1, .16, DARK, { b: .02 })
    }
  }
  const turn = (x: number, z: number, ax: number, az: number, bx: number, bz: number, k: 0 | 1) => {
    const px = x - ax * .5 + bx * .5, pz = z - az * .5 + bz * .5
    const at = (r: number, a: number) => [px + r * (-bx * Math.cos(a) + ax * Math.sin(a)), pz + r * (-bz * Math.cos(a) + az * Math.sin(a))]
    const p: number[] = [], u: number[] = [], id: number[] = []
    for (let i = 0; i <= 12; i++) {
      const a = i / 12 * 1.5708
      for (const [r, v] of [[.1, 0], [.9, 1]]) { const q = at(r, a); p.push(q[0], .17, q[1]); u.push(i / 12 * .8, v) }
      if (i) id.push(i * 2 - 2, i * 2 - 1, i * 2, i * 2 - 1, i * 2 + 1, i * 2)
    }
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.Float32BufferAttribute(p, 3))
    g.setAttribute('uv', new THREE.Float32BufferAttribute(u, 2))
    g.setAttribute('normal', new THREE.Float32BufferAttribute(p.map((_, i) => (i % 3 === 1 ? 1 : 0)), 3))
    g.setIndex(ax * bz - az * bx > 0 ? id.reverse() : id)
    const m = new THREE.Mesh(g, beltMats[k])
    m.receiveShadow = true
    scene.add(m)
    for (let i = 0; i < 8; i++) {
      const a = (i + .5) / 8 * 1.5708, q = at(.95, a), w = at(.95, a + .1)
      B(q[0], .02, q[1], .24, .24, .12, rail[k], { b: .02, ry: -Math.atan2(w[1] - q[1], w[0] - q[0]) })
    }
  }

  /* ---------- ground ---------- */
  const GW = 88, GH = 44, U = 26
  {
    const w = GW * U, h = GH * U, c = makeCanvas(w, h), g = c.getContext('2d')!
    const P = (x: number, z: number) => [(x + GW / 2) * U, (z + GH / 2) * U]
    g.fillStyle = '#7d6040'; g.fillRect(0, 0, w, h)
    cloud(g, w, h, [[N1, 1150, .3], [N1, 460, .18], [N2, 700, .2], [N3, 900, .2], [N3, 256, .25]])
    const lw = GW * 4, lh = GH * 4, m = makeCanvas(lw, lh), q = m.getContext('2d')!
    cloud(q, lw, lh, [[N1, 190, 1]], 'source-over'); cloud(q, lw, lh, [[N2, 150, .7], [N3, 180, .4]])
    const d = q.getImageData(0, 0, lw, lh)
    for (let i = 0; i < lw * lh; i++) {
      const x = i % lw / 4 - GW / 2 - 1.5, z = (i / lw | 0) / 4 - GH / 2 + 1.35
      const e = Math.max(Math.abs(x - 5) - 28, Math.abs(z) - 11.05) / 3, v = d.data[i * 4] / 255 * .6 + e * .5 - .28
      d.data.set([72 + R() * 16, 78 + R() * 16, 36 + R() * 8, Math.max(0, Math.min(1, v * 4)) * 240], i * 4)
    }
    q.putImageData(d, 0, 0)
    g.drawImage(m, 0, 0, w, h)
    for (let i = 0; i < 9000; i++) {
      g.fillStyle = ['#0003', '#c9a87844', '#3a2a1855', '#8c714b77', '#4c522a77'][i % 5]
      g.beginPath(); g.ellipse(R() * w, R() * h, rr(.5, 2.6), rr(.4, 1.6), R() * 3, 0, 7); g.fill()
    }
    const slab = (x: number, z: number, a: number, b: number, col: string) => {
      const [px, py] = P(x, z)
      g.save(); g.beginPath(); g.rect(px, py, a * U, b * U); g.clip()
      g.fillStyle = col; g.fillRect(px, py, a * U, b * U); g.translate(px, py)
      cloud(g, a * U, b * U, [[N1, 900, .14], [N2, 420, .12], [N3, 260, .18]])
      for (const [s, l, o] of [['#0004', 2, 0], ['#fff2', 1, 2]] as const) {
        g.strokeStyle = s; g.lineWidth = l
        for (let i = 0; i <= a; i += 2) for (let j = 0; j <= b; j += 2) g.strokeRect(i * U + o, j * U + o, 2 * U - o, 2 * U - o)
      }
      g.restore()
    }
    slab(-19.5, -11.3, 46, 20.7, '#827d72')
    const zone = (x: number, z: number, a: number, b: number, col: string) => {
      const [px, py] = P(x, z)
      g.globalAlpha = .2; g.fillStyle = col; g.fillRect(px, py, a * U, b * U)
      g.globalAlpha = .75; g.strokeStyle = col; g.lineWidth = 3; g.strokeRect(px, py, a * U, b * U); g.globalAlpha = 1
    }
    zone(-17.2, -10.1, 16, 4.4, P1); zone(4.3, -10.1, 10.2, 4.4, P1); zone(-15.9, 1.1, 7.4, 4.1, P2); zone(-8.2, 1.1, 20.9, 4.1, P3); zone(15.2, 0, 8.2, 4.85, P4)
    const hazard = (x: number, z: number, a: number, b: number) => {
      const [px, py] = P(x, z)
      g.save(); g.beginPath(); g.rect(px, py, a * U, b * U); g.clip()
      g.fillStyle = '#1f1d1a'; g.fillRect(px, py, a * U, b * U)
      g.strokeStyle = '#e0ab2c'; g.lineWidth = 9
      for (let i = -b * U; i < (a + b) * U; i += 26) { g.beginPath(); g.moveTo(px + i, py + b * U); g.lineTo(px + i + b * U, py); g.stroke() }
      g.restore()
    }
    hazard(S.approval.x - 2.05, S.approval.z - 2, 4.1, .35); hazard(S.approval.x - 2.05, S.approval.z + 1.8, 4.1, .35)
    for (let i = 0; i < 34; i++) {
      const [x, y] = P(rr(-19, 24), rr(-10.7, 9)), r = rr(8, 34), k = g.createRadialGradient(x, y, 0, x, y, r)
      k.addColorStop(0, '#17110b88'); k.addColorStop(1, '#17110b00'); g.fillStyle = k; g.fillRect(x - r, y - r, 2 * r, 2 * r)
    }
    const map = texture(c)
    map.wrapS = map.wrapT = THREE.ClampToEdgeWrapping
    const bump = texture(c, false)
    bump.wrapS = bump.wrapT = THREE.ClampToEdgeWrapping
    const ground = new THREE.Mesh(new THREE.PlaneGeometry(GW, GH).rotateX(-Math.PI / 2),
      new THREE.MeshStandardMaterial({ map, bumpMap: bump, bumpScale: 2.4, roughness: .95, metalness: 0 }))
    ground.receiveShadow = true
    scene.add(ground)
    scene.background = new THREE.Color('#2b2415')
  }

  /* ---------- the two lines ---------- */
  belt(-14.5, ZA, XE - .5, ZA, 0); turn(XE, ZA, 1, 0, 0, 1, 0); belt(XE, ZA + .5, XE, ZR - .5, 0); turn(XE, ZR, 0, 1, -1, 0, 0)
  belt(XE - .5, ZR, XW + .5, ZR, 0); turn(XW, ZR, -1, 0, 0, 1, 0); belt(XW, ZR + .5, XW, ZB - .5, 0); turn(XW, ZB, 0, 1, 1, 0, 0)
  belt(XW + .5, ZB, XM - .5, ZB, 0); turn(XM, ZB, 1, 0, 0, -1, 0); belt(XM, ZB - .5, XM, -1.9, 0)
  belt(19.9, ZF, XF + .5, ZF, 1); turn(XF, ZF, -1, 0, 0, -1, 1); belt(XF, ZF - .5, XF, ZB + .5, 1)
  const XI = TOP_EXITS[1]
  belt(S['plan-review'].x + .6, ZT, XI + .5, ZT, 1); turn(XI, ZT, -1, 0, 0, -1, 1)
  for (const x of TOP_EXITS) belt(x, ZT - .5, x, ZA + .5, 1)

  /* ---------- one building for each step ---------- */
  { // explorer: a terminal
    const { x, z } = S.explorer
    B(x, 0, z, 3.4, .22, 2.96, DARK, { b: .08 }); B(x, .2, z - .35, 3, 1.35, 1.7, '#8f8a80', { b: .14 }); B(x, 1.5, z - .35, 2.5, .2, 1.2, P1, { b: .08 }); B(x, .45, z + .52, 2.5, .95, .1, '#101614')
    for (let i = 0; i < 5; i++) B(x - .35 + (i % 2) * .2, .56 + i * .16, z + .59, 1.5 - (i % 3) * .4, .06, .03, '#6dff9a', { m: 'e', b: .01 })
    B(x, .2, z + 1.05, 2.5, .4, .7, MID, { b: .08 })
    for (let i = 0; i < 9; i++) B(x - .9 + i * .22, .58, z + 1.05, .16, .06, .4, '#d9d2c2', { b: .02 })
    C(x + 1.1, 1.6, z - .6, .05, 1.5, STEEL); C(x + 1.1, 3.05, z - .6, .14, .14, '#ff4a2e', { m: 'e' })
    light(x, 1, z + .9, 3, '#53ff8c', 'explorer', .4); light(x + 1.1, 3.1, z - .6, 1.2, '#ff4a2e', 'always')
  }
  kit.assembler(S.intake.x, S.intake.z, '#2f9a92', 'intake')
  kit.engine(S.preflight.x, S.preflight.z, 'preflight')
  for (const a of [-.55, .1]) kit.gauge(S.preflight.x + a, .95, S.preflight.z + .88)
  kit.assembler(S.propose.x, S.propose.z, '#3273d0', 'propose')
  { // plan review: a crystal
    const { x, z } = S['plan-review']
    B(x, 0, z, 2.96, .24, 2.96, DARK, { b: .08 }); B(x, .2, z, 1.9, .4, 1.9, '#7d66a6', { b: .12 })
    for (const a of [-1, 1]) for (const b of [-1, 1]) add(cylinder(.1, .08, 1.5, 8), x + a * .95, .2, z + b * .95, STEEL, { rx: -b * .3, rz: a * .3 })
    for (const y of [.75, 1.1]) TOR(x, y, z, .8 - y * .2, .07, BRASS)
    C(x, .5, z, .24, .75, '#c08bff', { m: 'e', r2: .16 }); C(x, 1.24, z, .6, .16, MID)
    light(x, 1, z, 3, '#a65cff', 'plan-review', .7)
  }
  for (const o of [-1.75, 1.75]) kit.assembler(S.apply.x + o, S.apply.z, '#e8761c', 'apply')
  TX(S.apply.x, .75, S.apply.z, .2, .8, BRASS)
  kit.furnace(S.ci.x, S.ci.z, 'ci', 1.35)
  { // GitHub checks: a radar
    const { x, z } = S['gh-checks']
    B(x, 0, z, 2.96, .24, 2.96, DARK, { b: .08 }); B(x, .2, z, 2, .6, 2, '#99a0a4', { b: .16 }); B(x, .3, z + 1, .9, .34, .12, '#111')
    for (const a of [-.25, 0, .25]) B(x + a, .4, z + 1.05, .12, .12, .05, a ? '#7dff6a' : '#ffcf4a', { m: 'e', b: .01 })
    C(x - .75, .7, z - .75, .3, .6, MID, { r2: .2 })
    const dish = part(sink => {
      B(0, 0, 0, .4, .3, .5, '#8a8a86', { ao: 0 })
      const s = new THREE.SphereGeometry(1.2, 30, 8, 0, 6.283, 0, 1.02).toNonIndexed()
      s.rotateX(Math.PI); s.translate(0, 1.2, 0)
      sink.l.push([s, new THREE.Matrix4().compose(new THREE.Vector3(0, .3, .1), new THREE.Quaternion().setFromEuler(new THREE.Euler(.95, 0, 0)), new THREE.Vector3(1, 1, 1)), '#d6d2c8', 1, 0])
      B(0, 1, 1, .18, .18, .18, '#d3402a', { ao: 0 })
    }, x - .75, 1.25, z - .75)
    kit.spin.push({ obj: dish, axis: 'y', speed: .8, driver: 'gh-checks' })
  }
  for (const o of [-1.75, 1.75]) kit.lab(S.qa.x + o, S.qa.z)
  { // evidence: a printer
    const { x, z } = S.evidence
    B(x, 0, z, 2.96, .22, 2.96, DARK, { b: .08 }); B(x, .2, z - .2, 2.6, 1.05, 2.1, '#8f8a80', { b: .16 }); B(x, 1.2, z - .2, 2.3, .16, 1.8, '#d8ab22', { b: .06 })
    for (const a of [-.5, .5]) TX(x, 1.1, z + .86 + a * .24, .13, 2, STEEL)
    B(x, .42, z + 1.2, 1.4, .05, .9, '#f1ecdf', { m: 'p', b: .01, rx: .22 })
    for (let i = 0; i < 4; i++) B(x - .1, .49 - i * .04, z + .95 + i * .17, .9 - (i % 2) * .3, .02, .05, '#4b463e', { b: .005, rx: .22 })
    kit.lamp(x + 1.05, 1.36, z + .5, '#7dff6a', 'evidence', .9)
  }
  { // your approval: a desk
    const { x, z } = S.approval
    B(x, 0, z, 3.9, .26, 3.4, '#6a6459', { b: .07 }); B(x, .24, z, 3.5, .05, 3, '#8d6a2a', { b: .02 })
    for (const a of [-1.8, 1.8]) for (const b of [-1.5, 1.5]) { C(x + a, .2, z + b, .08, .8, MID); kit.lamp(x + a, 1, z + b, '#ffb02e', 'always', 1.7) }
  }
  { // the Hub: two bays with four marked places each
    const { x, z } = S.hub
    B(x, 0, z, 7.7, .26, 4.2, '#6a6459', { b: .07 }); B(x, .24, z, .16, .5, 3.9, MID, { b: .03 }); B(x, .24, z - 1.98, 7.5, .62, .16, MID, { b: .03 })
    for (let i = 0; i < 15; i++) B(x - 3.5 + i * .5, .86, z - 1.98, .25, .06, .18, i % 2 ? '#1c1a17' : '#e0a82c', { b: .01, ao: 0 })
    for (const l of [-1.9, 1.9]) for (const [dx, dz] of PAD) B(x + l + dx, .25, z + dz, 1.4, .03, 1.3, l < 0 ? '#b5602a' : '#4f8f3e', { b: .01, ao: 0 })
    for (const a of [-3.72, 3.72]) for (const b of [-1.95, 1.95]) { C(x + a, .2, z + b, .08, .9, MID); kit.lamp(x + a, 1.1, z + b, '#ffb02e', 'always', 1.6) }
  }
  { // merged: the silo
    const { x, z } = S.merged
    B(x, 0, z, 6.4, .3, 6.4, '#8a867d', { m: 'p', b: .12 }); B(x, .28, z, 5.8, .16, 5.8, '#98938a', { b: .08 }); C(x, .42, z, 2.45, .14, '#d2a02c', { s: 40 }); C(x, .48, z, 2.25, .12, '#66625b', { s: 40 }); C(x, .56, z, 1.75, .06, '#0b0a09', { s: 40 })
    TOR(x, .64, z, 1.82, .12, STEEL); kit.bolts(x, .58, z, 2.05, 18)
    for (const a of [-1, 1]) for (const b of [-1, 1]) {
      const p = x + a * 2.55, q = z + b * 2.55
      B(p, .4, q, .85, .9, .85, MID, { b: .1 }); B(p, 1.25, q, .65, .28, .65, '#c24c30', { b: .06 }); C(p, 1.5, q, .08, .9, STEEL, { r2: .05 })
      kit.lamp(p, 2.35, q, '#ff4a2e', 'always', 1.3)
    }
  }
  // the Lab: glass tubes, a screen and gears; all of it is dark and still when no session runs
  const labGlass = new THREE.MeshStandardMaterial({ color: '#33505a', emissive: '#35e0c0', emissiveIntensity: 0, transparent: true, opacity: .8, roughness: .1, metalness: .1 })
  {
    const { x, z } = S.lab
    B(x, 0, z, 6, .3, 7.2, '#8a867d', { m: 'p', b: .12 }); B(x, .28, z, 5.4, .12, 6.6, '#5f6d6b', { b: .06 })
    const glass = (g: THREE.BufferGeometry, gx: number, gy: number, gz: number) => {
      const m = new THREE.Mesh(g, labGlass)
      m.position.set(gx, gy, gz)
      scene.add(m)
    }
    for (const o of [-1.75, 0, 1.75]) {
      C(x + o, .38, z - 1.5, .82, .4, MID); TOR(x + o, .8, z - 1.5, .7, .08, P5)
      glass(new THREE.CylinderGeometry(.6, .6, 1.7, 24), x + o, 1.63, z - 1.5)
      C(x + o, 2.48, z - 1.5, .72, .24, STEEL); C(x + o, 2.72, z - 1.5, .2, .2, BRASS)
      light(x + o, 1.6, z - 1.2, 3, '#35e0c0', 'lab', .5)
    }
    TX(x, 2.82, z - 1.5, .09, 3.5, BRASS)
    B(x - .7, .38, z + 1.5, 3.1, .75, 1.5, '#99a0a4', { b: .1 }); B(x - 1.2, 1.12, z + 1, 1.7, 1, .2, DARK, { b: .05 })
    glass(new THREE.BoxGeometry(1.45, .74, .06), x - 1.2, 1.62, z + 1.14)
    C(x + .3, 1.12, z + 1.5, .22, .5, BRASS, { r2: .1 })
    C(x + 1.8, .38, z + 1.4, .75, .5, MID); kit.gear(x + 1.8, .92, z + 1.4, .62, 1.6, 'lab'); kit.gear(x + 1.8, .92, z + .35, .36, -2.6, 'lab', BRASS)
    light(x - 1.2, 1.6, z + 1.4, 2.4, '#35e0c0', 'lab', .5)
    kit.stacks.push({ x: x + 1.75, y: 2.95, z: z - 1.5, driver: 'lab', size: .5 })
  }
  { // control room: a wall screen and a desk; the screen is always on
    const { x, z } = S.control
    B(x, 0, z, 6, .3, 4.8, '#8a867d', { m: 'p', b: .12 }); B(x, .28, z, 5.4, .12, 4.2, '#5f6d6b', { b: .06 })
    B(x, .38, z - 1, 4.4, 1.7, 1, '#5d6a73', { b: .1 }); B(x, .6, z - .47, 4, 1.3, .08, '#0d1216', { b: .02 })
    ;[.35, .6, .45, .85, 1.1, .7, .95, .55, .8, .65, 1].forEach((q, i) => B(x - 1.7 + i * .34, .7, z - .42, .22, q, .03, i === 4 || i === 10 ? '#ffb547' : P6, { m: 'e', b: .01 }))
    B(x, .38, z + .9, 4, .5, .9, MID, { b: .08 })
    for (let i = 0; i < 10; i++) C(x - 1.53 + i * .34, .88, z + .9, .09, .06, i % 3 ? '#7dff6a' : '#ffcf4a', { m: 'e', s: 8 })
    C(x + 2.45, .38, z - 1, .05, 1.9, STEEL); kit.lamp(x + 2.45, 2.28, z - 1, P6, 'always', 1.1)
    light(x, 1.3, z, 4, P6, 'always', .35)
  }
  const ship = part(() => {
    C(0, 0, 0, .6, .4, MID, { r2: .76, ao: 0 }); C(0, .4, 0, .8, 2.2, '#e3dfd4', { s: 28, ao: 0 }); C(0, 1.2, 0, .82, .28, '#c43a24', { s: 28, ao: 0 }); C(0, 2.6, 0, .8, .55, '#e3dfd4', { r2: .6, s: 28, ao: 0 }); C(0, 3.15, 0, .6, .65, '#c43a24', { r2: .1, s: 28, ao: 0 })
    for (let i = 0; i < 4; i++) { const a = i * 1.571 + .785; B(Math.cos(a) * .92, .08, Math.sin(a) * .92, .64, 1, .1, '#c43a24', { ry: -a, ao: 0 }) }
    kit.TZ(0, 2.1, .76, .2, .16, '#2b4c5c', { ao: 0 })
  }, S.merged.x, .1, S.merged.z)

  // inserters: they move the boxes between the belts and the machines
  for (const [id, s] of Object.entries(S)) {
    if (id === 'merged' || id === 'lab' || id === 'control') continue
    const driver = id === 'approval' || id === 'hub' ? 'never' : id
    for (const o of id === 'qa' || id === 'apply' ? [-1.75, 1.75] : [0]) kit.inserter(s.x + o, s.belt - 1.2, driver)
  }
  for (const id of ['ci', 'gh-checks', 'qa', 'hub'] as const) kit.inserter(S[id].x, (ZB + ZF) / 2, 'back', true)
  for (const id of ['preflight', 'plan-review'] as const) kit.inserter(S[id].x, (ZA + ZT) / 2, 'back-top', true)

  /* ---------- the world outside the walls ---------- */
  const inside = (x: number, z: number) => x > -21 && x < 36 && z > -13.3 && z < (x > 25 ? 14 : 11) // a tree covers what stands behind it
  for (let i = 0; i < 40; i++) {
    const x = rr(-43, 43), z = rr(-21, 21)
    if (inside(x, z)) continue
    const g = new THREE.IcosahedronGeometry(rr(.3, .9), 1), p = g.attributes.position
    for (let k = 0; k < p.count; k++) {
      const v = 1 + .22 * Math.sin(p.getX(k) * 9 + p.getZ(k) * 7) * Math.cos(p.getY(k) * 8)
      p.setXYZ(k, p.getX(k) * v * 1.2, p.getY(k) * v * .75, p.getZ(k) * v)
    }
    g.computeVertexNormals()
    add(g, x, .12, z, '#80694d', { m: 'p' })
  }
  const leaf = new THREE.PlaneGeometry(.3, .22).toNonIndexed()
  for (let i = 0, trees = 0; i < 700 && trees < 230; i++) {
    const x = rr(-43, 43), z = rr(-21, 21)
    if (inside(x, z)) continue
    trees++
    const h = rr(1.5, 2.6), r = rr(.75, 1.25), c = R() < .16 ? ['#8b5a22', '#a06a28'] : R() < .4 ? ['#4d5526', '#626b30'] : ['#3a4a22', '#4b5c2b']
    C(x, 0, z, .11, h, '#4d3a28', { m: 'p', s: 6, r2: .05 })
    for (let q = 0; q < 150; q++) {
      const a = R() * 6.28, b = Math.acos(rr(-.5, 1)), e = r * rr(.55, 1.05)
      add(leaf, x + Math.sin(b) * Math.cos(a) * e, h + Math.cos(b) * e * .8, z + Math.sin(b) * Math.sin(a) * e, c[q % 2], { m: 'l', rx: rr(-1.9, -.5), ry: a, rz: rr(-.6, .6), ao: 0, j: .55 + .5 * (Math.cos(b) * .5 + .5) + rr(-.1, .1) })
    }
  }
  scene.add(kit.bake(kit.world))
  return { ship, silo: { x: S.merged.x, z: S.merged.z }, beltTextures, labGlass }
}
