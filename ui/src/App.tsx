import { Button } from '@radix-ui/themes'
import { Choice, Option } from './Fields'
import { DropdownMenu } from 'radix-ui'
import { ThemeMenu } from './Appearance'
import { useCallback, useEffect, useRef, useState } from 'react'
import { ShutdownPage } from './ProtectionStatus'
import Monitor from './Monitor'
import Demo from './Demo'
import { ShutdownHelp } from './SystemShutdown'
import USBChanges from './USBChanges'
import UPSSetup, { ShutdownNextStep } from './UPSSetup'
import ResetSetup from './ResetSetup'
import Help from './Help'
import SetupRecovery, { type ConfigurationStatus } from './SetupRecovery'
import NUTImport, { type InventoryDevice } from './NUTImport'
import History from './History'
import Operations from './Operations'
import { Preferences, Sharing } from './Settings'
import { UpdateBadge, UpdateDialog, useUpdates, type Updates } from './Updates'
import { InstalledBuild } from './SystemDetails'
import WorkspaceTabs from './WorkspaceTabs'
import { installedHash, installedSection, monitor, parentPage, primary, settingsPages, shutdownTabs } from './navigation'
import { ActivityLogIcon, BellIcon, ClockIcon, DashboardIcon, GitHubLogoIcon, LightningBoltIcon } from '@radix-ui/react-icons'
import Diagnostics from './Diagnostics'
import { Access, UPSDevices } from './InstalledWorkspace'
import { useTelemetry, type UPSNames } from './telemetry'

function BuildCredit({ updates }: { updates: Updates }) {
  const [version, ref] = (document.body.dataset.version ?? '').split('+')
  return <div className="build-credit" translate="no">
    <span className="copyright">© 2026{' '}
      <a href="https://github.com/JustASquirrelinAround/PowerAcorn" target="_blank" rel="noopener noreferrer"
        aria-label="JustASquirrelinAround — PowerAcorn GitHub repository (opens in a new tab)">
        JustASquirrelinAround <GitHubLogoIcon aria-hidden="true" />
      </a>
    </span>
    {version && <span>v{version}</span>}
    <UpdateBadge updates={updates} />
    {ref && <span>Ref <code>{ref}</code></span>}
  </div>
}

function PulseIcon() {
  return <svg aria-hidden="true" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" strokeLinecap="round">
    <path d="M1 8h3l2-6 4 12 2-6h3" />
  </svg>
}

const icons = new Map<string, typeof DashboardIcon | typeof PulseIcon>([
  [monitor, DashboardIcon], ['History', ClockIcon], ['Shutdown', LightningBoltIcon],
  ['UPS devices', ActivityLogIcon], ['Alerts', BellIcon], ['Troubleshooting', PulseIcon],
])
const demoSettings = ['Preferences']

function sectionFromLocation(mode: string) {
  const section = installedSection()
  if (mode === 'installed' || (mode === 'simulation' && [...primary, ...shutdownTabs, ...demoSettings].includes(section))) return section
  return monitor
}

