// Where the box of a change stands on the map. Pure: where.test.ts checks every rule.
import type { Summary } from './api'
import type { Box, Station } from './map'

// pipeline order, with the step of each station (pipeline.yaml)
const STEPS: [string, Station][] = [
  ['intake', 'intake'],
  ['pr-intake', 'intake'],
  ['preflight', 'preflight'],
  ['propose', 'propose'],
  ['plan-review', 'plan-review'],
  ['apply', 'apply'],
  ['ci', 'ci'],
  ['gh-checks', 'gh-checks'],
  ['qa', 'qa'],
  ['evidence', 'evidence'],
  ['verdict', 'evidence'],
  ['merge', 'hub'],
]
const rank = (step: string) => STEPS.findIndex(([id]) => id === step)

/** The station of the step at the cursor. Never fails: an unknown step goes to the known step before it. */
function stationOf(c: Summary): Station {
  const events = c.last ?? []
  const ids = c.step.split('+')
  // two steps run at once: the first that is not finished
  const id = ids.find((s) => !events.some((e) => e.step === s && e.event === 'result' && e.detail.startsWith('pass'))) ?? ids[0]
  let i = rank(id)
  // ponytail: the summary has no step list, so "before it" is the newest known step of its events,
  // else the furthest known step that has run. Send the step list in the summary if this is wrong.
  if (i < 0) i = rank([...events].reverse().find((e) => rank(e.step) >= 0)?.step ?? '')
  if (i < 0) i = Math.max(-1, ...Object.keys(c.runs ?? {}).map((k) => rank(k.split('--')[0])))
  return STEPS[i]?.[1] ?? 'intake'
}

export function boxOf(c: Summary): Box {
  const box: Box = {
    id: c.change,
    label: c.ticket || c.change,
    size: c.size === 'quick' || c.size === 'large' ? c.size : 'normal',
    at: 'hub',
    mode: 'need',
    repair: (c.laps ?? 1) >= 2,
  }
  if (c.status === 'done') return { ...box, at: 'merged', mode: 'ready' }
  if (c.status === 'running') {
    const at = stationOf(c)
    return { ...box, at, mode: at === 'qa' && c.queued ? 'queue' : 'work' }
  }
  if (c.status === 'waiting' && c.waiting === 'approve') return { ...box, at: 'approval' }
  // every other wait, and stopped, is in the Hub: a change that waits for you is never hidden
  return { ...box, lane: c.status === 'waiting' && c.waiting === 'human' ? 'merge' : 'answer' }
}

/** Which check sent the change back last, and the first line of its reason. */
export function sentBack(c: Summary): { step: string; why: string } | null {
  if (c.status === 'done' || (c.laps ?? 1) < 2) return null
  // ponytail: the summary has only the 5 newest events, so an old send-back shows no reason here; the ticket window has it
  const e = [...(c.last ?? [])].reverse().find((e) => e.event === 'back_to')
  if (!e) return null
  // the runner writes "<step>[--<repo>] <verdict>: <summary>", a line for each check that failed
  const line = e.detail.split('\n')[0]
  const m = /^(\S+) \S+: ?(.*)$/.exec(line)
  return m ? { step: m[1].split('--')[0], why: m[2].trim() } : { step: '', why: line.trim() }
}

export const ticketBox = (ticket: string): Box => ({ id: ticket, label: ticket, size: 'normal', at: 'explorer', mode: 'ready', repair: false })
