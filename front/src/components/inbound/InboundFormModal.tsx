import { X } from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { CertDomains, type Certificate } from '@/api/certificate'
import { ApiError } from '@/api/client'
import { InboundApi, type Inbound, type InboundInput, type XhttpMode } from '@/api/inbound'
import { PROXY_LABELS, ProxyApi, type ProxyMatrix, type RealityKeypair, type SecurityType } from '@/api/proxy'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { Clipboard } from '@/utils/clipboard'
import { InboundDraft } from './draft'

const XHTTP_MODES: XhttpMode[] = ['auto', 'packet-up', 'stream-up', 'stream-one']
const ALPN = ['h2', 'http/1.1', 'h3']
// Radix Select 不接受空字符串作为选项值，流控「无」（''）用它代替
const NO_FLOW = '-'

type FieldKey =
  | 'port'
  | 'listen'
  | 'path'
  | 'serviceName'
  | 'certificate'
  | 'serverName'
  | 'target'
  | 'serverNames'
  | 'privateKey'
  | 'shortIds'
  | 'password'

const filled = (v: string) => v.trim() !== ''
const ltr = { dir: 'ltr', autoCapitalize: 'off', spellCheck: false } as const

// 当前表单上显示的需要校验的字段
function visibleFields(d: InboundDraft): FieldKey[] {
  const keys: FieldKey[] = ['port', 'listen']
  const type = d.transport.type
  if (type === 'ws' || type === 'httpupgrade' || type === 'xhttp') {
    keys.push('path')
  }
  if (type === 'grpc') {
    keys.push('serviceName')
  }
  switch (d.security.type) {
    case 'none':
      break
    case 'tls':
      keys.push('certificate', 'serverName')
      break
    case 'reality':
      keys.push('target', 'serverNames', 'privateKey', 'shortIds')
      break
    default: {
      const unknown: never = d.security.type
      throw new Error(`unknown security: ${unknown}`)
    }
  }
  if (d.protocol === 'shadowsocks' && d.keyBytes() !== null) {
    keys.push('password')
  }
  return keys
}

interface Option<V extends string> {
  value: V
  label: string
  disabled?: boolean
}

function OptionSelect<V extends string>({
  id,
  value,
  options,
  onChange,
}: {
  id: string
  value: V
  options: Option<V>[]
  onChange: (value: V) => void
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as V)}>
      <SelectTrigger id={id} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value} disabled={o.disabled}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

// 标签列表 + 输入框，回车或失焦时把输入内容加为一个标签
function TagsInput({
  value,
  onChange,
  maxLength,
  label,
  invalid,
}: {
  value: string[]
  onChange: (value: string[]) => void
  maxLength: number
  label: string
  invalid: boolean
}) {
  const { t } = useTranslation()
  const [text, setText] = useState('')

  function commit() {
    const v = text.trim()
    if (v) {
      onChange([...value, v])
    }
    setText('')
  }

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      {value.map((tag, i) => (
        <Badge key={i} variant="secondary" className="max-w-full min-w-0 pe-1">
          <span dir="ltr" className="truncate">
            {tag}
          </span>
          <button
            type="button"
            aria-label={`${t('inbound.action.delete')} ${tag}`}
            className="cursor-pointer rounded-full opacity-60 hover:opacity-100"
            onClick={() => onChange(value.filter((_, j) => j !== i))}
          >
            <X className="size-3" />
          </button>
        </Badge>
      ))}
      <Input
        {...ltr}
        className="h-7 w-28"
        value={text}
        maxLength={maxLength}
        aria-label={label}
        aria-invalid={invalid}
        onChange={(e) => setText(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
            e.preventDefault()
            commit()
          }
        }}
      />
    </div>
  )
}

