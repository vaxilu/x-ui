import { CalendarIcon } from 'lucide-react'
import { useMemo, useState, type FormEvent } from 'react'
import { ar, enUS, zhCN, zhTW } from 'react-day-picker/locale'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import type { PlanItem } from '@/api/plan'
import { UserApi, type Role, type UserInput, type UserItem } from '@/api/user'
import { Button } from '@/components/ui/button'
import { Calendar } from '@/components/ui/calendar'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import type { Locale } from '@/locales'
import { useAuthStore } from '@/stores/auth'
import { Clipboard } from '@/utils/clipboard'
import { Formatter } from '@/utils/format'

const MIN_PASSWORD = 8
// 套餐下拉里「无套餐」选项的值，Select 不接受空串
const NO_PLAN = 'none'

const CALENDAR_LOCALES: Record<Locale, typeof enUS> = { 'zh-CN': zhCN, 'zh-TW': zhTW, 'en-US': enUS, ar }

type FormField = 'username' | 'password'

// user 为 null 时添加，否则编辑该用户；plans 为套餐下拉的选项
// 表单值只在挂载时按 user 初始化，每次打开由父组件换 key 重新挂载
export function UserFormModal({
  open,
  onOpenChange,
  user,
  plans,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: UserItem | null
  plans: PlanItem[]
  onSaved: (user: UserItem) => void
}) {
  const { t, i18n } = useTranslation()
  const authId = useAuthStore((s) => s.id)
  const lang = i18n.resolvedLanguage ?? 'en-US'
  const formatter = useMemo(() => new Formatter(lang), [lang])

  const [username, setUsername] = useState(user?.username ?? '')
  const [remark, setRemark] = useState(user?.remark ?? '')
  const [role, setRole] = useState<Role>(user?.role ?? 'user')
  const [password, setPassword] = useState('')
  const [enabled, setEnabled] = useState(user ? user.enabled : true)
  // 0 表示无套餐
  const [planId, setPlanId] = useState(user?.plan_id ?? 0)
  // null 表示不限；日历选出的是所选日期当地 0 点
  const [expireAt, setExpireAt] = useState<Date | null>(user?.expire_at ? new Date(user.expire_at) : null)
  const [dateOpen, setDateOpen] = useState(false)
  const [errors, setErrors] = useState<Partial<Record<FormField, string>>>({})
  const [loading, setLoading] = useState(false)

  // 当前登录的管理员不能改为普通用户，也不能禁用自己
  const self = user !== null && user.id === authId
  // 编辑已有的管理员时密码留空表示不改；新建管理员或把普通用户改为管理员时必填
  const passwordRequired = user?.role !== 'admin'

  const planSummary = (p: PlanItem) => {
    const unlimited = t('plan.unlimited')
    return [
      t('plan.summary.traffic', { v: p.traffic_limit ? formatter.bytes(p.traffic_limit) : unlimited }),
      t('plan.summary.speed', { v: p.speed_limit ? formatter.mbps(p.speed_limit) : unlimited }),
      t('plan.summary.devices', { v: p.device_limit ? formatter.number(p.device_limit) : unlimited }),
    ].join(' · ')
  }
  const selectedPlan = plans.find((p) => p.id === planId)

  function passwordError(value: string): string | undefined {
    if (role !== 'admin') {
      return undefined
    }
    if (value === '') {
      return passwordRequired ? t('user.form.passwordRequired') : undefined
    }
    return value.length >= MIN_PASSWORD ? undefined : t('user.form.passwordTooShort')
  }

  function validate(field: FormField, value: string): boolean {
    const message =
      field === 'username' ? (value.trim() ? undefined : t('user.form.usernameRequired')) : passwordError(value)
    setErrors((e) => ({ ...e, [field]: message }))
    return !message
  }

  async function copyUuid() {
    try {
      await Clipboard.copy(user?.uuid ?? '')
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('common.copyFailed'))
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading) {
      return
    }
    const ok = [validate('username', username), validate('password', password)].every(Boolean)
    if (!ok) {
      return
    }
    const input: UserInput = {
      username: username.trim(),
      remark: remark.trim(),
      role,
      password: role === 'admin' ? password : '',
      enabled,
      plan_id: planId,
      expire_at: expireAt === null ? null : expireAt.toISOString(),
    }
    setLoading(true)
    try {
      onSaved(user ? await UserApi.update(user.id, input) : await UserApi.create(input))
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setErrors((e) => ({ ...e, username: t('user.form.usernameExists') }))
        return
      }
      const key = UserApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{user ? t('user.edit') : t('user.add')}</DialogTitle>
        </DialogHeader>
        <form noValidate onSubmit={submit} className="flex flex-col gap-6">
          <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
            <Field data-invalid={!!errors.username}>
              <FieldLabel htmlFor="user-username">{t('user.form.username')}</FieldLabel>
              <Input
                id="user-username"
                value={username}
                maxLength={64}
                autoCapitalize="off"
                autoComplete="off"
                spellCheck={false}
                aria-invalid={!!errors.username}
                onChange={(e) => {
                  setUsername(e.target.value)
                  setErrors((er) => ({ ...er, username: undefined }))
                }}
                onBlur={(e) => validate('username', e.target.value)}
              />
              <FieldError>{errors.username}</FieldError>
            </Field>
            <Field>
              <FieldLabel htmlFor="user-remark">{t('user.form.remark')}</FieldLabel>
              <Input id="user-remark" value={remark} maxLength={255} onChange={(e) => setRemark(e.target.value)} />
            </Field>

            <Field>
              <FieldLabel id="user-role-label">{t('user.form.role')}</FieldLabel>
              <RadioGroup
                value={role}
                onValueChange={(v) => {
                  setRole(v as Role)
                  setErrors((e) => ({ ...e, password: undefined }))
                }}
                aria-labelledby="user-role-label"
                className="flex h-9 flex-wrap items-center gap-x-6"
              >
                <div className="flex items-center gap-2">
                  <RadioGroupItem value="user" id="user-role-user" disabled={self} />
                  <Label htmlFor="user-role-user">{t('user.form.roleUser')}</Label>
                </div>
                <div className="flex items-center gap-2">
                  <RadioGroupItem value="admin" id="user-role-admin" />
                  <Label htmlFor="user-role-admin">{t('user.form.roleAdmin')}</Label>
                </div>
              </RadioGroup>
            </Field>
            {role === 'admin' ? (
              <Field data-invalid={!!errors.password}>
                <FieldLabel htmlFor="user-password">{t('user.form.password')}</FieldLabel>
                <Input
                  id="user-password"
                  type="password"
                  dir="ltr"
                  value={password}
                  maxLength={255}
                  autoComplete="new-password"
                  placeholder={passwordRequired ? '' : t('user.form.keepUnchanged')}
                  aria-invalid={!!errors.password}
                  onChange={(e) => {
                    setPassword(e.target.value)
                    validate('password', e.target.value)
                  }}
                  onBlur={(e) => validate('password', e.target.value)}
                />
                <FieldError>{errors.password}</FieldError>
              </Field>
            ) : (
              <div className="max-sm:hidden" />
            )}

            <Field>
              <FieldLabel htmlFor="user-plan">{t('user.form.plan')}</FieldLabel>
              <Select value={planId ? String(planId) : NO_PLAN} onValueChange={(v) => setPlanId(v === NO_PLAN ? 0 : Number(v))}>
                <SelectTrigger id="user-plan" className="w-full">
                  <SelectValue>
                    <span dir="auto" className="truncate">
                      {selectedPlan ? selectedPlan.name : t('user.filter.noPlan')}
                    </span>
                  </SelectValue>
                </SelectTrigger>
                <SelectContent position="popper" className="max-w-(--radix-select-trigger-width)">
                  <SelectItem value={NO_PLAN}>{t('user.filter.noPlan')}</SelectItem>
                  {plans.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)} textValue={p.name}>
                      <div className="flex min-w-0 flex-col py-0.5">
                        <span dir="auto" className="truncate">
                          {p.name}
                        </span>
                        <span className="text-xs whitespace-normal text-muted-foreground">{planSummary(p)}</span>
                      </div>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="user-expire">{t('user.form.expireAt')}</FieldLabel>
              <Popover open={dateOpen} onOpenChange={setDateOpen}>
                <PopoverTrigger asChild>
                  <Button id="user-expire" type="button" variant="outline" className="w-full justify-start font-normal">
                    <CalendarIcon />
                    {expireAt ? (
                      formatter.date(expireAt.toISOString())
                    ) : (
                      <span className="text-muted-foreground">{t('user.form.unlimited')}</span>
                    )}
                  </Button>
                </PopoverTrigger>
                <PopoverContent className="w-auto p-0" align="start">
                  <Calendar
                    mode="single"
                    locale={CALENDAR_LOCALES[lang as Locale] ?? enUS}
                    dir={i18n.dir(lang)}
                    selected={expireAt ?? undefined}
                    defaultMonth={expireAt ?? undefined}
                    onSelect={(d) => {
                      setExpireAt(d ?? null)
                      setDateOpen(false)
                    }}
                  />
                  <div className="border-t p-2">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="w-full"
                      onClick={() => {
                        setExpireAt(null)
                        setDateOpen(false)
                      }}
                    >
                      {t('user.form.unlimited')}
                    </Button>
                  </div>
                </PopoverContent>
              </Popover>
            </Field>

            {user && (
              <Field className="sm:col-span-2">
                <FieldLabel htmlFor="user-uuid">{t('user.form.uuid')}</FieldLabel>
                <div className="flex gap-2">
                  <Input id="user-uuid" value={user.uuid} readOnly dir="ltr" className="flex-1 font-mono" />
                  <Button type="button" variant="outline" onClick={copyUuid}>
                    {t('common.copy')}
                  </Button>
                </div>
              </Field>
            )}
          </div>

          <DialogFooter className="flex-row items-center justify-between">
            <div className="flex items-center gap-2">
              <Switch id="user-enabled" checked={enabled} disabled={self} onCheckedChange={setEnabled} />
              <Label htmlFor="user-enabled">{t('user.form.enabled')}</Label>
            </div>
            <div className="flex gap-2">
              <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={loading}>
                {loading && <Spinner />}
                {t('common.save')}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
