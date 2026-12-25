// The numbers of the Run table: filter, group, first try, sort and formats. No React: node tests them.
import type { RunRow } from './api'

export type Unit = 'usd' | 'credits'

// The one rule for units: a unit changes only the money. Spent and Repairs count the runs with a cost
// in that unit; all runs count in Runs, First try, time and tokens. Dollars and credits are never added.
export const RULE: Record<Unit, string> = {
  usd: 'Spent and Repairs count only costs in $. All runs count in the other columns.',
  credits: 'Spent and Repairs count only costs in credits. All runs count in the other columns.',
}

export const has = (rows: RunRow[], unit: Unit) => rows.some((r) => r[unit] > 0)

/** days: 1 is today (local time), 0 is all. project: null is all. */
export function filter(rows: RunRow[], days: number, project: string | null, now = new Date()) {
  const from = days ? new Date(now.getFullYear(), now.getMonth(), now.getDate() - days + 1).getTime() : -Infinity
  return rows.filter((r) => (project === null || r.project === project) && new Date(r.at).getTime() >= from)
}

/**
 * First try, the rule of internal/stats/report.go: each task (one step of one repo of one change) is
 * judged once, on its oldest round 1 run. apply is right when the task has no later round (ci or qa never
 * sent it back), the other steps when the verdict is pass. No verdict and consult are not judged.
 * Give all loaded runs, newest first as the server sends them: a later round counts also outside the filter.
 */
export function firstTry(all: RunRow[]) {
  const task = (r: RunRow) => JSON.stringify([r.project, r.change, r.step, r.repo])
  const last = new Map<string, number>()
  for (const r of all) last.set(task(r), Math.max(last.get(task(r)) ?? 0, r.round))
  const seen = new Set<string>()
  const judged = new Map<RunRow, boolean>()
  for (let i = all.length - 1; i >= 0; i--) {
    const r = all[i]
    const k = task(r)
    if (r.round !== 1 || r.step === 'consult' || seen.has(k)) continue
    seen.add(k)
    if (r.step === 'apply') judged.set(r, last.get(k) === 1)
    else if (r.verdict) judged.set(r, r.verdict === 'pass')
  }
  return judged
}

/** The sums of some runs. null is "not known", never 0. */
export function sum(rows: RunRow[], unit: Unit, judged: Map<RunRow, boolean>) {
  let spent = 0, again = 0, ok = 0, tries = 0, seconds = 0, timed = 0, output = 0, cache = 0
  for (const r of rows) {
    spent += r[unit]
    if (r.round > 1) again += r[unit]
    const j = judged.get(r)
    if (j !== undefined) (tries++, j && ok++)
    if (r.seconds > 0) (seconds += r.seconds, timed++)
    output += r.output
    cache += r.cache_read
  }
  return {
    runs: rows.length,
    spent: spent || null,
    repairs: spent ? again / spent : null,
    first: tries ? ok / tries : null,
    time: timed ? seconds / timed : null,
    output: output || null,
    cache: cache || null,
  }
}

export type Group = ReturnType<typeof sum> & { key: string; name: string; rows: RunRow[] }

export function group(rows: RunRow[], key: (r: RunRow) => string, name: (r: RunRow) => string, unit: Unit, judged: Map<RunRow, boolean>): Group[] {
  const m = new Map<string, RunRow[]>()
  for (const r of rows) {
    const k = key(r)
    if (!m.has(k)) m.set(k, [])
    m.get(k)!.push(r)
  }
  return [...m].map(([k, rs]) => ({ key: k, name: name(rs[0]), rows: rs, ...sum(rs, unit, judged) }))
}

export type Col = 'name' | 'spent' | 'runs' | 'repairs' | 'first' | 'time' | 'output' | 'cache'

/** dir 1 is the smallest first. Unknown values are last in both orders. */
export function sort(groups: Group[], col: Col, dir: 1 | -1) {
  return [...groups].sort((a, b) => {
    const x = a[col], y = b[col]
    if (x === null || y === null) return x === y ? 0 : x === null ? 1 : -1
    return dir * (typeof x === 'string' ? x.localeCompare(y as string, undefined, { numeric: true }) : x - (y as number))
  })
}

const known = (f: (n: number) => string) => (n: number | null) => (n ? f(n) : '—')
export const money = (n: number | null, unit: Unit) =>
  known((v) => (unit === 'usd' ? `$${v.toFixed(2)}` : `${v.toLocaleString('en', { maximumFractionDigits: v < 10 ? 1 : 0 })} cr`))(n)
export const pct = (n: number | null) => (n === null ? '—' : `${Math.round(n * 100)}%`)
export const time = known((s) => (s < 60 ? `${Math.round(s)} s` : `${(s / 60).toFixed(1)} min`))
export const tokens = known((n) => (n >= 999_500 ? `${(n / 1e6).toFixed(1)} M` : n >= 1000 ? `${Math.round(n / 1000)} k` : String(n)))
export const when = (at: string) => new Date(at).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
