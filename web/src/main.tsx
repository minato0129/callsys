import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import App from './App'
import { AppProvider } from './app-context'
import { registerSW } from './push'
import './install' // Chrome のインストールの合図を、画面ができる前から受け取っておく
import './styles.css'

registerSW().catch((e) => console.warn('service worker', e))

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <AppProvider>
        <App />
      </AppProvider>
    </BrowserRouter>
  </StrictMode>,
)
