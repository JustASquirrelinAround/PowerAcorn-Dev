import { Button, TextField } from '@radix-ui/themes'
import { useState } from 'react'
import Help from './Help'
import { Choice, Option } from './Fields'
import { input, conditions, type Threshold, type Trigger } from './operations'
import type { Device, useTelemetry } from './telemetry'

type PowerSource = { telemetry: ReturnType<typeof useTelemetry>; ups: string }
type Condition = { trigger: Trigger; limit?: string }

const triggers = {
  charge: 'Battery charge', runtime: 'Remaining runtime',
  'time-on-battery': 'Time on battery', 'low-battery': 'UPS reports low battery',
}

function current({ telemetry: { connection, snapshot }, ups }: PowerSource) {
  if (connection === 'connected' && snapshot?.source === 'nut' && snapshot.quality === 'fresh')
    return snapshot.devices.find(d => d.id === ups && !d.remote && !d.quality)
}

function manufacturer(device?: Device) {
  const details = device?.details
  const raw = details?.['ups.mfr']?.trim()
  const aliases: [RegExp, string][] = [
    [/^(cps|cyber\s*power)(\b|systems)/i, 'CyberPower'],
    [/^(apc|american power conversion)\b/i, 'APC'],
    [/^eaton\b/i, 'Eaton'], [/^tripp\s*lite\b/i, 'Tripp Lite'], [/^(liebert|vertiv)\b/i, 'Vertiv / Liebert'],
  ]
  return aliases.find(([pattern]) => pattern.test(raw || details?.['driver.version.data'] || ''))?.[1] ?? raw
}

function delay(device: Device | undefined, key: string) {
  const raw = device?.details?.[key]
  return raw && /^\d+$/.test(raw) && Number(raw) <= 2147483647 ? Number(raw) : undefined
}

function limits(device?: Device) {
  const readings = device?.readings
  const warning = readings?.['battery.charge.warning']
  const charge = readings?.['battery.charge.low']
  const seconds = readings?.['battery.runtime.low']
  return { warning, charge, seconds, caution: Math.max(warning ?? 0, charge ?? 0) }
}

function runtime(seconds: number) {
  return seconds % 60 ? seconds + ' sec' : seconds / 60 + ' min'
}

function delayWarning(device?: Device) {
  const off = delay(device, 'ups.delay.shutdown')
  if (off == null || off >= 60) return
  if (manufacturer(device) === 'CyberPower' && device?.details?.['driver.name'] === 'usbhid-ups' && off > 0)
    return 'Some CyberPower models round delays down to whole minutes. The reported ' + off + '-second delay could mean the outlets turn off immediately.'
  return 'The UPS reports only ' + off + ' seconds before the outlets turn off. Allow time for devices to finish shutting down before the server.'
}

export function TimingDetails({ device }: { device?: Device }) {
  const { charge, warning, seconds } = limits(device)
  const unavailable = 'Not reported'
  const show = (value?: number, unit = '%') => value == null ? unavailable : value + unit
  const notice = delayWarning(device)
  return <section>
    <h3>Shutdown timing</h3>
    <dl className="wizard-summary timing-summary">
      <dt>Manufacturer</dt><dd>{manufacturer(device) || unavailable}</dd>
      <dt>Charge warning</dt><dd>{show(warning)}</dd>
      <dt>Low battery charge</dt><dd>{show(charge)}</dd>
      <dt>Low battery runtime</dt><dd>{seconds == null ? unavailable : runtime(seconds)}</dd>
      <dt>Outlet shutdown delay</dt><dd>{show(delay(device, 'ups.delay.shutdown'), ' sec')}</dd>
      <dt>Outlet startup delay</dt><dd>{show(delay(device, 'ups.delay.start'), ' sec')}</dd>
      <dt>NUT version</dt><dd>{device?.details?.['driver.version'] || unavailable}</dd>
      <dt>Driver</dt><dd>{device?.details?.['driver.name'] || unavailable}</dd>
    </dl>
    {notice && <p className="caution">{notice}</p>}
    <small>NUT reports these settings. The actual outlet timing depends on the UPS and its firmware.</small>
  </section>
}

// Warning boundaries are independent of the more conservative setup suggestions.
const runtimeMargin = 5
const chargeMargin = 10

