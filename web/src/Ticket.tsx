// The window of one change: question and actions, facts, route, runs, criteria, documents, events, credits.
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import { enc, getJSON, getText, type Detail, type Run } from './api'
import { agentLines } from './Board'
import { Bars } from './Windows'
import { age, changePath, dur, num, stateText, stepName, usd, type Actions } from './ui'

const runKey = (r: Run) => `${r.step}|${r.repo}|${r.round}`
/** How long a run took. 0 when there is nothing to show: it waits for a slot, or you accepted it. */
const time = (r: Run) => {
  if (r.queued || r.state === 'accepted') return 0
  const end = r.end ? Date.parse(r.end) : r.state === 'running' ? Date.now() : NaN
  return end - Date.parse(r.start) || 0
}
const cellWord = (r: Run) =>
  r.queued ? 'waits for a QA slot'
    : r.state === 'running' ? 'now'
    : r.state === 'accepted' ? 'accepted by you'
    : r.state === 'pass' ? 'done'
    : r.state === 'fail' ? (r.verdict === 'needs-human' || r.verdict === 'unclear' ? 'question' : 'failed')
    : 'stopped'
const cellClass = (r: Run) =>
  r.queued || r.state === 'stopped' ? 'halted' : r.state === 'running' ? 'now' : r.state === 'fail' ? 'fail' : r.state === 'accepted' ? 'accepted' : ''
const docPath = (change: string, file: string) => `${changePath(change)}/docs/${file.split('/').map(enc).join('/')}`

export function Ticket({ name, tick, actions }: { name: string; tick: number; actions: Actions }) {
  const [d, setD] = useState<Detail | null>(null)
  const [error, setError] = useState('')
  const [files, setFiles] = useState<string[]>([])
  const [picked, setPicked] = useState<string | null>(null) // null: follow the newest run
  useEffect(() => {
    let old = false
    getJSON<Detail>(changePath(name))
      .then((x) => !old && (setD(x), setError('')))
      .catch((e) => !old && setError((e as Error).message))
    getJSON<string[]>(`${changePath(name)}/docs`)
      .then((x) => !old && setFiles(x))
      .catch(() => {})
    return () => {
      old = true
    }
  }, [name, tick])

  if (!d) return <div className="in full">{error ? `Cannot load this change: ${error}` : 'Loading…'}</div>

  const runs = d.runs ?? []
  const run = runs.find((r) => runKey(r) === picked) ?? [...runs].reverse().find((r) => r.state === 'running') ?? runs.at(-1)
  const total = runs.reduce((a, r) => a + time(r), 0)
  const doc = d.doc
  const qa = new Map(runs.filter((r) => r.step === 'qa' && r.summary).map((r) => [r.repo, r]))
  const reports = files.filter((f) => /^reviews\/qa.*\.md$/.test(f))

  return (
    <>
      <Ask d={d} actions={actions} />
      {error && <div className="in full bad">The data is old: {error}</div>}

      <div className="in full">
        {doc?.goal && <p className="text">{doc.goal}</p>}
        <div className="facts">
          <Fact k="Now" v={stateText(d)} />
          <Fact k="Size" v={d.size || 'normal'} />
          <Fact k="Repos" v={d.repos.join(', ')} />
          {total > 0 && <Fact k="Time in steps" v={dur(total)} />}
          {d.cost_usd > 0 && <Fact k="Cost" v={usd(d.cost_usd)} />}
          {d.credits > 0 && <Fact k="Credits" v={num(d.credits)} />}
          {(d.laps ?? 1) > 1 && <Fact k="Repair rounds" v={String(d.laps - 1)} />}
          {d.prs.length > 0 && <Fact k="Pull request" v={d.prs.map((u) => <PR key={u} url={u} many={d.prs.length > 1} />)} />}
        </div>
      </div>

      {runs.length > 0 && <Route d={d} run={run} onPick={setPicked} />}

      <div className="stack">
        {run ? <RunPanel change={d.change} run={run} runs={runs} onPick={setPicked} tick={tick} /> : <div className="in">No step has run yet.</div>}
      </div>

      <div className="stack">
        <div className="in">
          <h3>Acceptance criteria</h3>
          {doc?.criteria?.length ? (
            <ul>
              {doc.criteria.map((c, i) => (
                <li key={i}>{c}</li>
              ))}
            </ul>
          ) : (
            <p className="dim">The ticket has no list of criteria.</p>
          )}
          {[...qa.values()].map((r) => (
            <p key={r.repo}>
              <b>QA{r.repo && d.repos.length > 1 ? ` (${r.repo})` : ''}:</b> {r.summary}
            </p>
          ))}
          {reports.map((f) => (
            <Report key={f} change={d.change} file={f} tick={tick} />
          ))}
        </div>
        <Docs change={d.change} files={files} tick={tick} />
        <div className="in">
          <h3>Events</h3>
          <ul className="events">
            {[...(d.events ?? [])].reverse().map((e, i) => (
              <li key={i}>
                <span className="dim">{age(e.ts)}</span>
                <span>
                  <b>{[e.step && stepName(e.step), e.repo, e.event].filter(Boolean).join(' · ')}</b> {e.detail.split('\n')[0]}
                </span>
              </li>
            ))}
          </ul>
        </div>
        <Spent d={d} />
      </div>
    </>
  )
}

