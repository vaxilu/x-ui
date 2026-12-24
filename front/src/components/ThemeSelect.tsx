import { Monitor, Moon, Sun } from 'lucide-react'
import { useTheme } from 'next-themes'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

const MODES = ['system', 'light', 'dark'] as const
type ThemeMode = (typeof MODES)[number]

function ThemeIcon({ mode }: { mode: ThemeMode }) {
  switch (mode) {
    case 'system':
      return <Monitor />
    case 'light':
      return <Sun />
    case 'dark':
      return <Moon />
  }
}

export function ThemeSelect() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()
  const mode = MODES.find((m) => m === theme) ?? 'system'

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="size-11" aria-label={t('theme.change')} title={t('theme.change')}>
          <ThemeIcon mode={mode} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup value={mode} onValueChange={setTheme}>
          {MODES.map((m) => (
            <DropdownMenuRadioItem key={m} value={m}>
              <ThemeIcon mode={m} />
              {t(`theme.${m}`)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
