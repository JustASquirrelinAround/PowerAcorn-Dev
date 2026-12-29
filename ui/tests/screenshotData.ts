// Examples for documentation only. All addresses, readings and events are synthetic.
export const now = '2026-12-23T17:46:14Z'
export function sample(onBattery: boolean) {
  return {
    source: 'nut', quality: 'fresh', sampledAt: now,
    devices: [{
      id: 'rack', state: onBattery ? 'on battery' : 'online', flags: onBattery ? 'OB DISCHRG' : 'OL',
      runtimeReferenceSeconds: 1620, runtimeSeconds: onBattery ? 1080 : 1620,
      charge: onBattery ? 82 : 100, loadPercent: 34, inputVolts: onBattery ? 0 : 120,
      details: { 'ups.model': 'UPS 1500', 'ups.test.result': 'Passed', 'driver.name': 'usbhid-ups' },
      readings: {
        'input.frequency': onBattery ? 0 : 60, 'input.transfer.low': 90,
        'output.voltage': 120.1, 'output.current': 2.4, 'ups.realpower': 292,
        'battery.voltage': 25.1, 'battery.voltage.nominal': 24, 'battery.runtime.low': 120,
      },
    }, { id: 'office', state: 'online', flags: 'OL', charge: 100, runtimeSeconds: 3600, loadPercent: 12 }],
  }
}

function device(ip: string, shutdown: string, minutes?: number) {
  return {
    address: ip, adapter: 'ssh', ups: 'rack', router: !minutes,
    threshold: minutes ? { trigger: 'runtime', limit: minutes } : { trigger: 'low-battery', limit: 0 },
    ssh: { ip, shutdown, port: 22, user: 'admin', fingerprint: 'SHA256:' + 'A'.repeat(43) },
  }
}

const devices = {
  NAS: device('192.168.1.20', 'sudo -S /usr/syno/sbin/synopoweroff', 5),
  Router: device('192.168.1.1', '/sbin/poweroff'),
  Desktop: device('192.168.1.30', 'sudo -n /sbin/poweroff', 10),
}

function timing(name: keyof typeof devices, minute: number, runtimeSeconds: number) {
  const observed = Date.UTC(2026, 11, 23, 15, minute)
  return { at: new Date(observed + 3000).toISOString(), target: name, command: devices[name].ssh.shutdown,
    timing: { ...devices[name].threshold, observed: new Date(observed).toISOString(),
      dispatch: new Date(observed + 1000).toISOString(), runtimeSeconds } }
}

const events = [
  { at: '14:00', kind: 'on_battery', outage: { id: 'first' }, charge: 100, runtimeSeconds: 1620 },
  { at: '14:10', kind: 'utility_restored', outage: { id: 'first', minCharge: 65, minRuntimeSeconds: 960 }, charge: 65, runtimeSeconds: 960 },
  { at: '15:00', kind: 'on_battery', outage: { id: 'second' }, charge: 100, runtimeSeconds: 1620 },
  { ...timing('Desktop', 16, 598), kind: 'shutdown_completed' },
  { ...timing('NAS', 20, 293), kind: 'shutdown_completed' },
  { at: '15:22', kind: 'low_battery', outage: { id: 'second' }, charge: 14, runtimeSeconds: 118 },
  { ...timing('Router', 22, 118), kind: 'shutdown_uncertain' },
  { at: '15:23', kind: 'utility_restored', outage: { id: 'second', minCharge: 12, minRuntimeSeconds: 95 }, charge: 12, runtimeSeconds: 95 },
].map((event, i) => ({ ...event, id: i + 1, device: 'rack', at: event.at.includes('T') ? event.at : '2026-12-23T' + event.at + ':00Z' })).reverse()

const readings = [100, 84, 65, 70, 74, 79, 83, 88, 92, 95, 98, 99, 100, 81, 62, 43, 22, 14, 20, 25, 32, 38, 44, 51, 58, 66, 73, 80, 86, 91, 97, 100]
  .map((charge, i) => ({ charge, at: new Date(Date.UTC(2026, 11, 23, 14, i * 5)).toISOString() }))

export function responses(version: string, revision: string): Record<string, unknown> {
  return {
    'ups-names': { rack: 'Server rack UPS', office: 'Office UPS' },
    'ups-inventory': [],
    'ups-setup/devices': { ready: true, identifier: 'rack', additional: ['office'] },
    'ups-setup/recover': { ready: true, health: { setup: 'clear' } },
    'operations-settings': { revision: '1', settings: {
      devices, shutdown: {}, recovery: {}, notifications: [],
      batteries: { rack: { installed: '2026-01-18', review: '2029-01-18' } },
    } },
    'protected-devices/shutdown': Object.fromEntries(Object.entries(devices).map(([name, d]) =>
      [name, { enabled: true, ups: d.ups, threshold: d.threshold, availability: { state: "online", lastSeen: now } }])),
    'diagnostics/status': { automation: 'reachable', history: 'recording', setup: {
      setup: 'clear', server: 'active', serverBoot: 'enabled', monitor: 'inactive', monitorBoot: 'disabled',
      drivers: ['rack', 'office'].map(id => ({ id, state: 'active', boot: 'generated' })),
    } },
    'notifications/mail': { state: 'disabled', revision: '1' },
    'integration-token': { active: false },
    'system/update-status': { automatic: true, beta: version.startsWith('0.') },
    'system/http-monitor': { address: '', state: 'off', revision: 0 },
    'system/monitor-access': { requireSignIn: false, revision: 0 },
    'system/build': { version, revision, architecture: 'linux/amd64', distribution: 'Debian GNU/Linux 13', toolchain: 'go1.27.5' },
    'access/sessions': [{ id: 'current', current: true, address: '192.168.1.10', created: now, active: now }],
    'access/activity': [{ action: 'sign-in', address: '192.168.1.10', actor: 'administrator', success: true, at: now }],
    history: events,
    'history/samples': { device: 'rack', devices: ['rack'], days: 1, retentionDays: 1, readings },
  }
}