/** Cost by step. The total is the change's own: consults and other costs are not runs, so they are "Other". */
function Spent({ d }: { d: Detail }) {
  // no run has a known cost: one "Other" bar would say nothing, the total is in the facts
  if (!d.runs.some((r) => r.cost_usd > 0 || r.credits > 0)) return null
  const rows = [...new Set(d.runs.map((r) => r.step))].map((step) => {
    const sum = (k: 'cost_usd' | 'credits', minLap: number) => d.runs.filter((r) => r.step === step && r.lap >= minLap).reduce((a, r) => a + r[k], 0)
    return { step, cost_usd: sum('cost_usd', 1), credits: sum('credits', 1), rework_usd: sum('cost_usd', 2), rework_credits: sum('credits', 2) }
  })
  const rest = (total: number, k: 'cost_usd' | 'credits') => {
    const n = total - rows.reduce((a, r) => a + r[k], 0)
    return n > 0.001 ? n : 0 // not a float rounding rest
  }
  rows.push({ step: 'Other', cost_usd: rest(d.cost_usd, 'cost_usd'), credits: rest(d.credits, 'credits'), rework_usd: 0, rework_credits: 0 })
  return (
    <div className="in">
      <h3>Cost by step</h3>
      <Bars rows={rows} />
    </div>
  )
}

function Fact({ k, v }: { k: string; v: ReactNode }) {
  return (
    <span>
      <b>{v}</b>
      {k}
    </span>
  )
}

/** "#7", and with the repo when a change has more than one PR: the URL is github.com/<owner>/<repo>/pull/<n>. */
const prName = (url: string, many: boolean) => `${many ? `${url.split('/').at(-3)} ` : ''}#${url.split('/').pop()}`

function PR({ url, many }: { url: string; many: boolean }) {
  return (
    <a href={url} target="_blank" rel="noreferrer">
      {prName(url, many)}{' '}
    </a>
  )
}

