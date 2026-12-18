import { Folder, Plus } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { GroupApi, type GroupItem } from '@/api/group'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { GroupFormModal } from '@/components/group/GroupFormModal'
import { RowActions, type RowAction } from '@/components/RowActions'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks/use-media-query'
import { Formatter } from '@/utils/format'

type GroupAction = 'edit' | 'delete'

export default function GroupsPage() {
  const { t, i18n } = useTranslation()
  const wide = useMediaQuery('(min-width: 1024px)')
  const formatter = useMemo(() => new Formatter(i18n.resolvedLanguage ?? 'en-US'), [i18n.resolvedLanguage])

  const [groups, setGroups] = useState<GroupItem[]>([])
  const [loaded, setLoaded] = useState(false)
  const [formOpen, setFormOpen] = useState(false)
  const [formGroup, setFormGroup] = useState<GroupItem | null>(null)
  // 关闭动画期间仍要显示分组名，所以 deleting 不随弹窗关闭清空
  const [deleting, setDeleting] = useState<GroupItem | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)

  function showError(err: unknown) {
    const key = GroupApi.errorKey(err)
    if (key) {
      toast.error(t(key as 'error.server'))
    }
  }

  // 并发刷新时只采用最后一次请求的结果
  const loadSeq = useRef(0)
  async function load() {
    const seq = ++loadSeq.current
    try {
      const list = await GroupApi.list()
      if (seq === loadSeq.current) {
        setGroups(list)
        setLoaded(true)
      }
    } catch (err) {
      if (seq === loadSeq.current) {
        showError(err)
      }
    }
  }

  const loadOnMount = useEffectEvent(() => void load())
  useEffect(() => {
    loadOnMount()
  }, [])

  function openForm(group: GroupItem | null) {
    setFormGroup(group)
    setFormOpen(true)
  }

  function onSaved() {
    toast.success(t('common.saved'))
    void load()
  }

  async function remove(group: GroupItem) {
    try {
      await GroupApi.delete(group.id)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t('group.error.inUse'))
      } else {
        showError(err)
      }
    }
    void load()
  }

  const actions: RowAction<GroupAction>[] = [
    { key: 'edit', label: t('group.action.edit') },
    { key: 'delete', label: t('group.action.delete'), danger: true },
  ]

  function onAction(action: GroupAction, group: GroupItem) {
    switch (action) {
      case 'edit':
        openForm(group)
        break
      case 'delete':
        setDeleting(group)
        setDeleteOpen(true)
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${String(unknown)}`)
      }
    }
  }

  const nodesLink = (group: GroupItem) => `/nodes?group=${group.id}`

  let content
  if (!loaded) {
    content = (
      <div className="flex flex-1 items-center justify-center">
        <Spinner className="size-6" />
      </div>
    )
  } else if (groups.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Folder />
          </EmptyMedia>
          <EmptyTitle>{t('group.empty')}</EmptyTitle>
        </EmptyHeader>
        <EmptyContent>
          <Button onClick={() => openForm(null)}>
            <Plus />
            {t('group.add')}
          </Button>
        </EmptyContent>
      </Empty>
    )
  } else {
    content = (
      <>
        <div className="flex justify-end">
          <Button className="max-md:flex-1" onClick={() => openForm(null)}>
            <Plus />
            {t('group.add')}
          </Button>
        </div>
        {wide ? (
          <Table className="table-fixed">
            <TableHeader>
              <TableRow>
                <TableHead className="w-[30%]">{t('group.column.name')}</TableHead>
                <TableHead className="w-[15%]">{t('group.column.nodes')}</TableHead>
                <TableHead className="w-[47%]">{t('group.column.remark')}</TableHead>
                <TableHead className="w-[8%]">
                  <span className="sr-only">{t('group.column.actions')}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {groups.map((group) => (
                <TableRow key={group.id}>
                  <TableCell className="truncate font-semibold" title={group.name}>
                    {group.name}
                  </TableCell>
                  <TableCell>
                    <Button variant="link" className="px-0" asChild>
                      <Link to={nodesLink(group)}>{formatter.number(group.node_count)}</Link>
                    </Button>
                  </TableCell>
                  <TableCell className="truncate text-muted-foreground" title={group.remark || undefined}>
                    {group.remark || '—'}
                  </TableCell>
                  <TableCell className="text-end">
                    <RowActions actions={actions} onSelect={(a) => onAction(a, group)} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(min(300px,100%),1fr))] gap-4">
            {groups.map((group) => (
              <Card key={group.id} className="py-4">
                <CardContent className="flex flex-col gap-1 px-4">
                  <div className="flex items-start gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="font-semibold wrap-anywhere">{group.name}</div>
                      {group.remark && <div className="mt-0.5 text-sm text-muted-foreground wrap-anywhere">{group.remark}</div>}
                    </div>
                    <div className="-me-2 -mt-1 shrink-0">
                      <RowActions actions={actions} onSelect={(a) => onAction(a, group)} />
                    </div>
                  </div>
                  <Button variant="link" className="self-start px-0" asChild>
                    <Link to={nodesLink(group)}>
                      {t('group.nodeCount', { n: formatter.number(group.node_count), count: group.node_count })}
                    </Link>
                  </Button>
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
      <GroupFormModal open={formOpen} onOpenChange={setFormOpen} group={formGroup} onSaved={onSaved} />
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={t('group.delete.title')}
        description={deleting ? t('group.delete.content', { name: deleting.name }) : ''}
        confirmText={t('group.delete.confirm')}
        onConfirm={() => (deleting ? remove(deleting) : undefined)}
      />
    </div>
  )
}
