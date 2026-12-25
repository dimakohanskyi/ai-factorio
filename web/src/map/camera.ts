// A camera that looks down at a fixed angle: wheel, drag, pinch and keys, as in a game.
import * as THREE from 'three'

const EL = .93, SIN = Math.sin(EL), COT = 1 / Math.tan(EL)
// Keys by position on the keyboard, so W A S D works on every layout.
const MOVE: Record<string, [number, number]> = {
  KeyW: [0, 1], ArrowUp: [0, 1], KeyS: [0, -1], ArrowDown: [0, -1],
  KeyA: [1, 0], ArrowLeft: [1, 0], KeyD: [-1, 0], ArrowRight: [-1, 0],
}
const VIEW_W = 55, VIEW_H = 24.3   // the part of the world that "Full view" shows
const HOME_X = 6.75

export function createCamera(el: HTMLElement, signal: AbortSignal, still: () => boolean) {
  const cam3 = new THREE.OrthographicCamera(-1, 1, 1, -1, 1, 300)
  const cam = { x: 9, z: -2.4, s: 30 }   // what you see now; s is pixels for one world unit
  const to = { x: HOME_X, z: -1.55, s: 30 }   // where it goes
  let W = 1, H = 1, home = true, active = true, far = 0, gap = 0, drag = false
  const held = new Set<string>(), pointers = new Map<number, [number, number]>()

  const clamp = () => {
    to.s = Math.max(W / 84, H / 42, Math.min(W / VIEW_W, H / VIEW_H) * .8, Math.min(85, to.s))
    const a = Math.max(0, 43 - W / 2 / to.s), b = Math.max(0, 21.5 - H / 2 / to.s)
    to.x = Math.max(-a, Math.min(a, to.x))
    to.z = Math.max(-b, Math.min(b, to.z))
  }
  const full = () => {
    home = true
    const s = Math.max(20, Math.min(W / VIEW_W, H / VIEW_H))
    // a narrow window cuts the right side, where the lab and the control room are, and not the first steps
    Object.assign(to, { x: Math.min(HOME_X, HOME_X - VIEW_W / 2 + W / 2 / s), z: -1.55, s })
    clamp()
  }
  // the point under the cursor stays under the cursor
  const zoom = (f: number, X = W / 2, Y = H / 2) => {
    home = false
    const x = to.x + (X - W / 2) / to.s, z = to.z + (Y - H / 2) / to.s
    to.s *= f
    clamp()
    to.x = x - (X - W / 2) / to.s
    to.z = z - (Y - H / 2) / to.s
    clamp()
  }
  const pan = (dx: number, dy: number, now = false) => {
    home = false
    const x = to.x, z = to.z
    to.x -= dx / to.s
    to.z -= dy / to.s
    clamp()
    if (now) { cam.x += to.x - x; cam.z += to.z - z }
  }
  const aim = () => {
    const w = W / 2 / cam.s, h = H / 2 / cam.s * SIN
    Object.assign(cam3, { left: -w, right: w, top: h, bottom: -h })
    cam3.position.set(cam.x, Math.sin(EL) * 120, cam.z + Math.cos(EL) * 120)
    cam3.lookAt(cam.x, 0, cam.z)
    cam3.updateProjectionMatrix()
  }

  /* ---------- the zoom buttons ---------- */
  const bar = document.createElement('div')
  bar.className = 'fmap-cam'
  for (const [text, label, act] of [
    ['−', 'Zoom out', () => zoom(1 / 1.35)], ['+', 'Zoom in', () => zoom(1.35)], ['Full view', 'Full view', full],
  ] as const) {
    const b = document.createElement('button')
    b.type = 'button'
    b.textContent = text
    b.setAttribute('aria-label', label)
    b.addEventListener('click', act)
    if (act === full) b.title = 'Wheel: zoom. Drag or W A S D: move. 0: full view.'
    bar.append(b)
  }
  el.append(bar)

  /* ---------- mouse, touch and keys ---------- */
  const at = (e: MouseEvent): [number, number] => { const r = el.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top] }
  el.addEventListener('wheel', e => {
    e.preventDefault()
    const d = e.deltaY * (e.deltaMode === 1 ? 16 : 1)
    zoom(Math.exp(-Math.max(-160, Math.min(160, d)) * (e.ctrlKey ? .01 : .0022)), ...at(e))
  }, { passive: false, signal })
  el.addEventListener('pointerdown', e => {
    if (e.button > 1 || bar.contains(e.target as Node)) return
    if (!pointers.size) { far = 0; drag = false }
    pointers.set(e.pointerId, at(e))
    gap = 0
  }, { signal })
  el.addEventListener('pointermove', e => {
    const p = pointers.get(e.pointerId)
    if (!p) return
    const q = at(e), dx = q[0] - p[0], dy = q[1] - p[1]
    if (!drag) {
      far += Math.abs(dx) + Math.abs(dy)
      pointers.set(e.pointerId, q)
      if (far < 6) return   // a small shake is still a click
      drag = true
      el.classList.add('fmap-drag')
    }
    if (!el.hasPointerCapture(e.pointerId)) el.setPointerCapture(e.pointerId)
    pointers.set(e.pointerId, q)
    if (pointers.size === 2) {
      const [a, b] = [...pointers.values()], l = Math.hypot(a[0] - b[0], a[1] - b[1])
      if (gap) zoom(l / gap, (a[0] + b[0]) / 2, (a[1] + b[1]) / 2)
      gap = l
      pan(dx / 2, dy / 2, true)
    } else pan(dx, dy, true)
  }, { signal })
  const up = (e: PointerEvent) => { pointers.delete(e.pointerId); gap = 0; if (!pointers.size) el.classList.remove('fmap-drag') }
  addEventListener('pointerup', up, { signal })
  addEventListener('pointercancel', up, { signal })
  // a drag never counts as a click
  el.addEventListener('click', e => {
    if (drag && e.detail && !bar.contains(e.target as Node)) { e.stopPropagation(); e.preventDefault() }
    drag = false
  }, { capture: true, signal })
  addEventListener('keydown', e => {
    const t = e.target as HTMLElement
    if (!active || e.metaKey || e.ctrlKey || e.altKey || t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName)) return
    if (MOVE[e.code]) { held.add(e.code); e.preventDefault() }
    else if (e.key === '+' || e.key === '=') zoom(1.35)
    else if (e.key === '-') zoom(1 / 1.35)
    else if (e.key === '0' || e.key === 'Home') full()
  }, { signal })
  addEventListener('keyup', e => held.delete(e.code), { signal })
  addEventListener('blur', () => held.clear(), { signal })

  return {
    cam3,
    get scale() { return cam.s },
    setActive(on: boolean) { active = on; if (!on) held.clear() },
    resize(w: number, h: number) {
      W = w; H = h
      if (home) { full(); Object.assign(cam, to) } else clamp()
      aim()
    },
    glide(dt: number) {
      for (const k of held) pan(MOVE[k][0] * 900 * dt, MOVE[k][1] * 900 * dt)
      const f = still() ? 1 : 1 - Math.exp(-dt * 14)
      cam.s = 1 / (1 / cam.s + (1 / to.s - 1 / cam.s) * f)
      cam.x += (to.x - cam.x) * f
      cam.z += (to.z - cam.z) * f
      aim()
    },
    /** World point to screen pixels inside the map. */
    toScreen: (x: number, y: number, z: number): [number, number] => [W / 2 + (x - cam.x) * cam.s, H / 2 + (z - cam.z - y * COT) * cam.s],
    /** Screen pixels to a point on the ground. */
    toGround: (X: number, Y: number) => ({ x: cam.x + (X - W / 2) / cam.s, z: cam.z + (Y - H / 2) / cam.s }),
    /** How much a height y moves a thing up the screen, in world units on the ground. */
    lift: (y: number) => y * COT,
    at,
    get width() { return W },
  }
}
