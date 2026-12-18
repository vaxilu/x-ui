import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { GroupApi, type GroupItem } from '@/api/group'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'

// group 为 null 时添加，否则编辑该分组
export function GroupFormModal({
  open,
  onOpenChange,
  group,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: GroupItem | null
  onSaved: (group: GroupItem) => void
}) {
  const { t } = useTranslation()
  const [loading, setLoading] = useState(false)

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{group ? t('group.edit') : t('group.add')}</DialogTitle>
        </DialogHeader>
        {/* DialogContent 关闭后卸载，表单每次打开都从 group 重新初始化 */}
        <GroupForm
          group={group}
          loading={loading}
          setLoading={setLoading}
          onCancel={() => onOpenChange(false)}
          onSaved={(saved) => {
            onSaved(saved)
            onOpenChange(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}

function GroupForm({
  group,
  loading,
  setLoading,
  onCancel,
  onSaved,
}: {
  group: GroupItem | null
  loading: boolean
  setLoading: (loading: boolean) => void
  onCancel: () => void
  onSaved: (group: GroupItem) => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(group?.name ?? '')
  const [remark, setRemark] = useState(group?.remark ?? '')
  const [nameError, setNameError] = useState<string>()

  function validateName(value: string) {
    const message = value.trim() ? undefined : t('group.form.nameRequired')
    setNameError(message)
    return !message
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading || !validateName(name)) {
      return
    }
    const input = { name: name.trim(), remark: remark.trim() }
    setLoading(true)
    try {
      onSaved(group ? await GroupApi.update(group.id, input) : await GroupApi.create(input))
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setNameError(t('group.form.nameExists'))
        return
      }
      const key = GroupApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  return (
    <form noValidate onSubmit={submit} className="flex flex-col gap-6">
      <FieldGroup>
        <Field data-invalid={!!nameError}>
          <FieldLabel htmlFor="group-name">{t('group.form.name')}</FieldLabel>
          <Input
            id="group-name"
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
        <Field>
          <FieldLabel htmlFor="group-remark">{t('group.form.remark')}</FieldLabel>
          <Input id="group-remark" value={remark} maxLength={255} onChange={(e) => setRemark(e.target.value)} />
        </Field>
      </FieldGroup>
      <DialogFooter>
        <Button type="button" variant="outline" disabled={loading} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        <Button type="submit" disabled={loading}>
          {loading && <Spinner />}
          {t('common.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
