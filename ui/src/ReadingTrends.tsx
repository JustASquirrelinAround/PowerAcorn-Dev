import SampleRetention, { periodLabel, periods } from './SampleRetention'
import Confirmation from './Confirmation'
import HistoryToolbar from './HistoryToolbar'
import { Button, Spinner } from '@radix-ui/themes'
import { Choice, Option } from './Fields'
import { useDateTime } from './DateTime'
import { format } from './UPSReadings'
import { useEffect, useMemo, useState, type PointerEvent } from 'react'
import { jsonRequest } from './api'
import { csvURL } from './csv'
import { displayName, type UPSNames } from './telemetry'

const metrics = { charge: 'Battery charge (%)', runtimeSeconds: 'Runtime (seconds)', loadPercent: 'UPS load (%)', inputVolts: 'Input voltage (V)' }
type Metric = keyof typeof metrics
type Reading = { at: string; periodSeconds?: number } & Partial<Record<Metric, number>>
type Series = { retentionDays: number; days: number; devices: string[]; device: string; readings: Reading[] }

type Point = { x: number; y: number; at: number; text: string }

function SampleInspector({ points, label }: { points: Point[]; label: string }) {
  const { format: time } = useDateTime()
  const [active, setActive] = useState<number>()
  const last = points.length - 1
  const index = Math.min(active ?? last, last)
  const point = points[index]

  function inspect(event: PointerEvent<HTMLDivElement>) {
    const rect = event.currentTarget.getBoundingClientRect()
    const x = event.clientX - rect.left
    const y = event.clientY - rect.top
    // Measure in screen pixels so the hit area stays usable at any aspect ratio.
    let distance = event.pointerType === 'touch' ? 28 : 18
    let closest: number | undefined
    points.forEach((p, i) => {
      const delta = Math.hypot(x - rect.width * p.x / 100, y - rect.height * p.y / 100)
      if (delta < distance) {
        distance = delta
        closest = i
      }
    })
    setActive(closest)
  }

  return <div className="trend-inspector" role="slider" tabIndex={0} aria-label={'Inspect ' + label}
    aria-valuemin={1} aria-valuemax={points.length} aria-valuenow={index + 1}
    aria-valuetext={time(point.at) + ', ' + point.text}
    onFocus={event => { if (event.currentTarget.matches(':focus-visible')) setActive(last) }}
    onBlur={() => setActive(undefined)}
    onPointerDown={inspect}
    onPointerCancel={() => setActive(undefined)}
    onPointerMove={inspect}
    onPointerLeave={event => { if (event.pointerType !== 'touch') setActive(undefined) }}
    onKeyDown={event => {
      switch (event.key) {
        case 'ArrowLeft': case 'ArrowDown': setActive(Math.max(0, index - 1)); break
        case 'ArrowRight': case 'ArrowUp': setActive(Math.min(last, index + 1)); break
        case 'Home': setActive(0); break
        case 'End': setActive(last); break
        case 'Escape': setActive(undefined); break
        default: return
      }
      event.preventDefault()
    }}>
    {active !== undefined && <>
      <span className="trend-marker" style={{ left: point.x + '%', top: point.y + '%' }} />
      <span className="trend-tip" role="tooltip" style={{
        left: 'clamp(var(--half), ' + point.x + '%, 100% - var(--half))',
        ...(point.y < 50 ? { top: point.y + '%' } : { bottom: 100 - point.y + '%' }),
      }}>
        <strong>{point.text}</strong>
        <time dateTime={new Date(point.at).toISOString()}>{time(point.at)}</time>
      </span>
    </>}
  </div>
}

function Trend({ series, metric }: { series: Series; metric: Metric }) {
  const { format: time } = useDateTime()
  const values = series.readings.flatMap(r => r[metric] == null ? [] : [{ at: Date.parse(r.at), period: r.periodSeconds, value: r[metric] }])
  if (!values.length) return <p>No readings for this measurement in the selected period.</p>
  const interval = series.days > 1 ? 3_600_000 : 300_000
  const low = Math.min(...values.map(v => v.value))
  const high = Math.max(...values.map(v => v.value))
  const latest = values[values.length - 1]
  const label = metrics[metric]
  const valueLabel = (value: number) => format(value, metric === 'runtimeSeconds' ? 's' : metric === 'inputVolts' ? 'V' : '%')
  const duration = latest.at - values[0].at
  const points = values.map(({ at, value }) => ({
    at, text: valueLabel(value),
    x: duration === 0 ? 50 : (at - values[0].at) / duration * 100,
    y: low === high ? 50 : 92 - (value - low) / (high - low) * 84,
  }))
  function connected(i: number) {
    if (!i) return false
    const a = values[i - 1], b = values[i]
    const bucket = a.period && b.period ? Math.max(a.period, b.period) * 1000 : interval
    return Math.floor(b.at / bucket) - Math.floor(a.at / bucket) <= 1
  }
  const ticks = low === high ? [{ y: 50, text: valueLabel(low) }] : [
    { y: 8, text: valueLabel(high) }, { y: 92, text: valueLabel(low) },
  ]
  const middle = valueLabel((low + high) / 2)
  if (!ticks.some(t => t.text === middle)) ticks.push({ y: 50, text: middle })

  return <>
    <div className="trend-range"><strong>Last reading {valueLabel(latest.value)}</strong><span>Minimum {valueLabel(low)} · Maximum {valueLabel(high)}</span></div>
    <div className="trend-legend">
      <span>{label}</span>
      <span>Sample</span>
    </div>
    <div className="trend-chart">
      <div className="trend-axis" aria-hidden="true">
        {ticks.map(tick => <span key={tick.y} style={{ top: tick.y + '%' }}>{tick.text}</span>)}
      </div>
      <div className="trend-plot">
        <svg role="img" aria-label={label + ' · ' + values.length + (values.length === 1 ? ' sample' : ' samples') + '. Minimum ' + valueLabel(low) + ', maximum ' + valueLabel(high) + '.'} viewBox="0 0 100 100" preserveAspectRatio="none">
          {ticks.map(({ y }) => <line key={y} x1="0" x2="100" y1={y} y2={y} vectorEffect="non-scaling-stroke" stroke="var(--line)" />)}
          <path stroke="currentColor" strokeWidth="2" vectorEffect="non-scaling-stroke" fill="none" d={points.map(({ x, y }, i) =>
            (connected(i) ? 'L' : 'M') + x + ' ' + y).join(' ')} />
          <path stroke="currentColor" strokeWidth="6" strokeLinecap="round" vectorEffect="non-scaling-stroke"
            d={points.map(({ x, y }) => 'M' + x + ' ' + y + 'h0').join(' ')} />
        </svg>
        <SampleInspector key={metric} points={points} label={label} />
      </div>
    </div>
    <div className="trend-range trend-times">
      {(values.length === 1 ? [latest] : [values[0], latest]).map(({ at }) =>
        <time key={at} dateTime={new Date(at).toISOString()}>{time(at, 'date')} <span>{time(at, 'clock')}</span></time>)}
    </div>
    <p>Hover or tap a dot for the reading and time. Use the arrow keys to step through samples.</p>
  </>
}

