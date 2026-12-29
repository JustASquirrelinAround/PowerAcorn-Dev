import { ReloadIcon } from '@radix-ui/react-icons'
import { Button } from '@radix-ui/themes'

export default function RefreshButton({ disabled, onClick, label, children }: {
  disabled?: boolean; onClick: () => void; label?: string; children?: string
}) {
  return <Button className="secondary-action refresh-button" type="button" disabled={disabled} onClick={onClick} aria-label={label}>
    <ReloadIcon aria-hidden="true" />{children ?? 'Refresh'}
  </Button>
}
