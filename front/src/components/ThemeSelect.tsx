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
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'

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

export function ThemeModeGroup() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()

  return (
    <ToggleGroup
      type="single"
      spacing={1}
      value={MODES.find((m) => m === theme) ?? 'system'}
      onValueChange={(v) => v && setTheme(v)}
      aria-label={t('theme.mode')}
      className="rounded-lg bg-muted p-1"
    >
      {MODES.map((mode) => (
        <ToggleGroupItem
          key={mode}
          value={mode}
          className="h-11 flex-1 gap-1.5 px-1 data-[state=on]:bg-card data-[state=on]:text-primary data-[state=on]:ring-1 data-[state=on]:ring-primary max-[380px]:flex-col max-[380px]:gap-0.5 max-[380px]:text-xs"
        >
          <ThemeIcon mode={mode} />
          {t(`theme.${mode}`)}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  )
}
