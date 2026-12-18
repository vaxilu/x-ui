export type RenewUnit = 'day' | 'month' | 'year'

export const RENEW_UNITS: RenewUnit[] = ['day', 'month', 'year']

// 到期时间按当地日历顺延，结果仍是当地 0 点；按月、年顺延时日期超出目标月份则取该月最后一天，
// 如 1 月 31 日加 1 个月为 2 月 28 日（闰年 29 日）
export class Renewal {
  constructor(
    readonly count: number,
    readonly unit: RenewUnit,
  ) {}

  // 续期起点：未到期时从原到期时间顺延，已到期时从今天当地 0 点起算
  static base(expireAt: string, now: Date): Date {
    const expire = new Date(expireAt)
    if (expire > now) {
      return expire
    }
    return new Date(now.getFullYear(), now.getMonth(), now.getDate())
  }

  apply(base: Date): Date {
    const year = base.getFullYear()
    const month = base.getMonth()
    const day = base.getDate()
    switch (this.unit) {
      case 'day':
        return new Date(year, month, day + this.count)
      case 'month':
        return Renewal.clamped(year, month + this.count, day)
      case 'year':
        return Renewal.clamped(year + this.count, month, day)
      default: {
        const unknown: never = this.unit
        throw new Error(`unknown unit: ${unknown}`)
      }
    }
  }

  // month 可以超出 0～11，由 Date 进位到年
  private static clamped(year: number, month: number, day: number): Date {
    const lastDay = new Date(year, month + 1, 0).getDate()
    return new Date(year, month, Math.min(day, lastDay))
  }
}
