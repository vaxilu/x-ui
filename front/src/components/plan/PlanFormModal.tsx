import { Check, ChevronsUpDown } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import type { GroupItem } from '@/api/group'
import { PlanApi, TRAFFIC_RESETS, type PlanItem, type TrafficReset } from '@/api/plan'
import { SubscriptionName } from '@/api/setting'
import { SubscriptionNameField } from '@/components/SubscriptionNameField'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Command, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'

const GB = 2 ** 30

// 数值输入框失焦时把内容规整到 [0, max] 并按 digits 位小数取整；空串表示不限
function clampNumber(value: string, max: number, digits: number): string {
  if (value.trim() === '') {
    return ''
  }
  const n = Number(value)
  if (!Number.isFinite(n)) {
    return ''
  }
  const scale = 10 ** digits
  return String(Math.round(Math.min(Math.max(n, 0), max) * scale) / scale)
}

// plan 为 null 时添加，否则编辑该套餐；groups 为分组下拉的选项。
// 调用方每次打开时换 key 重新挂载，表单值按 plan 初始化
export function PlanFormModal({
  open,
  onOpenChange,
  plan,
  groups,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: PlanItem | null
  groups: GroupItem[]
  onSaved: (plan: PlanItem) => void
}) {
  const { t } = useTranslation()

  const [name, setName] = useState(plan?.name ?? '')
  const [subscriptionName, setSubscriptionName] = useState(plan?.subscription_name ?? '')
  const [remark, setRemark] = useState(plan?.remark ?? '')
  const [groupIds, setGroupIds] = useState<number[]>(plan?.group_ids ?? [])
  // 数值输入框的原始内容，空串表示不限
  const [trafficGb, setTrafficGb] = useState(
    plan?.traffic_limit ? String(Math.round((plan.traffic_limit / GB) * 100) / 100) : '',
  )
  const [trafficReset, setTrafficReset] = useState<TrafficReset>(plan?.traffic_reset ?? 'never')
  const [speed, setSpeed] = useState(plan?.speed_limit ? String(plan.speed_limit) : '')
  const [devices, setDevices] = useState(plan?.device_limit ? String(plan.device_limit) : '')
  const [nameError, setNameError] = useState<string>()
  const [loading, setLoading] = useState(false)

  const groupMap = new Map(groups.map((g) => [g.id, g.name]))
  const selectedNames = groupIds.flatMap((id) => groupMap.get(id) ?? [])

  function validateName(value: string) {
    const message = value.trim() ? undefined : t('plan.form.nameRequired')
    setNameError(message)
    return !message
  }

  function toggleGroup(id: number) {
    setGroupIds((ids) => (ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id]))
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading || !validateName(name) || !SubscriptionName.valid(subscriptionName)) {
      return
    }
    const input = {
      name: name.trim(),
      subscription_name: subscriptionName.trim(),
      remark: remark.trim(),
      group_ids: groupIds,
      traffic_limit: Math.round(Number(clampNumber(trafficGb, 1000000, 2)) * GB),
      traffic_reset: trafficReset,
      speed_limit: Number(clampNumber(speed, 100000, 0)),
      device_limit: Number(clampNumber(devices, 1000, 0)),
    }
    setLoading(true)
    try {
      onSaved(plan ? await PlanApi.update(plan.id, input) : await PlanApi.create(input))
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setNameError(t('plan.form.nameExists'))
        return
      }
      const key = PlanApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle>{plan ? t('plan.edit') : t('plan.add')}</DialogTitle>
        </DialogHeader>
        <form noValidate onSubmit={submit}>
          <FieldGroup>
            <Field data-invalid={!!nameError}>
              <FieldLabel htmlFor="plan-name">{t('plan.form.name')}</FieldLabel>
              <Input
                id="plan-name"
                value={name}
                maxLength={255}
                aria-invalid={!!nameError}
                onChange={(e) => {
                  setName(e.target.value)
                  setNameError(undefined)
                }}
                onBlur={(e) => validateName(e.target.value)}
              />
              <FieldError>{nameError}</FieldError>
            </Field>
            <SubscriptionNameField
              value={subscriptionName}
              onChange={setSubscriptionName}
              placeholder={t('subscriptionName.inherit')}
              disabled={loading}
            />
            <Field>
              <FieldLabel htmlFor="plan-remark">{t('plan.form.remark')}</FieldLabel>
              <Input id="plan-remark" value={remark} maxLength={255} onChange={(e) => setRemark(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="plan-groups">{t('plan.form.groups')}</FieldLabel>
              {/* modal 让弹层在对话框里也能滚动 */}
              <Popover modal>
                <PopoverTrigger asChild>
                  <Button
                    id="plan-groups"
                    type="button"
                    variant="outline"
                    role="combobox"
                    className="h-auto min-h-9 w-full justify-between py-1.5 font-normal"
                  >
                    <span className="flex min-w-0 flex-wrap gap-1">
                      {selectedNames.map((n) => (
                        <Badge key={n} variant="secondary" className="max-w-full min-w-0">
                          <span dir="auto" className="truncate">
                            {n}
                          </span>
                        </Badge>
                      ))}
                    </span>
                    <ChevronsUpDown className="opacity-50" />
                  </Button>
                </PopoverTrigger>
                <PopoverContent className="w-(--radix-popover-trigger-width) p-0" align="start">
                  <Command>
                    <CommandInput />
                    <CommandList>
                      {groups.map((g) => (
                        <CommandItem key={g.id} value={`${g.id} ${g.name}`} onSelect={() => toggleGroup(g.id)}>
                          <Check className={groupIds.includes(g.id) ? 'opacity-100' : 'opacity-0'} />
                          <span dir="auto" className="truncate">
                            {g.name}
                          </span>
                        </CommandItem>
                      ))}
                    </CommandList>
                  </Command>
                </PopoverContent>
              </Popover>
            </Field>
            <Field>
              <FieldLabel htmlFor="plan-traffic">{t('plan.form.traffic')}</FieldLabel>
              <Input
                id="plan-traffic"
                type="number"
                inputMode="decimal"
                min={0}
                max={1000000}
                step={0.01}
                value={trafficGb}
                placeholder={t('plan.unlimited')}
                onChange={(e) => setTrafficGb(e.target.value)}
                onBlur={(e) => setTrafficGb(clampNumber(e.target.value, 1000000, 2))}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="plan-traffic-reset">{t('plan.form.trafficReset')}</FieldLabel>
              <Select value={trafficReset} onValueChange={(v) => setTrafficReset(v as TrafficReset)}>
                <SelectTrigger id="plan-traffic-reset" className="w-full">
                  <SelectValue>
                    <span className="truncate">{t(`plan.form.trafficResetOption.${trafficReset}`)}</span>
                  </SelectValue>
                </SelectTrigger>
                <SelectContent position="popper" className="max-w-(--radix-select-trigger-width)">
                  {TRAFFIC_RESETS.map((r) => (
                    <SelectItem key={r} value={r} className="max-md:min-h-11">
                      {t(`plan.form.trafficResetOption.${r}`)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="plan-speed">{t('plan.form.speed')}</FieldLabel>
              <Input
                id="plan-speed"
                type="number"
                inputMode="numeric"
                min={0}
                max={100000}
                step={1}
                value={speed}
                placeholder={t('plan.unlimited')}
                onChange={(e) => setSpeed(e.target.value)}
                onBlur={(e) => setSpeed(clampNumber(e.target.value, 100000, 0))}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="plan-devices">{t('plan.form.devices')}</FieldLabel>
              <Input
                id="plan-devices"
                type="number"
                inputMode="numeric"
                min={0}
                max={1000}
                step={1}
                value={devices}
                placeholder={t('plan.unlimited')}
                onChange={(e) => setDevices(e.target.value)}
                onBlur={(e) => setDevices(clampNumber(e.target.value, 1000, 0))}
              />
            </Field>
            <DialogFooter>
              <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={loading}>
                {loading && <Spinner />}
                {t('common.save')}
              </Button>
            </DialogFooter>
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  )
}
