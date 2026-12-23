import { Tabs } from 'radix-ui'
import type { ReactNode } from 'react'

// Radix includes the value in aria-controls, so it must be a single ID.
function tabID(tab: string) {
  return tab.toLowerCase().replaceAll(' ', '-')
}

export default function WorkspaceTabs({ title, tabs, section, select, children }: {
  title: string; tabs: string[]
  section: string; select: (tab: string) => void; children: ReactNode
}) {
  return <>
    <div className="heading"><h1>{title}</h1></div>
    <Tabs.Root value={tabID(section)} onValueChange={value => {
      const next = tabs.find(tab => tabID(tab) === value)
      if (next) select(next)
    }} activationMode="manual">
      <Tabs.List className="workspace-tabs" aria-label={title}>
        {tabs.map(tab => <Tabs.Trigger key={tab} value={tabID(tab)}>
          {tab}
        </Tabs.Trigger>)}
      </Tabs.List>
      {tabs.map(tab => <Tabs.Content key={tab} value={tabID(tab)}>
        {section === tab && children}
      </Tabs.Content>)}
    </Tabs.Root>
  </>
}
