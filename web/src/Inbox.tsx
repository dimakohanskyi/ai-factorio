// What waits on the PRs of a change: choose items, then fix, reply or ignore.
import { useState } from 'react'
import type { Detail, Item } from './api'
import { changePath, num, usd, type Actions } from './ui'

const title = (i: Item) =>
  i.kind === 'check' ? `Red check: ${i.author}`
    : i.kind === 'conflict' ? 'Merge conflict'
    : `@${i.author}${i.kind === 'line' ? ` on ${i.path}:${i.line}` : i.kind === 'review' ? ', review' : ''}`
const SUGGEST: Record<string, string> = { fix: 'Suggested: fix', reply: 'Suggested: reply', ignore: 'Suggested: ignore', you: 'Only you can do this' }

export function Inbox({ d, actions }: { d: Detail; actions: Actions }) {
  const [chosen, setChosen] = useState<Record<string, boolean>>({})
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [note, setNote] = useState('')
  const items = d.items ?? []
  if (!items.length) return null

  // until you touch a box, the items that triage wants fixed are chosen
  const on = (i: Item) => chosen[i.id] ?? i.suggest === 'fix'
  const ids = items.filter(on).map((i) => i.id)
  const sig = `${d.status}|${d.updated}|${items.map((i) => i.id).join()}`
  const off = actions.off(d.change, sig)
  const send = (verb: string, body: object) => actions.run(d.change, sig, `${changePath(d.change)}/${verb}`, body)
  const canFix = (d.status !== 'running' || !!d.gone) && d.size !== 'review' && ids.length > 0

  return (
    <div className="in inbox">
      <h3>
        On the PR: {items.length} {items.length > 1 ? 'items wait' : 'item waits'} for you
      </h3>
      <ul>
        {items.map((i) => (
          <li key={i.id}>
            <label>
              <input type="checkbox" checked={on(i)} onChange={(e) => setChosen((c) => ({ ...c, [i.id]: e.target.checked }))} />
              <b>{title(i)}</b>
              {d.repos.length > 1 && <span className="dim">{i.repo}</span>}
              {i.url?.startsWith('https://') && (
                <a href={i.url} target="_blank" rel="noreferrer">
                  Open
                </a>
              )}
            </label>
            <p className="text">{i.body}</p>
            {i.suggest && (
              <p className="dim">
                {SUGGEST[i.suggest]}. {i.why}
              </p>
            )}
            {i.kind !== 'check' && i.kind !== 'conflict' && (
              <div className="reply">
                <textarea
                  rows={2}
                  value={drafts[i.id] ?? i.draft ?? ''}
                  onChange={(e) => setDrafts((x) => ({ ...x, [i.id]: e.target.value }))}
                  aria-label={`Reply to ${title(i)}`}
                  placeholder="Your reply"
                />
                <button
                  className="b"
                  disabled={off || !(drafts[i.id] ?? i.draft ?? '').trim()}
                  title="Posts on GitHub under your name"
                  onClick={() => send('reply', { items: [i.id], text: drafts[i.id] ?? i.draft })}
                >
                  Send reply
                </button>
              </div>
            )}
          </li>
        ))}
      </ul>
      <textarea rows={2} value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note for the builder" placeholder="Note for the builder (optional)" />
      <div className="row">
        <button className="b go" disabled={off || !canFix} onClick={() => send('fix', { items: ids, note })}>
          Fix chosen ({ids.length})
        </button>
        {d.size === 'large' && (
          <button className="b" disabled={off || !canFix} title="Start again from the plan" onClick={() => send('fix', { items: ids, note, from: 'propose' })}>
            Plan again
          </button>
        )}
        <button className="b" disabled={off || !ids.length} onClick={() => send('ignore', { items: ids })}>
          Ignore chosen
        </button>
      </div>
      {d.status === 'running' && !d.gone && <p className="dim">A step runs now. You can fix when the change stops.</p>}
      {(d.inbox_usd > 0 || d.inbox_credits > 0) && (
        <p className="dim">
          Sorting these cost {d.inbox_usd > 0 ? usd(d.inbox_usd) : `${num(d.inbox_credits)} credits`}.
        </p>
      )}
    </div>
  )
}
