import { Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { CertificateApi, type Certificate } from '@/api/certificate'
import { InboundApi, type Inbound, type InboundInput } from '@/api/inbound'
import { PROXY_LABELS, ProxyApi, ProxyMatrix } from '@/api/proxy'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { InboundFormModal } from '@/components/inbound/InboundFormModal'
import { RowActions, type RowAction } from '@/components/RowActions'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'

interface InboundRow {
  // 已保存的协议为 id，暂存的协议为下标
  key: number
  index: number
  // 已保存的协议带 id
  inbound: Inbound | InboundInput
  // 备注，没有备注时为协议名
  name: string
  // 如「VLESS · Xray · 443 · WebSocket · TLS」，安全层为无时不显示
  summary: string
}

type InboundAction = 'edit' | 'delete'

// 节点表单中的协议列表。nodeId 为 null（添加节点）时协议暂存在 staged 中，随节点一起提交；
// 否则增删改即时保存
export function NodeInbounds({
  nodeId,
  staged,
  onStagedChange,
}: {
  nodeId: number | null
  staged: InboundInput[]
  onStagedChange: (staged: InboundInput[]) => void
}) {
  const { t } = useTranslation()

  const [saved, setSaved] = useState<Inbound[]>([])
  const [matrix, setMatrix] = useState<ProxyMatrix | null>(null)
  const [certificates, setCertificates] = useState<Certificate[]>([])
  const [loaded, setLoaded] = useState(false)
  // 正在提交启用状态的协议 id
  const [toggling, setToggling] = useState<Set<number>>(new Set())
  // 并发加载时只采用最后一次请求的结果
  const loadSeq = useRef(0)

  const [formOpen, setFormOpen] = useState(false)
  // 每次打开表单换 key，让表单按当前协议重新初始化
  const [formKey, setFormKey] = useState(0)
  // 正在编辑的协议在列表中的下标，添加时为 null
  const [formIndex, setFormIndex] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<InboundRow | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const local = nodeId === null
  const items: (Inbound | InboundInput)[] = local ? staged : saved
  const formInbound = formIndex === null ? null : (items[formIndex] ?? null)
  // 暂存协议之间端口不能重复，已保存的协议由后端检查
  const takenPorts = staged.filter((_, i) => i !== formIndex).map((s) => s.port)

  const rows: InboundRow[] = items.map((inbound, index) => {
    const { protocol, port, transport, security } = inbound
    const parts = [
      PROXY_LABELS[protocol],
      String(port),
      PROXY_LABELS[transport.type],
      security.type !== 'none' && PROXY_LABELS[security.type],
    ]
    const key = 'id' in inbound ? inbound.id : index
    return { key, index, inbound, name: inbound.remark || PROXY_LABELS[protocol], summary: parts.filter(Boolean).join(' · ') }
  })

  const actions: RowAction<InboundAction>[] = [
    { key: 'edit', label: t('inbound.action.edit') },
    { key: 'delete', label: t('inbound.action.delete'), danger: true },
  ]

  function showError(err: unknown) {
    const key = InboundApi.errorKey(err)
    if (key) {
      toast.error(t(key as 'error.server'))
    }
  }

  async function load() {
    if (nodeId === null) {
      return
    }
    const seq = ++loadSeq.current
    try {
      const list = await InboundApi.list(nodeId)
      if (seq === loadSeq.current) {
        setSaved(list)
      }
    } catch (err) {
      showError(err)
    }
  }

  // 协议列表、支持矩阵、证书列表都拿到后才显示列表
  useEffect(() => {
    const seq = ++loadSeq.current
    Promise.all([nodeId === null ? [] : InboundApi.list(nodeId), ProxyApi.capabilities(), CertificateApi.list()]).then(
      ([list, capabilities, certs]) => {
        if (seq === loadSeq.current) {
          setSaved(list)
          setMatrix(new ProxyMatrix(capabilities))
          setCertificates(certs)
          setLoaded(true)
        }
      },
      (err: unknown) => {
        const key = InboundApi.errorKey(err)
        if (key) {
          toast.error(t(key as 'error.server'))
        }
      },
    )
  }, [nodeId, t])

  function replaceStaged(index: number, inbound: InboundInput) {
    onStagedChange(staged.map((s, i) => (i === index ? inbound : s)))
  }

  function patchSaved(id: number, patch: Partial<Inbound>) {
    setSaved((list) => list.map((s) => (s.id === id ? { ...s, ...patch } : s)))
  }

  async function setEnabled(row: InboundRow, enabled: boolean) {
    const { inbound } = row
    if (!('id' in inbound)) {
      replaceStaged(row.index, { ...inbound, enabled })
      return
    }
    const { id } = inbound
    setToggling((s) => new Set(s).add(id))
    patchSaved(id, { enabled })
    try {
      patchSaved(id, await InboundApi.setEnabled(inbound, enabled))
    } catch (err) {
      patchSaved(id, { enabled: !enabled })
      showError(err)
    } finally {
      setToggling((s) => {
        const next = new Set(s)
        next.delete(id)
        return next
      })
    }
  }

  function openForm(index: number | null) {
    setFormIndex(index)
    setFormKey((k) => k + 1)
    setFormOpen(true)
  }

  function onSaved(inbound: InboundInput) {
    if (!local) {
      toast.success(t('common.saved'))
      void load()
    } else if (formIndex === null) {
      onStagedChange([...staged, inbound])
    } else {
      replaceStaged(formIndex, inbound)
    }
  }

  async function remove(row: InboundRow) {
    const { inbound } = row
    if (!('id' in inbound)) {
      onStagedChange(staged.filter((_, i) => i !== row.index))
      return
    }
    try {
      await InboundApi.delete(inbound.id)
    } catch (err) {
      showError(err)
    }
    void load()
  }

  function onAction(action: InboundAction, row: InboundRow) {
    switch (action) {
      case 'edit':
        openForm(row.index)
        break
      case 'delete':
        setDeleting(row)
        setDeleteOpen(true)
        break
      default: {
        const unknown: never = action
        throw new Error(`unknown action: ${unknown}`)
      }
    }
  }

  return (
    <div className="flex flex-col gap-2 tabular-nums">
      <div className="text-sm leading-snug font-medium">{t('node.form.inbounds')}</div>
      {!loaded ? (
        <div className="flex justify-center py-3">
          <Spinner />
        </div>
      ) : (
        <>
          {rows.length > 0 && (
            <ul className="divide-y rounded-md border">
              {rows.map((row) => (
                <li key={row.key} className="flex items-center gap-2 py-1.5 ps-3 pe-1">
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-semibold">
                      {row.name}
                    </div>
                    {/* 摘要按 ltr 排版，阿拉伯语下仍靠行首对齐 */}
                    <div dir="ltr" className="truncate text-sm text-muted-foreground rtl:text-right">
                      {row.summary}
                    </div>
                  </div>
                  <Switch
                    checked={row.inbound.enabled}
                    disabled={!local && toggling.has(row.key)}
                    aria-label={t('inbound.form.enabled')}
                    onCheckedChange={(v) => void setEnabled(row, v)}
                  />
                  <RowActions actions={actions} onSelect={(a) => onAction(a, row)} />
                </li>
              ))}
            </ul>
          )}
          <Button type="button" variant="outline" className="w-full border-dashed" onClick={() => openForm(null)}>
            <Plus />
            {t('inbound.add')}
          </Button>
        </>
      )}

      {matrix && (
        <InboundFormModal
          key={formKey}
          open={formOpen}
          onOpenChange={setFormOpen}
          nodeId={nodeId}
          inbound={formInbound}
          matrix={matrix}
          certificates={certificates}
          takenPorts={takenPorts}
          onSaved={onSaved}
        />
      )}
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={t('inbound.delete.title')}
        description={t('inbound.delete.content', { name: deleting?.name ?? '' })}
        confirmText={t('inbound.delete.confirm')}
        onConfirm={() => (deleting ? remove(deleting) : undefined)}
      />
    </div>
  )
}
