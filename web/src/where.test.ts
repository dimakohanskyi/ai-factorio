// node --test src/where.test.ts
// @ts-ignore no Node types in this project
import test from 'node:test'
// @ts-ignore no Node types in this project
import assert from 'node:assert/strict'
import type { Summary } from './api'

// the .ts name is for Node; the cast gives tsc the types
const { boxOf, ticketBox } = (await import('./where' + '.ts')) as typeof import('./where')

const change = (p: Partial<Summary>) =>
  ({ change: 'a-change', ticket: 'T-1', status: 'running', step: 'apply', runs: {}, last: [], laps: 1, ...p }) as Summary
const at = (p: Partial<Summary>) => {
  const b = boxOf(change(p))
  return [b.at, b.mode, b.lane]
}
const ev = (step: string, event: string, detail = '') => ({ ts: '', step, repo: '', round: 1, event, detail })

test('running: the step at the cursor', () => {
  for (const s of ['intake', 'preflight', 'propose', 'plan-review', 'apply', 'ci', 'gh-checks', 'qa', 'evidence'])
    assert.deepEqual(at({ step: s }), [s, 'work', undefined])
})

test('queued: qa waits for a slot', () => {
  assert.deepEqual(at({ step: 'qa', queued: true }), ['qa', 'queue', undefined])
  assert.deepEqual(at({ step: 'ci', queued: true }), ['ci', 'work', undefined])
})

test('two steps run: the first that is not finished', () => {
  assert.equal(boxOf(change({ step: 'ci+qa' })).at, 'ci')
  assert.equal(boxOf(change({ step: 'ci+qa', last: [ev('ci', 'result', 'pass: ok')] })).at, 'qa')
})

test('waiting and stopped', () => {
  assert.deepEqual(at({ status: 'waiting', waiting: 'approve', step: 'propose' }), ['approval', 'need', undefined])
  assert.deepEqual(at({ status: 'waiting', waiting: 'human', step: 'merge' }), ['hub', 'need', 'merge'])
  for (const waiting of ['halt', 'escalate', 'gone', 'something-new'])
    assert.deepEqual(at({ status: 'waiting', waiting }), ['hub', 'need', 'answer'])
  assert.deepEqual(at({ status: 'stopped' }), ['hub', 'need', 'answer'])
})

test('done and new ticket', () => {
  assert.deepEqual(at({ status: 'done', step: 'end' }), ['merged', 'ready', undefined])
  const t = ticketBox('T-9')
  assert.deepEqual([t.id, t.at, t.mode], ['T-9', 'explorer', 'ready'])
})

test('review flow steps', () => {
  assert.equal(boxOf(change({ step: 'pr-intake', size: 'review' })).at, 'intake')
  assert.equal(boxOf(change({ step: 'verdict', size: 'review' })).at, 'evidence')
  assert.equal(boxOf(change({ size: 'review' })).size, 'normal')
})

test('unknown step: the known step before it, never a crash', () => {
  assert.equal(boxOf(change({ step: 'scan', last: [ev('ci', 'result'), ev('scan', 'start')] })).at, 'ci')
  assert.equal(boxOf(change({ step: 'scan', runs: { 'apply--x': 1, intake: 1 } })).at, 'apply')
  assert.equal(boxOf(change({ step: 'end', last: null, runs: undefined })).at, 'intake')
})

test('repair from lap 2', () => {
  assert.equal(boxOf(change({ laps: 1 })).repair, false)
  assert.equal(boxOf(change({ laps: 2 })).repair, true)
})
