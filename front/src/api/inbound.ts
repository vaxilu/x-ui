import { api, ApiError } from './client'
import type { Core, Protocol, SecurityType, TransportType } from './proxy'

export type XhttpMode = 'auto' | 'packet-up' | 'stream-up' | 'stream-one'

export interface Transport {
  type: TransportType
  // ws、httpupgrade、xhttp
  path?: string
  host?: string
  // grpc
  service_name?: string
  // xhttp
  mode?: XhttpMode
}

export interface TlsSettings {
  certificate_id: number
  // 必须被证书的 domains 覆盖
  server_name: string
  alpn: string[]
}

export interface RealitySettings {
  // host:port
  target: string
  server_names: string[]
  private_key: string
  // 每个为 0～16 位、长度为偶数的十六进制
  short_ids: string[]
  // 只在返回值里出现，由私钥推导
  public_key?: string
}

export interface Security {
  type: SecurityType
  tls?: TlsSettings
  reality?: RealitySettings
}

// 字段随协议变化：vless 为 flow；shadowsocks 为 method、password
export interface InboundSettings {
  flow?: string
  method?: string
  password?: string
}

export interface InboundInput {
  port: number
  // 空表示监听全部地址
  listen: string
  remark: string
  enabled: boolean
  protocol: Protocol
  core: Core
  transport: Transport
  security: Security
  settings: InboundSettings
}

export interface Inbound extends InboundInput {
  id: number
  node_id: number
}

export class InboundApi {
  static list(nodeId: number): Promise<Inbound[]> {
    return api.get<Inbound[]>(`/nodes/${nodeId}/inbounds`)
  }

  static create(nodeId: number, input: InboundInput): Promise<Inbound> {
    return api.post<Inbound>(`/nodes/${nodeId}/inbounds`, input)
  }

  // 整体替换
  static update(id: number, input: InboundInput): Promise<Inbound> {
    return api.put<Inbound>(`/inbounds/${id}`, input)
  }

  static setEnabled(inbound: Inbound, enabled: boolean): Promise<Inbound> {
    const { port, listen, remark, protocol, core, transport, security, settings } = inbound
    return InboundApi.update(inbound.id, { port, listen, remark, enabled, protocol, core, transport, security, settings })
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/inbounds/${id}`)
  }

  // 入站接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'inbound.error.invalid'
      case 401:
        return null
      case 404:
        return 'inbound.error.notFound'
      case 409:
        return 'inbound.form.portTaken'
      default:
        return 'error.server'
    }
  }
}
