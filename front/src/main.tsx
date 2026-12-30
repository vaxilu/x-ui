import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import logo from '/logo.svg?raw'
import { api } from '@/api/client'
import '@/locales'
import { router } from '@/router'
import { useAuthStore } from '@/stores/auth'
import '@/stores/palette'
import './index.css'
import App from './App.tsx'

const root = document.documentElement
const favicon = document.querySelector<HTMLLinkElement>('link[rel="icon"][type="image/svg+xml"]')!

function updateFavicon() {
  const color = getComputedStyle(root).getPropertyValue('--primary').trim()
  favicon.href = `data:image/svg+xml,${encodeURIComponent(logo.replace('currentColor', color))}`
}

// 配色和深浅模式分别由面板和 next-themes 写入，统一读取最终生效的主色。
new MutationObserver(updateFavicon).observe(root, { attributeFilter: ['data-palette', 'class'] })
updateFavicon()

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
