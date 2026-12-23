import { Timestamp } from './DateTime'
import { Button } from '@radix-ui/themes'
import { useRef, useState, type FormEvent } from 'react'
import EditDialog from './EditDialog'
import Help from './Help'
import { Choice, Option } from './Fields'
import { without, type BatteryRecord, type SettingsEditor } from './operations'
import { displayName, type Device } from './telemetry'
import { localDay, reviewAnniversary } from './localTime'

const defaultYears = 3
const intervals = Array.from({ length: 20 }, (_, i) => i + 1)

function BatteryDates({ record, busy, error, submit }: {
  record?: BatteryRecord; busy: boolean; error: string; submit: (value: BatteryRecord) => Promise<void>
}) {
  const [installed, setInstalled] = useState(record?.installed ?? '')
  const [review, setReview] = useState(record?.review ?? '')
  const [years, setYears] = useState(() => {
    if (!installed || !review) return defaultYears
    return intervals.find(n => reviewAnniversary(installed, n) === review) ?? defaultYears
  })
  const reviewInput = useRef<HTMLInputElement>(null)
  const estimate = reviewAnniversary(installed, years)
  const dirty = installed !== (record?.installed ?? '') || review !== (record?.review ?? '')

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void submit({ installed, review })
  }

  return <form className="name-editor" onSubmit={save}>
    <label htmlFor="battery-installed">Installation date</label>
    <input name="installed" id="battery-installed" type="date" disabled={busy} min="1970-01-01" max="9999-12-31"
      value={installed} onChange={event => setInstalled(event.target.value)} aria-describedby="battery-installed-help" />
    <small id="battery-installed-help">Use the date you installed the current battery.</small>
    {installed >= '1970-01-01' && <div className="battery-estimate">
      <div>
        <label htmlFor="review-years">Review after</label>
        <Choice id="review-years" disabled={busy} value={String(years)} onValueChange={value => setYears(Number(value))} aria-describedby="interval-help">
          {intervals.map(n => <Option key={n} value={String(n)}>{n} {n === 1 ? 'year' : 'years'}</Option>)}
        </Choice>
      </div>
      <div role="status">
        <span>Suggested review</span>
        {estimate ? <Timestamp value={estimate} kind="calendar" /> : <strong>Out of range</strong>}
      </div>
      <Button type="button" className="action" disabled={busy || !estimate || estimate === review}
        onClick={() => { setReview(estimate); reviewInput.current?.focus() }}>
        {estimate && estimate === review ? 'Date in use' : 'Use date'}
      </Button>
      <small id="interval-help">Use the lower end of the manufacturer’s range. The 3-year default assumes a lead-acid battery.</small>
    </div>}
    <label htmlFor="battery-review">Replace battery by</label>
    <input ref={reviewInput} name="review" id="battery-review" type="date" disabled={busy} min={installed >= '1970-01-01' ? installed : '1970-01-01'} max="9999-12-31"
      value={review} onChange={event => setReview(event.target.value)} aria-describedby="battery-review-help" />
    <small id="battery-review-help">The record will show “Review due” starting on this date. Choose Battery review due in email alerts for a reminder.</small>
    {error && <p role="alert" className="feedback-error">{error}</p>}
    <div className="action-row">
      <Button type="submit" className="action" disabled={busy}>{busy ? 'Saving…' : 'Save service record'}</Button>
      <span className={busy ? 'visually-hidden' : 'edit-state'} role="status">{busy ? 'Saving battery dates…' : dirty ? 'Unsaved changes' : ''}</span>
    </div>
  </form>
}

export function BatteryHelp() {
  return (
    <Help title="About battery readings">
      <p>The UPS reports its charge and self-test result. Check the manufacturer’s guidance if the UPS reports a failed self-test or asks for a new battery.</p>
      <p>A suggested date is an estimate. Choose Edit → Edit dates to adjust the interval and save a reminder. Check any UPS replacement warning right away.</p>
    </Help>
  )
}

export function batteryCells(device: Device | undefined, dates: BatteryRecord | undefined, unavailable: string) {
  const suggested = dates?.installed && !dates.review && reviewAnniversary(dates.installed, defaultYears)
  const result = device?.details?.['ups.test.result']
  const failed = result && /\b(fail(?:ed|ure)?|error|aborted)\b/i.test(result) && !/\b(no|without) (errors?|failures?)\b/i.test(result)
  const replace = device?.flags?.split(/\s+/).includes('RB')
  return [
    device?.charge == null ? 'Unavailable' : device.charge + '%',
    failed ? <strong className="delivery-failure">{result}</strong> : result ?? 'Unavailable',
    dates?.installed ? <Timestamp value={dates.installed} kind="calendar" /> : unavailable || 'Not recorded',
    <>{dates?.review ? <Timestamp value={dates.review} kind="calendar" /> :
      suggested ? <><Timestamp value={suggested} kind="calendar" /><small>Suggested · {defaultYears} years</small></> : unavailable || 'No date set'}
      {dates?.review && dates.review <= localDay() && <strong className="review-due">Review due</strong>}
      {replace && <strong className="replace-battery">UPS reports battery replacement needed</strong>}
    </>,
  ]
}

export function BatteryEditor({ settings, save, busy, names, current, ups, error, close }: Omit<SettingsEditor, 'clearFeedback'> & {
  current: boolean; ups: string; close: () => void
}) {
  async function submit(value: BatteryRecord) {
    const hasDates = Boolean(value.installed || value.review)
    const batteries = hasDates ? { ...settings.batteries, [ups]: value } : without(settings.batteries, ups)
    const action = hasDates ? 'saved' : 'cleared'
    if (await save({ ...settings, batteries }, `Battery dates ${action} for ${displayName(ups, names)}.`)) close()
  }

  return <EditDialog title="Edit battery service dates" close={close} busy={busy}>
      <p>{displayName(ups, names)}{displayName(ups, names) !== ups && <> · <code translate="no">{ups}</code></>}</p>
      {!current && <p role="status">Current readings are unavailable. You can still save dates for this UPS.</p>}
      <p>Leave both dates blank to clear the record.</p>
      <BatteryDates record={settings.batteries[ups]} busy={busy} error={error} submit={submit} />
    </EditDialog>
}
