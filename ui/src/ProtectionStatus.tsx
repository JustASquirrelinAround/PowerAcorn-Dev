import Help from './Help'
import { Button } from '@radix-ui/themes'
import { Collapsible } from 'radix-ui'
import { ChevronRightIcon } from '@radix-ui/react-icons'
import Secondary from './Secondary'
import { useEffect, useRef, useState } from 'react'
import { jsonRequest } from './api'
import { serviceLabel, shutdownState, type ServiceStatus } from './serviceHealth'
import { toast } from 'sonner'
import { SetupTasks, useChecklistVisibility } from './SetupChecklist'
import SystemShutdown, { RetireMonitor, ShutdownHelp } from './SystemShutdown'
import { displayName, type UPSNames } from './telemetry'

type Health = ServiceStatus['setup']
type Navigate = (section: string) => void

function useShutdownStatus() {
  const [health, setHealth] = useState<Health>()
  const [checking, setChecking] = useState(true)
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    let request: AbortController
    let stopped = false
    let timer: number
    async function refresh() {
      request = new AbortController()
      const timeout = window.setTimeout(() => request.abort(), 12000)
      const result = await jsonRequest<ServiceStatus>('/api/v1/diagnostics/status', 'Diagnostics unavailable',
        { signal: request.signal }).catch(() => undefined)
      window.clearTimeout(timeout)
      if (stopped) return
      setHealth(result?.setup)
      setChecking(false)
      timer = window.setTimeout(refresh, 60000)
    }
    void refresh()
    return () => { stopped = true; request.abort(); window.clearTimeout(timer) }
  }, [revision])
  return { health, state: checking ? 'Checking…' : shutdownState(health), refresh: () => {
    setChecking(true)
    setHealth(undefined)
    setRevision(value => value + 1)
  } }
}

export function ProtectionSummary({ navigate, ups, name }: { navigate: Navigate; ups: string; name: string }) {
  const { state } = useShutdownStatus()
  const { visible, change } = useChecklistVisibility()
  const shortcut = useRef<HTMLButtonElement>(null)
  return <Collapsible.Root className="setup-summary">
    <div>
      <span>Server protection · <strong>{state}</strong></span>
      <Button ref={shortcut} variant="ghost" className="text-action" onClick={() => navigate('This server')}>
        {state === 'Off' ? 'Set up' : 'Review'}
      </Button>
      {visible && <Collapsible.Trigger>Setup checklist<ChevronRightIcon aria-hidden="true" /></Collapsible.Trigger>}
    </div>
    {visible && <Collapsible.Content>
      <SetupTasks navigate={navigate} shutdown={state} ups={ups} name={name} hide={() => {
        change(false)
        shortcut.current?.focus({ preventScroll: true })
        toast.success('Checklist hidden. Show it again in Settings → Preferences.')
      }} />
    </Collapsible.Content>}
  </Collapsible.Root>
}

export function ShutdownPage({ names, navigate }: { names: UPSNames; navigate: Navigate }) {
  const { state, health, refresh } = useShutdownStatus()
  const [open, setOpen] = useState(false)
  const [retiring, setRetiring] = useState<string>()
  const [sharing, setSharing] = useState(false)
  const diagnostics = () => navigate('Troubleshooting')
  const recovery = health?.setup === 'interrupted' || health?.changePending || health?.resetPending
  return <>
    <section className="notice ups-setup ups-wizard">
      <h2>Server protection · {state}</h2>
      <p>When the battery runs low, NUT can shut down this server even if PowerAcorn stops.</p>
      {health?.supply && <p>Power source · <strong>{displayName(health.supply, names)}</strong></p>}
      {state === 'Off' && <p>This server may lose power without shutting down if the battery runs out.</p>}
      {state === 'Needs review' && <p className="caution">Check the NUT settings before relying on server protection.</p>}
      {state === 'Unknown' && <p>PowerAcorn couldn’t verify NUT.</p>}
      <div className="action-row">
        {recovery ? <Button className="action" onClick={() => navigate('Add a UPS')}>Resume UPS setup</Button>
          : health && (health.nativePending || (!health.supply && health.monitor !== 'active')) &&
            <Button className="action" onClick={() => setOpen(true)}>Turn on server protection</Button>}
        {state === 'Off' && health?.supply && health.monitor === 'inactive' && health.monitorBoot === 'disabled' && health.logins === 0 &&
          <Button className="secondary-action" onClick={() => setRetiring(health.supply)}>Remove inactive shutdown rule</Button>}
        {health?.supply && !recovery && <Button type="button" className="secondary-action" onClick={() => setSharing(true)}>NUT sharing</Button>}
        {(state === 'Needs review' || state === 'Unknown' || health?.monitor === 'failed' || health?.server === 'failed') &&
          <Button variant="ghost" className="text-action" onClick={diagnostics}>Open Troubleshooting</Button>}
      </div>
      <Help title="Verify server protection">
        {health && <p>Start at boot · {serviceLabel(health.monitorBoot)}<br />Shutdown rules · {serviceLabel(health.primary)}</p>}
        <p>Live readings confirm communication with the UPS. Server protection depends on the NUT shutdown monitor (upsmon).</p>
        <p>Check the identifier of the UPS that actually powers this host in <code>ups.conf</code> against a positive-power primary or master entry in <code>upsmon.conf</code>. Confirm the monitor can log in and the host starts it after reboot. The login count includes all NUT clients. Never count an unrelated UPS as a redundant supply.</p>
        <p>Check that the local server and every driver return after a planned reboot. Some distributions start drivers through a NUT enumerator, so the boot setting alone is inconclusive.</p>
        <p>PowerAcorn checks for simple local rules. A match alone cannot verify credentials, power requirements or emergency shutdown. Test protection independently in an isolated environment.</p>
      </Help>
      {health?.supply && <ShutdownHelp />}
    </section>
    {retiring && <RetireMonitor supply={retiring} name={displayName(retiring, names)} close={() => setRetiring(undefined)}
      saved={message => { setRetiring(undefined); refresh(); toast.success(message) }} />}
    {sharing && health?.supply && <Secondary ups={health.supply} close={() => setSharing(false)} />}
    {open && <SystemShutdown names={names} close={() => { setOpen(false); refresh() }} diagnostics={diagnostics} />}
  </>
}
