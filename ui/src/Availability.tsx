import { Timestamp } from './DateTime'
import type { ShutdownStates } from './operations'
import { markersFor, thresholdLabel } from './ShutdownMarkers'

const labels = {
  online: 'Online', 'last-seen': 'Last seen', back: 'Back online', sent: 'Shutdown sent',
  'offline-after-shutdown': 'Offline after shutdown', unreachable: 'Unreachable', unknown: 'Unknown',
}
export type Availability = { state: keyof typeof labels; lastSeen?: string; seenSeconds?: number; checked?: string }

function elapsed(seconds: number) {
  if (seconds < 60) return 'less than a minute ago'
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return minutes + ' min ago'
  if (minutes < 1440) return Math.floor(minutes / 60) + ' hr ago'
  const days = Math.floor(minutes / 1440)
  return days === 1 ? '1 day ago' : days + ' days ago'
}

export function NetworkState({ value }: { value?: Availability }) {
  const state = value && Object.hasOwn(labels, value.state) ? value.state : 'unknown'
  return <span className="network-state" data-state={state}>{labels[state]}
    {state === 'last-seen' && value?.seenSeconds !== undefined && ' ' + elapsed(value.seenSeconds)}
  </span>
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
        <span>Shuts down {thresholdLabel(row, true)}</span>
        <small>{status?.lastSeen ? <>{status.state !== 'last-seen' && 'Last seen '}<Timestamp value={status.lastSeen} /></> : status?.checked ? 'No reply yet' : 'Waiting for first check'}</small>
      </li>
    })}</ul>
    <p>Only recent replies count as reachable. If a device blocks ping, PowerAcorn checks its SSH port less often. A reply doesn’t mean its services are ready.</p>
  </section>
}
