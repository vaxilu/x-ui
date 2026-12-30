import { ChevronDown, Folder, Globe, Server, Settings, ShieldCheck, Tag, Users, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { NavLink } from 'react-router'

import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'

const SECTIONS: { label: string; items: { path: string; label: string; icon: LucideIcon }[] }[] = [
  {
    label: 'nav.nodes',
    items: [
      { path: '/groups', label: 'nav.groups', icon: Folder },
      { path: '/nodes', label: 'nav.nodeList', icon: Server },
    ],
  },
  {
    label: 'nav.users',
    items: [
      { path: '/plans', label: 'nav.plans', icon: Tag },
      { path: '/users', label: 'nav.userList', icon: Users },
    ],
  },
  {
    label: 'nav.certificates',
    items: [
      { path: '/certificates', label: 'nav.certificateList', icon: ShieldCheck },
      { path: '/dns-accounts', label: 'nav.dnsAccounts', icon: Globe },
    ],
  },
  {
    label: 'nav.system',
    items: [{ path: '/settings', label: 'nav.settings', icon: Settings }],
  },
]

export function AppSidebar() {
  const { t } = useTranslation()
  const { setOpenMobile } = useSidebar()

  return (
    <Sidebar>
      <SidebarHeader className="h-16 flex-row items-center gap-3 border-b px-6">
        <span aria-hidden="true" className="size-7 bg-primary mask-[url(/logo.svg)] mask-contain mask-no-repeat" />
        <span className="text-xl font-bold tracking-tight">x-ui</span>
      </SidebarHeader>
      <SidebarContent className="gap-1 px-1 py-2">
        {SECTIONS.map((section) => (
          <Collapsible key={section.label} defaultOpen className="group/collapsible">
            <SidebarGroup>
              <SidebarGroupLabel asChild className="h-11 px-3 font-semibold text-muted-foreground hover:bg-sidebar-accent">
                <CollapsibleTrigger>
                  {t(section.label as 'nav.nodes')}
                  <ChevronDown className="ms-auto transition-transform group-data-[state=closed]/collapsible:-rotate-90 rtl:group-data-[state=closed]/collapsible:rotate-90" />
                </CollapsibleTrigger>
              </SidebarGroupLabel>
              <CollapsibleContent>
                <SidebarGroupContent>
                  <SidebarMenu>
                    {section.items.map((item) => (
                      <SidebarMenuItem key={item.path}>
                        <NavLink to={item.path} onClick={() => setOpenMobile(false)}>
                          {({ isActive }) => (
                            <SidebarMenuButton
                              asChild
                              isActive={isActive}
                              className="h-11 gap-3 rounded-lg px-3 data-[active=true]:bg-primary/10 data-[active=true]:font-semibold data-[active=true]:text-primary"
                            >
                              <span>
                                <item.icon />
                                {t(item.label as 'nav.nodes')}
                              </span>
                            </SidebarMenuButton>
                          )}
                        </NavLink>
                      </SidebarMenuItem>
                    ))}
                  </SidebarMenu>
                </SidebarGroupContent>
              </CollapsibleContent>
            </SidebarGroup>
          </Collapsible>
        ))}
      </SidebarContent>
    </Sidebar>
  )
}