// inbound 为 null 时添加，否则编辑。nodeId 为 null 时只在本地编辑：保存时不调接口，
// 把内容交给父组件随节点一起提交，takenPorts 为其他协议已占用的端口。
// 调用方每次打开时换 key 重新挂载，表单值按 inbound 初始化
export function InboundFormModal({
  open,
  onOpenChange,
  nodeId,
  inbound,
  matrix,
  certificates,
  takenPorts,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  nodeId: number | null
  inbound: Inbound | InboundInput | null
  matrix: ProxyMatrix
  certificates: Certificate[]
  takenPorts?: number[]
  onSaved: (inbound: InboundInput) => void
}) {
  const { t } = useTranslation()

  const [draft, setDraft] = useState(() => (inbound ? InboundDraft.from(inbound) : InboundDraft.create(matrix)))
  // 最近一次生成或编辑时载入的密钥对，私钥被改动后不再显示其公钥
  const [keypair, setKeypair] = useState<RealityKeypair | null>(() => {
    const reality = inbound?.security.reality
    return reality?.public_key ? { private_key: reality.private_key, public_key: reality.public_key } : null
  })
  const [errors, setErrors] = useState<Partial<Record<FieldKey, string>>>({})
  const [portTaken, setPortTaken] = useState(false)
  const [loading, setLoading] = useState(false)
  const [generating, setGenerating] = useState(false)

  const entry = matrix.entry(draft.protocol, draft.core)
  const certificate = certificates.find((c) => c.id === draft.security.tls.certificate_id)
  const keyBytes = draft.keyBytes()
  const publicKey =
    keypair && keypair.private_key === draft.security.reality.private_key.trim() ? keypair.public_key : ''
  const { transport, security, settings } = draft

  function check(key: FieldKey, d: InboundDraft): string | undefined {
    const cert = certificates.find((c) => c.id === d.security.tls.certificate_id)
    const { tls, reality } = d.security
    switch (key) {
      case 'port':
        return d.port !== null && Number.isInteger(d.port) && d.port >= 1 && d.port <= 65535
          ? undefined
          : t('inbound.form.portInvalid')
      case 'listen':
        return !filled(d.listen) || InboundDraft.isIP(d.listen.trim()) ? undefined : t('inbound.form.listenInvalid')
      case 'path':
        return d.transport.path.trim().startsWith('/') ? undefined : t('inbound.form.pathInvalid')
      case 'serviceName':
        return filled(d.transport.service_name) ? undefined : t('inbound.form.required')
      case 'certificate':
        return tls.certificate_id !== null ? undefined : t('inbound.form.certificateRequired')
      case 'serverName':
        if (!filled(tls.server_name)) {
          return t('inbound.form.required')
        }
        return !cert || CertDomains.covers(cert.domains, tls.server_name)
          ? undefined
          : t('inbound.form.serverNameNotCovered')
      case 'target':
        return InboundDraft.isHostPort(reality.target.trim()) ? undefined : t('inbound.form.targetInvalid')
      case 'serverNames':
        return reality.server_names.length > 0 ? undefined : t('inbound.form.addOne')
      case 'privateKey':
        return filled(reality.private_key) ? undefined : t('inbound.form.required')
      case 'shortIds':
        if (reality.short_ids.length === 0) {
          return t('inbound.form.addOne')
        }
        return reality.short_ids.every((id) => InboundDraft.isShortId(id)) ? undefined : t('inbound.form.shortIdInvalid')
      case 'password':
        return d.passwordValid() ? undefined : t('inbound.form.passwordInvalid', { n: d.keyBytes() ?? 0 })
      default: {
        const unknown: never = key
        throw new Error(`unknown field: ${unknown}`)
      }
    }
  }

  function validate(key: FieldKey) {
    setErrors((e) => ({ ...e, [key]: check(key, draft) }))
  }

  // 修改表单值并做联动；已显示错误的字段和 touched 中的字段按新值重新校验
  function update(fn: (d: InboundDraft) => void, touched: FieldKey[] = []) {
    const next = draft.clone()
    fn(next)
    if (
      next.protocol !== draft.protocol ||
      next.transport.type !== draft.transport.type ||
      next.security.type !== draft.security.type
    ) {
      next.normalize(matrix)
    }
    if (next.settings.method !== draft.settings.method) {
      next.fitPassword()
    }
    const cert = certificates.find((c) => c.id === next.security.tls.certificate_id)
    if (cert && next.security.tls.certificate_id !== draft.security.tls.certificate_id) {
      next.fitServerName(cert.domains)
    }
    if (next.port !== draft.port) {
      setPortTaken(false)
    }
    setDraft(next)
    setErrors(
      Object.fromEntries(
        visibleFields(next)
          .filter((k) => errors[k] || touched.includes(k))
          .map((k) => [k, check(k, next)]),
      ),
    )
  }

  function securityLabel(type: SecurityType): string {
    switch (type) {
      case 'none':
        return t('inbound.form.none')
      case 'tls':
      case 'reality':
        return PROXY_LABELS[type]
      default: {
        const unknown: never = type
        throw new Error(`unknown security: ${unknown}`)
      }
    }
  }

  async function generateKeypair() {
    setGenerating(true)
    try {
      const pair = await ProxyApi.realityKeypair()
      setKeypair(pair)
      update((d) => {
        d.security.reality.private_key = pair.private_key
      }, ['privateKey'])
    } catch (err) {
      const key = ProxyApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setGenerating(false)
    }
  }

  async function copy(text: string) {
    try {
      await Clipboard.copy(text)
      toast.success(t('common.copied'))
    } catch {
      toast.error(t('common.copyFailed'))
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    // 对话框经 portal 渲染，但 React 事件仍会冒泡到外层节点表单的 onSubmit
    e.stopPropagation()
    if (loading) {
      return
    }
    const result = Object.fromEntries(visibleFields(draft).map((k) => [k, check(k, draft)]))
    setErrors(result)
    if (Object.values(result).some(Boolean)) {
      return
    }
    const input = draft.toInput()
    if (nodeId === null) {
      if (takenPorts?.includes(input.port)) {
        setPortTaken(true)
        return
      }
      // 保留公钥，再次打开时仍能显示；后端忽略这个字段
      if (input.security.reality && publicKey) {
        input.security.reality.public_key = publicKey
      }
      onSaved(input)
      onOpenChange(false)
      return
    }
    setLoading(true)
    try {
      onSaved(inbound && 'id' in inbound ? await InboundApi.update(inbound.id, input) : await InboundApi.create(nodeId, input))
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setPortTaken(true)
        return
      }
      // 添加时的 404 是节点已被删除
      const key = !inbound && err instanceof ApiError && err.status === 404 ? 'node.error.notFound' : InboundApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  // 带标签和错误提示的表单项；wide 时在两列布局中占满一行
  function item(key: FieldKey | null, label: string, htmlFor: string | undefined, control: ReactNode, wide = false) {
    const error = key === 'port' && portTaken ? t('inbound.form.portTaken') : key ? errors[key] : undefined
    return (
      <Field data-invalid={!!error} className={wide ? 'sm:col-span-2' : undefined}>
        <FieldLabel htmlFor={htmlFor}>{label}</FieldLabel>
        {control}
        <FieldError>{error}</FieldError>
      </Field>
    )
  }

  const pathVisible = transport.type === 'ws' || transport.type === 'httpupgrade' || transport.type === 'xhttp'

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-[640px]">
        <DialogHeader>
          <DialogTitle>{inbound ? t('inbound.edit') : t('inbound.add')}</DialogTitle>
        </DialogHeader>
        <form noValidate onSubmit={submit} className="flex flex-col gap-6">
          <div className="grid grid-cols-1 gap-x-4 gap-y-5 sm:grid-cols-2">
            {item(
              null,
              t('inbound.form.protocol'),
              'inbound-protocol',
              <OptionSelect
                id="inbound-protocol"
                value={draft.protocol}
                options={matrix.capabilities.protocols.map((p) => ({ value: p, label: PROXY_LABELS[p] }))}
                onChange={(v) =>
                  update((d) => {
                    d.protocol = v
                  })
                }
              />,
              true,
            )}

            {item(
              'port',
              t('inbound.form.port'),
              'inbound-port',
              <div className="flex gap-2">
                <Input
                  id="inbound-port"
                  type="number"
                  inputMode="numeric"
                  min={1}
                  max={65535}
                  step={1}
                  className="min-w-0 flex-1"
                  value={draft.port ?? ''}
                  aria-invalid={!!errors.port || portTaken}
                  onChange={(e) =>
                    update((d) => {
                      d.port = e.target.value === '' ? null : Number(e.target.value)
                    })
                  }
                  onBlur={() => validate('port')}
                />
                <Button
                  type="button"
                  variant="outline"
                  onClick={() =>
                    update((d) => {
                      d.port = InboundDraft.randomPort()
                    })
                  }
                >
                  {t('inbound.form.randomPort')}
                </Button>
              </div>,
            )}
            {item(
              'listen',
              t('inbound.form.listen'),
              'inbound-listen',
              <Input
                id="inbound-listen"
                {...ltr}
                value={draft.listen}
                placeholder={t('inbound.form.listenAll')}
                maxLength={255}
                aria-invalid={!!errors.listen}
                onChange={(e) =>
                  update((d) => {
                    d.listen = e.target.value
                  })
                }
                onBlur={() => validate('listen')}
              />,
            )}

            {item(
              null,
              t('inbound.form.remark'),
              'inbound-remark',
              <Input
                id="inbound-remark"
                value={draft.remark}
                maxLength={255}
                onChange={(e) =>
                  update((d) => {
                    d.remark = e.target.value
                  })
                }
              />,
              true,
            )}

            <Separator className="sm:col-span-2" />

            {item(
              null,
              t('inbound.form.transport'),
              'inbound-transport',
              <OptionSelect
                id="inbound-transport"
                value={transport.type}
                options={(entry?.transports ?? []).map((tr) => ({ value: tr, label: PROXY_LABELS[tr] }))}
                onChange={(v) =>
                  update((d) => {
                    d.transport.type = v
                  })
                }
              />,
            )}
            {item(
              null,
              t('inbound.form.security'),
              'inbound-security',
              <OptionSelect
                id="inbound-security"
                value={security.type}
                options={(entry?.securities ?? []).map((s) => ({
                  value: s,
                  label: securityLabel(s),
                  disabled: !draft.securityAllowed(s),
                }))}
                onChange={(v) =>
                  update((d) => {
                    d.security.type = v
                  })
                }
              />,
            )}

            {pathVisible && (
              <>
                {item(
                  'path',
                  t('inbound.form.path'),
                  'inbound-path',
                  <Input
                    id="inbound-path"
                    {...ltr}
                    value={transport.path}
                    maxLength={255}
                    aria-invalid={!!errors.path}
                    onChange={(e) =>
                      update((d) => {
                        d.transport.path = e.target.value
                      })
                    }
                    onBlur={() => validate('path')}
                  />,
                )}
                {item(
                  null,
                  t('inbound.form.host'),
                  'inbound-host',
                  <Input
                    id="inbound-host"
                    {...ltr}
                    value={transport.host}
                    maxLength={255}
                    onChange={(e) =>
                      update((d) => {
                        d.transport.host = e.target.value
                      })
                    }
                  />,
                )}
              </>
            )}
            {transport.type === 'xhttp' &&
              item(
                null,
                t('inbound.form.mode'),
                'inbound-mode',
                <OptionSelect
                  id="inbound-mode"
                  value={transport.mode}
                  options={XHTTP_MODES.map((m) => ({ value: m, label: m }))}
                  onChange={(v) =>
                    update((d) => {
                      d.transport.mode = v
                    })
                  }
                />,
              )}
            {transport.type === 'grpc' &&
              item(
                'serviceName',
                t('inbound.form.serviceName'),
                'inbound-service',
                <Input
                  id="inbound-service"
                  {...ltr}
                  value={transport.service_name}
                  maxLength={255}
                  aria-invalid={!!errors.serviceName}
                  onChange={(e) =>
                    update((d) => {
                      d.transport.service_name = e.target.value
                    })
                  }
                  onBlur={() => validate('serviceName')}
                />,
              )}

            {security.type === 'tls' && (
              <>
                {item(
                  'certificate',
                  t('inbound.form.certificate'),
                  'inbound-certificate',
                  <Select
                    value={security.tls.certificate_id === null ? '' : String(security.tls.certificate_id)}
                    onValueChange={(v) =>
                      update(
                        (d) => {
                          d.security.tls.certificate_id = Number(v)
                        },
                        ['certificate'],
                      )
                    }
                  >
                    <SelectTrigger id="inbound-certificate" className="w-full" aria-invalid={!!errors.certificate}>
                      <SelectValue>
                        <span dir="auto" className="truncate">
                          {certificate?.name}
                        </span>
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent position="popper" className="max-w-(--radix-select-trigger-width)">
                      {certificates.length === 0 && (
                        <Button asChild variant="ghost" className="w-full">
                          <Link to="/certificates">{t('cert.add')}</Link>
                        </Button>
                      )}
                      {certificates.map((c) => (
                        <SelectItem key={c.id} value={String(c.id)}>
                          <span className="flex min-w-0 flex-col">
                            <span dir="auto" className="truncate">
                              {c.name}
                            </span>
                            <span dir="ltr" className="truncate text-xs text-muted-foreground">
                              {c.domains.join(', ')}
                            </span>
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>,
                )}
                {item(
                  'serverName',
                  t('inbound.form.serverName'),
                  'inbound-sni',
                  <>
                    <Input
                      id="inbound-sni"
                      {...ltr}
                      list="inbound-sni-options"
                      autoComplete="off"
                      value={security.tls.server_name}
                      maxLength={255}
                      aria-invalid={!!errors.serverName}
                      onChange={(e) =>
                        update((d) => {
                          d.security.tls.server_name = e.target.value
                        })
                      }
                      onBlur={() => validate('serverName')}
                    />
                    <datalist id="inbound-sni-options">
                      {CertDomains.candidates(certificate?.domains ?? []).map((domain) => (
                        <option key={domain} value={domain} />
                      ))}
                    </datalist>
                  </>,
                )}
                {item(
                  null,
                  t('inbound.form.alpn'),
                  undefined,
                  <ToggleGroup
                    type="multiple"
                    variant="outline"
                    dir="ltr"
                    aria-label={t('inbound.form.alpn')}
                    value={security.tls.alpn}
                    onValueChange={(v) =>
                      update((d) => {
                        d.security.tls.alpn = v
                      })
                    }
                  >
                    {ALPN.map((a) => (
                      <ToggleGroupItem key={a} value={a}>
                        {a}
                      </ToggleGroupItem>
                    ))}
                  </ToggleGroup>,
                )}
              </>
            )}

            {security.type === 'reality' && (
              <>
                {item(
                  'target',
                  t('inbound.form.target'),
                  'inbound-target',
                  <Input
                    id="inbound-target"
                    {...ltr}
                    value={security.reality.target}
                    maxLength={255}
                    aria-invalid={!!errors.target}
                    onChange={(e) =>
                      update((d) => {
                        d.security.reality.target = e.target.value
                      })
                    }
                    onBlur={() => validate('target')}
                  />,
                )}
                {item(
                  'serverNames',
                  t('inbound.form.serverNames'),
                  undefined,
                  <TagsInput
                    value={security.reality.server_names}
                    maxLength={255}
                    label={t('inbound.form.serverNames')}
                    invalid={!!errors.serverNames}
                    onChange={(v) =>
                      update(
                        (d) => {
                          d.security.reality.server_names = v
                        },
                        ['serverNames'],
                      )
                    }
                  />,
                )}
                {item(
                  'privateKey',
                  t('inbound.form.privateKey'),
                  'inbound-private-key',
                  <div className="flex gap-2">
                    <Input
                      id="inbound-private-key"
                      {...ltr}
                      className="min-w-0 flex-1 font-mono"
                      value={security.reality.private_key}
                      maxLength={255}
                      aria-invalid={!!errors.privateKey}
                      onChange={(e) =>
                        update((d) => {
                          d.security.reality.private_key = e.target.value
                        })
                      }
                      onBlur={() => validate('privateKey')}
                    />
                    <Button type="button" variant="outline" disabled={generating} onClick={generateKeypair}>
                      {generating && <Spinner />}
                      {t('inbound.form.generateKeypair')}
                    </Button>
                  </div>,
                  true,
                )}
                {publicKey &&
                  item(
                    null,
                    t('inbound.form.publicKey'),
                    'inbound-public-key',
                    <div className="flex gap-2">
                      <Input
                        id="inbound-public-key"
                        dir="ltr"
                        className="min-w-0 flex-1 font-mono"
                        value={publicKey}
                        readOnly
                      />
                      <Button type="button" variant="outline" onClick={() => copy(publicKey)}>
                        {t('common.copy')}
                      </Button>
                    </div>,
                    true,
                  )}
                {item(
                  'shortIds',
                  t('inbound.form.shortIds'),
                  undefined,
                  <div className="flex items-start gap-2">
                    <div className="min-w-0 flex-1">
                      <TagsInput
                        value={security.reality.short_ids}
                        maxLength={16}
                        label={t('inbound.form.shortIds')}
                        invalid={!!errors.shortIds}
                        onChange={(v) =>
                          update(
                            (d) => {
                              d.security.reality.short_ids = v
                            },
                            ['shortIds'],
                          )
                        }
                      />
                    </div>
                    <Button type="button" variant="outline" onClick={() => update((d) => d.addShortId(), ['shortIds'])}>
                      {t('inbound.form.generate')}
                    </Button>
                  </div>,
                )}
              </>
            )}

            {draft.protocol === 'vless' &&
              item(
                null,
                t('inbound.form.flow'),
                'inbound-flow',
                <OptionSelect
                  id="inbound-flow"
                  value={settings.flow || NO_FLOW}
                  options={(entry?.options.flows ?? []).map((f) => ({
                    value: f || NO_FLOW,
                    label: f || t('inbound.form.none'),
                    disabled: !draft.flowAllowed(f),
                  }))}
                  onChange={(v) =>
                    update((d) => {
                      d.settings.flow = v === NO_FLOW ? '' : v
                    })
                  }
                />,
              )}

            {draft.protocol === 'shadowsocks' && (
              <>
                {item(
                  null,
                  t('inbound.form.method'),
                  'inbound-method',
                  <OptionSelect
                    id="inbound-method"
                    value={settings.method}
                    options={(entry?.options.methods ?? []).map((m) => ({ value: m, label: m }))}
                    onChange={(v) =>
                      update((d) => {
                        d.settings.method = v
                      })
                    }
                  />,
                )}
                {keyBytes !== null &&
                  item(
                    'password',
                    t('inbound.form.password'),
                    'inbound-password',
                    <div className="flex gap-2">
                      <Input
                        id="inbound-password"
                        {...ltr}
                        className="min-w-0 flex-1 font-mono"
                        value={settings.password}
                        maxLength={255}
                        aria-invalid={!!errors.password}
                        onChange={(e) =>
                          update((d) => {
                            d.settings.password = e.target.value
                          })
                        }
                        onBlur={() => validate('password')}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        onClick={() => update((d) => d.generatePassword())}
                      >
                        {t('inbound.form.generate')}
                      </Button>
                    </div>,
                    true,
                  )}
              </>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <div className="me-auto flex min-h-9 items-center gap-2">
              <Switch
                id="inbound-enabled"
                checked={draft.enabled}
                onCheckedChange={(v) =>
                  update((d) => {
                    d.enabled = v
                  })
                }
              />
              <Label htmlFor="inbound-enabled">{t('inbound.form.enabled')}</Label>
            </div>
            <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={loading}>
              {loading && <Spinner />}
              {t('common.save')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
