// Dev page only: http://127.0.0.1:5173/src/map/demo.html (not part of the production build).
import { createMap, type Box, type Station } from './index'

const el = document.getElementById('map')!, log = document.getElementById('log')!
const opts = { onPick: (p: object) => { log.textContent = 'pick ' + JSON.stringify(p) }, onHover: (id: string | null) => { log.textContent = 'hover ' + id } }
let map = createMap(el, opts)

const ROUTE: Station[] = ['explorer', 'intake', 'preflight', 'approval', 'propose', 'plan-review', 'apply', 'ci', 'gh-checks', 'qa', 'evidence', 'hub', 'merged']
const box = (n: number, at: Station, mode: Box['mode'], extra: Partial<Box> = {}): Box =>
  ({ id: 'T-' + n, label: 'T-' + n, size: (['quick', 'normal', 'large'] as const)[n % 3], at, mode, repair: false, ...extra })
const start = (): Box[] => [
  box(39, 'plan-review', 'work', { size: 'large' }), box(40, 'preflight', 'work'),   // first: they show in front of a box that is there
  box(29, 'qa', 'work', { repair: true }), box(30, 'hub', 'need', { lane: 'merge' }), box(31, 'apply', 'work', { repair: true }), box(32, 'qa', 'work'),
  box(33, 'qa', 'queue'), box(34, 'ci', 'work'), box(35, 'propose', 'work'), box(36, 'approval', 'need'),
  box(37, 'hub', 'need', { lane: 'answer' }), box(38, 'explorer', 'ready'),
]
/** n boxes that wait for the person, on both Hub lanes and at approval, plus a queue for QA. */
const waiting = (n: number) => Array.from({ length: n }, (_, i) =>
  i % 3 === 0 ? box(100 + i, 'approval', 'need') : box(100 + i, 'hub', 'need', { lane: i % 3 === 1 ? 'answer' : 'merge' }))
const busy = () => start().filter(b => b.mode !== 'need')

let boxes = start()
const set = (next: Box[]) => { boxes = next; map.update(boxes) }
set(boxes)

const on = (id: string, f: () => void) => document.getElementById(id)!.addEventListener('click', f)
on('move', () => {   // T-34 goes one step on
  set(boxes.map(b => b.id !== 'T-34' ? b : { ...b, at: ROUTE[(ROUTE.indexOf(b.at) + 1) % ROUTE.length] }))
  if (boxes.find(b => b.id === 'T-34')?.at === 'merged') map.launch()
})
on('repair', () => set(boxes.map(b => b.id === 'T-32' ? { ...b, at: 'apply', mode: 'work', repair: true } : b)))
/** Sends a box back to an earlier station; the next click puts it at its check again. */
const sendBack = (id: string, check: Station, to: Station) =>
  set(boxes.map(b => b.id === id ? { ...b, at: b.at === check ? to : check, repair: true } : b))
on('plan-back', () => sendBack('T-39', 'plan-review', 'propose'))
on('preflight-back', () => sendBack('T-40', 'preflight', 'intake'))
on('many', () => set([...busy(), ...waiting(25), ...[1, 2, 3, 4, 5, 6].map(i => box(200 + i, 'qa', 'queue'))]))
on('few', () => set([...busy(), ...waiting(3)]))
on('clear', () => set([]))
on('launch', () => map.launch())
let lab = false
on('lab', () => map.setLab(lab = !lab))

// hooks for the automatic checks
Object.assign(window, {
  demo: {
    set, waiting, start,
    get map() { return map },
    recreate() { map.destroy(); map = createMap(el, opts); map.update(boxes) },
  },
})
