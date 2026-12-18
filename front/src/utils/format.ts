const BYTE_UNITS = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'] as const

const DURATION_UNITS: [string, number][] = [
  ['day', 86400],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

const RELATIVE_UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['day', 86400],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

// 按界面语言格式化数值，Intl 实例按需创建后缓存
export class Formatter {
  private readonly cache = new Map<string, Intl.NumberFormat>()
  private readonly percentFormat: Intl.NumberFormat
  private readonly numberFormat: Intl.NumberFormat
  private readonly listFormat: Intl.ListFormat
  private readonly relativeFormat: Intl.RelativeTimeFormat
  private readonly dateFormat: Intl.DateTimeFormat
  private readonly monthDayFormat: Intl.DateTimeFormat

  constructor(private readonly locale: string) {
    this.percentFormat = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 })
    this.numberFormat = new Intl.NumberFormat(locale, { maximumFractionDigits: 1 })
    this.listFormat = new Intl.ListFormat(locale, { type: 'unit', style: 'short' })
    this.relativeFormat = new Intl.RelativeTimeFormat(locale, { numeric: 'always' })
    this.dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' })
    this.monthDayFormat = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' })
  }

  number(value: number): string {
    return this.numberFormat.format(value)
  }

  // value 为 0～100
  percent(value: number): string {
    return this.percentFormat.format(value / 100)
  }

  bytes(value: number): string {
    const [scaled, unit] = Formatter.scale(value)
    return this.unitFormat(unit).format(scaled)
  }

  speed(bytesPerSecond: number): string {
    const [scaled, unit] = Formatter.scale(bytesPerSecond)
    return this.unitFormat(`${unit}-per-second`).format(scaled)
  }

  // 带宽限速；Mbps 各语言通用，不用 Intl 的 megabit-per-second（各语言写法不一）
  // 首尾是 Unicode 方向隔离符（LRI、PDI），否则在从右到左的文字里会排成「Mbps 50」
  mbps(value: number): string {
    return `\u2066${this.numberFormat.format(value)} Mbps\u2069`
  }

  // 「1.2 / 3.8 GB」：两个数共用按总量选出的单位
  usage(used: number, total: number): string {
    const [, unit, factor] = Formatter.scale(total)
    return `${this.numberFormat.format(used / factor)} / ${this.unitFormat(unit).format(total / factor)}`
  }

  // 只保留最大的两个单位，如「3 天 4 小时」；Intl.DurationFormat 太新，逐个单位格式化后用 ListFormat 拼接
  duration(seconds: number): string {
    let rest = Math.max(0, Math.floor(seconds))
    const found = DURATION_UNITS.findIndex(([, size]) => rest >= size)
    const start = found === -1 ? DURATION_UNITS.length - 1 : found
    const parts = DURATION_UNITS.slice(start, start + 2).map(([unit, size]) => {
      const value = Math.floor(rest / size)
      rest %= size
      return this.unitFormat(unit).format(value)
    })
    return this.listFormat.format(parts)
  }

  // 距 now 的相对时间，如「5 分钟前」
  // 服务器时钟比浏览器快时按刚刚处理；用 -0 让 RelativeTimeFormat 输出「0 秒前」而不是「0 秒后」
  relative(time: string, now: number): string {
    const diff = Math.min(-0, Math.round((Date.parse(time) - now) / 1000))
    const [unit, size] = RELATIVE_UNITS.find(([, size]) => Math.abs(diff) >= size) ?? ['second', 1]
    return this.relativeFormat.format(Math.trunc(diff / size), unit)
  }

  // RFC3339 时间按本地时区显示日期
  date(time: string): string {
    return this.dateFormat.format(Date.parse(time))
  }

  // 同 date，不带年份
  monthDay(time: string): string {
    return this.monthDayFormat.format(Date.parse(time))
  }

  private unitFormat(unit: string): Intl.NumberFormat {
    let format = this.cache.get(unit)
    if (!format) {
      format = new Intl.NumberFormat(this.locale, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 1 })
      this.cache.set(unit, format)
    }
    return format
  }

  // 按 1024 进制换算到不小于 1 的最大单位，返回换算后的值、单位和换算因子
  private static scale(value: number): [number, string, number] {
    let index = 0
    let factor = 1
    while (index < BYTE_UNITS.length - 1 && value >= factor * 1024) {
      index++
      factor *= 1024
    }
    return [value / factor, BYTE_UNITS[index] ?? 'byte', factor]
  }
}
