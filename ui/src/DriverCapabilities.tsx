import { TimingDetails } from './ShutdownTiming'
import type { Device } from './telemetry'
import { useEffect, useState } from 'react'
import EditDialog from './EditDialog'
import { jsonRequest, requestMessage } from './api'

const meanings: Record<string, string> = {
  'load.off': 'Cut power to connected equipment', 'load.on': 'Restore output power',
  'load.off.delay': 'Cut output power after a delay', 'load.on.delay': 'Restore output power after a delay',
  'shutdown.return': 'Turn off output until utility power returns', 'shutdown.stayoff': 'Turn off output and stay off',
  'shutdown.stop': 'Cancel a pending UPS shutdown', 'beeper.mute': 'Silence the present alarm',
  'beeper.enable': 'Enable audible alarms', 'beeper.disable': 'Disable audible alarms', 'beeper.toggle': 'Switch audible alarms on or off',
  'test.battery.start': 'Start a battery test', 'test.battery.start.quick': 'Start a short battery test',
  'test.battery.start.deep': 'Start a deep battery test', 'test.battery.stop': 'Stop the battery test',
  'test.panel.start': 'Test the front panel', 'test.panel.stop': 'End the front panel test',
}

type Capabilities = { commands: string[]; settings: string[] }
type Reply = { ready: boolean; message: string; capabilities?: Capabilities }

export default function DriverCapabilities({ id, name, device, close }: { device?: Device; id: string; name: string; close: () => void }) {
  const [data, setData] = useState<Capabilities>()
  const [error, setError] = useState('')
  useEffect(() => {
    const request = new AbortController()
    const failure = 'Could not read driver capabilities. Check the UPS connection and try again.'
    void jsonRequest<Reply>('/api/v1/ups-setup/capabilities?id=' + encodeURIComponent(id), failure, { signal: request.signal })
      .then(result => {
        if (request.signal.aborted) return
        if (!result.ready || !result.capabilities) setError(result.message || failure)
        else setData(result.capabilities)
      }).catch(reason => { if (!request.signal.aborted) setError(requestMessage(reason, failure)) })
    return () => request.abort()
  }, [id])

  return <EditDialog title="Supported features" close={close}>
    <p>{name} · <code translate="no">{id}</code></p>
    <TimingDetails device={device} />
    <p>These are the standard controls NUT reports for this UPS. This list is read-only. Opening it sends no device commands.</p>
    {error && <p role="alert" className="setup-failure">{error}</p>}
    {!error && !data && <p role="status">Reading the driver’s capabilities…</p>}
    {data && (['commands', 'settings'] as const).map(kind => <section key={kind}>
      <h3>{kind === 'commands' ? 'Supported commands' : 'Writable settings'}</h3>
      {data[kind].length ? <ul>{data[kind].map(key => <li key={key}><code translate="no">{key}</code>{meanings[key] && <> · {meanings[key]}</>}</li>)}</ul> : <p>None recognized.</p>}
    </section>)}
  </EditDialog>
}
