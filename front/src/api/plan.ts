import { api, ApiError } from './client'

export type TrafficReset = 'never' | 'month_start' | 'user_day'

export const TRAFFIC_RESETS: TrafficReset[] = ['never', 'month_start', 'user_day']

export interface PlanInput {
  name: string
  subscription_name: string
  remark: string
  group_ids: number[]
  // 每个用户的总流量，字节，0 不限
  traffic_limit: number
  // 已用流量自动清零的方式
  traffic_reset: TrafficReset
  // Mbps，0 不限
  speed_limit: number
  // 同时在线的设备数，0 不限
  device_limit: number
}

export interface PlanItem extends PlanInput {
  id: number
  user_count: number
}

export class PlanApi {
  static list(): Promise<PlanItem[]> {
    return api.get<PlanItem[]>('/plans')
  }

  static create(input: PlanInput): Promise<PlanItem> {
    return api.post<PlanItem>('/plans', input)
  }

  static update(id: number, input: PlanInput): Promise<PlanItem> {
    return api.put<PlanItem>(`/plans/${id}`, input)
  }

  static delete(id: number): Promise<void> {
    return api.delete<void>(`/plans/${id}`)
  }

  // 套餐接口错误对应的文案 key；401 已由 ApiClient 跳转登录页，返回 null 表示不提示
  // 409 在创建、修改时是名称重复，删除时是套餐有用户，由调用处区分
  static errorKey(err: unknown): string | null {
    if (!(err instanceof ApiError)) {
      return 'error.server'
    }
    switch (err.status) {
      case 0:
        return 'error.network'
      case 400:
        return 'plan.error.invalid'
      case 401:
        return null
      case 404:
        return 'plan.error.notFound'
      case 409:
        return 'plan.form.nameExists'
      default:
        return 'error.server'
    }
  }
}
