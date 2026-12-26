// The old Home and Board. Not reachable for now (see App.tsx); Ticket.tsx still uses agentLines.
import { useCallback, useEffect, useRef, useState } from 'react'
import { enc, getJSON, getText, post, type Detail, type Event, type Step, type Summary } from './api'
import './board.css'

// ── helpers ──────────────────────────────────────────────────────────────────

const DAY = 24 * 3600 * 1000

function age(ts: string) {
  const s = Math.max(0, (Date.now() - new Date(ts).getTime()) / 1000)
  if (s < 60) return `${Math.floor(s)}s`
  if (s < 3600) return `${Math.floor(s / 60)}m`
  if (s < 86400) return `${Math.floor(s / 3600)}h`
  return `${Math.floor(s / 86400)}d`
}

const MARK: Record<string, [string, string]> = {
  pass: ['✓', 'g'],
  fail: ['⚠', 'y'],
  running: ['●', 'c spin'],
  pending: ['○', 'd'],
  you: ['○', 'y'],
}

function Mark({ state }: { state: string }) {
  const [sym, cls] = MARK[state] ?? MARK.pending
  return <span className={cls}>{sym}</span>
}

function Marks({ marks }: { marks: string[] }) {
  return (
    <span className="marks">
      {marks.map((m, i) => (
        <Mark key={i} state={m} />
      ))}
    </span>
  )
}

type Group = 'needs' | 'running' | 'done'

function groupOf(c: Summary): Group | null {
  if (c.status === 'waiting' || c.status === 'stopped') return 'needs'
  if (c.status === 'running') return 'running'
  return Date.now() - new Date(c.updated).getTime() < DAY ? 'done' : null // older done: archive
}

const GROUPS: [Group, string, string][] = [
  ['needs', 'Needs you', 'y'],
  ['running', 'Running', 'c'],
  ['done', 'Done today', 'g'],
]

function lineOf(c: Summary) {
  if (c.status === 'running') return `${c.step} · round ${Math.max(1, ...Object.values(c.runs ?? {}))}`
  if (c.status === 'done') return c.prs.length ? `PR merged · ${c.prs.length} PR` : 'done'
  return c.reason || `${c.waiting || c.status} at ${c.step}`
}

function Section({ title, cls, count }: { title: string; cls: string; count?: number }) {
  return (
    <div className="sec">
      <span className={cls}>{title.toUpperCase()}</span>
      <span className="rule" />
      {count !== undefined && <span className="d">{count}</span>}
    </div>
  )
}

// ── app ──────────────────────────────────────────────────────────────────────

type View = 'home' | 'board'

