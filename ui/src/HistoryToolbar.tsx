import { DownloadIcon } from '@radix-ui/react-icons'
import RefreshButton from './RefreshButton'
import type { ReactNode } from 'react'

export default function HistoryToolbar({ children, loading, refresh, file, href }: {
  children: ReactNode; loading: boolean; refresh: () => void; file: string; href?: string
}) {
  return <div className="panel-toolbar history-toolbar">
    {children}
    <div className="history-actions">
      <RefreshButton disabled={loading} onClick={refresh} />
      {href && <a download={file} href={href}><DownloadIcon aria-hidden="true" />Export CSV</a>}
    </div>
  </div>
}