/** The question of a waiting change and every action that is possible now. */
function Ask({ d, actions }: { d: Detail; actions: Actions }) {
  const [text, setText] = useState('')
  const [from, setFrom] = useState('')
  const [accept, setAccept] = useState('')
  const waiting = d.status === 'waiting' ? d.waiting : undefined
  const failed = d.steps.filter((s) => s.unit === d.cursor && s.state === 'fail')
  const atCursor = d.steps.find((s) => s.unit === d.cursor)
  const stopped = d.status === 'stopped' || (d.status === 'waiting' && waiting !== 'approve')
  const canAccept = (waiting === 'escalate' || waiting === 'halt') && failed.length > 0
  if (d.status === 'done') return null

  const sig = `${d.status}|${d.waiting}|${d.cursor}|${d.updated}`
  const off = actions.off(d.change, sig)
  const send = async (verb: string, body: object = {}) => {
    if (await actions.run(d.change, sig, `${changePath(d.change)}/${verb}`, body)) setText('')
  }
  const fromStep = from || (atCursor?.id ?? d.steps.at(-1)?.id ?? '')
  const acceptStep = failed.some((s) => s.id === accept) ? accept : (failed[0]?.id ?? '')

  const [title, why] =
    d.status === 'running' ? ['', '']
      : d.status === 'stopped' ? ['This change is stopped. What now?', d.reason]
      : waiting === 'approve' ? ['Is this ready to go on?', d.reason]
      : waiting === 'human' ? ['The PR waits for you. Did you merge it on GitHub?', d.reason]
      : waiting === 'gone' ? ['The runner process is dead.', `${d.reason ?? ''} Nothing works on this change now. You can resume it.`]
      : ['The factory stopped here. What now?', d.reason]

  return (
    <div className={title ? 'in ask full' : 'in full'}>
      {title && (
        <>
          <h3>{title}</h3>
          <p className="text">{why}</p>
          {atCursor?.detail && !d.reason?.includes(atCursor.detail.slice(0, 80)) && <p className="text dim">{atCursor.detail}</p>}
          <textarea
            rows={2}
            value={text}
            onChange={(e) => setText(e.target.value)}
            aria-label="Your note or answer"
            placeholder={waiting === 'approve' ? 'Note for the next step (optional)' : 'Your answer, or why'}
          />
        </>
      )}
      <div className="row">
        {waiting === 'approve' && (
          <button className="b go" disabled={off} onClick={() => send('approve', { note: text })}>
            Approve
          </button>
        )}
        {waiting === 'human' && (
          <>
            <button className="b go" disabled={off} onClick={() => send('resume', { answer: text })}>
              I merged it
            </button>
            {d.prs.map((u) => (
              <a key={u} className="b" href={u} target="_blank" rel="noreferrer">
                Open PR {prName(u, d.prs.length > 1)}
              </a>
            ))}
            {d.steps.some((s) => s.id === 'apply') && (
              <button className="b no" disabled={off || !text.trim()} title="Write what is wrong first" onClick={() => send('rerun', { from: 'apply', answer: text })}>
                Send back
              </button>
            )}
          </>
        )}
        {stopped && waiting !== 'human' && (
          <button className="b go" disabled={off} onClick={() => send('resume', { answer: text })}>
            {waiting === 'gone' ? 'Resume' : 'Answer and resume'}
          </button>
        )}
        {canAccept && (
          <span className="pair">
            <select value={acceptStep} onChange={(e) => setAccept(e.target.value)} aria-label="Step to accept">
              {failed.map((s) => (
                <option key={s.id} value={s.id}>
                  {stepName(s.id)}
                </option>
              ))}
            </select>
            <button className="b" disabled={off || !text.trim()} title="Write why first" onClick={() => send('accept', { step: acceptStep, why: text })}>
              Accept as pass
            </button>
          </span>
        )}
        {stopped && (
          <span className="pair">
            <select value={fromStep} onChange={(e) => setFrom(e.target.value)} aria-label="Step to run again">
              {d.steps.map((s) => (
                <option key={s.id} value={s.id}>
                  {stepName(s.id)}
                </option>
              ))}
            </select>
            <button className="b" disabled={off} onClick={() => send('rerun', { from: fromStep, answer: text })}>
              Rerun from this step
            </button>
          </span>
        )}
        {d.status === 'running' && (
          <button className="b no" disabled={off} onClick={() => confirm(`Stop ${d.change}?`) && send('stop')}>
            Stop
          </button>
        )}
      </div>
      {!actions.hasToken && <p>Actions are off. Open the link that factory web prints.</p>}
    </div>
  )
}

/** One row for each lap, one column for each step. */
function Route({ d, run, onPick }: { d: Detail; run?: Run; onPick: (k: string) => void }) {
  const runs = d.runs
  // the steps of the pipeline, plus the steps of old changes, each after the step that ran before it
  const cols = d.steps.map((s) => s.id)
  runs.forEach((r, i) => {
    if (!cols.includes(r.step)) cols.splice(i ? cols.indexOf(runs[i - 1].step) + 1 : 0, 0, r.step)
  })
  const laps = Math.max(d.laps ?? 1, ...runs.map((r) => r.lap))
  return (
    <div className="in full">
      <h3>Route through the factory. Click a step to see the run.</h3>
      <div className="scroll">
        <div className="grid" style={{ gridTemplateColumns: `70px repeat(${cols.length}, minmax(0, 1fr))`, minWidth: 70 + cols.length * 78 }}>
          <span />
          {cols.map((c) => (
            <span key={c} className="h">
              {stepName(c)}
            </span>
          ))}
          {Array.from({ length: laps }, (_, i) => i + 1).map((lap) => (
            <Fragment key={lap}>
              <span className="rl">Round {lap}</span>
              {cols.map((step) => {
                const here = runs.filter((r) => r.lap === lap && r.step === step)
                if (!here.length) return <span key={step} className="void" />
                return (
                  <span key={step} className="cells">
                    {[...new Set(here.map((r) => r.repo))].map((repo) => {
                      const rs = here.filter((r) => r.repo === repo)
                      const last = rs[rs.length - 1]
                      const on = !!run && rs.includes(run)
                      return (
                        <button key={repo} className={`cell ${cellClass(last)}${on ? ' on' : ''}`} aria-pressed={on} onClick={() => onPick(runKey(last))}>
                          {d.repos.length > 1 && repo && <small>{repo}</small>}
                          {cellWord(last)}
                          {rs.length > 1 && <em> ×{rs.length}</em>}
                          {time(last) > 0 && <small>{dur(time(last))}</small>}
                        </button>
                      )
                    })}
                  </span>
                )
              })}
            </Fragment>
          ))}
        </div>
      </div>
    </div>
  )
}

