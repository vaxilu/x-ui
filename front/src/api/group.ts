import { api, ApiError } from './client'

export interface GroupItem {
  id: number
  name: string
  remark: string
  node_count: number
}

export interface GroupInput {
  name: string
  remark: string
}

export class GroupApi {
  static list(): Promise<GroupItem[]> {
    return api.get<GroupItem[]>('/groups')
  }

  static create(input: GroupInput): Promise<GroupItem> {
    return api.post<GroupItem>('/groups', input)
  }

  static update(id: number, input: GroupInput): Promise<GroupItem> {
    return api.put<GroupItem>(`/groups/${id}`, input)
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/groups/${id}`)
  }

  // 分组接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'group.error.invalid'
      case 401:
        return null
      case 404:
        return 'group.error.notFound'
      case 409:
        return 'group.form.nameExists'
      default:
        return 'error.server'
    }
  }
}
