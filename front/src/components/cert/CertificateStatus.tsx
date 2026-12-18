import { useTranslation } from 'react-i18next'

import type { Certificate, CertificateStatus as Status } from '@/api/certificate'
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Spinner } from '@/components/ui/spinner'

function statusClass(status: Status): string | undefined {
  switch (status) {
    case 'pending':
    case 'valid':
      return undefined
    case 'expiring':
      return 'text-warning'
    case 'expired':
      return 'text-destructive'
    default: {
      const unknown: never = status
      throw new Error(`unknown status: ${unknown}`)
    }
  }
}

// trigger：表格里悬停显示失败原因，卡片里点击显示
export function CertificateStatus({ certificate, trigger }: { certificate: Certificate; trigger: 'hover' | 'click' }) {
  const { t } = useTranslation()

  const failed = (
    <button
      type="button"
      className="cursor-pointer rounded-sm text-destructive underline decoration-dotted underline-offset-3 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
    >
      {t('cert.status.failed')}
    </button>
  )
  const errorText = (
    <div dir="auto" className="whitespace-pre-wrap wrap-anywhere">
      {certificate.last_error}
    </div>
  )

  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      {certificate.issuing ? (
        <span className="inline-flex items-center gap-1.5">
          <Spinner className="size-3.5" />
          {t('cert.status.issuing')}
        </span>
      ) : (
        <span className={statusClass(certificate.status)}>{t(`cert.status.${certificate.status}`)}</span>
      )}
      {certificate.last_error && (
        <>
          <span aria-hidden="true">·</span>
          {trigger === 'hover' ? (
            <HoverCard openDelay={100}>
              <HoverCardTrigger asChild>{failed}</HoverCardTrigger>
              <HoverCardContent className="w-auto max-w-90 text-sm">{errorText}</HoverCardContent>
            </HoverCard>
          ) : (
            <Popover>
              <PopoverTrigger asChild>{failed}</PopoverTrigger>
              <PopoverContent className="w-auto max-w-90 text-sm">{errorText}</PopoverContent>
            </Popover>
          )}
        </>
      )}
    </span>
  )
}