function RunPanel({ change, run, runs, onPick, tick }: { change: string; run: Run; runs: Run[]; onPick: (k: string) => void; tick: number }) {
  const same = runs.filter((r) => r.step === run.step && r.repo === run.repo && r.lap === run.lap)
  return (
    <div className="in">
      <h3>
        {stepName(run.step)}
        {run.repo ? ` (${run.repo})` : ''}, run {run.round}: {cellWord(run)}
      </h3>
      {same.length > 1 && (
        <div className="row tight">
          {same.map((r) => (
            <button key={r.round} className={r === run ? 'b go' : 'b'} onClick={() => onPick(runKey(r))}>
              Run {r.round}: {cellWord(r)}
            </button>
          ))}
        </div>
      )}
      {run.summary && <p className="text">{run.summary}</p>}
      <dl>
        {run.verdict && run.state !== 'accepted' && <Row k="Verdict" v={run.verdict} />}
        <Row k={run.state === 'accepted' ? 'At' : 'Started'} v={new Date(run.start).toLocaleString()} />
        {time(run) > 0 && <Row k="Time" v={dur(time(run))} />}
        {run.cost_usd > 0 && <Row k="Cost" v={usd(run.cost_usd)} />}
        {run.credits > 0 && <Row k="Credits" v={num(run.credits)} />}
        {run.feedback && <Row k="Feedback" v={run.feedback} />}
      </dl>
      {run.state !== 'accepted' && <Log key={runKey(run)} change={change} run={run} tick={tick} />}
    </div>
  )
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <>
      <dt>{k}</dt>
      <dd className="text">{v}</dd>
    </>
  )
}

function Log({ change, run, tick }: { change: string; run: Run; tick: number }) {
  const [text, setText] = useState<string | null>(null)
  const ref = useRef<HTMLPreElement>(null)
  const follow = useRef(true) // at the end of the log: stay there. Scrolled up: do not move.
  const live = run.state === 'running'
  useEffect(() => {
    let old = false
    const load = () =>
      getText(`${changePath(change)}/log/${enc(run.step)}?round=${run.round}${run.repo ? `&repo=${enc(run.repo)}` : ''}`)
        .then((t) => !old && setText(t))
        .catch(() => !old && setText((t) => t ?? ''))
    load()
    const timer = live ? setInterval(load, 2000) : undefined // logs grow without a state change
    return () => {
      old = true
      clearInterval(timer)
    }
  }, [change, run.step, run.repo, run.round, live, tick])
  useEffect(() => {
    if (follow.current && ref.current) ref.current.scrollTop = ref.current.scrollHeight
  }, [text])
  return (
    <pre
      ref={ref}
      tabIndex={0}
      aria-label="Log of this run"
      onScroll={(e) => {
        const p = e.currentTarget
        follow.current = p.scrollHeight - p.scrollTop - p.clientHeight < 24
      }}
    >
      {text === null ? 'Loading…' : text ? agentLines(text).map((l, i) => <div key={i} className={l.tool ? 'tool' : ''}>{l.text}</div>) : 'No output for this run.'}
    </pre>
  )
}

function useDoc(change: string, file: string, tick: number) {
  const [doc, setDoc] = useState({ file: '', body: '' })
  useEffect(() => {
    let old = false
    if (file)
      getText(docPath(change, file))
        .then((body) => !old && setDoc({ file, body }))
        .catch((e) => !old && setDoc({ file, body: `Cannot read ${file}: ${(e as Error).message}` }))
    return () => {
      old = true
    }
  }, [change, file, tick])
  return doc.file === file ? doc.body : '' // new data must not empty the text: the scroll position stays
}

function Report({ change, file, tick }: { change: string; file: string; tick: number }) {
  const body = useDoc(change, file, tick)
  return (
    <>
      <p className="dim">{file}</p>
      <pre>{body}</pre>
    </>
  )
}

function Docs({ change, files, tick }: { change: string; files: string[]; tick: number }) {
  const [file, setFile] = useState('')
  const body = useDoc(change, file, tick)
  return (
    <div className="in">
      <h3>Documents</h3>
      {files.length === 0 && <p className="dim">No documents.</p>}
      <div className="row tight">
        {files.map((f) => (
          <button key={f} className={f === file ? 'b go' : 'b'} aria-pressed={f === file} onClick={() => setFile(f === file ? '' : f)}>
            {f}
          </button>
        ))}
      </div>
      {file && <pre>{body}</pre>}
    </div>
  )
}
