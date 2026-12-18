import { Check, ChevronsUpDown } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SettingApi } from '@/api/setting'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Command, CommandEmpty, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Empty, EmptyContent, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'
import { TimeZone } from '@/utils/timezone'

export default function SettingsPage() {
  const { t } = useTranslation()

  // 服务端已保存的时区，null 表示还没加载
  const [saved, setSaved] = useState<string | null>(null)
  const [timezone, setTimezone] = useState('')
  const [loadError, setLoadError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [open, setOpen] = useState(false)

  const options = useMemo(() => (saved === null ? [] : TimeZone.options(saved)), [saved])
  const selected = options.find((o) => o.name === timezone)?.label ?? timezone

  const load = useCallback(async () => {
    try {
      const settings = await SettingApi.get()
      setSaved(settings.timezone)
      setTimezone(settings.timezone)
    } catch (err) {
      setLoadError(SettingApi.errorKey(err))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  function retry() {
    setLoadError(null)
    void load()
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (saving) {
      return
    }
    setSaving(true)
    try {
      const settings = await SettingApi.update({ timezone })
      setSaved(settings.timezone)
      setTimezone(settings.timezone)
      toast.success(t('common.saved'))
    } catch (err) {
      const key = SettingApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setSaving(false)
    }
  }

  if (loadError) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle className="text-base font-normal text-muted-foreground">{t(loadError as 'error.server')}</EmptyTitle>
        </EmptyHeader>
        <EmptyContent>
          <Button className="max-md:h-11" onClick={retry}>
            {t('common.retry')}
          </Button>
        </EmptyContent>
      </Empty>
    )
  }
  if (saved === null) {
    return (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  }

  return (
    <Card className="w-full md:max-w-xl">
      <CardContent>
        <form onSubmit={submit}>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="setting-timezone">{t('setting.timezone')}</FieldLabel>
              <Popover open={open} onOpenChange={setOpen}>
                <PopoverTrigger asChild>
                  <Button
                    id="setting-timezone"
                    type="button"
                    variant="outline"
                    role="combobox"
                    aria-expanded={open}
                    disabled={saving}
                    className="justify-between font-normal max-md:h-11"
                  >
                    <span dir="ltr" className="truncate">
                      {selected}
                    </span>
                    <ChevronsUpDown className="opacity-50" />
                  </Button>
                </PopoverTrigger>
                <PopoverContent className="w-(--radix-popover-trigger-width) p-0" align="start">
                  <Command
                    label={t('setting.timezone')}
                    defaultValue={selected}
                    filter={TimeZone.filter}
                    className="max-md:**:data-[slot=command-input-wrapper]:h-11"
                  >
                    <CommandInput className="max-md:h-11" />
                    <CommandList>
                      <CommandEmpty>{t('setting.timezoneEmpty')}</CommandEmpty>
                      {options.map((o) => (
                        <CommandItem
                          key={o.name}
                          value={o.label}
                          className="max-md:min-h-11"
                          onSelect={() => {
                            setTimezone(o.name)
                            setOpen(false)
                          }}
                        >
                          <Check className={o.name === timezone ? 'opacity-100' : 'opacity-0'} />
                          <span dir="ltr" className="truncate">
                            {o.label}
                          </span>
                        </CommandItem>
                      ))}
                    </CommandList>
                  </Command>
                </PopoverContent>
              </Popover>
              <FieldDescription>{t('setting.timezoneHint')}</FieldDescription>
            </Field>
            <div>
              <Button type="submit" disabled={saving} className="max-md:h-11 max-md:w-full">
                {saving && <Spinner />}
                {t('common.save')}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  )
}
