import { Timestamp } from './DateTime'
import type { ShutdownStates } from './operations'
import { markersFor, thresholdLabel } from './ShutdownMarkers'

const labels = {
  online: 'Online', back: 'Back online', sent: 'Shutdown sent',
  'offline-after-shutdown': 'Offline after shutdown', unreachable: 'Unreachable', unknown: 'Unknown',
}
export type Availability = { state: keyof typeof labels; lastSeen?: string; checked?: string }

export function NetworkState({ value }: { value?: Availability }) {
  const state = value && Object.hasOwn(labels, value.state) ? value.state : 'unknown'
  return <span className="network-state" data-state={state}>{labels[state]}</span>
}

export default function ProtectedStatus({ states, ups }: { states: ShutdownStates; ups: string }) {
  const rows = markersFor(states, ups)
  if (!rows.length) return null
  const count = rows.filter(({ name }) => ['online', 'back'].includes(states[name].availability?.state ?? '')).length
  return <section className="recent protected-status" aria-labelledby="protected-heading">
    <div className="section-heading">
      <h2 id="protected-heading">Protected devices</h2>
      <strong aria-live="polite">{count} of {rows.length} reachable</strong>
    </div>
    <ul>{rows.map(row => {
      const status = states[row.name].availability
      return <li key={row.name}>
        <bdi>{row.name}</bdi>
        <NetworkState value={status} />
        <span>{thresholdLabel(row)}</span>
        <small>{status?.lastSeen ? <>Last seen <Timestamp value={status.lastSeen} /></> : status?.checked ? 'No reply yet' : 'Waiting for first check'}</small>
      </li>
    })}</ul>
    <p>Checks ping or the SSH port for devices with automatic shutdown on. A reply doesn’t tell you whether services are ready.</p>
  </section>
}
