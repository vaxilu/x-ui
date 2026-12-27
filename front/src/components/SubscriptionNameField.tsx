import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { SubscriptionName } from '@/api/setting'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

export function SubscriptionNameField({
  value,
  onChange,
  placeholder,
  disabled,
}: {
  value: string
  onChange: (value: string) => void
  placeholder: string
  disabled: boolean
}) {
  const { t } = useTranslation()
  const id = useId()
  const invalid = !SubscriptionName.valid(value)
  return (
    <Field data-invalid={invalid}>
      <FieldLabel htmlFor={id}>{t('subscriptionName.label')}</FieldLabel>
      <Input
        id={id}
        dir="auto"
        className="max-md:h-11"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        disabled={disabled}
        aria-invalid={invalid}
        aria-describedby={invalid ? `${id}-error` : undefined}
      />
      {invalid && <FieldError id={`${id}-error`}>{t('subscriptionName.invalid')}</FieldError>}
    </Field>
  )
}
