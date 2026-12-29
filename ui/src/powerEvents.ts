import type { Threshold } from './operations'
export const eventNames = {
  recovery_scheduled: 'Power recovery scheduled',
  recovery_requested: 'Power recovery requested',
  recovery_cancelled: 'Power recovery canceled',
  recovery_failed: 'Power recovery needs attention',
  device_unreachable: "Device unreachable",
  device_back_online: "Device back online",
  devices_recovered: "All protected devices reachable after power returns",
  devices_still_unreachable: "Devices still unreachable after power returns",
  shutdown_completed: 'Shutdown command accepted',
  shutdown_failed: 'Shutdown failed',
  shutdown_uncertain: 'Shutdown sent, couldn’t confirm',
  battery_review: 'Battery review due',
  battery_test: 'UPS self-test result',
  power_unstable: 'Power switching repeatedly',
  on_battery: 'Switched to battery',
  utility_restored: 'Utility power restored',
  low_battery: 'Low battery',
  communication_lost: 'NUT communication lost',
  communication_restored: 'NUT communication restored',
  device_added: 'UPS appeared in NUT',
  device_removed: 'UPS no longer listed in NUT',
  replace_battery_reported: 'Replace-battery warning reported',
  replace_battery_cleared: 'Replace-battery warning cleared',
  overload_reported: 'UPS overload reported',
  overload_cleared: 'UPS overload cleared',
  bypass_entered: 'UPS entered bypass mode',
  bypass_left: 'UPS left bypass mode',
  alarm_reported: 'UPS alarm reported',
  alarm_cleared: 'UPS alarm cleared',
  forced_shutdown_reported: 'NUT signaled forced shutdown',
  forced_shutdown_cleared: 'NUT cleared the forced shutdown signal',
}

// Keep persisted details and API results compatible with older installations.
export function resultText(detail: string) {
  return detail.replace('Shutdown command completed.', 'Shutdown command accepted.')
    .replace("Shutdown sent, couldn't confirm", eventNames.shutdown_uncertain)
}

export type PowerEvent = {
  id: number
  at: string
  device?: string
  target?: string
  command?: string
  detail?: string
  kind: keyof typeof eventNames
  charge?: number
  runtimeSeconds?: number
  beforeGap?: string
  timing?: Threshold & { observed: string; dispatch?: string; charge?: number; runtimeSeconds?: number }
  outage?: {
    id: string
    interrupted?: boolean
    minCharge?: number
    minRuntimeSeconds?: number
  }
}
