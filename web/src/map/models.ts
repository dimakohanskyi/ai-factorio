// The modelling kit and the machines. All art is original code: no model or image files.
// createKit keeps all state per map, so that destroy and create again works.
import * as THREE from 'three'

export const STEEL = '#aaa59b', DARK = '#57534d', MID = '#7d776d', BRASS = '#b98a3c', RUST = '#86502c'

/** Who drives a moving part: a station id, 'back' and 'back-top' (boxes on a red belt), 'always' or 'never'. */
export type Driver = string
export type Glow = { x: number; y: number; z: number; size: number; color: THREE.Color; driver: Driver; alpha: number; flicker?: boolean }
export type Stack = { x: number; y: number; z: number; driver: Driver; size: number }
type MatKey = 'm' | 'p' | 'l' | 'e'
type Opt = { m?: MatKey; j?: number; ao?: number; b?: number; s?: number; r2?: number; rx?: number; ry?: number; rz?: number }
type Part = [THREE.BufferGeometry, THREE.Matrix4, string, number, number | undefined]
export type Sink = Record<MatKey, Part[]>

export const makeCanvas = (w: number, h: number) => Object.assign(document.createElement('canvas'), { width: w, height: h })
/** A small seeded random: the factory looks the same at each load. */
export const seeded = (seed = 11) => {
  const R = () => (seed = (seed * 16807) % 2147483647) / 2147483647
  return { R, rr: (a: number, b: number) => a + R() * (b - a) }
}

export type Kit = ReturnType<typeof createKit>

