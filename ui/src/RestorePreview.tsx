import { Button } from '@radix-ui/themes'
import { Timestamp } from './DateTime'
import { condition, thresholdFor } from './DeviceShutdown'
import type { InventoryDevice } from './NUTImport'
import { backupSources, type Backup, type Operations } from './operations'
import { eventNames } from './powerEvents'
import { displayName, type UPSNames } from './telemetry'

export function RestorePreview({ backup, current, names, inventory }: {
  backup: Backup; current: Operations; names: UPSNames; inventory: InventoryDevice[]
}) {
  const next = backup.settings
  const merged = { ...backup.names, ...names }
  const removed = Object.keys(current.devices).filter(name => !Object.hasOwn(next.devices, name))
  const lostDates = Object.keys(current.batteries).filter(id => !Object.hasOwn(next.batteries, id))
  const alerts = next.notifications.map(kind => Object.hasOwn(eventNames, kind) ? eventNames[kind as keyof typeof eventNames] : kind)
  return <section className="restore-preview">
    <h3>What will change</h3>
    <dl className="wizard-summary">
      {backupSources(backup).map(id => {
        const dates = next.batteries[id]
        return <div key={'ups-' + id}>
          <dt>{displayName(id, merged)}{merged[id] && ' · ' + id}</dt>
          <dd>{Object.hasOwn(names, id) ? 'Keep local name' : backup.names?.[id] ? 'Restore name' : 'Keep identifier'}
            {inventory.some(d => d.id === id) ? ' · Keep saved UPS' : backup.inventory?.some(d => d.id === id) && ' · Add to saved UPS devices'}
            {dates?.installed && <div>Installed · <Timestamp value={dates.installed} kind="calendar" /></div>}
            {dates?.review && <div>Review · <Timestamp value={dates.review} kind="calendar" /></div>}
          </dd>
        </div>
      })}
      {Object.entries(next.devices).map(([name, device]) => <div key={'device-' + name}>
        <dt>{Object.hasOwn(current.devices, name) ? 'Replace' : 'Add'} {name}</dt>
        <dd>{device.address} · {displayName(device.ups, merged)}
          <div>{device.adapter === 'ssh' ? condition(thresholdFor(next, name)) : 'Uses its own NUT client'}</div>
        </dd>
      </div>)}
      {!!removed.length && <div><dt>Remove devices</dt><dd className="caution">{removed.join(', ')}</dd></div>}
      {!!lostDates.length && <div><dt>Clear service dates</dt><dd className="caution">{lostDates.map(id => displayName(id, names)).join(', ')}</dd></div>}
      <div><dt>Recent alerts</dt><dd>{alerts.join(', ') || 'Hide all events'}</dd></div>
    </dl>
    <small>This file doesn’t restore passwords, email delivery, history or NUT configuration.</small>
  </section>
}

export function RestoreChecklist({ settings, navigate }: { settings: Operations; navigate: (section: string) => void }) {
  const ssh = Object.values(settings.devices).some(d => d.adapter === 'ssh')
  const steps = [
    ['UPS monitor', 'Check that each UPS has current readings.'],
    ['This server', 'Check which UPS powers this server and review server protection.'],
    ...(ssh ? [['Other devices', 'Automatic shutdown is off. Enter missing passwords, test each connection and turn shutdown back on when ready.']] : []),
    ['Alerts', 'Check email delivery and send a test email if you use alerts.'],
  ]
  return <section className="restore-checklist">
    <h3>After restoring</h3>
    <ol>{steps.map(([page, step]) => <li key={page}>
      <Button className="secondary-action" onClick={() => navigate(page)}>{page}</Button> {step}
    </li>)}</ol>
  </section>
}
