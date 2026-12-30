// Types mirror internal/web (summary, detail, step) and run.State / run.Event.

export type Event = { ts: string; step: string; repo: string; round: number; event: string; detail: string }

export type Summary = {
  change: string
  ticket: string
  repos: string[]
  status: 'running' | 'waiting' | 'stopped' | 'done'
  waiting?: string
  reason?: string
  size?: string
  cursor: number
  runs: Record<string, number>
  pr: Record<string, number>
  cost_usd: number
  credits: number
  updated: string
  gone?: boolean
  step: string
  marks: string[]
  prs: string[]
  last: Event[] | null
  title: string
  queued?: boolean // waits for a QA slot
  laps: number
  since: string // when it began to wait or run in this step
  inbox?: number // PR items that wait for you
}

// One thing on a PR (internal/inbox).
export type Item = {
  id: string; repo: string; pr: number; kind: 'line' | 'comment' | 'review' | 'check' | 'conflict'; author?: string
  path?: string; line?: number; body: string; url?: string; suggest?: 'fix' | 'reply' | 'ignore' | 'you'; why?: string; draft?: string
}

export type Step = {
  id: string
  unit: number
  kind: string
  repos?: string[]
  state: 'pass' | 'fail' | 'running' | 'pending' | 'you'
  round: number
  note?: string
  detail?: string
}

export type Run = {
  step: string
  repo: string
  round: number // the round of this step, as in <step>[--<repo>]-r<n>
  lap: number // 1 + number of back_to events before this run started
  state: 'pass' | 'fail' | 'running' | 'accepted' | 'stopped'
  verdict: string
  summary: string
  feedback: string
  start: string // ISO time
  end?: string // ISO time
  cost_usd: number // 0 when not known
  credits: number // 0 when not known
  queued?: boolean // waits for a QA slot
}

export type TicketDoc = { id: string; title: string; goal: string; criteria: string[] }

// On Detail, runs is the history (Run[]), not Summary's <step>--<repo> -> last round map.
export type Detail = Omit<Summary, 'runs'> & { steps: Step[]; events: Event[] | null; runs: Run[]; doc: TicketDoc; items: Item[]; inbox_usd: number; inbox_credits: number }

export type CostRow = { step: string; cost_usd: number; credits: number; rework_usd: number; rework_credits: number }
export type Costs = { today: CostRow[]; all: CostRow[] } // GET /api/costs
// GET /api/runs: the recorded agent runs of all projects, newest first; project is the one of this store.
export type RunRow = {
  at: string; project: string; change: string; step: string; repo: string; round: number; agent: string; model: string; mode: string
  verdict: string; usd: number; credits: number; seconds: number; input: number; output: number; cache_read: number; cache_write: number; exit: number
}
export type Runs = { project: string; runs: RunRow[] }
export type Lab = { busy: boolean; skills: string[]; reports: { skill: string; file: string; date: string }[] } // GET /api/lab
// GET /api/changes/{name}/log/{step}?repo=&round=   round is optional

// The link that `factory web` prints has the token (?token=). The login changes it into a cookie, which every
// request sends by itself. Actions also send the token; the server gives it to a logged-in page.
const url = new URL(location.href)
const linkToken = url.searchParams.get('token') ?? ''
if (linkToken) {
  url.searchParams.delete('token')
  history.replaceState(null, '', url)
}

export type Session = { token: string; terminal: boolean } // GET /api/session
export const LOGGED_OUT = 'factory-logged-out'
let token = ''

/** Logs in with a typed token, or the one of the link. Null: the page must ask for the token. */
export async function openSession(typed?: string): Promise<Session | null> {
  const t = typed ?? linkToken
  if (t) {
    const r = await fetch('/api/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token: t }) })
    if (!r.ok && typed !== undefined) await ok(r) // an old link is no error when the cookie is still good
  }
  const r = await fetch('/api/session')
  if (r.status === 401) return null
  const s: Session = await (await ok(r)).json()
  token = s.token
  return s
}

async function ok(r: Response) {
  if (!r.ok) throw new Error((await r.text()).trim() || r.statusText)
  return r
}

async function get(path: string) {
  const r = await fetch(path)
  if (r.status === 401) dispatchEvent(new Event(LOGGED_OUT))
  return ok(r)
}

export const getJSON = async <T>(path: string): Promise<T> => (await get(path)).json()
export const getText = async (path: string) => (await get(path)).text()

export async function post(path: string, body: object = {}) {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Factory-Token': token },
    body: JSON.stringify(body),
  })
  return (await ok(r)).json() as Promise<{ started: string; log: string }>
}

export const enc = encodeURIComponent
