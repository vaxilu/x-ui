import { Lock, User } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'

import { ApiError } from '@/api/client'
import { LocaleSelect } from '@/components/LocaleSelect'
import { ThemeSelect } from '@/components/ThemeSelect'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Spinner } from '@/components/ui/spinner'
import { safeRedirect } from '@/router'
import { useAuthStore } from '@/stores/auth'

type LoginField = 'username' | 'password'

export default function LoginPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const login = useAuthStore((s) => s.login)

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [errors, setErrors] = useState<Partial<Record<LoginField, string>>>({})
  const [loading, setLoading] = useState(false)

  function errorText(err: unknown): string {
    if (!(err instanceof ApiError)) {
      return t('error.server')
    }
    switch (err.status) {
      case 0:
        return t('error.network')
      case 400:
        return t('error.badRequest')
      case 401:
        return t('error.invalidCredentials')
      case 429:
        return t('error.tooManyAttempts')
      default:
        return t('error.server')
    }
  }

  function validate(field: LoginField, value: string) {
    const message = value ? undefined : t(field === 'username' ? 'login.usernameRequired' : 'login.passwordRequired')
    setErrors((e) => ({ ...e, [field]: message }))
    return !message
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (loading) {
      return
    }
    const ok = [validate('username', username), validate('password', password)].every(Boolean)
    if (!ok) {
      return
    }
    setLoading(true)
    try {
      await login(username, password)
      await navigate(safeRedirect(params.get('redirect')), { replace: true })
    } catch (err) {
      toast.error(errorText(err))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="relative isolate flex min-h-svh flex-col bg-linear-to-br from-primary/10 via-background to-primary/5 px-4 pt-3 pb-6 md:px-6">
      <svg aria-hidden="true" viewBox="0 0 1440 900" preserveAspectRatio="none"
        className="absolute inset-0 -z-10 size-full text-primary/15">
        {Array.from({ length: 32 }, (_, i) => (
          <path
            key={i}
            d={`M0 ${300 + i * 15} C480 ${180 + i * 24} 960 ${1150 - i * 22} 1440 ${520 - i * 10}`}
            fill="none"
            stroke="currentColor"
          />
        ))}
      </svg>
      <header className="flex justify-end gap-1">
        <ThemeSelect />
        <LocaleSelect />
      </header>
      <main className="flex flex-1 items-center justify-center py-6">
        <Card className="w-full max-w-sm rounded-2xl shadow-xl shadow-primary/5 sm:px-2 sm:py-8 dark:shadow-black/20">
          <CardHeader className="flex items-center justify-center gap-3">
            <span aria-hidden="true" className="size-9 bg-primary mask-[url(/logo.svg)] mask-contain mask-no-repeat" />
            <h1 dir="ltr" className="text-2xl font-bold tracking-tight">
              x-ui
            </h1>
          </CardHeader>
          <CardContent>
            <form noValidate onSubmit={submit}>
              <FieldGroup>
                <Field data-invalid={!!errors.username}>
                  <FieldLabel htmlFor="login-username">{t('login.username')}</FieldLabel>
                  <InputGroup className="h-11">
                    <InputGroupAddon>
                      <User />
                    </InputGroupAddon>
                    <InputGroupInput
                      id="login-username"
                      value={username}
                      maxLength={64}
                      autoComplete="username"
                      autoCapitalize="off"
                      spellCheck={false}
                      aria-invalid={!!errors.username}
                      onChange={(e) => setUsername(e.target.value)}
                      onBlur={(e) => validate('username', e.target.value)}
                    />
                  </InputGroup>
                  <FieldError>{errors.username}</FieldError>
                </Field>
                <Field data-invalid={!!errors.password}>
                  <FieldLabel htmlFor="login-password">{t('login.password')}</FieldLabel>
                  <InputGroup className="h-11">
                    <InputGroupAddon>
                      <Lock />
                    </InputGroupAddon>
                    <InputGroupInput
                      id="login-password"
                      type="password"
                      value={password}
                      maxLength={128}
                      autoComplete="current-password"
                      aria-invalid={!!errors.password}
                      onChange={(e) => setPassword(e.target.value)}
                      onBlur={(e) => validate('password', e.target.value)}
                    />
                  </InputGroup>
                  <FieldError>{errors.password}</FieldError>
                </Field>
                <Button type="submit" size="lg" className="h-11 font-semibold" disabled={loading}>
                  {loading && <Spinner />}
                  {t('login.submit')}
                </Button>
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
      </main>
    </div>
  )
}