function InstalledSetup({ names, navigate, hasDevices, onConfigured, onReset }: {
  names: UPSNames; navigate: (name: string) => void; hasDevices: boolean
  onConfigured: () => void; onReset: () => void
}) {
  const [status, setStatus] = useState<ConfigurationStatus>()
  const monitoring = status?.monitor === 'active' && !status.nativePending
  const supply = status?.supply
  const [filesChanged, setFilesChanged] = useState<boolean>()
  const editable = filesChanged === false && !monitoring && !status?.nativePending && status?.setup !== 'unknown'
  const [changing, setChanging] = useState(false)
  const [added, setAdded] = useState(false)
  const onShutdown = () => navigate('This server')
  const [destination, setScreen] = useState<'existing' | 'wizard' | 'reset'>()
  const screen = status?.setup === 'interrupted' ? 'recover' : destination ?? (hasDevices || status?.nativePending || monitoring ? 'existing' : 'wizard')
  const [resetMessage, setResetMessage] = useState('')
  const [scanVersion, setScanVersion] = useState(0)
  return <>
    <div className="heading"><h1>Add a UPS</h1>
      <Button variant="ghost" className="text-action" onClick={() => navigate('UPS devices')}>Back to UPS devices</Button>
    </div>
    {resetMessage && <p className="setup-confirmation" role="status">{resetMessage}</p>}
    <SetupRecovery onStatus={setStatus} onFilesChanged={setFilesChanged} onRecovered={(completed, message, reverted) => {
      setResetMessage(message)
      if (completed) {
        setAdded(!reverted && status?.changePending !== 'usb-remove' && status?.changePending !== 'usb-tune' && !status?.resetPending)
        setScreen('existing')
        onConfigured()
      } else {
        setScreen('wizard')
        setScanVersion(version => version + 1)
        onReset()
      }
    }} />
    {changing && <USBChanges names={names} close={() => setChanging(false)} saved={(message, isAddition) => {
      setAdded(isAddition)
      setChanging(false)
      setResetMessage(message)
      onConfigured()
    }} />}
    {screen === 'existing' && <section className="notice ups-setup ups-wizard">
      <h2>Connected devices</h2>
      {monitoring ? <>
        {supply ? <p>NUT’s monitor is running for <strong>{names[supply] || supply}</strong>. {status?.logins === undefined ? 'The login count is unavailable.' : `NUT reports ${status.logins} client ${status.logins === 1 ? 'login' : 'logins'} for this UPS.`}</p>
          : <p>NUT’s monitor is running. PowerAcorn couldn’t verify which UPS protects this server.</p>}
        <p className="caution">You can’t add or remove a USB UPS or start over while NUT is protecting this server.</p>
        <ShutdownHelp />
        <Button type="button" className="action" onClick={() => navigate('Troubleshooting')}>Review in Troubleshooting</Button>
      </> : editable ? <>
        {added && <ShutdownNextStep onShutdown={onShutdown} />}
        <p>Connect the new USB data cable. Leave all power cables connected.</p>
        <Button type="button" className="action" onClick={() => setChanging(true)}>Scan for UPS</Button>
        <Help title="Reset USB setup">
          <p>Start over restores the NUT settings from before USB setup. This affects every USB UPS.</p>
          <Button type="button" className="action" onClick={() => setScreen('reset')}>Start over</Button>
        </Help>
      </> : <p>Return to UPS devices to view readings or change a display name.</p>}
    </section>}
    {(screen === 'existing' || screen === 'wizard') && <section className="notice ups-setup">
      <h2>Already connected to NUT?</h2>
      <p>Keep the names and models of your UPS devices visible even when they’re unplugged.</p>
      <Button className="secondary-action" onClick={() => navigate('Remember these UPS devices')}>Remember these UPS devices</Button>
    </section>}
    {screen === 'reset' && <ResetSetup onCancel={() => setScreen('existing')} onReset={message => {
      setResetMessage(message)
      setAdded(false)
      setScreen('wizard')
      onReset()
    }} />}
    {screen === 'wizard' && <UPSSetup key={`scan-${scanVersion}`} onShutdown={onShutdown} onClose={() => navigate(monitor)} onApply={() => setScreen('wizard')}
      onConfigured={() => { setResetMessage(''); onConfigured() }} />}
  </>
}

