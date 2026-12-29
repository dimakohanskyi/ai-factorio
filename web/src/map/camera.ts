// A camera that looks at the factory from an angle, and turns around it: drag, right drag, wheel, touch and keys.
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'

const FOV = 32, ELEVATION = .84   // of the full view, in radians from the ground
const VIEW_W = 65, VIEW_H = 32    // the part of the world that "Full view" shows
const HOME = new THREE.Vector3(7.5, 0, .5)
// Keys by position on the keyboard, so W A S D works on every layout. [right, forward]
const MOVE: Record<string, [number, number]> = {
  KeyW: [0, 1], ArrowUp: [0, 1], KeyS: [0, -1], ArrowDown: [0, -1],
  KeyA: [-1, 0], ArrowLeft: [-1, 0], KeyD: [1, 0], ArrowRight: [1, 0],
}

export function createCamera(el: HTMLElement, canvas: HTMLElement, signal: AbortSignal, still: () => boolean) {
  const cam3 = new THREE.PerspectiveCamera(FOV, 1, 1, 600)
  const controls = new OrbitControls(cam3, canvas)
  Object.assign(controls, {
    enableDamping: !still(), dampingFactor: .12, screenSpacePanning: false, zoomToCursor: true,
    minDistance: 10, maxDistance: 130, maxPolarAngle: 1.3,   // never under the ground, and not flat along it
  })
  let W = 1, H = 1, home = true, active = true
  const held = new Set<string>(), v = new THREE.Vector3(), ray = new THREE.Raycaster()
  const tan = Math.tan(THREE.MathUtils.degToRad(FOV / 2))

  const full = () => {
    home = true
    const d = Math.min(130, Math.max(VIEW_W / 2 / (tan * cam3.aspect), VIEW_H / 2 / tan))
    controls.target.copy(HOME)
    cam3.position.set(HOME.x, Math.sin(ELEVATION) * d, HOME.z + Math.cos(ELEVATION) * d)
    controls.update()
  }
  const zoom = (f: number) => {
    home = false
    cam3.position.sub(controls.target).multiplyScalar(1 / f).clampLength(controls.minDistance, controls.maxDistance).add(controls.target)
    controls.update()
  }
  /** The camera and its target stay over the factory. */
  const keep = () => {
    const t = controls.target, x = THREE.MathUtils.clamp(t.x, -30, 40), z = THREE.MathUtils.clamp(t.z, -18, 18)
    cam3.position.x += x - t.x
    cam3.position.z += z - t.z
    t.set(x, 0, z)
  }
  controls.addEventListener('start', () => { home = false })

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
    if (act === full) b.title = 'Drag: turn. Right drag: move. Wheel: zoom. W A S D: move. 0: full view.'
    bar.append(b)
  }
  el.append(bar)

  const at = (e: MouseEvent): [number, number] => { const r = el.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top] }
  // the wheel also zooms over a label
  el.addEventListener('wheel', e => {
    e.preventDefault()
    if (e.target !== canvas) canvas.dispatchEvent(new WheelEvent('wheel', e))
  }, { passive: false, signal })
  // a drag never counts as a click
  let down: [number, number] = [0, 0], drag = false
  el.addEventListener('pointerdown', e => { down = at(e); drag = false }, { capture: true, signal })
  el.addEventListener('pointermove', e => {
    if (!e.buttons || drag) return
    const q = at(e)
    if (Math.abs(q[0] - down[0]) + Math.abs(q[1] - down[1]) < 6) return   // a small shake is still a click
    drag = true
    el.classList.add('fmap-drag')
  }, { signal })
  addEventListener('pointerup', () => el.classList.remove('fmap-drag'), { signal })
  addEventListener('pointercancel', () => el.classList.remove('fmap-drag'), { signal })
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
  signal.addEventListener('abort', () => controls.dispose())

  /** Pixels for one world unit, at the distance of the target. */
  const scale = () => H / 2 / (cam3.position.distanceTo(controls.target) * tan)

  return {
    cam3,
    get scale() { return scale() },
    setActive(on: boolean) { active = on; if (!on) held.clear() },
    resize(w: number, h: number) {
      W = w; H = h
      cam3.aspect = w / h
      cam3.updateProjectionMatrix()
      if (home) full()
    },
    glide(dt: number) {
      for (const k of held) {
        home = false
        // forward and right as the camera sees them
        const a = controls.getAzimuthalAngle(), step = 900 * dt / scale(), [r, f] = MOVE[k]
        const x = (r * Math.cos(a) - f * Math.sin(a)) * step, z = (-r * Math.sin(a) - f * Math.cos(a)) * step
        controls.target.x += x; controls.target.z += z
        cam3.position.x += x; cam3.position.z += z
      }
      controls.enableDamping = !still()
      controls.update()
      keep()
      cam3.updateMatrixWorld()
    },
    /** World point to screen pixels inside the map; far outside the map when it is behind the camera. */
    toScreen(x: number, y: number, z: number): [number, number] {
      v.set(x, y, z).project(cam3)
      return v.z > 1 ? [-1e4, -1e4] : [(v.x + 1) * W / 2, (1 - v.y) * H / 2]
    },
    /** The ray from the camera through a screen point. */
    ray(X: number, Y: number) {
      ray.setFromCamera(new THREE.Vector2(X / W * 2 - 1, 1 - Y / H * 2), cam3)
      return ray
    },
    at,
    get width() { return W },
  }
}
