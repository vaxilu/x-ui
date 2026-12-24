import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Outlet, useMatches } from 'react-router'

import { LocaleSelect } from '@/components/LocaleSelect'
import { ThemeSelect } from '@/components/ThemeSelect'
import { UserMenu } from '@/components/UserMenu'
import { Separator } from '@/components/ui/separator'
import { SidebarInset, SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar'
import { AppSidebar } from '@/layouts/AppSidebar'
import type { RouteHandle } from '@/router'
import { useAuthStore } from '@/stores/auth'

export default function AdminLayout() {
  const { t } = useTranslation()
  const matches = useMatches()
  const titleKey = (matches.at(-1)?.handle as RouteHandle | undefined)?.title
  const title = titleKey ? t(titleKey as 'nav.nodes') : ''
  const fetchMe = useAuthStore((s) => s.fetchMe)

  useEffect(() => {
    document.title = title ? `${title} - x-ui` : 'x-ui'
    return () => {
      document.title = 'x-ui'
    }
  }, [title])

  useEffect(() => {
    // 失败时（token 失效）由 ApiClient 统一跳回登录页
    fetchMe().catch(() => {})
  }, [fetchMe])

  return (
    <SidebarProvider>
      <AppSidebar />
      <SidebarInset className="min-w-0 bg-muted dark:bg-background">
        <header className="sticky top-0 z-10 flex h-16 shrink-0 items-center gap-1 border-b bg-background px-2 md:gap-2 md:px-4">
          <SidebarTrigger className="size-11" />
          <Separator orientation="vertical" className="me-1 data-[orientation=vertical]:h-4" />
          <h1 className="min-w-0 flex-1 truncate text-base font-semibold md:text-xl">{title}</h1>
          <ThemeSelect />
          <LocaleSelect />
          <UserMenu />
        </header>
        <main className="flex flex-1 flex-col p-4 md:p-6">
          <Outlet />
        </main>
      </SidebarInset>
    </SidebarProvider>
  )
}
