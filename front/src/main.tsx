import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import { api } from '@/api/client'
import '@/locales'
import { router } from '@/router'
import { useAuthStore } from '@/stores/auth'
import './index.css'
import App from './App.tsx'

api.configure({
  token: () => useAuthStore.getState().token,
  onUnauthorized: () => {
    useAuthStore.getState().logout()
    const { pathname, search } = router.state.location
    void router.navigate(`/login?redirect=${encodeURIComponent(pathname + search)}`, { replace: true })
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
