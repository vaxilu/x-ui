import { api, ApiError } from './client'

export type CertificateSource = 'acme' | 'upload'
export type KeyType = 'ec256' | 'ec384' | 'rsa2048' | 'rsa4096'
// pending：还没有证书；expiring：7 天内过期
export type CertificateStatus = 'pending' | 'valid' | 'expiring' | 'expired'

// 上传的证书 dns_account_id 为 0、key_type 为空、auto_renew 为 false、next_attempt_at 为 null
export interface Certificate {
  id: number
  name: string
  source: CertificateSource
  // 主机名、*. 开头的一级通配符；上传的证书还可能有 IP
  domains: string[]
  dns_account_id: number
  key_type: KeyType | ''
  auto_renew: boolean
  status: CertificateStatus
  // 申请任务正在运行
  issuing: boolean
  // 非空表示上次申请失败
  last_error: string
  // 以下时间为 RFC3339
  last_attempt_at: string | null
  next_attempt_at: string | null
  issuer: string
  not_before: string | null
  not_after: string | null
  inbound_count: number
}

export interface AcmeCertificateInput {
  name: string
  source: 'acme'
  domains: string[]
  dns_account_id: number
  key_type: KeyType
  auto_renew: boolean
}

export interface UploadCertificateInput {
  name: string
  source: 'upload'
  // 修改时两个都为空表示保持原证书
  cert_pem: string
  key_pem: string
}

export type CertificateInput = AcmeCertificateInput | UploadCertificateInput

export const KEY_TYPES: KeyType[] = ['ec256', 'ec384', 'rsa2048', 'rsa4096']

// 专有名词，各语言下都不翻译
export const KEY_TYPE_LABELS: Record<KeyType, string> = {
  ec256: 'ECDSA P-256',
  ec384: 'ECDSA P-384',
  rsa2048: 'RSA 2048',
  rsa4096: 'RSA 4096',
}

export class CertificateApi {
  static list(): Promise<Certificate[]> {
    return api.get<Certificate[]>('/certificates')
  }

  static create(input: CertificateInput): Promise<Certificate> {
    return api.post<Certificate>('/certificates', input)
  }

  // source 不能修改
  static update(id: number, input: CertificateInput): Promise<Certificate> {
    return api.put<Certificate>(`/certificates/${id}`, input)
  }

  static setAutoRenew(cert: Certificate, autoRenew: boolean): Promise<Certificate> {
    const { name, domains, dns_account_id, key_type } = cert
    return CertificateApi.update(cert.id, {
      name,
      source: 'acme',
      domains,
      dns_account_id,
      key_type: key_type || 'ec256',
      auto_renew: autoRenew,
    })
  }

  static renew(id: number): Promise<Certificate> {
    return api.post<Certificate>(`/certificates/${id}/renew`)
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/certificates/${id}`)
  }

  // 证书接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'cert.error.invalid'
      case 401:
        return null
      case 404:
        return 'cert.error.notFound'
      case 409:
        return 'cert.form.nameExists'
      case 422:
        return 'cert.error.domainInUse'
      default:
        return 'error.server'
    }
  }
}

// 主机名，可含国际化域名的字母；最后一级不能全是数字，以排除 IP
const HOSTNAME = /^([\p{L}\p{N}]([\p{L}\p{N}-]{0,61}[\p{L}\p{N}])?\.)+[\p{L}\p{N}]([\p{L}\p{N}-]{0,61}[\p{L}\p{N}])?$/u

// 证书域名的规范化、校验和覆盖判断；后端校验为准，这里只做基本检查
export class CertDomains {
  static normalize(value: string): string {
    return value.trim().toLowerCase()
  }

  // 主机名，或 *. 开头的一级通配符
  static isValid(value: string): boolean {
    const host = value.startsWith('*.') ? value.slice(2) : value
    return host.length <= 253 && HOSTNAME.test(host) && !/^\d+$/.test(host.slice(host.lastIndexOf('.') + 1))
  }

  // 精确匹配，或 *.example.com 覆盖 a.example.com（不覆盖 example.com 和 a.b.example.com）
  static covers(domains: string[], host: string): boolean {
    const name = CertDomains.normalize(host)
    return domains.some((domain) => {
      if (domain === name) {
        return true
      }
      if (!domain.startsWith('*.')) {
        return false
      }
      const suffix = domain.slice(1)
      const label = name.slice(0, -suffix.length)
      return name.endsWith(suffix) && label !== '' && !label.includes('.')
    })
  }

  // 入站域名的候选：证书中的非通配符项
  static candidates(domains: string[]): string[] {
    return domains.filter((domain) => !domain.startsWith('*.'))
  }
}