export default function App({ mode }: { mode: 'installed' | 'guest' | 'http-monitor' | 'simulation' }) {
  const [section, setSection] = useState(() => sectionFromLocation(mode))
  const [names, setNames] = useState<UPSNames>({})
  const [namesError, setNamesError] = useState(false)
  const [namesRevision, setNamesRevision] = useState(0)
  const [setupCleared, setSetupCleared] = useState(false)
  const [inventory, setInventory] = useState<InventoryDevice[]>()
  const [inventoryError, setInventoryError] = useState(false)
  const [inventoryRevision, setInventoryRevision] = useState(0)
  const guest = mode === 'guest' || mode === 'http-monitor'
  const telemetry = useTelemetry(guest)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const signOut = useRef<HTMLFormElement>(null)
  const main = useRef<HTMLElement>(null)
  const restricted = telemetry.connection === 'expired' || telemetry.connection === 'denied'
  const live = mode === 'installed' && !restricted
  const updates = useUpdates(live)
  const simulation = mode === 'simulation' && telemetry.snapshot?.source === 'simulation' && !restricted
  const menu = live ? settingsPages : demoSettings
  const settingsActive = menu.includes(section)
  const active = parentPage(section)
  const sectionTitle = live || simulation ? section : monitor

  useEffect(() => { document.title = `${sectionTitle} · PowerAcorn` }, [sectionTitle])
  useEffect(() => {
    function canonicalize() {
      if (mode === 'installed' && window.location.hash.startsWith('#/')) {
        const hash = installedHash(installedSection())
        if (hash !== window.location.hash) window.history.replaceState(null, '', hash)
      }
    }
    canonicalize()
    function followLocation() {
      canonicalize()
      setSettingsOpen(false)
      setSection(sectionFromLocation(mode))
      main.current?.focus({ preventScroll: true })
    }
    window.addEventListener('popstate', followLocation)
    return () => window.removeEventListener('popstate', followLocation)
  }, [mode])
  useEffect(() => {
    if (!live) return
    const request = new AbortController()
    void (async () => {
      try {
        const response = await fetch('/api/v1/ups-names', { signal: request.signal })
        if (!response.ok) throw new Error('Could not load UPS names')
        const saved: UPSNames = await response.json()
        if (!request.signal.aborted) { setNames(saved); setNamesError(false) }
      } catch {
        if (!request.signal.aborted) setNamesError(true)
      }
    })()
    return () => request.abort()
  }, [live, namesRevision])

  useEffect(() => {
    if (!live) return
    const request = new AbortController()
    void (async () => {
      try {
        const response = await fetch('/api/v1/ups-inventory', { signal: request.signal })
        if (!response.ok) throw new Error('Could not load UPS inventory')
        const records: InventoryDevice[] = await response.json()
        if (!request.signal.aborted) { setInventory(records); setInventoryError(false) }
      } catch {
        if (!request.signal.aborted) setInventoryError(true)
      }
    })()
    return () => request.abort()
  }, [live, inventoryRevision])

  const openSection = useCallback((destination: string, tab = false) => {
    const name = destination === 'Shutdown' ? 'This server' : destination
    setSettingsOpen(false)
    if (name !== section) window.history.pushState(null, '', installedHash(name))
    setSection(name)
    if (tab) return
    main.current?.focus({ preventScroll: true })
    window.scrollTo(0, 0)
  }, [section])
  const selectTab = useCallback((name: string) => openSection(name, true), [openSection])

  function content() {
    if (simulation && section !== monitor) {
      if (section === 'Preferences') return <><div className="heading"><h1>Preferences</h1></div><Preferences demo /></>
      return <Demo key={parentPage(section)} section={section} telemetry={telemetry} select={selectTab} />
    }
    if (live) {
      if (active === 'History') return <History section={section} select={selectTab} names={names} />
      const operations = <Operations navigate={openSection} onRestored={() => { setNamesRevision(n => n + 1); setInventoryRevision(n => n + 1) }} key={section} title={section} telemetry={telemetry} names={names} inventory={inventory ?? []} />
      if (shutdownTabs.includes(section)) return <WorkspaceTabs title="Shutdown" tabs={shutdownTabs} section={section} select={selectTab}>
        {section === 'This server' ? <ShutdownPage names={names} navigate={openSection} /> : operations}
      </WorkspaceTabs>
      const heading = <div className="heading"><h1>{section}</h1></div>
      switch (section) {
        case 'Add a UPS': return <InstalledSetup names={names} navigate={openSection} hasDevices={telemetry.hasSeenUPS && !setupCleared}
          onConfigured={() => { setSetupCleared(false); setNamesRevision(revision => revision + 1) }}
          onReset={() => { setSetupCleared(true); setNamesRevision(revision => revision + 1) }} />
        case 'Remember these UPS devices': return <NUTImport inventory={inventory} names={names}
          onImported={records => { setInventory(records); setInventoryError(false); setInventoryRevision(value => value + 1) }}
          onInventory={() => openSection('UPS devices')} />
        case 'UPS devices': return <UPSDevices telemetry={telemetry} names={names} namesError={namesError}
          onInventory={records => { setInventory(records); setInventoryRevision(value => value + 1) }}
          inventory={inventory ?? []} inventoryError={inventoryError}
          onSaved={(id, name) => setNames(previous => ({ ...previous, [id]: name }))}
          onReload={() => { setNamesRevision(revision => revision + 1); setInventoryRevision(revision => revision + 1) }}
          onSetup={() => openSection('Add a UPS')} />
        case 'Troubleshooting': return <Diagnostics onShutdown={() => openSection('This server')} names={names} telemetry={telemetry} onSetup={() => openSection('Add a UPS')} />
        case 'Password and sign-ins': return <Access />
        case 'Sharing and access': return <>{heading}<Sharing /></>
        case 'Preferences': return <>{heading}<Preferences /></>
        case 'About': return <>{heading}<InstalledBuild updates={updates} devices={telemetry.snapshot?.devices ?? []} names={names} /></>
        case 'Alerts': return operations
        case 'Backup and restore': return <>{heading}{operations}</>
      }
    }
    return <Monitor navigate={live ? openSection : undefined} telemetry={telemetry} names={names} guest={guest}
      signInURL={mode === 'simulation' ? '/' : mode === 'http-monitor' ? undefined : '/sign-in'}
      onSetup={live ? () => openSection('Add a UPS') : undefined}
      onDiagnostics={live ? () => openSection('Troubleshooting') : undefined}
      onHistory={live || simulation ? () => openSection('History') : undefined} />
  }

  return (
    <>
      {live && updates.dialog && <UpdateDialog release={updates.dialog} close={() => updates.setDialog(undefined)} />}
      <a className="skip-link" href="#workspace" onClick={event => {
        event.preventDefault()
        main.current?.focus()
      }}>Skip to content</a>
      <header className="mast">
        <div>
          <div className="mast-identity">
            <strong>PowerAcorn</strong>
            {simulation && <span>Simulation</span>}
            {guest && <span>Read only</span>}
          </div>
          <ThemeMenu />
          {mode === 'guest' && <a className="mast-signin" href="/sign-in">Sign in</a>}
          {(simulation || live) && (
            <div className="mast-controls">
              <DropdownMenu.Root modal={false} open={settingsOpen} onOpenChange={setSettingsOpen}>
                <DropdownMenu.Trigger className={settingsActive ? 'settings-trigger settingsActive' : 'settings-trigger'}>
                  Settings
                </DropdownMenu.Trigger>
                <DropdownMenu.Content id="settings-panel" aria-label="Settings" align="end" sideOffset={8} collisionPadding={10}
                  onCloseAutoFocus={event => { if (document.activeElement === main.current) event.preventDefault() }}>
                  {menu.map(name => (
                    <DropdownMenu.Item key={name} aria-current={section === name ? 'page' : undefined}
                      onSelect={() => openSection(name)}>{name}</DropdownMenu.Item>
                  ))}
                  {live && <>
                    <DropdownMenu.Separator className="settings-divider" />
                    <DropdownMenu.Item onSelect={() => signOut.current?.requestSubmit()}>Sign out</DropdownMenu.Item>
                  </>}
                </DropdownMenu.Content>
              </DropdownMenu.Root>
              {live && <form hidden ref={signOut} method="post" action="/session/sign-out" />}
            </div>
          )}
        </div>
      </header>

      <div className={simulation || live ? 'app-shell' : 'app-shell monitor-only'}>
        {(simulation || live) && (
          <nav className="sections" aria-label="PowerAcorn sections">
            <div className="compact-nav">
              <label htmlFor="page">Go to</label>
              <Choice id="page" placeholder="Select a page" value={settingsActive ? '' : active} onValueChange={openSection}>
                {primary.map(name => <Option key={name} value={name}>{name}</Option>)}
              </Choice>
            </div>
            <div className="full-nav">
              <div className="installed-nav">
                {primary.map(name => {
                  const Icon = icons.get(name)
                  return <Button type="button" key={name} aria-current={active === name ? 'page' : undefined}
                    onClick={() => openSection(name)}>{Icon && <Icon aria-hidden="true" />}{name}</Button>
                })}
              </div>
              <BuildCredit updates={updates} />
            </div>
          </nav>
        )}

        <main id="workspace" className="workspace-main" tabIndex={-1} ref={main}>
          {content()}
        </main>
        <footer><BuildCredit updates={updates} /></footer>
      </div>
    </>
  )
}
