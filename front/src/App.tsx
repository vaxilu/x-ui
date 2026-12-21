import { ThemeProvider } from 'next-themes'
import { useTranslation } from 'react-i18next'
import { RouterProvider } from 'react-router/dom'

import { DirectionProvider } from '@/components/ui/direction'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { router } from '@/router'

// Radix 组件的弹出方向、键盘导航依赖 DirectionProvider，单靠 html 的 dir 不够
function App() {
  const { i18n } = useTranslation()
  const dir = i18n.dir()
  return (
    <ThemeProvider attribute="class" storageKey="x-ui.theme" enableSystem disableTransitionOnChange>
      <DirectionProvider dir={dir}>
        <TooltipProvider>
          <RouterProvider router={router} />
          <Toaster position="top-center" dir={dir} />
        </TooltipProvider>
      </DirectionProvider>
    </ThemeProvider>
  )
}

export default App
