import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SubscriptionName, SubscriptionTemplateApi, type SubscriptionTemplate, type TemplateFormat } from '@/api/setting'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { SubscriptionNameField } from '@/components/SubscriptionNameField'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { FieldGroup } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'

const FORMAT_NAMES: Record<TemplateFormat, string> = { clash: 'Clash', stash: 'Stash', 'sing-box': 'sing-box' }

// templates 为服务端正在使用的模板，每种格式一份
export function SubscriptionTemplateCard({ templates }: { templates: SubscriptionTemplate[] }) {
  const { t } = useTranslation()
  const [drafts, setDrafts] = useState(templates)
  const [format, setFormat] = useState<TemplateFormat>('clash')
  const [saving, setSaving] = useState(false)
  const [confirming, setConfirming] = useState(false)

  const draft = drafts.find((d) => d.format === format)!

  function edit(template: SubscriptionTemplate) {
    setDrafts((all) => all.map((d) => (d.format === template.format ? template : d)))
  }

  async function save(reset = false) {
    setSaving(true)
    try {
      const saved = reset
        ? await SubscriptionTemplateApi.update(format, '')
        : await SubscriptionTemplateApi.update(format, draft.content, draft.subscription_name.trim())
      edit(reset ? { ...draft, content: saved.content } : saved)
      toast.success(t('common.saved'))
    } catch (err) {
      const key = SubscriptionTemplateApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setSaving(false)
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!saving && SubscriptionName.valid(draft.subscription_name)) {
      void save()
    }
  }

  return (
    <Card className="w-full md:max-w-4xl">
      <CardContent>
        <form onSubmit={submit}>
          <FieldGroup>
            <ToggleGroup
              type="single"
              variant="outline"
              value={format}
              disabled={saving}
              onValueChange={(v) => v && setFormat(v as TemplateFormat)}
              aria-label={t('setting.template.format')}
            >
              {drafts.map((d) => (
                <ToggleGroupItem key={d.format} value={d.format} className="px-4 max-md:h-11">
                  {FORMAT_NAMES[d.format]}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
            <SubscriptionNameField
              key={format}
              value={draft.subscription_name}
              onChange={(subscription_name) => edit({ ...draft, subscription_name })}
              placeholder={t('subscriptionName.global')}
              disabled={saving}
            />
            <Textarea
              // 切换格式后从头显示，撤销记录也不混在一起
              key={`content-${format}`}
              dir="ltr"
              value={draft.content}
              disabled={saving}
              wrap="off"
              autoCapitalize="off"
              autoComplete="off"
              spellCheck={false}
              aria-label={`${t('setting.tab.template')} ${FORMAT_NAMES[format]}`}
              className="h-[60vh] min-h-60 resize-y field-sizing-fixed font-mono md:text-[13px]"
              onChange={(e) => edit({ ...draft, content: e.target.value })}
            />
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={saving} className="max-md:h-11 max-md:flex-1">
                {saving && <Spinner />}
                {t('common.save')}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={saving}
                className="max-md:h-11 max-md:flex-1"
                onClick={() => setConfirming(true)}
              >
                {t('setting.template.reset')}
              </Button>
            </div>
          </FieldGroup>
        </form>
        <ConfirmDialog
          open={confirming}
          onOpenChange={setConfirming}
          title={t('setting.template.reset')}
          description={t('setting.template.resetConfirm', { format: FORMAT_NAMES[format] })}
          confirmText={t('setting.template.reset')}
          onConfirm={() => save(true)}
        />
      </CardContent>
    </Card>
  )
}
