// The Run table: all recorded agent runs, grouped and sorted.
import { useEffect, useMemo, useState } from 'react'
import { getJSON, type RunRow, type Runs, type Summary } from './api'
import { RULE, filter, firstTry, group, has, money, pct, sort, sum, time, tokens, when, type Col, type Unit } from './runs'
import { stepName } from './ui'
import './runs.css'

const PERIODS: [number, string][] = [[1, 'Today'], [7, '7 days'], [14, '14 days'], [0, 'All']]
const BY = { step: 'Step', model: 'Model', ticket: 'Ticket', project: 'Project' }
const COLS: [Col, string][] = [['spent', 'Spent'], ['runs', 'Runs'], ['repairs', 'Repairs'], ['first', 'First try'], ['time', 'Time of a run'], ['output', 'Output tokens'], ['cache', 'Cache reads']]
const LIST = 100

function Seg<T>({ label, value, options, onChange }: { label: string; value: T; options: [T, string][]; onChange: (v: T) => void }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button key={String(v)} className="b" aria-pressed={v === value} onClick={() => onChange(v)}>
          {text}
        </button>
      ))}
    </div>
  )
}

export function RunsWindow({ tick, changes }: { tick: number; changes: Summary[] }) {
  const [data, setData] = useState<Runs | null>(null)
  const [error, setError] = useState('')
  const [days, setDays] = useState(14)
  const [chosenProject, setProject] = useState<string | null | undefined>() // undefined: not chosen yet
  const [chosenUnit, setUnit] = useState<Unit>()
  const [by, setBy] = useState<keyof typeof BY>('step')
  const [order, setOrder] = useState<{ col: Col; dir: 1 | -1 }>({ col: 'spent', dir: -1 })
  const [open, setOpen] = useState<string | null>(null) // the group whose runs are listed

  // old data stays on the page while the new data loads, so the filters and the scroll stay too
  useEffect(() => {
    getJSON<Runs>('/api/runs')
      .then((d) => (setData(d), setError('')))
      .catch((e) => setError((e as Error).message))
  }, [tick])
  const judged = useMemo(() => firstTry(data?.runs ?? []), [data])

  const failed = error && <p className="full bad">Cannot load the runs: {error}</p>
  if (!data) return failed || <div className="full in">Loading…</div>
  const all = data.runs
  if (!all.length) return <div className="full in">{failed}No runs are recorded yet.</div>

  const projects = [...new Set(all.map((r) => r.project))].sort()
  const project = chosenProject !== undefined ? chosenProject : projects.includes(data.project) ? data.project : null
  const mine = filter(all, 0, project)
  const both = has(all, 'usd') && has(all, 'credits')
  const unit: Unit = (both && chosenUnit) || (has(mine, 'usd') || !has(all, 'credits') ? 'usd' : has(mine, 'credits') || !has(all, 'usd') ? 'credits' : 'usd')

  // the titles are known only for the changes of this store
  const titles = new Map(changes.map((c) => [c.change, `${c.ticket} ${c.title || c.change}`]))
  const ticket = (r: RunRow) => (r.project === data.project && titles.get(r.change)) || r.change || '—'
  const keys: Record<keyof typeof BY, [(r: RunRow) => string, (r: RunRow) => string]> = {
    step: [(r) => r.step, (r) => stepName(r.step)],
    model: [(r) => r.model, (r) => r.model || '—'],
    ticket: [(r) => JSON.stringify([r.project, r.change]), ticket],
    project: [(r) => r.project, (r) => r.project],
  }
  const rows = filter(all, days, project)
  const groups = sort(group(rows, ...keys[by], unit, judged), order.col, order.dir)
  const total = sum(rows, unit, judged)
  const max = Math.max(...groups.map((g) => g.spent ?? 0))
  const shown = open === null ? undefined : groups.find((g) => g.key === open)
  const repos = shown?.rows.some((r) => r.repo)

  const head = (col: Col, text: string) => {
    const on = order.col === col
    return (
      <th key={col} aria-sort={on ? (order.dir > 0 ? 'ascending' : 'descending') : 'none'}>
        <button onClick={() => setOrder({ col, dir: on ? (order.dir > 0 ? -1 : 1) : col === 'name' ? 1 : -1 })}>
          {text}
          {on && (order.dir > 0 ? ' ↑' : ' ↓')}
        </button>
      </th>
    )
  }
  const cells = (s: ReturnType<typeof sum>) => (
    <>
      <td>{s.runs}</td>
      <td>{pct(s.repairs)}</td>
      <td>{pct(s.first)}</td>
      <td>{time(s.time)}</td>
      <td>{tokens(s.output)}</td>
      <td>{tokens(s.cache)}</td>
    </>
  )

  return (
    <div className="full run-table">
      {failed}
      <div className="row">
        <Seg label="Period" value={days} options={PERIODS} onChange={setDays} />
        <Seg label="Project" value={project} options={[[null, 'All projects'], ...projects.map((p): [string, string] => [p, p])]} onChange={setProject} />
        {both && <Seg label="Unit" value={unit} options={[['usd', '$'], ['credits', 'Credits']]} onChange={setUnit} />}
      </div>
      <div className="row">
        <Seg label="Group by" value={by} options={Object.entries(BY) as [keyof typeof BY, string][]} onChange={(b) => (setBy(b), setOpen(null))} />
      </div>
      <p className="dim">{RULE[unit]}</p>
      {open !== null ? (
        <>
          <div className="row title">
            <h3>{shown ? `${shown.name}: ${shown.runs} ${shown.runs === 1 ? 'run' : 'runs'}, ${money(shown.spent, unit)}` : 'No runs match these filters.'}</h3>
            <button className="b" autoFocus onClick={() => setOpen(null)}>
              Back to all
            </button>
          </div>
          {shown && (
            <>
              {shown.runs > LIST && <p className="dim">The newest {LIST} of {shown.runs} runs.</p>}
              <div className="scroll">
                <table className="list-of-runs">
                  <thead>
                    <tr>
                      {['When', 'Ticket', 'Step', ...(repos ? ['Repo'] : []), 'Round', 'Model', 'Verdict', 'Time', 'Spent', 'Output tokens'].map((h) => (
                        <th key={h}>{h}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {shown.rows.slice(0, LIST).map((r, i) => (
                      <tr key={i}>
                        <td>{when(r.at)}</td>
                        <td className="name-cell">{ticket(r)}</td>
                        <td>{stepName(r.step)}</td>
                        {repos && <td>{r.repo || '—'}</td>}
                        <td>{r.round || '—'}</td>
                        <td>{r.model || '—'}</td>
                        <td className={r.verdict && r.verdict !== 'pass' ? 'bad' : undefined}>{r.verdict || '—'}</td>
                        <td>{time(r.seconds)}</td>
                        <td>{money(r[unit], unit)}</td>
                        <td>{tokens(r.output)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </>
      ) : !rows.length ? (
        <p className="dim">No runs match these filters.</p>
      ) : (
        <div className="scroll">
          <table>
            <thead>
              <tr>
                {head('name', BY[by])}
                {COLS.map(([col, text]) => head(col, text))}
              </tr>
            </thead>
            <tbody>
              {groups.map((g) => (
                <tr key={g.key}>
                  <td className="name-cell">
                    <button onClick={() => setOpen(g.key)}>{g.name}</button>
                  </td>
                  <td>
                    <i aria-hidden="true">{g.spent && <u style={{ width: `${(g.spent / max) * 100}%` }} />}</i>
                    <span>{money(g.spent, unit)}</span>
                  </td>
                  {cells(g)}
                </tr>
              ))}
            </tbody>
            <tfoot>
              <tr>
                <td>Total</td>
                <td>{money(total.spent, unit)}</td>
                {cells(total)}
              </tr>
            </tfoot>
          </table>
        </div>
      )}
    </div>
  )
}
