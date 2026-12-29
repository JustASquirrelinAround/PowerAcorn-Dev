import { thresholdLabel } from './ShutdownMarkers'
import { Button, Spinner, Table } from '@radix-ui/themes'
import { Choice, Option } from './Fields'
import ReadingTrends, { useReadingFilters } from './ReadingTrends'
import WorkspaceTabs from './WorkspaceTabs'
import HistoryToolbar from './HistoryToolbar'
import { memo, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { csvURL } from './csv'
import OutageReports from './OutageReports'
import { eventNames, resultText, type PowerEvent } from './powerEvents'
import { displayName, type UPSNames } from './telemetry'

import { Timestamp } from './DateTime'
const columns = ['Time (UTC)', 'UPS', 'NUT identifier', 'Event', 'Battery charge (%)', 'Runtime (seconds)', 'Last verified before reading gap (UTC)', 'Device', 'Details']
export type Journal = {
  events: PowerEvent[]; names: UPSNames; source: string; loading: boolean; error: boolean
  refresh: () => void; filter: React.ReactNode; feedback: React.ReactNode
}

const tabs = ['Events', 'Outages', 'Readings', 'Shutdowns']
const pageSize = 50
const compactLayout = window.matchMedia('(max-width: 46rem)')

function subscribeToLayout(callback: () => void) {
  compactLayout.addEventListener('change', callback)
  return () => compactLayout.removeEventListener('change', callback)
}

function duration(seconds: number, precise = false): string {
  if (seconds < 60) return `${seconds} s`
  return `${Math.floor(seconds / 60)} min` + (precise && seconds % 60 ? ` ${seconds % 60} s` : '')
}

export default memo(function History({ names, section, select }: {
  names: UPSNames; section: string; select: (tab: string) => void
}) {
  const tab = section === 'History' ? 'Events' : section
  const readings = tab === 'Readings'
  const outages = tab === 'Outages'
  const readingFilters = useReadingFilters()
  const [events, setEvents] = useState<PowerEvent[]>([])
  const [deviceFilter, setDeviceFilter] = useState('')
  const [eventFilter, setEventFilter] = useState('')
  const [loading, setLoading] = useState(true)
  const [refresh, setRefresh] = useState(0)
  const [error, setError] = useState(false)
  const [page, setPage] = useState(0)

  useEffect(() => {
    if (readings) return
    const request = new AbortController()
    let next: ReturnType<typeof setTimeout>
    async function load() {
      try {
        const response = await fetch('/api/v1/history', { signal: request.signal })
        if (!response.ok) throw new Error('History unavailable')
        const saved: PowerEvent[] = await response.json()
        if (!request.signal.aborted) { setEvents(saved); setError(false) }
      } catch {
        if (!request.signal.aborted) setError(true)
      } finally {
        if (!request.signal.aborted) {
          setLoading(false)
          next = setTimeout(() => void load(), 15_000)
        }
      }
    }
    void load()
    return () => { request.abort(); clearTimeout(next) }
  }, [refresh, readings])

  // NUT connection events have no device and cannot form an outage.
  const source = (outages || tab === 'Shutdowns') && deviceFilter === '@nut' ? '' : deviceFilter
  const devices = new Set(events.flatMap(event => event.device ? [event.device] : []))
  if (source && source !== '@nut') devices.add(source)
  const filter = <label>{tab === 'Events' ? 'Source' : 'UPS'}
    <Choice value={source || '@all'} onValueChange={value => {
      setDeviceFilter(value === '@all' ? '' : value)
      setPage(0)
    }}>
      <Option value="@all">{tab === 'Events' ? 'All sources' : 'All UPS devices'}</Option>
      {!outages && tab !== 'Shutdowns' && <Option value="@nut">Local NUT server</Option>}
      {[...devices].sort().map(id => <Option value={id} key={id}>{displayName(id, names)}{displayName(id, names) !== id ? ` (${id})` : ''}</Option>)}
    </Choice>
  </label>
  function reload() {
    setLoading(true)
    setRefresh(previous => previous + 1)
  }
  const feedback = <>
    {error && <p className="history-message feedback-error" role="alert">{events.length ?
      'Could not refresh history. Showing the last results loaded. PowerAcorn will try again automatically.' :
      'Could not load power events. Select Refresh to retry now, or wait for the next automatic refresh.'}</p>}
    {loading && <p className="history-message" role="status"><Spinner aria-hidden="true" />Loading history…</p>}
  </>

  const journal: Journal = { events, names, source, filter, refresh: reload, loading, feedback, error }
  return <WorkspaceTabs title="History" tabs={tabs} section={tab} select={value => select(value === 'Events' ? 'History' : value)}>
    <div className="detail management history-panel">
      {readings ? <ReadingTrends names={names} filters={readingFilters} /> : outages ?
        <OutageReports journal={journal} /> : tab === 'Shutdowns' ? <ShutdownHistory journal={journal} /> :
        <EventList journal={journal} eventFilter={eventFilter} page={page} setPage={setPage}
          setEventFilter={value => { setEventFilter(value); setPage(0) }} />}
    </div>
  </WorkspaceTabs>
})

function EventList({ journal, eventFilter, setEventFilter, page, setPage }: {
  journal: Journal; eventFilter: string; setEventFilter: (value: string) => void
  page: number; setPage: (page: number) => void
}) {
  const { events, names, source: deviceFilter, filter, refresh, loading, feedback, error } = journal
  const compact = useSyncExternalStore(subscribeToLayout, () => compactLayout.matches)
  const rows = useMemo(() => events.filter(event =>
    (!eventFilter || event.kind === eventFilter) &&
    (!deviceFilter || (deviceFilter === '@nut' ? !event.device : event.device === deviceFilter)),
  ), [events, eventFilter, deviceFilter])
  const lastPage = Math.max(0, Math.ceil(rows.length / pageSize) - 1)
  const currentPage = Math.min(page, lastPage)
  const start = currentPage * pageSize
  const visible = rows.slice(start, start + pageSize)
  const href = useMemo(() => csvURL([columns, ...rows.map(event => [
    event.at, upsLabel(event, names), event.device ?? '', eventNames[event.kind],
    event.charge?.toString() ?? '', event.runtimeSeconds?.toString() ?? '', event.beforeGap ?? '', event.target ?? '', resultText(event.detail ?? ''),
  ])]), [rows, names])

  return <>
    <HistoryToolbar file="poweracorn-history.csv" href={rows.length ? href : undefined} loading={loading} refresh={refresh}>
      {filter}
      <label>Event type
        <Choice value={eventFilter || '@all'} onValueChange={value => setEventFilter(value === '@all' ? '' : value)}>
          <Option value="@all">All events</Option>
          {Object.entries(eventNames).map(([kind, name]) => <Option key={kind} value={kind}>{name}</Option>)}
        </Choice>
      </label>
    </HistoryToolbar>
    {feedback}
    {!loading && !error && rows.length === 0 && <p className="history-message" role="status">
      {events.length ? 'No events match these filters. Choose All sources or All events to broaden the results.' :
        'No power events recorded yet.'}
    </p>}
    {lastPage > 0 && <div className="history-pagination" aria-label="History pages" role="group">
      <p role="status">{start + 1}–{start + visible.length} of {rows.length} events</p>
      <Button type="button" className="action" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>Previous page</Button>
      <Button type="button" className="action" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>Next page</Button>
    </div>}
    {rows.length > 0 && (compact ? (
      <ol className="history-compact" aria-label="Power event results">
        {visible.map(event => <li key={event.id}>
          <strong>{eventNames[event.kind]}</strong>
          <p>{upsLabel(event, names)}</p>
          <Timestamp value={event.at} />
          <ReadingGap event={event} />
          {(event.charge != null || event.runtimeSeconds != null) && <dl>
            {event.charge != null && <div><dt>Battery charge</dt><dd>{event.charge}%</dd></div>}
            {event.runtimeSeconds != null && <div><dt>Runtime</dt><dd>{duration(event.runtimeSeconds)}</dd></div>}
          </dl>}
        </li>)}
      </ol>
    ) : (
      <div className="table-scroll history-wide" tabIndex={0} role="region" aria-label="Power event results">
      <table aria-label="Power events">
        <Table.Header><Table.Row><Table.ColumnHeaderCell>Time</Table.ColumnHeaderCell><Table.ColumnHeaderCell>UPS</Table.ColumnHeaderCell><Table.ColumnHeaderCell>Event</Table.ColumnHeaderCell><Table.ColumnHeaderCell>Battery charge</Table.ColumnHeaderCell><Table.ColumnHeaderCell>Runtime</Table.ColumnHeaderCell></Table.Row></Table.Header>
        <Table.Body>{visible.map(event => <Table.Row key={event.id}>
          <Table.Cell><Timestamp value={event.at} /></Table.Cell>
          <Table.RowHeaderCell>{upsLabel(event, names)}</Table.RowHeaderCell><Table.Cell>{eventNames[event.kind]}<ReadingGap event={event} /></Table.Cell>
          <Table.Cell>{event.charge == null ? '—' : `${event.charge}%`}</Table.Cell>
          <Table.Cell>{event.runtimeSeconds == null ? '—' : duration(event.runtimeSeconds)}</Table.Cell>
        </Table.Row>)}</Table.Body>
      </table>
      </div>
    ))}
    <footer className="history-note">
      <span>Up to 512 events from the past 30 days. Updates every 15 seconds.</span>
      {rows.length > 0 && <span>Times are local. CSV includes all matching events in UTC.</span>}
    </footer>
  </>
}

function ShutdownHistory({ journal }: { journal: Journal }) {
  const { events, names, filter, source, loading, refresh, feedback, error } = journal
  const [target, setTarget] = useState('')
  const attempts = events.filter(e => e.kind.startsWith("shutdown_"))
  const devices = [...new Set(attempts.flatMap(e => e.target ? [e.target] : []))].sort()
  const rows = attempts.filter(e => e.target && (!target || e.target === target) && (!source || e.device === source))
  const href = csvURL([['Time (UTC)', 'Device', 'UPS', 'Command', 'Result', 'Details', 'Trigger', 'First observed (UTC)', 'Dispatch attempt (UTC)', 'Charge at trigger (%)', 'Runtime at trigger (seconds)'], ...rows.map(e =>
    [e.at, e.target!, upsLabel(e, names), e.command ?? '', eventNames[e.kind], resultText(e.detail ?? ''),
      e.timing ? thresholdLabel(e.timing) : '', e.timing?.observed ?? '', e.timing?.dispatch ?? '',
      String(e.timing?.charge ?? ''), String(e.timing?.runtimeSeconds ?? '')])])
  return <>
    <HistoryToolbar file="poweracorn-shutdowns.csv" href={rows.length ? href : undefined} loading={loading} refresh={refresh}>
      {filter}
      <label>Device<Choice value={target ? 'device-' + target : '@all'} onValueChange={v => setTarget(v === '@all' ? '' : v.slice(7))}>
        <Option value="@all">All devices</Option>
        {devices.map(name => <Option key={name} value={'device-' + name}>{name}</Option>)}
      </Choice></label>
    </HistoryToolbar>
    {feedback}
    {!loading && !error && !rows.length && <p className="history-message">No shutdown attempts recorded for this selection.</p>}
    {!!rows.length && <ol className="shutdown-log">
      {rows.map(e => <li key={e.id}>
        <div><strong>{e.target}</strong> · {upsLabel(e, names)}<br /><Timestamp value={e.at} /></div>
        <div><strong className={e.kind === 'shutdown_completed' ? 'success' : 'caution'}>{e.kind === 'shutdown_failed' ? eventNames[e.kind] : resultText(e.detail || eventNames[e.kind])}</strong>
          {e.kind === 'shutdown_failed' && <p>{e.detail}</p>}
          {e.timing && <p className="history-gap">
            Trigger met at <Timestamp value={e.timing.observed} kind="clock" /> ({thresholdLabel(e.timing)})
            {(e.timing.charge != null || e.timing.runtimeSeconds != null) && <><br />UPS reported {[
              e.timing.charge != null && e.timing.charge + '% charge',
              e.timing.runtimeSeconds != null && duration(e.timing.runtimeSeconds, true) + ' remaining',
            ].filter(Boolean).join(' and ')}</>}
            {e.timing.dispatch && <><br />Send attempt at <Timestamp value={e.timing.dispatch} kind="clock" /></>}
          </p>}
          <code>{e.command}</code>
        </div>
      </li>)}
    </ol>}
    <footer className="history-note">An accepted command means the device reported success. Check the device to confirm it powered off.</footer>
  </>
}

function upsLabel(event: PowerEvent, names: UPSNames) {
  return event.device ? displayName(event.device, names) : 'Local NUT server'
}

function ReadingGap({ event }: { event: PowerEvent }) {
  if (event.target) return <small className="history-gap">{event.target}</small>
  if (event.kind === 'battery_review' && event.detail) return <small className="history-gap"><Timestamp value={event.detail} kind="calendar" /></small>
  if (event.detail) return <small className="history-gap">{resultText(event.detail)}</small>
  return event.beforeGap && <small className="history-gap">
    Detected after a reading gap. Last verified <Timestamp value={event.beforeGap} />.
  </small>
}
