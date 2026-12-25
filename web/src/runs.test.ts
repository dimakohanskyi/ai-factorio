// node --test src/runs.test.ts
// @ts-ignore no Node types in this project
import test from 'node:test'
// @ts-ignore no Node types in this project
import assert from 'node:assert/strict'
import type { RunRow } from './api'

// the .ts name is for Node; the cast gives tsc the types
const { filter, firstTry, group, money, pct, sort, sum, time, tokens } = (await import('./runs' + '.ts')) as typeof import('./runs')

const run = (p: Partial<RunRow>) =>
  ({ at: '2026-03-10T12:00:00', project: 'p', change: 'c', step: 'qa', repo: '', round: 1, verdict: 'pass', usd: 0, credits: 0, seconds: 0, output: 0, cache_read: 0, ...p }) as RunRow

test('filter: days are local days, project', () => {
  const now = new Date('2026-03-10T18:00:00')
  const rows = [run({}), run({ at: '2026-03-04T00:00:00' }), run({ at: '2026-03-03T23:59:00' }), run({ project: 'q' })]
  assert.equal(filter(rows, 1, null, now).length, 2)
  assert.equal(filter(rows, 7, 'p', now).length, 2)
  assert.equal(filter(rows, 0, 'p', now).length, 3)
})

test('first try: the rule of report.go', () => {
  // newest first, as the server sends them
  const rows = [
    run({ step: 'apply', round: 2 }),
    run({ step: 'apply', verdict: 'pass' }), // sent back later: not right
    run({ step: 'apply', repo: 'web', verdict: 'fail' }), // never sent back: right
    run({ step: 'qa', verdict: 'pass' }), // the second round 1 run of this task: not judged
    run({ step: 'qa', verdict: 'fail' }),
    run({ step: 'intake', verdict: '' }),
    run({ step: 'consult' }),
    run({ step: 'ci', round: 2 }),
  ]
  const j = firstTry(rows)
  assert.deepEqual(rows.map((r) => j.get(r)), [undefined, false, true, undefined, false, undefined, undefined, undefined])
  // a later round outside the filter still counts
  assert.equal(sum([rows[1]], 'usd', j).first, 0)
})

test('sum: units are apart, unknown is null', () => {
  const rows = [run({ usd: 3, seconds: 60 }), run({ round: 2, usd: 1 }), run({ credits: 9, output: 5 })]
  const s = sum(rows, 'usd', firstTry(rows))
  assert.deepEqual([s.runs, s.spent, s.repairs, s.time, s.output, s.cache], [3, 4, 0.25, 60, 5, null])
  assert.equal(sum(rows, 'credits', firstTry(rows)).spent, 9)
  assert.equal(sum([run({})], 'usd', new Map()).repairs, null)
})

test('group and sort: unknown is last in both orders', () => {
  const rows = [run({ step: 'a', usd: 1 }), run({ step: 'b' }), run({ step: 'c', usd: 2 })]
  const g = group(rows, (r) => r.step, (r) => r.step, 'usd', new Map())
  const keys = (dir: 1 | -1) => sort(g, 'spent', dir).map((x) => x.key).join('')
  assert.equal(keys(-1), 'cab')
  assert.equal(keys(1), 'acb')
  assert.equal(sort(g, 'name', -1)[0].key, 'c')
})

test('formats', () => {
  assert.deepEqual([money(0, 'usd'), money(1.5, 'usd'), money(1234.4, 'credits')], ['—', '$1.50', '1,234 cr'])
  assert.deepEqual([pct(null), pct(0), pct(0.256)], ['—', '0%', '26%'])
  assert.deepEqual([time(null), time(40), time(90)], ['—', '40 s', '1.5 min'])
  assert.deepEqual([tokens(0), tokens(999), tokens(1500), tokens(15_000_000)], ['—', '999', '2 k', '15.0 M'])
})
