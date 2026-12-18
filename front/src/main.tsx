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

// 升级后旧页面引用的脚本已经不存在，刷新一次取得新版本；刷新后仍然失败时不再刷新，避免循环
const RELOADED_KEY = 'reloaded-at'
window.addEventListener('vite:preloadError', () => {
  if (Date.now() - Number(sessionStorage.getItem(RELOADED_KEY)) > 60_000) {
    sessionStorage.setItem(RELOADED_KEY, String(Date.now()))
    window.location.reload()
  }
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
