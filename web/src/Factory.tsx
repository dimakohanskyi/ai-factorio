// The first page: the map, the dock on it and the windows.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { getJSON, type Lab, type Summary } from './api'
import { createMap, type Pick, type Station } from './map'
import { Ticket, type TicketTab } from './Ticket'
import { RunsWindow } from './RunTable'
import { LabWindow, StartWindow, StationWindow, TerminalWindow } from './Windows'
import { Card, STATIONS, bySince, needsYou, sizeColor, stateText, stepName, useActions, type Actions } from './ui'
import { boxOf, sentBack, ticketBox } from './where'
import './style.css'

type Win = { change: string } | { station: Station } | { cost: true } | { terminal: true } | { start: true; ticket?: string }
type Tab = 'need' | 'work' | 'done'

export default function Factory({ terminal }: { terminal: boolean }) {
  const [changes, setChanges] = useState<Summary[] | null>(null)
  const [tickets, setTickets] = useState<string[]>([])
  const [lab, setLab] = useState<Lab | null>(null)
  const [store, setStore] = useState('')
  const [offline, setOffline] = useState(false)
  const [tick, setTick] = useState(0) // bumps when the open window may have new data
  const [win, setWin] = useState<Win | null>(null)
  const [typing, setTyping] = useState(false)
  const [ticketTab, setTicketTab] = useState<TicketTab>('summary') // stays on the way to another ticket
  const actions = useActions()

  const winRef = useRef(win)
  winRef.current = win

  const load = useCallback(() => {
    getJSON<Summary[]>('/api/changes').then(setChanges).catch(() => setOffline(true))
    getJSON<string[]>('/api/tickets').then(setTickets).catch(() => {})
    getJSON<Lab>('/api/lab').then(setLab).catch(() => {})
  }, [])

  useEffect(() => {
    load()
    getJSON<{ name: string }>('/api/store').then((s) => setStore(s.name)).catch(() => {})
    const es = new EventSource('/api/stream')
    es.addEventListener('changed', (e) => {
      load()
      const w = winRef.current
      if (w && (!('change' in w) || w.change === (e as MessageEvent).data)) setTick((t) => t + 1)
    })
    es.onerror = () => setOffline(true)
    es.onopen = () => {
      setOffline(false)
      load()
      setTick((t) => t + 1)
    }
    // a new ticket file and a dead runner send no event; ages grow
    const timer = setInterval(load, 15_000)
    return () => {
      es.close()
      clearInterval(timer)
    }
  }, [load])

  // ── map ──
  const holder = useRef<HTMLDivElement>(null)
  const map = useRef<ReturnType<typeof createMap> | null>(null)
  const [mapError, setMapError] = useState('')
  const [tip, setTip] = useState<{ id: string; x: number; y: number } | null>(null)

  const onPick = useRef((_: Pick) => {})
  onPick.current = (p) => {
    setTip(null)
    // the control room has no station window: it opens the factory data
    if ('station' in p) setWin(p.station === 'control' ? { cost: true } : { station: p.station })
    else if (changes?.some((c) => c.change === p.box)) setWin({ change: p.box })
    else if (tickets.includes(p.box)) setWin({ start: true, ticket: p.box })
  }

  useEffect(() => {
    try {
      map.current = createMap(holder.current!, {
        onPick: (p) => onPick.current(p),
        onHover: (id, x, y) => setTip(id ? { id, x, y } : null),
      })
      setMapError('')
    } catch (e) {
      setMapError((e as Error).message)
    }
    return () => {
      map.current?.destroy()
      map.current = null
    }
  }, [])

  // the map shows the first boxes of a place and counts the rest: the longest wait comes first
  const boxes = useMemo(() => changes && [...[...changes].sort(bySince).map(boxOf), ...tickets.map(ticketBox)], [changes, tickets])
  useEffect(() => {
    if (boxes) map.current?.update(boxes)
  }, [boxes])

  useEffect(() => map.current?.setLab(!!lab?.busy), [lab])

  const statuses = useRef<Map<string, string> | null>(null) // null until the first load
  useEffect(() => {
    if (!changes) return
    const old = statuses.current
    statuses.current = new Map(changes.map((c) => [c.change, c.status]))
    if (old && changes.some((c) => c.status === 'done' && old.has(c.change) && old.get(c.change) !== 'done')) map.current?.launch()
  }, [changes])

  useEffect(() => map.current?.setActive(!win && !typing), [win, typing])

  // ── the dock and its ticket lists ──
  const list = changes ?? []
  const need = list.filter(needsYou).sort(bySince)
  const work = list.filter((c) => c.status === 'running')
  const done = list.filter((c) => c.status === 'done').sort((a, b) => b.updated.localeCompare(a.updated))
  const [tab, setTab] = useState<Tab | null>(null) // the open list
  const [search, setSearch] = useState('')
  const q = tab === 'done' ? search.trim().toLowerCase() : ''
  const tabs: [Tab, string, Summary[], string][] = [
    ['need', 'Needs you', need, 'Nothing waits for you.'],
    ['work', 'In work', work, 'No ticket is in work.'],
    ['done', 'Merged', done, 'Nothing is merged yet.'],
  ]
  const [, listName, shown, empty] = tabs.find(([k]) => k === tab) ?? tabs[0]
  const cards = q ? shown.filter((c) => `${c.ticket} ${c.title} ${c.change}`.toLowerCase().includes(q)) : shown

  const dock = useRef<HTMLElement>(null)
  const closeList = useCallback(() => {
    setTab(null)
    setTyping(false) // a removed search field sends no blur
  }, [])
  /** Closes the list and gives the focus back to its count, when the focus was in the dock. */
  const leaveList = useCallback(() => {
    if (dock.current?.contains(document.activeElement)) dock.current.querySelector<HTMLElement>('[aria-expanded="true"]')?.focus()
    closeList()
  }, [closeList])
  useEffect(() => {
    if (!tab) return
    const key = (e: KeyboardEvent) => e.key === 'Escape' && leaveList()
    const press = (e: PointerEvent) => !dock.current?.contains(e.target as Node) && closeList()
    addEventListener('keydown', key)
    addEventListener('pointerdown', press, true)
    return () => {
      removeEventListener('keydown', key)
      removeEventListener('pointerdown', press, true)
    }
  }, [tab, closeList, leaveList])
  // any window closes the list, also one that a key on the map opened
  useEffect(() => {
    if (win) closeList()
  }, [win, closeList])

  const tipChange = tip && list.find((c) => c.change === tip.id)
  const back = tipChange && sentBack(tipChange)
  const mapHeight = holder.current?.clientHeight ?? 0

  return (
    <div className="fx">
      <main>
        <h1 className="name">
          ai-factorio {store && <small>{store}</small>}
        </h1>
        <div className="notes">
          {offline && (
            <p className="banner bad" role="alert">
              No connection to the factory
            </p>
          )}
          {!win && <Flashed actions={actions} />}
        </div>

        <nav className="dock" ref={dock} aria-label="Tickets and tools">
          <div className="counts">
            {changes ? (
              tabs.map(([k, name, cs]) => (
                <button
                  key={k}
                  className={k === 'need' && cs.length ? 'has' : undefined}
                  aria-expanded={k === tab}
                  onClick={() => (k === tab ? closeList() : (setTyping(false), setTab(k)))}
                >
                  <b>{cs.length}</b> {name}
                </button>
              ))
            ) : (
              <span className="dim">Loading…</span>
            )}
          </div>
          {tab && (
            <div className="pop" role="group" aria-label={listName}>
              {tab === 'done' && done.length > 0 && (
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  onFocus={() => setTyping(true)}
                  onBlur={() => setTyping(false)}
                  aria-label="Search merged tickets"
                  placeholder="Search"
                />
              )}
              {cards.map((c) => (
                <Card
                  key={c.change}
                  c={c}
                  onClick={() => {
                    leaveList() // the window gives the focus back to the count
                    setWin({ change: c.change })
                  }}
                />
              ))}
              {!cards.length && <span className="dim">{q ? 'No match.' : empty}</span>}
            </div>
          )}
          <div className="tools">
            <button className="go" onClick={() => setWin({ start: true })}>
              Start ticket
            </button>
            <button onClick={() => setWin({ cost: true })}>Data</button>
            {terminal && <button onClick={() => setWin({ terminal: true })}>Terminal</button>}
          </div>
        </nav>

        <div className="map" ref={holder} />
        {mapError && (
          <p className="nomap">
            The 3D map cannot start: {mapError.replace(/\.$/, '')}. The lists and windows still work.
          </p>
        )}
        {tipChange && !win && (
          <div className="tip" style={{ left: `min(${tip.x + 16}px, 100% - 270px)`, ...(tip.y > mapHeight / 2 ? { bottom: mapHeight - tip.y + 12 } : { top: tip.y + 18 }) }}>
            <b>
              <i className="cr" style={{ background: sizeColor(tipChange.size) }} /> {tipChange.ticket}: {tipChange.title || tipChange.change}
            </b>
            <p>{stateText(tipChange)}. Click for all details.</p>
            {back && (
              <p className="back">
                Sent back{back.step && ` by ${stepName(back.step)}`}{back.why && `: ${back.why}`}
              </p>
            )}
          </div>
        )}
      </main>

      {win && (
        <Dialog win={win} changes={list} actions={actions} offline={offline} onClose={() => (setWin(null), setTicketTab('summary'))} onOpen={(change) => setWin({ change })}>
          {'change' in win ? (
            <Ticket key={win.change} name={win.change} tick={tick} actions={actions} tab={ticketTab} onTab={setTicketTab} />
          ) : 'station' in win && win.station === 'lab' ? (
            <LabWindow lab={lab} onTerminal={terminal ? () => setWin({ terminal: true }) : undefined} />
          ) : 'station' in win ? (
            <StationWindow
              key={win.station}
              station={win.station}
              changes={list}
              tickets={tickets}
              tick={tick}
              onOpen={(change) => setWin({ change })}
              onTicket={(ticket) => setWin({ start: true, ticket })}
            />
          ) : 'cost' in win ? (
            <RunsWindow tick={tick} changes={list} />
          ) : 'terminal' in win ? (
            <TerminalWindow />
          ) : (
            <StartWindow tickets={tickets} ticket={win.ticket} actions={actions} onDone={() => setWin(null)} />
          )}
        </Dialog>
      )}
    </div>
  )
}