export default function Board() {
  const [view, setView] = useState<View>(location.hash === '#board' ? 'board' : 'home')
  const [changes, setChanges] = useState<Summary[]>([])
  const [sel, setSel] = useState<string>('')
  const [detail, setDetail] = useState<Detail | null>(null)
  const [flash, setFlash] = useState<{ text: string; bad?: boolean } | null>(null)
  const [tick, setTick] = useState(0) // bumps when the selected change changes on disk
  const [starting, setStarting] = useState(false)

  const selRef = useRef(sel)
  selRef.current = sel

  const loadList = useCallback(() => getJSON<Summary[]>('/api/changes').then(setChanges).catch(() => {}), [])

  useEffect(() => {
    loadList()
    const es = new EventSource('/api/stream')
    es.addEventListener('changed', (e) => {
      loadList()
      if ((e as MessageEvent).data === selRef.current) setTick((t) => t + 1)
    })
    return () => es.close()
  }, [loadList])

  // pick the first change that needs you when nothing is selected
  useEffect(() => {
    if (!sel && changes.length) {
      const first = GROUPS.flatMap(([g]) => changes.filter((c) => groupOf(c) === g))[0]
      if (first) setSel(first.change)
    }
  }, [changes, sel])

  useEffect(() => {
    if (!sel) return
    getJSON<Detail>(`/api/changes/${enc(sel)}`).then(setDetail).catch(() => setDetail(null))
  }, [sel, tick])

  const act = async (path: string, body: object = {}) => {
    try {
      const r = await post(path, body)
      setFlash({ text: `${r.started}: started · output in ${r.log}` })
      return true
    } catch (e) {
      setFlash({ text: String((e as Error).message), bad: true })
      return false
    }
  }

  const open = (name: string) => {
    setSel(name)
    setView('board')
  }

  const counts = { needs: 0, running: 0, done: 0 }
  for (const c of changes) {
    const g = groupOf(c)
    if (g) counts[g]++
  }
  const today = changes.filter((c) => Date.now() - new Date(c.updated).getTime() < DAY)

  return (
    <div className="old">
      <div className="term">
        <header>
          <a href="#">
            <b className="brand">ai-factorio</b>
          </a>
          <nav>
            {(['home', 'board'] as View[]).map((v) => (
              <button key={v} className={view === v ? 'tab on' : 'tab'} onClick={() => setView(v)}>
                {v === 'home' ? 'Home' : 'Board'}
              </button>
            ))}
          </nav>
          <span className="grow" />
          {counts.needs > 0 && <span className="ya pill">▲ {counts.needs} needs you</span>}
          <span className="c">● {counts.running} running</span>
          <span className="g">✓ {counts.done} done</span>
        </header>

        <main>
          {view === 'home' ? (
            <Home changes={changes} counts={counts} onOpen={open} onNew={() => setStarting(true)} onBoard={() => setView('board')} />
          ) : (
            <BoardView changes={changes} sel={sel} setSel={setSel} detail={detail?.change === sel ? detail : null} act={act} tick={tick} />
          )}
        </main>

        {starting && <StartForm act={act} onClose={() => setStarting(false)} />}

        <footer>
          <span className={flash?.bad ? 'r' : 'd'}>{flash?.text ?? ''}</span>
          <span className="grow" />
          <span className="d">
            ${today.reduce((a, c) => a + c.cost_usd, 0).toFixed(2)} · {today.reduce((a, c) => a + c.credits, 0).toFixed(1)} credits today
          </span>
        </footer>
      </div>
    </div>
  )
}

// ── home ─────────────────────────────────────────────────────────────────────

function Home(props: {
  changes: Summary[]
  counts: Record<Group, number>
  onOpen: (name: string) => void
  onNew: () => void
  onBoard: () => void
}) {
  const { changes, counts, onOpen } = props
  const activity = changes
    .flatMap((c) => (c.last ?? []).map((e) => ({ ...e, change: c.change })))
    .sort((a, b) => b.ts.localeCompare(a.ts))
    .slice(0, 10)
  const today = changes.filter((c) => Date.now() - new Date(c.updated).getTime() < DAY)
  const n = counts.needs
  return (
    <div className="home">
      <div className="col">
        <p className="lead">
          <b>{n === 0 ? 'Nothing needs you.' : n === 1 ? '1 change needs you.' : `${n} changes need you.`}</b>{' '}
          <span className="d">
            {counts.running} running · {counts.done} done today
          </span>
        </p>
        {GROUPS.map(([g, title, cls]) => {
          const cs = changes.filter((c) => groupOf(c) === g)
          if (!cs.length) return null
          return (
            <section key={g}>
              <Section title={title} cls={cls} count={cs.length} />
              {cs.map((c) => (
                <button key={c.change} className={`row ${g}`} onClick={() => onOpen(c.change)}>
                  <span className="l1">
                    <Mark state={g === 'needs' ? 'fail' : g === 'running' ? 'running' : 'pass'} />
                    <b>{c.change}</b>
                    <span className="d">
                      {c.ticket} · {c.repos.join(', ')}
                    </span>
                    <span className="grow" />
                    {g === 'done' && <span className="d">${c.cost_usd.toFixed(2)}</span>}
                    <span className="d">{age(c.updated)}</span>
                  </span>
                  <span className="l2">
                    <span className="why">{lineOf(c)}</span>
                    <Marks marks={c.marks} />
                  </span>
                </button>
              ))}
            </section>
          )
        })}
        <section>
          <Section title="Activity" cls="d" />
          {activity.map((e, i) => (
            <div key={i} className="act">
              <span className="d age">{age(e.ts)}</span>
              <span className="who">{e.change}</span>
              <EventText e={e} />
            </div>
          ))}
        </section>
      </div>
      <aside className="col side">
        <section>
          <Section title="Menu" cls="d" />
          <button className="menu" onClick={props.onNew}>
            <span className="c">▸</span> New ticket
          </button>
          <button className="menu" onClick={props.onBoard}>
            <span className="c">▸</span> Board
          </button>
        </section>
        <section>
          <Section title="Today" cls="d" />
          <div className="kv">
            <span className="d">spend</span>${today.reduce((a, c) => a + c.cost_usd, 0).toFixed(2)}
            <span className="d">credits</span>
            {today.reduce((a, c) => a + c.credits, 0).toFixed(1)}
            <span className="d">changes</span>
            {changes.length}
          </div>
        </section>
      </aside>
    </div>
  )
}

