import { ChevronLeft, ChevronRight, MoreHorizontal, Plus, Search } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'

import { PlanApi, type PlanItem } from '@/api/plan'
import { USER_STATUSES, UserApi, type UserItem, type UserStatus } from '@/api/user'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { RowActions, type RowAction } from '@/components/RowActions'
import { UsageBar } from '@/components/node/UsageBar'
import { RenewModal } from '@/components/user/RenewModal'
import { SubscriptionModal } from '@/components/user/SubscriptionModal'
import { UserFormModal } from '@/components/user/UserFormModal'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/use-media-query'
import { useAuthStore } from '@/stores/auth'
import { Formatter } from '@/utils/format'

const DEFAULT_SIZE = 20
const SEARCH_DELAY = 300
const DAY = 86_400_000

type PlanFilter = number | 'none' | 'all'

// 列表的筛选和分页，与 URL query 一一对应；取默认值的项不写进 query
class Filters {
  constructor(
    readonly q: string,
    readonly status: UserStatus | 'all',
    // 套餐 id，none 为无套餐
    readonly plan: PlanFilter,
    readonly page: number,
    readonly size: number,
  ) {}

  // plans 为 null 时套餐还没加载，暂时接受任意套餐 id
  static parse(params: URLSearchParams, plans: Map<number, PlanItem> | null): Filters {
    const status = params.get('status') ?? ''
    const plan = params.get('plan') ?? ''
    const page = params.get('page') ?? ''
    const size = Number(params.get('size'))
    let planFilter: PlanFilter = 'all'
    if (plan === 'none') {
      planFilter = 'none'
    } else if (/^[1-9]\d*$/.test(plan) && (!plans || plans.has(Number(plan)))) {
      planFilter = Number(plan)
    }
    return new Filters(
      (params.get('q') ?? '').trim(),
      (USER_STATUSES as string[]).includes(status) ? (status as UserStatus) : 'all',
      planFilter,
      /^\d+$/.test(page) && Number(page) >= 1 ? Number(page) : 1,
      UserApi.PAGE_SIZES.includes(size) ? size : DEFAULT_SIZE,
    )
  }

  // 改筛选条件时回到第一页，除非同时指定了页码
  with(patch: Partial<Pick<Filters, 'q' | 'status' | 'plan' | 'page' | 'size'>>): Filters {
    const v = { ...this, page: 1, ...patch }
    return new Filters(v.q, v.status, v.plan, v.page, v.size)
  }

  toQuery(): URLSearchParams {
    const query = new URLSearchParams()
    if (this.q) {
      query.set('q', this.q)
    }
    if (this.status !== 'all') {
      query.set('status', this.status)
    }
    if (this.plan !== 'all') {
      query.set('plan', String(this.plan))
    }
    if (this.page !== 1) {
      query.set('page', String(this.page))
    }
    if (this.size !== DEFAULT_SIZE) {
      query.set('size', String(this.size))
    }
    return query
  }
}

interface UserRow {
  user: UserItem
  planName: string
  // ratio 为 null 时套餐不限流量或没有套餐，不显示进度条
  traffic: { text: string; ratio: number | null }
  // 下次自动清零的日期，不自动清零时为空串
  trafficReset: string
  expiry: { date: string; daysLeft: string } | null
  // 当前登录的管理员自己
  self: boolean
}

type UserAction = 'edit' | 'subscription' | 'renew' | 'resetTraffic' | 'resetUuid' | 'delete'
type ConfirmKind = 'resetTraffic' | 'resetUuid' | 'delete'

function statusVariant(status: UserStatus): 'success' | 'warning' | 'secondary' {
  switch (status) {
    case 'active':
      return 'success'
    case 'expired':
    case 'exhausted':
      return 'warning'
    case 'disabled':
    case 'no_plan':
      return 'secondary'
    default: {
      const unknown: never = status
      throw new Error(`unknown status: ${unknown}`)
    }
  }
}

