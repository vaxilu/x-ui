import { Check, ChevronsUpDown } from 'lucide-react'
import { useEffect, useEffectEvent, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import type { GroupItem } from '@/api/group'
import type { InboundInput } from '@/api/inbound'
import { NodeApi, type CoreVersions, type NodeDetail, type NodeItem } from '@/api/node'
import { NodeInbounds } from '@/components/node/NodeInbounds'
import { VersionSelect } from '@/components/node/VersionSelect'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Command, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'
import { cn } from '@/lib/utils'

type RequiredField = 'name' | 'address' | 'xrayVersion'

const REQUIRED_MESSAGES = {
  name: 'node.form.nameRequired',
  address: 'node.form.addressRequired',
  xrayVersion: 'node.form.xrayVersionRequired',
} as const satisfies Record<RequiredField, string>

// 多选分组：弹层里可搜索，选中的分组以标签显示在触发按钮上
function GroupSelect({
  id,
  groups,
  value,
  onChange,
}: {
  id: string
  groups: GroupItem[]
  value: number[]
  onChange: (value: number[]) => void
}) {
  const selected = groups.filter((g) => value.includes(g.id))
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button id={id} type="button" variant="outline" className="h-auto min-h-9 w-full justify-between font-normal">
          <span className="flex min-w-0 flex-wrap gap-1">
            {selected.map((g) => (
              <Badge key={g.id} variant="secondary" className="max-w-full min-w-0">
                <span dir="auto" className="truncate">
                  {g.name}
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
            {groups.map((g) => {
              const checked = value.includes(g.id)
              return (
                <CommandItem
                  key={g.id}
                  value={g.name}
                  onSelect={() => onChange(checked ? value.filter((v) => v !== g.id) : [...value, g.id])}
                >
                  <Check className={cn(checked ? 'opacity-100' : 'opacity-0')} />
                  <span dir="auto" className="truncate">
                    {g.name}
                  </span>
                </CommandItem>
              )
            })}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}

// node 为 null 时添加，否则编辑该节点；groups 为分组下拉的选项
export function NodeFormModal({
  open,
  onOpenChange,
  node,
  groups,
  onCreated,
  onUpdated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  node: NodeItem | null
  groups: GroupItem[]
  onCreated: (node: NodeDetail) => void
  onUpdated: (node: NodeItem) => void
}) {
  const { t } = useTranslation()

  const [name, setName] = useState('')
  const [address, setAddress] = useState('')
  const [remark, setRemark] = useState('')
  const [groupIds, setGroupIds] = useState<number[]>([])
  const [xrayVersion, setXrayVersion] = useState('')
  const [versions, setVersions] = useState<CoreVersions | null>(null)
  const [versionsLoading, setVersionsLoading] = useState(false)
  // 添加节点时暂存的协议，随节点一起提交
  const [inbounds, setInbounds] = useState<InboundInput[]>([])
  const [errors, setErrors] = useState<Partial<Record<RequiredField, string>>>({})
  const [nameTaken, setNameTaken] = useState(false)
  const [loading, setLoading] = useState(false)

  // 每次打开时用当前节点重置表单
  const [prevOpen, setPrevOpen] = useState(open)
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) {
      setName(node?.name ?? '')
      setAddress(node?.address ?? '')
      setRemark(node?.remark ?? '')
      setGroupIds([...(node?.group_ids ?? [])])
      setXrayVersion(node?.xray_version ?? '')
      setVersions(null)
      setVersionsLoading(true)
      setInbounds([])
      setErrors({})
      setNameTaken(false)
    }
  }

  function showError(err: unknown) {
    const key = NodeApi.errorKey(err)
    if (key) {
      toast.error(t(key as 'error.server'))
    }
  }

  const onVersions = useEffectEvent((list: CoreVersions) => {
    setVersions(list)
    if (!node) {
      setXrayVersion((v) => v || list.latest)
      setErrors((e) => ({ ...e, xrayVersion: undefined }))
    }
  })
  const onVersionsError = useEffectEvent(showError)

  useEffect(() => {
    if (!open) {
      return
    }
    let current = true
    NodeApi.xrayVersions()
      .then(
        (list) => current && onVersions(list),
        (err) => current && onVersionsError(err),
      )
      .finally(() => current && setVersionsLoading(false))
    return () => {
      current = false
    }
  }, [open])

  function validate(field: RequiredField, value: string) {
    const message = value.trim() ? undefined : t(REQUIRED_MESSAGES[field])
    setErrors((e) => ({ ...e, [field]: message }))
    return !message
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading) {
      return
    }
    const ok = [validate('name', name), validate('address', address), validate('xrayVersion', xrayVersion)].every(Boolean)
    if (!ok) {
      return
    }
    const input = {
      name: name.trim(),
      address: address.trim(),
      remark: remark.trim(),
      group_ids: groupIds,
      xray_version: xrayVersion,
    }
    setLoading(true)
    try {
      if (node) {
        onUpdated(await NodeApi.update(node.id, input))
      } else {
        onCreated(await NodeApi.create({ ...input, inbounds }))
      }
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setNameTaken(true)
        return
      }
      showError(err)
    } finally {
      setLoading(false)
    }
  }

  const nameError = errors.name ?? (nameTaken ? t('node.form.nameExists') : undefined)

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-[480px]">
        <DialogHeader>
          <DialogTitle>{node ? t('node.edit') : t('node.add')}</DialogTitle>
        </DialogHeader>
        <form noValidate onSubmit={submit} className="flex min-w-0 flex-col gap-6">
          <FieldGroup>
            <Field data-invalid={!!nameError}>
              <FieldLabel htmlFor="node-name">{t('node.form.name')}</FieldLabel>
              <Input
                id="node-name"
                value={name}
                maxLength={255}
                aria-invalid={!!nameError}
                onChange={(e) => {
                  setName(e.target.value)
                  setNameTaken(false)
                }}
                onBlur={(e) => validate('name', e.target.value)}
              />
              <FieldError>{nameError}</FieldError>
            </Field>
            <Field data-invalid={!!errors.address}>
              <FieldLabel htmlFor="node-address">{t('node.form.address')}</FieldLabel>
              <Input
                id="node-address"
                dir="ltr"
                value={address}
                maxLength={255}
                autoCapitalize="off"
                spellCheck={false}
                aria-invalid={!!errors.address}
                onChange={(e) => setAddress(e.target.value)}
                onBlur={(e) => validate('address', e.target.value)}
              />
              <FieldError>{errors.address}</FieldError>
            </Field>
            <Field>
              <FieldLabel htmlFor="node-remark">{t('node.form.remark')}</FieldLabel>
              <Input id="node-remark" value={remark} maxLength={255} onChange={(e) => setRemark(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="node-groups">{t('node.form.groups')}</FieldLabel>
              <GroupSelect id="node-groups" groups={groups} value={groupIds} onChange={setGroupIds} />
            </Field>
            <Field data-invalid={!!errors.xrayVersion}>
              <FieldLabel htmlFor="node-xray-version">{t('node.form.xrayVersion')}</FieldLabel>
              <VersionSelect
                id="node-xray-version"
                versions={versions}
                loading={versionsLoading}
                invalid={!!errors.xrayVersion}
                value={xrayVersion}
                onChange={(v) => {
                  setXrayVersion(v)
                  validate('xrayVersion', v)
                }}
              />
              <FieldError>{errors.xrayVersion}</FieldError>
            </Field>
            <NodeInbounds nodeId={node?.id ?? null} staged={inbounds} onStagedChange={setInbounds} />
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={loading}>
              {loading && <Spinner />}
              {t('common.save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
