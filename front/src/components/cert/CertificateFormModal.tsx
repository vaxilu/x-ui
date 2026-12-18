import { X } from 'lucide-react'
import { useRef, useState, type ChangeEvent, type FormEvent, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

import {
  CertDomains,
  CertificateApi,
  KEY_TYPE_LABELS,
  KEY_TYPES,
  type Certificate,
  type CertificateInput,
  type CertificateSource,
  type KeyType,
} from '@/api/certificate'
import { ApiError } from '@/api/client'
import { DnsApi, type DnsAccount } from '@/api/dns'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'

type PemField = 'cert_pem' | 'key_pem'
type FormField = 'name' | 'domains' | 'dns_account_id' | PemField

interface Model {
  source: CertificateSource
  name: string
  domains: string[]
  dns_account_id: number | null
  key_type: KeyType
  auto_renew: boolean
  cert_pem: string
  key_pem: string
}

const MAX_DOMAINS = 100
const PEM_FIELDS: PemField[] = ['cert_pem', 'key_pem']
const PEM_OTHER: Record<PemField, PemField> = { cert_pem: 'key_pem', key_pem: 'cert_pem' }

const filled = (v: string) => v.trim() !== ''

// certificate 为 null 时添加，否则编辑该证书；每次打开时由父组件换 key 重新挂载，表单状态随之重置
export function CertificateFormModal({
  open,
  onOpenChange,
  certificate,
  accounts,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  certificate: Certificate | null
  accounts: DnsAccount[]
  onSaved: (certificate: Certificate) => void
}) {
  const { t } = useTranslation()

  const [model, setModel] = useState<Model>(() => ({
    source: certificate?.source ?? 'acme',
    name: certificate?.name ?? '',
    domains: certificate?.source === 'acme' ? [...certificate.domains] : [],
    dns_account_id: certificate?.dns_account_id || null,
    key_type: certificate?.key_type || 'ec256',
    auto_renew: certificate ? certificate.auto_renew : true,
    cert_pem: '',
    key_pem: '',
  }))
  const [domainInput, setDomainInput] = useState('')
  const [errors, setErrors] = useState<Partial<Record<FormField, string>>>({})
  const [loading, setLoading] = useState(false)
  const fileInputs = useRef<Record<PemField, HTMLInputElement | null>>({ cert_pem: null, key_pem: null })

  function errorOf(field: FormField, m: Model): string | undefined {
    switch (field) {
      case 'name':
        return filled(m.name) ? undefined : t('cert.form.nameRequired')
      case 'domains': {
        if (m.domains.length === 0) {
          return t('cert.form.domainsRequired')
        }
        if (m.domains.length > MAX_DOMAINS) {
          return t('cert.form.domainsTooMany')
        }
        const invalid = m.domains.find((d) => !CertDomains.isValid(d))
        return invalid === undefined ? undefined : t('cert.form.domainInvalid', { domain: invalid })
      }
      case 'dns_account_id':
        return m.dns_account_id !== null ? undefined : t('cert.form.dnsAccountRequired')
      case 'cert_pem':
      case 'key_pem': {
        // 添加时两个都必填；编辑时都留空表示保持原证书，只填一个时报错
        if (filled(m[field])) {
          return undefined
        }
        if (!certificate) {
          return t(field === 'cert_pem' ? 'cert.form.certRequired' : 'cert.form.keyRequired')
        }
        return filled(m[PEM_OTHER[field]]) ? t('cert.form.pairRequired') : undefined
      }
      default: {
        const unknown: never = field
        throw new Error(`unknown field: ${unknown}`)
      }
    }
  }

  function validate(fields: FormField[], m: Model): boolean {
    const next = Object.fromEntries(fields.map((f) => [f, errorOf(f, m)]))
    setErrors((e) => ({ ...e, ...next }))
    return fields.every((f) => !next[f])
  }

  function fieldsFor(source: CertificateSource): FormField[] {
    switch (source) {
      case 'acme':
        return ['name', 'domains', 'dns_account_id']
      case 'upload':
        return ['name', ...PEM_FIELDS]
      default: {
        const unknown: never = source
        throw new Error(`unknown source: ${unknown}`)
      }
    }
  }

  function update(patch: Partial<Model>, revalidate: FormField[] = []): Model {
    const next = { ...model, ...patch }
    setModel(next)
    if (revalidate.length) {
      validate(revalidate, next)
    }
    return next
  }

  function setDomains(domains: string[]) {
    update({ domains }, ['domains'])
  }

  function addDomain() {
    const domain = CertDomains.normalize(domainInput)
    setDomainInput('')
    if (domain && !model.domains.includes(domain)) {
      setDomains([...model.domains, domain])
    }
  }

  function onDomainKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      addDomain()
    } else if (e.key === 'Backspace' && domainInput === '' && model.domains.length) {
      setDomains(model.domains.slice(0, -1))
    }
  }

  async function readFile(field: PemField, e: ChangeEvent<HTMLInputElement>) {
    const input = e.target
    const file = input.files?.[0]
    // 清空后再次选择同一个文件也会触发 change
    input.value = ''
    if (!file) {
      return
    }
    try {
      update({ [field]: await file.text() }, PEM_FIELDS)
    } catch {
      toast.error(t('cert.form.readFailed'))
    }
  }

  function toInput(): CertificateInput {
    const name = model.name.trim()
    switch (model.source) {
      case 'acme':
        return {
          name,
          source: 'acme',
          domains: model.domains,
          dns_account_id: model.dns_account_id ?? 0,
          key_type: model.key_type,
          auto_renew: model.auto_renew,
        }
      case 'upload':
        return { name, source: 'upload', cert_pem: model.cert_pem.trim(), key_pem: model.key_pem.trim() }
      default: {
        const unknown: never = model.source
        throw new Error(`unknown source: ${unknown}`)
      }
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading || !validate(fieldsFor(model.source), model)) {
      return
    }
    const input = toInput()
    setLoading(true)
    try {
      onSaved(certificate ? await CertificateApi.update(certificate.id, input) : await CertificateApi.create(input))
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setErrors((e) => ({ ...e, name: t('cert.form.nameExists') }))
        return
      }
      const key = CertificateApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(v) => !loading && onOpenChange(v)}>
      <DialogContent className="sm:max-w-140">
        <DialogHeader>
          <DialogTitle>{certificate ? t('cert.edit') : t('cert.add')}</DialogTitle>
        </DialogHeader>
        {certificate?.last_error && (
          <Alert variant="destructive">
            <AlertDescription dir="auto" className="whitespace-pre-wrap wrap-anywhere">
              {certificate.last_error}
            </AlertDescription>
          </Alert>
        )}
        <form noValidate onSubmit={submit} className="min-w-0">
          <FieldGroup>
            <Field>
              <FieldLabel>{t('cert.form.source')}</FieldLabel>
              <ToggleGroup
                type="single"
                variant="outline"
                value={model.source}
                disabled={!!certificate}
                onValueChange={(v) => v && update({ source: v as CertificateSource })}
              >
                <ToggleGroupItem value="acme">{t('cert.form.acme')}</ToggleGroupItem>
                <ToggleGroupItem value="upload">{t('cert.form.upload')}</ToggleGroupItem>
              </ToggleGroup>
            </Field>

            <Field data-invalid={!!errors.name}>
              <FieldLabel htmlFor="cert-name">{t('cert.form.name')}</FieldLabel>
              <Input
                id="cert-name"
                value={model.name}
                maxLength={255}
                aria-invalid={!!errors.name}
                onChange={(e) => {
                  update({ name: e.target.value })
                  if (errors.name === t('cert.form.nameExists')) {
                    setErrors((er) => ({ ...er, name: undefined }))
                  }
                }}
                onBlur={() => validate(['name'], model)}
              />
              <FieldError>{errors.name}</FieldError>
            </Field>

            {model.source === 'acme' ? (
              <>
                <Field data-invalid={!!errors.domains}>
                  <FieldLabel htmlFor="cert-domains">{t('cert.form.domains')}</FieldLabel>
                  {model.domains.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {model.domains.map((d) => (
                        <Badge key={d} variant="secondary" className="max-w-full min-w-0 gap-0.5 pe-0.5">
                          <span dir="ltr" className="truncate">
                            {d}
                          </span>
                          <button
                            type="button"
                            aria-label={`${t('cert.action.delete')} ${d}`}
                            className="cursor-pointer rounded-sm p-0.5 hover:bg-muted-foreground/20"
                            onClick={() => setDomains(model.domains.filter((x) => x !== d))}
                          >
                            <X className="size-3" />
                          </button>
                        </Badge>
                      ))}
                    </div>
                  )}
                  <Input
                    id="cert-domains"
                    dir="ltr"
                    value={domainInput}
                    maxLength={255}
                    autoCapitalize="off"
                    autoComplete="off"
                    spellCheck={false}
                    aria-invalid={!!errors.domains}
                    onChange={(e) => setDomainInput(e.target.value)}
                    onKeyDown={onDomainKeyDown}
                    onBlur={addDomain}
                  />
                  <FieldError>{errors.domains}</FieldError>
                </Field>

                <Field data-invalid={!!errors.dns_account_id}>
                  <FieldLabel htmlFor="cert-dns-account">{t('cert.form.dnsAccount')}</FieldLabel>
                  <Select
                    value={model.dns_account_id === null ? '' : String(model.dns_account_id)}
                    onValueChange={(v) => update({ dns_account_id: Number(v) }, ['dns_account_id'])}
                  >
                    <SelectTrigger id="cert-dns-account" className="w-full" aria-invalid={!!errors.dns_account_id}>
                      <SelectValue />
                    </SelectTrigger>
                    {/* 没有账号时菜单里只有一个链接，item-aligned 定位依赖选项，这里用 popper */}
                    <SelectContent position="popper">
                      {accounts.map((a) => (
                        <SelectItem key={a.id} value={String(a.id)}>
                          <span dir="auto" className="truncate">
                            {a.name}
                          </span>
                          <span className="shrink-0 text-muted-foreground">{DnsApi.providerName(a.provider)}</span>
                        </SelectItem>
                      ))}
                      {accounts.length === 0 && (
                        <Button variant="ghost" className="w-full" asChild>
                          <Link to="/dns-accounts">{t('dns.add')}</Link>
                        </Button>
                      )}
                    </SelectContent>
                  </Select>
                  <FieldError>{errors.dns_account_id}</FieldError>
                </Field>

                <Field>
                  <FieldLabel htmlFor="cert-key-type">{t('cert.form.keyType')}</FieldLabel>
                  <Select value={model.key_type} onValueChange={(v) => update({ key_type: v as KeyType })}>
                    <SelectTrigger id="cert-key-type" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {KEY_TYPES.map((k) => (
                        <SelectItem key={k} value={k}>
                          {KEY_TYPE_LABELS[k]}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>

                <Field orientation="horizontal">
                  <FieldLabel htmlFor="cert-auto-renew">{t('cert.form.autoRenew')}</FieldLabel>
                  <Switch
                    id="cert-auto-renew"
                    checked={model.auto_renew}
                    onCheckedChange={(v) => update({ auto_renew: v })}
                  />
                </Field>
              </>
            ) : (
              PEM_FIELDS.map((field) => (
                // 选择文件按钮放在 Field 外，不随校验失败变成错误色
                <div key={field} className="flex flex-col gap-3">
                  <Field data-invalid={!!errors[field]}>
                    <FieldLabel htmlFor={`cert-${field}`}>
                      {field === 'cert_pem' ? t('cert.form.cert') : t('cert.form.key')}
                    </FieldLabel>
                    <Textarea
                      id={`cert-${field}`}
                      dir="ltr"
                      value={model[field]}
                      placeholder={certificate ? t('cert.form.keepUnchanged') : ''}
                      autoCapitalize="off"
                      autoComplete="off"
                      spellCheck={false}
                      aria-invalid={!!errors[field]}
                      className="max-h-60 min-h-24 font-mono text-[13px] md:text-[13px]"
                      // 另一项因「需要同时填写」报错时一起重新校验
                      onChange={(e) => update({ [field]: e.target.value }, errors[PEM_OTHER[field]] ? PEM_FIELDS : [field])}
                      onBlur={() => validate([field], model)}
                    />
                    <FieldError>{errors[field]}</FieldError>
                  </Field>
                  <div>
                    <Button type="button" variant="outline" onClick={() => fileInputs.current[field]?.click()}>
                      {t('cert.form.chooseFile')}
                    </Button>
                  </div>
                  <input
                    ref={(el) => {
                      fileInputs.current[field] = el
                    }}
                    type="file"
                    hidden
                    accept=".pem,.crt,.cer,.key,.txt"
                    onChange={(e) => void readFile(field, e)}
                  />
                </div>
              ))
            )}

            <DialogFooter>
              <Button type="button" variant="outline" disabled={loading} onClick={() => onOpenChange(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={loading}>
                {loading && <Spinner />}
                {t('common.save')}
              </Button>
            </DialogFooter>
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  )
}
