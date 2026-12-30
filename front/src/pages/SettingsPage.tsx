import { Check, ChevronsUpDown } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'

import { CertDomains, CertificateApi, type Certificate } from '@/api/certificate'
import { SettingApi, SubscriptionName, SubscriptionTemplateApi, type Settings, type SubscriptionTemplate } from '@/api/setting'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { SubscriptionTemplateCard } from '@/components/setting/SubscriptionTemplateCard'
import { ThemeCard } from '@/components/setting/ThemeCard'
import { SubscriptionNameField } from '@/components/SubscriptionNameField'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Command, CommandEmpty, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Empty, EmptyContent, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TimeZone } from '@/utils/timezone'

const TABS = ['general', 'template', 'theme'] as const

// 当前页面换成另一种协议后的地址。端口不变，协议的默认端口要写明
function switchProtocol(protocol: 'http:' | 'https:'): string {
  const { hostname, port, pathname } = window.location
  return `${protocol}//${hostname}:${port || (protocol === 'https:' ? '80' : '443')}${pathname}`
}

export default function SettingsPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const tab = TABS.find((v) => v === params.get('tab')) ?? 'general'

  // 服务端已保存的设置，null 表示还没加载
  const [saved, setSaved] = useState<Settings | null>(null)
  const [certificates, setCertificates] = useState<Certificate[]>([])
  const [templates, setTemplates] = useState<SubscriptionTemplate[]>([])
  const [timezone, setTimezone] = useState('')
  const [subscriptionName, setSubscriptionName] = useState('')
  const [certificateId, setCertificateId] = useState(0)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [open, setOpen] = useState(false)
  const [confirming, setConfirming] = useState(false)

  const options = useMemo(() => (saved === null ? [] : TimeZone.options(saved.timezone)), [saved])
  const selected = options.find((o) => o.name === timezone)?.label ?? timezone
  const certificate = certificates.find((c) => c.id === certificateId)
  // IPv6 地址在网址里带方括号
  const host = window.location.hostname.replace(/^\[|\]$/g, '')

  const load = useCallback(async () => {
    try {
      const [settings, certs, templates] = await Promise.all([
        SettingApi.get(),
        CertificateApi.list(),
        SubscriptionTemplateApi.list(),
      ])
      setSaved(settings)
      setTimezone(settings.timezone)
      setSubscriptionName(settings.subscription_name)
      setCertificateId(settings.certificate_id)
      setCertificates(certs)
      setTemplates(templates)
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

  function submit(e: FormEvent) {
    e.preventDefault()
    if (saving || !SubscriptionName.valid(subscriptionName)) {
      return
    }
    if (saved?.certificate_id === 0 && certificateId !== 0) {
      setConfirming(true)
    } else {
      void save()
    }
  }

  async function save() {
    setSaving(true)
    try {
      const settings = await SettingApi.update({
        timezone,
        certificate_id: certificateId,
        subscription_name: subscriptionName.trim(),
      })
      const enabled = settings.certificate_id !== 0
      const protocol = enabled ? 'https:' : 'http:'
      if (enabled !== (saved?.certificate_id !== 0) && window.location.protocol !== protocol) {
        window.location.replace(switchProtocol(protocol))
        return
      }
      setSaved(settings)
      setSubscriptionName(settings.subscription_name)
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
    <Tabs
      value={tab}
      // 同步更新，否则连续按方向键时读到的还是旧标签，会漏掉切换
      onValueChange={(v) => setParams({ tab: v }, { replace: true, flushSync: true })}
      className="gap-4 md:gap-6"
    >
      <TabsList variant="line" className="group-data-[orientation=horizontal]/tabs:h-11">
        {TABS.map((v) => (
          <TabsTrigger
            key={v}
            value={v}
            className="h-11 min-w-11 flex-none px-1.5 transition-colors max-[360px]:px-1 max-[360px]:text-xs sm:px-3"
          >
            {t(`setting.tab.${v}`)}
          </TabsTrigger>
        ))}
      </TabsList>
      {/* 切换标签时不卸载，保留未保存的修改 */}
      <TabsContent value="general" forceMount className="data-[state=inactive]:hidden">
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
                <Field>
                  <FieldLabel htmlFor="setting-certificate">{t('setting.certificate')}</FieldLabel>
                  <Select
                    value={String(certificateId)}
                    onValueChange={(v) => setCertificateId(Number(v))}
                    disabled={saving}
                  >
                    <SelectTrigger id="setting-certificate" className="w-full min-w-0 max-md:data-[size=default]:h-11">
                      <SelectValue>
                        <span dir="auto" className="truncate">
                          {certificate?.name ?? t('setting.certificateNone')}
                        </span>
                        {certificate?.status === 'expired' && (
                          <span className="shrink-0 text-destructive">{t('cert.status.expired')}</span>
                        )}
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent position="popper" className="max-w-(--radix-select-trigger-width)">
                      <SelectItem value="0" className="max-md:min-h-11">
                        {t('setting.certificateNone')}
                      </SelectItem>
                      {certificates
                        .filter((c) => c.status !== 'pending' || c.id === saved.certificate_id)
                        .map((c) => (
                          <SelectItem key={c.id} value={String(c.id)} className="max-md:min-h-11">
                            <span className="flex min-w-0 flex-col">
                              <span dir="auto" className="truncate">
                                {c.name}
                              </span>
                              <span dir="ltr" className="truncate text-xs text-muted-foreground">
                                {c.domains.join(', ')}
                              </span>
                            </span>
                            {c.status === 'expired' && (
                              <span className="shrink-0 text-destructive">{t('cert.status.expired')}</span>
                            )}
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>
                </Field>
                <SubscriptionNameField
                  value={subscriptionName}
                  onChange={setSubscriptionName}
                  placeholder="x-ui"
                  disabled={saving}
                />
                <div>
                  <Button type="submit" disabled={saving} className="max-md:h-11 max-md:w-full">
                    {saving && <Spinner />}
                    {t('common.save')}
                  </Button>
                </div>
              </FieldGroup>
            </form>
            <ConfirmDialog
              open={confirming}
              onOpenChange={setConfirming}
              title={t('setting.enableHttps.title')}
              description={[
                t('setting.enableHttps.content'),
                ...(certificate && !CertDomains.covers(certificate.domains, host)
                  ? [t('setting.enableHttps.hostMismatch', { host })]
                  : []),
              ].join('\n')}
              confirmText={t('setting.enableHttps.confirm')}
              onConfirm={save}
            />
          </CardContent>
        </Card>
      </TabsContent>
      <TabsContent value="template" forceMount className="data-[state=inactive]:hidden">
        <SubscriptionTemplateCard templates={templates} />
      </TabsContent>
      <TabsContent value="theme">
        <ThemeCard />
      </TabsContent>
    </Tabs>
  )
}
