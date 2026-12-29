import { conditions } from './operations'
import { Popover, Progress } from 'radix-ui'
import { InfoCircledIcon } from '@radix-ui/react-icons'
import { Badge } from '@radix-ui/themes'
import { Fragment, useId, useLayoutEffect, useMemo, useRef, useState } from 'react'
import Help from './Help'
import { markersFor, ShutdownKey, type ShutdownMarker } from './ShutdownMarkers'
import type { ShutdownStates } from './operations'
import { priorityStatus, priorityStatusLabels, type Device } from './telemetry'

const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 })

const statusMeaning: Record<string, string> = {
  OL: 'Utility power is available',
  OB: 'Battery is supplying power',
  LB: 'Battery charge is low',
  CHRG: 'Battery is charging',
  DISCHRG: 'Battery is discharging',
  RB: 'UPS reports that the battery needs replacement',
  BOOST: 'UPS is boosting low input voltage',
  TRIM: 'UPS is reducing high input voltage',
  BYPASS: 'UPS reports bypass mode. Equipment may be running directly from utility power.',
  OVER: 'UPS is overloaded',
  CAL: 'UPS is checking how long it can run on battery',
  ALARM: 'UPS reports an active alarm',
  OFF: 'The UPS reports that its output is off',
  FSD: 'NUT reports a forced shutdown state',
  WAIT: 'UPS reports that it is waiting to become ready',
  NOCOMM: 'NUT reports loss of communication with the UPS',
  HB: 'Battery charge is high',
  TEST: 'UPS is running a test',
  ECO: 'UPS reports energy-saving mode',
}
const alerts = ['FSD', 'OFF', 'NOCOMM', 'WAIT', 'OVER', 'ALARM', 'LB', 'RB', 'BYPASS', 'CAL']
const criticalAlerts = ['FSD', 'OFF', 'NOCOMM', 'OVER', 'ALARM', 'LB', 'RB']

type Row = [label: string, value: string]
type Metric = [label: string, variable: string, unit: string]

const inputMetrics: Metric[] = [
  ['Input current', 'input.current', 'A'],
  ['Nominal input current', 'input.current.nominal', 'A'],
  ['Input frequency', 'input.frequency', 'Hz'],
  ['Nominal input voltage', 'input.voltage.nominal', 'V'],
  ['Switches to battery below', 'input.transfer.low', 'V'],
  ['Switches to battery above', 'input.transfer.high', 'V'],
]
const outputMetrics: Metric[] = [
  ['Output voltage', 'output.voltage', 'V'],
  ['Output current', 'output.current', 'A'],
  ['Nominal output current', 'output.current.nominal', 'A'],
  ['Output frequency', 'output.frequency', 'Hz'],
  ['Real power', 'ups.realpower', 'W'],
  ['Apparent power', 'ups.power', 'VA'],
  ['Nominal output voltage', 'output.voltage.nominal', 'V'],
  ['Rated real power', 'ups.realpower.nominal', 'W'],
  ['Rated apparent power', 'ups.power.nominal', 'VA'],
]
const batteryMetrics: Metric[] = [
  ['Battery voltage', 'battery.voltage', 'V'],
  ['Battery current', 'battery.current', 'A'],
  ['Nominal battery voltage', 'battery.voltage.nominal', 'V'],
  ['Battery temperature', 'battery.temperature', '°C'],
  ['Charge warning threshold', 'battery.charge.warning', '%'],
  ['Low charge threshold', 'battery.charge.low', '%'],
  ['Low runtime threshold', 'battery.runtime.low', 'runtime'],
]

function runtime(seconds: number): string {
  return seconds < 60 ? `${number.format(seconds)} s` : `${number.format(Math.floor(seconds / 60))} min`
}

export function format(value: number, unit: string): string {
  if (unit === 'runtime') return runtime(value)
  return `${number.format(value)}${unit === '%' ? '' : ' '}${unit}`
}

function metricValue(value: number | undefined, unit: string): string {
  return value == null ? 'Unknown' : format(value, unit)
}

function reportedMetrics(readings: Device['readings'], metrics: Metric[]): Row[] {
  return metrics.flatMap(([label, key, unit]): Row[] => {
    const value = readings?.[key]
    return value == null ? [] : [[label, format(value, unit)]]
  })
}

