import { Plus, ShieldCheck } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { CertificateApi, type Certificate } from '@/api/certificate'
import { ApiError } from '@/api/client'
import { DnsApi, type DnsAccount } from '@/api/dns'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { RowActions, type RowAction } from '@/components/RowActions'
import { TagList } from '@/components/TagList'
import { CertificateFormModal } from '@/components/cert/CertificateFormModal'
import { CertificateStatus } from '@/components/cert/CertificateStatus'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/use-media-query'
import { Formatter } from '@/utils/format'

interface CertificateRow {
  cert: Certificate
  // 自动申请时为「自动申请」，后面跟 account
  source: string
  // DNS 账号名，上传的证书或账号已不存在时为空
  account: string
  // 还没有证书时为 null
  expiry: { date: string; daysLeft: string } | null
}

type CertificateAction = 'edit' | 'renew' | 'delete'

const POLL_INTERVAL = 3_000
const DAY = 86_400_000

// 申请中或已到申请时间、等待后台开始申请
function awaitingIssue(c: Certificate): boolean {
  return c.issuing || (c.next_attempt_at !== null && Date.parse(c.next_attempt_at) <= Date.now())
}

function expiryClass(cert: Certificate): string | undefined {
  switch (cert.status) {
    case 'pending':
    case 'valid':
      return undefined
    case 'expiring':
      return 'text-warning'
    case 'expired':
      return 'text-destructive'
    default: {
      const unknown: never = cert.status
      throw new Error(`unknown status: ${unknown}`)
    }
  }
}

