import { Globe, Plus } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { DnsApi, type DnsAccount, type DnsProvider } from '@/api/dns'
import { DnsAccountFormModal } from '@/components/cert/DnsAccountFormModal'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { RowActions, type RowAction } from '@/components/RowActions'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/use-media-query'
import { Formatter } from '@/utils/format'

type DnsAction = 'edit' | 'delete'

export default function DnsAccountsPage() {
  const { t, i18n } = useTranslation()
  const wide = useMediaQuery('(min-width: 1024px)')
  const formatter = useMemo(() => new Formatter(i18n.resolvedLanguage ?? 'en-US'), [i18n.resolvedLanguage])

  const [accounts, setAccounts] = useState<DnsAccount[]>([])
  const [providers, setProviders] = useState<DnsProvider[]>([])
  const [loaded, setLoaded] = useState(false)

  const [formOpen, setFormOpen] = useState(false)
  const [formAccount, setFormAccount] = useState<DnsAccount | null>(null)
  // 每次打开表单换 key，让表单重新从 props 初始化
  const [formKey, setFormKey] = useState(0)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState<DnsAccount | null>(null)

  // 并发刷新时只采用最后一次请求的结果
  const loadSeq = useRef(0)

  const showError = useCallback(
    (err: unknown) => {
      const key = DnsApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    },
    [t],
  )

  async function load() {
    const seq = ++loadSeq.current
    try {
      const list = await DnsApi.list()
      if (seq === loadSeq.current) {
        setAccounts(list)
      }
    } catch (err) {
      if (seq === loadSeq.current) {
        showError(err)
      }
    }
  }

  // 账号列表和服务商定义都拿到后才显示页面
  useEffect(() => {
    const seq = ++loadSeq.current
    Promise.all([DnsApi.list(), DnsApi.providers()]).then(
      ([list, defs]) => {
        if (seq === loadSeq.current) {
          setAccounts(list)
          setProviders(defs)
          setLoaded(true)
        }
      },
      (err: unknown) => {
        if (seq === loadSeq.current) {
          showError(err)
        }
      },
    )
  }, [showError])

  function openForm(account: DnsAccount | null) {
    setFormAccount(account)
    setFormKey((k) => k + 1)
    setFormOpen(true)
  }

  function onSaved() {
    toast.success(t('common.saved'))
    void load()
  }

  async function remove(account: DnsAccount) {
    try {
      await DnsApi.delete(account.id)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t('dns.error.inUse'))
      } else {
        showError(err)
      }
    }
    void load()
  }

  const actions: RowAction<DnsAction>[] = [
    { key: 'edit', label: t('dns.action.edit') },
    { key: 'delete', label: t('dns.action.delete'), danger: true },
  ]

  function onAction(action: DnsAction, account: DnsAccount) {
    switch (action) {
      case 'edit':
        openForm(account)
        break
      case 'delete':
        setDeleting(account)
        setDeleteOpen(true)
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${String(unknown)}`)
      }
    }
  }

  const addButton = (
    <Button className="max-md:flex-1" onClick={() => openForm(null)}>
      <Plus />
      {t('dns.add')}
    </Button>
  )

  let content
  if (!loaded) {
    content = (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  } else if (accounts.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Globe />
          </EmptyMedia>
          <EmptyTitle>{t('dns.empty')}</EmptyTitle>
        </EmptyHeader>
        <EmptyContent>
          <Button onClick={() => openForm(null)}>{t('dns.add')}</Button>
        </EmptyContent>
      </Empty>
    )
  } else {
    content = (
      <>
        <div className="flex justify-end">{addButton}</div>
        {wide ? (
          <div className="rounded-md border">
            <Table className="table-fixed">
              <TableHeader>
                <TableRow>
                  <TableHead className="w-[40%]">{t('dns.column.name')}</TableHead>
                  <TableHead className="w-[30%]">{t('dns.column.provider')}</TableHead>
                  <TableHead className="w-[22%]">{t('dns.column.certificates')}</TableHead>
                  <TableHead className="w-[8%]">
                    <span className="sr-only">{t('dns.column.actions')}</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {accounts.map((account) => (
                  <TableRow key={account.id}>
                    <TableCell className="truncate font-semibold" title={account.name}>
                      {account.name}
                    </TableCell>
                    <TableCell>{DnsApi.providerName(account.provider)}</TableCell>
                    <TableCell>{formatter.number(account.certificate_count)}</TableCell>
                    <TableCell className="text-end">
                      <RowActions actions={actions} onSelect={(a) => onAction(a, account)} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
            {accounts.map((account) => (
              <Card key={account.id} className="gap-2 py-4">
                <CardHeader className="px-4">
                  <CardTitle className="wrap-anywhere">{account.name}</CardTitle>
                  <CardDescription>{DnsApi.providerName(account.provider)}</CardDescription>
                  <CardAction className="-me-2 -mt-2">
                    <RowActions actions={actions} onSelect={(a) => onAction(a, account)} />
                  </CardAction>
                </CardHeader>
                <CardContent className="px-4 text-sm text-muted-foreground">
                  {t('dns.certificateCount', {
                    n: formatter.number(account.certificate_count),
                    count: account.certificate_count,
                  })}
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
      <DnsAccountFormModal
        key={formKey}
        open={formOpen}
        onOpenChange={setFormOpen}
        account={formAccount}
        providers={providers}
        onSaved={onSaved}
      />
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={t('dns.delete.title')}
        description={deleting ? t('dns.delete.content', { name: deleting.name }) : ''}
        confirmText={t('dns.delete.confirm')}
        onConfirm={() => (deleting ? remove(deleting) : undefined)}
      />
    </div>
  )
}
