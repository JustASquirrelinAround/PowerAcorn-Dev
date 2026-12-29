import OutageTiming, { outageTiming } from './OutageTiming'
import HistoryToolbar from './HistoryToolbar'
import type { Journal } from './History'
import { Button } from '@radix-ui/themes'
import { Choice, Option } from './Fields'
import { useMemo, useState } from 'react'
import { csvURL } from './csv'
import type { PowerEvent } from './powerEvents'
import RecordTable from './RecordTable'
import { displayName, type UPSNames } from './telemetry'

import { Timestamp } from './DateTime'
const columns = ['UPS', 'NUT identifier', 'Battery power observed (UTC)', 'Utility power observed (UTC)',
  'Observed duration (seconds)', 'Minimum observed charge (%)', 'Minimum observed runtime (seconds)', 'Reading gap']
const pageSize = 10

function reportRows(events: PowerEvent[], device: string) {
  const starts: PowerEvent[] = []
  const latest = new Map<string, PowerEvent>()
  for (const event of events) {
    if (!event.device || !event.outage?.id || (device && event.device !== device)) continue
    if (event.kind === 'on_battery') starts.push(event)
    const id = event.outage.id
    if (event.id > (latest.get(id)?.id ?? 0)) latest.set(id, event)
  }
  return starts.sort((a, b) => b.id - a.id).map(start => {
    const last = latest.get(start.outage!.id)!
    const restored = last.kind === 'utility_restored' ? last.at : undefined
    const { interrupted = false, minCharge, minRuntimeSeconds } = last.outage!
    const seconds = restored && !interrupted ? Math.floor((Date.parse(restored) - Date.parse(start.at)) / 1_000) : undefined
    return { key: start.id, timing: outageTiming(events, start), device: start.device!, started: start.at, restored, seconds, interrupted, minCharge, minRuntimeSeconds }
  })
}

function duration(seconds: number) {
  if (seconds < 60) return `${seconds} s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return seconds % 60 ? `${minutes} min ${seconds % 60} s` : `${minutes} min`
  const hours = Math.floor(minutes / 60)
  return minutes % 60 ? `${hours} h ${minutes % 60} min` : `${hours} h`
}

function OutageChart({ reports }: { reports: ReturnType<typeof reportRows> }) {
  const [runtime, setRuntime] = useState(false)
  const data = reports.filter(row => row.seconds != null && row.seconds >= 0)
    .map(row => ({ ...row, value: runtime ? row.minRuntimeSeconds : row.minCharge }))
    .filter(row => row.value != null).slice(0, 8)
  const max = runtime ? Math.max(1, ...data.map(row => row.value!)) : 100
  return <div className="outage-chart">
    <label htmlFor="outage-metric">Compare completed outages</label>
    <Choice id="outage-metric" value={runtime ? 'runtime' : 'charge'} onValueChange={value => setRuntime(value === 'runtime')}>
      <Option value="charge">Minimum charge</Option>
      <Option value="runtime">Minimum runtime</Option>
    </Choice>
    {data.length ? <ul>{data.map(row => <li key={row.key}>
      <Timestamp value={row.started} />
      <svg aria-hidden="true" viewBox="0 0 100 8" preserveAspectRatio="none">
        <rect width="100" height="8" fill="var(--select)" />
        <rect width={100 * row.value! / max} height="8" fill="var(--accent)" />
      </svg>
      <strong>{runtime ? duration(row.value!) : `${row.value}%`}</strong>
    </li>)}</ul> : <p>No complete readings for this metric.</p>}
    <p>Shows up to eight outages with continuous readings. Load and outage length affect the minimums.</p>
  </div>
}

export default function OutageReports({ journal }: { journal: Journal }) {
  const { events, names, source, loading, refresh, filter, feedback, error } = journal
  const [limit, setLimit] = useState(pageSize)
  const reports = useMemo(() => reportRows(events, source), [events, source])
  const [selected, setSelected] = useState<number>()
  const detail = reports.find(report => report.key === selected)
  const href = useMemo(() => csvURL([columns, ...reports.map(report => [
    displayName(report.device, names), report.device, report.started, report.restored ?? '',
    report.seconds?.toString() ?? '', report.minCharge?.toString() ?? '', report.minRuntimeSeconds?.toString() ?? '',
    report.interrupted ? 'Yes' : '',
  ])]), [reports, names])
  return <>
    <HistoryToolbar file="poweracorn-outages.csv" href={reports.length ? href : undefined} loading={loading} refresh={refresh}>
      {filter}
    </HistoryToolbar>
    {feedback}
    {reports.length ? <>
      <h2 id="outage-report-title" className="visually-hidden">Outage reports</h2>
      <RecordTable heading="outage-report-title"
        columns={['UPS', 'On battery', 'Power restored', 'Duration', 'Battery minimums']}
        rows={reports.slice(0, limit).map(report => ({
          id: String(report.key),
          cells: [
            <>{displayName(report.device, names)}
              {report.timing.attempts.length > 0 && <div><Button variant="outline" size="1" className="secondary-action timing-action"
                onClick={() => setSelected(report.key)}>Shutdown timing</Button></div>}</>,
            <Timestamp value={report.started} />,
            report.restored ? <Timestamp value={report.restored} /> : 'No restoration recorded',
            report.interrupted ? 'Reading gap' : report.seconds == null ? 'Unavailable' : duration(report.seconds),
            report.minCharge == null && report.minRuntimeSeconds == null ? 'Unavailable' :
              <>{report.minCharge != null && <div>{report.minCharge}% charge</div>}
                {report.minRuntimeSeconds != null && <div>{duration(report.minRuntimeSeconds)} runtime</div>}</>,
          ],
        }))} />
      {detail && <OutageTiming name={displayName(detail.device, names)} started={detail.started} timing={detail.timing}
        close={() => setSelected(undefined)} />}
      {reports.length > limit && <div className="outage-actions">
        <Button variant="ghost" type="button" className="text-action" onClick={() => setLimit(value => value + pageSize)}>Show older outages</Button>
      </div>}
      {source && <OutageChart reports={reports} />}
      <footer className="history-note">
        {!source && <span>Choose a UPS to compare battery levels across outages.</span>}
        {reports.some(row => row.interrupted) && <span>Missing readings leave the outage duration unknown. Power may have returned before the first reading shown.</span>}
        {reports.some(row => !row.restored) && <span>Without a recorded return to utility power, minimums reflect the last saved event.</span>}
        <span>Times are local. CSV includes all matching outages in UTC.</span>
      </footer>
    </> : !loading && !error && <p className="history-message" role="status">
      {source ? 'No outages recorded for this UPS.' : 'No outages recorded yet. Outages appear when a UPS switches to battery power.'}
    </p>}
  </>
}