export default function CertificatesPage() {
  const { t, i18n } = useTranslation()
  const wide = useMediaQuery('(min-width: 1024px)')
  const formatter = useMemo(() => new Formatter(i18n.resolvedLanguage ?? 'en-US'), [i18n.resolvedLanguage])

  const [certificates, setCertificates] = useState<Certificate[]>([])
  const [accounts, setAccounts] = useState<DnsAccount[]>([])
  const [loaded, setLoaded] = useState(false)
  // 计算剩余天数的基准时间，每次刷新时更新
  const [now, setNow] = useState(() => Date.now())
  // 正在提交自动续期开关的证书 id
  const [toggling, setToggling] = useState<ReadonlySet<number>>(new Set())

  const [form, setForm] = useState<{ open: boolean; certificate: Certificate | null; key: number }>({
    open: false,
    certificate: null,
    key: 0,
  })
  // 关闭后保留 cert，关闭动画期间描述文字不变
  const [deleting, setDeleting] = useState<{ open: boolean; cert: Certificate | null }>({ open: false, cert: null })

  // 并发刷新时只采用最后一次请求的结果
  const loadSeq = useRef(0)
  // 连续失败只提示第一次
  const failing = useRef(false)
  // 每次请求结束（成功或失败）加一，用于触发下一轮轮询
  const [loadCount, setLoadCount] = useState(0)

  // i18n.t 始终取当前语言，load 不随语言变化重建
  const showError = useCallback(
    (err: unknown) => {
      const key = CertificateApi.errorKey(err)
      if (key) {
        toast.error(i18n.t(key as 'error.server'))
      }
    },
    [i18n],
  )

  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    try {
      const list = await CertificateApi.list()
      if (seq !== loadSeq.current) {
        return
      }
      setCertificates(list)
      setNow(Date.now())
      setLoaded(true)
      failing.current = false
    } catch (err) {
      if (seq !== loadSeq.current) {
        return
      }
      if (!failing.current) {
        failing.current = true
        showError(err)
      }
    }
    setLoadCount((n) => n + 1)
  }, [showError])

  useEffect(() => {
    void load()
    DnsApi.list()
      .then(setAccounts)
      .catch((err: unknown) => {
        const key = DnsApi.errorKey(err)
        if (key) {
          toast.error(i18n.t(key as 'error.server'))
        }
      })
  }, [load, i18n])

  // 有证书等待或正在申请时，上一次请求结束后过 3 秒再刷新，全部结束后停止
  useEffect(() => {
    if (!certificates.some(awaitingIssue)) {
      return
    }
    const timer = setTimeout(() => void load(), POLL_INTERVAL)
    return () => clearTimeout(timer)
  }, [certificates, loadCount, load])

  // 用接口返回的证书替换列表中的那一项，同时作废进行中的刷新，免得被旧数据覆盖
  function replace(updated: Certificate) {
    loadSeq.current++
    setCertificates((list) => list.map((c) => (c.id === updated.id ? updated : c)))
  }

  async function setAutoRenew(cert: Certificate, autoRenew: boolean) {
    setToggling((s) => new Set(s).add(cert.id))
    setCertificates((list) => list.map((c) => (c.id === cert.id ? { ...c, auto_renew: autoRenew } : c)))
    try {
      replace(await CertificateApi.setAutoRenew(cert, autoRenew))
    } catch (err) {
      setCertificates((list) => list.map((c) => (c.id === cert.id ? { ...c, auto_renew: !autoRenew } : c)))
      showError(err)
    } finally {
      setToggling((s) => {
        const next = new Set(s)
        next.delete(cert.id)
        return next
      })
    }
  }

  async function renew(cert: Certificate) {
    try {
      replace(await CertificateApi.renew(cert.id))
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t('cert.error.issuing'))
      } else {
        showError(err)
      }
    }
  }

  async function remove(cert: Certificate) {
    try {
      await CertificateApi.delete(cert.id)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t('cert.error.inUse'))
      } else {
        showError(err)
      }
    }
    void load()
  }

  function openForm(certificate: Certificate | null) {
    setForm((f) => ({ open: true, certificate, key: f.key + 1 }))
  }

  function onSaved() {
    toast.success(t('common.saved'))
    void load()
  }

  function actionsFor(cert: Certificate): RowAction<CertificateAction>[] {
    const actions: RowAction<CertificateAction>[] = [{ key: 'edit', label: t('cert.action.edit') }]
    if (cert.source === 'acme') {
      actions.push({ key: 'renew', label: t('cert.action.renew') })
    }
    actions.push({ key: 'delete', label: t('cert.action.delete'), danger: true })
    return actions
  }

  function onAction(action: CertificateAction, cert: Certificate) {
    switch (action) {
      case 'edit':
        openForm(cert)
        break
      case 'renew':
        void renew(cert)
        break
      case 'delete':
        setDeleting({ open: true, cert })
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${unknown}`)
      }
    }
  }

  const accountMap = useMemo(() => new Map(accounts.map((a) => [a.id, a.name])), [accounts])
  const rows = useMemo<CertificateRow[]>(
    () =>
      certificates.map((cert) => {
        let expiry: CertificateRow['expiry'] = null
        if (cert.not_after) {
          const days = Math.floor((Date.parse(cert.not_after) - now) / DAY)
          expiry = {
            date: formatter.date(cert.not_after),
            daysLeft: days >= 0 ? t('cert.daysLeft', { n: formatter.number(days), count: days }) : '',
          }
        }
        return {
          cert,
          source: cert.source === 'acme' ? t('cert.source.acme') : t('cert.source.upload'),
          account: (cert.source === 'acme' && accountMap.get(cert.dns_account_id)) || '',
          expiry,
        }
      }),
    [certificates, now, formatter, accountMap, t],
  )

  function sourceCell({ source, account }: CertificateRow) {
    return (
      <>
        {source}
        {account && (
          <>
            {' · '}
            <span dir="auto">{account}</span>
          </>
        )}
      </>
    )
  }

  function expiryCell({ cert, expiry }: CertificateRow) {
    if (!expiry) {
      return '—'
    }
    return (
      <div className={expiryClass(cert)}>
        <div>{expiry.date}</div>
        {expiry.daysLeft && <div className="text-xs opacity-85">{expiry.daysLeft}</div>}
      </div>
    )
  }

  function autoRenewSwitch(cert: Certificate) {
    return (
      <Switch
        checked={cert.auto_renew}
        disabled={toggling.has(cert.id)}
        aria-label={t('cert.column.autoRenew')}
        onCheckedChange={(v) => void setAutoRenew(cert, v)}
      />
    )
  }

  const moreDomains = (cert: Certificate) => t('cert.moreDomains', { n: cert.domains.length - 2, count: cert.domains.length - 2 })

  let content
  if (!loaded) {
    content = (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  } else if (certificates.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <ShieldCheck />
          </EmptyMedia>
          <EmptyTitle>{t('cert.empty')}</EmptyTitle>
        </EmptyHeader>
        <EmptyContent>
          <Button onClick={() => openForm(null)}>{t('cert.add')}</Button>
        </EmptyContent>
      </Empty>
    )
  } else {
    content = (
      <>
        <div className="flex justify-end">
          <Button className="max-md:flex-1" onClick={() => openForm(null)}>
            <Plus />
            {t('cert.add')}
          </Button>
        </div>

        {wide ? (
          <div className="rounded-md border">
            <Table className="table-fixed tabular-nums">
              <TableHeader>
                <TableRow>
                  <TableHead className="w-[17%]">{t('cert.column.name')}</TableHead>
                  <TableHead className="w-[22%]">{t('cert.column.domains')}</TableHead>
                  <TableHead className="w-[16%]">{t('cert.column.source')}</TableHead>
                  <TableHead className="w-[14%]">{t('cert.column.expiry')}</TableHead>
                  <TableHead className="w-[15%]">{t('cert.column.status')}</TableHead>
                  <TableHead className="w-[9%]">{t('cert.column.autoRenew')}</TableHead>
                  <TableHead className="w-[7%]">
                    <span className="sr-only">{t('cert.column.actions')}</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.cert.id}>
                    <TableCell className="truncate font-semibold" title={row.cert.name}>
                      {row.cert.name}
                    </TableCell>
                    <TableCell>
                      <TagList tags={row.cert.domains} moreLabel={moreDomains(row.cert)} dir="ltr" />
                    </TableCell>
                    <TableCell
                      className="truncate"
                      title={row.account ? `${row.source} · ${row.account}` : row.source}
                    >
                      {sourceCell(row)}
                    </TableCell>
                    <TableCell>{expiryCell(row)}</TableCell>
                    <TableCell className="whitespace-normal">
                      <CertificateStatus certificate={row.cert} trigger="hover" />
                    </TableCell>
                    <TableCell>{row.cert.source === 'upload' ? '—' : autoRenewSwitch(row.cert)}</TableCell>
                    <TableCell className="text-end">
                      <RowActions actions={actionsFor(row.cert)} onSelect={(a) => onAction(a, row.cert)} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4 tabular-nums">
            {rows.map((row) => (
              <Card key={row.cert.id} className="py-4">
                <CardContent className="flex flex-col gap-3 px-4">
                  <div className="flex items-start gap-2">
                    <div className="min-w-0 flex-1 pt-1.5 font-semibold wrap-anywhere">{row.cert.name}</div>
                    <RowActions actions={actionsFor(row.cert)} onSelect={(a) => onAction(a, row.cert)} />
                  </div>
                  <TagList tags={row.cert.domains} moreLabel={moreDomains(row.cert)} dir="ltr" />
                  <div className="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
                    <div>
                      <div className="text-muted-foreground">{t('cert.column.source')}</div>
                      <div className="wrap-anywhere">{sourceCell(row)}</div>
                    </div>
                    <div>
                      <div className="text-muted-foreground">{t('cert.column.expiry')}</div>
                      {expiryCell(row)}
                    </div>
                    <div className="col-span-2">
                      <div className="text-muted-foreground">{t('cert.column.status')}</div>
                      <CertificateStatus certificate={row.cert} trigger="click" />
                    </div>
                  </div>
                  {row.cert.source === 'acme' && (
                    <div className="flex items-center justify-between text-sm">
                      <span>{t('cert.column.autoRenew')}</span>
                      {autoRenewSwitch(row.cert)}
                    </div>
                  )}
                </CardContent>
              </Card>
            ))}
          </div>
        )}
      </>
    )
  }

  return (
    <div className="flex flex-1 flex-col gap-4">
      {content}

      <CertificateFormModal
        key={form.key}
        open={form.open}
        onOpenChange={(open) => setForm((f) => ({ ...f, open }))}
        certificate={form.certificate}
        accounts={accounts}
        onSaved={onSaved}
      />

      <ConfirmDialog
        open={deleting.open}
        onOpenChange={(open) => setDeleting((d) => ({ ...d, open }))}
        title={t('cert.delete.title')}
        description={t('cert.delete.content', { name: deleting.cert?.name ?? '' })}
        confirmText={t('cert.delete.confirm')}
        onConfirm={() => (deleting.cert ? remove(deleting.cert) : undefined)}
      />
    </div>
  )
}
