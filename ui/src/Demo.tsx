import { TextField } from '@radix-ui/themes'
import { useState } from 'react'
import { csvURL } from './csv'
import { Timestamp } from './DateTime'
import WorkspaceTabs from './WorkspaceTabs'
import { shutdownTabs } from './navigation'
import { connectionLabel, powerLabel, type useTelemetry } from './telemetry'

// Only use the simulator's event stream. Management APIs belong to installed systems.
export default function Demo({ section, telemetry, select }: {
  section: string; telemetry: ReturnType<typeof useTelemetry>; select: (name: string) => void
}) {
  const [filter, setFilter] = useState('')
  const { snapshot, connection, journal } = telemetry
  const devices = connection === 'connected' && snapshot?.quality === 'fresh' ? snapshot.devices : []
  const events = journal.filter(event => [event.device, event.message].join(' ').toLowerCase().includes(filter.trim().toLowerCase()))
  if (shutdownTabs.includes(section)) return <WorkspaceTabs title="Shutdown" tabs={shutdownTabs} section={section} select={select}>
    <section className="notice ups-setup">
      <h2>{section === 'This server' ? 'Server protection' : 'Automatic shutdown'}</h2>
      <p>{section === 'This server' ? 'On an installed system, NUT can shut down this server when the UPS battery runs low.' :
        'On an installed system, choose a UPS and shutdown threshold for each device.'} The simulator never sends commands.</p>
    </section>
  </WorkspaceTabs>
  return <>
    <div className="heading">
      <h1>{section}</h1>
      {section === 'History' && <a download="poweracorn-session.csv" href={csvURL([
        ['Time', 'UPS', 'Event'], ...events.map(e => [String(e.time), e.device ?? '', e.message]),
      ])}>Export CSV</a>}
    </div>
    {section === 'UPS devices' || section === 'Troubleshooting' ? <section className="notice ups-setup">
      <h2>{section === 'UPS devices' ? 'Simulated UPS devices' : 'Simulator connection'}</h2>
      <p>{connection === 'connected' ? 'Connected' : connectionLabel[connection]}</p>
      {devices.map(device => <p key={device.id}><strong>{device.id}</strong> · {powerLabel(device)}</p>)}
      {!devices.length && <p>Waiting for fresh readings.</p>}
    </section> : <section className="recent">
      <h2>{section === 'History' ? 'Events this session' : 'Recent alerts'}</h2>
      <label>Filter events<TextField.Root type="search" value={filter} onChange={event => setFilter(event.target.value)} /></label>
      {events.length ? <ol>{events.map((event, index) => <li key={index}>
        <Timestamp value={event.time} /><span>{event.device && event.device + ' · '}{event.message}</span>
      </li>)}</ol> : <p>{filter ? 'No matching events.' : 'No events since you opened the monitor.'}</p>}
    </section>}
  </>
}