function EventText({ e }: { e: Event }) {
  const what = [e.step && `${e.step}${e.repo ? ` (${e.repo})` : ''}`, e.round ? `round ${e.round}` : '', e.event]
    .filter(Boolean)
    .join(' · ')
  const cls = ['escalate', 'halt', 'stop', 'stopped'].includes(e.event) ? 'y' : e.event === 'done' ? 'g' : ''
  return (
    <span className="ev">
      <span className={cls}>{what}</span> <span className="d">{e.detail.split('\n')[0]}</span>
    </span>
  )
}

// ── board ────────────────────────────────────────────────────────────────────

type Tab = 'output' | 'events' | 'docs' | 'info'
type Act = (path: string, body?: object) => Promise<boolean>

function BoardView(props: { changes: Summary[]; sel: string; setSel: (n: string) => void; detail: Detail | null; act: Act; tick: number }) {
  const { changes, sel, setSel, detail } = props
  return (
    <div className="board">
      <aside className="list">
        {GROUPS.map(([g, title, cls]) => {
          const cs = changes.filter((c) => groupOf(c) === g)
          if (!cs.length) return null
          return (
            <section key={g}>
              <Section title={title} cls={cls} count={cs.length} />
              {cs.map((c) => (
                <button key={c.change} className={c.change === sel ? `item on ${g}` : 'item'} onClick={() => setSel(c.change)}>
                  <span className="l1">
                    <Mark state={g === 'needs' ? 'fail' : g === 'running' ? 'running' : 'pass'} />
                    <span className="name">{c.change}</span>
                    <span className="d">{age(c.updated)}</span>
                  </span>
                  <span className="l2 d">{c.repos.join(', ')}</span>
                  <span className="l2 d">{lineOf(c)}</span>
                </button>
              ))}
            </section>
          )
        })}
      </aside>
      {detail ? <Focus key={detail.change} d={detail} act={props.act} tick={props.tick} /> : <div className="focus d">No change selected.</div>}
    </div>
  )
}

