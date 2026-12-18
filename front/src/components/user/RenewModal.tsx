import { useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { UserApi, type UserItem } from '@/api/user'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { Formatter } from '@/utils/format'
import { RENEW_UNITS, Renewal, type RenewUnit } from '@/utils/renewal'

const MAX_COUNT = 999

// user 为要续期的用户，到期时间不为空；每次打开由父组件换 key 重新挂载
export function RenewModal({
  open,
  onOpenChange,
  user,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: UserItem | null
  onSaved: (user: UserItem) => void
}) {
  const { t, i18n } = useTranslation()
  const lang = i18n.resolvedLanguage ?? 'en-US'
  const formatter = useMemo(() => new Formatter(lang), [lang])

  const [count, setCount] = useState('1')
  const [unit, setUnit] = useState<RenewUnit>('month')
  const [now] = useState(() => new Date())
  const [loading, setLoading] = useState(false)

  const expired = !!user?.expire_at && new Date(user.expire_at) <= now
  const n = Number(count)
  const renewed =
    user?.expire_at && count !== '' && Number.isInteger(n) && n >= 1 && n <= MAX_COUNT
      ? new Renewal(n, unit).apply(Renewal.base(user.expire_at, now))
      : null

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!user || !renewed || loading) {
      return
    }
    setLoading(true)
    try {
      onSaved(await UserApi.setExpireAt(user, renewed.toISOString()))
      onOpenChange(false)
    } catch (err) {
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
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('user.renew.title')}</DialogTitle>
        </DialogHeader>
        {user && (
          <form noValidate onSubmit={submit} className="flex flex-col gap-5">
            <div className="flex flex-col gap-1.5">
              <div className="text-sm text-muted-foreground">{t('user.renew.current')}</div>
              <div className="flex items-center gap-2">
                <span>{user.expire_at ? formatter.date(user.expire_at) : ''}</span>
                {expired && <Badge variant="warning">{t('user.status.expired')}</Badge>}
              </div>
            </div>

            <Field>
              <FieldLabel htmlFor="renew-count">{t('user.renew.duration')}</FieldLabel>
              <div className="flex flex-wrap gap-2">
                <Input
                  id="renew-count"
                  type="number"
                  dir="ltr"
                  inputMode="numeric"
                  min={1}
                  max={MAX_COUNT}
                  step={1}
                  value={count}
                  className="min-w-30 flex-1"
                  onChange={(e) => setCount(e.target.value)}
                />
                <ToggleGroup
                  type="single"
                  variant="outline"
                  value={unit}
                  onValueChange={(v) => v && setUnit(v as RenewUnit)}
                  aria-label={t('user.renew.duration')}
                >
                  {RENEW_UNITS.map((u) => (
                    <ToggleGroupItem key={u} value={u} className="px-4">
                      {t(`user.renew.unit.${u}`)}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
              </div>
            </Field>

            <div className="flex flex-col gap-1.5">
              <div className="text-sm text-muted-foreground">{t('user.renew.result')}</div>
              <div className="font-semibold">{renewed ? formatter.date(renewed.toISOString()) : '—'}</div>
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={loading || !renewed}>
                {loading && <Spinner />}
                {t('user.renew.confirm')}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
