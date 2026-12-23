import { useState } from 'react'
import { ThemeSetting } from './Appearance'
import { DateTimeSettings } from './DateTime'
import HTTPMonitorSettings from './HTTPMonitorSettings'
import Integrations from './Integrations'
import { ChecklistSetting } from './SetupChecklist'
import { MonitorAccessSettings } from './SystemDetails'

export function Sharing() {
  const [monitorPrivate, setMonitorPrivate] = useState<boolean>()
  return <div className="system-panels">
    <MonitorAccessSettings onChanged={setMonitorPrivate} />
    <HTTPMonitorSettings blocked={monitorPrivate} />
    <Integrations />
  </div>
}

export function Preferences({ demo = false }: { demo?: boolean }) {
  return <div className="system-panels">
    <ThemeSetting />
    {!demo && <ChecklistSetting />}
    <DateTimeSettings />
  </div>
}
