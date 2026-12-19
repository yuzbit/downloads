import './i18n' // language and theme first
import './host'
import './fonts.css'
import './index.css'
import { createRoot } from 'react-dom/client'
import { App } from './App'

createRoot(document.getElementById('root')!).render(<App />)
