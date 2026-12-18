import { Plus, Tag } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { GroupApi, type GroupItem } from '@/api/group'
import { PlanApi, type PlanItem, type TrafficReset } from '@/api/plan'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { PlanFormModal } from '@/components/plan/PlanFormModal'
import { RowActions, type RowAction } from '@/components/RowActions'
import { TagList } from '@/components/TagList'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/use-media-query'
import { Formatter } from '@/utils/format'

interface PlanRow {
  plan: PlanItem
  // 按 group_ids 查到的分组名，分组列表里没有的 id 不显示
  groups: string[]
  traffic: string
  // 流量重置方式，不重置时为空串
  trafficReset: string
  speed: string
  devices: string
  users: string
}

type PlanAction = 'edit' | 'delete'

export default function PlansPage() {
  const { t, i18n } = useTranslation()
  const wide = useMediaQuery('(min-width: 1024px)')
  const locale = i18n.resolvedLanguage ?? 'en-US'
  const formatter = useMemo(() => new Formatter(locale), [locale])

  const [plans, setPlans] = useState<PlanItem[]>([])
  const [groups, setGroups] = useState<GroupItem[]>([])
  const [loaded, setLoaded] = useState(false)
  // 并发刷新时只采用最后一次请求的结果
  const loadSeq = useRef(0)

  const [formOpen, setFormOpen] = useState(false)
  const [formPlan, setFormPlan] = useState<PlanItem | null>(null)
  // 每次打开表单换 key，让表单按当前套餐重新初始化
  const [formKey, setFormKey] = useState(0)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deletePlan, setDeletePlan] = useState<PlanItem | null>(null)

  const showError = useCallback(
    (err: unknown) => {
      const key = PlanApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    },
    [t],
  )

  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    try {
      const list = await PlanApi.list()
      if (seq === loadSeq.current) {
        setPlans(list)
        setLoaded(true)
      }
    } catch (err) {
      if (seq === loadSeq.current) {
        showError(err)
      }
    }
  }, [showError])

  // 分组在进入页面和打开套餐表单时加载
  const loadGroups = useCallback(async () => {
    try {
      setGroups(await GroupApi.list())
    } catch (err) {
      const key = GroupApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    }
  }, [t])

  useEffect(() => {
    void load()
    void loadGroups()
  }, [load, loadGroups])

  const trafficResetText = useCallback(
    (reset: TrafficReset): string => {
      switch (reset) {
        case 'never':
          return ''
        case 'month_start':
        case 'user_day':
          return t(`plan.trafficReset.${reset}`)
        default: {
          const unknown: never = reset
          throw new Error(`unknown traffic reset: ${String(unknown)}`)
        }
      }
    },
    [t],
  )

  const rows = useMemo<PlanRow[]>(() => {
    const groupMap = new Map(groups.map((g) => [g.id, g.name]))
    const unlimited = t('plan.unlimited')
    return plans.map((plan) => ({
      plan,
      groups: plan.group_ids.flatMap((id) => groupMap.get(id) ?? []),
      traffic: plan.traffic_limit ? formatter.bytes(plan.traffic_limit) : unlimited,
      trafficReset: trafficResetText(plan.traffic_reset),
      speed: plan.speed_limit ? formatter.mbps(plan.speed_limit) : unlimited,
      devices: plan.device_limit ? formatter.number(plan.device_limit) : unlimited,
      users: formatter.number(plan.user_count),
    }))
  }, [plans, groups, formatter, t, trafficResetText])

  const actions: RowAction<PlanAction>[] = [
    { key: 'edit', label: t('plan.action.edit') },
    { key: 'delete', label: t('plan.action.delete'), danger: true },
  ]

  function openForm(plan: PlanItem | null) {
    setFormPlan(plan)
    setFormKey((k) => k + 1)
    setFormOpen(true)
    void loadGroups()
  }

  function onSaved() {
    toast.success(t('common.saved'))
    void load()
  }

  async function confirmDelete() {
    if (!deletePlan) {
      return
    }
    try {
      await PlanApi.delete(deletePlan.id)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t('plan.error.inUse'))
      } else {
        showError(err)
      }
    }
    void load()
  }

  function onAction(action: PlanAction, plan: PlanItem) {
    switch (action) {
      case 'edit':
        openForm(plan)
        break
      case 'delete':
        setDeletePlan(plan)
        setDeleteOpen(true)
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${String(unknown)}`)
      }
    }
  }

  const moreLabel = (row: PlanRow) => t('plan.moreGroups', { n: row.groups.length - 2 })

  let content
  if (!loaded) {
    content = (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  } else if (plans.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Tag />
          </EmptyMedia>
          <EmptyTitle className="text-base font-normal text-muted-foreground">{t('plan.empty')}</EmptyTitle>
        </EmptyHeader>
        <EmptyContent>
          <Button onClick={() => openForm(null)}>{t('plan.add')}</Button>
        </EmptyContent>
      </Empty>
    )
  } else {
    content = (
      <>
        <div className="flex justify-end">
          <Button className="max-md:w-full" onClick={() => openForm(null)}>
            <Plus />
            {t('plan.add')}
          </Button>
        </div>
        {wide ? (
          <Table className="table-fixed">
            <TableHeader>
              <TableRow>
                <TableHead className="w-[20%]">{t('plan.column.name')}</TableHead>
                <TableHead className="w-[20%]">{t('plan.column.groups')}</TableHead>
                <TableHead className="w-[16%]">{t('plan.column.traffic')}</TableHead>
                <TableHead className="w-[12%]">{t('plan.column.speed')}</TableHead>
                <TableHead className="w-[10%]">{t('plan.column.devices')}</TableHead>
                <TableHead className="w-[10%]">{t('plan.column.users')}</TableHead>
                <TableHead className="w-[8%]">
                  <span className="sr-only">{t('plan.column.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.plan.id}>
                  <TableCell>
                    <div className="truncate font-semibold" title={row.plan.name}>
                      {row.plan.name}
                    </div>
                    {row.plan.remark && (
                      <div className="mt-1 truncate text-xs text-muted-foreground" title={row.plan.remark}>
                        {row.plan.remark}
                      </div>
                    )}
                  </TableCell>
                  <TableCell>
                    <TagList tags={row.groups} moreLabel={moreLabel(row)} dir="auto" />
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <div>{row.traffic}</div>
                    {row.trafficReset && <div className="text-xs text-muted-foreground">{row.trafficReset}</div>}
                  </TableCell>
                  <TableCell>{row.speed}</TableCell>
                  <TableCell>{row.devices}</TableCell>
                  <TableCell>{row.users}</TableCell>
                  <TableCell>
                    <div className="flex justify-end">
                      <RowActions actions={actions} onSelect={(a) => onAction(a, row.plan)} />
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
            {rows.map((row) => (
              <Card key={row.plan.id} className="py-4">
                <CardContent className="flex flex-col gap-3 px-4">
                  <div className="flex items-start gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="font-semibold wrap-anywhere">{row.plan.name}</div>
                      {row.plan.remark && (
                        <div className="mt-0.5 text-sm text-muted-foreground wrap-anywhere">{row.plan.remark}</div>
                      )}
                    </div>
                    <div className="-me-2 -mt-1 shrink-0">
                      <RowActions actions={actions} onSelect={(a) => onAction(a, row.plan)} />
                    </div>
                  </div>
                  {row.groups.length > 0 && <TagList tags={row.groups} moreLabel={moreLabel(row)} dir="auto" />}
                  <dl className="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
                    <div>
                      <dt className="text-muted-foreground">{t('plan.column.traffic')}</dt>
                      <dd>{row.traffic}</dd>
                      {row.trafficReset && <dd className="text-xs text-muted-foreground">{row.trafficReset}</dd>}
                    </div>
                    <div>
                      <dt className="text-muted-foreground">{t('plan.column.speed')}</dt>
                      <dd>{row.speed}</dd>
                    </div>
                    <div>
                      <dt className="text-muted-foreground">{t('plan.column.devices')}</dt>
                      <dd>{row.devices}</dd>
                    </div>
                    <div>
                      <dt className="text-muted-foreground">{t('plan.column.users')}</dt>
                      <dd>{row.users}</dd>
                    </div>
                  </dl>
                </CardContent>
              </Card>
            ))}
          </div>
        )}
      </>
    )
  }

  return (
    <div className="flex flex-1 flex-col gap-4 tabular-nums">
      {content}
      <PlanFormModal
        key={formKey}
        open={formOpen}
        onOpenChange={setFormOpen}
        plan={formPlan}
        groups={groups}
        onSaved={onSaved}
      />
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={t('plan.delete.title')}
        description={t('plan.delete.content', { name: deletePlan?.name ?? '' })}
        confirmText={t('plan.delete.confirm')}
        onConfirm={confirmDelete}
      />
    </div>
  )
}