function Rows({ rows }: { rows: Row[] }) {
  return <dl className="reading-rows">{rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
}

const maxBarDevices = 3

type Tick = { name: string; position: number }

function useGaugeLabels(markers: ShutdownMarker[], trigger: 'charge' | 'runtime') {
  const [overflow, setOverflow] = useState(false)
  const ticks = useMemo(() => markers.flatMap(m => conditions(m).map(c => ({ ...c, name: m.name })))
    .filter(marker => marker.trigger === trigger).sort((a, b) => b.limit - a.limit || a.name.localeCompare(b.name))
    .map(({ name, limit }) => ({ name, position: trigger === 'runtime' ? limit * 60 : limit })), [markers, trigger])
  return { ticks, summary: ticks.length > maxBarDevices || overflow, setOverflow }
}

// Draw a single band across close limits. Keep the exact setting for each
// device. Read from high to low as the battery runs down.
function groupTicks(ticks: Tick[], width: number, max: number) {
  const groups: { start: number; end: number; ticks: Tick[] }[] = []
  for (const tick of ticks) {
    const group = groups.at(-1)
    if (group && (group.start - tick.position) * width / max < 12) {
      group.start = tick.position
      group.ticks.push(tick)
    } else {
      groups.push({ start: tick.position, end: tick.position, ticks: [tick] })
    }
  }
  return groups.map(group => ({ ...group, center: (group.start + group.end) / 2 / max * 100 }))
}

// During an outage a falling load can raise the estimate. Grow the bar
// without moving the starting estimate to a new value or clipping a trigger.
function useRuntimeScale(device: Device, highestLimit: number) {
  const [peak, setPeak] = useState(0)
  const reference = device.runtimeReferenceSeconds
  const needed = Math.max(device.runtimeSeconds ?? 0, highestLimit)
  const next = device.state === 'on battery' ? Math.max(peak, needed) : 0
  if (next !== peak) setPeak(next)
  if (reference != null) return Math.max(reference, needed, next)

  // A monitor that started on battery has no pre-outage reading.
  let scale = 15 * 60
  while (scale < Math.max(needed, next)) scale *= 2
  return scale
}

export default function UPSReadings({ device, name, guest, shutdown }: {
  device: Device; name: string; guest: boolean; shutdown?: ShutdownStates | null
}) {
  const markers = useMemo(() => shutdown ? markersFor(shutdown, device.id) : [], [shutdown, device.id])
  const chargeLabels = useGaugeLabels(markers, 'charge')
  const runtimeLabels = useGaugeLabels(markers, 'runtime')
  const seconds = device.runtimeSeconds
  const scale = useRuntimeScale(device, runtimeLabels.ticks[0]?.position ?? 0)
  // 5:59 is still above a 5-minute trigger, even though the monitor shows whole minutes.
  const aboveLimit = seconds != null && seconds % 60 !== 0 && runtimeLabels.ticks.some(tick => tick.position === seconds - seconds % 60)
  const remaining = (aboveLimit ? '>' : '') + metricValue(seconds, 'runtime')

  const { readings, details } = device
  const flags = [...new Set(device.flags?.split(' ') ?? [])]
  const priority = priorityStatus(flags)
  const notices = alerts.filter(flag => flag !== priority && flags.includes(flag))
  const critical = criticalAlerts.some(flag => flags.includes(flag))
  const onBattery = device.state === 'on battery'
  const online = device.state === 'online'
  const stateLabel = priority ? priorityStatusLabels[priority] : onBattery ? 'On battery' : online ? 'Online' : 'Power state unknown'
  const stateDescription = priority ? statusMeaning[priority].replace(/\.?$/, '.') +
    (['OVER','ALARM','RB','BYPASS'].includes(priority) ? onBattery ? ' Running on battery.' : online ? ' Utility power is available.' : '' : '') : onBattery ? 'Battery is supplying power.' : online ?
    (flags.includes('CHRG') ? 'Battery is charging on utility power.' : 'Utility power is available.') :
    'The UPS power source could not be verified.'
  const model = details?.['ups.model']
  const output = reportedMetrics(readings, outputMetrics)
  const battery = reportedMetrics(readings, batteryMetrics)
  const chemistry = details?.['battery.type']
  if (chemistry) battery.push(['Battery chemistry', chemistry])
  const hardware: Row[] = [['NUT identifier', device.id]]
  for (const [label, key] of [['Manufacturer', 'ups.mfr'], ['Firmware', 'ups.firmware'], ['NUT driver', 'driver.name'],
    ['Audible alarm', 'ups.beeper.status'], ['Last self-test result', 'ups.test.result']]) {
    const value = details?.[key]
    if (value) hardware.push([label, value])
  }
  const environment = reportedMetrics(readings, [['UPS temperature', 'ups.temperature', '°C']])

  return (
    <section className="detail" aria-label="Selected UPS readings">
      <header className="device-head">
        <div className="device-identity">
          <h2>{name}</h2>
          {model && model !== name && <p>{model}</p>}
          {device.remote && <p>Remote NUT</p>}
        </div>
        <div className={critical ? 'power-source critical' :
          onBattery || !online || priority || notices.length > 0 ? 'power-source attention' : 'power-source'}>
          <Badge asChild><strong>{stateLabel}</strong></Badge>
          <p>{stateDescription}</p>
        </div>
      </header>
      {notices.length > 0 && <ul className="ups-notices" aria-label="UPS alerts">
        {notices.map(flag => <li key={flag} className={criticalAlerts.includes(flag) ? 'critical' : undefined}>
          <strong>{criticalAlerts.includes(flag) ? 'Warning' : 'Notice'}</strong> · {statusMeaning[flag]}
        </li>)}
      </ul>}
      <dl className="metrics">
        <div>
          <dt>Battery charge</dt><dd className={device.charge == null ? 'unreported' : undefined}>{metricValue(device.charge, '%')}</dd>
          <Gauge label="Battery charge" value={device.charge} labels={chargeLabels} />
        </div>
        <div>
          <dt>Estimated runtime <Popover.Root>
            <Popover.Trigger className="metric-help" aria-label="About estimated runtime"><InfoCircledIcon aria-hidden="true" /></Popover.Trigger>
            <Popover.Portal>
              <Popover.Content className="metric-tip" aria-label="Estimated runtime" sideOffset={6} collisionPadding={12}>
                The UPS estimates how long it can power the current load.
                {seconds != null && onBattery && (device.runtimeReferenceSeconds == null
                  ? <> PowerAcorn has no estimate from before the outage, so the label shows where the scale ends.</>
                  : <> The mark above the bar shows the estimated runtime just before the power went out. If the load drops, the estimate can rise past that mark.</>)}
                {seconds != null && online && <> During an outage, a mark above the bar shows the last estimate on utility power.</>}
              </Popover.Content>
            </Popover.Portal>
          </Popover.Root></dt>
          <dd className={device.runtimeSeconds == null ? 'unreported' : undefined}>{remaining}</dd>
          <Gauge label="Estimated runtime" value={device.runtimeSeconds} max={scale} labels={runtimeLabels} valueText={remaining}
            reference={device.runtimeReferenceSeconds} onBattery={onBattery} />
        </div>
        <div>
          <dt>Output load</dt>
          <dd className={device.loadPercent == null ? 'unreported' : undefined}>{metricValue(device.loadPercent, '%')}</dd>
          <Gauge label="Output load" value={device.loadPercent} />
        </div>
      </dl>
      {shutdown === null ? <p className="shutdown-key">Shutdown settings unavailable.</p> : <ShutdownKey
        markers={markers}
        chargeOnBar={Number.isFinite(device.charge) && !chargeLabels.summary}
        runtimeOnBar={Number.isFinite(seconds) && !runtimeLabels.summary} />}
      <div className="reading-groups">
        <section>
          <h3>Input power</h3>
          <Rows rows={[
            ['Input voltage', metricValue(device.inputVolts, 'V')], ...reportedMetrics(readings, inputMetrics),
          ]} />
        </section>
        {output.length > 0 && <section><h3>Output power</h3><Rows rows={output} /></section>}
        {battery.length > 0 && <section><h3>Battery details</h3><Rows rows={battery} /></section>}
        {environment.length > 0 && <section><h3>Environment</h3><Rows rows={environment} /></section>}
      </div>
      <div className="reading-details">
        <Help title="NUT status details">
          {flags.length > 0 ? <dl className="status-codes">
            {flags.map(flag => <div key={flag}><dt><code translate="no">{flag}</code></dt>
              <dd>{statusMeaning[flag] ?? 'Unrecognized NUT status code'}</dd></div>)}
          </dl> : <p>NUT provided no readable status codes in this reading.</p>}
        </Help>
        {!guest && <Help title="Device details">
          <Rows rows={hardware} />
        </Help>}
      </div>
    </section>
  )
}

function Gauge({ label, value, max = 100, labels, valueText, reference, onBattery }: {
  label: string; value?: number; max?: number; labels?: ReturnType<typeof useGaugeLabels>
  valueText?: string; reference?: number; onBattery?: boolean
}) {
  const ticks = labels?.ticks ?? []
  const bar = useRef<HTMLElement>(null)
  const notes = useId()
  const [width, setWidth] = useState(0)
  const measure = value != null && Number.isFinite(value) && ticks.length > 1
  useLayoutEffect(() => {
    const element = bar.current
    if (!measure || !element) return
    setWidth(element.getBoundingClientRect().width)
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(element)
    return () => observer.disconnect()
  }, [measure])

  const groups = useMemo(() => groupTicks(ticks, width, max), [ticks, width, max])
  if (value == null || !Number.isFinite(value)) return null
  const shown = Math.min(max, Math.max(0, value))
  const position = (reference ?? max) / max * 100
  const showReference = valueText != null && onBattery
  const describedBy = [showReference && notes + '-scale', groups.length > 0 && notes].filter(Boolean).join(' ')
  return <>
    <dd className={valueText == null ? 'gauge' : 'gauge runtime-gauge'} ref={bar}>
      <Progress.Root aria-label={label} aria-describedby={describedBy || undefined} value={shown} max={max}
        getValueLabel={() => valueText ?? value + '%'}>
        <Progress.Indicator style={{ width: shown / max * 100 + '%' }} />
      </Progress.Root>
      {showReference && <span className="gauge-scale" id={notes + '-scale'}
        style={{ gridTemplateColumns: `${position}fr auto ${100 - position}fr` }}>
        <span>{reference == null ? 'Scale ends at ' + runtime(max) : runtime(reference) + ' before outage'}</span>
        <span className="scale-line" aria-hidden="true" style={{ left: position + '%' }} />
      </span>}
      {groups.map(({ start, end, center }) => <i key={start} aria-hidden="true" style={{
        left: center + '%',
        width: `calc(${(end - start) / max * 100}% + 3px)`,
      }} />)}
    </dd>
    {groups.length > 0 && labels && <ThresholdLabels groups={groups} id={notes} labels={labels} minutes={valueText != null} />}
  </>
}

// Use exact limits, even when the bar merges nearby marks into a band.
function thresholdRange(ticks: Tick[], minutes: boolean) {
  const low = ticks[ticks.length - 1].position
  const high = ticks[0].position
  const from = low === high ? '' : (minutes ? number.format(low / 60) : low + '%') + ' to '
  return from + (minutes ? number.format(high / 60) + ' min' : high + '%')
}

// The highest threshold takes the shortest path. Each lower mark continues
// past the preceding rows, so a wrapped name never breaks the connection.
function ThresholdLabels({ groups, id, minutes, labels }: {
  groups: ReturnType<typeof groupTicks>; id: string; minutes: boolean
  labels: ReturnType<typeof useGaugeLabels>
}) {
  const rows = useRef<HTMLSpanElement>(null)
  const { ticks, summary, setOverflow } = labels
  // Measure actual rendered words, including the available space after the
  // elbow. Keep measuring while summarized so a wider card restores labels.
  useLayoutEffect(() => {
    const grid = rows.current
    if (!grid) return
    const captions = Array.from(grid.querySelectorAll<HTMLElement>('.gauge-caption'))
    const measure = () => setOverflow(captions.some(el => el.scrollWidth > el.clientWidth))
    measure()
    const observer = new ResizeObserver(measure)
    captions.forEach(el => observer.observe(el))
    return () => observer.disconnect()
  }, [groups, setOverflow])

  const single = groups.length === 1 && groups[0].ticks.length === 1
  const high = groups[0].center
  // Leave room for names when marks span the bar. Only the leaders bend,
  // never the actual marks. Preserve their order so the lines cannot cross.
  const inset = Math.min(high, 30)
  const bend = !single && high > inset
  const rail = (center: number, index: number) => bend ? inset * (1 - index / groups.length) : center
  return <dd className={summary ? 'gauge-notes gauge-summary' : 'gauge-notes'} id={id}>
    <span className="visually-hidden">Automatic shutdown on battery.</span>
    {summary && <span>{ticks.length} {ticks.length === 1 ? 'device' : 'devices'} · <strong>{thresholdRange(ticks, minutes)}</strong></span>}
    {ticks.length <= maxBarDevices && <span ref={rows} className={single ? 'gauge-rows single-mark' : 'gauge-rows'} aria-hidden={summary}>
      {bend && <svg className="gauge-leaders" viewBox="0 0 100 20" preserveAspectRatio="none" aria-hidden="true">
        {groups.map(({ start, center }, i) => <path key={start} vectorEffect="non-scaling-stroke"
          d={`M${center} 0 C${center} 10 ${rail(center, i)} 10 ${rail(center, i)} 20`} />)}
      </svg>}
      {groups.map(({ start, center, ticks }, i) => {
        const offset = rail(center, i)
        const left = offset + '%'
        return <Fragment key={start}>
          {i > 0 && <span aria-hidden="true" className="gauge-stem" style={{ gridRow: '1 / ' + (i + 1), marginLeft: left }} />}
          <span className="gauge-label" style={{
            gridRow: i + 1,
            paddingLeft: single ? 0 : inset + '%',
            gridTemplateColumns: single ? `${center}fr auto ${100 - center}fr` : undefined,
          }}>
            <span className="gauge-elbow" aria-hidden="true" style={{ left, width: single ? 0 : `calc(${inset - offset}% + .65rem)` }} />
            <span className="gauge-caption">{ticks.map(({ name, position }) => <span key={name}>
              <bdi>{name}</bdi>{' '}
              <strong>{minutes ? number.format(position / 60) + '\u00a0min' : position + '%'}</strong>
            </span>)}</span>
          </span>
        </Fragment>
      })}
    </span>}
  </dd>
}
