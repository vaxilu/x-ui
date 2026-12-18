import { api, ApiError } from './client'
import i18n from '@/locales'

export interface DnsProviderField {
  key: string
  required: boolean
  // 敏感字段：接口返回时值为空字符串
  secret: boolean
}

export interface DnsProvider {
  id: string
  // 按表单的显示顺序
  fields: DnsProviderField[]
}

export interface DnsAccount {
  id: number
  name: string
  provider: string
  // 敏感字段的值总是空字符串
  credentials: Record<string, string>
  // 已填写的敏感字段键
  configured: string[]
  certificate_count: number
}

export interface DnsAccountInput {
  name: string
  // 修改时不能变，带上原值
  provider: string
  // 修改时敏感字段为空字符串表示保持原值
  credentials: Record<string, string>
}

// 服务商名称中的专有名词，各语言下都不翻译；阿里云、腾讯云走 i18n
const PROVIDER_NAMES: Record<string, string> = {
  cloudflare: 'Cloudflare',
  route53: 'AWS Route 53',
  godaddy: 'GoDaddy',
  digitalocean: 'DigitalOcean',
  namecheap: 'Namecheap',
  namesilo: 'NameSilo',
}

// 凭据字段按服务商控制台里的叫法显示，不翻译
const FIELD_LABELS: Record<string, string> = {
  api_token: 'API Token',
  access_key_id: 'AccessKey ID',
  access_key_secret: 'AccessKey Secret',
  secret_id: 'SecretId',
  secret_key: 'SecretKey',
  secret_access_key: 'Secret Access Key',
  region: 'Region',
  hosted_zone_id: 'Hosted Zone ID',
  api_key: 'API Key',
  api_secret: 'API Secret',
  api_user: 'API User',
  client_ip: 'Client IP',
}

export class DnsApi {
  static providers(): Promise<DnsProvider[]> {
    return api.get<DnsProvider[]>('/dns/providers')
  }

  static list(): Promise<DnsAccount[]> {
    return api.get<DnsAccount[]>('/dns/accounts')
  }

  static create(input: DnsAccountInput): Promise<DnsAccount> {
    return api.post<DnsAccount>('/dns/accounts', input)
  }

  static update(id: number, input: DnsAccountInput): Promise<DnsAccount> {
    return api.put<DnsAccount>(`/dns/accounts/${id}`, input)
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/dns/accounts/${id}`)
  }

  // 未知的服务商原样显示标识
  static providerName(id: string): string {
    switch (id) {
      case 'alidns':
      case 'tencentcloud':
        return i18n.t(`dns.provider.${id}`)
      default:
        return PROVIDER_NAMES[id] ?? id
    }
  }

  // 未知的字段原样显示键名
  static fieldLabel(key: string): string {
    return FIELD_LABELS[key] ?? key
  }

  // DNS 账号接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'dns.error.invalid'
      case 401:
        return null
      case 404:
        return 'dns.error.notFound'
      case 409:
        return 'dns.form.nameExists'
      default:
        return 'error.server'
    }
  }
}