type TimingProps = PowerSource & { value: Threshold }

function timingAdvice(props: TimingProps) {
  const device = current(props)
  const { charge, warning, seconds, caution } = limits(device)
  const plan = conditions(props.value)
  const reasons: string[] = []
  let chargeRisk = ''
  const suggestions = new Set<'runtime' | 'charge'>()
  const runtimePlan = plan.some(c => c.trigger === 'runtime')
  const chargePlan = plan.some(c => c.trigger === 'charge')
  for (const { trigger, limit } of plan) {
    if (trigger === 'low-battery') {
      reasons.push('The server and this device may start shutting down at the same time.')
      if (!runtimePlan && seconds != null) suggestions.add('runtime')
      if (!chargePlan && caution > 0) suggestions.add('charge')
    }
    if (trigger === 'runtime' && seconds != null && limit < seconds / 60 + runtimeMargin) {
      reasons.push(`Shutdown at ${limit} min. The UPS low-runtime setting is ${runtime(seconds)}.`)
      suggestions.add('runtime')
    }
    if (trigger === 'charge' && caution > 0 && limit < caution + chargeMargin) {
      chargeRisk = limit - caution < 5 ? 'Very little shutdown time' : 'Limited shutdown time'
      reasons.push(`Shutdown at ${limit}%. The UPS ${warning === caution ? 'charge warning' : 'low charge limit'} is ${caution}%.`)
      suggestions.add('charge')
    }
  }
  const littleTime = reasons.length > 0
  const suggestCharge = runtimePlan && caution > 0 && !chargePlan
  if (suggestCharge) suggestions.add('charge')
  if (suggestCharge && !littleTime)
    reasons.push(`The UPS has a ${warning === caution ? 'charge warning' : 'low charge limit'} of ${caution}%. This plan doesn’t check charge.`)
  const advice = <>
    {littleTime && <p>NUT may shut down the PowerAcorn server first. Allow more time by choosing an earlier trigger.</p>}
    {suggestCharge && <p>The UPS reports a {warning === caution ? 'charge warning' : 'low charge limit'} of {caution}%.
      Runtime can drop quickly. {plan.length === 1 ? 'Consider adding battery charge as a second condition.' : 'Consider using battery charge for one of the two conditions.'}</p>}
  </>
  return { device, charge, warning, seconds, runtimePlan, chargeRisk, reasons, suggestions, advice: littleTime || suggestCharge ? advice : null }
}

export function TimingReview(props: TimingProps & { router: boolean }) {
  const { advice, reasons, suggestions, device, chargeRisk } = timingAdvice(props)
  if (!advice) return null
  const { seconds, caution } = limits(device)
  const alternatives: string[] = []
  for (const trigger of suggestions) {
    const limit = suggested(trigger, device, props.router)
    // Don't offer a capped default that would still trigger the same warning.
    if (trigger === 'runtime' && seconds != null && limit >= seconds / 60 + runtimeMargin)
      alternatives.push(limit + ' min remaining')
    if (trigger === 'charge' && limit >= caution + chargeMargin)
      alternatives.push(limit + '% charge')
  }
  return <div className="device-result timing-review" data-urgent={chargeRisk === 'Very little shutdown time'}>
    {chargeRisk && <strong>{chargeRisk}</strong>}
    <p>{reasons.join(' ')}</p>
    {alternatives.length > 0 && <p><strong>Consider shutting down at {alternatives.join(' or ')}.</strong></p>}
    <Help title="Review shutdown timing">{advice}</Help>
  </div>
}

export function TimingWarning(props: TimingProps) {
  const { device, charge, warning, seconds, runtimePlan, advice, chargeRisk } = timingAdvice(props)
  const notice = delayWarning(device)
  const summary = [
    seconds != null && 'Low runtime ' + runtime(seconds),
    charge != null && 'Low charge ' + charge + '%',
    warning != null && 'Charge warning ' + warning + '%',
  ].filter(Boolean)
  return <>
    <small>{summary.length ? summary.join(' · ') : 'Low battery limits unavailable. Allow extra time for shutdown.'}</small>
    {runtimePlan && <small>Runtime can drop quickly under heavy load. A minute on the display can pass in seconds.</small>}
    {(advice || notice) && <div role="status" className={chargeRisk === 'Very little shutdown time' ? 'feedback-error' : 'caution'}>
      {chargeRisk && <strong>{chargeRisk}</strong>}
      {advice}
      {notice && <p>{notice}</p>}
    </div>}
  </>
}

