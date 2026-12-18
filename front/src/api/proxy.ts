import { api, ApiError } from './client'

export type Protocol = 'vless' | 'vmess' | 'trojan' | 'shadowsocks'
export type Core = 'xray'
export type TransportType = 'tcp' | 'ws' | 'grpc' | 'httpupgrade' | 'xhttp'
export type SecurityType = 'none' | 'tls' | 'reality'

// 只出现适用于该协议的键
export interface CapabilityOptions {
  flows?: string[]
  methods?: string[]
}

export interface CapabilityEntry {
  protocol: Protocol
  core: Core
  transports: TransportType[]
  securities: SecurityType[]
  options: CapabilityOptions
}

export interface Capabilities {
  protocols: Protocol[]
  cores: Core[]
  // 没有出现的（协议，内核）组合不支持
  matrix: CapabilityEntry[]
}

// base64url，无填充
export interface RealityKeypair {
  private_key: string
  public_key: string
}

// 协议、传输方式、安全层的专有名词，各语言下都不翻译；安全层「无」走 i18n
export const PROXY_LABELS: Record<Protocol | TransportType | Exclude<SecurityType, 'none'>, string> = {
  vless: 'VLESS',
  vmess: 'VMess',
  trojan: 'Trojan',
  shadowsocks: 'Shadowsocks',
  tcp: 'TCP',
  ws: 'WebSocket',
  grpc: 'gRPC',
  httpupgrade: 'HTTPUpgrade',
  xhttp: 'XHTTP',
  tls: 'TLS',
  reality: 'REALITY',
}

export class ProxyMatrix {
  constructor(readonly capabilities: Capabilities) {}

  entry(protocol: Protocol, core: Core): CapabilityEntry | undefined {
    return this.capabilities.matrix.find((e) => e.protocol === protocol && e.core === core)
  }

  coresFor(protocol: Protocol): Core[] {
    return this.capabilities.cores.filter((core) => this.entry(protocol, core))
  }
}

export class ProxyApi {
  static capabilities(): Promise<Capabilities> {
    return api.get<Capabilities>('/proxy/capabilities')
  }

  static realityKeypair(): Promise<RealityKeypair> {
    return api.post<RealityKeypair>('/proxy/reality-keypair')
  }

  // 401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 401:
        return null
      default:
        return 'error.server'
    }
  }
}
