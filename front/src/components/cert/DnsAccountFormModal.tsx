import { Eye, EyeOff } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { DnsApi, type DnsAccount, type DnsProvider, type DnsProviderField } from '@/api/dns'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'

// 密码类输入框，可切换明文显示
function SecretInput({ id, ...props }: React.ComponentProps<'input'> & { id: string }) {
  const { t } = useTranslation()
  const [visible, setVisible] = useState(false)
  return (
    <InputGroup>
      <InputGroupInput id={id} type={visible ? 'text' : 'password'} {...props} />
      <InputGroupAddon align="inline-end">
        <InputGroupButton
          size="icon-xs"
          aria-label={t('dns.form.showSecret')}
          aria-pressed={visible}
          aria-controls={id}
          onClick={() => setVisible((v) => !v)}
        >
          {visible ? <EyeOff /> : <Eye />}
        </InputGroupButton>
      </InputGroupAddon>
    </InputGroup>
  )
}

// account 为 null 时添加，否则编辑该账号；父组件每次打开时换 key 重新挂载，表单从 props 初始化
export function DnsAccountFormModal({
  open,
  onOpenChange,
  account,
  providers,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  account: DnsAccount | null
  providers: DnsProvider[]
  onSaved: (account: DnsAccount) => void
}) {
  const { t } = useTranslation()

  const [name, setName] = useState(account?.name ?? '')
  const [provider, setProvider] = useState(account?.provider ?? providers[0]?.id ?? '')
  const [credentials, setCredentials] = useState<Record<string, string>>({ ...account?.credentials })
  // 键为 name 或凭据字段的 key
  const [errors, setErrors] = useState<Record<string, string | undefined>>({})
  const [loading, setLoading] = useState(false)

  const fields = providers.find((p) => p.id === provider)?.fields ?? []

  // 编辑时已填写的敏感字段留空表示保持原值
  function keepsValue(field: DnsProviderField): boolean {
    return !!account && field.secret && account.configured.includes(field.key)
  }

  function validateName(value: string): boolean {
    const message = value.trim() ? undefined : t('dns.form.nameRequired')
    setErrors((e) => ({ ...e, name: message }))
    return !message
  }

  function validateField(field: DnsProviderField, value: string): boolean {
    const message = field.required && !keepsValue(field) && !value.trim() ? t('dns.form.required') : undefined
    setErrors((e) => ({ ...e, [field.key]: message }))
    return !message
  }

  // 只有添加时能换服务商，换了之后清空已填的凭据
  function changeProvider(value: string) {
    setProvider(value)
    setCredentials({})
    setErrors((e) => ({ name: e.name }))
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading) {
      return
    }
    const ok = [validateName(name), ...fields.map((f) => validateField(f, credentials[f.key] ?? ''))].every(Boolean)
    if (!ok) {
      return
    }
    const input = {
      name: name.trim(),
      provider,
      credentials: Object.fromEntries(fields.map((f) => [f.key, (credentials[f.key] ?? '').trim()])),
    }
    setLoading(true)
    try {
      onSaved(account ? await DnsApi.update(account.id, input) : await DnsApi.create(input))
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setErrors((e) => ({ ...e, name: t('dns.form.nameExists') }))
        return
      }
      const key = DnsApi.errorKey(err)
      if (key) {
        toast.error(t(key as 'error.server'))
      }
    } finally {
      setLoading(false)
    }
  }

  const blockWhileLoading = (e: Event) => {
    if (loading) {
      e.preventDefault()
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="sm:max-w-[480px]"
        onInteractOutside={blockWhileLoading}
        onEscapeKeyDown={blockWhileLoading}
        showCloseButton={!loading}
      >
        <DialogHeader>
          <DialogTitle>{account ? t('dns.edit') : t('dns.add')}</DialogTitle>
        </DialogHeader>
        <form noValidate onSubmit={submit}>
          <FieldGroup>
            <Field data-invalid={!!errors.name}>
              <FieldLabel htmlFor="dns-name">{t('dns.form.name')}</FieldLabel>
              <Input
                id="dns-name"
                value={name}
                maxLength={255}
                aria-invalid={!!errors.name}
                onChange={(e) => {
                  setName(e.target.value)
                  setErrors((er) => ({ ...er, name: undefined }))
                }}
                onBlur={(e) => validateName(e.target.value)}
              />
              <FieldError>{errors.name}</FieldError>
            </Field>
            <Field>
              <FieldLabel htmlFor="dns-provider">{t('dns.form.provider')}</FieldLabel>
              <Select value={provider} onValueChange={changeProvider} disabled={!!account}>
                <SelectTrigger id="dns-provider" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {providers.map((p) => (
                    <SelectItem key={p.id} value={p.id}>
                      {DnsApi.providerName(p.id)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            {fields.map((field) => {
              const id = `dns-field-${field.key}`
              const props = {
                id,
                value: credentials[field.key] ?? '',
                dir: 'ltr',
                placeholder: keepsValue(field) ? t('dns.form.keepUnchanged') : '',
                autoComplete: field.secret ? 'new-password' : 'off',
                autoCapitalize: 'off',
                spellCheck: false,
                'aria-invalid': !!errors[field.key],
                onChange: (e: React.ChangeEvent<HTMLInputElement>) =>
                  setCredentials((c) => ({ ...c, [field.key]: e.target.value })),
                onBlur: (e: React.FocusEvent<HTMLInputElement>) => validateField(field, e.target.value),
              }
              return (
                <Field key={`${provider}.${field.key}`} data-invalid={!!errors[field.key]}>
                  <FieldLabel htmlFor={id}>{DnsApi.fieldLabel(field.key)}</FieldLabel>
                  {field.secret ? <SecretInput {...props} /> : <Input {...props} />}
                  <FieldError>{errors[field.key]}</FieldError>
                </Field>
              )
            })}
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
