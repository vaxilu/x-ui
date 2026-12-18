import { api, ApiError } from './client'
import type { Core, Protocol } from '@/api/proxy'
import type { InboundInput } from '@/api/inbound'

export interface SystemStatus {
  // 百分比，0～100
  cpu: number
  mem_used: number
  mem_total: number
  disk_used: number
  disk_total: number
  // 字节每秒
  net_up: number
  net_down: number
  // 秒
  uptime: number
}

// 可以安装的内核版本，versions 从新到旧
export interface CoreVersions {
  latest: string
  versions: string[]
}

export interface NodeItem {
  id: number
  name: string
  address: string
  remark: string
  online: boolean
  // RFC3339；面板启动后没收到过上报时为 null
  reported_at: string | null
  // 没有上报过时为空字符串
  server_version: string
  // 最近一次更新服务端或内核失败
  update_failed: boolean
  system: SystemStatus | null
  // 指定的内核版本，空字符串表示没有指定
  xray_version: string
  // 面板启动后同步过的内核，version 是正在运行的版本
  cores: { core: Core; version: string }[]
  // 所属分组，按 id 升序
  group_ids: number[]
  // 已启用入站的协议，去重
  protocols: Protocol[]
}

export interface NodeDetail extends NodeItem {
  token: string
  // 安装命令使用的节点服务端版本
  install_version: string
}

export interface NodeInput {
  name: string
  address: string
  remark: string
  // 整体替换节点的分组，空数组表示未分组
  group_ids: number[]
  xray_version: string
}

// 创建节点时可一起提交协议，任何一个协议有误时节点也不创建
export interface NewNodeInput extends NodeInput {
  inbounds: InboundInput[]
}

export class NodeApi {
  static list(): Promise<NodeItem[]> {
    return api.get<NodeItem[]>('/nodes')
  }

  static get(id: number): Promise<NodeDetail> {
    return api.get<NodeDetail>(`/nodes/${id}`)
  }

  static create(input: NewNodeInput): Promise<NodeDetail> {
    return api.post<NodeDetail>('/nodes', input)
  }

  static update(id: number, input: NodeInput): Promise<NodeItem> {
    return api.put<NodeItem>(`/nodes/${id}`, input)
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/nodes/${id}`)
  }

  // 把这些节点的内核改为同一个版本
  static setXrayVersion(ids: number[], version: string): Promise<void> {
    return api.put<void>('/nodes/xray-version', { node_ids: ids, version })
  }

  static xrayVersions(): Promise<CoreVersions> {
    return api.get<CoreVersions>('/cores/xray/versions')
  }

  static resetToken(id: number): Promise<{ token: string }> {
    return api.post<{ token: string }>(`/nodes/${id}/token`)
  }

  // 节点接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'node.error.invalid'
      case 401:
        return null
      case 404:
        return 'node.error.notFound'
      case 409:
        return 'node.form.nameExists'
      case 502:
        return 'node.error.versions'
      default:
        return 'error.server'
    }
  }
}
