// The Hub, station, lab and start windows.
import { useEffect, useState } from 'react'
import { enc, getJSON, getText, type CostRow, type Costs, type Lab, type Summary } from './api'
import type { Station } from './map'
import { boxOf } from './where'
import { Card, STATIONS, bySince, num, stepName, usd, type Actions } from './ui'

/** A bar for each step. Dollars and credits are two different units, so they are two charts. */
export function Bars({ rows }: { rows: CostRow[] }) {
  return (
    <>
      {([['cost_usd', 'rework_usd', usd, 'cost'], ['credits', 'rework_credits', num, 'credits']] as const).map(([all, rework, show, unit]) => {
        const total = rows.reduce((a, r) => a + r[all], 0)
        if (!total) return null
        const max = Math.max(...rows.map((r) => r[all]))
        const again = rows.reduce((a, r) => a + r[rework], 0)
        return (
          <div key={unit}>
            <p>
              Total {unit}: <b>{show(total)}</b>. Repairs: {Math.round((again / total) * 100)}%.
            </p>
            {rows
              .filter((r) => r[all] > 0)
              .map((r) => (
                <div key={r.step} className="g">
                  <span>{stepName(r.step)}</span>
                  <i>
                    <u style={{ width: `${((r[all] - r[rework]) / max) * 100}%` }} />
                    <u style={{ width: `${(r[rework] / max) * 100}%` }} />
                  </i>
                  <b>{show(r[all])}</b>
                </div>
              ))}
          </div>
        )
      })}
      <p className="dim">Red is work in round 2 or later.</p>
    </>
  )
}

function useCosts(tick: number) {
  const [costs, setCosts] = useState<Costs | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    getJSON<Costs>('/api/costs')
      .then((c) => (setCosts(c), setError('')))
      .catch((e) => setError((e as Error).message))
  }, [tick])
  return { costs, error }
}

function Group({ title, list, onOpen }: { title: string; list: Summary[]; onOpen: (name: string) => void }) {
  return (
    <div className="in">
      <h3>
        {title} ({list.length})
      </h3>
      {list.length ? (
        <div className="list">
          {list.map((c) => (
            <Card key={c.change} c={c} onClick={() => onOpen(c.change)} />
          ))}
        </div>
      ) : (
        <p className="dim">Nothing here now.</p>
      )}
    </div>
  )
}

export function StationWindow(props: {
  station: Station
  changes: Summary[]
  tickets: string[]
  onOpen: (name: string) => void
  onTicket: (id: string) => void
  tick: number
}) {
  const { station, onOpen } = props
  const s = STATIONS[station]
  const { costs } = useCosts(props.tick)
  const here = props.changes.filter((c) => boxOf(c).at === station).sort(bySince)
  if (station === 'hub')
    return (
      <>
        <Group title="To answer" list={here.filter((c) => boxOf(c).lane === 'answer')} onOpen={onOpen} />
        <Group title="To merge" list={here.filter((c) => boxOf(c).lane === 'merge')} onOpen={onOpen} />
        <p className="dim">The ticket that waits longest is first.</p>
      </>
    )
  if (station === 'merged') return <Group title="Merged" list={[...here].sort((a, b) => b.updated.localeCompare(a.updated))} onOpen={onOpen} />
  const spent = (costs?.all ?? []).filter((r) => s.steps.includes(r.step))
  return (
    <>
      <div className="in">
        <p>
          <b>{s.role}.</b>
        </p>
        <dl>
          <dt>Who</dt>
          <dd>{s.who}</dd>
          <dt>Reads</dt>
          <dd>{s.reads}</dd>
          <dt>Writes</dt>
          <dd>{s.writes}</dd>
          {s.sizes && (
            <>
              <dt>Sizes</dt>
              <dd>{s.sizes}</dd>
            </>
          )}
        </dl>
        {spent.some((r) => r.cost_usd > 0 || r.credits > 0) && <Bars rows={spent} />}
      </div>
      {station === 'explorer' ? (
        <div className="in">
          <h3>New tickets ({props.tickets.length})</h3>
          {props.tickets.length === 0 && <p className="dim">No new ticket.</p>}
          <div className="row tight">
            {props.tickets.map((t) => (
              <button key={t} className="b" onClick={() => props.onTicket(t)}>
                {t}
              </button>
            ))}
          </div>
        </div>
      ) : (
        <Group title="Tickets here" list={here} onOpen={onOpen} />
      )}
    </>
  )
}