export function thresholdFrom(fields: FormData): Threshold {
  const trigger = input(fields, 'trigger') as Trigger
  const secondaryTrigger = input(fields, 'secondaryTrigger') as Trigger
  return { trigger, limit: Number(fields.get('limit')),
    ...(secondaryTrigger && { secondaryTrigger, secondaryLimit: Number(fields.get('secondaryLimit')) }) }
}

function suggested(trigger: Trigger, device: Device | undefined, router: boolean) {
  const { caution, seconds } = limits(device)
  switch (trigger) {
    case 'charge': return Math.min(100, Math.ceil(Math.max(20, caution)) + (router ? 15 : 25))
    case 'runtime': return Math.min(120, Math.ceil((seconds ?? 300) / 60) + (router ? runtimeMargin : 10))
    case 'time-on-battery': return 5
    case 'low-battery': return 0
  }
}

function ConditionFields({ value, limit, exclude, change }: {
  value: Condition; limit: string; exclude?: Trigger; change: (next: Condition) => void
}) {
  const trigger = exclude ? 'secondaryTrigger' : 'trigger'
  const field = exclude ? 'secondaryLimit' : 'limit'
  return <>
    <label htmlFor={trigger}>{exclude ? 'Or shut down at' : 'When should this device shut down?'}</label>
    <Choice id={trigger} name={trigger} value={value.trigger} onValueChange={v => change({ trigger: v as Trigger })}>
      {Object.entries(triggers).filter(([key]) => key !== exclude).map(([key, label]) => <Option key={key} value={key}>{label}</Option>)}
    </Choice>
    {value.trigger !== 'low-battery' && <>
      <label htmlFor={field}>{value.trigger === 'charge' ? 'Charge remaining (%)' : value.trigger === 'runtime' ? 'Minutes remaining' : 'Minutes on battery'}</label>
      <TextField.Root id={field} required type="number" min={1} max={value.trigger === 'charge' ? 100 : 120}
        name={field} value={limit} onChange={event => change({ ...value, limit: event.target.value })} />
    </>}
  </>
}

export function ThresholdFields(props: PowerSource & { value: Threshold; router: boolean; creating: boolean }) {
  const { value, router, creating } = props
  const [primary, setPrimary] = useState<Condition>({ trigger: value.trigger, limit: creating ? undefined : String(value.limit) })
  const [second, setSecond] = useState<Condition | undefined>(value.secondaryTrigger ?
    { trigger: value.secondaryTrigger, limit: String(value.secondaryLimit ?? 0) } : undefined)
  const device = current(props)
  // The wizard keeps earlier steps mounted. A new poll or reading gap must
  // never change a suggested value after it has been reviewed.
  const [baseline] = useState(device)
  const limit = (c: Condition) => c.limit ?? String(suggested(c.trigger, baseline, router))
  function update(next: Condition) {
    if (next.trigger === second?.trigger) setSecond(primary)
    setPrimary(next)
  }
  const plan = { trigger: primary.trigger, limit: Number(limit(primary)),
    ...(second && { secondaryTrigger: second.trigger, secondaryLimit: Number(limit(second)) }) }
  return <>
    <ConditionFields value={primary} limit={limit(primary)} change={update} />
    {second && <ConditionFields value={second} limit={limit(second)} exclude={primary.trigger} change={setSecond} />}
    <Button type="button" variant="outline" onClick={() => setSecond(second ? undefined :
      { trigger: primary.trigger === 'charge' ? 'runtime' : 'charge' })}>
      {second ? 'Remove second condition' : 'Add another shutdown condition'}
    </Button>
    {second && <small>While on battery, the first condition met starts shutdown. PowerAcorn sends one command.</small>}
    {conditions(plan).some(c => c.trigger === 'time-on-battery') && <small>The timer resets when utility power returns.</small>}
    <TimingWarning {...props} value={plan} />
  </>
}
