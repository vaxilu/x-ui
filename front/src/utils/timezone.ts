export class TimeZone {
  readonly name: string
  // 如「Asia/Shanghai (UTC+08:00)」
  readonly label: string

  constructor(name: string) {
    const offset = TimeZone.offset(name)
    this.name = name
    this.label = offset ? `${name} (${offset})` : name
  }

  // saved 为已保存的时区，浏览器的列表里没有时也列出
  static options(saved: string): TimeZone[] {
    return [...new Set(['UTC', ...Intl.supportedValuesOf('timeZone'), saved])].map((name) => new TimeZone(name))
  }

  // 下拉搜索用：包含即匹配，空格可以代替名称里的下划线
  static filter(label: string, search: string): number {
    const normalize = (s: string) => s.trim().toLowerCase().replaceAll('_', ' ')
    return normalize(label).includes(normalize(search)) ? 1 : 0
  }

  // 当前偏移，如「UTC+08:00」；浏览器不认识该时区时为空串
  private static offset(name: string): string {
    try {
      const gmt = new Intl.DateTimeFormat('en-US', { timeZone: name, timeZoneName: 'longOffset' })
        .formatToParts()
        .find((part) => part.type === 'timeZoneName')?.value
      // 零偏移时只有「GMT」
      return gmt === 'GMT' ? 'UTC+00:00' : (gmt?.replace('GMT', 'UTC') ?? '')
    } catch {
      return ''
    }
  }
}
