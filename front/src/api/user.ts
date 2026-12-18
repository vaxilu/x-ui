import { api, ApiError } from './client'

export type Role = 'admin' | 'user'

export type UserStatus = 'disabled' | 'no_plan' | 'expired' | 'exhausted' | 'active'

export const USER_STATUSES: UserStatus[] = ['active', 'disabled', 'no_plan', 'expired', 'exhausted']

export interface UserInput {
  username: string
  remark: string
  role: Role
  // 能登录的角色创建时必填；修改时空串表示不改
  password: string
  enabled: boolean
  // 0 表示没有套餐
  plan_id: number
  // RFC3339，null 表示不限
  expire_at: string | null
}

export interface UserItem extends Omit<UserInput, 'password'> {
  id: number
  uuid: string
  // 字节
  traffic_up: number
  traffic_down: number
  // RFC3339，下次自动清零的时间，null 表示不自动清零
  traffic_reset_at: string | null
  status: UserStatus
  created_at: string
}

export interface UserQuery {
  page: number
  size: number
  q?: string
  status?: UserStatus
  role?: Role
  // 套餐 id，或 none 表示没有套餐
  plan?: number | 'none'
}

export interface UserPage {
  items: UserItem[]
  total: number
}

export interface Subscription {
  token: string
}

export class UserApi {
  static readonly PAGE_SIZES = [20, 50, 100]

  static list(query: UserQuery): Promise<UserPage> {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined && value !== '') {
        params.set(key, String(value))
      }
    }
    return api.get<UserPage>(`/users?${params}`)
  }

  static create(input: UserInput): Promise<UserItem> {
    return api.post<UserItem>('/users', input)
  }

  static update(id: number, input: UserInput): Promise<UserItem> {
    return api.put<UserItem>(`/users/${id}`, input)
  }

  static setEnabled(user: UserItem, enabled: boolean): Promise<UserItem> {
    return UserApi.patch(user, { enabled })
  }

  static setExpireAt(user: UserItem, expireAt: string): Promise<UserItem> {
    return UserApi.patch(user, { expire_at: expireAt })
  }

  // 接口只支持整体修改：以 user 现有的字段为底，改动 patch 中的字段，密码不变
  private static patch(user: UserItem, patch: Partial<UserInput>): Promise<UserItem> {
    const { username, remark, role, enabled, plan_id, expire_at } = user
    return UserApi.update(user.id, { username, remark, role, password: '', enabled, plan_id, expire_at, ...patch })
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/users/${id}`)
  }

  static resetUuid(id: number): Promise<UserItem> {
    return api.post<UserItem>(`/users/${id}/uuid`)
  }

  static resetTraffic(id: number): Promise<UserItem> {
    return api.post<UserItem>(`/users/${id}/traffic/reset`)
  }

  static subscription(id: number): Promise<Subscription> {
    return api.get<Subscription>(`/users/${id}/subscription`)
  }

  // 同时更换订阅令牌和 UUID
  static resetSubscription(id: number): Promise<Subscription> {
    return api.post<Subscription>(`/users/${id}/subscription/reset`)
  }

  // 用户接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  // 409 是用户名重复，只在表单里出现，由表单显示在用户名输入框下
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'user.error.invalid'
      case 401:
        return null
      case 404:
        return 'user.error.notFound'
      case 403:
        return 'user.error.protected'
      default:
        return 'error.server'
    }
  }
}