// 页码按钮：首尾页固定显示，当前页附近显示一段，其余用省略号代替；slots 为按钮总数（含省略号），不小于 5
function pageItems(page: number, count: number, slots: number): (number | 'gap')[] {
  if (count <= slots) {
    return Array.from({ length: count }, (_, i) => i + 1)
  }
  const middle = slots - 4
  let start = page - Math.floor(middle / 2)
  let end = start + middle - 1
  if (start <= 3) {
    start = 2
    end = slots - 2
  } else if (end >= count - 2) {
    end = count - 1
    start = count - (slots - 3)
  }
  const items: (number | 'gap')[] = [1]
  if (start > 2) {
    items.push('gap')
  }
  for (let p = start; p <= end; p++) {
    items.push(p)
  }
  if (end < count - 1) {
    items.push('gap')
  }
  items.push(count)
  return items
}

function Pager({
  page,
  size,
  total,
  wide,
  onPage,
  onSize,
}: {
  page: number
  size: number
  total: number
  wide: boolean
  onPage: (page: number) => void
  onSize: (size: number) => void
}) {
  const { t } = useTranslation()
  const count = Math.max(1, Math.ceil(total / size))
  return (
    <nav className="flex flex-wrap items-center gap-1">
      <Button
        variant="ghost"
        size="icon"
        disabled={page <= 1}
        aria-label={t('common.prevPage')}
        onClick={() => onPage(page - 1)}
      >
        <ChevronLeft className="rtl:rotate-180" />
      </Button>
      {pageItems(page, count, wide ? 9 : 5).map((item, i) =>
        item === 'gap' ? (
          <span key={`gap-${i}`} className="flex size-9 items-center justify-center" aria-hidden="true">
            <MoreHorizontal className="size-4" />
          </span>
        ) : (
          <Button
            key={item}
            variant={item === page ? 'outline' : 'ghost'}
            size="icon"
            aria-current={item === page ? 'page' : undefined}
            onClick={() => item !== page && onPage(item)}
          >
            {item}
          </Button>
        ),
      )}
      <Button
        variant="ghost"
        size="icon"
        disabled={page >= count}
        aria-label={t('common.nextPage')}
        onClick={() => onPage(page + 1)}
      >
        <ChevronRight className="rtl:rotate-180" />
      </Button>
      {wide && (
        <Select value={String(size)} onValueChange={(v) => onSize(Number(v))}>
          <SelectTrigger className="ms-2 w-auto">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {UserApi.PAGE_SIZES.map((s) => (
              <SelectItem key={s} value={String(s)}>
                {t('common.pageSize', { n: s })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </nav>
  )
}

export default function UsersPage() {
  const { t, i18n } = useTranslation()
  const lang = i18n.resolvedLanguage ?? 'en-US'
  const formatter = useMemo(() => new Formatter(lang), [lang])
  const authId = useAuthStore((s) => s.id)
  const fetchMe = useAuthStore((s) => s.fetchMe)
  const wide = useMediaQuery('(min-width: 1024px)')
  const [params, setParams] = useSearchParams()

  const [users, setUsers] = useState<UserItem[]>([])
  const [total, setTotal] = useState(0)
  const [loaded, setLoaded] = useState(false)
  const [loading, setLoading] = useState(false)
  // 计算剩余天数的基准时间，每次加载时更新
  const [now, setNow] = useState(() => Date.now())
  // 正在提交启用开关的用户 id
  const [toggling, setToggling] = useState<ReadonlySet<number>>(new Set())

  const [plans, setPlans] = useState<PlanItem[]>([])
  const [plansLoaded, setPlansLoaded] = useState(false)
  const planMap = useMemo(() => new Map(plans.map((p) => [p.id, p])), [plans])

  const filters = useMemo(
    () => Filters.parse(params, plansLoaded ? planMap : null),
    [params, plansLoaded, planMap],
  )
  const queryKey = filters.toQuery().toString()
  // 异步操作结束后重新加载时读取最新的筛选条件
  const filtersRef = useRef(filters)
  useEffect(() => {
    filtersRef.current = filters
  })

  function setFilters(patch: Parameters<Filters['with']>[0]) {
    setParams(filtersRef.current.with(patch).toQuery(), { replace: true })
  }

  // query 里有无法识别的值、多余的参数，或套餐已不存在时，改写为规范形式
  useEffect(() => {
    if (params.toString() !== queryKey) {
      setParams(new URLSearchParams(queryKey), { replace: true })
    }
  }, [params, queryKey, setParams])

  const [search, setSearch] = useState(filters.q)
  // 从侧边栏等处进入时 query 被清空，搜索框跟着清空
  const [prevQ, setPrevQ] = useState(filters.q)
  if (prevQ !== filters.q) {
    setPrevQ(filters.q)
    if (search.trim() !== filters.q) {
      setSearch(filters.q)
    }
  }
  const applySearch = useEffectEvent((q: string) => {
    if (q !== filtersRef.current.q) {
      setFilters({ q })
    }
  })
  useEffect(() => {
    const timer = setTimeout(() => applySearch(search.trim()), SEARCH_DELAY)
    return () => clearTimeout(timer)
  }, [search])

  // 并发加载时只采用最后一次请求的结果
  const loadSeq = useRef(0)

  function showError(err: unknown) {
    const key = UserApi.errorKey(err)
    if (key) {
      toast.error(t(key as 'error.server'))
    }
  }

  async function load() {
    const seq = ++loadSeq.current
    const f = filtersRef.current
    setLoading(true)
    try {
      const result = await UserApi.list({
        page: f.page,
        size: f.size,
        q: f.q,
        status: f.status === 'all' ? undefined : f.status,
        plan: f.plan === 'all' ? undefined : f.plan,
      })
      if (seq !== loadSeq.current) {
        return
      }
      setUsers(result.items)
      setTotal(result.total)
      setNow(Date.now())
      setLoaded(true)
      // 删除等操作后当前页超出了总页数，退到最后一页
      if (result.items.length === 0 && result.total > 0 && f.page > 1) {
        setFilters({ page: Math.ceil(result.total / f.size) })
      }
    } catch (err) {
      if (seq === loadSeq.current) {
        showError(err)
      }
    } finally {
      if (seq === loadSeq.current) {
        setLoading(false)
      }
    }
  }

  // 套餐在进入页面和打开用户表单时加载
  const plansSeq = useRef(0)

  async function loadPlans() {
    const seq = ++plansSeq.current
    try {
      const list = await PlanApi.list()
      if (seq === plansSeq.current) {
        setPlans(list)
        setPlansLoaded(true)
      }
    } catch (err) {
      const key = PlanApi.errorKey(err)
      if (seq === plansSeq.current && key) {
        toast.error(t(key as 'error.server'))
      }
    }
  }

  // 只在筛选和分页的取值变化时加载，query 改写为规范形式不重复请求
  const onQueryChange = useEffectEvent(() => void load())
  const onMount = useEffectEvent(() => void loadPlans())
  useEffect(() => {
    // 筛选条件变化时要立即显示加载状态
    onQueryChange()
  }, [queryKey])
  useEffect(() => {
    onMount()
  }, [])

  // 用接口返回的用户替换列表中的那一项，同时作废进行中的加载，免得被旧数据覆盖
  function replace(updated: UserItem) {
    loadSeq.current++
    setLoading(false)
    setUsers((list) => list.map((u) => (u.id === updated.id ? updated : u)))
  }

  async function setEnabled(user: UserItem, enabled: boolean) {
    setToggling((s) => new Set(s).add(user.id))
    setUsers((list) => list.map((u) => (u.id === user.id ? { ...u, enabled } : u)))
    try {
      replace(await UserApi.setEnabled(user, enabled))
    } catch (err) {
      setUsers((list) => list.map((u) => (u.id === user.id ? { ...u, enabled: !enabled } : u)))
      showError(err)
    } finally {
      setToggling((s) => {
        const next = new Set(s)
        next.delete(user.id)
        return next
      })
    }
  }

  // 弹窗每次打开时换 key 重新挂载，表单按当时的用户初始化
  const [form, setForm] = useState<{ open: boolean; user: UserItem | null; key: number }>({
    open: false,
    user: null,
    key: 0,
  })
  const [renew, setRenew] = useState<{ open: boolean; user: UserItem | null; key: number }>({
    open: false,
    user: null,
    key: 0,
  })
  const [subscription, setSubscription] = useState<{ open: boolean; user: UserItem | null; key: number }>({
    open: false,
    user: null,
    key: 0,
  })
  const [confirm, setConfirm] = useState<{ open: boolean; kind: ConfirmKind; user: UserItem | null }>({
    open: false,
    kind: 'delete',
    user: null,
  })

  function openForm(user: UserItem | null) {
    setForm((f) => ({ open: true, user, key: f.key + 1 }))
    void loadPlans()
  }

  function onSaved(user: UserItem) {
    toast.success(t('common.saved'))
    if (user.id === authId) {
      fetchMe().catch(() => {})
    }
    void load()
  }

  function onRenewed(user: UserItem) {
    replace(user)
    toast.success(t('user.renew.done'))
  }

  async function runConfirm() {
    const { kind, user } = confirm
    if (!user) {
      return
    }
    try {
      switch (kind) {
        case 'resetTraffic':
          replace(await UserApi.resetTraffic(user.id))
          toast.success(t('user.resetDone'))
          break
        case 'resetUuid':
          replace(await UserApi.resetUuid(user.id))
          toast.success(t('user.resetDone'))
          break
        case 'delete':
          try {
            await UserApi.delete(user.id)
          } finally {
            void load()
          }
          break
        default: {
          const unknown: never = kind
          throw new Error(`unknown confirm: ${unknown}`)
        }
      }
    } catch (err) {
      showError(err)
    }
  }

  function onAction(action: UserAction, user: UserItem) {
    switch (action) {
      case 'edit':
        openForm(user)
        break
      case 'subscription':
        setSubscription((s) => ({ open: true, user, key: s.key + 1 }))
        break
      case 'renew':
        setRenew((r) => ({ open: true, user, key: r.key + 1 }))
        break
      case 'resetTraffic':
      case 'resetUuid':
      case 'delete':
        setConfirm({ open: true, kind: action, user })
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${unknown}`)
      }
    }
  }

  const rows: UserRow[] = users.map((user) => {
    const f = formatter
    const plan = planMap.get(user.plan_id)
    const used = user.traffic_up + user.traffic_down
    let traffic: UserRow['traffic'] = { text: f.bytes(used), ratio: null }
    if (plan?.traffic_limit) {
      traffic = { text: f.usage(used, plan.traffic_limit), ratio: used / plan.traffic_limit }
    } else if (plan) {
      traffic = { text: `${f.bytes(used)} / ${t('user.unlimited')}`, ratio: null }
    }
    let expiry: UserRow['expiry'] = null
    if (user.expire_at) {
      const days = Math.ceil((Date.parse(user.expire_at) - now) / DAY)
      expiry = { date: f.date(user.expire_at), daysLeft: days > 0 ? t('user.daysLeft', { n: f.number(days), count: days }) : '' }
    }
    const trafficReset = user.traffic_reset_at ? t('user.trafficResetAt', { date: f.monthDay(user.traffic_reset_at) }) : ''
    return { user, planName: plan?.name ?? '', traffic, trafficReset, expiry, self: user.id === authId }
  })

  const allActions: RowAction<UserAction>[] = [
    { key: 'edit', label: t('user.action.edit') },
    { key: 'subscription', label: t('user.action.subscription') },
    { key: 'renew', label: t('user.action.renew') },
    { key: 'resetTraffic', label: t('user.action.resetTraffic') },
    { key: 'resetUuid', label: t('user.action.resetUuid') },
    { key: 'delete', label: t('user.action.delete'), danger: true },
  ]

  // 不限到期时间的用户没有续期；当前账号没有删除
  const actionsFor = (row: UserRow) =>
    allActions.filter((a) => !(a.key === 'renew' && !row.user.expire_at) && !(a.key === 'delete' && row.self))

  const statusBadge = (status: UserStatus) => (
    <Badge variant={statusVariant(status)}>{t(`user.status.${status}`)}</Badge>
  )
  const adminBadge = <Badge variant="soft">{t('user.admin')}</Badge>
  const trafficCell = ({ traffic, trafficReset }: UserRow) => (
    <div>
      {traffic.ratio === null ? <div>{traffic.text}</div> : <UsageBar text={traffic.text} ratio={traffic.ratio} />}
      {trafficReset && <div className="mt-1 text-xs text-muted-foreground">{trafficReset}</div>}
    </div>
  )
  const expiryCell = ({ expiry }: UserRow) =>
    expiry ? (
      <div>
        <div>{expiry.date}</div>
        {expiry.daysLeft && <div className="text-xs text-muted-foreground">{expiry.daysLeft}</div>}
      </div>
    ) : (
      <div>—</div>
    )
  const enabledSwitch = ({ user, self }: UserRow) => (
    <Switch
      checked={user.enabled}
      disabled={self || toggling.has(user.id)}
      aria-label={t('user.column.enabled')}
      onCheckedChange={(v) => setEnabled(user, v)}
    />
  )
  const empty = (
    <Empty className="py-12">
      <EmptyHeader>
        <EmptyTitle className="text-sm font-normal text-muted-foreground">{t('user.empty')}</EmptyTitle>
      </EmptyHeader>
    </Empty>
  )
  const loadingMask = loading && (
    <div className="absolute inset-0 flex items-center justify-center bg-background/50">
      <Spinner className="size-6" />
    </div>
  )

  if (!loaded) {
    return (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  }

  return (
    <div className="flex flex-1 flex-col gap-4 tabular-nums">
      <div className="flex flex-wrap gap-3">
        <InputGroup className="w-60 max-md:basis-full">
          <InputGroupAddon>
            <Search />
          </InputGroupAddon>
          <InputGroupInput
            type="search"
            value={search}
            maxLength={64}
            placeholder={t('user.search')}
            aria-label={t('user.search')}
            onChange={(e) => setSearch(e.target.value)}
          />
        </InputGroup>
        <Select value={filters.status} onValueChange={(v) => setFilters({ status: v as Filters['status'] })}>
          <SelectTrigger className="w-40 max-md:min-w-0 max-md:flex-1" aria-label={t('user.filter.status')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('user.filter.allStatus')}</SelectItem>
            {USER_STATUSES.map((s) => (
              <SelectItem key={s} value={s}>
                {t(`user.status.${s}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={String(filters.plan)}
          onValueChange={(v) => setFilters({ plan: v === 'all' || v === 'none' ? v : Number(v) })}
        >
          <SelectTrigger className="w-40 max-md:min-w-0 max-md:flex-1" aria-label={t('user.filter.plan')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('user.filter.allPlans')}</SelectItem>
            <SelectItem value="none">{t('user.filter.noPlan')}</SelectItem>
            {plans.map((p) => (
              <SelectItem key={p.id} value={String(p.id)}>
                {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button className="ms-auto max-md:basis-full" onClick={() => openForm(null)}>
          <Plus />
          {t('user.add')}
        </Button>
      </div>

      {wide ? (
        <div className="relative rounded-md border">
          <Table className="table-fixed">
            <TableHeader>
              <TableRow>
                <TableHead className="w-[22%] ps-4">{t('user.column.username')}</TableHead>
                <TableHead className="w-[11%]">{t('user.column.status')}</TableHead>
                <TableHead className="w-[14%]">{t('user.column.plan')}</TableHead>
                <TableHead className="w-[19%]">{t('user.column.traffic')}</TableHead>
                <TableHead className="w-[16%]">{t('user.column.expiry')}</TableHead>
                <TableHead className="w-[10%]">{t('user.column.enabled')}</TableHead>
                <TableHead className="w-[8%]">
                  <span className="sr-only">{t('user.column.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7}>{empty}</TableCell>
                </TableRow>
              ) : (
                rows.map((row) => (
                  <TableRow key={row.user.id}>
                    <TableCell className="ps-4">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate font-semibold" title={row.user.username}>
                          {row.user.username}
                        </span>
                        {row.user.role === 'admin' && adminBadge}
                      </div>
                      {row.user.remark && (
                        <div className="mt-1 truncate text-xs text-muted-foreground" title={row.user.remark}>
                          {row.user.remark}
                        </div>
                      )}
                    </TableCell>
                    <TableCell>{statusBadge(row.user.status)}</TableCell>
                    <TableCell>
                      {row.planName ? (
                        <div className="truncate" title={row.planName}>
                          {row.planName}
                        </div>
                      ) : (
                        '—'
                      )}
                    </TableCell>
                    <TableCell className="whitespace-normal">{trafficCell(row)}</TableCell>
                    <TableCell className="whitespace-normal">{expiryCell(row)}</TableCell>
                    <TableCell>{enabledSwitch(row)}</TableCell>
                    <TableCell className="text-end">
                      <RowActions actions={actionsFor(row)} onSelect={(a) => onAction(a, row.user)} />
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
          {loadingMask}
        </div>
      ) : (
        <div className="relative">
          {rows.length === 0 ? (
            empty
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
              {rows.map((row) => (
                <Card key={row.user.id} className="py-4">
                  <CardContent className="flex flex-col gap-3 px-4">
                    <div className="flex items-start gap-2">
                      <div className="min-w-0 flex-1">
                        <div className="font-semibold wrap-anywhere">
                          {row.user.username}
                          {row.user.role === 'admin' && <span className="ms-1.5 align-[1px]">{adminBadge}</span>}
                        </div>
                        {row.user.remark && (
                          <div className="mt-0.5 text-sm text-muted-foreground wrap-anywhere">{row.user.remark}</div>
                        )}
                      </div>
                      {statusBadge(row.user.status)}
                      <div className="-mt-2 -me-2 shrink-0">
                        <RowActions actions={actionsFor(row)} onSelect={(a) => onAction(a, row.user)} />
                      </div>
                    </div>
                    <div className="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
                      <div>
                        <div className="text-muted-foreground">{t('user.column.plan')}</div>
                        <div className="wrap-anywhere">{row.planName || '—'}</div>
                      </div>
                      <div>
                        <div className="text-muted-foreground">{t('user.column.expiry')}</div>
                        {expiryCell(row)}
                      </div>
                      <div className="col-span-2 [&_[aria-hidden]]:max-w-none">
                        <div className="text-muted-foreground">{t('user.column.traffic')}</div>
                        {trafficCell(row)}
                      </div>
                    </div>
                    <div className="flex items-center justify-between text-sm">
                      <span>{t('user.column.enabled')}</span>
                      {enabledSwitch(row)}
                    </div>
                  </CardContent>
                </Card>
              ))}
            </div>
          )}
          {loadingMask}
        </div>
      )}

      {total > 0 && (
        <div className="flex flex-wrap items-center justify-end gap-x-4 gap-y-2">
          <span className="text-sm text-muted-foreground">{t('user.total', { n: formatter.number(total), count: total })}</span>
          <Pager
            page={filters.page}
            size={filters.size}
            total={total}
            wide={wide}
            onPage={(page) => setFilters({ page })}
            onSize={(size) => setFilters({ size })}
          />
        </div>
      )}

      <UserFormModal
        key={`form-${form.key}`}
        open={form.open}
        onOpenChange={(open) => setForm((f) => ({ ...f, open }))}
        user={form.user}
        plans={plans}
        onSaved={onSaved}
      />
      <RenewModal
        key={`renew-${renew.key}`}
        open={renew.open}
        onOpenChange={(open) => setRenew((r) => ({ ...r, open }))}
        user={renew.user}
        onSaved={onRenewed}
      />
      <SubscriptionModal
        key={`subscription-${subscription.key}`}
        open={subscription.open}
        onOpenChange={(open) => setSubscription((s) => ({ ...s, open }))}
        user={subscription.user}
        onReset={() => void load()}
      />
      <ConfirmDialog
        open={confirm.open}
        onOpenChange={(open) => setConfirm((c) => ({ ...c, open }))}
        title={t(`user.${confirm.kind}.title`)}
        description={t(`user.${confirm.kind}.content`, { name: confirm.user?.username ?? '' })}
        confirmText={t(`user.${confirm.kind}.confirm`)}
        onConfirm={runConfirm}
      />
    </div>
  )
}