function Flashed({ actions }: { actions: Actions }) {
  if (!actions.flash) return null
  return (
    <p className={actions.flash.bad ? 'banner bad' : 'banner'} role="status">
      {actions.flash.text}
    </p>
  )
}

/** A native modal dialog: the focus stays inside and Escape closes it. */
function Dialog(props: {
  win: Win
  changes: Summary[]
  actions: Actions
  offline: boolean
  onClose: () => void
  onOpen: (change: string) => void
  children: ReactNode
}) {
  const { win, onClose, onOpen } = props
  const ref = useRef<HTMLDialogElement>(null)
  // a layout effect: close() must run before the dialog leaves the page, or the focus is not given back
  useLayoutEffect(() => {
    const d = ref.current!
    d.showModal()
    return () => d.close()
  }, [])
  const key = JSON.stringify(win)
  useEffect(() => ref.current?.focus(), [key])

  const change = 'change' in win ? props.changes.find((c) => c.change === win.change) : undefined
  const open = props.changes.filter((c) => c.status !== 'done').sort((a, b) => a.ticket.localeCompare(b.ticket, undefined, { numeric: true }))
  const at = open.findIndex((c) => c.change === change?.change)
  const next = at >= 0 && open.length > 1 ? (step: number) => onOpen(open[(at + step + open.length) % open.length].change) : null

  const title =
    'change' in win ? (change ? change.title || change.change : win.change)
      : 'station' in win ? STATIONS[win.station].name
      : 'cost' in win ? 'Factory data'
      : 'terminal' in win ? 'Terminal'
      : 'Start ticket'

  return (
    <dialog
      ref={ref}
      className={'change' in win ? 'win tk' : 'cost' in win ? 'win' : 'terminal' in win ? 'win tm' : 'win s'}
      tabIndex={-1}
      aria-labelledby="win-title"
      // a press on the dialog itself, not on its content, is a press on the dark area around it
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
      onCancel={(e) => (e.preventDefault(), onClose())}
      onKeyDown={(e) => {
        if (!next || (e.target as Element).closest('textarea, input, select, pre, .scroll')) return
        if (e.key === 'ArrowRight') next(1)
        if (e.key === 'ArrowLeft') next(-1)
      }}
    >
      <div className="box">
        <div className="top">
          {change && <b className="cr" style={{ background: sizeColor(change.size) }} />}
          <h2 id="win-title">
            {title}
            {change && (
              <small>
                {change.ticket} <span className={needsYou(change) ? 'need' : undefined}>{stateText(change)}</span>
              </small>
            )}
          </h2>
          {next && (
            <>
              <button className="b" aria-label="Previous ticket" onClick={() => next(-1)}>
                ‹
              </button>
              <button className="b" aria-label="Next ticket" onClick={() => next(1)}>
                ›
              </button>
            </>
          )}
          <button className="b" aria-label="Close" onClick={onClose}>
            ×
          </button>
        </div>
        {props.offline && (
          <p className="banner bad" role="alert">
            No connection to the factory
          </p>
        )}
        <Flashed actions={props.actions} />
        <div className="body">{props.children}</div>
      </div>
    </dialog>
  )
}
