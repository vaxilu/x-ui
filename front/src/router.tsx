import { createBrowserRouter, Navigate, redirect, type LoaderFunctionArgs } from 'react-router'

import { useAuthStore } from '@/stores/auth'

// 路由 handle：title 是页面标题的文案 key，显示在顶栏和浏览器标签页上
export interface RouteHandle {
  title: string
}

// 只接受站内路径，防止 ?redirect= 被用来跳转到外部网站；浏览器把 /\ 当作 // 处理
export function safeRedirect(value: string | null): string {
  if (!value || !value.startsWith('/')) {
    return '/'
  }
  return value.startsWith('//') || value.startsWith('/\\') ? '/' : value
}

function requireLogin({ request }: LoaderFunctionArgs) {
  if (useAuthStore.getState().token) {
    return null
  }
  const url = new URL(request.url)
  return redirect(`/login?redirect=${encodeURIComponent(url.pathname + url.search)}`)
}

function guestOnly() {
  return useAuthStore.getState().token ? redirect('/') : null
}

function page(load: () => Promise<{ default: React.ComponentType }>) {
  return async () => ({ Component: (await load()).default })
}

export const router = createBrowserRouter([
  { path: '/login', loader: guestOnly, hydrateFallbackElement: <></>, lazy: page(() => import('@/pages/LoginPage')) },
  {
    path: '/',
    loader: requireLogin,
    hydrateFallbackElement: <></>,
    lazy: page(() => import('@/layouts/AdminLayout')),
    children: [
      { index: true, element: <Navigate to="/nodes" replace /> },
      { path: 'plans', handle: { title: 'nav.plans' }, lazy: page(() => import('@/pages/PlansPage')) },
      { path: 'users', handle: { title: 'nav.users' }, lazy: page(() => import('@/pages/UsersPage')) },
      { path: 'nodes', handle: { title: 'nav.nodes' }, lazy: page(() => import('@/pages/NodesPage')) },
      { path: 'groups', handle: { title: 'nav.groups' }, lazy: page(() => import('@/pages/GroupsPage')) },
      {
        path: 'certificates',
        handle: { title: 'nav.certificates' },
        lazy: page(() => import('@/pages/CertificatesPage')),
      },
      {
        path: 'dns-accounts',
        handle: { title: 'nav.dnsAccounts' },
        lazy: page(() => import('@/pages/DnsAccountsPage')),
      },
      { path: 'settings', handle: { title: 'nav.settings' }, lazy: page(() => import('@/pages/SettingsPage')) },
    ],
  },
  { path: '*', element: <Navigate to="/" replace /> },
])
