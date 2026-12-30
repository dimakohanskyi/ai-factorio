// Names, numbers and small parts that the page and its windows share.
import { useEffect, useState } from 'react'
import { enc, post, type Summary } from './api'
import type { Station } from './map'

export const NAMES: Record<string, string> = {
  intake: 'Intake', 'pr-intake': 'PR intake', preflight: 'Preflight', propose: 'Propose', 'plan-review': 'Plan review', apply: 'Apply',
  ci: 'CI', 'gh-checks': 'GitHub checks', qa: 'QA', evidence: 'Evidence', verdict: 'Verdict', merge: 'Merge', consult: 'Explorer answers',
}
export const stepName = (id: string) => NAMES[id] ?? id

export const STATIONS: Record<Station, { name: string; role: string; who: string; steps: string[]; reads?: string; writes?: string; sizes?: string }> = {
  explorer: { name: 'Explorer', role: 'Writes the ticket', who: 'Agent', steps: ['consult'], reads: 'Your idea, the repo code', writes: 'A ticket' },
  intake: { name: 'Intake', role: 'Checks the ticket', who: 'Agent', steps: ['intake', 'pr-intake'], reads: 'The ticket, the repo code', writes: 'intake.md, checks.yaml' },
  preflight: { name: 'Preflight', role: 'Builds main first', who: 'Script', steps: ['preflight'], reads: 'checks.yaml, the main branch', writes: 'Build and lint result' },
  approval: { name: 'Your approval', role: 'You say yes or no', who: 'You', steps: [], reads: 'intake.md, preflight result', writes: 'Your decision' },
  propose: { name: 'Propose', role: 'Writes the plan', who: 'Agent', steps: ['propose'], reads: 'The ticket, intake.md, the repo code', writes: 'proposal.md, design.md, tasks.md', sizes: 'Normal and large tickets' },
  'plan-review': { name: 'Plan review', role: 'Checks large plans', who: 'Agent', steps: ['plan-review'], reads: 'intake.md and the plan', writes: 'A review of the plan', sizes: 'Only large tickets' },
  apply: { name: 'Apply', role: 'Writes the code', who: 'Agent', steps: ['apply'], reads: 'The plan, feedback of failed checks', writes: 'Commits and the PR' },
  ci: { name: 'CI', role: 'Build, lint, all tests', who: 'Script', steps: ['ci'], reads: 'The branch of the ticket', writes: 'Build, lint and test result' },
  'gh-checks': { name: 'GitHub checks', role: 'Waits for the PR', who: 'Script', steps: ['gh-checks'], reads: 'The checks of the PR', writes: 'Green, or the log of the red check' },
  qa: { name: 'QA', role: 'Runs the program', who: 'Agent', steps: ['qa'], reads: 'Criteria, the diff, the running program', writes: 'A QA report with proof' },
  evidence: { name: 'Evidence', role: 'Reports on the PR', who: 'Script', steps: ['evidence', 'verdict'], reads: 'The QA report', writes: 'One PR comment' },
  hub: { name: 'Hub', role: 'Work that waits for you', who: 'You', steps: ['merge'] },
  merged: { name: 'Merged', role: 'Work that is done', who: 'Script', steps: [] },
  lab: { name: 'Lab', role: 'Tries new skills', who: 'You and an agent', steps: [] },
  control: { name: 'Control room', role: 'Cost, time, quality', who: 'You', steps: [] },
}

export function age(ts: string) {
  const s = Math.max(0, (Date.now() - new Date(ts).getTime()) / 1000)
  if (s < 60) return `${Math.floor(s)}\u00a0s`
  if (s < 3600) return `${Math.floor(s / 60)}\u00a0min`
  if (s < 86400) return `${Math.floor(s / 3600)}\u00a0h`
  return `${Math.floor(s / 86400)}\u00a0d`
}
export function dur(ms: number) {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return `${s} s`
  if (s < 3600) return `${Math.round(s / 60)} min`
  return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`
}
export const usd = (n: number) => `$${n.toFixed(2)}`
export const num = (n: number) => String(Math.round(n * 10) / 10)

export const needsYou = (c: Summary) => c.status === 'waiting' || c.status === 'stopped'
/** Longest wait first. */
export const bySince = (a: Summary, b: Summary) => (a.since || a.updated).localeCompare(b.since || b.updated)

export function stateText(c: Pick<Summary, 'status' | 'waiting' | 'size' | 'queued' | 'step'>) {
  if (c.status === 'done') return c.size === 'review' ? 'Done' : 'Merged'
  if (c.status === 'stopped') return 'Stopped'
  if (c.status === 'waiting') {
    if (c.waiting === 'approve') return 'Needs your approval'
    if (c.waiting === 'human') return 'Ready: merge it'
    if (c.waiting === 'gone') return 'The runner is gone'
    return 'Needs your help'
  }
  if (c.queued && c.step === 'qa') return 'Waits for a QA slot'
  return `In ${c.step.split('+').map(stepName).join(' and ')}`
}

export const sizeColor = (size?: string) => (size === 'quick' ? '#e2402e' : size === 'large' ? '#a64de0' : '#2e9be6')

export function Card({ c, onClick }: { c: Summary; onClick: () => void }) {
  const need = needsYou(c)
  return (
    <button className={need ? 'card need' : 'card'} onClick={onClick}>
      <i className="cr" style={{ background: sizeColor(c.size) }} />
      <span>
        {c.ticket} {c.title || c.change}
      </span>
      <small>
        {stateText(c)}
        {(c.laps ?? 1) > 1 && c.status !== 'done' ? `, round ${c.laps}` : ''}
        {need && c.since ? `, ${age(c.since)}` : ''}
        {c.inbox ? `, ${c.inbox} on the PR` : ''}
      </small>
      <i className="sg" aria-hidden="true">
        {(c.marks ?? []).map((m, i) => (
          <u key={i} className={c.status === 'done' || m === 'pass' ? 'd' : m === 'pending' ? '' : 'n'} />
        ))}
      </i>
    </button>
  )
}

export type Flash = { text: string; bad?: boolean }
export type Actions = ReturnType<typeof useActions>

export function useActions() {
  const [busy, setBusy] = useState<Record<string, string>>({})
  const [flash, setFlash] = useState<Flash | null>(null)
  const [hasToken] = useState(() => !!sessionStorage.getItem('factory-token'))
  useEffect(() => {
    if (!flash || flash.bad) return
    const t = setTimeout(() => setFlash(null), 8000)
    return () => clearTimeout(t)
  }, [flash])
  const free = (key: string) => setBusy(({ [key]: _, ...rest }) => rest)
  return {
    hasToken,
    flash,
    /** A button is off until the state (sig) changes, or 10 seconds, so a double click starts one run. */
    off: (key: string, sig: string) => !hasToken || busy[key] === sig,
    async run(key: string, sig: string, path: string, body?: object) {
      setBusy((b) => ({ ...b, [key]: sig }))
      setFlash(null)
      try {
        const r = await post(path, body)
        setFlash({ text: `${r.started}: started. Output in ${r.log}` })
        setTimeout(() => free(key), 10_000)
        return true
      } catch (e) {
        setFlash({ text: (e as Error).message, bad: true })
        free(key)
        return false
      }
    },
  }
}

export const changePath = (name: string) => `/api/changes/${enc(name)}`
