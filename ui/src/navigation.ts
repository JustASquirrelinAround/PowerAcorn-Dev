export const monitor = 'UPS monitor'
export const primary = [monitor, 'History', 'Shutdown', 'UPS devices', 'Alerts', 'Troubleshooting']
export const settingsPages = ['Password and sign-ins', 'Sharing and access', 'Preferences', 'Backup and restore', 'About']
export const shutdownTabs = ['This server', 'Other devices']

// Stable addresses are independent of the wording shown in the navigation.
const routes = new Map([
  [monitor, 'ups-monitor'], ['History', 'history'], ['Shutdowns', 'history/shutdowns'], ['Outages', 'history/outages'], ['Readings', 'history/readings'],
  ['This server', 'shutdown'],
  ['Other devices', 'shutdown/other-devices'],
  ['UPS devices', 'ups-devices'],
  ['Add a UPS', 'ups-devices/add'], ['Remember these UPS devices', 'ups-devices/save'],
  ['Alerts', 'alerts'], ['Troubleshooting', 'troubleshooting'],
  ['Password and sign-ins', 'settings/password'], ['Sharing and access', 'settings/sharing'],
  ['Preferences', 'settings/preferences'], ['Backup and restore', 'settings/backup'], ['About', 'settings/about'],
])
const legacy = new Map([
  ['system-shutdown', 'This server'], ['protected-devices', 'Other devices'], ['automation', 'Other devices'], ['shutdown/order-and-tests', 'Other devices'],
  ['recovery', 'Other devices'], ['shutdown/power-on', 'Other devices'], ['battery-health', 'UPS devices'], ['ups-setup', 'Add a UPS'],
  ['import-nut-devices', 'Remember these UPS devices'], ['notifications', 'Alerts'], ['diagnostics', 'Troubleshooting'],
  ['integrations', 'Sharing and access'], ['system', 'Sharing and access'], ['access-security', 'Password and sign-ins'],
])

export function installedSection() {
  const path = window.location.hash.slice(2)
  return legacy.get(path) ?? Array.from(routes).find(([, address]) => path === address)?.[0] ?? monitor
}

export function installedHash(section: string) {
  return '#/' + (routes.get(section) ?? routes.get(monitor))
}

export function parentPage(section: string) {
  if (section === 'Shutdowns' || section === 'Outages' || section === 'Readings') return 'History'
  if (shutdownTabs.includes(section)) return 'Shutdown'
  if (section === 'Add a UPS' || section === 'Remember these UPS devices') return 'UPS devices'
  return section
}
