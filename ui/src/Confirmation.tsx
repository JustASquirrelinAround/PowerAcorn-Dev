import { useEffect } from 'react'
import { toast } from 'sonner'

// Keep confirmations scoped to the saved record. Changing pages or editing
// again unmounts this component and dismisses the previous confirmation.
export default function Confirmation({ children }: { children: string }) {
  useEffect(() => {
    const id = toast.success(children)
    return () => { toast.dismiss(id) }
  }, [children])
  return null
}
