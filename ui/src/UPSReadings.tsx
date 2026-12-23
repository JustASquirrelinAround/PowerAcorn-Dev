import { Popover, Progress } from 'radix-ui'
import { InfoCircledIcon } from '@radix-ui/react-icons'
import { Badge } from '@radix-ui/themes'
import { useId, useLayoutEffect, useRef, useState } from 'react'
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

type Tick = { name: string; position: number }

function ticksFor(markers: ShutdownMarker[], trigger: 'charge' | 'runtime'): Tick[] {
  return markers.filter(marker => marker.trigger === trigger)
    .map(({ name, limit }) => ({ name, position: trigger === 'runtime' ? limit * 60 : limit }))
    .sort((a, b) => a.position - b.position)
}

// Draw a single band across close limits. Keep the exact setting for each
// device in the caption, in the same left-to-right order as the bar.
function groupTicks(ticks: Tick[], width: number, max: number) {
  const groups: { start: number; end: number; ticks: Tick[] }[] = []
  for (const tick of ticks) {
    const group = groups.at(-1)
    if (group && (tick.position - group.end) * width / max < 12) {
      group.end = tick.position
      group.ticks.push(tick)
    } else {
      groups.push({ start: tick.position, end: tick.position, ticks: [tick] })
    }
  }
  return groups.map(group => ({ ...group, center: (group.start + group.end) / 2 / max * 100 }))
}

// NUT reports time left, not a fixed maximum. Keep the scale stable as
// readings fall. The parent keys this component by the selected UPS.
function useRuntimeScale(required: number) {
  const [scale, setScale] = useState(15 * 60)
  let next = scale
  while (next < required) next *= 2
  if (next !== scale) setScale(next)
  return next
}

export default function UPSReadings({ device, name, guest, shutdown }: {
  device: Device; name: string; guest: boolean; shutdown?: ShutdownStates | null
}) {
  const markers = shutdown ? markersFor(shutdown, device.id) : []
  const chargeTicks = ticksFor(markers, 'charge')
  const runtimeTicks = ticksFor(markers, 'runtime')
  const seconds = device.runtimeSeconds
  const scale = useRuntimeScale(Math.max(seconds ?? 0, runtimeTicks.at(-1)?.position ?? 0))
  // 5:59 is still above a 5-minute trigger, even though the monitor shows whole minutes.
  const aboveLimit = seconds != null && seconds % 60 !== 0 && runtimeTicks.some(tick => tick.position === seconds - seconds % 60)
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
          <Gauge label="Battery charge" value={device.charge} ticks={chargeTicks} />
        </div>
        <div>
          <dt>Estimated runtime <Popover.Root>
            <Popover.Trigger className="metric-help" aria-label="About estimated runtime"><InfoCircledIcon aria-hidden="true" /></Popover.Trigger>
            <Popover.Portal>
              <Popover.Content className="metric-tip" aria-label="Estimated runtime" sideOffset={6} collisionPadding={12}>
                The UPS estimates how long it can power the current load. Connecting more equipment can shorten that time.
                {device.runtimeSeconds != null && <> The bar runs from zero to {runtime(scale)}. The scale expands for longer runtimes.</>}
              </Popover.Content>
            </Popover.Portal>
          </Popover.Root></dt>
          <dd className={device.runtimeSeconds == null ? 'unreported' : undefined}>{remaining}</dd>
          <Gauge label="Estimated runtime" value={device.runtimeSeconds} max={scale} ticks={runtimeTicks} valueText={remaining} />
        </div>
        <div>
          <dt>Output load</dt>
          <dd className={device.loadPercent == null ? 'unreported' : undefined}>{metricValue(device.loadPercent, '%')}</dd>
          <Gauge label="Output load" value={device.loadPercent} />
        </div>
      </dl>
      {shutdown === null ? <p className="shutdown-key">Shutdown settings unavailable.</p> : <ShutdownKey
        markers={markers} hasCharge={device.charge != null} hasRuntime={seconds != null} />}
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

function Gauge({ label, value, max = 100, ticks = [], valueText }: {
  label: string; value?: number; max?: number; ticks?: Tick[]; valueText?: string
}) {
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

  if (value == null || !Number.isFinite(value)) return null
  const shown = Math.min(max, Math.max(0, value))
  const groups = groupTicks(ticks, width, max)
  const hasNotes = groups.length > 0 || valueText != null
  return <>
    <dd className="gauge" ref={bar}>
      <Progress.Root aria-label={label} aria-describedby={hasNotes ? notes : undefined} value={shown} max={max}
        getValueLabel={() => valueText ?? value + '%'}>
        <Progress.Indicator style={{ width: shown / max * 100 + '%' }} />
      </Progress.Root>
      {groups.map(({ start, end, center }) => <i key={start} aria-hidden="true" style={{
        left: center + '%',
        width: `calc(${(end - start) / max * 100}% + 3px)`,
      }} />)}
    </dd>
    {hasNotes && <dd className="gauge-notes" id={notes}>
      {valueText && <span className="gauge-scale"><span className="visually-hidden">Scale ends at </span>{runtime(max)}</span>}
      {groups.length > 0 && <span className="gauge-labels">
        <span className="visually-hidden">Automatic shutdown on battery.</span>
        {groups.map(({ start, center, ticks }) => <span className="gauge-label" key={start}
          style={{ gridTemplateColumns: `${center}fr auto ${100 - center}fr` }}>
          <span>{ticks.map(({ name, position }, index) => <span key={name}>
            {index > 0 && ' · '}<bdi>{name}</bdi>{'\u00a0'}
            {valueText ? number.format(position / 60) + '\u00a0min' : position + '%'}
          </span>)}</span>
        </span>)}
      </span>}
    </dd>}
  </>
}