/** The skill lab, read only: a session needs a terminal, so the page gives the command. onTerminal: the server has one. */
export function LabWindow({ lab, onTerminal }: { lab: Lab | null; onTerminal?: () => void }) {
  const [file, setFile] = useState('')
  const [text, setText] = useState('')
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!file) return
    let old = false
    setText('Loading…')
    getText(`/api/lab/reports/${file.split('/').map(enc).join('/')}`)
      .then((t) => !old && setText(t || 'The report is empty.'))
      .catch((e) => !old && setText(`Cannot load the report: ${(e as Error).message}`))
    return () => {
      old = true
    }
  }, [file])
  if (!lab) return <div className="in">Loading…</div>
  if (file)
    return (
      <div className="in">
        <button className="b" onClick={() => setFile('')}>
          ‹ All reports
        </button>
        <h3 className="report">{file}</h3>
        <pre tabIndex={0} aria-label="Report">{text}</pre>
      </div>
    )
  return (
    <>
      <div className="in">
        <p>
          <b>{lab.busy ? 'A session runs now.' : 'No session runs.'}</b> The lab tries new skills in its own sandbox. No ticket goes through it.
        </p>
        <p>To start a session, run this command in a terminal:</p>
        <div className="row tight">
          <code className="cmd">factory lab</code>
          {navigator.clipboard && (
            <button className="b" onClick={() => navigator.clipboard.writeText('factory lab').then(() => setCopied(true), () => {})}>
              {copied ? 'Copied' : 'Copy'}
            </button>
          )}
          {onTerminal && (
            <button className="b" onClick={onTerminal}>
              Open terminal
            </button>
          )}
        </div>
      </div>
      <div className="in">
        <h3>Skills ({lab.skills.length})</h3>
        <p className={lab.skills.length ? 'text' : 'dim'}>{lab.skills.join(', ') || 'No skill in the lab.'}</p>
      </div>
      <div className="in">
        <h3>Reports ({lab.reports.length})</h3>
        {lab.reports.length === 0 && <p className="dim">No report.</p>}
        <div className="list">
          {lab.reports.map((r) => (
            <button key={r.file} className="b report" onClick={() => setFile(r.file)}>
              {r.date} {r.skill}: {r.file.slice(r.skill.length + 1, -3).replace(`-${r.date}`, '')}
            </button>
          ))}
        </div>
      </div>
    </>
  )
}

/** The shell on the machine of the factory: ttyd in a frame. tmux keeps the session when the window closes. */
export function TerminalWindow() {
  return (
    <div className="term">
      <iframe src="/terminal/" title="Terminal" allow="clipboard-read; clipboard-write" onLoad={(e) => e.currentTarget.contentWindow?.focus()} />
      <p className="dim">The session keeps running when you close this window. To copy, hold Shift (Option on a Mac) and select the text.</p>
    </div>
  )
}

export function StartWindow({ tickets, ticket, actions, onDone }: { tickets: string[]; ticket?: string; actions: Actions; onDone: () => void }) {
  const [chosen, setChosen] = useState(ticket ?? '')
  const [repos, setRepos] = useState('')
  const id = tickets.includes(chosen) ? chosen : (tickets[0] ?? '')
  if (!id) return <div className="in">No new ticket. Write tickets/T-n.md in the store, or use factory explore.</div>
  const submit = async () => {
    const rs = repos.split(',').map((r) => r.trim()).filter(Boolean)
    if (await actions.run(`ticket:${id}`, '', '/api/start', { ticket: id, repos: rs })) onDone()
  }
  return (
    <div className="in">
      <div className="row">
        <select value={id} onChange={(e) => setChosen(e.target.value)} aria-label="Ticket">
          {tickets.map((t) => (
            <option key={t}>{t}</option>
          ))}
        </select>
        <input value={repos} onChange={(e) => setRepos(e.target.value)} aria-label="Repos" placeholder="repos, comma-separated (empty: the ticket's Repos: line)" />
        <button className="b go" disabled={actions.off(`ticket:${id}`, '')} onClick={submit}>
          Start
        </button>
      </div>
    </div>
  )
}
