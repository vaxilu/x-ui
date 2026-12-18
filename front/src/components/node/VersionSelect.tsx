import { Check, ChevronsUpDown } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { CoreVersions } from '@/api/node'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Command, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'

const VERSION_PATTERN = /^[0-9A-Za-z][0-9A-Za-z.-]{0,63}$/

// 从已发布的版本里选择，也可以输入列表里没有的版本；versions 为 null 表示没有取得列表
export function VersionSelect({
  id,
  versions,
  loading,
  invalid,
  value,
  onChange,
}: {
  id: string
  versions: CoreVersions | null
  loading: boolean
  invalid: boolean
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')

  const typed = search.trim()
  const listed = versions?.versions ?? []
  const options = [...new Set([...listed, value, VERSION_PATTERN.test(typed) ? typed : ''])].filter(Boolean)

  function toggle(next: boolean) {
    setOpen(next)
    setSearch('')
  }

  return (
    <Popover open={open} onOpenChange={toggle}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          role="combobox"
          aria-expanded={open}
          aria-invalid={invalid}
          className="w-full justify-between font-normal"
        >
          <span dir="ltr" className="truncate">
            {value}
          </span>
          {loading ? <Spinner /> : <ChevronsUpDown className="opacity-50" />}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-(--radix-popover-trigger-width) p-0" align="start">
        <Command label={t('node.form.xrayVersion')} defaultValue={value}>
          <CommandInput dir="ltr" value={search} maxLength={64} onValueChange={setSearch} />
          <CommandList>
            {options.map((v) => (
              <CommandItem
                key={v}
                value={v}
                className="max-md:min-h-11"
                onSelect={() => {
                  onChange(v)
                  toggle(false)
                }}
              >
                <Check className={v === value ? 'opacity-100' : 'opacity-0'} />
                <span dir="ltr" className="truncate">
                  {v}
                </span>
                {v === versions?.latest && <Badge variant="secondary">{t('node.form.latest')}</Badge>}
              </CommandItem>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
