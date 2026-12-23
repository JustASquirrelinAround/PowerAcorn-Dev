import { DateTimeSettings, useDateTime } from './DateTime'
import { Button, Spinner } from '@radix-ui/themes'
import { Check } from './Fields'
import Confirmation from './Confirmation'
import { useEffect, useState, type FormEvent } from 'react'
import { jsonRequest, RequestFailure, requestMessage } from './api'
import { displayName, type UPSNames } from './telemetry'

export type InventoryDevice = { id: string; model?: string; manufacturer?: string; driver?: string }
type Review = { devices: InventoryDevice[]; review: string }
const endpoint = '/api/v1/nut-import'
const scanFailure = 'Could not scan the local NUT server. Check for current readings on the UPS monitor, then select Scan again.'
const saveFailure = 'Could not confirm which devices were saved. Check UPS devices before trying the import again.'

export default function NUTImport({ inventory, names, onImported, onInventory }: {
  inventory?: InventoryDevice[]; names: UPSNames;
  onImported: (records: InventoryDevice[]) => void; onInventory: () => void
}) {
  const { configured } = useDateTime()
  // Keep both controls available until the user leaves this setup visit.
  const [offerFormats] = useState(!configured)
  const [scan, setScan] = useState(0)
  const [review, setReview] = useState<Review>()
  const [selected, setSelected] = useState<string[]>([])
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(0)
  const recorded = new Set(inventory?.map(device => device.id))

  useEffect(() => {
    const request = new AbortController()
    void (async () => {
      try {
        const result = await jsonRequest<Review>(endpoint, scanFailure, { signal: request.signal })
        if (!request.signal.aborted) setReview(result)
      } catch (failure) {
        if (!request.signal.aborted) setError(requestMessage(failure, scanFailure))
      } finally {
        if (!request.signal.aborted) setLoading(false)
      }
    })()
    return () => request.abort()
  }, [scan])

  function scanAgain() {
    setReview(undefined)
    setSelected([])
    setSaved(0)
    setError('')
    setLoading(true)
    setScan(previous => previous + 1)
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!review || selected.length === 0 || saving) return
    setSaving(true)
    setError('')
    const body = new URLSearchParams({ review: review.review })
    for (const id of selected) body.append('id', id)
    try {
      const devices = await jsonRequest<InventoryDevice[]>(endpoint, saveFailure, { method: 'POST', body })
      onImported(devices)
      setSaved(selected.length)
      setReview(undefined)
    } catch (failure) {
      if (failure instanceof RequestFailure && failure.status === 409) {
        setReview(undefined)
        setError('The list of available UPS devices changed. Scan again before importing.')
      } else {
        setError(requestMessage(failure, saveFailure))
      }
    } finally {
      setSaving(false)
    }
  }

  return <>
    <div className="heading"><h1>Remember these UPS devices</h1><Button className="text-action" variant="ghost" disabled={saving} onClick={onInventory}>Back to UPS devices</Button></div>
    <section className="notice ups-setup" aria-labelledby="import-heading">
      <h2 id="import-heading">Devices on this server</h2>
      <p>Choose which UPS devices to keep in the list when they’re unplugged. This won’t change how NUT monitors them.</p>
      {offerFormats && inventory?.length === 0 && !saved && <DateTimeSettings setup />}
      {loading && <p role="status"><Spinner aria-hidden="true" />Looking for devices on the local NUT server…</p>}
      {error && <p className="feedback-error" role="alert">{error}</p>}
      {review?.devices.length === 0 && <p role="status">NUT hasn’t reported any devices. Check the UPS monitor, then select Scan again.</p>}
      {review && review.devices.length > 0 && <form className="nut-import" onSubmit={event => void save(event)}>
        <fieldset disabled={saving}>
          <legend>Select devices to save</legend>
          {review.devices.map(device => {
            const name = displayName(device.id, names)
            const hardware = [device.manufacturer, device.model, device.driver].filter(Boolean).join(' / ')
            return <label className="import-device" key={device.id}>
              <Check checked={selected.includes(device.id)} onCheckedChange={checked => {
                setSelected(previous => checked ? [...previous, device.id] : previous.filter(id => id !== device.id))
              }} />
              <span>
                <strong>{name}</strong>
                {name !== device.id && <small>NUT identifier <code>{device.id}</code></small>}
                {hardware && <small>{hardware}</small>}
                {recorded.has(device.id) && <small>Already saved</small>}
              </span>
            </label>
          })}
        </fieldset>
        <Button type="submit" className="action" disabled={saving || selected.length === 0}>
          {saving ? 'Saving…' : 'Save selected devices'}
        </Button>
      </form>}
      {saved > 0 && <>
        <Confirmation>{saved === 1 ? '1 UPS saved to inventory.' : `${saved} UPS devices saved to inventory.`}</Confirmation>
        <Button className="action" type="button" onClick={onInventory}>View UPS devices</Button>
      </>}
      {!loading && <Button variant="ghost" className="secondary-action" type="button" disabled={saving} onClick={scanAgain}>Scan again</Button>}
    </section>
  </>
}