export function createKit(scene: THREE.Scene) {
  const { R, rr } = seeded()

  /* ---------- textures ---------- */
  const noise = (size: number) => {
    const c = makeCanvas(size, size), g = c.getContext('2d')!, d = g.createImageData(size, size)
    for (let i = 0; i < size * size; i++) { const v = R() * 255; d.data.set([v, v, v, 255], i * 4) }
    g.putImageData(d, 0, 0)
    return c
  }
  const N1 = noise(16), N2 = noise(64), N3 = noise(256)
  /** Draws noise layers [source, tile size, alpha] over a canvas. */
  const cloud = (g: CanvasRenderingContext2D, w: number, h: number, layers: [HTMLCanvasElement, number, number][], mode: GlobalCompositeOperation = 'overlay') => {
    g.globalCompositeOperation = mode
    g.imageSmoothingEnabled = true
    g.imageSmoothingQuality = 'high'
    for (const [src, size, a] of layers) {
      g.globalAlpha = a
      for (let x = 0; x < w; x += size) for (let y = 0; y < h; y += size) g.drawImage(src, x, y, size, size)
    }
    g.globalAlpha = 1
    g.globalCompositeOperation = 'source-over'
  }
  const textures: THREE.Texture[] = []
  const texture = (c: HTMLCanvasElement, srgb = true) => {
    const t = new THREE.CanvasTexture(c)
    t.wrapS = t.wrapT = THREE.RepeatWrapping
    t.anisotropy = 8
    if (srgb) t.colorSpace = THREE.SRGBColorSpace
    textures.push(t)
    return t
  }
  const grime = makeCanvas(512, 512)
  {
    const g = grime.getContext('2d')!
    g.fillStyle = '#e6e2da'
    g.fillRect(0, 0, 512, 512)
    cloud(g, 512, 512, [[N1, 512, .2], [N2, 512, .22], [N3, 512, .2]])
    for (let i = 0; i < 110; i++) {
      g.strokeStyle = R() < .5 ? '#fff5' : '#0004'
      g.lineWidth = rr(.5, 1.6)
      const x = R() * 512, y = R() * 512
      g.beginPath(); g.moveTo(x, y); g.lineTo(x + rr(-40, 40), y + rr(-14, 14)); g.stroke()
    }
    for (let i = 0; i < 26; i++) {
      const x = R() * 512, y = R() * 512, r = rr(8, 46), q = g.createRadialGradient(x, y, 0, x, y, r)
      q.addColorStop(0, '#7a431c88'); q.addColorStop(1, '#7a431c00')
      g.fillStyle = q
      g.fillRect(x - r, y - r, 2 * r, 2 * r)
    }
    g.strokeStyle = '#0009'
    g.lineWidth = 3
    for (const v of [2, 130, 258, 386]) g.strokeRect(v, -9, 128, 600)
    for (const v of [70, 260, 430]) { g.beginPath(); g.moveTo(0, v); g.lineTo(512, v); g.stroke() }
    g.fillStyle = '#0008'
    for (let x = 16; x < 512; x += 32) for (const y of [80, 270, 440]) g.fillRect(x, y, 5, 5)
  }
  const gT = texture(grime), gB = texture(grime, false)
  const mats = {
    m: new THREE.MeshStandardMaterial({ vertexColors: true, map: gT, bumpMap: gB, bumpScale: 1.4, metalness: .34, roughness: .52 }),
    p: new THREE.MeshStandardMaterial({ vertexColors: true, map: gT, bumpMap: gB, bumpScale: 1.8, metalness: .05, roughness: .85 }),
    l: new THREE.MeshStandardMaterial({ vertexColors: true, metalness: 0, roughness: .95, side: THREE.DoubleSide }),
    e: new THREE.MeshBasicMaterial({ vertexColors: true, toneMapped: false }),
  }

  /* ---------- kit: every part goes to one merged mesh per material ---------- */
  const fresh = (): Sink => ({ m: [], p: [], l: [], e: [] })
  const world = fresh()
  let sink = world
  const mx = new THREE.Matrix4(), nm = new THREE.Matrix3(), V = new THREE.Vector3(), Nn = new THREE.Vector3()
  const eu = new THREE.Euler(), qu = new THREE.Quaternion(), cl = new THREE.Color(), one = new THREE.Vector3(1, 1, 1)
  const cache: Record<string, THREE.BufferGeometry> = {}
  const add = (geo: THREE.BufferGeometry, x: number, y: number, z: number, col: string, o: Opt = {}) => {
    eu.set(o.rx || 0, o.ry || 0, o.rz || 0)
    mx.compose(V.set(x, y, z), qu.setFromEuler(eu), one)
    sink[o.m || 'm'].push([geo, mx.clone(), col, o.j ?? rr(.86, 1.1), o.ao])
  }
  const chamfer = (w: number, h: number, d: number, b: number) => cache[[w, h, d, b].join()] ||= (() => {
    b = Math.min(b, w / 3, h / 3, d / 3)
    const a = w / 2 - b, e = d / 2 - b
    const s = new THREE.Shape([[-a, -e], [a, -e], [a, e], [-a, e]].map(([x, y]) => new THREE.Vector2(x, y)))
    const g = new THREE.ExtrudeGeometry(s, { depth: h - 2 * b, bevelThickness: b, bevelSize: b, bevelSegments: 1 })
    g.rotateX(-Math.PI / 2)
    g.translate(0, b, 0)
    return g.index ? g.toNonIndexed() : g
  })()
  const cylinder = (a: number, b: number, h: number, s: number) =>
    cache['c' + [a, b, h, s]] ||= new THREE.CylinderGeometry(b, a, h, s, 1).translate(0, h / 2, 0).toNonIndexed()
  // B box, C upright cylinder, TX and TZ lying tubes, TOR ring
  const B = (x: number, y: number, z: number, w: number, h: number, d: number, col: string, o: Opt = {}) => add(chamfer(w, h, d, o.b ?? .05), x, y, z, col, o)
  const C = (x: number, y: number, z: number, r: number, h: number, col: string, o: Opt = {}) => add(cylinder(r, o.r2 ?? r, h, o.s || 20), x, y, z, col, o)
  const TX = (x: number, y: number, z: number, r: number, l: number, col: string, o: Opt = {}) => add(cylinder(r, o.r2 ?? r, l, o.s || 14), x - l / 2, y, z, col, { ...o, rz: -Math.PI / 2 })
  const TZ = (x: number, y: number, z: number, r: number, l: number, col: string, o: Opt = {}) => add(cylinder(r, o.r2 ?? r, l, o.s || 14), x, y, z - l / 2, col, { ...o, rx: Math.PI / 2 })
  const TOR = (x: number, y: number, z: number, r: number, t: number, col: string, o: Opt = {}) =>
    add(cache['t' + r + ',' + t] ||= new THREE.TorusGeometry(r, t, 8, 28).toNonIndexed(), x, y, z, col, { rx: Math.PI / 2, ...o })

  const bake = (sk: Sink) => {
    const group = new THREE.Group()
    for (const key of Object.keys(sk) as MatKey[]) {
      const list = sk[key]
      if (!list.length) continue
      let c = 0
      for (const p of list) c += p[0].attributes.position.count
      const P = new Float32Array(c * 3), N = new Float32Array(c * 3), U = new Float32Array(c * 2), K = new Float32Array(c * 3)
      let i = 0
      for (const [geo, m, col, j, ao] of list) {
        nm.getNormalMatrix(m)
        cl.set(col)
        const a = geo.attributes.position, b = geo.attributes.normal
        for (let q = 0; q < a.count; q++, i++) {
          V.fromBufferAttribute(a, q).applyMatrix4(m)
          Nn.fromBufferAttribute(b, q).applyMatrix3(nm).normalize()
          V.toArray(P, i * 3)
          Nn.toArray(N, i * 3)
          const ax = Math.abs(Nn.x), ay = Math.abs(Nn.y), az = Math.abs(Nn.z)
          const u = ay >= ax && ay >= az ? [V.x, V.z] : ax > az ? [V.z, V.y] : [V.x, V.y]
          U[i * 2] = u[0] * .27 + j * 3
          U[i * 2 + 1] = u[1] * .27 + j * 5
          const f = key === 'e' ? 1 : j * (ao === 0 ? 1 : Math.min(1, .62 + Math.max(0, V.y) * .6))
          K[i * 3] = cl.r * f; K[i * 3 + 1] = cl.g * f; K[i * 3 + 2] = cl.b * f
        }
      }
      const G = new THREE.BufferGeometry()
      for (const [name, arr, size] of [['position', P, 3], ['normal', N, 3], ['uv', U, 2], ['color', K, 3]] as const) G.setAttribute(name, new THREE.BufferAttribute(arr, size))
      const mesh = new THREE.Mesh(G, mats[key])
      mesh.castShadow = key !== 'e'
      mesh.receiveShadow = key !== 'e'
      group.add(mesh)
    }
    return group
  }
  /** Builds parts into their own group, so that the group can move. */
  const part = (build: (s: Sink) => void, x = 0, y = 0, z = 0, parent: THREE.Object3D | null = scene) => {
    const keep = sink
    sink = fresh()
    build(sink)
    const g = bake(sink)
    sink = keep
    g.position.set(x, y, z)
    parent?.add(g)
    return g
  }

  /* ---------- moving parts, lights, chimneys ---------- */
  const spin: { obj: THREE.Object3D; axis: 'x' | 'y'; speed: number; driver: Driver }[] = []
  const inserters: { obj: THREE.Object3D; driver: Driver; phase: number }[] = []
  const glow: Glow[] = []
  const stacks: Stack[] = []
  const labs: THREE.Mesh<THREE.SphereGeometry, THREE.MeshStandardMaterial>[] = []
  const light = (x: number, y: number, z: number, size: number, color: string, driver: Driver, alpha = .75, flicker = false) =>
    glow.push({ x, y, z, size, color: new THREE.Color(color), driver, alpha, flicker })
  const smokeAt = (x: number, y: number, z: number, driver: Driver, size: number) => stacks.push({ x, y, z, driver, size })

  /* ---------- machines ---------- */
  const gear = (x: number, y: number, z: number, r: number, speed: number, driver: Driver, col = '#b9b2a4') => {
    const g = part(() => {
      C(0, 0, 0, r, .14, col, { s: 18, ao: 0 })
      for (let i = 0; i < 10; i++) { const a = i * Math.PI / 5; B(Math.cos(a) * r, 0, Math.sin(a) * r, .2, .14, .17, col, { ry: -a, ao: 0, b: .02 }) }
      C(0, .12, 0, r * .42, .12, DARK, { ao: 0 })
      for (let i = 0; i < 5; i++) { const a = i * 1.257; C(Math.cos(a) * r * .68, .13, Math.sin(a) * r * .68, .07, .05, DARK, { ao: 0, s: 8 }) }
    }, x, y, z)
    spin.push({ obj: g, axis: 'y', speed, driver })
  }
  const bolts = (x: number, y: number, z: number, r: number, k: number) => {
    for (let i = 0; i < k; i++) { const a = i / k * 6.283 + .2; C(x + Math.cos(a) * r, y, z + Math.sin(a) * r, .06, .06, '#c9c3b6', { s: 6 }) }
  }
  const lamp = (x: number, y: number, z: number, col: string, driver: Driver, size = .8) => {
    C(x, y, z, .09, .1, col, { m: 'e', s: 8 })
    light(x, y + .1, z, size, col, driver)
  }
  const assembler = (x: number, z: number, tint: string, driver: Driver) => {
    B(x, 0, z, 2.96, .22, 2.96, DARK, { b: .08 })
    for (const a of [-1, 1]) for (const b of [-1, 1]) { B(x + a * 1.24, .2, z + b * 1.24, .42, .62, .42, MID); C(x + a * 1.24, .82, z + b * 1.24, .13, .12, BRASS, { s: 8 }) }
    C(x, .2, z, 1.42, .85, STEEL, { s: 8, ry: Math.PI / 8 }); C(x, .36, z, 1.47, .22, tint, { s: 8, ry: Math.PI / 8 })
    C(x, 1.03, z, 1.3, .18, tint, { s: 8, ry: Math.PI / 8, r2: 1.18 }); C(x, 1.2, z, 1.02, .05, '#1d1b19', { s: 24 })
    TOR(x, 1.24, z, 1.06, .07, STEEL); bolts(x, 1.2, z, 1.17, 12)
    gear(x - .3, 1.24, z + .12, .52, 1.5, driver); gear(x + .5, 1.26, z - .3, .33, -2.4, driver, BRASS)
    B(x, .35, z + 1.38, .9, .5, .16, DARK)
    for (let i = 0; i < 4; i++) B(x - .3 + i * .2, .42, z + 1.47, .07, .36, .05, '#15130f')
    TX(x, .32, z - 1.36, .12, 2.3, BRASS); C(x + 1.05, 1.05, z - .92, .13, .75, MID); C(x + 1.05, 1.78, z - .92, .17, .1, DARK)
    lamp(x - 1.24, .94, z + 1.24, '#7dff6a', driver, .7)
    smokeAt(x + 1.05, 1.9, z - .92, driver, .5)
  }
  const furnace = (x: number, z: number, driver: Driver, scale: number) => {
    const g0 = glow.length, s0 = stacks.length
    const g = part(() => {
      B(0, 0, 0, 2.05, .2, 2.05, DARK); B(0, .18, 0, 1.85, .75, 1.8, '#77675a', { m: 'p', b: .12 }); B(0, .9, 0, 1.6, .42, 1.5, '#6b6660', { b: .14 })
      for (const a of [-.62, .62]) B(a, .18, .02, .16, 1.18, 1.92, RUST)
      C(-.35, 1.28, -.32, .28, 1.15, MID, { r2: .22 }); TOR(-.35, 2.4, -.32, .24, .05, RUST); C(.42, 1.28, .1, .2, .3, BRASS)
      B(0, .3, .9, .82, .44, .12, '#0f0b08'); B(0, .34, .95, .66, .32, .04, '#ff8a1e', { m: 'e', b: .01 }); B(0, .34, .97, .4, .18, .04, '#ffe08a', { m: 'e', b: .01 })
      light(0, .5, 1.15, 2.1, '#ff7a1a', driver, .75, true)
      smokeAt(-.35, 2.5, -.32, driver, 1)
    }, x, 0, z)
    g.scale.setScalar(scale)
    for (const q of [...glow.slice(g0), ...stacks.slice(s0)]) { q.x = q.x * scale + x; q.y *= scale; q.z = q.z * scale + z }
  }
  const lab = (x: number, z: number) => {
    B(x, 0, z, 2.96, .24, 2.96, '#4a4a4c', { b: .08 }); B(x, .22, z, 2.6, .42, 2.6, '#a7a59f', { b: .16 })
    for (const a of [-1, 1]) for (const b of [-1, 1]) { B(x + a * 1.16, .24, z + b * 1.16, .4, .72, .4, MID); C(x + a * 1.16, .95, z + b * 1.16, .1, .18, BRASS, { s: 8 }) }
    TOR(x, .68, z, 1.1, .12, STEEL); C(x, .6, z, .2, .95, MID)
    for (let i = 0; i < 3; i++) TOR(x, .85 + i * .22, z, .3, .05, BRASS)
    B(x, .3, z + 1.32, 1, .34, .16, DARK); B(x, .36, z + 1.4, .8, .2, .05, '#58d6ff', { m: 'e', b: .01 })
    const dome = new THREE.Mesh(new THREE.SphereGeometry(1.06, 28, 14, 0, 6.283, 0, 1.57),
      new THREE.MeshStandardMaterial({ color: '#33454d', emissive: '#35c8ff', emissiveIntensity: .3, transparent: true, opacity: .72, roughness: .08, metalness: .1 }))
    dome.position.set(x, .68, z)
    scene.add(dome)
    labs.push(dome)
    const arch = cache.arch ||= new THREE.TorusGeometry(1.08, .045, 6, 24, Math.PI).toNonIndexed()
    for (const a of [0, 1.05, 2.1]) add(arch, x, .68, z, STEEL, { ry: a })
    light(x, 1.2, z, 3.6, '#59d0ff', 'qa', .22)
  }
  const inserter = (x: number, z: number, driver: Driver, red = false) => {
    B(x, 0, z, .62, .16, .62, DARK); C(x, .14, z, .22, .16, MID)
    const g = part(() => {
      C(0, 0, 0, .17, .2, red ? '#c33a22' : '#e0a52c', { ao: 0 }); B(0, .1, -.3, .15, .13, .72, red ? '#c33a22' : '#e0a52c', { rx: .55, ao: 0, b: .03 })
      B(0, .44, -.74, .11, .1, .52, red ? '#d8492e' : '#f0b93c', { rx: -.42, ao: 0, b: .02 }); B(-.09, .16, -1, .05, .12, .26, STEEL, { ao: 0, b: .01 }); B(.09, .16, -1, .05, .12, .26, STEEL, { ao: 0, b: .01 })
    }, x, .28, z)
    inserters.push({ obj: g, driver, phase: R() * 6 })
  }
  const engine = (x: number, z: number, driver: Driver) => {
    B(x, 0, z, 3, .24, 2.7, DARK); TX(x - .1, .98, z, .72, 2.3, '#8c8578', { s: 24 })
    for (const a of [-1.1, -.4, .4, .95]) TX(x + a, .98, z, .77, .12, BRASS, { s: 24 })
    B(x, .2, z, 1.9, .4, 1.3, MID); C(x - .6, 1.6, z, .17, .55, RUST)
    const g = part(() => {
      TX(0, 0, 0, .62, .16, '#5c564e', { ao: 0, s: 20 })
      for (let i = 0; i < 3; i++) B(.1, -.55, 0, .08, 1.1, .12, STEEL, { ao: 0, b: .01 })
    }, x + 1.32, .98, z)
    spin.push({ obj: g, axis: 'x', speed: 4, driver })
    TZ(x + .4, .5, z + 1.18, .1, .4, BRASS); C(x - .6, 2.1, z, .22, .08, DARK)
    smokeAt(x - .6, 2.2, z, driver, .7)
  }
  const gauge = (x: number, y: number, z: number) => { TZ(x, y, z, .26, .12, '#ddd6c4', { s: 18 }); TZ(x, y, z - .04, .31, .1, DARK, { s: 18 }) }

  return {
    R, rr, cloud, texture, textures, noise: [N1, N2, N3] as const, mats,
    add, cylinder, B, C, TX, TZ, TOR, part, bake, world,
    spin, inserters, glow, stacks, labs, light,
    gear, bolts, lamp, assembler, furnace, lab, inserter, engine, gauge,
  }
}

