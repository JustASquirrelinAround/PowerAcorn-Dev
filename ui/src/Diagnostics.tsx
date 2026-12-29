import RefreshButton from './RefreshButton'
import { Badge, Button, Spinner } from '@radix-ui/themes'
import { Fragment, useEffect, useState } from 'react'
import { jsonRequest } from './api'
import type { PowerEvent } from './powerEvents'
import { Timestamp } from './DateTime'
import Help, { NUTConnectionHelp } from './Help'
import { serviceLabel, shutdownState, type ServiceStatus } from './serviceHealth'
import { ConfigurationWarning, pendingSetup } from './SetupRecovery'
import { connectionLabel, displayName, needsNUTHelp, powerLabel, priorityStatus, snapshotLabel, waitingForUPS, type UPSNames, type useTelemetry } from './telemetry'

type Telemetry = ReturnType<typeof useTelemetry>

export default function Diagnostics({ names, telemetry, onSetup, onShutdown }: { names: UPSNames; telemetry: Telemetry; onSetup: () => void; onShutdown: () => void }) {
  const { connection, snapshot, lastSample } = telemetry
  const [recent, setRecent] = useState<PowerEvent[]>()
  const [services, setServices] = useState<ServiceStatus>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [refresh, setRefresh] = useState(0)

  useEffect(() => {
    const request = new AbortController()
    setRecent(undefined)
    void jsonRequest<PowerEvent[]>('/api/v1/history', 'History unavailable.', { signal: request.signal })
      .then(events => { if (!request.signal.aborted) setRecent(events.slice(0, 25)) })
      .catch(() => { if (!request.signal.aborted) setRecent(undefined) })
    void jsonRequest<ServiceStatus>('/api/v1/diagnostics/status', 'Could not check service status.', { signal: request.signal })
      .then(result => { if (!request.signal.aborted) { setServices(result); setError(false) } })
      .catch(() => { if (!request.signal.aborted) { setServices(undefined); setError(true) } })
      .finally(() => { if (!request.signal.aborted) setLoading(false) })
    return () => request.abort()
  }, [refresh])

  const firstUPS = waitingForUPS(telemetry)
  const connectionStatus = firstUPS ? 'Waiting for UPS' : connection === 'connected' ? snapshotLabel(snapshot) : connectionLabel[connection]
  const current = connection === 'connected' && snapshot?.source === 'nut' && snapshot.quality === 'fresh'
  const remote = current && snapshot.devices.some(device => device.remote)
  const health = services?.setup
  const shutdown = shutdownState(health)
  const interrupted = pendingSetup(health)
  const issues: string[] = []
  if (interrupted) issues.push(interrupted)
  if (firstUPS && !interrupted) issues.push('Connect a UPS to start monitoring.')
  else if (!firstUPS && (!current || !snapshot.devices.length)) issues.push('Some UPS readings are unavailable.')
  if (current) {
    for (const device of snapshot.devices) {
      if (device.quality) {
        issues.push(displayName(device.id, names) + (device.remote
          ? ' · No current readings. Check the network connection and NUT on the remote server.'
          : ' · No current readings. Check the UPS data cable and its driver. Leave the power cord plugged in.'))
        continue
      }
      const flags = device.flags?.split(/\s+/) ?? []
      if (device.state !== 'online' || priorityStatus(flags) || flags.includes('LB')) {
        const status = flags.includes('LB') && device.state === 'online' && !priorityStatus(flags) ? 'Low battery' : powerLabel(device)
        issues.push(displayName(device.id, names) + ' · ' + status)
      }
    }
  }
  if (error) issues.push('Could not check service status. Try refreshing.')
  if (services) {
    if (shutdown === 'Off') issues.push('Server protection is off. This server may lose power if the battery runs out.')
    if (shutdown === 'Unknown') issues.push('Couldn’t verify server protection on this server.')
    if (shutdown === 'Needs review' && !interrupted) issues.push('Review the shutdown settings for this server.')
    if (services.history !== 'recording') issues.push('Power-event history · ' + serviceLabel(services.history))
    if (services.automation !== 'reachable') issues.push('Alerts and device checks · ' + serviceLabel(services.automation))
    if (!health) issues.push('The UPS setup service is unavailable.')
    if (health && health.server !== 'active') issues.push('UPS service · ' + serviceLabel(health.server))
    for (const driver of health?.drivers ?? []) {
      if (driver.state !== 'active') issues.push(displayName(driver.id, names) + ' · USB driver · ' + serviceLabel(driver.state))
    }

    const bootProblem = (value?: string) => ['disabled', 'masked', 'enabled-runtime', 'unknown'].includes(value ?? '')
    if (bootProblem(health?.serverBoot) || health?.drivers?.some(driver => bootProblem(driver.boot))) issues.push('Check which UPS services start at boot.')
    if (services.certificateExpires && Date.parse(services.certificateExpires) <= Date.now()) issues.push('The HTTPS certificate has expired.')
  }
  const guidance = [
    interrupted && 'Select Resume UPS setup to review the previous settings before making any other changes.',
    !interrupted && shutdown === 'Off' && 'Check which UPS powers this server before turning on protection.',
    health && health.server !== 'active' && 'Check that the local NUT server (nut-server.service) is running, then refresh service status.',
    !firstUPS && !current && 'Check the USB cable and NUT service first. Wait for current readings before changing settings.',
    health?.drivers?.some(d => d.state !== 'active') && 'Check USB permissions and reconnect the data cable. Keep the UPS power outlets on.',
    services?.automation === 'unreachable' && 'SSH shutdown and email alerts need the automation service. Check poweracorn-automation.service on the Linux server.',
    services && services.history !== 'recording' && 'Check free disk space on the server, then check the automation service log for recording errors.',
    services?.certificateExpires && Date.parse(services.certificateExpires) <= Date.now() && 'Check the date and time on the server. If they’re correct, check the renewal timer (poweracorn-certificate.timer).',
  ].filter((line): line is string => Boolean(line))
  const report = {
    shutdown, guidance, history: recent?.map(({ at, device, kind }) => ({ at, device, kind })) ?? 'unavailable',
    createdAt: new Date().toISOString(), server: '127.0.0.1:3493', status: connectionStatus, lastSample, services,
    devices: current ? snapshot.devices.map(({ id, state, quality, details, flags, charge, runtimeSeconds, loadPercent }) => ({ id, state, quality, flags, charge, runtimeSeconds, loadPercent, driver: details?.['driver.name'] })) : [],
  }
  return <>
    <div className="heading">
      <h1>Troubleshooting</h1>
      <RefreshButton label="Refresh service status" disabled={loading} onClick={() => {
        setLoading(true)
        setServices(undefined)
        setError(false)
        setRefresh(value => value + 1)
      }} />
    </div>
    <section className="notice ups-setup diagnostic-summary" data-warning={!loading && issues.length > 0}>
      <h2 aria-live="polite">{loading ? 'Checking services…' : issues.length ? 'Needs attention' : 'No issues detected in the checks we ran'}</h2>
      {!loading && issues.length === 1 && <p>{issues[0]}</p>}
      {!loading && issues.length > 1 && <ul>{issues.map((issue, index) => <li key={index}>{issue}</li>)}</ul>}
      <div className="action-row">
        {(firstUPS || interrupted) && <Button className="action" onClick={onSetup}>{interrupted ? 'Resume UPS setup' : 'Add a UPS'}</Button>}
        {services && !interrupted && <Button className="secondary-action" variant="ghost" onClick={onShutdown}>Review server protection</Button>}
        <a download="poweracorn-diagnostics.json" href={'data:application/json;charset=utf-8,' + encodeURIComponent(JSON.stringify(report, null, 2))}>Download diagnostics summary</a>
      </div>
      {guidance.length === 1 && <p>{guidance[0]}</p>}
      {guidance.length > 1 && <><h3>What to check next</h3><ul>{guidance.map(line => <li key={line}>{line}</li>)}</ul></>}
      <ConfigurationWarning health={health} />
      {needsNUTHelp(telemetry) && <NUTConnectionHelp />}
      <Help title="Diagnostics file contents">
        <p>The JSON file contains the running build, service states, connection status, and current UPS identifiers, power states, and drivers when available. It includes battery readings, recovery steps and up to 25 recent event types with times. SSH commands and device login details are excluded. Review it before sharing.</p>
      </Help>
    </section>
    <Help title="Details">
      <div className="diagnostic-panels">
        <div className="diagnostic-column">
          <section className="notice ups-setup" aria-labelledby="nut-health">
            <h2 id="nut-health">{remote ? 'NUT monitoring' : 'Local NUT monitoring'}</h2>
            <dl className="wizard-summary">
              {remote && <><dt>Remote NUT</dt><dd>{snapshot.devices.find(device => device.remote)?.quality ? 'Unavailable' : 'Connected with mutual TLS'}</dd></>}
              <dt>{remote ? 'Local NUT endpoint' : 'NUT server'}</dt><dd><code translate="no">127.0.0.1:3493</code></dd>
              <dt>Readings</dt><dd><Badge role="status">{connectionStatus}</Badge></dd>
              <dt>Reporting UPS devices</dt><dd>{current ? snapshot.devices.filter(device => !device.quality).length : 'Unavailable'}</dd>
              <dt>Last successful check</dt><dd>{lastSample ? <Timestamp value={lastSample} /> : 'Waiting for the first reading'}</dd>
            </dl>
          </section>
          <section className="notice ups-setup" aria-labelledby="shutdown-health">
            <h2 id="shutdown-health">Server protection</h2>
            {services ? <dl className="wizard-summary">
              <dt>NUT monitor (upsmon)</dt><dd>{serviceLabel(services.setup?.monitor)}</dd>
              <dt>Start at boot</dt><dd>{serviceLabel(services.setup?.monitorBoot)}</dd>
              <dt>Shutdown rules for local UPS devices</dt><dd>{serviceLabel(services.setup?.primary)}</dd>
              {services.setup?.supply && <>
                <dt>Server power source</dt><dd>{names[services.setup.supply] && <strong>{names[services.setup.supply]} </strong>}<code>{services.setup.supply}</code></dd>
                <dt>NUT logins for this UPS</dt><dd>{services.setup.logins ?? 'Unknown'}</dd>
              </>}
            </dl> : <p>{loading ? 'Checking NUT…' : 'Monitor status unavailable.'}</p>}
            {services && services.setup?.monitor !== 'active' && <p className="caution">{services.setup?.monitor === 'inactive'
              ? 'Native NUT shutdown monitoring is inactive. This server may stay on until the battery runs out.' : 'PowerAcorn could not confirm that the native NUT shutdown monitor is running. Check upsmon on this host.'}</p>}
            {services?.setup?.monitor === 'active' && (services.setup.primary !== 'matched' || services.setup.monitorBoot !== 'enabled') &&
              <p className="caution">The monitor is running. Review the boot setting and local primary rules before relying on server protection.</p>}
          </section>
        </div>
        <section className="notice ups-setup">
          <h2>Service health</h2>
          <Help title="Service roles">
            <p>The UPS driver reads the hardware. The NUT server shares those readings. NUT shuts down this server independently of PowerAcorn.</p>
            <p>PowerAcorn automation handles SSH checks and email. The setup service checks and applies approved changes to local NUT settings.</p>
          </Help>
          {loading && <p role="status"><Spinner aria-hidden="true" />Checking services…</p>}
          {error && <p role="alert" className="feedback-error">Could not check service status. Try refreshing.</p>}
          {services && <dl className="wizard-summary">
            <dt>Alerts and device checks</dt><dd>{serviceLabel(services.automation)}</dd>
            <dt>Power-event history</dt><dd>{serviceLabel(services.history)}</dd>
            <dt>UPS setup service</dt><dd>{services.setup ? 'Reachable' : 'Unreachable'}</dd>
            <dt>Setup recovery</dt><dd>{serviceLabel(services.setup?.setup)}</dd>
            {services.setup?.configuration && <><dt>Managed NUT files</dt><dd>{serviceLabel(services.setup.configuration)}</dd></>}
            <dt>UPS service</dt><dd>{serviceLabel(services.setup?.server)}</dd>
            {services.setup?.serverBoot && <><dt>Start server at boot</dt><dd>{serviceLabel(services.setup.serverBoot)}</dd></>}
            {services.setup?.drivers?.map(driver => <Fragment key={driver.id}>
              <dt>USB driver <code>{driver.id}</code></dt><dd>{serviceLabel(driver.state)}</dd>
              <dt>Start <code>{driver.id}</code> at boot</dt><dd>{serviceLabel(driver.boot)}</dd>
            </Fragment>)}
            <dt>HTTPS certificate expiry</dt><dd>{services.certificateExpires ?
              <Timestamp value={services.certificateExpires} /> : 'Unknown'}</dd>
          </dl>}
          {services?.setup?.setup === 'interrupted' && <p className="caution">Setup was interrupted. Review recovery options under UPS devices → Add a UPS.</p>}
        </section>
      </div>
    </Help>
  </>
}