export function useReadingFilters() {
  const [days, setDays] = useState(1)
  const [device, setDevice] = useState('')
  const [metric, setMetric] = useState<Metric>('charge')
  return { days, setDays, device, setDevice, metric, setMetric }
}

export default function ReadingTrends({ names, filters }: { names: UPSNames; filters: ReturnType<typeof useReadingFilters> }) {
  const { days, setDays, device, setDevice, metric, setMetric } = filters
  const [editing, setEditing] = useState(false)
  const [message, setMessage] = useState('')
  const [series, setSeries] = useState<Series>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [refresh, setRefresh] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    setLoading(true)
    setError(false)
    void jsonRequest<Series>('/api/v1/history/samples?device=' + encodeURIComponent(device) + '&days=' + days, 'Could not load readings.', { signal: request.signal })
      .then(value => { if (!request.signal.aborted) {
        setSeries(value)
        if (value.days && value.days !== days) setDays(value.days)
      } })
      .catch(() => { if (!request.signal.aborted) setError(true) })
      .finally(() => { if (!request.signal.aborted) setLoading(false) })
    return () => request.abort()
  }, [device, refresh, days, setDays])

  const csv = useMemo(() => series?.readings.length ? csvURL([['Time (UTC)', 'NUT identifier', ...Object.values(metrics)], ...series.readings.map(r =>
    [r.at, series.device, ...(Object.keys(metrics) as Metric[]).map(k => r[k]?.toString() ?? '')])]) : undefined, [series])
  return <>
    <HistoryToolbar file="poweracorn-readings.csv" href={loading || error ? undefined : csv}
      loading={loading} refresh={() => setRefresh(n => n + 1)}>
      {series && <>
        {series.devices.length > 0 && <>
          <label>UPS<Choice value={device || series.device} onValueChange={setDevice}>
            {[...new Set([...series.devices, ...device ? [device] : []])].map(id => <Option key={id} value={id}>{displayName(id, names)}</Option>)}
          </Choice></label>
          <label>Measurement<Choice value={metric} onValueChange={value => setMetric(value as Metric)}>
            {Object.entries(metrics).map(([key, label]) => <Option value={key} key={key}>{label}</Option>)}
          </Choice></label>
        </>}
        {series.retentionDays > 1 && <label>Time range<Choice value={String(days)} onValueChange={value => setDays(Number(value))}>
          {periods.filter(n => n <= series.retentionDays).map(n => <Option key={n} value={String(n)}>{periodLabel(n)}</Option>)}
        </Choice></label>}
      </>}
    </HistoryToolbar>
    {message && <Confirmation>{message}</Confirmation>}
    {loading ? <p className="history-message" role="status"><Spinner aria-hidden="true" />Loading readings…</p> :
      error ? <p className="history-message feedback-error" role="alert">Could not load readings. Select Refresh to try again.</p> :
      series && <div className="reading-trends">
        {series.devices.length ? <Trend series={series} metric={metric} /> :
          <p role="status">No readings recorded yet. The first sample can take up to five minutes.</p>}
        {series.readings.length > 0 && <p>{days === 1 ? 'Last 24 hours. Readings every five minutes, every five seconds on battery and every 15 seconds for five minutes after power returns. Up to 720 extra readings per UPS.' : 'One observed reading per hour.'} Gaps indicate missing readings. CSV includes all measurements in UTC.</p>}
      </div>}
    {series && <footer className="history-note retention">
      <span>Keep readings for <strong>{periodLabel(series.retentionDays)}</strong> on every UPS.</span>
      <Button type="button" className="secondary-action" aria-label="Change how long to keep readings" disabled={loading || error}
        onClick={() => { setMessage(''); setEditing(true) }}>Change</Button>
    </footer>}
    {editing && series && <SampleRetention current={series.retentionDays} close={() => setEditing(false)} saved={value => {
      setEditing(false)
      setMessage('Reading history saved for all UPS devices.')
      setDays(Math.min(days, value))
      setRefresh(n => n + 1)
    }} />}
  </>
}