/* ---------- boxes: one crate for each change ---------- */
export const SIZE_COLOR = { quick: '#e2402e', normal: '#2e9be6', large: '#a64de0' }

/** One crate model for each size, with or without the red repair badge. Clones share the geometry. */
export function createCrates(kit: Kit) {
  const made = new Map<string, THREE.Group>()
  const { B, part } = kit
  return (size: keyof typeof SIZE_COLOR, repair: boolean) => {
    const key = size + repair
    let proto = made.get(key)
    if (!proto) {
      proto = part(() => {
        const c = SIZE_COLOR[size] ?? SIZE_COLOR.normal, o = { ao: 0, j: 1 }
        B(0, .05, 0, .96, .86, .96, c, { ...o, b: .05 })
        for (const a of [-.47, .47]) for (const b of [-.47, .47]) B(a, 0, b, .15, .98, .15, DARK, { ...o, b: .03 })
        for (const y of [0, .85]) for (const a of [-.47, .47]) { B(0, y, a, .9, .13, .13, DARK, { ...o, b: .03 }); B(a, y, 0, .13, .13, .9, DARK, { ...o, b: .03 }) }
        for (const r of [.785, -.785]) B(0, .9, 0, 1.16, .06, .13, DARK, { ...o, b: .02, ry: r })
        B(0, .32, .5, .5, .34, .04, '#f1ecdf', { ...o, m: 'p', b: .01 }); B(0, .93, 0, .34, .05, .34, '#f1ecdf', { ...o, m: 'p', b: .01 })
        if (repair) B(0, .93, 0, .3, .07, .3, '#ff4a2e', { m: 'e', b: .01 })
      }, 0, 0, 0, null)
      made.set(key, proto)
    }
    return proto.clone()
  }
}

