import ProtectedStatus from './Availability'
import { Badge, Button } from '@radix-ui/themes'
import { useState } from 'react'
import { pendingSetup } from './SetupRecovery'
import { ProtectionSummary, useShutdownStatus } from './ProtectionStatus'
import { useShutdownMarkers } from './ShutdownMarkers'
import UPSReadings from './UPSReadings'
import { NUTConnectionHelp } from './Help'
import { connectionLabel, displayName, needsNUTHelp, powerLabel, snapshotLabel, waitingForUPS, type UPSNames, type useTelemetry } from './telemetry'

import { Timestamp } from './DateTime'

export default function Monitor({ navigate, telemetry, names, guest, signInURL, onSetup, onHistory, onDiagnostics }: {
  telemetry: ReturnType<typeof useTelemetry>
  names: UPSNames
  navigate?: (name: string) => void
  guest: boolean
  signInURL?: string
  onSetup?: () => void
  onHistory?: () => void
  onDiagnostics?: () => void
}) {
  const { snapshot, connection, lastSample, lastPower, journal } = telemetry
  const [selected, setSelected] = useState('')
  const restricted = connection === 'denied' || connection === 'expired'
  const current = connection === 'connected' && snapshot?.quality === 'fresh'
  const devices = current ? snapshot.devices : []
  const device = devices.find(item => item.id === selected) ?? devices.find(item => !item.quality) ?? devices[0]
  const shutdown = useShutdownMarkers(!!navigate && !guest && !restricted && !!device && !device.quality && !device.remote)
  const admin = navigate && !guest && !restricted
  const protection = useShutdownStatus(!!admin)
  const recovering = admin && (pendingSetup(protection.health) || protection.health?.nativePending)
  const firstUPS = waitingForUPS(telemetry)
  const status = restricted ? connectionLabel[connection] : firstUPS ? 'Waiting for UPS' :
    connection === 'connected' ? snapshotLabel(snapshot) : connectionLabel[connection]
  const live = current && !!device && devices.every(item => !item.quality)
  const previous = Array.from(lastPower).filter(([id]) => !device || (!guest && device.quality && device.id === id))
  const previousPower = !restricted && previous.length > 0 && (
    <section className="previous-power" aria-labelledby="previous-heading">
      <h3 id="previous-heading">Last known power</h3>
      <dl>{previous.map(([id, last]) => (
        <div key={id} className="last-power">
          <dt>{displayName(id, names)}</dt>
          <dd>{last.label}<Timestamp value={last.time} /></dd>
        </div>
      ))}</dl>
    </section>
  )

  const unavailable = connection === 'invalid' ? 'Couldn’t read the latest update. Waiting for the next one.' :
    connection === 'disconnected' ? 'Connection to PowerAcorn lost. Reconnecting…' :
    connection === 'delayed' ? 'The next update is late. Waiting for fresh readings.' :
    snapshot?.quality === 'stale' ? 'The last readings are out of date. Waiting for fresh readings.' :
    snapshot?.source === 'simulation' ? 'Readings will reappear when the simulator resumes reporting them.' :
    'Waiting for Network UPS Tools (NUT) to resume reporting.'

  const diagnostics = !guest && telemetry.hasSeenUPS && onDiagnostics && (
    <Button variant="ghost" type="button" className="text-action" onClick={onDiagnostics}>Check shutdown protection in Troubleshooting</Button>
  )

  return (
    <>
      <div className="heading">
        <h1>UPS monitor</h1>
        <div className="metadata">
          <Badge className={live ? 'status current' : 'status'} role="status">{live && navigate ? 'Live' : status}</Badge>
          {lastSample && !restricted && <p>{live && navigate ? 'Updated' : 'Last successful check'} <Timestamp value={lastSample} /></p>}
        </div>
      </div>

      {admin && <ProtectionSummary status={protection} navigate={navigate} names={names} ups={device && !device.quality ? device.id : undefined} />}
      {device ? (
        <div className="workspace">
          {devices.length > 1 && <section className="devices" aria-label="Device selection">
            <h2>Devices <span>{devices.length}</span></h2>
            <div className="choices">
              {devices.map(item => (
                <Button variant="ghost" type="button" key={item.id} aria-pressed={item.id === device.id} onClick={() => setSelected(item.id)}>
                  <i className="unit-icon" aria-hidden="true" />
                  <span><b>{displayName(item.id, names)}</b><small>{item.remote && 'Remote NUT · '}{powerLabel(item)}</small></span>
                </Button>
              ))}
            </div>
          </section>}
          {device.quality ? <section className="notice ups-setup" aria-label="Selected UPS readings">
            <h2>{displayName(device.id, names)}</h2>
            <p>{powerLabel(device)}</p>
            <p>Waiting for NUT to resume reporting.</p>
            {previousPower}
            {!guest && <NUTConnectionHelp remote={device.remote} />}
            {diagnostics}
          </section> : <UPSReadings key={device.id} device={device} name={displayName(device.id, names)} guest={guest} shutdown={shutdown} />}
        </div>
      ) : recovering ? null : (
        <section className="notice ups-setup">
          {connection === 'expired' && signInURL ? (
            <><h2>Sign in again</h2><p>Your session has ended. Sign in again to restore access.</p>
              <a href={signInURL}>Return to sign in</a>
            </>
          ) : restricted ? (
            <><h2>UPS readings are restricted</h2><p>Ask your PowerAcorn administrator for monitor access.</p></>
          ) : guest && (firstUPS || (current && !device)) ? (
            <><h2>No UPS readings yet</h2><p>{signInURL ? 'Sign in to set up a UPS or check the connection.' :
              'Use the HTTPS dashboard to set up a UPS or check the connection.'}</p></>
          ) : firstUPS ? (
            <><h2>Connect your first UPS</h2><p>Connect the UPS data cable to this server. If Network UPS Tools (NUT) is already set up, check the connection first.</p>
              {onSetup && <Button type="button" className="action" onClick={onSetup}>Add a UPS</Button>}
              <NUTConnectionHelp />
            </>
          ) : current ? (
            <><h2>No UPS devices found</h2><p>PowerAcorn reached the local NUT server. Check that it can see a connected UPS.</p><NUTConnectionHelp />{diagnostics}</>
          ) : connection === 'connecting' || (connection === 'connected' && snapshot?.quality === 'waiting') ? (
            <h2>Waiting for readings</h2>
          ) : (
            <><h2>UPS readings unavailable</h2>
              <p>{unavailable}</p>
              {previousPower}
              {!guest && needsNUTHelp(telemetry) && <NUTConnectionHelp />}
              {diagnostics}
            </>
          )}
        </section>
      )}

      {shutdown && device && <ProtectedStatus states={shutdown} ups={device.id} />}

      {!restricted && !guest && (
        <div>
          {(journal.length > 0 || onHistory) && (
            <section className="recent">
              <div className="section-heading">
                <h2>{onHistory ? 'Recent events this session' : 'Recent events'}</h2>
                {onHistory && <Button variant="ghost" type="button" className="text-action" onClick={onHistory}>{snapshot?.source === 'simulation' ? 'View session history' : 'View saved history'}</Button>}
              </div>
              {journal.length > 0 && <ol>{journal.map((event, index) => (
                <li key={`${event.time}-${event.device ?? ''}-${event.message}-${index}`}>
                  <Timestamp value={event.time} kind="clock" />
                  <span>{event.device && <>{displayName(event.device, names)} · </>}{event.message}</span>
                </li>
              ))}</ol>}
              {journal.length === 0 && <p>No events since you opened the monitor.</p>}
            </section>
          )}
        </div>
      )}
    </>
  )
}
