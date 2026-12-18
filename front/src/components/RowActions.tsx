import { MoreHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

export interface RowAction<K extends string> {
  key: K
  label: string
  // 删除类操作，用错误色显示
  danger?: boolean
}

// 表格行和卡片右上角的「更多操作」菜单
export function RowActions<K extends string>({
  actions,
  onSelect,
}: {
  actions: RowAction<K>[]
  onSelect: (action: K) => void
}) {
  const { t } = useTranslation()
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={t('common.moreActions')}>
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {actions.map((a) => (
          <DropdownMenuItem key={a.key} variant={a.danger ? 'destructive' : 'default'} onSelect={() => onSelect(a.key)}>
            {a.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