function Focus({ d, act, tick }: { d: Detail; act: Act; tick: number }) {
  const atCursor = d.steps.find((s) => s.unit === d.cursor) ?? d.steps[d.steps.length - 1]
  const [stepId, setStepId] = useState(atCursor?.id ?? '')
  const [tab, setTab] = useState<Tab>('output')
  const step = d.steps.find((s) => s.id === stepId)
  const needs = d.status === 'waiting' || d.status === 'stopped'
  const events = d.events ?? []
  return (
    <div className="focus">
      <div className="head">
        <b>{d.change}</b>
        <span className="grow" />
        <span className="d">
          {d.ticket} · {d.repos.join(', ')}
        </span>
        {d.prs.map((u) => (
          <a key={u} href={u} target="_blank" rel="noreferrer">
            PR #{u.split('/').pop()}
          </a>
        ))}
      </div>
      <div className="d">
        cost <span className="fg">${d.cost_usd.toFixed(2)}</span> · credits <span className="fg">{d.credits.toFixed(1)}</span>
        {d.size ? ` · ${d.size} flow` : ''}
      </div>

      <Rail steps={d.steps} sel={stepId} onSel={setStepId} />

      {needs && (
        <div className="reason">
          <div className="y">
            <b>
              Needs you · {d.waiting || d.status} at {d.step} · {age(d.updated)} ago
            </b>
          </div>
          <div className="text">{d.reason || 'The runner waits.'}</div>
          {atCursor?.detail && !d.reason?.includes(atCursor.detail.slice(0, 80)) && <div className="text d">{atCursor.detail}</div>}
        </div>
      )}

      <Actions d={d} act={act} failed={d.steps.filter((s) => s.unit === d.cursor && s.state === 'fail')} />

      <div className="tabs">
        {(['output', 'events', 'docs', 'info'] as Tab[]).map((t) => (
          <button key={t} className={tab === t ? 'tab on' : 'tab'} onClick={() => setTab(t)}>
            {t[0].toUpperCase() + t.slice(1)}
            {t === 'events' && <span className="d"> {events.length}</span>}
          </button>
        ))}
      </div>
      <div className="pane">
        {tab === 'output' && step && <Output change={d.change} step={step} live={d.status === 'running'} tick={tick} />}
        {tab === 'events' && (
          <div>
            {[...events].reverse().map((e, i) => (
              <div key={i} className="act">
                <span className="d age">{age(e.ts)}</span>
                <EventText e={e} />
              </div>
            ))}
          </div>
        )}
        {tab === 'docs' && <Docs change={d.change} tick={tick} />}
        {tab === 'info' && (
          <div className="kv">
            {(
              [
                ['status', `${d.status}${d.waiting ? ` (${d.waiting})` : ''}`],
                ['at', d.step],
                ['ticket', d.ticket],
                ['repos', d.repos.join(', ')],
                ['updated', new Date(d.updated).toLocaleString()],
                ['step', step ? `${step.id} · ${step.kind} · round ${step.round}` : '-'],
                ['result', step?.note ?? '-'],
              ] as [string, string][]
            ).map(([k, v]) => (
              <span key={k} style={{ display: 'contents' }}>
                <span className="d">{k}</span>
                <span>{v}</span>
              </span>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function Rail({ steps, sel, onSel }: { steps: Step[]; sel: string; onSel: (id: string) => void }) {
  return (
    <div className="rail">
      {steps.map((s, i) => (
        <span key={s.id} className="stop">
          {i > 0 && <span className="link" />}
          <button className={`step ${s.state}${s.id === sel ? ' on' : ''}`} onClick={() => onSel(s.id)} title={s.note}>
            <span className="top">
              <Mark state={s.state} /> {s.id}
            </span>
            <span className="d sub">{s.state === 'you' ? 'you' : s.round ? `r${s.round}` : ' '}</span>
          </button>
        </span>
      ))}
    </div>
  )
}

// agentLines is the readable view of a log, as the TUI's agentLines: "▸ tool what" per tool call, the agent's
// words, plain lines of a cmd step. Claude (stream-json) and copilot (json) lines are understood.
// ponytail: copy of internal/tui agentLines; one shared parser (server side) after the TUI refactor.
export function agentLines(raw: string): { text: string; tool?: boolean }[] {
  const out: { text: string; tool?: boolean }[] = []
  const add = (s?: string) => s?.split('\n').forEach((l) => l.trim() && out.push({ text: l.trimEnd() }))
  const args = (a: unknown) => {
    const o = (a ?? {}) as Record<string, unknown>
    for (const k of ['description', 'command', 'file_path', 'path', 'pattern', 'url', 'prompt'])
      if (typeof o[k] === 'string' && o[k]) return String(o[k]).split('\n')[0].slice(0, 160)
    return ''
  }
  for (const l of raw.split('\n')) {
    if (!l.startsWith('{')) {
      add(l)
      continue
    }
    let e: any
    try {
      e = JSON.parse(l)
    } catch {
      continue
    }
    if (e.type === 'assistant')
      for (const c of e.message?.content ?? []) {
        if (c.type === 'text') add(c.text)
        if (c.type === 'tool_use') out.push({ text: `▸ ${c.name} ${args(c.input)}`, tool: true })
      }
    else if (e.type === 'result' && e.result && !(out.length && e.result.includes(out[out.length - 1].text))) add(e.result)
    else if (e.type === 'assistant.message') add(e.data?.content)
    else if (e.type === 'tool.execution_start') out.push({ text: `▸ ${e.data?.toolName} ${args(e.data?.arguments)}`, tool: true })
  }
  return out
}

function Output({ change, step, live, tick }: { change: string; step: Step; live: boolean; tick: number }) {
  const [repo, setRepo] = useState(step.repos?.[0] ?? '')
  const [text, setText] = useState('')
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const load = () =>
      getText(`/api/changes/${enc(change)}/log/${enc(step.id)}${repo ? `?repo=${enc(repo)}` : ''}`)
        .then(setText)
        .catch(() => setText(''))
    load()
    if (!live) return
    const t = setInterval(load, 2000) // logs grow without a state change
    return () => clearInterval(t)
  }, [change, step.id, repo, live, tick])
  useEffect(() => {
    ref.current?.scrollTo(0, ref.current.scrollHeight)
  }, [text])
  return (
    <>
      {(step.repos?.length ?? 0) > 1 && (
        <div className="repos">
          {step.repos!.map((r) => (
            <button key={r} className={r === repo ? 'tab on' : 'tab'} onClick={() => setRepo(r)}>
              {r}
            </button>
          ))}
        </div>
      )}
      <pre ref={ref} className="log">
        {text ? (
          agentLines(text).map((l, i) => (
            <div key={i} className={l.tool ? 'c' : ''}>
              {l.text}
            </div>
          ))
        ) : (
          <span className="d">No output for {step.id} yet.</span>
        )}
      </pre>
    </>
  )
}

function Docs({ change, tick }: { change: string; tick: number }) {
  const [files, setFiles] = useState<string[]>([])
  const [file, setFile] = useState('')
  const [body, setBody] = useState('')
  useEffect(() => {
    getJSON<string[]>(`/api/changes/${enc(change)}/docs`).then((fs) => {
      setFiles(fs)
      setFile((f) => (fs.includes(f) ? f : (fs[0] ?? '')))
    })
  }, [change, tick])
  useEffect(() => {
    if (file) getText(`/api/changes/${enc(change)}/docs/${file.split('/').map(enc).join('/')}`).then(setBody)
  }, [change, file, tick])
  return (
    <div className="docs">
      <div className="files">
        {files.map((f) => (
          <button key={f} className={f === file ? 'tab on' : 'tab'} onClick={() => setFile(f)}>
            {f}
          </button>
        ))}
      </div>
      <pre className="log">{body}</pre>
    </div>
  )
}

// ── actions ──────────────────────────────────────────────────────────────────

type Form = { verb: string; label: string; field: 'note' | 'answer' | 'why'; pick?: string[]; pickKey?: 'from' | 'step' }

function Actions({ d, act, failed }: { d: Detail; act: Act; failed: Step[] }) {
  const [form, setForm] = useState<Form | null>(null)
  const [text, setText] = useState('')
  const [pick, setPick] = useState('')
  const base = `/api/changes/${enc(d.change)}`
  const forms: Form[] = []
  if (d.status === 'waiting' && d.waiting === 'approve') forms.push({ verb: 'approve', label: 'Approve', field: 'note' })
  if (d.status === 'stopped' || (d.status === 'waiting' && d.waiting !== 'approve')) {
    forms.push({ verb: 'resume', label: 'Answer and resume', field: 'answer' })
    forms.push({ verb: 'rerun', label: 'Rerun from a step', field: 'answer', pick: d.steps.map((s) => s.id), pickKey: 'from' })
  }
  if (d.status === 'waiting' && (d.waiting === 'escalate' || d.waiting === 'halt') && failed.length)
    forms.push({ verb: 'accept', label: 'Accept as pass', field: 'why', pick: failed.map((s) => s.id), pickKey: 'step' })

  const submit = async () => {
    if (!form) return
    const body: Record<string, string> = { [form.field]: text }
    if (form.pickKey) body[form.pickKey] = pick
    if (await act(`${base}/${form.verb}`, body)) {
      setForm(null)
      setText('')
    }
  }

  if (!forms.length && d.status !== 'running') return null
  return (
    <div className="actions">
      <div className="buttons">
        {forms.map((f) => (
          <button
            key={f.verb}
            className={form?.verb === f.verb ? 'btn on' : 'btn'}
            onClick={() => {
              setForm(f)
              setPick(f.pick?.[f.verb === 'rerun' ? Math.max(0, f.pick.indexOf(d.step.split('+')[0])) : 0] ?? '')
            }}
          >
            {f.label}
          </button>
        ))}
        {d.status === 'running' && (
          <button className="btn danger" onClick={() => confirm(`Stop ${d.change}?`) && act(`${base}/stop`)}>
            Stop
          </button>
        )}
      </div>
      {form && (
        <div className="form">
          {form.pick && (
            <select value={pick} onChange={(e) => setPick(e.target.value)}>
              {form.pick.map((p) => (
                <option key={p}>{p}</option>
              ))}
            </select>
          )}
          <textarea
            autoFocus
            rows={3}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={form.field === 'note' ? 'Note for the next agent step (optional)' : form.field === 'answer' ? 'Answer for the agent (optional)' : 'Why this counts as a pass'}
          />
          <div className="buttons">
            <button className="btn primary" onClick={submit} disabled={form.field === 'why' && !text.trim()}>
              {form.label}
            </button>
            <button className="btn" onClick={() => setForm(null)}>
              Cancel
            </button>
          </div>
        </div>
      )}
    </div>
  )
}

function StartForm({ act, onClose }: { act: Act; onClose: () => void }) {
  const [tickets, setTickets] = useState<string[]>([])
  const [ticket, setTicket] = useState('')
  const [repos, setRepos] = useState('')
  useEffect(() => {
    getJSON<string[]>('/api/tickets').then((ts) => {
      setTickets(ts)
      setTicket(ts[0] ?? '')
    })
  }, [])
  const submit = async () => {
    const rs = repos.split(',').map((r) => r.trim()).filter(Boolean)
    if (await act('/api/start', { ticket, repos: rs })) onClose()
  }
  return (
    <div className="modal" onClick={onClose}>
      <div className="dialog" onClick={(e) => e.stopPropagation()}>
        <Section title="Start a ticket" cls="c" />
        {tickets.length === 0 ? (
          <p className="d">No new ticket. Write tickets/T-n.md in the store, or use factory explore.</p>
        ) : (
          <>
            <select value={ticket} onChange={(e) => setTicket(e.target.value)}>
              {tickets.map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
            <input value={repos} onChange={(e) => setRepos(e.target.value)} placeholder="repos, comma-separated (empty: the ticket's Repos: line)" />
          </>
        )}
        <div className="buttons">
          <button className="btn primary" onClick={submit} disabled={!ticket}>
            Start
          </button>
          <button className="btn" onClick={onClose}>
            Cancel
          </button>
        </div>
      </div>
    </div>
  )
}
