import { DateTimeProvider } from './DateTime'
import { createRoot } from 'react-dom/client'
import { Appearance } from './Appearance'
import './theme.css'
import App from './App'

const container = document.getElementById('app')
if (!container) throw new Error('PowerAcorn mount point is missing')
const mode = document.body.dataset.mode
createRoot(container).render(<Appearance><DateTimeProvider><App mode={mode === 'installed' || mode === 'guest' || mode === 'http-monitor' ? mode : 'simulation'} /></DateTimeProvider></Appearance>)
