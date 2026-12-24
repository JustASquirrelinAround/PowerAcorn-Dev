import { Fragment, useState } from 'react'
import { TextField } from '@radix-ui/themes'
import { ExternalLinkIcon } from '@radix-ui/react-icons'
import Help from './Help'
import { displayName, type Device, type UPSNames } from './telemetry'
import type { BuildInfo } from './SystemDetails'

const repo = 'https://github.com/JustASquirrelinAround/PowerAcorn'
type Component = { name: string; version: string; license: string; group: 'Server' | 'Dashboard' }
export type AboutInfo = BuildInfo & {
  distribution?: string; kernel?: string; revision?: string; components?: Component[]
}

const purpose: Record<string, string> = {
  Go: 'Application runtime', SQLite: 'Local database', react: 'User interface', 'react-dom': 'Browser rendering',
  'radix-ui': 'Interface controls', '@radix-ui/themes': 'Themes', sonner: 'Notifications',
  'golang.org/x/crypto': 'SSH connections', 'github.com/ncruces/go-sqlite3': 'Database driver',
  vite: 'Module loading', rolldown: 'Browser helpers',
}

function project({ name, group }: Component) {
  if (name === 'SQLite') return 'https://sqlite.org/'
  if (name === 'Go') return 'https://go.dev/'
  return (group === 'Dashboard' ? 'https://www.npmjs.com/package/' : 'https://pkg.go.dev/') + name
}

function Components({ items, notices }: { items: Component[]; notices: string }) {
  const [query, setQuery] = useState('')
  const search = query.trim().toLowerCase()
  const visible = items.filter(item => [item.name, item.version, item.license, item.group, purpose[item.name]]
    .some(value => value?.toLowerCase().includes(search)))
  return <>
    <TextField.Root type="search" aria-label="Search components" placeholder="Search names, versions or licenses"
      value={query} onChange={event => setQuery(event.target.value)} />
    <p role="status" className="component-count">{visible.length ? visible.length + ' of ' + items.length + ' components' : 'No matching components'}</p>
    {(['Server', 'Dashboard'] as const).map(group => {
      const rows = visible.filter(item => item.group === group)
      if (!rows.length) return null
      return <table key={group} className="components">
        <caption>{group}</caption>
        <thead><tr><th scope="col">Component</th><th scope="col">Version</th><th scope="col">License</th></tr></thead>
        <tbody>{rows.map(item => <tr key={item.name + '@' + item.version}>
          <th scope="row"><a href={project(item)} target="_blank" rel="noreferrer">{item.name}</a>
            {purpose[item.name] && <small>{purpose[item.name]}</small>}
          </th>
          <td translate="no">{item.version}</td>
          <td><a href={notices} target="_blank" rel="noreferrer">{item.license}</a></td>
        </tr>)}</tbody>
      </table>
    })}
  </>
}

export function SystemInfo({ build, devices, names }: { build: AboutInfo; devices: Device[]; names: UPSNames }) {
  return <Help title="System information">
    <dl className="wizard-summary">
      <dt>Linux distribution</dt><dd>{build.distribution || 'Unavailable'}</dd>
      <dt>Kernel</dt><dd>{build.kernel || 'Unavailable'}</dd>
    </dl>
    <h3>Network UPS Tools</h3>
    {devices.length ? <dl className="wizard-summary">{devices.map(({ id, details }) => {
      const nut = details?.['driver.version']
      const driver = [details?.['driver.name'], details?.['driver.version.internal']].filter(Boolean).join(' ')
      return <Fragment key={id}><dt>{displayName(id, names)}</dt>
        <dd>{[nut && 'NUT ' + nut, driver].filter(Boolean).join(' · ') || 'Driver details unavailable'}</dd>
      </Fragment>
    })}</dl> : <p>No UPS has reported driver details yet.</p>}
  </Help>
}

export function Software({ build }: { build: AboutInfo }) {
  const source = repo + '-Dev'
  const version = build.version.split('+')[0]
  const release = /^\d+\.\d+\.\d+(-preview\.\d+)?$/.test(version) && !build.version.endsWith('.dirty')
  const tag = 'v' + version
  const notices = source + '/blob/' + (build.revision || 'work') + '/THIRD-PARTY-NOTICES.txt'
  return <section className="notice ups-setup operation-panel about-panel" aria-labelledby="software-title">
    <h2 id="software-title">Software and licenses</h2>
    <Help title="Software components" lazy>
      {build.components?.length ? <Components items={build.components} notices={notices} /> : <p>Component list unavailable.</p>}
    </Help>
    <Help title="Release files and verification">
      <div className="release-links">
        {release && <a href={repo + '/releases/tag/' + tag}>Release notes <ExternalLinkIcon /></a>}
        <a href={source + (build.revision ? '/tree/' + build.revision : '')}>Source code <ExternalLinkIcon /></a>
        <a href={notices}>Third-party licenses <ExternalLinkIcon /></a>
        {release && <a href={repo + '/releases/download/' + tag + '/poweracorn.cdx.json'}>Download SBOM <ExternalLinkIcon /></a>}
        <a href={repo + '/blob/main/INSTALL.md#verify-build-provenance'}>Verify build provenance <ExternalLinkIcon /></a>
      </div>
      {release && <p>The software bill of materials (SBOM) lists the components shipped with this version.</p>}
    </Help>
  </section>
}