/* ---------- smoke and lights as points ---------- */
export function createPoints(scene: THREE.Scene, max: number, additive: boolean) {
  const g = new THREE.BufferGeometry()
  for (const [name, size] of [['position', 3], ['col', 3], ['sa', 2]] as const) g.setAttribute(name, new THREE.BufferAttribute(new Float32Array(max * size), size))
  const m = new THREE.ShaderMaterial({
    transparent: true, depthWrite: false, depthTest: !additive,
    blending: additive ? THREE.AdditiveBlending : THREE.NormalBlending,
    uniforms: { k: { value: 30 } },
    vertexShader: 'attribute vec3 col;attribute vec2 sa;varying vec3 c;varying float a;uniform float k;void main(){c=col;a=sa.y;gl_PointSize=sa.x*k;gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}',
    fragmentShader: 'varying vec3 c;varying float a;void main(){float d=length(gl_PointCoord-.5)*2.;float f=smoothstep(1.,0.,d);gl_FragColor=vec4(c,a*f*f);}',
  })
  const points = new THREE.Points(g, m)
  points.frustumCulled = false
  points.renderOrder = 5
  scene.add(points)
  let n = 0
  return {
    uniforms: m.uniforms,
    add(x: number, y: number, z: number, c: THREE.Color, size: number, alpha: number) {
      if (n >= max) return
      g.attributes.position.setXYZ(n, x, y, z)
      g.attributes.col.setXYZ(n, c.r, c.g, c.b)
      ;(g.attributes.sa as THREE.BufferAttribute).setXY(n, size, alpha)
      n++
    },
    /** Sends this frame's points to the GPU and starts the next frame. */
    end() {
      g.setDrawRange(0, n)
      for (const a of Object.values(g.attributes)) a.needsUpdate = true
      n = 0
    },
  }
}
