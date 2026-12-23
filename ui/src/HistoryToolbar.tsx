import { DownloadIcon, ReloadIcon } from '@radix-ui/react-icons'
import { Button } from '@radix-ui/themes'
import type { ReactNode } from 'react'

export default function HistoryToolbar({ children, loading, refresh, file, href }: {
  children: ReactNode; loading: boolean; refresh: () => void; file: string; href?: string
}) {
  return <div className="panel-toolbar history-toolbar">
    {children}
    <div className="history-actions">
      <Button className="secondary-action" type="button" disabled={loading} onClick={refresh}>
        <ReloadIcon aria-hidden="true" />Refresh
      </Button>
      {href && <a download={file} href={href}><DownloadIcon aria-hidden="true" />Export CSV</a>}
    </div>
  </div>
}
